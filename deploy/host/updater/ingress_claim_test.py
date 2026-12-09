import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_claim
from . import deploy_ingress_codec
from . import deploy_ingress_lock
from .ingress_store_vectors import claim_record, world
from .ingress_vectors import PIN_C, PIN_M


NAME = 'ingress-enable-claim.json'


def metadata(info):
    return {'dev': str(info.st_dev), 'ino': str(info.st_ino), 'uid': info.st_uid, 'mode': info.st_mode}


class ClaimFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.uid = os.getuid()
        self.directory = self.root / 'var/lib/trachuan-deploy'
        self.directory.mkdir(parents=True, mode=0o755)
        (self.root / 'run').mkdir(mode=0o755)
        self.path = self.directory / NAME
        self.root_fd = self.descriptor(self.root)
        self.site = deploy_ingress_lock.Site(self.root_fd, self.uid)
        self.addCleanup(self.site.close)
        self.lock = deploy_ingress_lock.acquire(self.root_fd, self.uid, timeout=0)
        self.addCleanup(self.lock.release)
        self.claims = deploy_ingress_claim.ClaimStore(self.root_fd, self.uid, site=self.site)
        self.addCleanup(self.claims.close)
        self.record = claim_record(PIN_M, PIN_C)

    def descriptor(self, path):
        fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, fd)
        return fd

    def seed(self, data, mode=0o600):
        self.path.write_bytes(data)
        self.path.chmod(mode)


