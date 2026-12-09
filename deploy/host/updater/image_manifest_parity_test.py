import hashlib
import json
from pathlib import Path
import platform
import re
import sys
import unittest

from updater.deploy_verify import parse_release, policy


ROOT = Path(__file__).resolve().parents[3]
FIXTURES = ROOT / 'internal/releaseverify/testdata/image/manifests'
HOST_MESSAGES = {
    'json': [r'invalid release manifest JSON'],
    'version': [r'invalid release version'],
    'fields': [r'invalid release fields'],
    'model': [r'invalid query model', r'invalid bundle_sha256', r'invalid query_hash', r'invalid bundle size'],
    'pair': [r'paired corpus and image activation is not implemented', r'invalid corpus pair',
             r'invalid corpus descriptor', r'invalid country', r'invalid frameworks release', r'invalid release name',
             r'invalid manifest hash', r'invalid artifact digest', r'(year|month|day) .*'],
    'repository': [r'invalid repository'],
    'kind': [r'invalid kind'],
    'target': [r'invalid target'],
    'rollback_target': [r'invalid rollback_target'],
    'commit': [r'invalid commit'],
    'ref': [r'invalid release ref'],
    'release': [r'release does not match ref'],
    'sequence': [r'invalid sequence'],
    'images': [r'unlisted or missing image', r'invalid image digest'],
    'host_bundle': [r'invalid host bundle fields', r'invalid bundle hash', r'invalid bundle size'],
    'canonical': [r'manifest is not canonical JSON'],
}


class ImageManifestParityTest(unittest.TestCase):
    def test_host_reader_matches_shared_decisions(self):
        expected = json.loads((FIXTURES / 'expected.json').read_bytes())
        self.assertEqual({path.name for path in FIXTURES.iterdir()} - {'expected.json'}, set(expected))
        rules = policy(ROOT / 'deploy/host/deploy-policy.json')
        limit = sys.get_int_max_str_digits() if hasattr(sys, 'get_int_max_str_digits') else 0
        for name, decision in sorted(expected.items()):
            with self.subTest(fixture=name):
                data = (FIXTURES / name).read_bytes()
                digits = max([len(run) for run in re.findall(rb'[0-9]+', data)] + [0])
                if digits > 4300 and not 0 < limit < digits:
                    self.skipTest('Python ' + platform.python_version() + ' (integer digit limit ' + str(limit)
                                  + ') parses the ' + str(digits) + '-digit integer that the host runtime refuses')
                if decision['accept']:
                    self.assertEqual(hashlib.sha256(data).hexdigest(), decision['sha256'])
                    self.assertEqual(parse_release(data, rules)['release'], json.loads(data)['release'])
                    continue
                with self.assertRaises(ValueError) as caught:
                    parse_release(data, rules)
                patterns = HOST_MESSAGES[decision.get('host_class', decision['class'])]
                message = str(caught.exception)
                self.assertTrue(any(re.fullmatch(pattern, message) for pattern in patterns), message)


if __name__ == '__main__':
    unittest.main()
