import errno
import os
from pathlib import Path
import stat
import tempfile
import unittest

from . import deploy_ingress_codec
from . import deploy_ingress_files


def metadata(info):
    return {'dev': str(info.st_dev), 'ino': str(info.st_ino), 'uid': info.st_uid, 'mode': info.st_mode}


class ClassifierTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        (self.root / 'plain').write_bytes(b'x')
        (self.root / 'link').symlink_to(self.root / 'plain')
        self.directory = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.directory)

    def classify(self, code, name):
        error = deploy_ingress_files.classify(OSError(code, os.strerror(code)), name, self.directory, 'thing')
        self.assertIsInstance(error, deploy_ingress_files.Unreadable)
        self.assertNotIsInstance(error, OSError)
        self.assertIsNone(error.data)
        return error

    def test_errno_table(self):
        table = ((errno.ELOOP, 'unsafe'), (errno.ENOTDIR, 'unsafe'), (errno.ENXIO, 'unsafe'), (errno.EISDIR, 'unsafe'),
                 (errno.EACCES, 'denied'), (errno.EPERM, 'denied'), (errno.EIO, 'io'), (errno.EBUSY, 'io'))
        expected = metadata(os.lstat(self.root / 'plain'))
        for code, reason in table:
            with self.subTest(errno=errno.errorcode[code]):
                error = self.classify(code, 'plain')
                self.assertEqual((error.reason, error.metadata), (reason, expected))
                self.assertEqual(error.fingerprint, deploy_ingress_codec.digest(expected))

    def test_symlink_is_unsafe_for_any_errno(self):
        expected = metadata(os.lstat(self.root / 'link'))
        self.assertTrue(stat.S_ISLNK(expected['mode']))
        for code in (errno.EIO, errno.EBUSY, errno.EACCES, errno.EPERM, errno.ENOSPC):
            with self.subTest(errno=errno.errorcode[code]):
                error = self.classify(code, 'link')
                self.assertEqual((error.reason, error.metadata), ('unsafe', expected))

    def test_unavailable_metadata_fingerprints_null(self):
        for code, reason in ((errno.EIO, 'io'), (errno.EACCES, 'denied'), (errno.ELOOP, 'unsafe')):
            with self.subTest(errno=errno.errorcode[code]):
                error = self.classify(code, 'absent')
                self.assertEqual((error.reason, error.metadata), (reason, None))
                self.assertEqual(error.fingerprint, deploy_ingress_codec.digest(None))


if __name__ == '__main__':
    unittest.main()
