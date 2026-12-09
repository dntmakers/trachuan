import importlib.util
import os
from pathlib import Path
import shutil
import stat
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_attempt
from . import deploy_ingress_claim
from . import deploy_ingress_files
from . import deploy_ingress_journal
from . import deploy_ingress_lock
from . import deploy_ingress_objects
from . import deploy_ingress_witness
from .deploy_ingress_failures import describe
from .ingress_store_vectors import claim_record, root_owned, sha


HELD = b'held\n'
CLAIM = 'ingress-enable-claim.json'
_SPEC = importlib.util.spec_from_file_location('ingress_hold_gate', Path(__file__).parents[1] / 'ingress-hold.py')
GATE = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(GATE)


def gate(root):
    holds = GATE.Holds(state=Path(root) / 'srv/trachuan/state', lock=Path(root) / 'run/trachuan-holds.lock', owner=os.getuid(), group=Path(root).stat().st_gid)
    return holds.check


def layout(root, pins=True):
    (root / 'var/lib/trachuan-deploy/ingress-objects').mkdir(parents=True, mode=0o700)
    (root / 'srv/trachuan/state/holds').mkdir(parents=True, mode=0o755)
    if pins:
        (root / 'srv/trachuan/state/.deploy-hold-ownership').mkdir(mode=0o700)
    (root / 'run').mkdir(mode=0o755)


def opened(root_fd, uid):
    stores = deploy_ingress_objects.ProtectedStores(root_fd, uid)
    try:
        claims = deploy_ingress_claim.ClaimStore(root_fd, uid, site=stores.site)
        lock = deploy_ingress_lock.acquire(root_fd, uid, timeout=0)
        ledger_fd = deploy_ingress_files.open_directory(root_fd, deploy_ingress_claim.DIRECTORY, uid)
        journal = deploy_ingress_journal.Journal(ledger_fd, lock, uid, site=stores.site)
    except BaseException:
        stores.close()
        raise
    attempts = deploy_ingress_attempt.AttemptStore(root_fd, uid, site=stores.site)
    return stores, claims, lock, journal, deploy_ingress_witness.Witnesses(stores, claims, journal, attempts)


class WitnessFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.uid = 0
        layout(self.root)
        for patcher in root_owned(os.getuid()):
            patcher.start()
            self.addCleanup(patcher.stop)
        self.state = self.root / 'srv/trachuan/state'
        self.pins_dir = self.state / '.deploy-hold-ownership'
        self.marker = self.state / 'holds/deploy-hold'
        self.canonical = self.state / 'deploy-hold'
        self.claim_path = self.root / 'var/lib/trachuan-deploy' / CLAIM
        self.ledger_path = self.root / 'var/lib/trachuan-deploy' / deploy_ingress_journal.NAME
        self.open_all()

    def open_all(self):
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.stores, self.claims, self.lock, self.journal, self.w = opened(self.root_fd, self.uid)
        self.addCleanup(self.stores.close)
        self.addCleanup(self.claims.close)
        self.addCleanup(self.lock.release)
        self.addCleanup(os.close, self.journal.directory_fd)

    def make_claim(self, marker, canonical):
        return claim_record(marker, canonical)

    def claimed(self):
        return self.w.claim(self.make_claim, self.lock)

    def started(self, first_linked=False):
        marker, canonical = self.w.create_pins(self.lock)
        self.claims.write(self.make_claim(marker, canonical), self.lock)
        if first_linked:
            self.assertTrue(self.w.publish(canonical, 'canonical', self.lock))
        return marker, canonical

    def foreign(self, path, data=HELD):
        path.write_bytes(data)
        path.chmod(0o644)
        return path.stat().st_ino

    def pin_names(self):
        return sorted(name for name in os.listdir(self.pins_dir) if len(name) == 64)


