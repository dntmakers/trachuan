import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from corpus_comparison_test import reports
from corpus_test_support import recipe_fixture, retrieval_recipe


class CorpusPreviousTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        self.previous, self.report = reports()
        self.data = json.dumps({key: value for key, value in self.previous.items() if key != 'retrieval_recipe'}).encode()
        self.digest = hashlib.sha256(self.data).hexdigest()
        self.report['previous_diff']['previous']['report_sha256'] = self.digest
        self.manifest = dict(country='vn', rel='20990101_1', report={'sha256': self.digest}, recipes={'retrieval': self.previous['retrieval_recipe']})
        self.calls = []

    def client(self, args):
        self.calls.append(args)
        if args[0] == 'head-object':
            return dict(ContentLength=len(self.data), ETag='opaque')
        Path(args[-1]).write_bytes(self.data)
        return dict(ETag='opaque', ContentRange=f'bytes 0-{len(self.data) - 1}/{len(self.data)}')

    def verify(self, report=None, manifest=None, client=None, run=None, sidecars=None):
        from corpus_previous import verified_previous
        with patch('corpus_registry.release', return_value=manifest or self.manifest):
            candidate = report or self.report
            row = recipe_fixture(candidate['retrieval_recipe'])[0]
            if run is not None:
                row['run'] = run
            return verified_previous(candidate, self.path, client or self.client, 'dannyota/trachuan', release_row=row, sidecars=sidecars)

    def test_report_that_is_not_a_json_object_is_refused(self):
        for data in (b'null', b'[]', b'[{}]', b'7', b'1.5', b'true', b'"report"'):
            digest = hashlib.sha256(data).hexdigest()
            self.data = data
            self.report['previous_diff']['previous']['report_sha256'] = digest
            manifest = self.manifest | dict(report={'sha256': digest})
            with self.subTest(data=data), self.assertRaisesRegex(ValueError, 'previous report must be a JSON object'):
                self.verify(manifest=manifest)

    def test_findings_that_are_not_a_json_object_are_refused(self):
        from corpus_previous import validate_previous_findings
        for data in (b'null', b'[]', b'7', b'true', b'"findings"'):
            with self.subTest(data=data), \
                    self.assertRaisesRegex(ValueError, 'predecessor findings must be a JSON object'):
                validate_previous_findings(data, self.manifest, '20990102_1')

    def test_decision_release_compares_its_predecessor_with_the_signed_evidence(self):
        run = dict(eval_report_sha256='e' * 64)
        sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256='none', identity_sha256='none'))
        self.assertEqual(self.verify(run=run, sidecars=sidecars), self.previous)
        with self.assertRaisesRegex(ValueError, 'evidence checked'):
            self.verify(run=run)
        evidence = dict(findings_sha256='a' * 64, identity_sha256='b' * 64, changes_sha256='c' * 64)
        with self.assertRaisesRegex(ValueError, 'previous signed manifest'):
            self.verify(manifest=self.manifest | dict(evidence=evidence), run=run, sidecars=sidecars)
        named = dict(predecessor=dict(rel='20990101_1', findings_sha256='a' * 64, identity_sha256='b' * 64))
        self.assertEqual(self.verify(manifest=self.manifest | dict(evidence=evidence), run=run, sidecars=named), self.previous)

    def test_opted_in_fetches_signed_predecessor_findings(self):
        from gap_profile import DETECTORS
        detectors = {spec['id']: dict(complete=True, severity=spec['severity'], observed=0, not_observable=0, excluded=0)
                     for spec in DETECTORS if spec['id'] != 'knowledge_stale'}
        findings = dict(schema=2, bindings=dict(rel='20990101_1', dump_sha256='sha256:' + 'a' * 64,
                        build_artifact_sha256='sha256:' + 'b' * 64, report_sha256='sha256:' + self.digest,
                        detector_registry_sha256='sha256:26b1fc88be8a44fd4c63d51ce161794681e3fa8534530c95def3c56e5569e3f9',
                        predecessor_rel='20981231', predecessor_findings_sha256='none'),
                        detectors=detectors, findings=[], new=[], gone=[], carried=[], unmatched=[])
        raw = json.dumps(findings).encode()
        digest = hashlib.sha256(raw).hexdigest()
        manifest = self.manifest | dict(dump=dict(sha256='a' * 64), previous='20981231', build_artifact_sha256='b' * 64,
                                        evidence=dict(findings_sha256=digest, identity_sha256='c' * 64, changes_sha256='d' * 64))
        sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256=digest, identity_sha256='c' * 64))
        run = dict(eval_report_sha256='e' * 64, gap_policy={'registry_sha256':'unused'})
        def client(args):
            key = args[args.index('--key') + 1]
            body = raw if key.endswith('/findings.json') else self.data
            if args[0] == 'head-object':
                return dict(ContentLength=len(body), ETag='opaque')
            Path(args[-1]).write_bytes(body)
            return dict(ETag='opaque', ContentRange=f'bytes 0-{len(body) - 1}/{len(body)}')
        self.assertEqual(self.verify(manifest=manifest, client=client, run=run, sidecars=sidecars), self.previous)
        self.assertEqual(sidecars['previous_findings'], findings)
        wrong_sidecars = dict(predecessor=sidecars['predecessor'] | {'rel': '20990101_2'})
        with self.assertRaisesRegex(ValueError, 'predecessor identity'):
            self.verify(manifest=manifest, client=client, run=run, sidecars=wrong_sidecars)
        with self.assertRaises(ValueError):
            self.verify(manifest=manifest | {'evidence': manifest['evidence'] | {'findings_sha256': '0' * 64}},
                        client=client, run=run, sidecars=sidecars)
        absent = dict(predecessor=dict(rel='20990101_1', findings_sha256='none', identity_sha256='none'))
        self.verify(manifest=self.manifest, run=run, sidecars=absent)
        self.assertIsNone(absent['previous_findings'])
        def missing_client(args):
            if args[args.index('--key') + 1].endswith('/findings.json'):
                raise FileNotFoundError('promised findings')
            return client(args)
        with self.assertRaises(FileNotFoundError):
            self.verify(manifest=manifest, client=missing_client, run=run, sidecars=sidecars)
        for label, bad in [('substituted', raw + b' '), ('truncated', raw[:-1])]:
            with self.subTest(label=label):
                old = raw
                raw = bad
                try:
                    with self.assertRaises(ValueError):
                        self.verify(manifest=manifest, client=client, run=run, sidecars=sidecars)
                finally:
                    raw = old
        bad_finding = copy.deepcopy(findings)
        bad_finding['bindings']['rel'] = '20990101_2'
        for payload in (json.dumps(bad_finding).encode(), b'{"schema":2,"schema":2}'):
            raw = payload
            digest = hashlib.sha256(raw).hexdigest()
            forged_manifest = manifest | {'evidence': manifest['evidence'] | {'findings_sha256': digest}}
            forged_sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256=digest, identity_sha256='c' * 64))
            with self.assertRaises(ValueError):
                self.verify(manifest=forged_manifest, client=client, run=run, sidecars=forged_sidecars)

        from corpus_gap_policy import MIGRATION_REGISTRY_SHA256
        from gap_profile import DETECTOR_HASHES, RECIPE_HASHES
        schema3 = copy.deepcopy(findings)
        schema3['schema'] = 3
        schema3['gap_policy'] = dict(registry_sha256=MIGRATION_REGISTRY_SHA256,
                                     migrations=[dict(name='knowledge-stale/1', kind='knowledge_stale', mode='observe')])
        schema3['stage_gaps'] = []
        schema3['bindings']['detector_registry_sha256'] = 'sha256:' + DETECTOR_HASHES['observe']
        schema3['bindings']['evidence_recipe_sha256'] = 'sha256:' + RECIPE_HASHES['observe']
        schema3['bindings']['stage_gaps_sha256'] = 'sha256:' + hashlib.sha256(b'[]').hexdigest()
        schema3['detectors']['knowledge_stale'] = dict(complete=True, severity='review', observed=0, not_observable=0, excluded=0)
        raw = json.dumps(schema3).encode()
        digest = hashlib.sha256(raw).hexdigest()
        schema3_manifest = manifest | {'evidence': manifest['evidence'] | {'findings_sha256': digest}}
        schema3_sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256=digest, identity_sha256='c' * 64))
        self.verify(manifest=schema3_manifest, client=client, run=run, sidecars=schema3_sidecars)
        self.assertEqual(schema3_sidecars['previous_findings'], schema3)
        from corpus_gap_policy import findings_hash
        schema3['gap_policy']['migrations'][0]['mode'] = 'enforce'
        schema3['bindings']['detector_registry_sha256'] = 'sha256:' + DETECTOR_HASHES['enforce']
        schema3['bindings']['evidence_recipe_sha256'] = 'sha256:' + RECIPE_HASHES['enforce']
        row = ['build', 'vn:1', 'knowledge_stale', 'claim-1:text']
        key = findings_hash(['knowledge_stale', 'stage_item', row[:2], row[3]])
        schema3['stage_gaps'] = [dict(stage=row[0], item_key=row[1], kind=row[2], detail=row[3], finding_key=key)]
        schema3['bindings']['stage_gaps_sha256'] = findings_hash([row])
        schema3['detectors']['knowledge_stale'] = dict(complete=True, severity='blocking', observed=1, not_observable=0, excluded=0)
        schema3['findings'] = [dict(key=key, detector='knowledge_stale', subject=dict(type='stage_item', fields=row[:2]),
                                    discriminator=row[3], fingerprint='sha256:' + 'a' * 64, semantics=2,
                                    severity='blocking', first_rel='20990101_1', status='accepted', carried=False)]
        schema3['new'] = [key]
        raw = json.dumps(schema3).encode()
        digest = hashlib.sha256(raw).hexdigest()
        schema3_manifest['evidence']['findings_sha256'] = digest
        schema3_sidecars['predecessor']['findings_sha256'] = digest
        self.verify(manifest=schema3_manifest, client=client, run=run, sidecars=schema3_sidecars)
        schema3['findings'][0]['status'] = 'open'
        raw = json.dumps(schema3).encode()
        digest = hashlib.sha256(raw).hexdigest()
        schema3_manifest['evidence']['findings_sha256'] = digest
        schema3_sidecars['predecessor']['findings_sha256'] = digest
        with self.assertRaises(ValueError):
            self.verify(manifest=schema3_manifest, client=client, run=run, sidecars=schema3_sidecars)
        from corpus_gap_policy import findings_hash
        carried = copy.deepcopy(findings)
        subject = ['vn:1', 'dieu-1', '0']
        carried_key = findings_hash(['unmatched_operative_claim', 'claim', subject, ''])
        carried['findings'] = [dict(key=carried_key, detector='unmatched_operative_claim', subject=dict(type='claim', fields=subject),
                                   discriminator='', fingerprint='sha256:' + 'a' * 64, semantics=1, severity='info',
                                   first_rel='20981231', status='accepted', carried=True)]
        carried['carried'] = [carried_key]
        for first_rel, accepted in (('20981231', True), ('20990101_1', False)):
            carried['findings'][0]['first_rel'] = first_rel
            raw = json.dumps(carried).encode()
            digest = hashlib.sha256(raw).hexdigest()
            carried_manifest = manifest | {'evidence': manifest['evidence'] | {'findings_sha256': digest}}
            carried_sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256=digest, identity_sha256='c' * 64))
            try:
                self.verify(manifest=carried_manifest, client=client, run=run, sidecars=carried_sidecars)
                actual = True
            except ValueError:
                actual = False
            self.assertEqual(actual, accepted)
        mutations = []
        for field, value in (('observed', True), ('complete', False), ('severity', 'blocking')):
            candidate = copy.deepcopy(findings)
            candidate['detectors']['external_report'][field] = value
            mutations.append(json.dumps(candidate).encode())
        candidate = copy.deepcopy(findings)
        candidate['bindings']['detector_registry_sha256'] = 'sha256:' + '0' * 64
        mutations.append(json.dumps(candidate).encode())
        candidate = copy.deepcopy(findings)
        del candidate['carried']
        mutations.append(json.dumps(candidate).encode())
        mutations.extend((json.dumps(findings).replace('"observed": 0', '"observed": -0', 1).encode(),
                          json.dumps(findings).replace('"rel": "20990101_1"', '"rel": "\\\\ud800"', 1).encode()))
        for payload in mutations:
            raw = payload
            digest = hashlib.sha256(raw).hexdigest()
            forged_manifest = manifest | {'evidence': manifest['evidence'] | {'findings_sha256': digest}}
            forged_sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256=digest, identity_sha256='c' * 64))
            with self.assertRaises(ValueError):
                self.verify(manifest=forged_manifest, client=client, run=run, sidecars=forged_sidecars)
        vectors = json.loads((Path(__file__).parent / 'testdata/gap-policy/predecessor-transport.json').read_bytes())
        for vector in vectors:
            with self.subTest(vector=vector['name']):
                change = vector['change']
                candidate = copy.deepcopy(findings)
                if change == 'identity':
                    candidate['bindings']['rel'] = '20990101_2'
                raw = b'{"schema":2,"schema":2}' if change == 'malformed' else json.dumps(candidate).encode()
                digest = hashlib.sha256(raw).hexdigest()
                current_manifest = manifest | {'evidence': manifest['evidence'] | {'findings_sha256': digest}}
                current_sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256=digest, identity_sha256='c' * 64))
                if change == 'signed_absence':
                    current_manifest = self.manifest
                    current_sidecars = dict(predecessor=dict(rel='20990101_1', findings_sha256='none', identity_sha256='none'))
                elif change == 'substitution':
                    raw += b' '
                elif change == 'truncation':
                    raw = raw[:-1]
                def vector_client(args):
                    key = args[args.index('--key') + 1]
                    if change == 'missing' and key.endswith('/findings.json'):
                        raise FileNotFoundError('promised findings')
                    return client(args)
                try:
                    self.verify(manifest=current_manifest, client=vector_client, run=run, sidecars=current_sidecars)
                    accepted = True
                except (ValueError, FileNotFoundError):
                    accepted = False
                self.assertEqual(accepted, vector['accept'])

    def test_historical_raw_exact_limit_and_overflow(self):
        from corpus_previous import validate_previous_findings
        fixture = json.loads((Path(__file__).parent / 'testdata/gap-policy/historical-raw-vectors.json').read_bytes())
        payload = fixture['cases'][0]['payload'].encode()
        limit = 16 * 1024**2
        padded = payload + b' ' * (limit - len(payload))
        validate_previous_findings(padded, fixture['manifest'], fixture['current_rel'])
        with self.assertRaises(ValueError):
            validate_previous_findings(padded + b' ', fixture['manifest'], fixture['current_rel'])
        class BytesSubclass(bytes):
            pass
        for invalid in (payload.decode(), bytearray(payload), BytesSubclass(payload), None):
            with self.subTest(kind=type(invalid).__name__), self.assertRaises(ValueError):
                validate_previous_findings(invalid, fixture['manifest'], fixture['current_rel'])

    def test_shared_historical_raw_vectors(self):
        from corpus_previous import validate_previous_findings
        fixture = json.loads((Path(__file__).parent / 'testdata/gap-policy/historical-raw-vectors.json').read_bytes())
        for case in fixture['cases']:
            with self.subTest(name=case['name']):
                try:
                    validate_previous_findings(case['payload'].encode(), fixture['manifest'], fixture['current_rel'])
                    accepted = True
                except ValueError:
                    accepted = False
                self.assertEqual(accepted, case['accept'])

    def test_shared_predecessor_wire_vectors(self):
        from corpus_gap_policy import findings_hash
        from corpus_previous import MAX_INT, bounded_ordinal, finding_shape, predecessor_json, release_key
        from gap_profile import DETECTORS
        vectors = json.loads((Path(__file__).parent / 'testdata/gap-policy/predecessor-vectors.json').read_bytes())
        for value, claim, ocr in vectors['ordinals']:
            with self.subTest(ordinal=value):
                self.assertEqual(bounded_ordinal(value, 0), claim)
                self.assertEqual(bounded_ordinal(value, 1), ocr)
        for token, allowed in vectors['counts']:
            with self.subTest(count=token):
                try:
                    value = predecessor_json(token.encode())
                    actual = type(value) is int and 0 <= value <= MAX_INT
                except ValueError:
                    actual = False
                self.assertEqual(actual, allowed)
        for value, allowed in vectors['releases']:
            with self.subTest(release=value):
                try:
                    release_key(value)
                    actual = True
                except ValueError:
                    actual = False
                self.assertEqual(actual, allowed)
        for left, right, expected in vectors['order']:
            self.assertEqual((release_key(left) > release_key(right)) - (release_key(left) < release_key(right)), expected)
        self.assertLess(release_key('20990101_' + '9' * 5000), release_key('20990101_1' + '0' * 5000))
        specs = {spec['id']: spec for spec in DETECTORS}
        subjects = {'unmatched_operative_claim': ('claim', ['vn:1', 'dieu-1', '0'], ''),
                    'raw_field_not_normalized': ('document', ['vn:1'], 'title'),
                    'external_report': ('report', ['eval', 'case-1'], 'none')}
        for detector, status, carried, severity, allowed in vectors['historical']:
            subject, fields, discriminator = subjects[detector]
            finding = dict(key=findings_hash([detector, subject, fields, discriminator]), detector=detector,
                           subject=dict(type=subject, fields=fields), discriminator=discriminator,
                           fingerprint='sha256:' + 'a' * 64, semantics=1, severity=severity,
                           first_rel='20990101', status=status, carried=carried)
            with self.subTest(detector=detector, status=status, carried=carried, severity=severity):
                try:
                    finding_shape(finding, specs[detector], '20990101', 2)
                    actual = True
                except ValueError:
                    actual = False
                self.assertEqual(actual, allowed)

    def test_predecessor_finding_types_do_not_depend_on_status_or_carry(self):
        from corpus_gap_policy import findings_hash
        from corpus_previous import finding_shape
        from gap_profile import DETECTORS
        spec = next(spec for spec in DETECTORS if spec['id'] == 'external_report')
        fields = ['eval', 'case-1']
        base = dict(key=findings_hash(['external_report', 'report', fields, 'none']), detector='external_report',
                    subject=dict(type='report', fields=fields), discriminator='none', fingerprint='sha256:' + 'a' * 64,
                    semantics=1, severity='review', first_rel='20990101', status='open', carried=False)
        values = (None, True, 3, [], {})
        for status in ('open', 'accepted'):
            for carried in (False, True):
                for field in ('key', 'detector', 'subject', 'discriminator', 'fingerprint', 'severity', 'first_rel', 'status'):
                    for value in values:
                        finding = copy.deepcopy(base)
                        finding.update(status=status, carried=carried)
                        finding[field] = value
                        with self.subTest(status=status, carried=carried, field=field, value=value), self.assertRaises(ValueError):
                            finding_shape(finding, spec, '20990101', 2)
                for field in ('semantics', 'carried'):
                    for value in (None, '1', [], {}):
                        finding = copy.deepcopy(base)
                        finding.update(status=status, carried=carried)
                        finding[field] = value
                        with self.subTest(status=status, carried=carried, field=field, value=value), self.assertRaises(ValueError):
                            finding_shape(finding, spec, '20990101', 2)

    def test_previous_forwards_the_explicit_verifier(self):
        from corpus_previous import verified_previous
        verifier = lambda *args: None
        with patch('corpus_registry.release', return_value=self.manifest) as release:
            verified_previous(self.report, self.path, self.client, 'dannyota/trachuan',
                              release_row=recipe_fixture(self.report['retrieval_recipe'])[0], verifier=verifier)
        self.assertIs(release.call_args.kwargs['verifier'], verifier)

    def test_older_shape_skips_the_evidence_comparison(self):
        self.assertEqual(self.verify(run=dict(complete=True)), self.previous)

    def test_downloads_bounded_previous_report_and_checks_both_hashes(self):
        self.assertEqual(self.verify(), self.previous)
        self.assertEqual(self.calls[1][self.calls[1].index('--key') + 1], 'vn/20990101_1/report.json')
        self.assertIn('--if-match', self.calls[1])
        self.assertIn('--range', self.calls[1])

    def test_refuses_mismatch_against_either_hash_or_identity(self):
        report = copy.deepcopy(self.report)
        report['previous_diff']['previous']['report_sha256'] = '0' * 64
        with self.assertRaises(ValueError):
            self.verify(report=report)
        for manifest in (self.manifest | {'report': {'sha256': '0' * 64}},
                         self.manifest | {'rel': '20990101_2'}):
            with self.subTest(manifest=manifest), self.assertRaises(ValueError):
                self.verify(manifest=manifest)

    def test_refuses_missing_file_signature_failure_and_oversize(self):
        from corpus_previous import verified_previous
        for error in (FileNotFoundError('missing report'), ValueError('signature')):
            with patch('corpus_registry.release', side_effect=error), self.assertRaises(type(error)):
                verified_previous(self.report, self.path, self.client, 'dannyota/trachuan')
        with self.assertRaises(ValueError):
            self.verify(client=lambda args: dict(ContentLength=16 * 1024**2 + 1, ETag='opaque'))

    def test_previous_report_field_case_aliases_are_rejected_before_binding(self):
        baseline = json.loads(self.data)
        for case in ('v1-retrieval', 'v2-retrieval-pair', 'v2-retrieval-only', 'version-only', 'version-pair',
                     'unicode-version', 'country-only', 'country-pair'):
            with self.subTest(case=case):
                prior = copy.deepcopy(baseline)
                if case == 'v1-retrieval':
                    prior['Retrieval_recipe'] = {}
                elif case.startswith('v2-retrieval'):
                    prior.update(version=2, scorer='agent-eval/5')
                    if case.endswith('pair'):
                        prior['retrieval_recipe'] = self.manifest['recipes']['retrieval']
                    prior['Retrieval_recipe'] = {}
                elif case == 'version-only':
                    prior['Version'] = prior.pop('version')
                elif case == 'version-pair':
                    prior['Version'] = prior['version']
                elif case == 'unicode-version':
                    prior['verſion'] = prior['version']
                elif case == 'country-only':
                    prior['Country'] = prior.pop('country')
                else:
                    prior['Country'] = prior['country']
                self.data = json.dumps(prior).encode()
                digest = hashlib.sha256(self.data).hexdigest()
                self.report['previous_diff']['previous']['report_sha256'] = digest
                self.manifest['report']['sha256'] = digest
                with patch('corpus_previous.bind_previous_recipe', side_effect=AssertionError('binding reached')), \
                        self.assertRaisesRegex(ValueError, 'invalid report field name'):
                    self.verify()

    def test_version_one_predecessor_payload_is_refused_before_binding(self):
        self.data = json.dumps(self.previous).encode()
        digest = hashlib.sha256(self.data).hexdigest()
        self.report['previous_diff']['previous']['report_sha256'] = digest
        self.manifest['report']['sha256'] = digest
        with patch('corpus_previous.bind_previous_recipe', side_effect=AssertionError('binding reached')), \
                self.assertRaisesRegex(ValueError, 'version 1 report must omit retrieval_recipe'):
            self.verify()

    def test_old_report_uses_verified_manifest_recipe_for_calibration_comparison(self):
        self.previous.pop('retrieval_recipe', None)
        previous_recipe = retrieval_recipe()
        previous_recipe['abstention']['calibration_sha256'] = 'old'
        self.manifest['recipes'] = {'retrieval': previous_recipe}
        self.report['retrieval_recipe']['abstention']['calibration_sha256'] = 'new'
        self.report['recipes']['retrieval'] = recipe_fixture(self.report['retrieval_recipe'])[1]['retrieval']
        self.data = json.dumps(self.previous).encode()
        digest = hashlib.sha256(self.data).hexdigest()
        self.report['previous_diff']['previous']['report_sha256'] = digest
        self.manifest['report']['sha256'] = digest
        self.assertEqual(self.verify()['retrieval_recipe'], previous_recipe)

    def test_version_three_previous_needs_its_retrieval_recipe(self):
        self.previous.pop('retrieval_recipe')
        self.previous.update(version=3, scorer='agent-eval/6')
        self.data = json.dumps(self.previous).encode()
        digest = hashlib.sha256(self.data).hexdigest()
        self.report['previous_diff']['previous']['report_sha256'] = digest
        self.manifest['report']['sha256'] = digest
        with self.assertRaisesRegex(ValueError, 'previous version 3 retrieval recipe missing'):
            self.verify()

    def test_version_four_previous_needs_its_retrieval_recipe(self):
        self.previous.pop('retrieval_recipe')
        self.previous.update(version=4, scorer='agent-eval/6')
        self.data = json.dumps(self.previous).encode()
        digest = hashlib.sha256(self.data).hexdigest()
        self.report['previous_diff']['previous']['report_sha256'] = digest
        self.manifest['report']['sha256'] = digest
        with self.assertRaisesRegex(ValueError, 'previous version 4 retrieval recipe missing'):
            self.verify()

    def test_previous_report_recipe_cannot_disagree_with_signed_manifest(self):
        self.manifest['recipes']['retrieval'] = copy.deepcopy(self.previous['retrieval_recipe'])
        self.manifest['recipes']['retrieval']['non_current_tail'] = 3
        with self.assertRaises(ValueError):
            self.verify()


if __name__ == '__main__':
    unittest.main()
