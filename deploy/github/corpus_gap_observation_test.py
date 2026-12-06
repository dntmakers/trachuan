import copy
import json
from pathlib import Path
import unittest

from corpus_gap_observation import knowledge_stale_hashes


class GapObservationTest(unittest.TestCase):
    def test_shared_numeric_preflight_vectors(self):
        from corpus_gap_review import decode_finding_review
        from corpus_gap_wire import predecessor_json
        root = Path(__file__).parent / 'testdata/gap-policy'
        cases = json.loads((root / 'numeric-preflight-vectors.json').read_bytes())
        payload = json.loads((root / 'finding-raw-vectors.json').read_bytes())[0]['payload']
        base = dict(rel='20990101_1', dump_sha256='sha256:' + 'a' * 64,
                    build_artifact_sha256='sha256:' + 'a' * 64, report_sha256='sha256:' + 'a' * 64)
        for case in cases:
            with self.subTest(name=case['name']):
                try:
                    predecessor_json(('[' + case['token'] + ']').encode())
                    wire = True
                except ValueError:
                    wire = False
                self.assertEqual(wire, case['wire'])
                changed = payload.replace('"observed":0', '"observed":' + case['token'], 1)
                try:
                    decode_finding_review(changed.encode(), base, 'none')
                    count = True
                except ValueError:
                    count = False
                self.assertEqual(count, case['count'])

    def test_shared_finding_raw_vectors(self):
        from corpus_gap_review import decode_finding_review
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/finding-raw-vectors.json').read_bytes())
        base = dict(rel='20990101_1', dump_sha256='sha256:' + 'a' * 64,
                    build_artifact_sha256='sha256:' + 'a' * 64, report_sha256='sha256:' + 'a' * 64)
        for case in cases:
            with self.subTest(name=case['name']):
                try:
                    decode_finding_review(case['payload'].encode(), base, 'none')
                    accepted = True
                except ValueError:
                    accepted = False
                self.assertEqual(accepted, case['accept'])

    def test_k_and_v_use_same_verified_predecessor(self):
        from corpus_gap_coverage import verify_knowledge_stale_coverage
        from corpus_gap_review import VerifiedFindingPredecessor, verify_finding_review
        case = json.loads((Path(__file__).parent / 'testdata/gap-policy/finding-review-vectors.json').read_bytes())[0]
        findings = case['findings'] | {'stage_gaps': []}
        predecessor = VerifiedFindingPredecessor(**case['predecessor'])
        verify_finding_review(findings, predecessor, case['decisions'])
        verify_knowledge_stale_coverage(b'[]', findings, predecessor)

    def test_shared_finding_review_vectors(self):
        from corpus_gap_review import VerifiedFindingPredecessor, verify_finding_review
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/finding-review-vectors.json').read_bytes())
        for case in cases:
            with self.subTest(name=case['name']):
                try:
                    verify_finding_review(case['findings'], VerifiedFindingPredecessor(**case['predecessor']), case['decisions'])
                    accepted = True
                except ValueError:
                    accepted = False
                self.assertEqual(accepted, case['accept'])

    def test_shared_gap_kinds(self):
        from corpus_gap_policy import GAP_KINDS
        expected = json.loads((Path(__file__).parent / 'testdata/gap-policy/gap-kinds.json').read_bytes())
        self.assertEqual(sorted(GAP_KINDS), expected)

    def test_shared_knowledge_coverage_vectors(self):
        from corpus_gap_coverage import VerifiedPredecessorFindings, verify_knowledge_stale_coverage
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/knowledge-coverage-vectors.json').read_bytes())
        for case in cases:
            with self.subTest(name=case['name']):
                records = json.dumps(case['records'], ensure_ascii=False).encode()
                try:
                    verify_knowledge_stale_coverage(records, case['findings'], VerifiedPredecessorFindings(case['predecessor']))
                    accepted = True
                except ValueError:
                    accepted = False
                self.assertEqual(accepted, case['accept'])

    def test_shared_stale_reason_vectors(self):
        from corpus_gap_observation import knowledge_stale_reason
        fixture = json.loads((Path(__file__).parent / 'testdata/gap-policy/stale-reason-vectors.json').read_bytes())
        for case in fixture['cases']:
            with self.subTest(name=case['name']):
                entry = json.dumps(case['entry'], ensure_ascii=False).encode()
                state = json.dumps(case['state'], ensure_ascii=False).encode()
                self.assertEqual(knowledge_stale_reason(entry, state), case['expected_reason'])
                try:
                    knowledge_stale_hashes(entry, state, case['row'])
                    accepted = True
                except ValueError:
                    accepted = False
                self.assertEqual(accepted, case['accept'])

    def test_shared_profile_binding_vectors(self):
        from corpus_gap_build_test import contract
        from corpus_gap_observation import verify_gap_profile_binding
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/profile-binding-vectors.json').read_bytes())
        for case in cases:
            with self.subTest(name=case['name']):
                build = contract(case['mode'])
                findings = dict(schema=3, gap_policy=copy.deepcopy(build['gap_policy']),
                                bindings=dict(detector_registry_sha256='sha256:' + build['detector_registry_sha256'],
                                              evidence_recipe_sha256='sha256:' + build['evidence_recipe_sha256']))
                snapshot = dict(gap_policy=copy.deepcopy(build['gap_policy']), extract_record_contract='detector-inputs/1',
                                recipes=dict(evidence=build['evidence_recipe_sha256']))
                run_policy = copy.deepcopy(build['gap_policy'])
                change = case['change']
                if change == 'detector':
                    build['detectors'][0]['version'] += 1
                elif change == 'findings_recipe':
                    findings['bindings']['evidence_recipe_sha256'] = 'sha256:bad'
                elif change == 'findings_policy':
                    findings['gap_policy']['registry_sha256'] = 'bad'
                elif change == 'run_policy':
                    run_policy['registry_sha256'] = 'bad'
                elif change == 'snapshot_recipe':
                    snapshot['recipes']['evidence'] = 'bad'
                elif change == 'snapshot_extract':
                    snapshot['extract_record_contract'] = ''
                try:
                    verify_gap_profile_binding(build, findings, run_policy, snapshot)
                except ValueError:
                    self.assertFalse(case['accept'])
                else:
                    self.assertTrue(case['accept'])

    def test_shared_profile_vectors(self):
        from corpus_build_schema import validate_gap_contract
        from corpus_gap_build_test import contract
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/profile-vectors.json').read_bytes())
        for case in cases:
            with self.subTest(name=case['name']):
                profile = contract(case['mode'] if case['mode'] in ('observe', 'enforce') else 'observe')
                profile['gap_policy']['migrations'][0]['mode'] = case['mode']
                profile['detector_registry_sha256'] = case['registry']
                profile['evidence_recipe_sha256'] = case['recipe']
                try:
                    validate_gap_contract({'gap_contract': profile})
                except ValueError:
                    self.assertFalse(case['accept'])
                else:
                    self.assertTrue(case['accept'])

    def test_shared_observation_vectors(self):
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/observation-vectors.json').read_bytes())
        for case in cases:
            with self.subTest(name=case['name']):
                try:
                    entry = case.get('entry_json', json.dumps(case['entry'], ensure_ascii=False)).encode()
                    state = case.get('state_json', json.dumps(case['state'], ensure_ascii=False)).encode()
                    key, fingerprint = knowledge_stale_hashes(entry, state, case['row'])
                except ValueError:
                    self.assertFalse(case['accept'])
                else:
                    self.assertTrue(case['accept'])
                    self.assertEqual((key, fingerprint), (case['key'], case['fingerprint']))


if __name__ == '__main__':
    unittest.main()
