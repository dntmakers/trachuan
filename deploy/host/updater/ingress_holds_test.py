import os
from pathlib import Path
import tempfile
import threading
import unittest
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_holds as holds_module
from . import deploy_ingress_lock
from . import deploy_ingress_writes as writes


HELD, CLEARING, LEGACY = b'held\n', b'clearing\n', b'deployment held\n'
CANONICAL = {'operator': 'admin-hold', 'restore': 'restore-hold', 'deploy': 'deploy-hold'}


class HoldsFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        self.state = self.root / 'srv/trachuan/state'
        self.markers = self.state / 'holds'
        self.markers.mkdir(parents=True)
        self.markers.chmod(0o755)
        (self.root / 'run').mkdir(mode=0o755)
        (self.root / 'var/lib/trachuan-deploy').mkdir(parents=True, mode=0o700)
        self.projection = self.state / 'ingress-capability.json'
        self.owner = os.getuid()
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.group = self.root.stat().st_gid
        self.holds = holds_module.Holds(self.root_fd, self.owner, self.group)
        self.addCleanup(self.holds.close)
        self.lock = self.acquire()

    def acquire(self):
        lock = deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0)
        self.addCleanup(lock.release)
        return lock

    def marker(self, name):
        return self.markers / (name + '-hold')

    def arrange(self, projection):
        if self.projection.exists() or self.projection.is_symlink():
            self.projection.unlink()
        if projection == 'unreadable':
            self.write(self.projection, b'{}\n')
        elif projection is not None:
            self.write(self.projection, codec.build('CapabilitySelection', dict(
                version=1, contract='ingress_recovery_v1', mode=projection, selection='e' * 64, manifest='a' * 64,
                helper='c' * 64, updater='d' * 64, floor='0' if projection == 'legacy' else '9')).raw)

    def canonical(self, name):
        return self.state / CANONICAL[name]

    def write(self, path, data):
        path.write_bytes(data)
        path.chmod(0o644)

    def snapshot(self):
        result = {}
        for directory in (self.state, self.markers):
            for path in sorted(directory.iterdir()):
                if path.is_file():
                    result[str(path.relative_to(self.root))] = path.read_bytes()
        return result


