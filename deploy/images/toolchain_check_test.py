import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import toolchain_check


ROOT = pathlib.Path(__file__).resolve().parents[2]
DOCKER = '''
import os, pathlib, sys
with open(os.environ['FAKE_LOG'], 'a') as log:
    log.write(' '.join(sys.argv[1:]) + '\\n')
if sys.argv[1] == 'run':
    sys.stdout.write(os.environ['FAKE_DESCRIPTION'])
    sys.exit(int(os.environ.get('FAKE_RUN_EXIT', '0')))
if sys.argv[1] == 'create':
    print('container-id')
if sys.argv[1] == 'cp':
    if os.environ.get('FAKE_NO_BINARY'):
        sys.exit(1)
    pathlib.Path(sys.argv[3]).write_bytes(b'binary')
'''
GO = '''
import os, sys
assert sys.argv[1] == 'version' and os.environ['GOTOOLCHAIN'] == 'local'
sys.stdout.write(os.environ['FAKE_GO_VERSION'].replace('PATH', sys.argv[2]))
'''


def description(language):
    return json.dumps({'recipe': {'language': language}, 'sha256': 'a' * 64}) + '\n'


class ToolchainCheckTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = pathlib.Path(temporary.name)
        for name, text in (('docker', DOCKER), ('go', GO)):
            (self.work / name).write_text('#!' + sys.executable + text)
            (self.work / name).chmod(0o755)
        self.log = self.work / 'log'
        self.log.touch()

    def check(self, kind, **fake):
        environment = {'PATH': str(self.work) + os.pathsep + os.environ['PATH'], 'FAKE_LOG': str(self.log), **fake}
        with patch.dict(os.environ, environment):
            toolchain_check.check('the-image', kind)

    def test_expected_versions_are_the_toolchain_line_and_the_service_pair(self):
        self.assertEqual(toolchain_check.server_go(ROOT), '1.27.5')
        self.assertEqual(toolchain_check.query_language(ROOT), 'go 1.27.3')

    def repository(self, **changes):
        root = self.work / 'repository'
        recipes = root / 'internal/embedding/recipes'
        shutil.rmtree(root, ignore_errors=True)
        shutil.copytree(ROOT / 'internal/embedding/recipes', recipes)
        registry = json.loads((recipes / 'compatibility.json').read_text())
        (recipes / 'compatibility.json').write_text(json.dumps({**registry, **changes}))
        return root

    def test_service_pair_switch_changes_the_expected_language(self):
        root = self.repository(service_pair='python-3-14-11_go-1-27-5')
        self.assertEqual(toolchain_check.query_language(root), 'go 1.27.5')
        with patch.object(toolchain_check, 'ROOT', root):
            self.check('queryembed', FAKE_DESCRIPTION=description('go 1.27.5'))
            with self.assertRaisesRegex(ValueError, 'must report'):
                self.check('queryembed', FAKE_DESCRIPTION=description('go 1.27.3'))

    def test_a_registry_the_reader_refuses_fails_the_image_check(self):
        for reason, changes in (('version', {'version': 2}), ('unknown_pair', {'writer_pair': 'unlisted'}),
                                ('fields', {'extra': 1}), ('unused_report', {})):
            root = self.repository(**changes)
            if reason == 'unused_report':
                recipes = root / 'internal/embedding/recipes'
                report = json.loads((recipes / 'vi-v2-query.json').read_text())
                (recipes / 'stray.json').write_text(json.dumps({**report, 'language': 'go 1.0.0'}))
            with self.subTest(reason=reason), patch.object(toolchain_check, 'ROOT', root), \
                    self.assertRaisesRegex(ValueError, '^' + reason + ':'):
                self.check('queryembed', FAKE_DESCRIPTION=description('go 1.27.3'))
        self.assertEqual(self.log.read_text(), '')

    def test_queryembed_describes_the_public_manifest_in_the_built_image(self):
        self.check('queryembed', FAKE_DESCRIPTION=description('go 1.27.3'))
        testdata = ROOT / 'apps/queryembed/internal/bundle/testdata'
        self.assertEqual(self.log.read_text(), f'run --rm --network none --volume {testdata}:/models:ro the-image '
                         '--model-dir /models --ort-lib /opt/native/libonnxruntime.so --describe-recipe\n')

    def test_queryembed_refuses_another_or_unreadable_language(self):
        for output in (description('go 1.27.5'), description(''), '{}\n', '{"recipe":{}}\n', '[]\n', 'not json', ''):
            with self.subTest(output=output), self.assertRaises(ValueError):
                self.check('queryembed', FAKE_DESCRIPTION=output)
        with self.assertRaises(subprocess.CalledProcessError):
            self.check('queryembed', FAKE_DESCRIPTION=description('go 1.27.3'), FAKE_RUN_EXIT='1')

    def test_server_binary_is_copied_out_and_read(self):
        self.check('server', FAKE_GO_VERSION='PATH: go1.27.5\n')
        lines = self.log.read_text().splitlines()
        self.assertEqual([line.split()[0] for line in lines], ['create', 'cp', 'rm'])
        self.assertTrue(lines[1].startswith('cp container-id:/app/server '))

    def test_server_refuses_another_or_unreadable_version(self):
        for output in ('PATH: go1.27.3\n', 'PATH: go1.27.5 X:rangefunc\n', 'PATH: go1.27.50\n', ''):
            with self.subTest(output=output), self.assertRaisesRegex(ValueError, 'server'):
                self.check('server', FAKE_GO_VERSION=output)

    def test_server_without_the_binary_or_without_go_fails_and_removes_the_container(self):
        with self.assertRaises(subprocess.CalledProcessError):
            self.check('server', FAKE_NO_BINARY='1')
        self.assertEqual(self.log.read_text().splitlines()[-1], 'rm --volumes container-id')
        (self.work / 'go').unlink()
        with patch.dict(os.environ, {'PATH': str(self.work), 'FAKE_LOG': str(self.log)}), \
                self.assertRaises(FileNotFoundError):
            toolchain_check.check('the-image', 'server')

    def test_other_images_have_no_go_check(self):
        for kind in ('web', 'postgres'):
            self.check(kind)
        self.assertEqual(self.log.read_text(), '')


if __name__ == '__main__':
    unittest.main()
