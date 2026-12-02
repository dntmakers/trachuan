import hashlib
import json
from pathlib import Path
import unittest

from updater.deploy_frameworks_verify import manifest
from updater.deploy_verify import policy


DEPLOY = Path(__file__).resolve().parents[2]
FIXTURES = DEPLOY / 'testdata/release-manifests/frameworks'


class FrameworksSharedFixturesTest(unittest.TestCase):
    def test_frameworks_manifests(self):
        expected = json.loads((FIXTURES / 'expected.json').read_bytes())
        actual = set()
        for path in FIXTURES.iterdir():
            if path.is_dir():
                self.assertEqual(path.name, 'sigstore')
                continue
            if path.name != 'expected.json':
                actual.add(path.name)
        self.assertEqual(actual, set(expected))
        rules = policy(DEPLOY / 'host/deploy-policy.json')
        for name, decision in expected.items():
            with self.subTest(fixture=name):
                data = (FIXTURES / name).read_bytes()
                if decision['accept']:
                    self.assertEqual(manifest(data, rules)['rel'], decision['rel'])
                    self.assertEqual(hashlib.sha256(data).hexdigest(), decision['sha256'])
                else:
                    with self.assertRaises(ValueError):
                        manifest(data, rules)
