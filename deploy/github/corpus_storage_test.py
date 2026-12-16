from repositories_test_support import enable_dual_policy as setUpModule

import importlib
import json
import os
from pathlib import Path
import tempfile
import unittest
import io
import shutil
import subprocess
from contextlib import redirect_stdout
from types import SimpleNamespace
from unittest.mock import patch

from corpus_evidence import LIMITS, SIDECARS
from corpus_upload_test import FAKE
from corpus_test_support import add_heading_build, digest, remove_build_record, save_fixture, save_older_shape, set_schema_build, create_without_warning_check as create, write_fixture


class CorpusStorageTest(unittest.TestCase):
    def setUp(self):
        self.storage = importlib.import_module('corpus_storage')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        self.remote = self.path / 'remote'
        self.remote.mkdir()
        self.row, self.report = write_fixture(self.remote)
        self.row['schema_version'] = 7
        remove_build_record(self.remote, self.row, self.report)
        executable = self.path / 'aws'
        executable.write_text(FAKE)
        executable.chmod(0o755)
        self.log = self.path / 'calls.jsonl'
        self.env = dict(PATH=str(self.path) + os.pathsep + os.environ['PATH'],
                        FAKE_BUILD=str(self.remote), FAKE_LOG=str(self.log),
                        OCI_S3_ENDPOINT='https://synthetic.example', PYTHONDONTWRITEBYTECODE='1',
                        FAKE_AWS_VERSION='2.40.0')

    def report_sha256(self):
        return digest((self.remote / 'report.json').read_bytes())

    def release_sha256(self):
        return digest((self.remote / 'release.json').read_bytes())

    def install_registry_fakes(self):
        for name in ('oras', 'cosign'):
            executable = self.path / name
            executable.write_text(FAKE)
            executable.chmod(0o755)

    def sign_remote_release(self):
        set_schema_build(self.remote, self.row, self.report, 7)
        signed = create('dntmakers/trachuan', 'c' * 40, 7, 'vn', '20990102_1', self.remote, self.remote / 'report.json')
        (self.remote / 'signed-manifest.json').write_bytes(signed)

    def gets(self):
        calls = [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []
        return [call['args'][call['args'].index('--key') + 1] for call in calls if 'get-object' in call['args']]

    def test_knowledge_report_is_fetched_and_pinned(self):
        report = b'{"schema":2}'
        (self.remote / 'knowledge-report.json').write_bytes(report)
        output = self.path / 'with-knowledge'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        self.assertEqual((output / 'knowledge-report.json').read_bytes(), report)
        self.assertIn('vn/20990102_1/knowledge-report.json', self.gets())
        for index, fault in enumerate(({'FAKE_GROW_AFTER_HEAD': 'knowledge-report.json'},
                                       {'FAKE_GET_METADATA': json.dumps({'knowledge-report.json': {'ETag': '"different"'}})},
                                       {'FAKE_HEAD_SIZES': json.dumps({'knowledge-report.json': 16 * 1024**2 + 1})})):
            with self.subTest(fault=fault), patch.dict(os.environ, self.env | fault, clear=True), self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / f'bad-{index}')

    def test_download_preflight_and_snapshot_use_the_same_directory(self):
        from artifact_snapshot import SnapshotDirectory
        output = self.path / 'spool'
        original = tempfile.TemporaryFile
        with patch.dict(os.environ, self.env, clear=True), \
                patch('object_store.shutil.disk_usage', return_value=SimpleNamespace(free=16 * 1024**3)) as usage, \
                patch('artifact_snapshot.tempfile.TemporaryFile', wraps=original) as spool:
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
            with SnapshotDirectory(output, {'report.json': 16 * 1024**2}) as snapshot:
                self.assertTrue((snapshot / 'report.json').read_bytes())
            self.assertEqual(usage.call_args.args[0], output)
            self.assertEqual(spool.call_args.kwargs.get('dir'), usage.call_args.args[0])

    def test_report_and_release_are_the_first_objects_fetched(self):
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'first')
        self.assertEqual((self.path / 'first').stat().st_mode & 0o777, 0o700)
        self.assertEqual(self.gets()[:2], ['vn/20990102_1/report.json', 'vn/20990102_1/release.json'])

    def test_release_with_another_hash_stops_before_any_other_object(self):
        dispatched = self.release_sha256()
        row = json.loads((self.remote / 'release.json').read_bytes())
        (self.remote / 'release.json').write_text(json.dumps(dict(reversed(row.items()))))
        output = self.path / 'swapped-release'
        for value in (dispatched, '0' * 64):
            with self.subTest(value=value), patch.dict(os.environ, self.env, clear=True), \
                    self.assertRaisesRegex(ValueError, 'release.json differs from the dispatched SHA-256'):
                self.storage.download('vn', '20990102_1', self.report_sha256(), value, output)
            self.assertEqual(self.gets(), ['vn/20990102_1/report.json', 'vn/20990102_1/release.json'])
            self.assertFalse((output / 'corpus.dump').exists())
            self.log.unlink()
            shutil.rmtree(output)

    def test_malformed_release_hash_never_calls_clients(self):
        for value in ('', 'short', self.release_sha256().upper(), 'g' * 64, self.release_sha256() + '\n', ' ', None):
            with self.subTest(value=value), patch.dict(os.environ, self.env, clear=True), \
                    self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), value, self.path / 'malformed')
            self.assertFalse(self.log.exists())
            self.assertFalse((self.path / 'malformed').exists())

    def test_unreadable_stray_build_object_refuses(self):
        set_schema_build(self.remote, self.row, self.report, 7)
        for name, fault in [('oversized', {'FAKE_HEAD_SIZES': json.dumps({'build.json': 16 * 1024**2 + 1})}),
                            ('unreadable', {'FAKE_BAD_SIZE': 'build.json'}),
                            ('denied', {'FAKE_HEAD_DENIED': 'build.json'})]:
            with self.subTest(name=name), patch.dict(os.environ, self.env | fault, clear=True), \
                    self.assertRaisesRegex(ValueError, 'build.json'):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / name)

    def test_legacy_without_named_build_object_downloads(self):
        set_schema_build(self.remote, self.row, self.report, 7)
        (self.remote / 'build.json').unlink()
        output = self.path / 'legacy-missing-build'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        self.assertFalse((output / 'build.json').exists())
        self.assertEqual((output / 'corpus.dump').read_bytes(), (self.remote / 'corpus.dump').read_bytes())

    def test_download_runs_without_registry_tools(self):
        self.install_registry_fakes()
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'first')
        self.assertEqual((self.path / 'first/corpus.dump').read_bytes(), (self.remote / 'corpus.dump').read_bytes())
        names = {json.loads(line)['name'] for line in self.log.read_text().splitlines()}
        self.assertEqual(names, {'aws'})

    def test_report_with_another_hash_stops_before_any_other_object(self):
        dispatched = self.report_sha256()
        swapped = (self.remote / 'report.json').read_bytes() + b' '
        (self.remote / 'report.json').write_bytes(swapped)
        output = self.path / 'swapped'
        for value in (dispatched, '0' * 64):
            with self.subTest(value=value), patch.dict(os.environ, self.env, clear=True), \
                    self.assertRaisesRegex(ValueError, 'dispatched SHA-256'):
                self.storage.download('vn', '20990102_1', value, self.release_sha256(), output)
            self.assertEqual(self.gets(), ['vn/20990102_1/report.json'])
            self.assertFalse((output / 'corpus.dump').exists())
            self.log.unlink()
            shutil.rmtree(output)

    def test_malformed_report_hash_never_calls_clients(self):
        for value in ('', 'short', self.report_sha256().upper(), 'g' * 64, self.report_sha256() + '\n', None):
            with self.subTest(value=value), patch.dict(os.environ, self.env, clear=True), \
                    self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', value, self.release_sha256(), self.path / 'malformed')
            self.assertFalse(self.log.exists())
            self.assertFalse((self.path / 'malformed').exists())

    def test_downloads_all_seven_objects_of_a_decision_release_with_path_style_and_size_checks(self):
        output = self.path / 'download'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        for name in ('corpus.dump', 'MANIFEST.sha256', 'release.json', 'report.json') + SIDECARS:
            self.assertEqual((output / name).read_bytes(), (self.remote / name).read_bytes())
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.assertEqual(sum('get-object' in call['args'] for call in calls), 7)
        self.assertGreater(min(i for i, call in enumerate(calls) if 'get-object' in call['args']),
                           max(i for i, call in enumerate(calls) if 'head-object' in call['args']))
        for call in calls:
            if 'get-object' in call['args']:
                args = call['args']
                name = args[args.index('--key') + 1].rsplit('/', 1)[1]
                expected = (self.remote / name).stat().st_size
                self.assertEqual(args[args.index('--range') + 1], f'bytes=0-{expected - 1}')
                self.assertIn('--if-match', args)
                self.assertEqual(args[args.index('--if-match') + 1], '"' + digest((self.remote / name).read_bytes()) + '"')
                self.assertEqual(args[args.index('--output') + 1], 'json')
        for call in calls[1:]:
            self.assertEqual(call['checksum'], 'when_required')
            self.assertIn('addressing_style = path', call['config'])

    def test_size_mismatch_and_invalid_identity_stop_download(self):
        with patch.dict(os.environ, self.env | {'FAKE_BAD_SIZE': 'corpus.dump'}, clear=True):
            with self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'download')
        self.log.unlink()
        with self.assertRaises(ValueError):
            self.storage.download('../', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'unused')
        self.assertFalse(self.log.exists())

    def test_older_shape_downloads_available_evidence_before_signed_schema_is_known(self):
        save_older_shape(self.remote, self.row)
        output = self.path / 'older'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        self.assertEqual(sorted(path.name for path in output.iterdir()),
                         sorted(['corpus.dump', 'MANIFEST.sha256', 'release.json', 'report.json', *SIDECARS]))
        for name in SIDECARS:
            (self.remote / name).unlink()
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'older-without-evidence')

    def test_decision_release_missing_evidence_is_refused_by_signing(self):
        from corpus_manifest import validated_inputs
        set_schema_build(self.remote, self.row, self.report, 7)
        complete = self.path / 'complete'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), complete)
        with patch('corpus_manifest.validate_authorized'):
            validated_inputs('vn', '20990102_1', complete, complete / 'report.json', signing=True, commit='a' * 40)
        for name in SIDECARS:
            with self.subTest(name=name):
                data = (self.remote / name).read_bytes()
                (self.remote / name).unlink()
                self.log.unlink(missing_ok=True)
                output = self.path / ('missing-' + name)
                with patch.dict(os.environ, self.env, clear=True):
                    self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
                with patch('corpus_manifest.validate_authorized'), self.assertRaises((ValueError, OSError)):
                    validated_inputs('vn', '20990102_1', output, output / 'report.json', signing=True, commit='a' * 40)
                (self.remote / name).write_bytes(data)

    def test_evidence_limits_are_sixteen_mib_and_one_gib(self):
        self.assertEqual(LIMITS, {'findings.json': 16 * 1024**2, 'identity.jsonl': 1024**3, 'changes.jsonl': 1024**3})

    def test_rejects_every_object_limit_before_downloading(self):
        limits = {'corpus.dump': 16 * 1024**3, 'report.json': 16 * 1024**2,
                  'release.json': 16 * 1024**2, 'MANIFEST.sha256': 1024**2} | LIMITS
        for name, limit in limits.items():
            with self.subTest(name=name), patch.dict(os.environ, self.env | {
                    'FAKE_HEAD_SIZES': json.dumps({name: limit + 1})}, clear=True):
                with self.assertRaises(ValueError):
                    self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / name)
                calls = [json.loads(line) for line in self.log.read_text().splitlines()]
                self.assertFalse(any('get-object' in call['args'] or 'cp' in call['args'] for call in calls))
                self.log.unlink()

    def test_checks_aggregate_against_free_space_with_two_gib_reserved(self):
        total = sum((self.remote / name).stat().st_size for name in ('corpus.dump', 'MANIFEST.sha256', 'report.json', 'release.json') + SIDECARS)
        reserve = 2 * 1024**3
        for free in (reserve - 1, reserve + total - 1, reserve + total):
            with self.subTest(free=free), patch.dict(os.environ, self.env, clear=True), \
                    patch('shutil.disk_usage', return_value=SimpleNamespace(free=free)):
                with self.assertRaises(ValueError):
                    self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / str(free))
                calls = [json.loads(line) for line in self.log.read_text().splitlines()]
                self.assertFalse(any('get-object' in call['args'] or 'cp' in call['args'] for call in calls))
                self.log.unlink()

    def test_growth_after_head_refuses_even_when_the_prefix_matches(self):
        output = self.path / 'bounded'
        with patch.dict(os.environ, self.env | {'FAKE_GROW_AFTER_HEAD': 'corpus.dump'}, clear=True):
            with self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        self.assertEqual((output / 'corpus.dump').read_bytes(), (self.remote / 'corpus.dump').read_bytes())
        with patch.dict(os.environ, self.env | {'FAKE_GROW_AFTER_HEAD': 'corpus.dump',
                                              'FAKE_IGNORE_RANGE': 'corpus.dump'}, clear=True):
            with self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'bad-range')

    def test_response_identity_and_total_are_required_when_if_match_is_ignored(self):
        name = 'corpus.dump'
        size = (self.remote / name).stat().st_size
        original_etag = '"' + digest((self.remote / name).read_bytes()) + '"'
        mutations = [
            ({'FAKE_GROW_AFTER_HEAD': name}, {'ETag': original_etag}),
            ({}, {'ETag': '"replacement-with-the-same-prefix"'}),
            ({}, {'ETag': None}),
            ({}, {'ContentRange': None}),
            ({}, {'ContentRange': f'bytes 0-{size - 1}/*'}),
            ({}, {'ContentRange': f'bytes 1-{size}/{size}'}),
            ({}, {'ContentRange': f'bytes 0-{size - 2}/{size}'}),
        ]
        for index, (extra_env, metadata) in enumerate(mutations):
            output = self.path / f'replaced-{index}'
            env = self.env | extra_env | {'FAKE_GET_METADATA': json.dumps({name: metadata})}
            with self.subTest(metadata=metadata), patch.dict(os.environ, env, clear=True):
                with self.assertRaises(ValueError):
                    self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
                self.assertEqual((output / name).read_bytes(), (self.remote / name).read_bytes())

    def test_missing_head_etag_refuses_before_downloading(self):
        env = self.env | {'FAKE_HEAD_ETAGS': json.dumps({'corpus.dump': None})}
        with patch.dict(os.environ, env, clear=True):
            with self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'missing-etag')
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.assertFalse(any('get-object' in call['args'] for call in calls))

    def test_logs_exact_aws_version(self):
        version = '2.40.0 Python/synthetic synthetic-os'
        with patch.dict(os.environ, self.env | {'FAKE_AWS_VERSION': version}, clear=True), \
                redirect_stdout(io.StringIO()) as output:
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'logged')
        self.assertIn('aws-cli/' + version, output.getvalue())

    def test_rejects_other_aws_versions_before_download(self):
        for version in ('2.39.0', '2.40.01', '2.40.0rc1', '3.0.0'):
            with self.subTest(version=version), patch.dict(os.environ, self.env | {
                    'FAKE_AWS_VERSION': version}, clear=True):
                with self.assertRaises(ValueError):
                    self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / version)
                self.assertFalse((self.path / version).exists())

    def test_schema_nine_build_refuses_spoofed_release_after_download(self):
        from corpus_manifest import validated_inputs
        set_schema_build(self.remote, self.row, self.report, 9)
        for version in (7, 8, 10):
            self.row['schema_version'] = version
            (self.remote / 'release.json').write_text(json.dumps(self.row))
            self.log.unlink(missing_ok=True)
            output = self.path / f'spoof-{version}'
            with self.subTest(version=version), patch.dict(os.environ, self.env, clear=True):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
                with patch('corpus_manifest.validate_authorized'), self.assertRaisesRegex(ValueError, 'schema'):
                    validated_inputs('vn', '20990102_1', output, output / 'report.json', signing=True)

    def test_schema_eight_downloads_all_eight_objects_after_all_heads(self):
        add_heading_build(self.remote, self.row, self.report)
        output = self.path / 'schema-eight'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        names = ('corpus.dump', 'MANIFEST.sha256', 'release.json', 'report.json', 'build.json') + SIDECARS
        for name in names:
            self.assertEqual((output / name).read_bytes(), (self.remote / name).read_bytes())
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.assertEqual(sum('get-object' in call['args'] for call in calls), 8)
        self.assertLess(max(i for i, call in enumerate(calls) if 'head-object' in call['args']),
                        min(i for i, call in enumerate(calls) if 'get-object' in call['args']))
        for call in calls:
            args = call['args']
            if 'get-object' not in args:
                continue
            name = args[args.index('--key') + 1].rsplit('/', 1)[1]
            size = (self.remote / name).stat().st_size
            self.assertEqual(args[args.index('--range') + 1], f'bytes=0-{size - 1}')
            self.assertEqual(args[args.index('--if-match') + 1], '"' + digest((self.remote / name).read_bytes()) + '"')

    def test_schema_eight_build_record_limit_and_identity_checks(self):
        add_heading_build(self.remote, self.row, self.report)
        faults = [{'FAKE_HEAD_SIZES': json.dumps({'build.json': 16 * 1024**2 + 1})},
                  {'FAKE_BAD_SIZE': 'build.json'},
                  {'FAKE_HEAD_ETAGS': json.dumps({'build.json': None})},
                  {'FAKE_GROW_AFTER_HEAD': 'build.json'},
                  {'FAKE_GET_METADATA': json.dumps({'build.json': {'ETag': '"different"'}})},
                  {'FAKE_GET_METADATA': json.dumps({'build.json': {'ContentRange': None}})}]
        for index, fault in enumerate(faults):
            with self.subTest(fault=fault), patch.dict(os.environ, self.env | fault, clear=True):
                with self.assertRaises(ValueError):
                    self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / f'fault-{index}')

    def test_schema_eight_missing_build_record_is_refused_by_signing(self):
        from corpus_manifest import validated_inputs
        add_heading_build(self.remote, self.row, self.report)
        (self.remote / 'build.json').unlink()
        output = self.path / 'missing-build'
        with patch.dict(os.environ, self.env, clear=True):
            self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), output)
        with patch('corpus_manifest.validate_authorized'), self.assertRaises((ValueError, OSError)):
            validated_inputs('vn', '20990102_1', output, output / 'report.json', signing=True)

    def test_schema_eight_counts_build_record_in_free_space_check(self):
        add_heading_build(self.remote, self.row, self.report)
        total = sum((self.remote / name).stat().st_size for name in
                    ('corpus.dump', 'MANIFEST.sha256', 'report.json', 'release.json', 'build.json') + SIDECARS)
        with patch.dict(os.environ, self.env, clear=True), \
                patch('shutil.disk_usage', return_value=SimpleNamespace(free=2 * 1024**3 + total)):
            with self.assertRaises(ValueError):
                self.storage.download('vn', '20990102_1', self.report_sha256(), self.release_sha256(), self.path / 'space-boundary')
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.assertFalse(any('get-object' in call['args'] for call in calls))

    def test_workflow_download_step_transports_build_record(self):
        import yaml
        from corpus_dispatch import dispatch_command
        add_heading_build(self.remote, self.row, self.report)
        knowledge = b'{"schema":2,"records":[],"decisions":[]}'
        (self.remote / 'knowledge-report.json').write_bytes(knowledge)
        command = dispatch_command('dntmakers/trachuan', 'vn', '20990102_1', self.report_sha256(), self.release_sha256())
        fields = dict(command[i + 1].split('=', 1) for i, value in enumerate(command) if value == '-f')
        root = Path(__file__).resolve().parents[2]
        workflow = yaml.safe_load((root / '.github/workflows/corpus-release.yml').read_text())
        step = next(step for step in workflow['jobs']['release']['steps'] if step.get('name', '').startswith('Download corpus objects'))
        output = self.path / 'workflow-download'
        env = self.env | dict(COUNTRY=fields['country'], REL=fields['rel'], REPORT_SHA256=fields['report_sha256'],
                              RELEASE_SHA256=fields['release_sha256'], RELEASE_DIR=str(output))
        self.install_registry_fakes()
        refusals = [(dict(REPORT_SHA256='0' * 64), ['vn/20990102_1/report.json']),
                    (dict(RELEASE_SHA256='0' * 64), ['vn/20990102_1/report.json', 'vn/20990102_1/release.json'])]
        for index, (change, fetched) in enumerate(refusals):
            with self.subTest(change=change):
                forged = subprocess.run(['bash', '-c', step['run']], env=env | change | dict(RELEASE_DIR=str(self.path / f'forged-{index}')),
                                        cwd=root, capture_output=True, text=True)
                self.assertNotEqual(forged.returncode, 0)
                self.assertEqual(self.gets(), fetched)
                self.assertFalse((self.path / f'forged-{index}/corpus.dump').exists())
                self.log.unlink(missing_ok=True)
        result = subprocess.run(['bash', '-c', step['run']], env=env, cwd=root, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((output / 'build.json').read_bytes(), (self.remote / 'build.json').read_bytes())
        self.assertEqual((output / 'knowledge-report.json').read_bytes(), knowledge)

    def run_step(self, step, env):
        root = Path(__file__).resolve().parents[2]
        values = {'${{ secrets.' + name + ' }}': 'secret-' + name for name in ('RELEASES_READ_KEY_ID', 'RELEASES_READ_KEY_SECRET')}
        values['${{ vars.OCI_S3_ENDPOINT }}'] = 'https://synthetic.example'
        step_env = {key: values.get(value, value) for key, value in step.get('env', {}).items()}
        return subprocess.run(['bash', '-e', '-c', step['run']], env=env | step_env, cwd=root, capture_output=True, text=True)

    def test_workflow_signed_release_check_stops_the_job_and_never_sees_the_read_key(self):
        import yaml
        root = Path(__file__).resolve().parents[2]
        steps = yaml.safe_load((root / '.github/workflows/corpus-release.yml').read_text())['jobs']['release']['steps']
        publish = next(index for index, step in enumerate(steps) if step.get('name', '').startswith('Validate, sign'))
        pin, download = [step for step in steps[:publish] if 'deploy/github/corpus_' in step.get('run', '')]
        self.assertEqual([pin['name'].split()[0], download['name'].split()[0]], ['Require', 'Download'])
        self.assertNotIn('if', pin)
        self.assertEqual(download['if'], "inputs.release_sha256 != ''")
        self.install_registry_fakes()
        env = dict(PATH=self.env['PATH'], FAKE_BUILD=str(self.remote), FAKE_LOG=str(self.log), FAKE_AWS_VERSION='2.40.0',
                   PYTHONDONTWRITEBYTECODE='1', COUNTRY='vn', REL='20990102_1', REPORT_SHA256=self.report_sha256(),
                   RELEASE_SHA256='', RELEASE_DIR=str(self.path / 'unsigned'), GITHUB_REPOSITORY='dntmakers/trachuan')
        refused = self.run_step(pin, env)
        self.assertNotEqual(refused.returncode, 0)
        self.assertIn('empty release SHA-256 signs only an already signed vn-20990102_1', refused.stderr)
        self.assertFalse((self.path / 'unsigned').exists())
        self.sign_remote_release()
        result = self.run_step(pin, env | dict(RELEASE_DIR=str(self.path / 'resign')))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.path / 'resign/resign-source/manifest.json').read_bytes(),
                         (self.remote / 'signed-manifest.json').read_bytes())
        self.assertFalse((self.path / 'resign/corpus.dump').exists())
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.assertEqual({call['name'] for call in calls}, {'oras', 'cosign'})
        self.assertEqual([call['cloud'] for call in calls], [[]] * len(calls))

if __name__ == '__main__':
    unittest.main()
