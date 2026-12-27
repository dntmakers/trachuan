from repositories_test_support import enable_dual_policy as setUpModule

import contextlib
import copy
import importlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from frameworks_test_support import (COMMIT, PREVIOUS, REL, SENTINEL, bind, calls, canonical, digest, fake_dump, fake_sealed, install_fakes,
                                     link_previous, manifest_object, object_bytes, publish_tag, rebind_build, release_sql,
                                     report_hash, state, state_four, use_fake_pg_restore, write_objects)

MAIN = 'refs/heads/main'
REPOSITORY = 'ghcr.io/dannyota/trachuan-corpus-release'


class FrameworksPublishTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_publish')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        install_fakes(self.path / 'bin')
        self.registry = self.path / 'registry'
        self.registry.mkdir()
        self.log = self.path / 'calls.jsonl'
        self.directory = self.path / 'release'
        self.directory.mkdir()
        self.value = state()
        write_objects(self.directory / 'objects', self.value)
        from frameworks_verified import row_sha256
        patcher = patch.dict(os.environ, dict(PATH=str(self.path / 'bin') + os.pathsep + os.environ['PATH'],
                                              VERIFIED_DUMP_SHA256=digest(self.value['dump']), VERIFIED_SCHEMA_VERSION='2',
                                              VERIFIED_ROW_SHA256=row_sha256(self.value['row']), VERIFIED_RECIPES_PLAIN='1',
                                              GITHUB_RUN_NUMBER='5',
                                              FAKE_LOG=str(self.log), FAKE_REGISTRY=str(self.registry)))
        patcher.start()
        self.addCleanup(patcher.stop)
        sealed = patch.object(self.module, 'publish_sealed',
                              side_effect=lambda *args, **kwargs: fake_sealed(self.path, self.registry, *args, **kwargs))
        sealed.start()
        self.addCleanup(sealed.stop)

    def run_release(self, sequence=5, ref=MAIN, commit=COMMIT, report_sha256=None):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.module.release(REL, report_sha256 or report_hash(self.value), self.directory, ref, commit, sequence, 'dannyota/trachuan')
        return output.getvalue()

    def command(self):
        return ['python3', str(Path(__file__).with_name('frameworks_publish.py')), REL, report_hash(self.value), str(self.directory)]

    def pushed(self, tag):
        return json.loads((self.registry / tag / 'manifest.json').read_bytes())

    def test_resign_recipe_numbers_use_exact_rational_equality(self):
        for left, right in ((1, 1.0), (0, -0.0), (-0.0, 0.0)):
            signed = {'recipes': {'retrieval': {'threshold': left}}}
            rebuilt = {'recipes': {'retrieval': {'threshold': right}}}
            with self.subTest(left=left, right=right):
                self.assertEqual(self.module.changed_fields(signed, rebuilt), [])

    def test_release_rejects_replacement_after_prepare(self):
        original = self.module.prepare_captured
        replacement = link_previous(copy.deepcopy(self.value), state(PREVIOUS))
        from frameworks_verified import row_sha256
        self.assertEqual(digest(replacement['dump']), os.environ['VERIFIED_DUMP_SHA256'])
        self.assertEqual(row_sha256(replacement['row']), os.environ['VERIFIED_ROW_SHA256'])
        def replace(*args):
            output = original(*args)
            write_objects(self.directory / 'objects', replacement)
            (output / 'manifest.json').write_bytes(canonical(manifest_object(replacement, sequence=5)))
            return output
        with patch.object(self.module, 'prepare_captured', side_effect=replace), \
                patch.object(self.module, 'tagged_release', return_value=None), \
                patch.object(self.module, 'require_signed'), \
                patch.object(self.module, 'production', return_value={'sequence': 6}), \
                patch.object(self.module, 'require_tag_digest'), \
                self.assertRaises(ValueError):
            self.run_release()

    def test_standalone_publish_rejects_replacement_report(self):
        replacement = copy.deepcopy(self.value)
        replacement['report']['replacement'] = True
        write_objects(self.directory / 'objects', replacement)
        directory = self.directory / 'sign'
        directory.mkdir()
        (directory / 'manifest.json').write_bytes(canonical(manifest_object(replacement, sequence=5)))
        with patch.object(self.module, 'publish_sealed') as sealed, \
                self.assertRaisesRegex(ValueError, 'dispatched SHA-256'):
            self.module.publish(directory, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan',
                                REL, report_hash(self.value))
        sealed.assert_not_called()

    def test_prepare_opens_each_artifact_once(self):
        from collections import Counter
        from frameworks_release import LIMITS
        paths = {str(self.directory / 'objects' / name) for name in LIMITS}
        counts = Counter()
        original_path_open, original_os_open = Path.open, os.open
        def path_open(path, *args, **kwargs):
            if str(path) in paths and (not args or 'r' in args[0]):
                counts[str(path)] += 1
            return original_path_open(path, *args, **kwargs)
        def os_open(path, flags, *args, **kwargs):
            if os.fspath(path) in paths and flags & os.O_ACCMODE == os.O_RDONLY:
                counts[os.fspath(path)] += 1
            return original_os_open(path, flags, *args, **kwargs)
        with patch('pathlib.Path.open', path_open), patch('os.open', os_open), \
                patch.object(self.module, 'tagged_release', return_value=None), patch.object(self.module, 'require_signed'):
            self.module.prepare(REL, report_hash(self.value), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
        self.assertEqual(counts, Counter({path: 1 for path in paths}))

    def test_prepare_uses_captured_bytes_if_evaluate_is_swapped_after_validation(self):
        original = self.module.validate_release
        path = self.directory / 'objects' / 'evaluate.json'
        def swap(*args):
            facts = original(*args)
            path.write_bytes(path.read_bytes().replace(b'"limit": 8', b'"limit": 8.0', 1))
            return facts
        with patch.object(self.module, 'validate_release', side_effect=swap), \
                patch.object(self.module, 'tagged_release', return_value=None), patch.object(self.module, 'require_signed'):
            result = self.module.prepare(REL, report_hash(self.value), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
        self.assertTrue((result / 'manifest.json').exists())

    def test_publish_opens_each_artifact_once(self):
        from collections import Counter
        from corpus_sealed import PublishedArtifact
        from frameworks_release import LIMITS
        directory = self.directory / 'sign'
        directory.mkdir()
        (directory / 'manifest.json').write_bytes(canonical(manifest_object(self.value, sequence=5)))
        paths = {str(self.directory / 'objects' / name) for name in LIMITS} | {str(directory / 'manifest.json')}
        counts = Counter()
        original_path_open, original_os_open = Path.open, os.open
        def path_open(path, *args, **kwargs):
            if str(path) in paths and (not args or 'r' in args[0]):
                counts[str(path)] += 1
            return original_path_open(path, *args, **kwargs)
        def os_open(path, flags, *args, **kwargs):
            if os.fspath(path) in paths and flags & os.O_ACCMODE == os.O_RDONLY:
                counts[os.fspath(path)] += 1
            return original_os_open(path, flags, *args, **kwargs)
        published = PublishedArtifact('sha256:' + 'a' * 64, 'b' * 64, 'c' * 64)
        with patch('pathlib.Path.open', path_open), patch('os.open', os_open), \
                patch.object(self.module, 'tagged_release', return_value=None), \
                patch.object(self.module, 'publish_sealed', return_value=published), \
                patch.object(self.module, 'require_tag_digest'), patch.object(self.module, 'production', return_value={'sequence': 6}):
            self.module.publish(directory, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        self.assertEqual(counts, Counter({path: 1 for path in paths}))

    def test_publish_uses_captured_bytes_if_evaluate_is_swapped_after_validation(self):
        from corpus_sealed import PublishedArtifact
        directory = self.directory / 'sign'
        directory.mkdir()
        (directory / 'manifest.json').write_bytes(canonical(manifest_object(self.value, sequence=5)))
        original = self.module.validate_release
        path = self.directory / 'objects' / 'evaluate.json'
        def swap(*args):
            facts = original(*args)
            path.write_bytes(path.read_bytes().replace(b'"limit": 8', b'"limit": 8.0', 1))
            return facts
        published = PublishedArtifact('sha256:' + 'a' * 64, 'b' * 64, 'c' * 64)
        with patch.object(self.module, 'validate_release', side_effect=swap), \
                patch.object(self.module, 'tagged_release', return_value=None), \
                patch.object(self.module, 'publish_sealed', return_value=published) as sealed, \
                patch.object(self.module, 'require_tag_digest'), patch.object(self.module, 'production', return_value={'sequence': 6}):
            self.module.publish(directory, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        sealed.assert_called_once()

    def test_publish_refuses_manifest_with_another_workflow_sequence(self):
        directory = self.directory / 'sign'
        directory.mkdir()
        (directory / 'manifest.json').write_bytes(canonical(manifest_object(self.value, sequence=6)))
        from corpus_sealed import PublishedArtifact
        published = PublishedArtifact('sha256:' + 'a' * 64, 'b' * 64, 'c' * 64)
        with patch.dict(os.environ, GITHUB_RUN_NUMBER='5'), patch.object(self.module, 'tagged_release', return_value=None), \
                patch.object(self.module, 'publish_sealed', return_value=published) as sealed, \
                patch.object(self.module, 'require_tag_digest'), \
                patch.object(self.module, 'production', return_value={'sequence': 7}), self.assertRaises(ValueError):
            self.module.publish(directory, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        sealed.assert_not_called()

    def test_publish_refuses_prepared_manifest_with_changed_report_hash(self):
        obj = manifest_object(self.value, sequence=5)
        obj['report']['sha256'] = 'f' * 64
        directory = self.directory / 'sign'
        directory.mkdir()
        (directory / 'manifest.json').write_bytes(canonical(obj))
        from corpus_sealed import PublishedArtifact
        published = PublishedArtifact('sha256:' + 'a' * 64, 'b' * 64, 'c' * 64)
        with patch.object(self.module, 'tagged_release', return_value=None), \
                patch.object(self.module, 'publish_sealed', return_value=published) as sealed, \
                patch.object(self.module, 'require_tag_digest'), \
                patch.object(self.module, 'production', return_value={'sequence': 6}), self.assertRaises(ValueError):
            self.module.publish(directory, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        sealed.assert_not_called()

    def test_publish_seals_captured_bytes_when_manifest_is_swapped(self):
        from corpus_sealed import PublishedArtifact
        data = canonical(manifest_object(self.value, sequence=5))
        directory = self.directory / 'sign'
        directory.mkdir()
        path = directory / 'manifest.json'
        path.write_bytes(data)
        def swap(*args):
            path.write_bytes(b'{"replaced":true}')
            return None
        published = PublishedArtifact('sha256:' + 'a' * 64, 'b' * 64, 'c' * 64)
        with patch.object(self.module, 'tagged_release', side_effect=swap), \
                patch.object(self.module, 'publish_sealed', create=True, return_value=published) as sealed, \
                patch.object(self.module, 'require_tag_digest', create=True), \
                patch.object(self.module, 'production', return_value={'sequence': 6}):
            self.module.publish(directory, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        self.assertEqual(sealed.call_args.args[0], data)

    def test_prepared_signing_refuses_non_go_evaluate_recipe_spelling(self):
        path = self.directory / 'objects' / 'evaluate.json'
        raw = path.read_bytes()
        self.assertIn(b'"limit": 8', raw)
        path.write_bytes(raw.replace(b'"limit": 8', b'"limit": 8.0', 1))
        with self.assertRaises(ValueError):
            self.module.prepare(REL, report_hash(self.value), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
        self.assertFalse((self.directory / 'sign' / 'manifest.json').exists())

    def test_signing_requires_recipe_bytes_from_release_row(self):
        for index, (left, right) in enumerate(((0, 0.0), (1, 1.0), (-0.0, 0))):
            value = state()
            value['row']['retrieval_recipe']['abstention']['threshold'] = left
            value['build']['retrieval_recipe']['abstention']['threshold'] = left
            value['report']['threshold'] = left
            bind(value)
            from frameworks_verified import row_sha256
            os.environ['VERIFIED_ROW_SHA256'] = row_sha256(value['row'])
            write_objects(self.directory / 'objects', value)
            candidate = manifest_object(value, sequence=5)
            publish_tag(self.registry, 'frameworks-' + REL, manifest_object(value, sequence=4))
            candidate['recipes']['retrieval']['abstention']['threshold'] = right
            data = canonical(candidate)
            sign_dir = self.directory / ('candidate-' + str(index))
            sign_dir.mkdir()
            (sign_dir / 'manifest.json').write_bytes(data)
            with patch.object(self.module, 'require_signed'), patch.object(self.module, 'document', return_value=data), \
                    patch.object(self.module, 'publish_sealed'), \
                    patch.object(self.module, 'production', return_value={'sequence': 6}):
                for action in ('prepare', 'publish'):
                    with self.subTest(left=left, right=right, action=action):
                        shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                        with self.assertRaisesRegex(ValueError, 'recipe.*release row|noncanonical frameworks recipe'):
                            if action == 'prepare':
                                self.module.prepare(REL, report_hash(value), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
                            else:
                                self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(value))

    def test_dump_singleton_selection_gates_both_signing_entrypoints(self):
        from frameworks_verified import verify
        use_fake_pg_restore(self, self.path / 'bin')
        value = state()
        objects = self.directory / 'objects'
        write_objects(objects, value)
        receipt = dict(line.split('=', 1) for line in verify(REL, report_hash(value), objects).splitlines())
        os.environ.update(VERIFIED_DUMP_SHA256=receipt['dump_sha256'], VERIFIED_SCHEMA_VERSION=receipt['schema_version'],
                          VERIFIED_ROW_SHA256=receipt['row_sha256'], VERIFIED_RECIPES_PLAIN=receipt['recipes_plain'])
        original = release_sql(2)
        header, row, suffix = original.split('\n', 2)
        self.assertTrue(header.startswith('COPY public.release (singleton, '))
        self.assertTrue(row.startswith('t\t'))
        cases = {
            'false': header + '\n' + 'f' + row[1:] + '\n' + suffix,
            'null': header + '\n' + r'\N' + row[1:] + '\n' + suffix,
            'missing': header.replace('singleton, ', '', 1) + '\n' + row[2:] + '\n' + suffix,
            'duplicate': header.replace('singleton, ', 'singleton, singleton, ', 1) + '\n' + 't\t' + row + '\n' + suffix,
            'true-false': header + '\n' + row + '\n' + 'f' + row[1:] + '\n' + suffix,
            'true-true': header + '\n' + row + '\n' + row + '\n' + suffix,
        }
        for name, data in cases.items():
            with self.subTest(case=name):
                bad = state()
                bad['dump'] = fake_dump(2, data=data)
                bind(bad)
                write_objects(objects, bad)
                with self.assertRaisesRegex(ValueError, 'release row'):
                    verify(REL, report_hash(bad), objects)
                sign_dir = self.directory / ('singleton-' + name)
                sign_dir.mkdir()
                (sign_dir / 'manifest.json').write_bytes(canonical(manifest_object(bad, sequence=5)))
                for action in ('prepare', 'publish'):
                    with self.subTest(action=action), self.assertRaisesRegex(ValueError, 'verified dump'):
                        if action == 'prepare':
                            self.module.prepare(REL, report_hash(bad), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
                        else:
                            self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(bad))
        self.assertEqual(calls(self.log), [])
        self.value = value
        write_objects(objects, value)
        self.run_release()
        obj = self.pushed('frameworks-' + REL)
        row = value['row']
        restored = dict(kind='frameworks', rel=REL, schema_version=row['schema_version'],
                        recipes={name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')},
                        counts=dict(versions=row['version_count'], controls=row['control_count']))
        result = self.released_updater(obj, restored)
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_every_released_updater_row_field_is_bound_before_signing(self):
        changes = {
            'kind': lambda obj: obj.update(corpus_kind='law'),
            'manifest.kind': lambda obj: obj.update(kind='other'),
            'rel': lambda obj: obj.update(rel='20990103'),
            'schema_version': lambda obj: obj.update(schema_version=1),
            'counts.versions': lambda obj: obj['counts'].update(versions=obj['counts']['versions'] + 1),
            'counts.controls': lambda obj: obj['counts'].update(controls=obj['counts']['controls'] + 1),
            'recipes.dense': lambda obj: obj['recipes']['dense'].update(model='other'),
            'recipes.chunk': lambda obj: obj['recipes']['chunk']['parameters'].update(limit=513),
            'recipes.lexical': lambda obj: obj['recipes']['lexical'].update(k1=1.3),
            'recipes.retrieval': lambda obj: obj['recipes']['retrieval']['abstention'].update(threshold=0.75),
        }
        for name, change in changes.items():
            candidate = manifest_object(self.value, sequence=5)
            change(candidate)
            data = canonical(candidate)
            sign_dir = self.directory / ('field-' + name)
            sign_dir.mkdir()
            (sign_dir / 'manifest.json').write_bytes(data)
            with patch.object(self.module, 'document', return_value=data):
                for action in ('prepare', 'publish'):
                    with self.subTest(field=name, action=action), self.assertRaises(ValueError):
                        if action == 'prepare':
                            self.module.prepare(REL, report_hash(self.value), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
                        else:
                            self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        self.assertEqual(calls(self.log), [])

    def test_publish_requires_manifest_counts_to_match_verified_row(self):
        sign_dir = self.directory / 'different-counts'
        sign_dir.mkdir()
        obj = manifest_object(self.value)
        obj['counts']['controls'] += 1
        (sign_dir / 'manifest.json').write_bytes(canonical(obj))
        with patch.object(self.module, 'tagged_release', return_value=None), patch.object(self.module, 'publish_sealed'), \
                patch.object(self.module, 'production', return_value={'sequence': 9}):
            with self.assertRaisesRegex(ValueError, 'counts.*release row'):
                self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))

    def test_publish_requires_manifest_to_bind_verified_dump(self):
        sign_dir = self.directory / 'different-dump'
        sign_dir.mkdir()
        obj = manifest_object(self.value)
        obj['dump']['sha256'] = '0' * 64
        (sign_dir / 'manifest.json').write_bytes(canonical(obj))
        with patch.object(self.module, 'tagged_release', return_value=None), patch.object(self.module, 'publish_sealed'), \
                patch.object(self.module, 'production', return_value={'sequence': 9}):
            with self.assertRaisesRegex(ValueError, 'verified dump'):
                self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))

    def test_four_pair_is_refused_before_signing(self):
        self.value = state_four()
        write_objects(self.directory / 'objects', self.value)
        with self.assertRaisesRegex(ValueError, 'not signable'):
            self.run_release()
        self.assertEqual(calls(self.log), [])

    def test_four_manifest_is_refused_by_direct_publisher(self):
        sign_dir = self.directory / 'direct-sign'
        sign_dir.mkdir()
        (sign_dir / 'manifest.json').write_bytes(canonical(manifest_object(state_four(), sequence=5)))
        with self.assertRaisesRegex(ValueError, 'not signable'):
            self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
        self.assertEqual(calls(self.log), [])

    def test_malformed_versions_are_refused_before_signing(self):
        for version in ([2], 2.0, '2', True):
            value = state()
            value['build']['recipe']['parameters']['retrieval_recipe']['version'] = version
            value['build']['retrieval_recipe']['version'] = version
            value['row']['retrieval_recipe']['version'] = version
            bind(value)
            write_objects(self.directory / 'objects', value)
            with self.subTest(version=version), self.assertRaises(ValueError):
                self.module.prepare(REL, report_hash(value), self.directory, MAIN, COMMIT, 5, 'dannyota/trachuan')
            self.assertEqual(calls(self.log), [])

    def test_signs_pushes_both_tags_and_keeps_signing_directory_clean(self):
        self.run_release()
        self.assertEqual(self.pushed('frameworks-' + REL), manifest_object(self.value, sequence=5))
        self.assertEqual(self.pushed('frameworks-production')['sequence'], 5)
        self.assertEqual({path.name for path in (self.directory / 'sign').iterdir()}, {'manifest.json'})
        log = calls(self.log)
        sign = next(call for call in log if call['args'][0] == 'sign-blob')
        self.assertNotEqual(Path(sign['args'][-1]), self.directory / 'sign/manifest.json')
        verify = next(call['args'] for call in log if call['args'][0] == 'verify-blob')
        self.assertIn('https://github.com/dannyota/trachuan/.github/workflows/frameworks-release.yml@refs/heads/main', verify)
        push = next(call for call in log if call['args'][0] == 'push')
        self.assertEqual(push['args'][1], f'{REPOSITORY}:frameworks-{REL}')
        self.assertNotEqual(Path(push['cwd']).resolve(), (self.directory / 'sign').resolve())
        self.assertIn('application/vnd.trachuan.corpus-release.v1', push['args'])
        self.assertEqual(log[-1]['args'][0], 'tag')
        self.assertTrue(log[-1]['args'][1].startswith(REPOSITORY + '@sha256:'))
        self.assertEqual(log[-1]['args'][2], 'frameworks-production')

    def test_dump_byte_mismatch_is_refused_before_signing_and_by_released_updater(self):
        from frameworks_verified import signable, verify
        use_fake_pg_restore(self, self.path / 'bin')
        value = state()
        value['row']['retrieval_recipe']['abstention']['threshold'] = 0.0
        value['build']['retrieval_recipe']['abstention']['threshold'] = 0.0
        value['report']['threshold'] = 0.0
        dumped = json.loads(json.dumps(value['row']['retrieval_recipe']))
        dumped['abstention']['threshold'] = 0
        value['dump'] = fake_dump(2, data=release_sql(2, ['t\tframeworks\t2\t' + json.dumps(dumped)]))
        bind(value)
        objects = self.directory / 'objects'
        write_objects(objects, value)
        output = verify(REL, report_hash(value), objects)
        verified = dict(line.split('=', 1) for line in output.splitlines())
        env = dict(VERIFIED_DUMP_SHA256=verified['dump_sha256'], VERIFIED_SCHEMA_VERSION=verified['schema_version'],
                   VERIFIED_ROW_SHA256=verified['row_sha256'], VERIFIED_RECIPES_PLAIN=verified['recipes_plain'])
        with self.assertRaisesRegex(ValueError, 'release row differs'):
            signable(REL, report_hash(value), objects, env)
        obj = manifest_object(value, sequence=5)
        row = value['row']
        restored = dict(kind='frameworks', rel=REL, schema_version=row['schema_version'],
                        recipes={name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')},
                        counts=dict(versions=row['version_count'], controls=row['control_count']))
        restored['recipes']['retrieval'] = dumped
        result = self.released_updater(obj, restored)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('restored release row differs from manifest', result.stderr)

    def test_signed_recipe_bytes_pass_latest_released_updater(self):
        from frameworks_verified import verify
        use_fake_pg_restore(self, self.path / 'bin')
        output = verify(REL, report_hash(self.value), self.directory / 'objects')
        verified = dict(line.split('=', 1) for line in output.splitlines())
        os.environ['VERIFIED_ROW_SHA256'] = verified['row_sha256']
        os.environ['VERIFIED_RECIPES_PLAIN'] = verified['recipes_plain']
        self.assertEqual(verified['recipes_plain'], '1')
        self.run_release()
        obj = self.pushed('frameworks-' + REL)
        row = self.value['row']
        restored = dict(kind='frameworks', rel=REL, schema_version=row['schema_version'],
                        recipes={name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')},
                        counts=dict(versions=row['version_count'], controls=row['control_count']))
        result = self.released_updater(obj, restored)
        self.assertEqual(result.returncode, 0, result.stderr)

    def released_updater(self, obj, restored):
        host = Path(__file__).resolve().parents[1] / 'host'
        pins = subprocess.run([sys.executable, '-I', str(host / 'updater/released_pins.py')],
                              capture_output=True, text=True, check=True).stdout.splitlines()
        released = host.parent / 'testdata/updaters/released' / pins[-1]
        script = '''import json, sys
sys.path.insert(0, sys.argv[1])
from updater.deploy_frameworks_steps import Steps
value = json.load(sys.stdin)
steps = Steps(None)
steps.settings = lambda row: None
steps.session = lambda *args: json.dumps(value['restored'])
steps.validate({'database_name': 'frameworks_' + value['manifest']['rel'], 'manifest': value['manifest']})
'''
        return subprocess.run([sys.executable, '-I', '-c', script, str(released)],
                              input=json.dumps(dict(manifest=obj, restored=restored)), capture_output=True, text=True)

    def test_production_moves_only_above_the_verified_sequence(self):
        for current, moved in ((4, True), (5, False), (6, False)):
            with self.subTest(current=current):
                publish_tag(self.registry, 'frameworks-production', manifest_object(state(PREVIOUS), sequence=current))
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                shutil.rmtree(self.directory / 'production', ignore_errors=True)
                shutil.rmtree(self.registry / ('frameworks-' + REL), ignore_errors=True)
                self.run_release()
                self.assertEqual(any(call['args'][0] == 'tag' for call in calls(self.log)), moved)
                self.assertEqual(self.pushed('frameworks-production')['sequence'], 5 if moved else current)
                self.assertEqual(self.pushed('frameworks-' + REL)['sequence'], 5)

    def tags(self):
        return {path.name: self.pushed(path.name)['sequence'] for path in self.registry.iterdir()}

    def test_an_older_sequence_never_moves_the_release_tag_back(self):
        self.run_release(sequence=6)
        self.assertEqual(self.tags(), {'frameworks-' + REL: 6, 'frameworks-production': 6})
        for sequence in (5, 6):
            with self.subTest(sequence=sequence):
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                with self.assertRaisesRegex(ValueError, f'frameworks-{REL} sequence 6 is not below release sequence {sequence}'):
                    self.run_release(sequence=sequence)
                self.assertEqual(self.tags(), {'frameworks-' + REL: 6, 'frameworks-production': 6})
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

    def test_unverifiable_release_tag_stops_before_signing(self):
        publish_tag(self.registry, 'frameworks-' + REL, manifest_object(self.value, sequence=4) | {'corpus_kind': 'law'})
        with self.assertRaisesRegex(ValueError, '^invalid frameworks corpus_kind$'):
            self.run_release()
        self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

    def test_unverifiable_production_stops_before_the_tag_moves(self):
        publish_tag(self.registry, 'frameworks-production', manifest_object(state(PREVIOUS), sequence=1) | {'corpus_kind': 'law'})
        with self.assertRaisesRegex(ValueError, '^invalid frameworks corpus_kind$'):
            self.run_release()
        self.assertFalse(any(call['args'][0] == 'tag' for call in calls(self.log)))

    def test_previous_is_checked_before_signing(self):
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier)
        link_previous(self.value, earlier, earlier_manifest)
        write_objects(self.directory / 'objects', self.value)
        with self.assertRaisesRegex(ValueError, '^signed frameworks manifest missing: frameworks-' + PREVIOUS + '$'):
            self.run_release()
        self.assertFalse(any(call['name'] == 'cosign' and call['args'][0] == 'sign-blob' for call in calls(self.log)))
        shutil.rmtree(self.directory / 'previous', ignore_errors=True)
        shutil.rmtree(self.directory / 'existing', ignore_errors=True)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        self.run_release()
        self.assertEqual(self.pushed('frameworks-' + REL)['previous'], PREVIOUS)

    def test_schema_three_is_signed_after_a_signed_schema_two_predecessor(self):
        from frameworks_verified import row_sha256
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        self.value = link_previous(state(schema_version=3), earlier, earlier_manifest)
        write_objects(self.directory / 'objects', self.value)
        with patch.dict(os.environ, VERIFIED_DUMP_SHA256=digest(self.value['dump']), VERIFIED_SCHEMA_VERSION='3',
                        VERIFIED_ROW_SHA256=row_sha256(self.value['row'])):
            self.run_release()
        signed = self.pushed('frameworks-' + REL)
        self.assertEqual((earlier_manifest['schema_version'], signed['schema_version'], signed['previous']), (2, 3, PREVIOUS))

    def test_previous_downstream_mismatch_stops_before_signing(self):
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        for field, pattern in (('manifest_sha256', '^downstream previous manifest hash differs from its signed manifest$'),
                               ('identity_sha256', '^downstream previous identity hash differs from its signed manifest$')):
            with self.subTest(field=field):
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.directory / 'previous', ignore_errors=True)
                shutil.rmtree(self.directory / 'existing', ignore_errors=True)
                shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                value = link_previous(state(), earlier, earlier_manifest)
                value['build']['downstream']['previous'][field] = '0' * 64
                if field == 'identity_sha256':
                    value['changes'] = value['changes'].replace(
                        digest(earlier['identity']).encode(), b'0' * 64)
                    bind(value)
                else:
                    rebind_build(value)
                write_objects(self.directory / 'objects', value)
                with self.assertRaisesRegex(ValueError, pattern):
                    self.run_release(report_sha256=report_hash(value))
                self.assertFalse(any(call['name'] == 'cosign' and call['args'][0] == 'sign-blob' for call in calls(self.log)))

    def test_resign_retry_rollback_predecessor_failures_and_all_signed_fields(self):
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier, sequence=3)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        link_previous(self.value, earlier, earlier_manifest)
        write_objects(self.directory / 'objects', self.value)
        self.run_release(sequence=5, commit=COMMIT)
        signed = self.pushed('frameworks-' + REL)

        def reset_dirs():
            self.log.unlink(missing_ok=True)
            for name in ('sign', 'previous', 'existing', 'production'):
                shutil.rmtree(self.directory / name, ignore_errors=True)

        reset_dirs()
        self.run_release(sequence=6, commit='b' * 40)
        retried = self.pushed('frameworks-' + REL)
        self.assertEqual(retried['sequence'], 6)
        self.assertEqual(retried['commit'], 'b' * 40)
        self.assertEqual(retried['downstream'], signed['downstream'])
        self.assertEqual(retried['previous'], signed['previous'])

        reset_dirs()
        rollback_dir = self.path / 'rollback-earlier'
        write_objects(rollback_dir / 'objects', earlier)
        from frameworks_verified import row_sha256
        with patch.dict(os.environ, VERIFIED_DUMP_SHA256=digest(earlier['dump']), VERIFIED_SCHEMA_VERSION='2',
                        VERIFIED_ROW_SHA256=row_sha256(earlier['row'])):
            with contextlib.redirect_stdout(io.StringIO()):
                self.module.release(PREVIOUS, report_hash(earlier), rollback_dir, MAIN, 'c' * 40, 7, 'dannyota/trachuan')
        rolled = self.pushed('frameworks-' + PREVIOUS)
        self.assertEqual(rolled['sequence'], 7)
        self.assertEqual(self.pushed('frameworks-production'), rolled)
        self.assertEqual(rolled['downstream'], earlier_manifest['downstream'])
        self.assertIsNone(rolled['previous'])

        reset_dirs()
        self.run_release(sequence=8, commit='d' * 40)
        resigned = self.pushed('frameworks-' + REL)
        self.assertEqual(resigned['sequence'], 8)
        self.assertEqual(resigned['downstream'], signed['downstream'])
        self.assertEqual(resigned['previous'], signed['previous'])

        resign_pred_failures = [
            ('predecessor rel mismatch',
             earlier_manifest | {'rel': '20981231', 'database': 'frameworks_20981231',
                                 'dump': dict(earlier_manifest['dump'], object='frameworks/20981231/frameworks.dump')},
             '^signed frameworks manifest differs from its tag: frameworks-' + PREVIOUS + '$'),
            ('predecessor report mismatch',
             earlier_manifest | {'report': dict(sha256='0' * 64, quality_pass=True)},
             '^previous report SHA-256 differs from its signed manifest$'),
            ('predecessor identity mismatch',
             earlier_manifest | {'downstream': dict(earlier_manifest['downstream'], identity_sha256='0' * 64)},
             '^downstream previous identity hash differs from its signed manifest$'),
        ]
        for name, bad_prev, pattern in resign_pred_failures:
            with self.subTest(resign_predecessor=name):
                reset_dirs()
                publish_tag(self.registry, 'frameworks-' + PREVIOUS, bad_prev)
                with self.assertRaisesRegex(ValueError, pattern):
                    self.run_release(sequence=9, commit='e' * 40)
                self.assertFalse((self.directory / 'sign').exists())
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        (self.registry / ('frameworks-' + PREVIOUS) / 'manifest.sigstore.json').write_bytes(b'{"mediaType":"legacy"}')
        reset_dirs()
        with self.assertRaisesRegex(ValueError, '^unsupported bundle format$'):
            self.run_release(sequence=9, commit='e' * 40)
        self.assertIn(['resolve', f'{REPOSITORY}:frameworks-{PREVIOUS}'], [call['args'] for call in calls(self.log)])
        self.assertFalse((self.directory / 'sign').exists())
        self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)

        expected_immutable = {'kind', 'version', 'corpus_kind', 'repository', 'rel', 'database', 'previous', 'dump',
                              'report', 'build_artifact_sha256', 'schema_version', 'extensions', 'recipes',
                              'counts', 'downstream'}
        self.assertEqual(set(signed) - self.module.RESIGN_MAY_CHANGE, expected_immutable)
        for field in sorted(expected_immutable):
            with self.subTest(binding_field=field):
                candidate = manifest_object(self.value, sequence=9, commit='e' * 40)
                candidate[field] = 'changed'
                with self.assertRaisesRegex(ValueError, '^signing again would change signed fields: ' + field + '$'):
                    self.module.require_resign_binding(resigned, candidate, 'frameworks-' + REL)

        publish_altered = [
            ('repository', 'repository', 'dntmakers/trachuan', lambda m: m.update(repository='dntmakers/trachuan')),
            ('previous', 'previous', 'dannyota/trachuan', lambda m: m.update(previous=None)),
            ('dump', 'dump', 'dannyota/trachuan', lambda m: m['dump'].update(sha256='0' * 64)),
            ('report', 'report', 'dannyota/trachuan', lambda m: m['report'].update(sha256='0' * 64)),
            ('build_artifact_sha256', 'build_artifact_sha256', 'dannyota/trachuan', lambda m: m.update(build_artifact_sha256='0' * 64)),
            ('extensions', 'extensions', 'dannyota/trachuan', lambda m: m['extensions'].update(ltree='1.4')),
            ('recipes', 'recipes', 'dannyota/trachuan', lambda m: m['recipes']['retrieval']['abstention'].update(threshold=0.75)),
            ('counts', 'counts', 'dannyota/trachuan', lambda m: m['counts'].update(controls=99)),
            ('downstream_identity', 'downstream', 'dannyota/trachuan', lambda m: m['downstream'].update(identity_sha256='0' * 64)),
            ('downstream_changes', 'downstream', 'dannyota/trachuan', lambda m: m['downstream'].update(changes_sha256='0' * 64)),
        ]
        for name, field, repo, mutate in publish_altered:
            with self.subTest(publish_altered=name):
                self.log.unlink(missing_ok=True)
                sign_dir = self.directory / ('sign-' + name)
                sign_dir.mkdir()
                candidate = manifest_object(self.value, sequence=9, commit='e' * 40)
                mutate(candidate)
                (sign_dir / 'manifest.json').write_bytes(canonical(candidate))
                pattern = ('^frameworks recipe differs from release row$' if field == 'recipes'
                           else '^frameworks manifest differs from verified dump$' if field == 'dump'
                           else '^frameworks manifest counts differ from release row$' if field == 'counts'
                           else '^signing again would change signed fields: repository$' if field == 'repository'
                           else '^frameworks manifest differs from validated release$')
                with patch.dict(os.environ, GITHUB_RUN_NUMBER='9'), self.assertRaisesRegex(ValueError, pattern):
                    self.module.publish(sign_dir, self.directory / ('prod-' + name), MAIN, 'e' * 40, repo, REL, report_hash(self.value))
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

        reset_dirs()
        changed_value = link_previous(state(), earlier, earlier_manifest)
        changed_value['row']['control_count'] = 999
        write_objects(self.directory / 'objects', changed_value)
        with self.assertRaisesRegex(ValueError, '^frameworks release row differs from verified dump$'):
            self.module.prepare(REL, report_hash(changed_value), self.directory, MAIN, 'e' * 40, 9, 'dannyota/trachuan')
        self.assertFalse((self.directory / 'sign').exists())
        self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

    def test_a_retry_of_a_signed_release_needs_no_active_previous(self):
        publish_tag(self.registry, 'frameworks-production', manifest_object(self.value, sequence=9))
        self.run_release(sequence=10)
        self.assertEqual(self.pushed('frameworks-' + REL)['sequence'], 10)
        self.assertEqual(self.pushed('frameworks-production')['sequence'], 10)

    def test_invalid_release_is_never_signed(self):
        self.value['report']['quality_pass'] = False
        write_objects(self.directory / 'objects', self.value)
        with self.assertRaisesRegex(ValueError, '^report quality_pass must be true$'):
            self.run_release()
        self.assertEqual(calls(self.log), [])
        self.assertFalse((self.directory / 'sign').exists())

    def test_report_must_have_the_dispatched_hash(self):
        for report_sha256, pattern in (('0' * 64, '^report differs from the dispatched SHA-256$'),
                                       ('short', '^invalid report SHA-256$')):
            with self.subTest(report_sha256=report_sha256), self.assertRaisesRegex(ValueError, pattern):
                self.run_release(report_sha256=report_sha256)
        self.assertEqual(calls(self.log), [])
        self.assertFalse((self.directory / 'sign').exists())

    def test_forged_consistent_set_is_refused_by_the_dispatched_hash(self):
        dispatched = report_hash(self.value)
        forged = state()
        forged['dump'] = b'forged dump'
        bind(forged)
        write_objects(self.directory / 'objects', forged)
        with self.assertRaisesRegex(ValueError, '^report differs from the dispatched SHA-256$'):
            self.run_release(report_sha256=dispatched)
        self.assertEqual(calls(self.log), [])

    def test_objects_other_than_the_verified_dump_are_never_signed(self):
        for name, verified, pattern in (
                ('dump', dict(VERIFIED_DUMP_SHA256='0' * 64), '^frameworks dump differs from the verified dump$'),
                ('schema', dict(VERIFIED_SCHEMA_VERSION='1'), '^frameworks dump differs from the verified dump$'),
                ('missing', dict(VERIFIED_DUMP_SHA256=''), '^invalid verified dump SHA-256$'),
                ('malformed', dict(VERIFIED_SCHEMA_VERSION='2.0'), '^invalid verified schema version$')):
            with self.subTest(name=name), patch.dict(os.environ, verified):
                with self.assertRaisesRegex(ValueError, pattern):
                    self.run_release()
                self.assertEqual(calls(self.log), [])
                self.assertFalse((self.directory / 'sign').exists())

    def test_wrong_ref_or_commit_prevents_signing(self):
        with self.assertRaisesRegex(ValueError, '^dispatch frameworks release from main$'):
            self.run_release(ref='refs/heads/other')
        with self.assertRaisesRegex(ValueError, '^invalid frameworks commit$'):
            self.run_release(commit='short')
        self.assertEqual(calls(self.log), [])

    def test_publish_refuses_a_manifest_from_another_commit(self):
        sign = self.directory / 'sign'
        sign.mkdir()
        (sign / 'manifest.json').write_bytes(canonical(manifest_object(self.value)))
        with self.assertRaisesRegex(ValueError, '^manifest source differs from workflow source$'):
            self.module.publish(sign, self.directory / 'production', MAIN, 'b' * 40, 'dannyota/trachuan', REL, report_hash(self.value))
        self.assertEqual(calls(self.log), [])

    def test_consistent_schema_1_is_refused_before_signing(self):
        value = state(schema_version=1)
        value['build']['recipe']['parameters']['schema_sha256'] = '0' * 64
        bind(value)
        write_objects(self.directory / 'objects', value)
        with patch.dict(os.environ, VERIFIED_DUMP_SHA256=digest(value['dump']), VERIFIED_SCHEMA_VERSION='1'):
            with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
                self.run_release(report_sha256=report_hash(value))
            self.assertEqual(calls(self.log), [])
            self.assertFalse((self.directory / 'sign').exists())
            sign = self.directory / 'sign'
            sign.mkdir()
            (sign / 'manifest.json').write_bytes(canonical(manifest_object(value, sequence=5)))
            with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
                self.module.publish(sign, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan', REL, report_hash(self.value))
            self.assertEqual(calls(self.log), [])

    def test_failed_signing_pushes_nothing(self):
        with patch.dict(os.environ, FAKE_BAD_SIGNATURE='1'), self.assertRaises(subprocess.CalledProcessError):
            self.run_release()
        self.assertFalse(any(call['args'][0] in ('push', 'tag') for call in calls(self.log)))

    def test_log_holds_no_signature_or_release_content(self):
        result = subprocess.run(self.command(),
                                env=os.environ | dict(GITHUB_REF=MAIN, GITHUB_SHA=COMMIT, GITHUB_RUN_NUMBER='5', GITHUB_REPOSITORY='dntmakers/trachuan',
                                                      PYTHONDONTWRITEBYTECODE='1'),
                                capture_output=True, text=True)
        if sys.platform == 'linux':
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('Linux sealed descriptors are required', result.stderr)
        text = result.stdout + result.stderr
        self.assertNotIn(SENTINEL, text)
        self.assertNotIn('SIGNATURE-ON-STDOUT', text)

    def test_cli_failure_prints_a_fixed_message_without_a_traceback(self):
        self.value['report']['quality_pass'] = SENTINEL
        write_objects(self.directory / 'objects', self.value)
        result = subprocess.run(self.command(),
                                env=os.environ | dict(GITHUB_REF=MAIN, GITHUB_SHA=COMMIT, GITHUB_RUN_NUMBER='5', GITHUB_REPOSITORY='dntmakers/trachuan',
                                                      PYTHONDONTWRITEBYTECODE='1'),
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertNotIn(SENTINEL, result.stdout + result.stderr)
        self.assertNotIn('Traceback', result.stderr)


if __name__ == '__main__':
    unittest.main()
