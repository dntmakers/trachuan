import os
import unittest

from . import deploy_ingress_tree as tree
from .ingress_host_fixture import HELPER_BYTES, TINY, HostFixture, tree_identity


class TreeTest(HostFixture):
    def installed(self, version=None):
        return tree.installed(self.root_fd, version or self.version, self.owner, self.group)

    def test_identity_matches_the_installer_digest(self):
        support = self.installed()
        self.assertEqual(support.version, tree_identity(TINY))
        self.assertEqual(support.updater, self.version)
        self.assertEqual(support.files, TINY)
        self.assertEqual(support.helper_bytes, HELPER_BYTES)
        self.assertEqual(tree.pointer(self.root_fd, self.owner, self.group), self.version)

    def test_identity_orders_modules_by_bytes(self):
        self.assertEqual(tree.order(TINY)[:7], ['__init__.py', 'deploy_Zeta.py', 'deploy_alpha.py', 'deploy_beta.py',
                                                'deploy_corpus.py', 'deploy_corpus_activate.py', 'deploy_z.py'])

    def test_digest_must_equal_the_version_name(self):
        other = self.install_tree(TINY, version='c' * 64)
        with self.assertRaisesRegex(tree.SupportError, 'digest'):
            self.installed(other)

    def test_closed_set_refuses_stray_entries(self):
        for name, make in (('extra.py', lambda p: p.write_bytes(b'x')), ('__pycache__', lambda p: p.mkdir(mode=0o755)),
                           ('fixtures/other.json', lambda p: p.write_bytes(b'{}'))):
            with self.subTest(name=name):
                version = self.install_tree(TINY)
                path = self.tree_dir(version) / name
                make(path)
                if path.is_file():
                    path.chmod(0o644)
                with self.assertRaises(tree.SupportError):
                    self.installed(version)

    def test_missing_module_changes_the_digest(self):
        files = dict(TINY)
        version = self.install_tree(files)
        (self.tree_dir(version) / 'deploy_beta.py').unlink()
        with self.assertRaises(tree.SupportError):
            self.installed(version)

    def test_modes_owners_and_symlinks_fail_closed(self):
        cases = (
            ('group-writable ancestor', lambda: (self.root / 'usr/local').chmod(0o775)),
            ('libexec mode', lambda: self.libexec.chmod(0o750)),
            ('version dir mode', lambda: self.tree_dir().parent.chmod(0o775)),
            ('tree file mode', lambda: (self.tree_dir() / 'main.py').chmod(0o664)),
            ('helper mode', lambda: (self.libexec / 'ingress-hold.py').chmod(0o644)),
            ('helper symlink', lambda: self.relink(self.libexec / 'ingress-hold.py')),
            ('tree file symlink', lambda: self.relink(self.tree_dir() / 'deploy_alpha.py')),
            ('tree dir symlink', lambda: self.relink_dir(self.tree_dir())),
        )
        for label, damage in cases:
            with self.subTest(label):
                self.setUp()
                damage()
                with self.assertRaises(tree.SupportError):
                    self.installed()
        self.setUp()
        with self.assertRaises(tree.SupportError):
            tree.installed(self.root_fd, self.version, self.owner + 1, self.group)
        with self.assertRaises(tree.SupportError):
            tree.installed(self.root_fd, self.version, self.owner, self.group + 1)

    def relink(self, path):
        moved = path.with_name(path.name + '.real')
        path.rename(moved)
        path.symlink_to(moved)

    def relink_dir(self, path):
        moved = path.parent / 'real'
        path.rename(moved)
        path.symlink_to(moved)

    def test_pointer_must_name_the_version_store(self):
        link = self.libexec / 'updater'
        link.unlink()
        link.symlink_to('/tmp/elsewhere/updater')
        with self.assertRaises(tree.SupportError):
            tree.pointer(self.root_fd, self.owner, self.group)
        link.unlink()
        with self.assertRaises(tree.SupportError):
            tree.pointer(self.root_fd, self.owner, self.group)

    def test_bundle_bytes_must_equal_installed_bytes(self):
        support = self.installed()
        files = {'updater/' + name: data for name, data in TINY.items()}
        files.update({'ingress-hold.py': HELPER_BYTES, 'updater/trachuan-deploy': b'x', 'updater/hold_test.py': b'y',
                      'install.sh': b'z'})
        self.assertTrue(tree.bundle_matches(files, support))
        for name, data in (('ingress-hold.py', b'other'), ('updater/main.py', b'other'), ('updater/deploy_gamma.py', b'g')):
            with self.subTest(name=name):
                self.assertFalse(tree.bundle_matches(dict(files, **{name: data}), support))
        missing = dict(files)
        del missing['updater/deploy_beta.py']
        self.assertFalse(tree.bundle_matches(missing, support))

    def test_updater_path_round_trip(self):
        path = tree.updater_path(self.version)
        self.assertEqual(path, '/usr/local/libexec/trachuan/updaters/%s/updater' % self.version)
        self.assertEqual(tree.version_of(path), self.version)
        for bad in ('/usr/local/libexec/trachuan/updater', path + '/', '/x' + path):
            with self.subTest(bad=bad), self.assertRaises(tree.SupportError):
                tree.version_of(bad)

    def test_fd_count_is_stable(self):
        before = len(os.listdir('/dev/fd'))
        for _ in range(3):
            self.installed()
        self.assertEqual(len(os.listdir('/dev/fd')), before)


if __name__ == '__main__':
    unittest.main()