class WitnessTest(WitnessFixture):
    def test_create_pins_writes_exact_held_files(self):
        marker, canonical = self.w.create_pins(self.lock)
        self.assertNotEqual(marker['id'], canonical['id'])
        for pin in (marker, canonical):
            path = self.pins_dir / pin['id']
            info = path.lstat()
            self.assertEqual(path.read_bytes(), HELD)
            self.assertEqual((stat.S_IFMT(info.st_mode), stat.S_IMODE(info.st_mode), info.st_nlink), (stat.S_IFREG, 0o644, 1))
            self.assertEqual((pin['uid'], pin['mode'], pin['bytes'], pin['sha256']), (self.uid, 0o644, 5, sha(HELD)))
            self.assertEqual((pin['dev'], pin['ino']), (str(info.st_dev), str(info.st_ino)))
            self.stores.pins.verify(pin)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.w.create_pins(None)
        self.assertEqual(len(self.pin_names()), 2)

    def test_publish_links_without_replacing(self):
        marker, canonical = self.w.create_pins(self.lock)
        forbidden = [mock.patch.object(os, name, side_effect=AssertionError(name)) for name in ('rename', 'replace')]
        for guard in forbidden:
            guard.start()
        try:
            self.assertTrue(self.w.publish(marker, 'marker', self.lock))
            self.assertFalse(self.w.publish(marker, 'marker', self.lock))
            inode = self.foreign(self.canonical, b'foreign\n')
            self.assertFalse(self.w.publish(canonical, 'canonical', self.lock))
        finally:
            for guard in forbidden:
                guard.stop()
        self.assertEqual(self.marker.stat().st_ino, int(marker['ino']))
        self.assertEqual(self.marker.stat().st_nlink, 2)
        self.assertEqual((self.canonical.stat().st_ino, self.canonical.read_bytes()), (inode, b'foreign\n'))
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.w.publish(canonical, 'canonical', None)
        with self.assertRaises(ValueError):
            self.w.publish(canonical, 'other', self.lock)

    def test_witness_requires_exact_pin_link(self):
        marker, canonical = self.claimed()
        self.assertTrue(self.w.witnessed(marker, 'marker'))
        self.assertTrue(self.w.witnessed(canonical, 'canonical'))
        self.assertTrue(self.w.valid(marker, canonical))
        self.assertFalse(self.w.witnessed(marker, 'canonical'))
        extra = self.root / 'extra'
        os.link(self.marker, extra)
        self.assertFalse(self.w.witnessed(marker, 'marker'))
        extra.unlink()
        self.assertTrue(self.w.witnessed(marker, 'marker'))
        (self.pins_dir / marker['id']).chmod(0o600)
        self.assertFalse(self.w.witnessed(marker, 'marker'))
        (self.pins_dir / marker['id']).chmod(0o644)
        self.canonical.unlink()
        shutil.copy2(self.pins_dir / canonical['id'], self.canonical)
        self.assertFalse(self.w.witnessed(canonical, 'canonical'))
        self.canonical.unlink()
        self.canonical.symlink_to(self.pins_dir / canonical['id'])
        self.assertFalse(self.w.witnessed(canonical, 'canonical'))
        self.canonical.unlink()
        self.assertFalse(self.w.witnessed(canonical, 'canonical'))
        self.assertFalse(self.w.valid(marker, canonical))
        with open(self.marker, 'r+b') as handle:
            handle.write(b'HELD\n')
        self.assertFalse(self.w.witnessed(marker, 'marker'))
        self.assertFalse(self.w.witnessed(dict(marker, id='b' * 64), 'marker'))

    def test_witness_holds_the_pin_descriptor_while_reading_the_live_path(self):
        marker, _ = self.claimed()
        events, opener, closer = [], os.open, os.close
        names = {}

        def record_open(name, *args, **kwargs):
            fd = opener(name, *args, **kwargs)
            names[fd] = 'pin' if name == marker['id'] else name
            events.append(('open', names[fd]))
            return fd

        def record_close(fd):
            events.append(('close', names.pop(fd, '?')))
            return closer(fd)

        with mock.patch.object(os, 'open', side_effect=record_open), mock.patch.object(os, 'close', side_effect=record_close):
            self.assertTrue(self.w.witnessed(marker, 'marker'))
        self.assertEqual(events, [('open', 'pin'), ('open', 'deploy-hold'), ('close', 'deploy-hold'), ('close', 'pin')])

    def test_cleared_and_reset_hold_never_satisfies_witness(self):
        marker, canonical = self.claimed()
        for path in (self.canonical, self.marker):
            path.unlink()
        inodes = {self.foreign(self.marker), self.foreign(self.canonical)}
        self.assertFalse(inodes & {int(marker['ino']), int(canonical['ino'])})
        for pin, target in ((marker, 'marker'), (canonical, 'canonical')):
            self.assertFalse(self.w.witnessed(pin, target))
        self.assertFalse(self.w.valid(marker, canonical))
        for pin in (marker, canonical):
            (self.pins_dir / pin['id']).unlink()
        for path in (self.canonical, self.marker):
            path.unlink()
            self.foreign(path)
        for pin, target in ((marker, 'marker'), (canonical, 'canonical')):
            self.assertFalse(self.w.witnessed(pin, target))
            self.assertFalse(self.w.witnessed(dict(pin, ino=str(getattr(self, target).stat().st_ino)), target))

    def test_valid_and_resume_fail_closed_on_bad_pins(self):
        marker, canonical = self.claimed()
        broken = {key: value for key, value in marker.items() if key != 'dev'}
        cases = ((None, canonical), (marker, None), (broken, canonical), ('text', canonical), (marker, dict(canonical, id='b' * 64)))
        for first, second in cases:
            with self.subTest(first=first if first is None else type(first).__name__):
                self.assertFalse(self.w.valid(first, second))
        self.assertTrue(self.w.valid(marker, canonical))
        (self.pins_dir / canonical['id']).unlink()
        self.assertFalse(self.w.valid(marker, canonical))
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'void')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'absent')
        stray, _ = self.w.create_pins(self.lock)
        for data in (b'{}\n', b'', b'\xff'):
            with self.subTest(claim=data):
                self.claim_path.write_bytes(data)
                self.claim_path.chmod(0o600)
                self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'malformed')
                self.assertFalse(self.claim_path.exists())
                self.assertEqual(self.pin_names(), sorted([stray['id'], _['id']]))

    def test_claim_runs_1a_to_1d(self):
        marker, canonical = self.claimed()
        self.assertEqual(self.claims.read(), self.make_claim(marker, canonical).raw)
        self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))
        self.assertEqual((self.marker.stat().st_ino, self.canonical.stat().st_ino), (int(marker['ino']), int(canonical['ino'])))
        self.assertTrue(self.w.valid(marker, canonical))

    def test_claim_must_name_the_pins_it_created(self):
        other = dict(self.w.create_pins(self.lock)[0])
        for name in self.pin_names():
            (self.pins_dir / name).unlink()
        makers = (lambda marker, canonical: claim_record(canonical, marker), lambda marker, canonical: claim_record(marker, other),
                  lambda marker, canonical: claim_record(marker, canonical).raw)
        for make in makers:
            with self.subTest(make=make), self.assertRaises(ValueError):
                self.w.claim(make, self.lock)
            self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
            self.assertFalse(self.marker.exists() or self.canonical.exists())

    def test_claim_never_replaces_or_follows_an_existing_claim(self):
        marker, canonical = self.claimed()
        for path in (self.marker, self.canonical):
            path.unlink()
        before = self.claim_path.read_bytes()
        with self.assertRaises(ValueError):
            self.claimed()
        self.assertEqual((self.claim_path.read_bytes(), self.pin_names()), (before, sorted([marker['id'], canonical['id']])))
        self.assertFalse(self.marker.exists() or self.canonical.exists())

    def unlinks(self, events):
        unlink = os.unlink

        def record(name, *args, **kwargs):
            if name == CLAIM or len(name) == 64:
                events.append('claim' if name == CLAIM else 'pin')
            return unlink(name, *args, **kwargs)
        return mock.patch.object(os, 'unlink', side_effect=record)

    def failing(self, failed):
        publish = self.w.publish

        def broken(pin, target, lock):
            if target == failed:
                raise OSError('injected link failure')
            return publish(pin, target, lock)
        return mock.patch.object(self.w, 'publish', side_effect=broken)

    def test_claim_failing_before_any_link_removes_the_claim_then_its_pins(self):
        events = []
        with self.failing('canonical'), self.unlinks(events), self.assertRaises(OSError) as caught:
            self.claimed()
        self.assertEqual(str(caught.exception), 'injected link failure')
        self.assertEqual(events, ['claim', 'pin', 'pin'])
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
        self.assertFalse(self.marker.exists() or self.canonical.exists())

    def test_claim_failing_after_a_link_keeps_the_claim_for_rollback(self):
        with self.failing('marker'):
            with self.assertRaises(OSError):
                self.claimed()
        record = self.claims.load()
        self.assertIsNotNone(record)
        self.assertEqual(len(self.pin_names()), 2)
        self.assertEqual((self.canonical.stat().st_nlink, self.marker.exists()), (2, False))
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'cleared')
        self.assertFalse(self.marker.exists() or self.claim_path.exists())

    def test_claim_failing_inside_a_completed_link_keeps_the_claim(self):
        fsync, holds = os.fsync, self.state.stat().st_ino

        def broken(descriptor):
            if os.fstat(descriptor).st_ino == holds:
                raise OSError('injected sync failure')
            return fsync(descriptor)

        with mock.patch.object(os, 'fsync', side_effect=broken):
            with self.assertRaises(OSError):
                self.claimed()
        self.assertTrue(self.claim_path.exists())
        self.assertEqual((len(self.pin_names()), self.canonical.stat().st_nlink), (2, 2))

    def test_claim_write_failing_after_its_link_removes_that_claim(self):
        fsync, claims = os.fsync, self.claim_path.parent.stat().st_ino

        def broken(descriptor):
            if os.fstat(descriptor).st_ino == claims and self.claim_path.exists():
                raise OSError('injected sync failure')
            return fsync(descriptor)

        with mock.patch.object(os, 'fsync', side_effect=broken):
            with self.assertRaises(OSError) as caught:
                self.claimed()
        self.assertEqual(str(caught.exception), 'injected sync failure')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))

    def test_failed_claim_cleanup_never_masks_the_original_error(self):
        def broken(pin, target, lock):
            raise OSError('injected link failure')

        with mock.patch.object(self.w, 'publish', side_effect=broken), \
                mock.patch.object(self.claims, 'delete', side_effect=OSError('cleanup failure')):
            with self.assertRaises(OSError) as caught:
                self.claimed()
        self.assertEqual((caught.exception.args, str(caught.exception)), (('injected link failure',), 'injected link failure'))
        self.assertEqual(describe(caught.exception), "injected link failure; claim cleanup failed: OSError('cleanup failure')")

    def test_claim_lost_to_a_concurrent_claim_keeps_the_other_claim(self):
        write, other = self.claims.write, []

        def racing(record, lock):
            marker, canonical = self.w.create_pins(lock)
            other.extend((marker, canonical))
            write(claim_record(marker, canonical), lock)
            return write(record, lock)

        with mock.patch.object(self.claims, 'write', side_effect=racing):
            with self.assertRaises(deploy_ingress_claim.Exists):
                self.claimed()
        self.assertEqual(self.claims.read(), claim_record(*other).raw)
        self.assertEqual(self.pin_names(), sorted(pin['id'] for pin in other))

    def test_foreign_marker_during_claim_voids(self):
        publish = self.w.publish

        def racing(pin, target, lock):
            if target == 'marker':
                self.foreign(self.marker)
            return publish(pin, target, lock)

        with mock.patch.object(self.w, 'publish', side_effect=racing):
            self.assertIsNone(self.claimed())
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
        self.assertEqual((self.marker.stat().st_nlink, self.canonical.stat().st_nlink), (1, 1))

    def test_preexisting_hold_writes_no_claim(self):
        cases = ((self.marker, lambda: self.foreign(self.marker)), (self.canonical, lambda: self.foreign(self.canonical)),
                 (self.canonical, lambda: self.canonical.symlink_to(self.root / 'absent')))
        for path, make in cases:
            with self.subTest(path=path.name, kind=make):
                make()
                before = os.lstat(path)
                self.assertIsNone(self.claimed())
                self.assertEqual((self.pin_names(), self.claim_path.exists()), ([], False))
                self.assertEqual(os.lstat(path).st_ino, before.st_ino)
                path.unlink()

    def test_canonical_only_claim_takes_the_claimed_hold_rollback(self):
        marker, canonical = self.started(first_linked=True)
        link = mock.patch.object(os, 'link', side_effect=AssertionError('link'))
        with link:
            self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'cleared')
        self.assertFalse(self.marker.exists() or self.canonical.exists() or self.claim_path.exists())
        self.assertEqual(self.pin_names(), [])

    def test_complete_claim_takes_the_claimed_hold_rollback(self):
        marker, canonical = self.claimed()
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'cleared')
        self.assertFalse(self.marker.exists() or self.canonical.exists() or self.claim_path.exists())
        self.assertEqual(self.pin_names(), [])

    def test_resume_without_any_hold_voids_claim(self):
        marker, canonical = self.started()
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'void')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
        self.assertFalse(self.marker.exists() or self.canonical.exists())

    def test_foreign_marker_voids_claim_and_replaces_nothing(self):
        marker, canonical = self.started(first_linked=True)
        inode = self.foreign(self.marker, b'held\n')
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'void')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
        self.assertEqual((self.marker.stat().st_ino, self.marker.read_bytes()), (inode, HELD))
        self.assertEqual((self.canonical.stat().st_ino, self.canonical.stat().st_nlink), (int(canonical['ino']), 1))

    def test_marker_only_claim_also_takes_the_claimed_hold_rollback(self):
        marker, canonical = self.started()
        self.assertTrue(self.w.publish(marker, 'marker', self.lock))
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'cleared')
        self.assertFalse(self.marker.exists() or self.canonical.exists() or self.claim_path.exists())

    def test_one_linked_and_one_foreign_path_voids(self):
        for linked in ('marker', 'canonical'):
            with self.subTest(linked=linked):
                self.setUp()
                marker, canonical = self.started()
                self.assertTrue(self.w.publish(marker if linked == 'marker' else canonical, linked, self.lock))
                self.foreign(self.canonical if linked == 'marker' else self.marker)
                self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'void')


