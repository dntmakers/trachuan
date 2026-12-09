import importlib.util
import os
from pathlib import Path
import tempfile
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
        self.root = Path(os.path.realpath(self.temp.name))
        self.state = self.root / 'srv/trachuan/state'
        self.state.mkdir(parents=True)
        for path in (self.root / 'srv', self.root / 'srv/trachuan', self.state):
            path.chmod(0o755)
        self.markers = self.state / 'holds'
        self.markers.mkdir(mode=0o755)
        self.lock = self.root / 'holds.lock'
        self.manager = self.holds.Holds(self.state, self.lock, os.getuid(), self.root.stat().st_gid)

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

    def test_private_markers_fail_closed(self):
        for name in ('portal-secret-hold', 'connector-secret-hold'):
            marker = self.markers / name
            marker.write_bytes(b'held\n')
            self.assertEqual(self.manager.check(), 75)
            marker.unlink()


    def test_helper_accepts_only_the_gate_actions_even_as_root(self):
        self.assertEqual({name for name in ('set_hold', 'clear_hold', 'set_private', 'clear_private', 'reconcile', 'locked',
                                            'paths') if hasattr(self.manager, name)}, set())
        for name in ('atomic', 'remove', 'sync_dir'):
            self.assertFalse(hasattr(self.holds, name))
        (self.state / 'admin-hold').write_bytes(b'held\n')
        before = sorted(p.name for p in self.markers.iterdir())
        with patch.object(self.holds.os, 'geteuid', return_value=0):
            for args in (['reconcile'], ['set', 'deploy'], ['clear', 'deploy'], ['set-private', 'portal-secret'],
                         ['clear-private', 'portal-secret']):
                with self.subTest(args=args):
                    self.assertEqual(self.holds.main(args, holds=lambda: self.manager), 255)
        self.assertEqual(sorted(p.name for p in self.markers.iterdir()), before)
        self.assertEqual(self.holds.main(['check'], holds=lambda: self.manager), 0)


if __name__ == '__main__':
    unittest.main()
