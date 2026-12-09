import os
from pathlib import Path
import tempfile
import unittest

from . import deploy_ingress_attempt as attempt
from . import deploy_ingress_codec as codec
from . import deploy_ingress_lock
from .deploy_ingress_files import Unreadable


A, S = 'a' * 64, 'e' * 64


class AttemptCodecTest(unittest.TestCase):
    def test_closed_schema_and_bound(self):
        record = attempt.build_attempt(A, S)
        self.assertEqual(record.value(), dict(version=1, manifest=A, selection=S))
        self.assertEqual(record.raw, codec.canonical(record.value()) + b'\n')
        self.assertEqual(codec.decode('EnableAttempt', b'{ "version":1, "manifest":"%s", "selection":"%s" }\n'
                                      % (A.encode(), S.encode())).raw, record.raw)
        for raw in (b'{"version":2,"manifest":"%s","selection":"%s"}\n' % (A.encode(), S.encode()),
                    b'{"version":1,"manifest":"%s"}\n' % A.encode(),
                    b'{"version":1,"manifest":"%s","selection":"%s","extra":1}\n' % (A.encode(), S.encode()),
                    b'{"version":1,"manifest":"A","selection":"%s"}\n' % S.encode(),
                    b'{"version":1,"version":1,"manifest":"%s","selection":"%s"}\n' % (A.encode(), S.encode()),
                    record.raw[:-1] + b' ' * 4096 + b'\n'):
            with self.subTest(raw=raw[:40]), self.assertRaises(codec.Invalid):
                codec.decode('EnableAttempt', raw)


class AttemptStoreTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        self.directory = self.root / 'var/lib/trachuan-deploy'
        self.directory.mkdir(parents=True, mode=0o700)
        (self.root / 'run').mkdir(mode=0o755)
        self.owner = os.getuid()
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.site = deploy_ingress_lock.Site(self.root_fd, self.owner)
        self.addCleanup(self.site.close)
        self.store = attempt.AttemptStore(self.root_fd, self.owner, site=self.site)
        self.addCleanup(self.store.close)
        self.path = self.directory / 'ingress-enable-attempt.json'

    def lock(self):
        lock = deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0)
        self.addCleanup(lock.release)
        return lock

    def test_create_only_round_trip_and_delete(self):
        self.assertIsNone(self.store.load())
        lock = self.lock()
        record = attempt.build_attempt(A, S)
        self.store.create(record, lock)
        self.assertEqual((self.path.read_bytes(), self.path.stat().st_mode & 0o777), (record.raw, 0o600))
        self.assertEqual(self.store.load().raw, record.raw)
        with self.assertRaises(attempt.Exists):
            self.store.create(attempt.build_attempt(S, A), lock)
        self.assertEqual(self.path.read_bytes(), record.raw)
        self.assertTrue(self.store.delete(lock))
        self.assertFalse(self.store.delete(lock))
        self.assertIsNone(self.store.load())

    def test_writes_need_the_holds_lock(self):
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.store.create(attempt.build_attempt(A, S), None)
        self.assertFalse(self.path.exists())
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.store.delete(None)
        with self.assertRaises(ValueError):
            self.store.create(codec.build('BootElection', dict(version=1, boot='0' * 32, projection=A, mode='legacy')),
                              self.lock())

    def test_unreadable_reasons_match_the_claim_store(self):
        for label, data, mode, reason in (('malformed', b'{}\n', 0o600, 'corrupt'), ('empty', b'', 0o600, 'corrupt'),
                                          ('mode', attempt.build_attempt(A, S).raw, 0o644, 'unsafe'),
                                          ('oversize', b' ' * 5000, 0o600, 'oversize')):
            with self.subTest(label):
                self.path.write_bytes(data)
                self.path.chmod(mode)
                with self.assertRaises(Unreadable) as caught:
                    self.store.load()
                self.assertEqual(caught.exception.reason, reason)
        self.path.unlink()
        self.path.symlink_to(self.root / 'elsewhere')
        with self.assertRaises(Unreadable) as caught:
            self.store.load()
        self.assertEqual(caught.exception.reason, 'unsafe')

    def test_present_is_true_for_any_entry(self):
        self.assertFalse(attempt.present(self.store))
        self.path.write_bytes(b'garbage')
        self.path.chmod(0o600)
        self.assertTrue(attempt.present(self.store))
        self.path.chmod(0o644)
        self.assertTrue(attempt.present(self.store))


if __name__ == '__main__':
    unittest.main()