class SetClearTest(HoldsFixture):
    def test_set_and_clear_keep_marker_and_canonical_in_sync(self):
        for name in CANONICAL:
            with self.subTest(name=name):
                self.holds.set(name, self.lock)
                self.holds.set(name, self.lock)
                self.assertEqual((self.marker(name).read_bytes(), self.canonical(name).read_bytes()), (HELD, HELD))
                self.assertEqual(self.canonical(name).stat().st_mode & 0o777, 0o644)
                self.assertEqual(self.holds.check(), 75)
                self.holds.clear(name, self.lock)
                self.holds.clear(name, self.lock)
                self.assertFalse(self.marker(name).exists() or self.canonical(name).exists())
                self.assertEqual(self.holds.check(), 0)
                self.assertEqual(sorted(p.name for p in self.state.iterdir()), ['holds'])

    def test_unknown_names_are_refused(self):
        for call in (lambda: self.holds.set('portal-secret', self.lock), lambda: self.holds.clear('admin', self.lock),
                     lambda: self.holds.set_private('deploy', lambda: None, self.lock)):
            with self.assertRaises(ValueError):
                call()

    def test_clear_completes_a_half_present_hold(self):
        for name in CANONICAL:
            for present in ('marker', 'canonical'):
                with self.subTest(name=name, present=present):
                    self.write(self.marker(name) if present == 'marker' else self.canonical(name),
                               HELD if present == 'marker' else LEGACY)
                    self.holds.clear(name, self.lock)
                    self.assertFalse(self.marker(name).exists() or self.canonical(name).exists())

    def crash(self, function, folder, target):
        real = getattr(holds_module, function)
        inode = (self.markers if folder == 'markers' else self.state).stat().st_ino

        def broken(directory, name, *args):
            if name == target and os.fstat(directory).st_ino == inode:
                raise OSError('interrupted')
            return real(directory, name, *args)
        return mock.patch.object(holds_module, function, side_effect=broken)

    def test_set_order_follows_the_hold_and_the_projection(self):
        for name in CANONICAL:
            for projection in (None, 'legacy', 'unreadable', 'blocked', 'enabled'):
                with self.subTest(name=name, projection=projection):
                    self.arrange(projection)
                    order = []

                    def recorder(real, order=order):
                        def record(directory, entry, *args):
                            order.append('markers' if os.fstat(directory).st_ino == self.markers.stat().st_ino else 'state')
                            return real(directory, entry, *args)
                        return record
                    with mock.patch.object(holds_module, 'replace', side_effect=recorder(holds_module.replace)), \
                            mock.patch.object(holds_module, 'create', side_effect=recorder(holds_module.create)):
                        self.holds.set(name, self.lock)
                    expected = 'state' if name == 'deploy' and projection in (None, 'legacy') else 'markers'
                    self.assertEqual(order, [expected, 'markers' if expected == 'state' else 'state'])
                    self.holds.clear(name, self.lock)

    def test_deploy_set_cut_in_legacy_leaves_canonical_only_and_reconcile_completes_it(self):
        for projection in (None, 'legacy'):
            with self.subTest(projection=projection):
                self.arrange(projection)
                with self.crash('create', 'markers', 'deploy-hold'), self.assertRaises(OSError):
                    self.holds.set('deploy', self.lock)
                self.assertEqual((self.marker('deploy').exists(), self.canonical('deploy').read_bytes()), (False, HELD))
                self.assertEqual(self.holds.check(), 0)
                self.holds.reconcile(self.lock)
                self.assertEqual((self.marker('deploy').read_bytes(), self.canonical('deploy').read_bytes()), (HELD, HELD))
                self.holds.clear('deploy', self.lock)

    def test_marker_first_cuts_recreate_canonical(self):
        cases = [(name, projection) for name in ('operator', 'restore') for projection in (None, 'legacy', 'blocked', 'enabled')]
        cases += [('deploy', projection) for projection in ('blocked', 'enabled')]
        for name, projection in cases:
            with self.subTest(name=name, projection=projection):
                self.arrange(projection)
                with self.crash('create' if name == 'deploy' else 'replace', 'state', CANONICAL[name]), self.assertRaises(OSError):
                    self.holds.set(name, self.lock)
                self.assertEqual((self.marker(name).read_bytes(), self.canonical(name).exists()), (HELD, False))
                self.assertEqual(self.holds.check(), 75)
                self.holds.reconcile(self.lock)
                self.assertEqual(self.canonical(name).read_bytes(), HELD)
                self.holds.clear(name, self.lock)

    def test_clear_crash_cuts_reconcile_to_cleared_except_for_the_deploy_hold(self):
        for name in CANONICAL:
            for folder, target in (('state', CANONICAL[name]), ('markers', name + '-hold')):
                with self.subTest(name=name, folder=folder):
                    self.holds.set(name, self.lock)
                    with self.crash('remove', folder, target), self.assertRaises(OSError):
                        self.holds.clear(name, self.lock)
                    self.assertEqual(self.marker(name).read_bytes(), CLEARING)
                    self.assertEqual(self.canonical(name).exists(), folder == 'state')
                    self.assertEqual(self.holds.check(), 75)
                    self.holds.reconcile(self.lock)
                    if name == 'deploy':
                        self.assertEqual((self.marker(name).read_bytes(), self.canonical(name).read_bytes()), (HELD, HELD))
                    else:
                        self.assertFalse(self.marker(name).exists() or self.canonical(name).exists())

    def test_clear_writes_clearing_before_removing_canonical(self):
        self.holds.set('deploy', self.lock)
        seen = []
        real = holds_module.remove

        def observe(directory, name):
            seen.append((name, self.marker('deploy').read_bytes() if self.marker('deploy').exists() else None,
                         self.canonical('deploy').exists()))
            return real(directory, name)
        with mock.patch.object(holds_module, 'remove', side_effect=observe):
            self.holds.clear('deploy', self.lock)
        self.assertEqual(seen, [('deploy-hold', CLEARING, True), ('deploy-hold', CLEARING, False)])

    def test_remove_rerun_syncs_even_when_the_entry_is_gone(self):
        self.write(self.marker('deploy'), HELD)
        markers = os.open(self.markers, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, markers)
        real, synced = os.fsync, []

        def failing(fd):
            raise OSError('sync failed')
        with mock.patch.object(os, 'fsync', side_effect=failing):
            with self.assertRaises(OSError):
                writes.remove(markers, 'deploy-hold')
        self.assertFalse(self.marker('deploy').exists())
        with mock.patch.object(os, 'fsync', side_effect=lambda fd: (synced.append(fd), real(fd))):
            self.assertFalse(writes.remove(markers, 'deploy-hold'))
        self.assertEqual(synced, [markers])

    def test_private_pending_transition_preserves_hold_until_commit(self):
        pending = self.root / 'pending'
        for name in ('portal-secret', 'connector-secret'):
            with self.subTest(name=name):
                self.holds.set_private(name, lambda: pending.write_bytes(b'pending'), self.lock)
                self.assertEqual((self.marker(name).read_bytes(), self.holds.check()), (HELD, 75))

                def fail():
                    raise RuntimeError('interrupted')
                with self.assertRaises(RuntimeError):
                    self.holds.clear_private(name, fail, self.lock)
                self.assertEqual((self.marker(name).read_bytes(), self.holds.check()), (CLEARING, 75))
                self.holds.clear_private(name, pending.unlink, self.lock)
                self.assertFalse(self.marker(name).exists() or pending.exists())

    def test_marker_and_observe_report_current_state(self):
        self.assertIsNone(self.holds.marker('portal-secret'))
        self.holds.set_private('portal-secret', lambda: None, self.lock)
        self.assertEqual(self.holds.marker('portal-secret'), HELD)
        self.write(self.canonical('deploy'), LEGACY)
        observed = self.holds.observe('deploy', self.lock)
        info = self.canonical('deploy').stat()
        self.assertEqual(observed, dict(marker=None, canonical=LEGACY, marker_id=None, canonical_id=(info.st_dev, info.st_ino)))
        self.write(self.marker('deploy'), b'other\n')
        with self.assertRaises(ValueError):
            self.holds.marker('deploy')
        with self.assertRaises(ValueError):
            self.holds.marker('admin')

    def test_check_rejects_invalid_marker_state(self):
        self.write(self.marker('operator'), b'broken\n')
        self.assertEqual(self.holds.check(), 255)
        self.marker('operator').unlink()
        self.marker('operator').symlink_to(self.state / 'missing')
        self.assertEqual(self.holds.check(), 255)
        self.marker('operator').unlink()
        self.write(self.markers / 'unknown', HELD)
        self.assertEqual(self.holds.check(), 255)
        (self.markers / 'unknown').unlink()
        self.write(self.marker('deploy'), HELD)
        self.marker('deploy').chmod(0o600)
        self.assertEqual(self.holds.check(), 255)


