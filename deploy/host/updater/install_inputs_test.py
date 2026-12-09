import os
import shutil
import unittest

from .ingress_install_fixture import InstallerCase
from .ingress_support_plan_test import snapshot


PROVISION = ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf')


class InputRefusalTest(InstallerCase):
    def refused_before_withdrawal(self, target=None, cwd=None):
        self.log.write_text('')
        before = snapshot(self.work)
        result = self.run_installer(target, cwd=cwd)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.log.read_text(), '')
        self.assertEqual(snapshot(self.work), before)

    def installed(self):
        result = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stderr)
        return (self.target / 'updater').resolve()

    def test_a_target_that_is_not_a_directory_is_refused_before_the_withdrawal(self):
        for path in (self.target, self.target / 'updaters'):
            with self.subTest(path=path.name):
                path.parent.mkdir(exist_ok=True)
                path.write_text('')
                self.refused_before_withdrawal()
                path.unlink()

    def test_a_target_path_that_is_not_canonical_is_refused_before_the_withdrawal(self):
        self.target.mkdir()
        link = self.work / 'link'
        link.symlink_to(self.target)
        for target in (str(link) + '/', str(link) + '//', str(link) + '/.', str(self.target) + '/', str(self.work) + '//libexec',
                       str(self.work) + '/./libexec', str(self.target) + '/..', str(self.work / 'link/../libexec'), 'libexec', '',
                       str(self.work) + '/.', str(self.target) + '/sub/../libexec', str(self.work) + '/lib\nexec',
                       str(self.work) + '/lib\texec', str(self.work) + '/libexec\n', str(self.work) + '/lib\x7fexec'):
            with self.subTest(target=target):
                self.refused_before_withdrawal(target, cwd=self.work)

    def test_a_linked_target_or_updaters_directory_is_refused_before_the_withdrawal(self):
        elsewhere = self.work / 'elsewhere'
        elsewhere.mkdir()
        self.target.symlink_to(elsewhere)
        self.refused_before_withdrawal()
        self.target.unlink()
        self.target.mkdir()
        (self.target / 'updaters').symlink_to(elsewhere)
        self.refused_before_withdrawal()

    def test_a_linked_ancestor_of_the_target_is_refused_before_the_withdrawal(self):
        real = self.work / 'real'
        (real / 'nested/libexec').mkdir(parents=True)
        (self.work / 'alias').symlink_to(real)
        for target in ('alias/libexec', 'alias/nested/libexec', 'alias/nested/missing/libexec'):
            with self.subTest(target=target):
                self.refused_before_withdrawal(str(self.work / target))
        self.assertEqual(self.run_installer(str(real / 'nested/libexec')).returncode, 0)

    def test_a_file_ancestor_of_the_target_is_refused_before_the_withdrawal(self):
        (self.work / 'plain').write_text('')
        for target in ('plain/libexec', 'plain/nested/libexec'):
            with self.subTest(target=target):
                self.refused_before_withdrawal(str(self.work / target))

    def test_a_linked_or_directory_bundle_provision_file_is_refused_before_the_withdrawal(self):
        outside = self.work / 'outside'
        outside.mkdir()
        for name in PROVISION:
            (self.source.parent / name).write_text(name)
        for name in PROVISION:
            path, kept = self.source.parent / name, outside / name
            path.rename(kept)
            path.symlink_to(kept)
            with self.subTest(source=name, form='link'):
                self.refused_before_withdrawal()
            path.unlink()
            path.mkdir()
            with self.subTest(source=name, form='directory'):
                self.refused_before_withdrawal()
            path.rmdir()
            kept.rename(path)
        self.installed()

    def test_stale_entries_from_a_killed_run_are_removed_by_the_next_install(self):
        outside = self.work / 'outside'
        (outside / 'kept').mkdir(parents=True)
        (self.target / 'updaters/.staging.dir/updater').mkdir(parents=True)
        (self.target / 'updaters/.staging.file').write_text('')
        (self.target / 'updaters/.staging.link').symlink_to(outside)
        (self.target / '.updater-link.dir').mkdir()
        (self.target / '.updater-link.dir/updater').symlink_to(outside)
        (self.target / '.updater-link.link').symlink_to(outside)
        self.installed()
        self.assertEqual([path.name for path in self.target.rglob('*') if path.name.startswith(('.staging.', '.updater-link.'))], [])
        self.assertEqual(sorted(path.name for path in outside.iterdir()), ['kept'])

    def test_the_stale_sweep_keeps_the_published_version_and_the_live_link(self):
        installed = self.installed()
        version, pointer = installed.parent, self.target / 'updater'
        before = (version.stat().st_ino, os.readlink(pointer), snapshot(version))
        for step in ('executable', None):
            with self.subTest(step=step):
                (self.target / 'updaters/.staging.live').symlink_to(version)
                (self.target / '.updater-link.live').symlink_to(version)
                (self.target / '.updater-link.dir').mkdir()
                (self.target / '.updater-link.dir/updater').symlink_to(installed)
                environ = dict(self.environ(), **({'INGRESS_PUBLISH_FAIL': step} if step else {}))
                result = self.run_installer(environ=environ)
                self.assertEqual(result.returncode, 7 if step else 0, result.stderr)
                self.assertEqual((version.stat().st_ino, os.readlink(pointer), snapshot(version)), before)
                self.assertEqual([path.name for path in self.target.rglob('*')
                                  if path.name.startswith(('.staging.', '.updater-link.'))], [])

    def test_a_source_argument_with_a_control_character_is_refused_before_the_withdrawal(self):
        for name in ('updater\n', 'updater\t'):
            shutil.copytree(self.source, self.source.parent / name, symlinks=True)
        for source in (str(self.source) + '\n', str(self.source) + '\t'):
            with self.subTest(source=source):
                self.log.write_text('')
                before = snapshot(self.work)
                result = self.run_installer(source=source)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(self.log.read_text(), '')
                self.assertEqual(snapshot(self.work), before)

    def test_a_missing_linked_or_irregular_source_file_is_refused_before_the_withdrawal(self):
        outside = self.work / 'outside'
        outside.mkdir()
        kept = outside / 'kept'
        for name in ('trachuan-deploy', 'proof.sh', '__init__.py', 'main.py', 'proof.py', 'publish.py', 'deploy_run.py',
                     'fixtures/proof-manifest.json', '../ingress-hold.py'):
            path = self.source / name
            path.rename(kept)
            if not name.startswith('deploy_'):
                with self.subTest(source=name, form='missing'):
                    self.refused_before_withdrawal()
            path.symlink_to(kept)
            with self.subTest(source=name, form='link'):
                self.refused_before_withdrawal()
            path.unlink()
            path.mkdir()
            with self.subTest(source=name, form='directory'):
                self.refused_before_withdrawal()
            path.rmdir()
            kept.rename(path)
        fixtures = self.source / 'fixtures'
        fixtures.rename(outside / 'fixtures')
        fixtures.symlink_to(outside / 'fixtures')
        with self.subTest(source='linked fixtures'):
            self.refused_before_withdrawal()
        fixtures.unlink()
        (outside / 'fixtures').rename(fixtures)
        self.installed()

    def test_a_directory_at_a_target_file_is_refused_before_the_withdrawal(self):
        for name in PROVISION:
            (self.source.parent / name).write_text(name)
        for name in ('ingress-hold.py', 'trachuan-deploy', 'proof.sh', *PROVISION):
            path = self.target / name
            path.mkdir(parents=True)
            with self.subTest(target=name):
                self.refused_before_withdrawal()
            path.rmdir()
        self.installed()

    def test_unsafe_entries_in_an_installed_target_are_refused_before_the_withdrawal(self):
        pointer = self.target / 'updater'
        installed = self.installed()
        pointer.unlink()
        pointer.mkdir()
        with self.subTest(entry='updater directory'):
            self.refused_before_withdrawal()
        pointer.rmdir()
        pointer.symlink_to(installed)
        for name in ('trachuan-deploy', 'proof.sh', 'ingress-hold.py'):
            script, kept = self.target / name, self.work / (name + '.kept')
            script.rename(kept)
            script.symlink_to(kept)
            with self.subTest(entry=name):
                self.refused_before_withdrawal()
            script.unlink()
            kept.rename(script)
        version, moved = installed.parent, self.work / 'moved'
        version.rename(moved)
        version.symlink_to(moved)
        with self.subTest(entry='linked version'):
            self.refused_before_withdrawal()
        version.unlink()
        moved.rename(version)
        self.installed()

    def test_an_existing_version_that_differs_from_the_source_is_refused_before_the_withdrawal(self):
        installed = self.installed()
        version, kept = installed.parent, self.work / 'kept'
        shutil.copytree(version, kept, symlinks=True)
        outside = self.work / 'outside.py'
        outside.write_bytes((installed / 'deploy_run.py').read_bytes())

        def link_module():
            (installed / 'deploy_run.py').unlink()
            (installed / 'deploy_run.py').symlink_to(outside)

        def replace_with_file():
            shutil.rmtree(version)
            version.write_text('')
        cases = {
            'content': lambda: (installed / 'main.py').write_bytes(b'changed\n'),
            'file mode': lambda: (installed / 'main.py').chmod(0o664),
            'directory mode': lambda: (installed / 'fixtures').chmod(0o775),
            'version mode': lambda: version.chmod(0o775),
            'missing module': lambda: (installed / 'deploy_run.py').unlink(),
            'extra module': lambda: (installed / 'deploy_extra.py').write_bytes(b''),
            'extra fixture': lambda: (installed / 'fixtures/extra.json').write_bytes(b'{}'),
            'extra version entry': lambda: (version / 'extra').write_bytes(b''),
            'linked module': link_module,
            'file at the version': replace_with_file,
        }
        for label, change in cases.items():
            change()
            with self.subTest(change=label):
                self.refused_before_withdrawal()
            if version.is_dir():
                shutil.rmtree(version)
            else:
                version.unlink()
            shutil.copytree(kept, version, symlinks=True)
        self.assertEqual(self.installed(), installed)


if __name__ == '__main__':
    unittest.main()
