import fcntl
import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest

from . import deploy_ingress_deploy_lock as deploy_lock


class DeployLockTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        (self.root / 'run').mkdir(mode=0o755)
        self.path = self.root / 'run/trachuan-deploy.lock'
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.owner = os.getuid()

    def lock(self, environ=None):
        return deploy_lock.held(self.root_fd, self.owner, environ={} if environ is None else environ)

    def parent(self):
        fd = os.open(self.path, os.O_RDWR | os.O_CREAT, 0o600)
        os.chmod(self.path, 0o600)
        self.addCleanup(os.close, fd)
        return fd

    def busy(self):
        probe = os.open(self.path, os.O_RDWR)
        try:
            fcntl.flock(probe, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return True
        finally:
            os.close(probe)
        return False

    def test_without_variable_opens_and_flocks_the_path(self):
        with self.lock():
            self.assertTrue(self.busy())
        self.assertFalse(self.busy())
        self.assertEqual(os.stat(self.path).st_mode & 0o777, 0o600)

    def test_without_variable_fails_on_busy(self):
        fd = self.parent()
        fcntl.flock(fd, fcntl.LOCK_EX)
        with self.assertRaises(deploy_lock.Busy):
            with self.lock():
                pass

    def test_inherited_descriptor_is_reused_and_left_held(self):
        fd = self.parent()
        fcntl.flock(fd, fcntl.LOCK_EX)
        with self.lock({deploy_lock.ENV: str(fd)}):
            self.assertTrue(self.busy())
        self.assertTrue(self.busy())
        os.fstat(fd)

    def test_inherited_descriptor_with_a_foreign_holder_is_busy(self):
        fd = self.parent()
        other = os.open(self.path, os.O_RDWR)
        self.addCleanup(os.close, other)
        fcntl.flock(other, fcntl.LOCK_EX)
        with self.assertRaises(deploy_lock.Busy):
            with self.lock({deploy_lock.ENV: str(fd)}):
                pass

    def test_inherited_descriptor_must_be_the_lock_file(self):
        self.parent()
        stray = self.root / 'other'
        stray.write_bytes(b'')
        stray.chmod(0o600)
        fd = os.open(stray, os.O_RDWR)
        self.addCleanup(os.close, fd)
        for value in (str(fd), 'x1', '', '-1', '99999'):
            with self.subTest(value=value), self.assertRaises(deploy_lock.DeployLockError):
                with self.lock({deploy_lock.ENV: value}):
                    pass

    def test_held_yields_the_descriptor_it_holds(self):
        with self.lock() as fd:
            self.assertEqual(os.fstat(fd).st_ino, os.stat(self.path).st_ino)
        parent = self.parent()
        fcntl.flock(parent, fcntl.LOCK_EX)
        with self.lock({deploy_lock.ENV: str(parent)}) as fd:
            self.assertEqual(fd, parent)

    def test_the_updater_takes_the_lock_through_the_same_checks(self):
        paths = SimpleNamespace(root=self.root, trusted_owner=self.owner)
        fd = self.parent()
        fcntl.flock(fd, fcntl.LOCK_EX)
        with self.assertRaises(deploy_lock.Busy):
            with deploy_lock.deploy_lock(paths):
                pass
        fcntl.flock(fd, fcntl.LOCK_UN)
        with deploy_lock.deploy_lock(paths) as held:
            self.assertTrue(self.busy())
            self.assertEqual(os.fstat(held).st_ino, os.stat(self.path).st_ino)
        self.assertFalse(self.busy())
        os.chmod(self.path, 0o644)
        with self.assertRaisesRegex(deploy_lock.DeployLockError, '^unsafe deploy lock$'):
            with deploy_lock.deploy_lock(paths):
                pass
        self.assertFalse(self.busy())

    def test_an_inherited_lock_on_a_standard_stream_is_refused(self):
        fd = self.parent()
        fcntl.flock(fd, fcntl.LOCK_EX)
        for stream in (0, 1, 2):
            saved = os.dup(stream)
            try:
                os.dup2(fd, stream)
                for value in (str(stream), '0' + str(stream)):
                    with self.subTest(value=value), self.assertRaisesRegex(deploy_lock.DeployLockError, 'invalid'):
                        with self.lock({deploy_lock.ENV: value}):
                            pass
            finally:
                os.dup2(saved, stream)
                os.close(saved)

    def test_an_inherited_value_bash_would_refuse_is_refused(self):
        fd = self.parent()
        fcntl.flock(fd, fcntl.LOCK_EX)
        spare = os.dup(fd)
        self.addCleanup(os.close, spare)
        for value in ('0' + str(fd), '00' + str(spare), '+' + str(fd), ' ' + str(fd), str(fd) + '\n'):
            with self.subTest(value=value), self.assertRaisesRegex(deploy_lock.DeployLockError, '^invalid inherited'):
                with self.lock({deploy_lock.ENV: value}):
                    pass
        for value in ('99999999999999999999', str(2 ** 63)):
            with self.subTest(value=value), self.assertRaisesRegex(deploy_lock.DeployLockError,
                                                                   '^inherited deploy lock unavailable$'):
                with self.lock({deploy_lock.ENV: value}):
                    pass
        with self.lock({deploy_lock.ENV: str(fd)}) as held:
            self.assertEqual(held, fd)

    def test_unsafe_lock_file_is_refused(self):
        fd = self.parent()
        os.chmod(self.path, 0o644)
        for environ in ({}, {deploy_lock.ENV: str(fd)}):
            with self.subTest(environ=environ), self.assertRaises(deploy_lock.DeployLockError):
                with self.lock(environ):
                    pass
        os.chmod(self.path, 0o600)
        target = self.root / 'target'
        self.path.rename(target)
        self.path.symlink_to(target)
        with self.assertRaises((deploy_lock.DeployLockError, OSError)):
            with self.lock():
                pass


if __name__ == '__main__':
    unittest.main()
