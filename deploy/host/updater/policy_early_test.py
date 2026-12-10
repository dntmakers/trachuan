import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

from . import publish
from .deploy_vault import names
from .policy_released_test import RELEASED

HOST = Path(__file__).resolve().parents[1]
UPDATER = Path(__file__).resolve().parent
MAIN_POLICY = HOST / 'deploy-policy.json'
FIXTURE = RELEASED[-1]
WIDER = '''

_validate = policy


def policy(path):
    global names
    wide = names
    try:
        return _validate(path)
    except ValueError:
        names = lambda: %r
        try:
            return _validate(path)
        finally:
            names = wide
'''
CHECK = ('import sys\nsys.dont_write_bytecode = True\nsys.path.insert(0, sys.argv[1])\n'
         'from updater.deploy_verify import policy\npolicy(sys.argv[2])\n')


def released_names():
    return tuple(json.loads(FIXTURE.read_text())['secrets'])


def append(path, text):
    path.write_text(path.read_text() + text)


def build_tree(base, kind):
    version = hashlib.sha256(kind.encode()).hexdigest()
    tree = base / 'updaters' / version / 'updater'
    tree.mkdir(parents=True)
    for source in (*UPDATER.glob('deploy_*.py'), UPDATER / '__init__.py', UPDATER / 'publish.py'):
        shutil.copy(source, tree / source.name)
    if kind == 'previous':
        append(tree / 'deploy_vault.py', '\n\ndef names():\n    return %r\n' % (released_names(),))
    elif kind == 'newer':
        current = tuple(names())
        append(tree / 'deploy_vault.py', '\n\ndef names():\n    return %r\n' % (current + ('newer_secret',),))
        append(tree / 'deploy_verify.py', WIDER % (current,))
    return tree


def point(base, tree):
    link = base / '.pointer'
    link.unlink(missing_ok=True)
    link.symlink_to(tree)
    os.replace(link, base / 'updater')


def newer_policy(directory):
    value = json.loads(MAIN_POLICY.read_text())
    value['secrets'].append('newer_secret')
    path = Path(directory) / 'newer-policy.json'
    path.write_text(json.dumps(value))
    return path


def unchanged_policy(directory):
    value = json.loads(FIXTURE.read_text())
    value['release_floor'] = value.get('release_floor', 0) + 1
    path = Path(directory) / 'unchanged-policy.json'
    path.write_text(json.dumps(value))
    return path


class World:
    def __init__(self, test, installed=None, disk=None, strict=True):
        self.test = test
        directory = tempfile.TemporaryDirectory()
        test.addCleanup(directory.cleanup)
        self.root = Path(os.path.realpath(directory.name))
        self.base = self.root / 'usr/local/libexec/trachuan'
        self.target = self.root / 'etc/trachuan/deploy-policy.json'
        self.base.mkdir(parents=True)
        self.target.parent.mkdir(parents=True)
        self.installed, self.trees = None, {}
        if installed is not None:
            self.switch(installed)
        if disk is not None:
            shutil.copy(disk, self.target)
        if strict:
            self.require_readable()

    def switch(self, kind):
        if kind not in self.trees:
            self.trees[kind] = build_tree(self.base, kind)
        self.installed = kind
        point(self.base, self.trees[kind])

    def readable(self):
        if self.installed is None or not self.target.exists():
            return True
        tree = (self.base / 'updater').resolve().parent
        return subprocess.run([sys.executable, '-I', '-c', CHECK, str(tree), str(self.target)],
                              capture_output=True).returncode == 0

    def require_readable(self):
        self.test.assertTrue(self.readable(), 'installed %s updater refuses the policy on disk' % self.installed)

    def early(self, source):
        outcome = publish.policy_early(source, self.target, root=self.root)
        self.require_readable()
        return outcome

    def final(self, source, kind):
        tree = build_tree(self.root / 'candidate' / kind, kind)
        subprocess.run([sys.executable, '-I', str(tree / 'publish.py'), 'policy', str(source), str(self.target)], check=True)
        self.require_readable()


