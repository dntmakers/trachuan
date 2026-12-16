import json
from pathlib import Path
import unittest

import corpus_recipes
from corpus_manifest_schema import decode


class LawNumberVectorsTest(unittest.TestCase):
    def test_go_law_recipe_verdicts(self):
        cases = json.loads((Path(__file__).parent / 'testdata/law-recipe-vectors.json').read_bytes())
        for case in cases:
            with self.subTest(case=case['name']):
                try:
                    recipe = decode(case['recipe'])
                    if case['kind'] == 'lexical':
                        corpus_recipes.supported_lexical(recipe)
                    elif case['kind'] == 'retrieval':
                        corpus_recipes.supported_retrieval(recipe)
                    else:
                        corpus_recipes.validate_dense(recipe)
                except ValueError:
                    actual = False
                else:
                    actual = True
                self.assertEqual(actual, case['valid'])
