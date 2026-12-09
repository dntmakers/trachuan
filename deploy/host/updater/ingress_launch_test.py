import ast
import json
import os
import subprocess
import sys
import unittest

from .ingress_host_fixture import HERE, HostFixture, real_tree


DRIVER = '''
import json, sys
sys.dont_write_bytecode = True
from pathlib import Path
sys.path.insert(0, sys.argv[1])
from updater.deploy_ingress_launch import start
try:
    launch = start(json.loads(sys.argv[2]), Path(sys.argv[3]), root=Path(sys.argv[4]), owner=int(sys.argv[5]),
                   group=int(sys.argv[6]))
except SystemExit as error:
    print(json.dumps({"exit": str(error), "loaded": sorted(m for m in sys.modules if m.startswith("updater."))}))
    raise SystemExit(0)
print(json.dumps({"argv": launch.argv, "version": launch.version,
                  "loaded": sorted(m for m in sys.modules if m.startswith("updater."))}))
'''


ORIGIN_LAUNCHER = """#!/usr/bin/env bash
set -euo pipefail
module_root=$(readlink -f /usr/local/libexec/trachuan/updater)
exec /usr/bin/python3 -I "$module_root/main.py" "$@"
"""


def environment():
    return {key: value for key, value in os.environ.items() if not key.lower().endswith('_proxy')}


class LaunchTest(HostFixture):
    def setUp(self):
        super().setUp()
        self.files = real_tree()
        self.version = self.install_tree(self.files)

    def launch(self, argv, here=None, version=None):
        version = version or self.version
        here = here or self.tree_dir(version)
        result = subprocess.run([sys.executable, '-I', '-B', '-c', DRIVER, str(here.parent), json.dumps(argv), str(here),
                                 str(self.root), str(self.owner), str(self.group)],
                                capture_output=True, text=True, env=environment(), check=True)
        return json.loads(result.stdout)

    def claimed(self, version=None):
        return '/usr/local/libexec/trachuan/updaters/%s/updater' % (version or self.version)

    def ingress_modules(self):
        return sorted('updater.' + name[:-3] for name in self.files if name.startswith('deploy_ingress_'))

    def test_valid_tree_imports_every_ingress_module_from_itself(self):
        outcome = self.launch(['main.py', 'hold', 'reconcile'])
        self.assertEqual((outcome['argv'], outcome['version']), (['hold', 'reconcile'], self.version))
        self.assertTrue(set(self.ingress_modules()) <= set(outcome['loaded']))
        self.assertGreater(len(self.ingress_modules()), 30)

    def test_both_launcher_shapes_reach_the_same_command(self):
        for argv in (['run'], ['hold', 'set', 'deploy']):
            with self.subTest(argv=argv):
                self.assertEqual(self.launch(['main.py', *argv])['argv'], argv)
                self.assertEqual(self.launch(['main.py', self.claimed(), *argv])['argv'], argv)

    def test_main_refuses_a_foreign_path_or_a_moved_pointer(self):
        self.assertIn('exit', self.launch(['main.py', self.claimed('f' * 64), 'run']))
        other = self.install_tree(dict(self.files, **{'deploy_ingress_zz.py': b''}), pointer=False)
        self.point(other)
        self.assertIn('exit', self.launch(['main.py', 'run'], version=self.version))
        (self.libexec / 'updater').unlink()
        self.assertIn('exit', self.launch(['main.py', 'run'], version=self.version))

    def test_unsafe_tree_fails_before_any_import(self):
        cases = (('mode', lambda base: (base / 'deploy_ingress_cli.py').chmod(0o664)),
                 ('stray', lambda base: (base / 'extra.py').write_bytes(b'')),
                 ('missing', lambda base: (base / 'deploy_ingress_elect.py').unlink()))
        for label, damage in cases:
            with self.subTest(label):
                self.version = self.install_tree(self.files)
                damage(self.tree_dir())
                outcome = self.launch(['main.py', 'run'])
                self.assertIn('exit', outcome)
                self.assertEqual(outcome['loaded'], ['updater.deploy_ingress_launch', 'updater.deploy_ingress_tree'])

    def test_broken_module_fails_before_any_action(self):
        files = dict(self.files, **{'deploy_ingress_writes.py': b'raise RuntimeError("broken")\n'})
        version = self.install_tree(files)
        outcome = self.launch(['main.py', 'run'], version=version)
        self.assertIn('exit', outcome)
        del files['deploy_ingress_writes.py']
        version = self.install_tree(files)
        self.assertIn('exit', self.launch(['main.py', 'run'], version=version))

    def test_main_runs_the_launch_check_before_other_updater_imports(self):
        tree = ast.parse((HERE / 'main.py').read_text())
        updater_statements = [node for node in tree.body
                              if isinstance(node, ast.ImportFrom) and (node.module or '').startswith('updater')
                              or isinstance(node, ast.Assign) and 'start' in ast.dump(node)]
        first, second = updater_statements[:2]
        self.assertEqual((first.module, [alias.name for alias in first.names]), ('updater.deploy_ingress_launch', ['start']))
        self.assertIsInstance(second, ast.Assign)

    def test_entry_outside_the_version_store_refuses(self):
        result = subprocess.run([sys.executable, '-I', '-B', str(HERE / 'main.py'), 'hold', 'set', 'deploy'],
                                capture_output=True, text=True, env=environment())
        self.assertEqual(result.returncode, 1)
        self.assertIn('updater', result.stderr)

    def run_launcher(self, text, *argv):
        prefix = str(self.root / 'usr/local/libexec/trachuan')
        python = self.root / 'python'
        python.write_text('#!/bin/sh\nshift\nprintf "%s\\n" "$@"\n')
        python.chmod(0o755)
        script = self.root / 'launcher'
        script.write_text(text.replace('/usr/local/libexec/trachuan', prefix).replace('/usr/bin/python3', str(python)))
        link = self.libexec / 'updater'
        absolute = os.readlink(link)
        link.unlink()
        link.symlink_to(os.path.relpath(self.tree_dir(), self.libexec) if absolute.startswith('/usr/') else absolute)
        try:
            result = subprocess.run(['bash', str(script), *argv], capture_output=True, text=True, check=True)
        finally:
            link.unlink()
            link.symlink_to(absolute)
        return result.stdout.splitlines()

    def test_old_and_new_launchers_pass_the_same_argv(self):
        entry = str(self.tree_dir() / 'main.py')
        for text in (ORIGIN_LAUNCHER, (HERE / 'trachuan-deploy').read_text()):
            for argv in (['run'], ['hold', 'set', 'deploy']):
                with self.subTest(launcher=text.splitlines()[-1], argv=argv):
                    self.assertEqual(self.run_launcher(text, *argv), [entry, *argv])
                    self.assertEqual(self.launch(['main.py', *argv])['argv'], argv)

    def test_launcher_refuses_a_pointer_outside_the_version_store(self):
        (self.libexec / 'updater').unlink()
        (self.libexec / 'updater').symlink_to(self.root)
        with self.assertRaises(subprocess.CalledProcessError):
            self.run_launcher((HERE / 'trachuan-deploy').read_text(), 'run')

if __name__ == '__main__':
    unittest.main()
