import hashlib
import json
from pathlib import Path
import subprocess
import sys
import unittest

from corpus_manifest import read_manifest


FIXTURES = Path(__file__).resolve().parents[1] / 'testdata/release-manifests/law'


class CorpusSharedFixturesTest(unittest.TestCase):
    def test_schema_9_requires_evidence(self):
        data = (FIXTURES / 'missing-evidence-schema-9.json').read_bytes()
        with self.assertRaises(ValueError):
            read_manifest(data)

    def test_released_updater_keeps_its_old_general_json_limits(self):
        released = Path(__file__).resolve().parents[1] / 'testdata/updaters/released/v0.1.71'
        policy_path = Path(__file__).resolve().parents[1] / 'host/deploy-policy.json'
        script = '''import sys
sys.path.insert(0,sys.argv[1])
from updater.deploy_corpus_verify import manifest
from updater.deploy_verify import policy
manifest(open(sys.argv[2],'rb').read(),policy(sys.argv[3]))
'''
        for name in ('integer-4300.json', 'depth-900.json'):
            with self.subTest(name=name):
                data = (FIXTURES / name).read_bytes()
                with self.assertRaises(ValueError):
                    read_manifest(data)
                result = subprocess.run([sys.executable, '-I', '-c', script, str(released), str(FIXTURES / name),
                                         str(policy_path)], capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)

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
