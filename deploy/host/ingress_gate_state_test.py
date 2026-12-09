import os
import unittest

from ingress_gate_test import GateHost


class GateStateAncestorTest(unittest.TestCase):
    def setUp(self):
        self.host = GateHost(self)
        self.host.ready()

    def test_writable_or_foreign_state_ancestor_is_invalid(self):
        self.assertEqual(self.host.caddy(), 0)
        for path in (self.host.root, self.host.root / 'srv', self.host.root / 'srv/trachuan', self.host.state):
            with self.subTest(path=path.name or '/'):
                mode = path.stat().st_mode & 0o777
                path.chmod(mode | 0o002)
                self.assertEqual(self.host.caddy(), 255)
                path.chmod(mode)
                with self.host.foreign(path):
                    self.assertEqual(self.host.caddy(), 255)
        self.assertEqual(self.host.caddy(), 0)

    def test_symlinked_state_ancestor_is_invalid(self):
        real = self.host.root / 'real-trachuan'
        (self.host.root / 'srv/trachuan').rename(real)
        (self.host.root / 'srv/trachuan').symlink_to(real)
        self.assertEqual(self.host.caddy(), 255)

    @unittest.skipIf(os.getuid() == 0, 'needs a non-root test user')
    def test_search_only_ancestors_still_decide(self):
        legacy = self.host.caddy()
        self.assertEqual(legacy, 0)
        for path in (self.host.state, self.host.root / 'srv/trachuan', self.host.root / 'usr/local', self.host.root / 'run'):
            with self.subTest(path=path.name):
                mode = path.stat().st_mode & 0o777
                path.chmod(0o311)
                self.addCleanup(path.chmod, mode)
                with self.assertRaises(PermissionError):
                    os.open(path, os.O_RDONLY | os.O_DIRECTORY)
                self.assertEqual(self.host.caddy(), 0)
                (self.host.state / 'deploy-hold').write_bytes(b'held\n')
                self.assertEqual(self.host.caddy(), 75)
                (self.host.state / 'deploy-hold').unlink()
                path.chmod(mode)

    def test_canonical_reports_presence_explicitly(self):
        gate = self.host.gate()
        self.assertIs(gate.canonical('deploy-hold', 'restore-hold'), False)
        (self.host.state / 'restore-hold').write_bytes(b'')
        self.assertIs(gate.canonical('deploy-hold', 'restore-hold'), True)
        (self.host.state / 'deploy-hold').symlink_to(self.host.root / 'missing')
        self.assertIs(gate.canonical('deploy-hold'), True)


if __name__ == '__main__':
    unittest.main()
