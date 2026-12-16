from repositories_test_support import enable_dual_policy as setUpModule

import hashlib
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import corpus_manifest
import corpus_upload
from corpus_fixture_history import FixtureHistory, git as fixture_git
from corpus_test_support import git, write_release_fixture
from corpus_warning import WARNING_PATH, validate_authorized


class AuthorizationBoundaryTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.directory = self.root / 'release'
        self.directory.mkdir()
        self.repository = self.root / 'repository'
        self.row, self.report = write_release_fixture(self.directory, self.repository)
        self.report_path = self.directory / 'report.json'
        self.previous = json.loads((self.directory / 'previous-report.json').read_bytes())
        self.old_hash = hashlib.sha256(self.report_path.read_bytes()).hexdigest()
        case = dict(entry_id='effect-example', question='Question?', target='vn:vbpl:1#dieu-5',
                    acting='vn:vbpl:2#dieu-2', relation_kind='repeals')
        (self.repository / WARNING_PATH).write_text(json.dumps([case]))
        git(self.repository, 'add', WARNING_PATH)
        git(self.repository, 'commit', '--quiet', '-m', 'add warning case')
        self.commit = git(self.repository, 'rev-parse', 'HEAD').decode().strip()
        history = patch('corpus_manifest.FixtureHistory', side_effect=lambda: FixtureHistory(self.repository))
        history.start()
        self.addCleanup(history.stop)
        warning_git = patch('corpus_warning.git', side_effect=lambda root, *args: fixture_git(self.repository, *args))
        warning_git.start()
        self.addCleanup(warning_git.stop)

    def test_lone_surrogates_fail_before_the_trusted_commit_is_read(self):
        for location in ('carrier', 'metadata', 'key'):
            report = dict(self.report)
            if location == 'carrier':
                report['warning_cases'] = [{'search': [{'match': {'carrier': 'vn:vbpl:1#dieu-\ud800'}}]}]
            elif location == 'metadata':
                report['metadata'] = ['synthetic-sensitive\udfff']
            else:
                report['\ud800'] = 'synthetic-sensitive'
            report = json.loads(json.dumps(report).encode())
            for commit in ('refs/heads/main', self.commit):
                with self.subTest(location=location, commit=commit):
                    with patch('corpus_warning.git', side_effect=AssertionError('commit read')), \
                            self.assertRaises(ValueError) as caught:
                        validate_authorized(report, 'vn', commit=commit)
                    self.assertNotIsInstance(caught.exception, UnicodeEncodeError)
                    self.assertNotIn('synthetic-sensitive', str(caught.exception))
                    self.assertNotIn('d800', str(caught.exception))
                    self.assertNotIn('dfff', str(caught.exception))

    def test_supplementary_scalar_is_valid_at_the_trusted_commit(self):
        report = dict(self.report, metadata='\U0001f680')
        report['fixture_hashes'] = dict(report['fixture_hashes'], Warnings=hashlib.sha256(b'[]').hexdigest())
        self.assertIn(b'\\ud83d\\ude80', json.dumps(report).encode())
        for commit in ('refs/heads/main', self.commit):
            with self.subTest(commit=commit), patch('corpus_warning.git', return_value=b'[]'):
                validate_authorized(report, 'vn', commit=commit)

    def test_authorization_requires_a_trusted_commit_and_nothing_else(self):
        for commit in (None, '', 'main', 'refs/heads/other', 'A' * 40, 'a' * 39, 'a' * 41, 1):
            with self.subTest(commit=commit), patch('corpus_warning.git', side_effect=AssertionError('commit read')), \
                    self.assertRaisesRegex(ValueError, 'invalid trusted commit'):
                validate_authorized(self.report, 'vn', commit=commit)
        data = self.report_path.read_bytes()
        for kwargs in ({}, {'verified_report_hash': self.old_hash, 'report_bytes': data},
                       {'commit': 'refs/heads/main', 'verified_report_hash': self.old_hash, 'report_bytes': data}):
            with self.subTest(kwargs=list(kwargs)), patch('corpus_warning.git', side_effect=AssertionError('commit read')), \
                    self.assertRaises(TypeError):
                validate_authorized(self.report, 'vn', **kwargs)

    def test_validate_cli_rejects_old_fixture_at_local_main(self):
        args = ['corpus_manifest.py', 'validate', 'vn', self.report['rel'], str(self.directory), str(self.report_path)]
        with patch('sys.argv', args), self.assertRaisesRegex(ValueError, 'warning fixture differs'):
            corpus_manifest.main()

    def test_upload_rejects_old_fixture_before_network(self):
        with patch.dict(os.environ, {'OCI_S3_ENDPOINT': 'https://invalid.example'}), \
                patch('local_verifier.local_verifier', return_value=lambda *args: None), \
                patch('corpus_upload.require_settled') as settled, \
                self.assertRaisesRegex(ValueError, 'warning fixture differs'):
            corpus_upload.upload('vn', self.report['rel'], self.directory, self.report_path, 'dannyota/trachuan')
        settled.assert_not_called()

    def test_upload_dry_run_rejects_old_fixture_at_local_main(self):
        args = ['corpus_upload.py', '--dry-run', '--repository', 'dannyota/trachuan', 'vn', self.report['rel'],
                str(self.directory), str(self.report_path)]
        with patch.dict(os.environ, {'GITHUB_REPOSITORY': 'dannyota/trachuan'}), \
                patch('sys.argv', args), self.assertRaisesRegex(ValueError, 'warning fixture differs'):
            corpus_upload.main()

    def test_unsigned_manifest_creation_rejects_old_fixture_at_workflow_commit(self):
        args = ['corpus_manifest.py', 'create', 'vn', self.report['rel'], str(self.directory), str(self.report_path)]
        env = {'GITHUB_REF': 'refs/heads/main', 'GITHUB_SHA': self.commit, 'GITHUB_RUN_NUMBER': '1',
               'REPORT_SHA256': self.old_hash, 'RELEASE_SHA256': hashlib.sha256((self.directory / 'release.json').read_bytes()).hexdigest()}
        with patch.dict(os.environ, env), patch('sys.argv', args), patch('corpus_manifest.workflow', return_value='dannyota/trachuan'), \
                patch('corpus_previous.check_remote', return_value=self.previous), \
                patch('corpus_registry.existing_release', return_value=None), \
                self.assertRaisesRegex(ValueError, 'warning fixture differs'):
            corpus_manifest.main()

    def test_manifest_creation_refuses_an_already_signed_release_before_any_check(self):
        args = ['corpus_manifest.py', 'create', 'vn', self.report['rel'], str(self.directory), str(self.report_path)]
        env = {'GITHUB_REF': 'refs/heads/main', 'GITHUB_SHA': self.commit, 'GITHUB_RUN_NUMBER': '1'}
        signed = dict(country='vn', rel=self.report['rel'], schema_version=self.row['schema_version'], report={'sha256': self.old_hash})
        with patch.dict(os.environ, env), patch('sys.argv', args), patch('corpus_manifest.workflow', return_value='dannyota/trachuan'), \
                patch('corpus_previous.check_remote') as remote, \
                patch('corpus_registry.existing_release', return_value=signed), \
                patch('corpus_manifest.validated_inputs', side_effect=AssertionError('inputs read')), \
                self.assertRaisesRegex(ValueError, 'is already signed: sign it again with an empty release SHA-256'):
            corpus_manifest.main()
        remote.assert_not_called()
        self.assertFalse((self.directory / 'manifest.json').exists())
