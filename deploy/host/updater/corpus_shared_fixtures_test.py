import hashlib
import json
from pathlib import Path
import unittest

from updater.deploy_corpus_verify import manifest
from updater.deploy_verify import policy


DEPLOY = Path(__file__).resolve().parents[2]
FIXTURES = DEPLOY / 'testdata/release-manifests/law'


class CorpusSharedFixturesTest(unittest.TestCase):
    def test_schema_9_requires_evidence(self):
        data = (FIXTURES / 'missing-evidence-schema-9.json').read_bytes()
        rules = policy(DEPLOY / 'host/deploy-policy.json')
        with self.assertRaises(ValueError):
            manifest(data, rules)

    def test_law_manifests(self):
        expected = json.loads((FIXTURES / 'expected.json').read_bytes())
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
