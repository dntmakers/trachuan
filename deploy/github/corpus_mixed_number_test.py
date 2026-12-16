import json
from pathlib import Path
import sys
import unittest

from recipe_numbers import parse_law_float

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'host'))
from updater.deploy_corpus_verify import decode_strict
from updater.deploy_recipe_numbers import same_json


class MixedRuntimeNumberTest(unittest.TestCase):
    def test_host_decodes_manifest_bytes_into_its_own_number_type(self):
        github_value = json.loads('{"recipe":{"threshold":0.75}}', parse_float=parse_law_float)
        host_value = decode_strict('{"recipe":{"threshold":0.75}}', 'manifest')
        with self.assertRaisesRegex(TypeError, 'LawNumber'):
            same_json(host_value, github_value)
        transferred = decode_strict(json.dumps(github_value), 'manifest')
        self.assertTrue(same_json(host_value, transferred))
