import json
from pathlib import Path
import tempfile
import unittest

from updater.deploy_verify import policy

ROOT = Path(__file__).resolve().parents[3]
POLICY = ROOT / 'deploy/host/deploy-policy.json'
FIXTURES = ROOT / 'deploy/testdata/policies/invalid.json'


class PolicyParityTest(unittest.TestCase):
    def test_activation_record_version_default(self):
        self.assertEqual(policy(POLICY).get('activation_record_version', 1), 1)

    def test_unpaired_surrogates_match_go(self):
        original = POLICY.read_text().replace('"issuer": "', '"issuer": "\\ud800', 1)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'policy.json'
            path.write_text(original)
            with self.assertRaises(ValueError):
                policy(path)

    def test_invalid_bytes_and_bounds(self):
        original = POLICY.read_bytes()
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'policy.json'
            for data in (original.replace(b'"issuer": "', b'"issuer": "\xff', 1),
                         b' ' * (1024 * 1024) + original,
                         b'[' * 902 + b'0' + b']' * 902):
                path.write_bytes(data)
                with self.assertRaises(ValueError):
                    policy(path)

    def test_shared_cases(self):
        original = POLICY.read_text()
        cases = json.loads(FIXTURES.read_text())
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'policy.json'
            path.write_text(original)
            policy(path)
            for case in cases:
                with self.subTest(case=case['name']):
                    if 'old' in case:
                        self.assertIn(case['old'], original)
                        data = original.replace(case['old'], case['new'], 1)
                    else:
                        value = json.loads(original)
                        if 'pattern' in case:
                            repo = value['repositories'][0]
                            value['release_identity'][repo] = case['pattern']
                        elif 'path' in case:
                            target = value
                            parts = [value['repositories'][0] if part == '$repo' else part
                                     for part in case['path']]
                            for part in parts[:-1]:
                                target = target[part]
                            target[parts[-1]] = case['value']
                        elif case.get('missing'):
                            del value[case['field']]
                        else:
                            value[case['field']] = case['value']
                        data = json.dumps(value)
                    path.write_text(data)
                    if case.get('accept'):
                        policy(path)
                    else:
                        with self.assertRaises(ValueError):
                            policy(path)
