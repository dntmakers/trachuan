import fcntl
import os
import shutil
import unittest
from unittest import mock

from updater import deploy_ingress_codec as codec
from updater import deploy_ingress_owed as owed
from updater.activation_test import ActivationFixture
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections
from updater.deploy_ingress_support import HOLDS_WAIT
from updater.ingress_owed_test import owed_record


KINDS = ('none', 'opening', 'verified', 'verified other boot', 'unsafe')


def merged(first, second):
    kinds = {first, second} - {'none'}
    for state in ('unsafe', 'opening'):
        if state in kinds:
            return state, state == 'opening'
    if kinds & {'verified', 'verified other boot'}:
        return 'verified', kinds == {'verified'}
    return None, False


class CopiesFixture(ActivationFixture):
    real_gate = True

    def setUp(self):
        super().setUp()
        self.runtime = self.paths.root / 'run/trachuan-ingress'
        self.var = self.paths.state / owed.INTENT
        self.run = self.runtime / owed.INTENT

    def put(self, path, kind):
        contents = {'opening': owed.content(self.paths, 'opening'),
                    'verified': owed.content(self.paths, 'verified'),
                    'verified other boot': owed.content(self.paths, 'verified', boot='1' * 32),
                    'unsafe': b'tampered\n'}
        if kind == 'none':
            return
        path.write_bytes(contents[kind])
        path.chmod(0o600)

    def failing(self, function, where, error=None):
        real = getattr(owed, function)

        def wrapped(*args, **kwargs):
            if args[0] == where:
                raise error or OSError(28, 'no space')
            return real(*args, **kwargs)
        return mock.patch.object(owed, function, side_effect=wrapped)

    def holds_free(self):
        fd = os.open(self.paths.holds_lock, os.O_RDONLY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return False
        finally:
            os.close(fd)
        return True

    def elect(self):
        store = Projections(os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY), self.paths.trusted_owner,
                            self.paths.trusted_group)
        try:
            election = codec.build('BootElection', dict(version=1, boot='0' * 32, mode='legacy', projection='a' * 64))
            with acquire(store._root, self.paths.trusted_owner, timeout=HOLDS_WAIT) as lock:
                store.elect(election, lock)
        finally:
            store.close()


class MergeTest(CopiesFixture, unittest.TestCase):
    def test_both_copies_are_read_and_the_more_closed_state_wins(self):
        for first in KINDS:
            for second in KINDS:
                with self.subTest(var=first, run=second):
                    self.setUp()
                    self.put(self.var, first)
                    self.put(self.run, second)
                    state, same = merged(first, second)
                    self.assertEqual(owed.intent_state(self.paths), state)
                    self.assertEqual(owed.same_boot(self.paths, state), same)

    def test_an_unsafe_runtime_directory_makes_its_copy_unsafe(self):
        self.runtime.chmod(0o775)
        self.assertEqual(owed.intent_state(self.paths), 'unsafe')

    def test_a_missing_runtime_directory_holds_no_copy(self):
        for name in os.listdir(self.runtime):
            (self.runtime / name).unlink()
        self.runtime.rmdir()
        self.assertIsNone(owed.intent_state(self.paths))