class PolicyEarlyTest(unittest.TestCase):
    def test_the_previous_model_holds_the_secret_set_of_the_newest_released_policy(self):
        world = World(self, 'previous', FIXTURE)
        tree = (world.base / 'updater').resolve().parent
        program = 'import json, sys\nsys.path.insert(0, sys.argv[1])\nfrom updater.deploy_vault import names\nprint(json.dumps(names()))\n'
        output = subprocess.run([sys.executable, '-I', '-c', program, str(tree)], capture_output=True, check=True).stdout
        self.assertEqual(json.loads(output), list(released_names()))
        self.assertEqual(set(released_names()), set(json.loads(FIXTURE.read_text())['secrets']))
        with tempfile.TemporaryDirectory() as directory:
            self.assertFalse(World(self, 'previous', newer_policy(directory), strict=False).readable())

    def test_forward_from_the_newest_release_publishes_an_unchanged_shape_before_the_switch(self):
        with tempfile.TemporaryDirectory() as directory:
            unchanged = unchanged_policy(directory)
            world = World(self, 'previous', FIXTURE)
            self.assertEqual(world.early(unchanged), 'published')
            self.assertEqual(world.target.read_bytes(), unchanged.read_bytes())
            world.switch('current')
            world.require_readable()
            world.final(unchanged, 'current')
            self.assertEqual(world.target.read_bytes(), unchanged.read_bytes())

    def test_forward_from_a_release_that_refuses_the_new_policy_skips_the_early_publish(self):
        with tempfile.TemporaryDirectory() as directory:
            newer = newer_policy(directory)
            world = World(self, 'previous', FIXTURE)
            self.assertEqual(world.early(newer), 'refused')
            self.assertEqual(world.target.read_bytes(), FIXTURE.read_bytes())
            world.switch('newer')
            world.require_readable()
            world.final(newer, 'newer')
            self.assertEqual(world.target.read_bytes(), newer.read_bytes())

    def test_forward_with_an_unchanged_shape_publishes_before_the_switch(self):
        for disk in (FIXTURE, MAIN_POLICY):
            with self.subTest(disk=disk.name):
                world = World(self, 'current', disk)
                self.assertEqual(world.early(MAIN_POLICY), 'published')
                self.assertEqual(world.target.read_bytes(), MAIN_POLICY.read_bytes())
                world.switch('current')
                world.require_readable()
                world.final(MAIN_POLICY, 'current')

    def test_forward_that_adds_a_secret_name_keeps_the_previous_policy_until_the_switch(self):
        with tempfile.TemporaryDirectory() as directory:
            newer = newer_policy(directory)
            world = World(self, 'current', MAIN_POLICY)
            self.assertEqual(world.early(newer), 'refused')
            self.assertEqual(world.target.read_bytes(), MAIN_POLICY.read_bytes())
            world.switch('newer')
            world.require_readable()
            world.final(newer, 'newer')
            self.assertEqual(world.target.read_bytes(), newer.read_bytes())

    def test_rollback_to_an_older_new_order_release_publishes_its_policy_first(self):
        with tempfile.TemporaryDirectory() as directory:
            world = World(self, 'newer', newer_policy(directory))
            self.assertEqual(world.early(MAIN_POLICY), 'published')
            self.assertEqual(world.target.read_bytes(), MAIN_POLICY.read_bytes())
            world.switch('current')
            world.require_readable()
            world.final(MAIN_POLICY, 'current')

    def test_rollback_to_the_newest_release_publishes_its_policy_before_its_updater(self):
        world = World(self, 'current', MAIN_POLICY)
        shutil.copy(FIXTURE, world.target)
        world.require_readable()
        world.switch('previous')
        world.require_readable()

    def test_the_harness_detects_a_policy_the_installed_updater_refuses(self):
        with tempfile.TemporaryDirectory() as directory:
            world = World(self, 'previous', newer_policy(directory), strict=False)
            self.assertFalse(world.readable())

    def test_a_fresh_host_skips_the_early_publish(self):
        world = World(self)
        self.assertEqual(world.early(MAIN_POLICY), 'absent')
        self.assertFalse(world.target.exists())
        world.switch('current')
        world.final(MAIN_POLICY, 'current')
        self.assertEqual(world.target.read_bytes(), MAIN_POLICY.read_bytes())

    def test_a_failure_that_is_not_a_refusal_changes_nothing(self):
        for name, damage in (('missing validator', lambda tree: (tree / 'deploy_verify.py').unlink()),
                             ('unreadable validator source', lambda tree: (tree / 'deploy_verify.py').write_text('raise OSError(5)\n')),
                             ('broken validator source', lambda tree: (tree / 'deploy_verify.py').write_text('def (\n'))):
            with self.subTest(name=name):
                world = World(self, 'current', FIXTURE)
                damage((world.base / 'updater').resolve())
                with self.assertRaises(SystemExit) as caught:
                    publish.policy_early(MAIN_POLICY, world.target, root=world.root)
                self.assertNotEqual(caught.exception.code, 0)
                self.assertEqual(world.target.read_bytes(), FIXTURE.read_bytes())

    def test_an_installed_pointer_outside_the_updater_layout_fails(self):
        world = World(self, 'current', FIXTURE)
        elsewhere = world.root / 'elsewhere/updater'
        shutil.copytree((world.base / 'updater').resolve(), elsewhere)
        point(world.base, elsewhere)
        with self.assertRaises(SystemExit):
            publish.policy_early(MAIN_POLICY, world.target, root=world.root)
        (world.base / 'updater').unlink()
        (world.base / 'updater').mkdir()
        with self.assertRaises(SystemExit):
            publish.policy_early(MAIN_POLICY, world.target, root=world.root)
        self.assertEqual(world.target.read_bytes(), FIXTURE.read_bytes())

    def test_a_pointer_whose_target_is_missing_is_treated_as_no_pointer(self):
        world = World(self, 'current', FIXTURE)
        shutil.rmtree((world.base / 'updater').resolve())
        self.assertTrue((world.base / 'updater').is_symlink())
        self.assertEqual(publish.policy_early(MAIN_POLICY, world.target, root=world.root), 'absent')
        self.assertEqual(world.target.read_bytes(), FIXTURE.read_bytes())

    def test_a_pointer_to_something_that_is_not_a_directory_fails(self):
        world = World(self, 'current', FIXTURE)
        tree = (world.base / 'updater').resolve()
        shutil.rmtree(tree)
        tree.write_text('not a tree')
        with self.assertRaises(SystemExit):
            publish.policy_early(MAIN_POLICY, world.target, root=world.root)
        self.assertEqual(world.target.read_bytes(), FIXTURE.read_bytes())

    def test_a_missing_target_outside_the_updater_layout_still_fails(self):
        world = World(self, 'current', FIXTURE)
        (world.base / 'updater').unlink()
        (world.base / 'updater').symlink_to(world.root / 'nowhere/updater')
        with self.assertRaises(SystemExit):
            publish.policy_early(MAIN_POLICY, world.target, root=world.root)

    def test_a_source_that_is_not_a_regular_file_fails_before_any_check(self):
        world = World(self, 'current', FIXTURE)
        link = world.root / 'link.json'
        link.symlink_to(MAIN_POLICY)
        with self.assertRaises(SystemExit):
            publish.policy_early(link, world.target, root=world.root)
        self.assertEqual(world.target.read_bytes(), FIXTURE.read_bytes())


if __name__ == '__main__':
    unittest.main()
