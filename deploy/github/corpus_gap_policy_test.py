import copy
import json
from pathlib import Path
import unittest

from corpus_gap_policy import check_gap_policy, check_schema3_findings, validate_gap_counters


class GapPolicyTest(unittest.TestCase):
    def test_shared_cases(self):
        cases = json.loads((Path(__file__).parent / 'testdata/gap-policy/cases.json').read_bytes())['cases']
        for case in cases:
            findings = copy.deepcopy(case['findings'])
            if not case['accept']:
                continue
            with self.subTest(name=case['name']):
                modes = check_gap_policy(findings['gap_policy'])
                check_schema3_findings(findings, findings['detectors'], modes)

    def test_schema3_shape_is_checked_by_direct_reader(self):
        case = json.loads((Path(__file__).parent / 'testdata/gap-policy/cases.json').read_bytes())['cases'][0]
        findings = case['findings']
        findings['unmatched'] = [{}]
        modes = check_gap_policy(findings['gap_policy'])
        with self.assertRaises(ValueError):
            check_schema3_findings(findings, findings['detectors'], modes)

    def test_run_requires_and_matches_inventory_digest_before_counts(self):
        case = json.loads((Path(__file__).parent / 'testdata/gap-policy/cases.json').read_bytes())['cases'][0]
        findings = case['findings']
        modes = check_gap_policy(findings['gap_policy'])
        contract = check_schema3_findings(findings, findings['detectors'], modes)
        run = dict(gap_policy=findings['gap_policy'], unaccepted_gaps=0, effective_unaccepted_gaps=0,
                   stage_gaps_sha256=findings['bindings']['stage_gaps_sha256'].removeprefix('sha256:'))
        validate_gap_counters(run, contract)
        for field in ('gap_policy', 'effective_unaccepted_gaps', 'stage_gaps_sha256'):
            with self.subTest(field=field), self.assertRaises(ValueError):
                validate_gap_counters({key: value for key, value in run.items() if key != field}, contract)
        with self.assertRaisesRegex(ValueError, 'digest'):
            validate_gap_counters(run | dict(stage_gaps_sha256='0' * 64, unaccepted_gaps=10), contract)

    def test_shared_inventory_binding_vectors(self):
        fixture = Path(__file__).parent / 'testdata/gap-policy'
        base = json.loads((fixture / 'cases.json').read_bytes())['cases'][0]['findings']
        for vector in json.loads((fixture / 'inventory-bindings.json').read_bytes()):
            with self.subTest(name=vector['name']):
                findings = copy.deepcopy(base)
                binding = findings['bindings']
                run = dict(gap_policy=findings['gap_policy'], unaccepted_gaps=0,
                           effective_unaccepted_gaps=0,
                           stage_gaps_sha256=binding['stage_gaps_sha256'].removeprefix('sha256:'))
                if vector['change'] == 'missing_findings':
                    del binding['stage_gaps_sha256']
                elif vector['change'] == 'rebound_findings':
                    binding['stage_gaps_sha256'] = 'sha256:' + '0' * 64
                elif vector['change'] == 'missing_release':
                    del run['stage_gaps_sha256']
                elif vector['change'] == 'rebound_release':
                    run['stage_gaps_sha256'] = '0' * 64
                try:
                    modes = check_gap_policy(findings['gap_policy'])
                    contract = check_schema3_findings(findings, findings['detectors'], modes)
                    validate_gap_counters(run, contract)
                    accepted = True
                except (KeyError, ValueError):
                    accepted = False
                self.assertEqual(accepted, vector['accept'])

    def test_empty_policy_rejected(self):
        case = json.loads((Path(__file__).parent / 'testdata/gap-policy/cases.json').read_bytes())['cases'][0]
        policy = case['findings']['gap_policy']
        policy['migrations'] = []
        with self.assertRaises(ValueError):
            check_gap_policy(policy)


if __name__ == '__main__':
    unittest.main()
