import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from updater import deploy_ingress_bootstrap as bootstrap
from updater import deploy_mode
from updater.deploy_run import Updater
from updater.deploy_store import Paths


class ModeFileTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.paths = Paths(Path(os.path.realpath(temporary.name)))
        self.paths.mode.parent.mkdir(parents=True)
        self.paths.trusted_owner = os.getuid()

    def write(self, data, mode=0o644):
        self.paths.mode.write_bytes(data)
        self.paths.mode.chmod(mode)

    def updater_mode(self):
        updater = Updater.__new__(Updater)
        updater.paths = self.paths
        try:
            return updater.mode()
        except ValueError as error:
            self.assertEqual(str(error), deploy_mode.CONFIGURATION)
            return None

    def test_one_rule_decides_the_run_and_the_bootstrap_next_step(self):
        def symlink():
            target = self.paths.mode.with_name('real-mode')
            target.write_bytes(b'verify\n')
            target.chmod(0o644)
            self.paths.mode.symlink_to(target)

        def other_owner():
            self.write(b'verify\n')
            self.paths.trusted_owner += 1
        cases = (('verify', lambda: self.write(b'verify\n'), 'verify'),
                 ('activate', lambda: self.write(b'activate\n'), 'activate'),
                 ('surrounding space', lambda: self.write(b' verify \n'), 'verify'),
                 ('missing', lambda: None, None),
                 ('group writable', lambda: self.write(b'verify\n', 0o664), None),
                 ('private', lambda: self.write(b'verify\n', 0o600), None),
                 ('other owner', other_owner, None),
                 ('symlink', symlink, None),
                 ('directory', lambda: self.paths.mode.mkdir(), None),
                 ('junk', lambda: self.write(b'verify\njunk\n'), None),
                 ('unknown mode', lambda: self.write(b'bootstrap\n'), None),
                 ('empty', lambda: self.write(b''), None))
        for label, prepare, expected in cases:
            with self.subTest(label):
                self.setUp()
                prepare()
                self.assertEqual(self.updater_mode(), expected)
                self.assertEqual(bootstrap.runnable(self.paths, object()), expected is not None)
                self.assertFalse(bootstrap.runnable(self.paths, None))

    def test_an_interrupted_read_stays_an_interruption(self):
        self.write(b'verify\n')
        with mock.patch.object(Path, 'read_text', side_effect=InterruptedError('interrupted')):
            with self.assertRaises(InterruptedError):
                deploy_mode.read_mode(self.paths)


if __name__ == '__main__':
    unittest.main()