class LockTest(HoldsFixture):
    def test_mutations_refuse_without_the_holds_lock(self):
        self.write(self.canonical('deploy'), LEGACY)
        self.write(self.marker('operator'), HELD)
        before = self.snapshot()
        self.lock.release()
        released = self.lock
        for lock in (None, object(), released):
            for method, extra in (('set', ('deploy',)), ('clear', ('deploy',)), ('reconcile', ()),
                                  ('set_private', ('portal-secret', lambda: None)),
                                  ('clear_private', ('portal-secret', lambda: None)), ('observe', ('deploy',))):
                with self.subTest(lock=lock, method=method), self.assertRaises(deploy_ingress_lock.NotHeld):
                    getattr(self.holds, method)(*extra, lock)
        self.assertEqual(self.snapshot(), before)

    def test_lock_for_another_root_is_refused(self):
        other = tempfile.TemporaryDirectory()
        self.addCleanup(other.cleanup)
        (Path(other.name) / 'run').mkdir(mode=0o755)
        fd = os.open(other.name, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, fd)
        foreign = deploy_ingress_lock.acquire(fd, self.owner, timeout=0)
        self.addCleanup(foreign.release)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.holds.clear('deploy', foreign)

    def test_clear_holds_the_lock_across_both_removals(self):
        self.holds.set('deploy', self.lock)
        self.lock.release()
        entered, release, outcome = threading.Event(), threading.Event(), []
        real = holds_module.remove

        def paused(directory, name):
            if not entered.is_set():
                entered.set()
                release.wait(30)
            return real(directory, name)

        def run():
            lock = deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=5)
            try:
                self.holds.clear('deploy', lock)
                outcome.append('cleared')
            finally:
                lock.release()
        with mock.patch.object(holds_module, 'remove', side_effect=paused):
            worker = threading.Thread(target=run)
            worker.start()
            self.assertTrue(entered.wait(30))
            with self.assertRaises(deploy_ingress_lock.Busy):
                deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0)
            release.set()
            worker.join(30)
        self.assertEqual(outcome, ['cleared'])
        self.assertFalse(self.marker('deploy').exists() or self.canonical('deploy').exists())


if __name__ == '__main__':
    unittest.main()