class RealOwnerWitnessTest(unittest.TestCase):
    def test_witness_checks_the_real_file_owner_without_a_shim(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        layout(root)
        root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        stores, claims, lock, journal, w = opened(root_fd, os.getuid())
        for item in (lambda: os.close(journal.directory_fd), lock.release, claims.close, stores.close):
            self.addCleanup(item)
        marker, canonical = w.create_pins(lock)
        self.assertTrue(w.publish(marker, 'marker', lock) and w.publish(canonical, 'canonical', lock))
        self.assertTrue(w.witnessed(marker, 'marker') and w.witnessed(canonical, 'canonical'))
        self.assertFalse(w.witnessed(dict(marker, uid=os.getuid() + 1), 'marker'))
        self.assertFalse(w.valid(marker, canonical))
        self.assertEqual(w.collect(lock), sorted([marker['id'], canonical['id']]))
        self.assertEqual([(root / 'srv/trachuan/state' / path).stat().st_nlink for path in ('holds/deploy-hold', 'deploy-hold')], [1, 1])


@unittest.skipIf(os.getuid() == 0, 'needs a non-root test user')
class ForeignOwnerTest(unittest.TestCase):
    def test_every_store_refuses_paths_owned_by_another_user(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        layout(root)
        (root / 'run/trachuan-holds.lock').write_bytes(b'')
        (root / 'run/trachuan-holds.lock').chmod(0o600)
        root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        directories = {}
        for name, path in (('objects', 'var/lib/trachuan-deploy/ingress-objects'), ('pins', 'srv/trachuan/state/.deploy-hold-ownership'),
                           ('ledger', 'var/lib/trachuan-deploy')):
            directories[name] = os.open(root / path, os.O_RDONLY | os.O_DIRECTORY)
            self.addCleanup(os.close, directories[name])
        for owner in (0, os.getuid() + 1):
            calls = dict(site=lambda owner=owner: deploy_ingress_lock.Site(root_fd, owner),
                         lock=lambda owner=owner: deploy_ingress_lock.acquire(root_fd, owner, timeout=0),
                         stores=lambda owner=owner: deploy_ingress_objects.ProtectedStores(root_fd, owner),
                         objects=lambda owner=owner: deploy_ingress_objects.ObjectStore(directories['objects'], owner),
                         pins=lambda owner=owner: deploy_ingress_objects.PinStore(directories['pins'], owner),
                         directory=lambda owner=owner: deploy_ingress_files.open_directory(root_fd, deploy_ingress_claim.DIRECTORY, owner),
                         claim=lambda owner=owner: deploy_ingress_journal.PrivateFile(directories['ledger'], CLAIM, 4096, owner, 'claim'))
            for name, call in calls.items():
                with self.subTest(owner=owner, store=name), self.assertRaises(ValueError):
                    call()
        stores, claims, lock, journal, _ = opened(root_fd, os.getuid())
        for item in (stores.close, claims.close, lock.release, lambda: os.close(journal.directory_fd)):
            item()


if __name__ == '__main__':
    unittest.main()
