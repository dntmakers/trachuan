from repositories_test_support import enable_dual_policy as setUpModule

import hashlib
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import corpus_manifest
from corpus_dump import projection
from corpus_test_support import create_without_warning_check, write_fixture
from manifest import canonical


class PreparedManifestBindingTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        self.row, self.report = write_fixture(self.path)
        self.report_sha256 = hashlib.sha256((self.path / 'report.json').read_bytes()).hexdigest()
        self.release_sha256 = hashlib.sha256((self.path / 'release.json').read_bytes()).hexdigest()
        self.data = create_without_warning_check('dannyota/trachuan', 'a' * 40, 1, 'vn', '20990102_1',
                                                 self.path, self.path / 'report.json')
        obj = json.loads(self.data)
        self.verified = dict(VERIFIED_DUMP_SHA256=obj['dump']['sha256'],
                             VERIFIED_ROW_SHA256=hashlib.sha256(canonical(projection(obj))).hexdigest(),
                             VERIFIED_RECIPES_PLAIN='1')

    def run_create(self, verified):
        env = dict(GITHUB_REF='refs/heads/main', GITHUB_SHA='a' * 40, GITHUB_RUN_NUMBER='1',
                   REPORT_SHA256=hashlib.sha256((self.path / 'report.json').read_bytes()).hexdigest(),
                   RELEASE_SHA256=hashlib.sha256((self.path / 'release.json').read_bytes()).hexdigest()) | verified
        argv = ['corpus_manifest.py', 'create', 'vn', '20990102_1', str(self.path), str(self.path / 'report.json')]
        with patch.dict(os.environ, env, clear=True), patch.object(sys, 'argv', argv), \
                patch('corpus_manifest.workflow', return_value='dannyota/trachuan'), \
                patch('corpus_registry.existing_release', return_value=None), \
                patch('corpus_previous.check_remote', return_value=None), \
                patch('corpus_manifest.validate_authorized'), \
                patch('corpus_manifest.create_from_inputs', return_value=self.data):
            corpus_manifest.main()

    def run_real_create(self):
        env = dict(GITHUB_REF='refs/heads/main', GITHUB_SHA='a' * 40, GITHUB_RUN_NUMBER='1',
                   REPORT_SHA256=self.report_sha256, RELEASE_SHA256=self.release_sha256) | self.verified
        argv = ['corpus_manifest.py', 'create', 'vn', '20990102_1', str(self.path), str(self.path / 'report.json')]
        with patch.dict(os.environ, env, clear=True), patch.object(sys, 'argv', argv), \
                patch('corpus_manifest.workflow', return_value='dannyota/trachuan'), \
                patch('corpus_manifest.validate_authorized'), \
                patch('corpus_registry.existing_release', return_value=None), \
                patch('corpus_previous.check_remote', return_value=None):
            corpus_manifest.main()

    def test_create_opens_each_artifact_once(self):
        from collections import Counter
        names = ('release.json', 'report.json', 'corpus.dump', 'MANIFEST.sha256', 'build.json',
                 'findings.json', 'identity.jsonl', 'changes.jsonl')
        paths = {str(self.path / name) for name in names}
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
        with patch('pathlib.Path.open', path_open), patch('os.open', os_open):
            self.run_real_create()
        self.assertEqual(counts, Counter({path: 1 for path in paths}))

    def test_create_uses_captured_row_if_source_is_swapped_after_validation(self):
        original = corpus_manifest.validated_inputs
        path = self.path / 'release.json'
        def swap(*args, **kwargs):
            result = original(*args, **kwargs)
            path.write_bytes(path.read_bytes().replace(b'"dense_weight": 1', b'"dense_weight": 1.0', 1))
            return result
        with patch('corpus_manifest.validated_inputs', side_effect=swap):
            self.run_real_create()
        self.assertTrue((self.path / 'manifest.json').exists())

    def test_non_go_recipe_spellings_in_row_report_and_manifest_are_refused(self):
        target = self.path / 'manifest.json'
        for name in ('release.json', 'report.json'):
            path = self.path / name
            original = path.read_bytes()
            self.assertIn(b'"dense_weight": 1', original)
            path.write_bytes(original.replace(b'"dense_weight": 1', b'"dense_weight": 1.0', 1))
            with self.subTest(name=name), self.assertRaises(ValueError):
                self.run_create(self.verified)
            self.assertFalse(target.exists())
            path.write_bytes(original)
        self.assertIn(b'"dense_weight":1', self.data)
        self.data = self.data.replace(b'"dense_weight":1', b'"dense_weight":1.0', 1)
        with self.assertRaises(ValueError):
            self.run_create(self.verified)
        self.assertFalse(target.exists())

    def test_missing_recipe_fields_fail_closed(self):
        from recipe_spelling import law
        with self.assertRaises(ValueError):
            law(b'{}', b'{}')

    def test_missing_or_mismatched_verification_never_writes_manifest(self):
        for changes in ({'VERIFIED_DUMP_SHA256': ''}, {'VERIFIED_ROW_SHA256': ''},
                        {'VERIFIED_DUMP_SHA256': 'b' * 64}, {'VERIFIED_ROW_SHA256': 'b' * 64},
                        {'VERIFIED_RECIPES_PLAIN': '0'}):
            target = self.path / 'manifest.json'
            target.unlink(missing_ok=True)
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.run_create(self.verified | changes)
            self.assertFalse(target.exists())
        self.run_create(self.verified)
        self.assertEqual((self.path / 'manifest.json').read_bytes(), self.data)