class ClaimStoreTest(ClaimFixture):
    def test_absent_claim_reads_none_and_write_round_trips(self):
        self.assertIsNone(self.claims.read())
        self.assertIsNone(self.claims.load())
        self.claims.write(self.record, self.lock)
        info = self.path.lstat()
        self.assertEqual((stat.S_IFMT(info.st_mode), stat.S_IMODE(info.st_mode), info.st_nlink), (stat.S_IFREG, 0o600, 1))
        self.assertEqual(self.path.read_bytes(), self.record.raw)
        self.assertEqual(self.claims.read(), self.record.raw)
        self.assertEqual(self.claims.load().raw, self.record.raw)
        self.assertEqual(os.listdir(self.directory), [NAME])

    def test_write_is_create_only(self):
        self.claims.write(self.record, self.lock)
        other = claim_record(PIN_M, PIN_C, nonce='a' * 64)
        with mock.patch.object(os, 'rename', side_effect=AssertionError('rename')), \
                mock.patch.object(os, 'replace', side_effect=AssertionError('replace')):
            with self.assertRaises(deploy_ingress_claim.Exists):
                self.claims.write(other, self.lock)
        self.assertEqual(self.claims.read(), self.record.raw)
        self.assertEqual(os.listdir(self.directory), [NAME])
        self.path.unlink()
        self.path.symlink_to(self.root / 'absent')
        with self.assertRaises(deploy_ingress_claim.Exists):
            self.claims.write(other, self.lock)
        self.assertFalse((self.root / 'absent').exists())
        self.assertEqual(os.listdir(self.directory), [NAME])

    def test_write_syncs_file_then_parent(self):
        fsync, kinds = os.fsync, []

        def spy(descriptor):
            kinds.append('file' if stat.S_ISREG(os.fstat(descriptor).st_mode) else 'directory')
            return fsync(descriptor)

        with mock.patch.object(deploy_ingress_claim.os, 'fsync', side_effect=spy):
            self.claims.write(self.record, self.lock)
        self.assertEqual(kinds, ['file', 'directory'])
        kinds.clear()
        with mock.patch.object(deploy_ingress_claim.os, 'fsync', side_effect=spy):
            self.assertTrue(self.claims.delete(self.lock))
        self.assertEqual(kinds, ['directory'])
        self.assertFalse(self.path.exists())
        self.assertFalse(self.claims.delete(self.lock))

    def test_unsafe_claim_files_use_ledger_reasons(self):
        victim = self.root / 'victim'
        victim.write_bytes(self.record.raw)
        cases = (('mode', 'unsafe', lambda: self.seed(self.record.raw, 0o644)),
                 ('symlink', 'unsafe', lambda: self.path.symlink_to(victim)),
                 ('directory', 'unsafe', lambda: self.path.mkdir(mode=0o700)),
                 ('fifo', 'unsafe', lambda: os.mkfifo(self.path, 0o600)),
                 ('oversize', 'oversize', lambda: self.seed(b'x' * 4097)))
        for label, reason, make in cases:
            with self.subTest(label):
                make()
                expected = metadata(os.lstat(self.path))
                for read in (self.claims.read, self.claims.load):
                    with self.assertRaises(deploy_ingress_claim.Unreadable) as caught:
                        read()
                    self.assertEqual((caught.exception.reason, caught.exception.metadata, caught.exception.data),
                                     (reason, expected, None))
                self.assertEqual(victim.read_bytes(), self.record.raw)
                if self.path.is_dir() and not self.path.is_symlink():
                    self.path.rmdir()
                else:
                    self.path.unlink()

    def test_empty_or_malformed_claim_is_corrupt(self):
        for data in (b'', b'{}\n', b'\xff', world().committed.raw):
            with self.subTest(data=data[:8]):
                self.seed(data)
                with self.assertRaises(deploy_ingress_claim.Unreadable) as caught:
                    self.claims.load()
                self.assertEqual((caught.exception.reason, caught.exception.data), ('corrupt', data))
        self.seed(b'{}\n')
        self.assertEqual(self.claims.read(), b'{}\n')

    def test_mutations_require_lock_and_claim_record(self):
        guards = [mock.patch.object(os, name, side_effect=AssertionError(name)) for name in ('open', 'rename', 'link', 'unlink', 'fsync')]
        ledger = world().committed
        for call in (lambda: self.claims.write(ledger, self.lock), lambda: self.claims.write(self.record.raw, self.lock),
                     lambda: self.claims.write(self.record, None), lambda: self.claims.delete(None),
                     lambda: self.claims.write(self.record, 3)):
            for guard in guards:
                guard.start()
            try:
                with self.assertRaises(ValueError) as caught:
                    call()
            finally:
                for guard in guards:
                    guard.stop()
            self.assertNotIsInstance(caught.exception, AssertionError)
        self.assertFalse(self.path.exists())

    def test_ancestors_are_validated(self):
        self.directory.rename(self.root / 'var/lib/real')
        self.directory.symlink_to(self.root / 'var/lib/real')
        with self.assertRaises(deploy_ingress_claim.Unreadable) as caught:
            deploy_ingress_claim.ClaimStore(self.root_fd, self.uid, site=self.site)
        self.assertEqual(caught.exception.reason, 'unsafe')
        self.directory.unlink()
        (self.root / 'var/lib/real').rename(self.directory)
        (self.root / 'var/lib').chmod(0o777)
        with self.assertRaises(ValueError):
            deploy_ingress_claim.ClaimStore(self.root_fd, self.uid, site=self.site)
        (self.root / 'var/lib').chmod(0o755)
        with self.assertRaises(ValueError):
            deploy_ingress_claim.ClaimStore(self.root_fd, self.uid, site=None)

    def test_closed_store_refuses(self):
        self.claims.write(self.record, self.lock)
        self.claims.close()
        for call in (self.claims.read, self.claims.load, lambda: self.claims.write(self.record, self.lock),
                     lambda: self.claims.delete(self.lock)):
            with self.assertRaises(ValueError):
                call()
        self.assertEqual(self.path.read_bytes(), self.record.raw)

    def test_decoded_claim_uses_codec(self):
        self.claims.write(self.record, self.lock)
        loaded = self.claims.load()
        self.assertEqual((loaded.kind, loaded.value()), ('EnableClaim', deploy_ingress_codec.decode('EnableClaim', self.record.raw).value()))


if __name__ == '__main__':
    unittest.main()