class WriteTest(CopiesFixture, unittest.TestCase):
    def test_a_write_lands_in_var_lib_and_drops_the_run_copy(self):
        self.put(self.run, 'verified')
        owed.intend(self.paths)
        self.assertEqual((self.var.read_bytes(), self.run.exists()), (owed.content(self.paths, 'opening'), False))

    def test_a_directory_squatting_on_var_lib_is_replaced_in_place_without_following_links(self):
        outside = self.paths.root / 'outside'
        outside.mkdir()
        (outside / 'kept').write_bytes(b'kept\n')
        (self.var / 'nested').mkdir(parents=True)
        (self.var / 'nested' / 'file').write_bytes(b'x')
        (self.var / 'link').symlink_to(outside)
        owed.intend(self.paths)
        self.assertEqual(self.var.read_bytes(), owed.content(self.paths, 'opening'))
        self.assertFalse(self.run.exists())
        self.assertEqual((outside / 'kept').read_bytes(), b'kept\n')

    def test_writing_verified_fails_while_a_contradicting_copy_survives(self):
        for stale in ('opening', 'verified other boot', 'unsafe'):
            with self.subTest(stale):
                self.setUp()
                self.put(self.run, stale)
                with self.failing('_drop', 'run', OSError('read-only')), self.assertRaises(OSError):
                    owed.verify_intent(self.paths)
                self.assertEqual(owed.intent_state(self.paths), merged('verified', stale)[0])
                self.assertFalse(owed.same_boot(self.paths, 'verified'))

    def test_writing_opening_succeeds_while_a_stale_copy_survives_unless_it_is_unsafe(self):
        for stale in ('opening', 'verified', 'verified other boot', 'unsafe'):
            with self.subTest(stale):
                self.setUp()
                self.put(self.run, stale)
                with self.failing('_drop', 'run', OSError('read-only')):
                    if stale == 'unsafe':
                        with self.assertRaises(OSError):
                            owed.intend(self.paths)
                    else:
                        owed.intend(self.paths)
                self.assertEqual(owed.intent_state(self.paths), 'unsafe' if stale == 'unsafe' else 'opening')
                self.assertTrue(self.var.exists())

    def test_a_var_lib_failure_writes_the_run_copy_under_the_holds_lock(self):
        seen = []
        real = owed.replace

        def replace(*args, **kwargs):
            seen.append(self.holds_free())
            return real(*args, **kwargs)
        with self.failing('_put', 'var'), mock.patch.object(owed, 'replace', side_effect=replace):
            owed.intend(self.paths)
        self.assertEqual(seen, [False])
        self.assertEqual((self.var.exists(), self.run.read_bytes()), (False, owed.content(self.paths, 'opening')))
        self.assertEqual(self.run.stat().st_mode & 0o777, 0o600)

    def test_an_unfinished_runtime_directory_is_repaired_before_the_run_copy_and_still_elects(self):
        for name in os.listdir(self.runtime):
            (self.runtime / name).unlink()
        self.runtime.chmod(0o700)
        with self.failing('_put', 'var'):
            owed.intend(self.paths)
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.elect()
        self.assertTrue((self.runtime / 'election.json').exists())

    def test_an_absent_runtime_directory_is_created_for_the_run_copy(self):
        for name in os.listdir(self.runtime):
            (self.runtime / name).unlink()
        self.runtime.rmdir()
        with self.failing('_put', 'var'):
            owed.intend(self.paths)
        self.assertEqual((self.runtime.stat().st_mode & 0o777, owed.intent_state(self.paths)), (0o755, 'opening'))

    def test_the_run_copy_is_never_written_through_a_symlinked_runtime_directory(self):
        target = self.paths.root / 'elsewhere'
        target.mkdir(mode=0o755)
        for name in os.listdir(self.runtime):
            (self.runtime / name).unlink()
        self.runtime.rmdir()
        self.runtime.symlink_to(target)
        with self.failing('_put', 'var'), self.assertRaises(OSError):
            owed.intend(self.paths)
        self.assertEqual(os.listdir(target), [])


class DropTest(CopiesFixture, unittest.TestCase):
    def test_abandon_tries_every_location_and_raises_the_first_failure(self):
        self.put(self.var, 'opening')
        self.put(self.run, 'opening')
        with self.failing('_drop', 'var', OSError('read-only')), self.assertRaises(OSError) as caught:
            owed.abandon_intent(self.paths)
        self.assertEqual(str(caught.exception), 'read-only')
        self.assertTrue(self.var.exists())
        self.assertFalse(self.run.exists())

    def test_a_directory_squatting_on_either_copy_is_removed_without_following_links(self):
        outside = self.paths.root / 'outside'
        outside.mkdir()
        (outside / 'kept').write_bytes(b'kept\n')
        for path in (self.var, self.run):
            (path / 'nested').mkdir(parents=True)
            (path / 'link').symlink_to(outside)
        owed.abandon_intent(self.paths)
        self.assertFalse(self.var.exists() or self.run.exists())
        self.assertEqual((outside / 'kept').read_bytes(), b'kept\n')

    def test_the_operator_release_uses_the_held_lock(self):
        self.put(self.var, 'opening')
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        with acquire(root_fd, self.paths.trusted_owner, timeout=HOLDS_WAIT) as lock, \
                mock.patch.object(owed, 'HOLDS_WAIT', 0):
            owed.released_by_operator(self.paths, root_fd, lock)
        self.assertIsNone(owed.intent_state(self.paths))



