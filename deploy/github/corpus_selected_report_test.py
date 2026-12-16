from repositories_test_support import enable_dual_policy as setUpModule

from contextlib import redirect_stdout
import copy
import hashlib
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from corpus_manifest import create, main, validate_inputs
from corpus_upload import upload
from corpus_test_support import digest, git, save_fixture, save_older_shape, write_evidence, write_release_fixture

REL = '20990102_1'


class SelectedReportTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        self.repository = self.path / 'repository'
        self.row, self.report = write_release_fixture(self.path, self.repository)
        self.commit = git(self.repository, 'rev-parse', 'HEAD').decode().strip()
        from corpus_fixture_history import FixtureHistory, git as fixture_git
        history = patch('corpus_manifest.FixtureHistory', side_effect=lambda: FixtureHistory(self.repository))
        history.start()
        self.addCleanup(history.stop)
        warning_git = patch('corpus_warning.git', side_effect=lambda root, *args: fixture_git(self.repository, *args))
        warning_git.start()
        self.addCleanup(warning_git.stop)

    def upload(self):
        return validate_inputs('vn', REL, self.path, self.path / 'report.json')

    def sign(self):
        return create('dannyota/trachuan', self.commit, 2, 'vn', REL, self.path, self.path / 'report.json')

    def save_run(self, **fields):
        row = copy.deepcopy(self.row)
        row['run'].update(fields)
        (self.path / 'release.json').write_text(json.dumps(row))

    def assert_both_refuse(self, message=''):
        with self.assertRaisesRegex(ValueError, message):
            self.upload()
        with self.assertRaisesRegex(ValueError, message):
            self.sign()

    def test_version_four_is_refused_for_upload_and_first_signing(self):
        self.report.update(version=4, fixture_hashes={'Warnings': digest(b'[]')})
        self.report.pop('warning_cases')
        save_fixture(self.path, self.row, self.report)
        with patch('corpus_manifest.validate_report'):
            self.assert_both_refuse('new release requires report version 5')

    def test_warning_records_must_match_the_fixture_at_the_trusted_commit(self):
        case = dict(entry_id='effect-example', question='Question?', target='vn:vbpl:1#dieu-5',
                    acting='vn:vbpl:2#dieu-2', relation_kind='repeals')
        match = dict(carrier=case['target'], dir='in', kind='repeals', key='vn:vbpl:2',
                     in_release=True, source=case['acting'], target=case['target'], exact=True)
        search = [dict(mode=mode, limit=limit, detail=detail, match=copy.deepcopy(match))
                  for mode in ('exact', 'ann') for limit in (8, 20) for detail in ('compact', 'full')]
        fixture = json.dumps([case]).encode()
        record = dict(entry_id=case['entry_id'], outcome='applied', search=search, read=match)
        self.report.update(fixture_hashes=dict(self.report['fixture_hashes'], Warnings=digest(fixture)),
                           warning_cases=[record], not_run={})
        with patch('corpus_warning.git', return_value=fixture):
            save_fixture(self.path, self.row, self.report)
            self.sign()
            for change in ('kind', 'key', 'target', 'carrier', 'stale', 'order', 'duplicate', 'missing'):
                bad = copy.deepcopy(self.report)
                row = bad['warning_cases'][0]
                if change in ('kind', 'key', 'target', 'carrier'):
                    row['search'][0]['match'][change] = 'vn:vbpl:999#dieu-1'
                elif change == 'stale':
                    row.update(outcome='stale', reason='changed', search=[], read=None)
                elif change == 'order':
                    row['search'][0], row['search'][1] = row['search'][1], row['search'][0]
                elif change == 'duplicate':
                    bad['warning_cases'].append(copy.deepcopy(row))
                else:
                    del bad['warning_cases']
                save_fixture(self.path, self.row, bad)
                with self.subTest(change=change), self.assertRaises(ValueError):
                    self.sign()

    def test_matching_hashes_pass_upload_and_signing(self):
        self.upload()
        self.sign()

    def test_hashes_must_match_report_and_its_previous(self):
        for fields in (dict(eval_report_sha256='0' * 64), dict(previous_report_sha256='0' * 64),
                       dict(eval_report_sha256=self.row['run']['eval_report_sha256'].upper()),
                       dict(previous_report_sha256=None), dict(eval_report_sha256=1)):
            with self.subTest(fields=fields):
                self.save_run(**fields)
                self.assert_both_refuse()

    def test_none_cannot_publish(self):
        for field, message in (('eval_report_sha256', 'differs from the selected report'),
                               ('previous_report_sha256', 'differs from the frozen previous report')):
            with self.subTest(field=field):
                self.save_run(**{field: 'none'})
                self.assert_both_refuse(message)

    def test_changed_report_bytes_are_refused(self):
        path = self.path / 'report.json'
        path.write_bytes(path.read_bytes() + b' ')
        self.assert_both_refuse()

    def test_one_field_alone_is_refused_even_at_the_cutoff(self):
        for field in ('eval_report_sha256', 'previous_report_sha256'):
            row = copy.deepcopy(self.row)
            row['run'].pop(field)
            (self.path / 'release.json').write_text(json.dumps(row))
            with self.subTest(field=field), patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': REL}):
                self.assert_both_refuse()

    def test_older_shape_above_the_cutoff_is_refused(self):
        save_older_shape(self.path, self.row)
        self.assert_both_refuse()

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': REL})
    def test_older_shape_at_the_cutoff_passes_both(self):
        save_older_shape(self.path, self.row)
        self.upload()
        self.sign()

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_2'})
    def test_older_shape_below_the_cutoff_is_refused(self):
        save_older_shape(self.path, self.row)
        self.assert_both_refuse('release run has no selected report decision')

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': REL})
    def test_older_shape_skips_only_the_two_hash_checks(self):
        self.row['run']['unaccepted_gaps'] = 1
        save_older_shape(self.path, self.row)
        self.assert_both_refuse()
        self.row['run']['unaccepted_gaps'] = 0
        self.report['dump_sha256'] = digest(b'another dump')
        save_fixture(self.path, self.row, self.report)
        save_older_shape(self.path, self.row)
        self.assert_both_refuse()

    def run_cli(self, command, country='vn', list_files=False, check=True):
        row = json.loads((self.path / 'release.json').read_bytes())
        projection = dict(country=row['country'], rel=row['rel'], schema_version=row['schema_version'],
                          recipes={name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')})
        from manifest import canonical
        environment = dict(GITHUB_REF='refs/heads/main', GITHUB_SHA=self.commit, GITHUB_RUN_NUMBER='2',
                           GITHUB_REPOSITORY='dannyota/trachuan', VERIFIED_DUMP_SHA256=digest((self.path / 'corpus.dump').read_bytes()),
                           VERIFIED_ROW_SHA256=hashlib.sha256(canonical(projection)).hexdigest(), VERIFIED_RECIPES_PLAIN='1',
                           REPORT_SHA256=digest((self.path / 'report.json').read_bytes()),
                           RELEASE_SHA256=digest((self.path / 'release.json').read_bytes()))
        argv = ['corpus_manifest.py', command, country, REL, str(self.path), str(self.path / 'report.json')]
        argv += ['--list-files'] if list_files else []
        with patch.dict(os.environ, environment), patch('sys.argv', argv), \
                patch('corpus_registry.existing_release', return_value=None):
            if not check:
                main()
                return
            with patch('corpus_previous.check_remote', return_value=None):
                main()

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_2'})
    def test_cli_applies_the_cutoff_rule_to_create_and_validate(self):
        save_older_shape(self.path, self.row)
        for command in ('create', 'validate'):
            with self.subTest(command=command), self.assertRaisesRegex(ValueError, 'no selected report decision'):
                self.run_cli(command)
        self.assertFalse((self.path / 'manifest.json').exists())

    def test_cli_lists_and_signs_the_evidence_of_a_decision_release(self):
        output = io.StringIO()
        with redirect_stdout(output):
            self.run_cli('validate', list_files=True)
        self.assertEqual(output.getvalue().split(), ['corpus.dump', 'MANIFEST.sha256', 'report.json', 'release.json',
                                                     'build.json', 'findings.json', 'identity.jsonl', 'changes.jsonl'])
        with patch('corpus_previous.check_remote', return_value=None) as remote, redirect_stdout(io.StringIO()):
            self.run_cli('create', check=False)
        self.assertEqual(remote.call_args.kwargs['sidecars']['evidence'],
                         json.loads((self.path / 'manifest.json').read_bytes())['evidence'])

    def test_upload_refuses_a_gate_failure_before_any_remote_call(self):
        findings = json.loads((self.path / 'findings.json').read_bytes())
        findings['detectors']['unmatched_operative_claim']['complete'] = False
        write_evidence(self.path, self.row, self.report, findings=findings)
        from corpus_warning import WARNING_PATH
        from subprocess import run as git_run
        from types import SimpleNamespace
        fixture = git(self.repository, 'show', f'refs/heads/main:{WARNING_PATH}')
        with patch.dict(os.environ, OCI_S3_ENDPOINT='https://synthetic.invalid'), \
                patch('local_verifier.local_verifier', return_value=lambda *args: None), \
                patch('corpus_fixture_history.subprocess', SimpleNamespace(run=git_run)), \
                patch('corpus_warning.git', return_value=fixture), \
                patch('corpus_upload.require_settled') as settled, \
                patch('corpus_upload.subprocess.run') as run, \
                self.assertRaisesRegex(ValueError, 'detector not complete'):
            upload('vn', REL, self.path, self.path / 'report.json', 'dannyota/trachuan')
        settled.assert_not_called()
        run.assert_not_called()

    def test_validate_refuses_a_country_the_status_endpoint_does_not_serve(self):
        self.row['country'] = self.report['country'] = 'us'
        self.report['previous_diff']['previous']['country'] = 'us'
        save_fixture(self.path, self.row, self.report)
        with self.assertRaisesRegex(ValueError, 'public status'):
            self.run_cli('validate', country='us')


if __name__ == '__main__':
    unittest.main()
