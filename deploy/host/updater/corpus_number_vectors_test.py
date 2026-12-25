from collections import Counter
import json
from pathlib import Path
import unittest

from updater import deploy_corpus_recipe_shapes as shapes
from updater.deploy_corpus_verify import decode_strict
from updater.deploy_recipe_numbers import admissible_recipe
from updater.recipe_vector_test_support import validate_cases


class LawNumberVectorsTest(unittest.TestCase):
    def test_go_law_recipe_verdicts(self):
        path = Path(__file__).resolve().parents[2] / 'github/testdata/law-recipe-vectors.json'
        cases = json.loads(path.read_bytes())
        validate_cases(cases)
        expected = Counter(case['kind'] for case in cases)
        self.assertEqual(set(expected), {'dense', 'lexical', 'retrieval', 'chunk'})
        seen = Counter()
        for case in cases:
            self.assertIs(type(case['valid']), bool)
            if case['kind'] != 'chunk':
                self.assertIs(type(case['shape_valid']), bool)
            seen[case['kind']] += 1
            with self.subTest(case=case['name']):
                try:
                    recipe = decode_strict(case['recipe'], 'recipe')
                    checks = {'lexical': shapes.lexical_recipe, 'retrieval': shapes.retrieval_recipe,
                              'dense': shapes.dense_recipe, 'chunk': admissible_recipe}
                    actual = checks[case['kind']](recipe)
                except ValueError:
                    actual = False
                self.assertEqual(actual, case.get('shape_valid', case['valid']))
        self.assertEqual(seen, expected)