class RecordCheckTest(CopiesFixture, unittest.TestCase):
    def test_a_missing_deploy_directory_holds_no_copy_and_the_write_falls_through_to_run(self):
        shutil.rmtree(self.paths.state)
        self.assertIsNone(owed.intent_state(self.paths))
        owed.intend(self.paths)
        self.assertEqual((self.run.read_bytes(), owed.intent_state(self.paths)), (owed.content(self.paths, 'opening'), 'opening'))

    def test_a_record_owned_by_another_user_is_unsafe(self):
        self.put(self.var, 'opening')
        real = os.stat

        def stat(path, *args, **kwargs):
            info = real(path, *args, **kwargs)
            if path != owed.INTENT:
                return info
            values = list(info)
            values[4] += 1
            return os.stat_result(values)
        with mock.patch.object(owed.os, 'stat', side_effect=stat):
            self.assertEqual(owed.intent_state(self.paths), 'unsafe')

    def test_a_record_swapped_between_its_check_and_its_open_is_unsafe(self):
        self.put(self.var, 'opening')
        real = os.open
        swapped = []

        def opening(path, flags, *args, **kwargs):
            if path == owed.INTENT and not swapped:
                swapped.append(1)
                other = self.paths.state / 'other'
                other.write_bytes(owed.content(self.paths, 'verified'))
                other.chmod(0o600)
                os.replace(other, self.var)
            return real(path, flags, *args, **kwargs)
        with mock.patch.object(owed.os, 'open', side_effect=opening):
            self.assertEqual(owed.intent_state(self.paths), 'unsafe')
        self.assertEqual(swapped, [1])

    def test_a_squatting_directory_deeper_than_the_bound_fails_its_copy_as_unsafe(self):
        deep = self.var
        for index in range(owed.PURGE_DEPTH + 2):
            deep = deep / str(index)
        deep.mkdir(parents=True)
        with self.assertRaises(ValueError):
            owed.intend(self.paths)
        self.assertTrue(self.var.is_dir())
        self.assertEqual(owed.intent_state(self.paths), 'unsafe')

    def test_a_squatting_directory_within_the_bound_is_removed(self):
        deep = self.var
        for index in range(owed.PURGE_DEPTH - 1):
            deep = deep / str(index)
        deep.mkdir(parents=True)
        (deep / 'file').write_bytes(b'x')
        owed.intend(self.paths)
        self.assertEqual(self.var.read_bytes(), owed.content(self.paths, 'opening'))


class UnreadableBootTest(CopiesFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        (self.paths.root / 'proc/sys/kernel/random/boot_id').unlink()

    def test_verified_is_never_written_without_a_readable_boot(self):
        owed.intend(self.paths)
        with self.assertRaises(ValueError):
            owed.verify_intent(self.paths)
        self.assertEqual(self.var.read_bytes(), owed.content(self.paths, 'opening'))
        self.assertEqual(owed.intent_state(self.paths), 'opening')

    def test_a_reopen_without_a_readable_boot_discharges_and_removes_the_record_with_a_warning(self):
        notes = []
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        owed.discharged(self.paths, notes.append)
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertIsNone(owed_record(self.paths))
        self.assertEqual(notes, ['verified reopen could not record verified and removed its record: ValueError'])

if __name__ == '__main__':
    unittest.main()
