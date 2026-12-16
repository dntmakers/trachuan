import contextlib
import importlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from types import SimpleNamespace
from unittest.mock import patch

from frameworks_test_support import OBJECTS, REL, SENTINEL, calls, digest, install_fakes, object_bytes, report_hash, state

BUCKET = 'trachuan-frameworks-releases'


class FrameworksStorageTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_storage')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        install_fakes(self.path / 'bin')
        self.log = self.path / 'calls.jsonl'
        self.remote = self.path / 'remote'
        self.stored = self.remote / BUCKET / 'frameworks' / REL
        self.stored.mkdir(parents=True)
        self.value = state()
        self.objects = object_bytes(self.value)
        self.report_sha256 = report_hash(self.value)
        for name, data in self.objects.items():
            (self.stored / name).write_bytes(data)
        self.env = dict(PATH=str(self.path / 'bin') + os.pathsep + os.environ['PATH'], FAKE_LOG=str(self.log),
                        FAKE_REMOTE=str(self.remote), OCI_S3_ENDPOINT='https://synthetic.example',
                        PYTHONDONTWRITEBYTECODE='1')

    def download(self, target='objects', report_sha256=None, **extra):
        with patch.dict(os.environ, self.env | extra, clear=True):
            self.module.download(REL, report_sha256 or self.report_sha256, self.path / target)

    def test_downloads_the_seven_objects_with_head_range_and_etag_checks(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.download()
        target = self.path / 'objects'
        self.assertEqual(target.stat().st_mode & 0o777, 0o700)
        self.assertEqual({path.name for path in target.iterdir()}, set(OBJECTS))
        for name, data in self.objects.items():
            self.assertEqual((target / name).read_bytes(), data)
        log = calls(self.log)
        s3 = [call for call in log if '--version' not in call['args']]
        heads = [i for i, call in enumerate(s3) if 'head-object' in call['args']]
        gets = [i for i, call in enumerate(s3) if 'get-object' in call['args']]
        self.assertEqual((len(heads), len(gets)), (7, 7))
        self.assertLess(max(heads), min(gets))
        for call in s3:
            args = call['args']
            self.assertEqual(args[args.index('--bucket') + 1], BUCKET)
            self.assertEqual(call['checksum'], 'when_required')
            self.assertIn('addressing_style = path', call['config'])
            self.assertNotIn('--profile', args)
            if 'get-object' in args:
                name = args[args.index('--key') + 1].rsplit('/', 1)[1]
                self.assertEqual(args[args.index('--key') + 1], f'frameworks/{REL}/{name}')
                self.assertEqual(args[args.index('--range') + 1], f'bytes=0-{len(self.objects[name]) - 1}')
                self.assertEqual(args[args.index('--if-match') + 1], '"' + digest(self.objects[name]) + '"')
        self.assertIn('aws-cli/2.40.0', output.getvalue())
        self.assertNotIn(SENTINEL, output.getvalue())

    def test_download_preflight_and_snapshot_use_the_same_directory(self):
        from artifact_snapshot import SnapshotDirectory
        directory = self.path / 'objects'
        original = tempfile.TemporaryFile
        with patch('object_store.shutil.disk_usage', return_value=SimpleNamespace(free=16 * 1024**3)) as usage, \
                patch('artifact_snapshot.tempfile.TemporaryFile', wraps=original) as spool:
            self.download()
            with SnapshotDirectory(directory, {'report.json': 16 * 1024**2}) as snapshot:
                self.assertTrue((snapshot / 'report.json').read_bytes())
            self.assertEqual(usage.call_args.args[0], directory)
            self.assertEqual(spool.call_args.kwargs.get('dir'), usage.call_args.args[0])

    def test_forged_report_stops_before_the_dump_is_fetched(self):
        with self.assertRaisesRegex(ValueError, '^report differs from the dispatched SHA-256$'):
            self.download('forged', report_sha256='0' * 64)
        fetched = [call['args'][call['args'].index('--key') + 1] for call in calls(self.log) if 'get-object' in call['args']]
        self.assertEqual(fetched, [f'frameworks/{REL}/report.json'])
        self.assertFalse((self.path / 'forged/frameworks.dump').exists())

    def test_refuses_limits_before_any_download(self):
        limits = {'frameworks.dump': 16 * 1024**3, 'build.json': 16 * 1024**2, 'evaluate.json': 16 * 1024**2,
                  'report.json': 16 * 1024**2, 'identity.jsonl': 64 * 1024**2, 'changes.jsonl': 64 * 1024**2,
                  'release.json': 16 * 1024**2}
        for name, limit in limits.items():
            self.log.unlink(missing_ok=True)
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, '^object exceeds download limit: ' + name.replace('.', '\\.') + '$'):
                self.download('limit-' + name, FAKE_HEAD_SIZES=json.dumps({name: limit + 1}))
            self.assertFalse(any('get-object' in call['args'] for call in calls(self.log)))

    def test_preflight_reserves_download_and_snapshot_spool(self):
        from object_store import require_free_space
        objects = {'corpus.dump': (100, 'etag'), 'findings.json': (70, 'etag'), 'identity.json': (60, 'etag')}
        limits = {'corpus.dump': 1000, 'findings.json': 700, 'identity.json': 600, 'optional.json': 500}
        total = 2 * 1024**3 + 230 + 1800 + 2 * 1024**2
        with patch('shutil.disk_usage', return_value=SimpleNamespace(free=total)), self.assertRaises(ValueError):
            require_free_space(objects, self.path, 'corpus', limits, digest_only=('corpus.dump',), generated=2 * 1024**2)
        with patch('shutil.disk_usage', return_value=SimpleNamespace(free=total + 1)):
            require_free_space(objects, self.path, 'corpus', limits, digest_only=('corpus.dump',), generated=2 * 1024**2)

    def test_refuses_when_free_disk_would_fall_below_the_reserve(self):
        total = sum(map(len, self.objects.values()))
        with patch('shutil.disk_usage', return_value=SimpleNamespace(free=2 * 1024**3 + total)), \
                self.assertRaisesRegex(ValueError, '^frameworks objects exceed free disk minus 2 GiB$'):
            self.download('space')
        self.assertFalse(any('get-object' in call['args'] for call in calls(self.log)))

    def test_refuses_changed_objects_and_missing_metadata(self):
        name = 'report.json'
        size = len(self.objects[name])
        faults = [(dict(FAKE_BAD_SIZE=name), '^downloaded size differs: report\\.json$'),
                  (dict(FAKE_GROW_AFTER_HEAD=name), '^GET object identity or full size differs from HEAD: report\\.json$'),
                  (dict(FAKE_HEAD_ETAGS=json.dumps({name: None})), '^HEAD did not return an ETag: report\\.json$'),
                  (dict(FAKE_GET_METADATA=json.dumps({name: {'ETag': '"other"'}})), '^GET object identity or full size differs from HEAD: report\\.json$'),
                  (dict(FAKE_GET_METADATA=json.dumps({name: {'ContentRange': f'bytes 0-{size - 1}/*'}})), '^GET object identity or full size differs from HEAD: report\\.json$')]
        for index, (fault, pattern) in enumerate(faults):
            with self.subTest(fault=fault), self.assertRaisesRegex(ValueError, pattern):
                self.download(f'fault-{index}', **fault)

    def test_missing_object_and_wrong_tool_or_identity_stop(self):
        for missing in OBJECTS:
            with self.subTest(missing=missing):
                self.log.unlink(missing_ok=True)
                saved = (self.stored / missing).read_bytes()
                (self.stored / missing).unlink()
                try:
                    with self.assertRaises(subprocess.CalledProcessError) as caught:
                        self.download('missing-' + missing)
                    self.assertEqual(caught.exception.returncode, 254)
                    self.assertIn('head-object', caught.exception.cmd)
                    self.assertIn(f'frameworks/{REL}/{missing}', caught.exception.cmd)
                    self.assertFalse(any('get-object' in call['args'] for call in calls(self.log)))
                finally:
                    (self.stored / missing).write_bytes(saved)
        for version in ('2.39.0', '2.40.01', '3.0.0'):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, '^AWS CLI 2\\.40\\.0 is required$'):
                self.download('tool', FAKE_AWS_VERSION=version)
            self.assertFalse((self.path / 'tool').exists())
        with patch.dict(os.environ, self.env, clear=True), self.assertRaisesRegex(ValueError, '^invalid frameworks release$'):
            self.module.download('../x', self.report_sha256, self.path / 'unused')
        with patch.dict(os.environ, self.env, clear=True), self.assertRaisesRegex(ValueError, '^invalid report SHA-256$'):
            self.module.download(REL, 'short', self.path / 'unused')
        self.assertFalse((self.path / 'unused').exists())
        with self.assertRaisesRegex(ValueError, '^OCI_S3_ENDPOINT must be HTTPS without credentials$'):
            self.download('endpoint', OCI_S3_ENDPOINT='http://synthetic.example')


if __name__ == '__main__':
    unittest.main()
