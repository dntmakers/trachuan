from repositories_test_support import enable_dual_policy as setUpModule

import copy
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from corpus_test_support import create_without_warning_check, save_fixture, write_fixture


class ReleasedNumbersTest(unittest.TestCase):
    def test_signer_output_is_accepted_by_released_updater_for_equivalent_row(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            write_fixture(path)
            data = create_without_warning_check('dannyota/trachuan', 'a' * 40, 1, 'vn', '20990102_1',
                                                path, path / 'report.json')
            manifest = json.loads(data)
            restored = {key: copy.deepcopy(manifest[key]) for key in ('country', 'rel', 'schema_version', 'recipes')}
            updater = Path(__file__).resolve().parents[1] / 'testdata/updaters/released/v0.1.71'
            code = '''import json, sys
sys.path.insert(0, sys.argv[1])
from updater.deploy_corpus_database import Database
from updater.deploy_corpus_probe import compatible, uncalibrated
manifest, restored = json.load(sys.stdin)
class Fake:
    def on_target(self, row, query):
        return json.dumps(restored).encode()
Database.validate(Fake(), {'manifest': manifest})
recipes=manifest['recipes']
query_hash=recipes['dense']['query_hash']
probe={'version':2,'schema_versions':[manifest['schema_version']],'dense_query_hash':query_hash,
       'running_query':{'protocol_version':1,'recipe_hash':query_hash,'recipe':recipes['dense']['query']},
       'lexical_recipes':[recipes['lexical']],'retrieval_recipes':[uncalibrated(recipes['retrieval'])]}
assert recipes['retrieval']['rrf']['dense_weight'] == 1 and type(recipes['retrieval']['rrf']['dense_weight']) is int
assert compatible(manifest,probe)
'''
            result = subprocess.run([sys.executable, '-I', '-c', code, str(updater)],
                                    input=json.dumps([manifest, restored]), text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_first_signing_refuses_float_spelled_integer_probe_weight(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            row, report = write_fixture(path)
            row['retrieval_recipe']['rrf']['dense_weight'] = 1.0
            report['retrieval_recipe']['rrf']['dense_weight'] = 1.0
            raw = json.dumps(row['retrieval_recipe'], separators=(',', ':'))
            row['recipe_hash_inputs']['retrieval'] = raw
            report['recipes']['retrieval'] = hashlib.sha256(raw.encode()).hexdigest()
            save_fixture(path, row, report)
            with self.assertRaisesRegex(ValueError, 'noncanonical'):
                create_without_warning_check('dannyota/trachuan', 'a' * 40, 1, 'vn', '20990102_1',
                                             path, path / 'report.json')
