from repositories_test_support import enable_dual_policy as setUpModule

import copy
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from corpus_test_support import create_without_warning_check, write_fixture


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
manifest, restored = json.load(sys.stdin)
class Fake:
    def on_target(self, row, query):
        return json.dumps(restored).encode()
Database.validate(Fake(), {'manifest': manifest})
'''
            result = subprocess.run([sys.executable, '-I', '-c', code, str(updater)],
                                    input=json.dumps([manifest, restored]), text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
