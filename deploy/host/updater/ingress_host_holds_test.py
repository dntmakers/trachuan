import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from . import deploy_host_holds
from . import deploy_ingress_lock
from .deploy_store import Paths
from .ingress_projection_test import selection


HELD, LEGACY = b'held\n', b'deployment held\n'


class HostHoldsTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.paths = Paths(Path(os.path.realpath(temporary.name)))
        self.paths.trusted_owner = os.getuid()
        self.paths.trusted_group = self.paths.root.stat().st_gid
        self.markers = self.paths.holds_state / 'holds'
        self.markers.mkdir(parents=True)
        self.markers.chmod(0o755)
        self.paths.holds_lock.parent.mkdir()
        self.paths.state.mkdir(parents=True, mode=0o700)
        self.holds = deploy_host_holds.HostHolds(self.paths)
        self.marker = self.markers / 'deploy-hold'
        self.canonical = self.paths.holds_state / 'deploy-hold'
        self.projection = self.paths.holds_state / 'ingress-capability.json'

    def write(self, path, data):
        path.write_bytes(data)
        path.chmod(0o644)

    def test_set_clear_and_check(self):
        self.holds.set_hold('operator')
        self.assertEqual(self.holds.check(), 75)
        self.assertTrue(self.holds.operator_held())
        self.holds.clear_hold('operator')
        self.assertEqual((self.holds.check(), self.holds.operator_held()), (0, False))
        self.write(self.markers / 'stray', HELD)
        self.assertEqual(self.holds.check(), 255)

    def test_private_markers_and_callbacks(self):
        calls = []
        self.holds.set_private('portal-secret', lambda: calls.append('recorded'))
        self.assertEqual(self.holds.marker('portal-secret'), HELD)
        self.holds.clear_private('portal-secret', lambda: calls.append('finished'))
        self.assertIsNone(self.holds.marker('portal-secret'))
        self.assertEqual(calls, ['recorded', 'finished'])

    def test_observe_reports_identities(self):
        self.holds.set_hold('deploy')
        seen = self.holds.observe('deploy')
        self.assertEqual((seen['marker'], seen['canonical']), (HELD, HELD))
        self.assertEqual(seen['canonical_id'], (self.canonical.stat().st_dev, self.canonical.stat().st_ino))

    def test_reconcile_uses_the_current_projection_row(self):
        for record, expected in ((None, (None, None)), (selection(), (None, None)),
                                 (selection(mode='blocked', floor='9'), (HELD, HELD))):
            with self.subTest(record=record and record.value()['mode']):
                if self.projection.exists():
                    self.projection.unlink()
                if record is not None:
                    self.write(self.projection, record.raw)
                for path in (self.marker, self.canonical):
                    if path.exists():
                        path.unlink()
                self.write(self.marker, HELD)
                self.holds.reconcile()
                self.assertEqual(tuple(p.read_bytes() if p.exists() else None for p in (self.marker, self.canonical)),
                                 expected)
        self.canonical.unlink()
        self.marker.unlink()
        self.write(self.canonical, LEGACY)
        self.holds.reconcile()
        self.assertEqual(self.marker.read_bytes(), HELD)

    def test_unreadable_projection_closes_then_fails(self):
        self.write(self.projection, b'{}\n')
        self.write(self.canonical, LEGACY)
        with self.assertRaises(ValueError):
            self.holds.reconcile()
        self.assertEqual(self.marker.read_bytes(), HELD)

    def test_busy_holds_lock_is_bounded(self):
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        lock = deploy_ingress_lock.acquire(root_fd, self.paths.trusted_owner, timeout=0)
        self.addCleanup(lock.release)
        with mock.patch.object(deploy_host_holds, 'HOLDS_WAIT', 0), self.assertRaises(deploy_ingress_lock.Busy):
            self.holds.set_hold('deploy')
        self.assertFalse(self.marker.exists())

    def test_descriptors_are_released(self):
        before = len(os.listdir('/dev/fd'))
        self.holds.set_hold('deploy')
        self.holds.check()
        self.holds.observe('deploy')
        self.holds.reconcile()
        self.assertEqual(len(os.listdir('/dev/fd')), before)


if __name__ == '__main__':
    unittest.main()
