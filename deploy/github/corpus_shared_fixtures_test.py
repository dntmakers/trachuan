import hashlib
import json
from pathlib import Path
import unittest

from corpus_manifest import read_manifest


FIXTURES = Path(__file__).resolve().parents[1] / 'testdata/release-manifests/law'


class CorpusSharedFixturesTest(unittest.TestCase):
    def test_schema_9_requires_evidence(self):
        data = (FIXTURES / 'missing-evidence-schema-9.json').read_bytes()
        with self.assertRaises(ValueError):
            read_manifest(data)

    def test_law_manifests(self):
        expected = json.loads((FIXTURES / 'expected.json').read_bytes())
        for name, decision in expected.items():
            with self.subTest(fixture=name):
                data = (FIXTURES / name).read_bytes()
                if decision['accept']:
                    self.assertEqual(read_manifest(data)['rel'], decision['rel'])
                    self.assertEqual(hashlib.sha256(data).hexdigest(), decision['sha256'])
                else:
                    with self.assertRaises(ValueError):
                        read_manifest(data)
