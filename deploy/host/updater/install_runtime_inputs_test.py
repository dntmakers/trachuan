import os
import unittest

from .ingress_install_fixture import InstallerCase
from .ingress_support_plan_test import snapshot


RUNTIME = ('provision-auth-runtime.sh', 'provision-auth-runtime.sql', 'auth-runtime-grants.sql')


class RuntimeInputsTest(InstallerCase):
    def refused(self):
        self.log.write_text('')
        before = snapshot(self.work)
        result = self.run_installer()
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.log.read_text(), '')
        self.assertEqual(snapshot(self.work), before)

    def stage(self, names=RUNTIME):
        for name in names:
            (self.source.parent / name).write_text(name)

    def installed(self):
        result = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_a_partial_set_is_refused_before_the_withdrawal(self):
        for kept in RUNTIME:
            with self.subTest(kept=kept):
                for name in RUNTIME:
                    (self.source.parent / name).unlink(missing_ok=True)
                self.stage((kept,))
                self.refused()

    def test_a_complete_set_installs_with_the_signed_modes(self):
        self.stage()
        self.installed()
        for name in RUNTIME:
            self.assertEqual((self.target / name).read_text(), name)
            self.assertEqual((self.target / name).stat().st_mode & 0o777, 0o755 if name.endswith('.sh') else 0o644)

    def test_an_absent_set_installs_where_none_was_ever_installed(self):
        self.installed()
        for name in RUNTIME:
            self.assertFalse((self.target / name).exists())

    def test_an_absent_set_is_refused_once_installed_and_never_falls_back(self):
        self.stage()
        self.installed()
        for name in RUNTIME:
            (self.source.parent / name).unlink()
        self.refused()
        for name in RUNTIME:
            self.assertEqual((self.target / name).read_text(), name)

    def test_a_replaced_set_is_installed_atomically_with_its_new_bytes(self):
        self.stage()
        self.installed()
        for name in RUNTIME:
            (self.source.parent / name).write_text(name + ' changed')
        self.installed()
        for name in RUNTIME:
            self.assertEqual((self.target / name).read_text(), name + ' changed')

    def test_a_linked_or_directory_bundle_file_is_refused_before_the_withdrawal(self):
        outside = self.work / 'outside'
        outside.mkdir()
        self.stage()
        for name in RUNTIME:
            path, kept = self.source.parent / name, outside / name
            path.rename(kept)
            path.symlink_to(kept)
            with self.subTest(source=name, form='link'):
                self.refused()
            path.unlink()
            path.mkdir()
            with self.subTest(source=name, form='directory'):
                self.refused()
            path.rmdir()
            kept.rename(path)
        self.installed()

    def test_a_directory_at_a_target_file_is_refused_before_the_withdrawal(self):
        self.stage()
        for name in RUNTIME:
            path = self.target / name
            path.mkdir(parents=True)
            with self.subTest(target=name):
                self.refused()
            path.rmdir()
        self.installed()

    def test_a_linked_target_file_is_refused_before_the_withdrawal(self):
        self.stage()
        self.installed()
        for name in RUNTIME:
            path, kept = self.target / name, self.work / (name + '.kept')
            path.rename(kept)
            path.symlink_to(kept)
            with self.subTest(target=name):
                self.refused()
            path.unlink()
            kept.rename(path)


if __name__ == '__main__':
    unittest.main()
