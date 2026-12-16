from repositories_test_support import enable_dual_policy as setUpModule

import json
from pathlib import Path
import tempfile
import unittest

from corpus_test_support import write_fixture
from frameworks_test_support import encoded, state, write_objects
from recipe_spelling import frameworks, law


class RecipeSpellingKeysTest(unittest.TestCase):
    def test_law_requires_exact_recipe_hash_input_keys(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            write_fixture(path)
            row = json.loads((path / 'release.json').read_bytes())
            report = (path / 'report.json').read_bytes()
            law(json.dumps(row), report)
            for mutation in ('missing', 'extra'):
                changed = json.loads(json.dumps(row))
                if mutation == 'missing':
                    changed['recipe_hash_inputs'].pop('query')
                else:
                    changed['recipe_hash_inputs']['extra'] = '{}'
                with self.subTest(mutation=mutation), self.assertRaises(ValueError):
                    law(json.dumps(changed), report)

            for mutation in ('missing', 'extra'):
                changed = json.loads(json.dumps(row))
                if mutation == 'missing':
                    changed.pop('dense_recipe')
                else:
                    changed['extra_recipe'] = {}
                with self.subTest(row_mutation=mutation), self.assertRaises(ValueError):
                    law(json.dumps(changed), report)

            for mutation in ('missing', 'extra'):
                report_obj = json.loads(report)
                if mutation == 'missing':
                    report_obj['recipes'].pop('query')
                else:
                    report_obj['recipes']['extra'] = 'a' * 64
                with self.subTest(report_mutation=mutation), self.assertRaises(ValueError):
                    law(json.dumps(row), json.dumps(report_obj))

    def test_frameworks_requires_exact_recipe_hash_keys(self):
        with tempfile.TemporaryDirectory() as temporary:
            paths = write_objects(Path(temporary) / 'objects', state())
            original = json.loads(paths['report.json'].read_bytes())
            frameworks(paths)
            for mutation in ('missing', 'extra'):
                report = json.loads(json.dumps(original))
                if mutation == 'missing':
                    report['recipe_hashes'].pop('snapshot')
                else:
                    report['recipe_hashes']['extra'] = 'a' * 64
                paths['report.json'].write_bytes(encoded(report))
                with self.subTest(mutation=mutation), self.assertRaises(ValueError):
                    frameworks(paths)
            paths['report.json'].write_bytes(encoded(original))
            original_row = json.loads(paths['release.json'].read_bytes())
            for mutation in ('missing', 'extra'):
                row = json.loads(json.dumps(original_row))
                if mutation == 'missing':
                    row.pop('dense_recipe')
                else:
                    row['extra_recipe'] = {}
                paths['release.json'].write_bytes(encoded(row))
                with self.subTest(row_mutation=mutation), self.assertRaises(ValueError):
                    frameworks(paths)
