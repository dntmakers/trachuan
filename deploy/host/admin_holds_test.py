import importlib.util
import os
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import patch


SCRIPT = Path(__file__).with_name('ingress-hold.py')


class HoldsTest(unittest.TestCase):
    def setUp(self):
        self.assertTrue(SCRIPT.is_file(), 'hold helper must be installed from the bundle')
        spec = importlib.util.spec_from_file_location('ingress_hold', SCRIPT)
        self.holds = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.holds)
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.state = self.root / 'state'
        self.state.mkdir()
        self.markers = self.state / 'holds'
        self.markers.mkdir(mode=0o755)
        self.lock = self.root / 'holds.lock'
        self.manager = self.holds.Holds(self.state, self.lock, os.getuid())

    def test_set_and_clear_keep_marker_and_canonical_in_sync(self):
        for name, canonical in [('operator', 'admin-hold'), ('restore', 'restore-hold'), ('deploy', 'deploy-hold')]:
            with self.subTest(name=name):
                self.manager.set_hold(name)
                self.manager.set_hold(name)
                self.assertEqual((self.markers / (name + '-hold')).read_bytes(), b'held\n')
                self.assertTrue((self.state / canonical).is_file())
                self.assertEqual(self.manager.check(), 75)
                self.manager.clear_hold(name)
                self.manager.clear_hold(name)
                self.assertFalse((self.markers / (name + '-hold')).exists())
                self.assertFalse((self.state / canonical).exists())
                self.assertEqual(self.manager.check(), 0)

    def test_reconcile_finishes_crashed_transitions(self):
        marker = self.markers / 'operator-hold'
        canonical = self.state / 'admin-hold'
        canonical.write_bytes(b'operator hold\n')
        self.manager.reconcile()
        self.assertEqual(marker.read_bytes(), b'held\n')
        canonical.unlink()
        self.manager.reconcile()
        self.assertTrue(canonical.is_file())
        marker.write_bytes(b'clearing\n')
        self.manager.reconcile()
        self.assertFalse(marker.exists())
        self.assertFalse(canonical.exists())

    def test_reconcile_recovers_interrupted_set_and_clear(self):
        marker = self.markers / 'operator-hold'
        canonical = self.state / 'admin-hold'
        real_atomic = self.holds.atomic
        def interrupted_atomic(path, content):
            if path == canonical:
                raise OSError('interrupted')
            real_atomic(path, content)
        with patch.object(self.holds, 'atomic', side_effect=interrupted_atomic):
            with self.assertRaises(OSError):
                self.manager.set_hold('operator')
        self.assertEqual(marker.read_bytes(), b'held\n')
        self.assertFalse(canonical.exists())
        self.manager.reconcile()
        self.assertTrue(canonical.exists())
        real_remove = self.holds.remove
        def interrupted_remove(path):
            if path == canonical:
                raise OSError('interrupted')
            real_remove(path)
        with patch.object(self.holds, 'remove', side_effect=interrupted_remove):
            with self.assertRaises(OSError):
                self.manager.clear_hold('operator')
        self.assertEqual(marker.read_bytes(), b'clearing\n')
        self.assertTrue(canonical.exists())
        self.manager.reconcile()
        self.assertFalse(canonical.exists())
        self.assertFalse(marker.exists())
        self.manager.set_hold('operator')
        def interrupt_marker_unlink(path):
            if path == marker:
                raise OSError('interrupted')
            real_remove(path)
        with patch.object(self.holds, 'remove', side_effect=interrupt_marker_unlink):
            with self.assertRaises(OSError):
                self.manager.clear_hold('operator')
        self.assertFalse(canonical.exists())
        self.assertEqual(marker.read_bytes(), b'clearing\n')
        self.manager.reconcile()
        self.assertFalse(marker.exists())

    def test_check_rejects_invalid_or_missing_marker_state(self):
        marker = self.markers / 'operator-hold'
        marker.write_bytes(b'broken\n')
        self.assertEqual(self.manager.check(), 255)
        marker.unlink()
        marker.symlink_to(self.state / 'missing')
        self.assertEqual(self.manager.check(), 255)
        marker.unlink()
        (self.markers / 'unknown').write_bytes(b'held\n')
        self.assertEqual(self.manager.check(), 255)
        (self.markers / 'unknown').unlink()
        self.markers.chmod(0o777)
        self.assertEqual(self.manager.check(), 255)
        self.markers.chmod(0o755)
        self.markers.rmdir()
        self.assertEqual(self.manager.check(), 255)

    def test_reconcile_refuses_invalid_canonical_and_marker(self):
        canonical = self.state / 'admin-hold'
        canonical.symlink_to(self.root / 'outside')
        with self.assertRaises((ValueError, OSError)):
            self.manager.reconcile()
        canonical.unlink()
        marker = self.markers / 'restore-hold'
        marker.write_bytes(b'invalid\n')
        with self.assertRaises(ValueError):
            self.manager.reconcile()

    def test_emergency_hold_does_not_acquire_deploy_lock(self):
        import fcntl
        deploy_lock = self.root / 'deploy.lock'
        with deploy_lock.open('w') as handle:
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self.manager.set_hold('operator')
        self.assertEqual(self.manager.check(), 75)

    def test_concurrent_reconcile_preserves_operator_hold(self):
        entered, release = threading.Event(), threading.Event()
        real_atomic = self.holds.atomic
        failures = []
        def paused_atomic(path, content):
            real_atomic(path, content)
            if path == self.markers / 'operator-hold':
                entered.set()
                if not release.wait(5):
                    raise RuntimeError('test stalled')
        def run(action):
            try:
                action()
            except Exception as error:
                failures.append(error)
        with patch.object(self.holds, 'atomic', side_effect=paused_atomic):
            setter = threading.Thread(target=run, args=(lambda: self.manager.set_hold('operator'),))
            setter.start()
            self.assertTrue(entered.wait(5))
            reconciler = threading.Thread(target=run, args=(self.manager.reconcile,))
            reconciler.start()
            release.set()
            setter.join(5)
            reconciler.join(5)
            self.assertFalse(setter.is_alive())
            self.assertFalse(reconciler.is_alive())
        self.assertEqual(failures, [])
        self.assertEqual((self.markers / 'operator-hold').read_bytes(), b'held\n')
        self.assertTrue((self.state / 'admin-hold').exists())

    def test_private_pending_transition_preserves_hold_until_commit(self):
        marker = self.markers / 'portal-secret-hold'
        pending = self.root / 'pending'
        self.manager.set_private('portal-secret', lambda: pending.write_bytes(b'pending'))
        self.assertEqual(marker.read_bytes(), b'held\n')
        self.assertTrue(pending.exists())
        def fail():
            raise RuntimeError('interrupted')
        with self.assertRaises(RuntimeError):
            self.manager.clear_private('portal-secret', fail)
        self.assertEqual(marker.read_bytes(), b'clearing\n')
        self.assertEqual(self.manager.check(), 75)
        self.manager.clear_private('portal-secret', pending.unlink)
        self.assertFalse(marker.exists())
        self.assertFalse(pending.exists())

    def test_private_markers_fail_closed(self):
        for name in ('portal-secret-hold', 'connector-secret-hold'):
            marker = self.markers / name
            marker.write_bytes(b'held\n')
            self.assertEqual(self.manager.check(), 75)
            marker.unlink()


if __name__ == '__main__':
    unittest.main()
