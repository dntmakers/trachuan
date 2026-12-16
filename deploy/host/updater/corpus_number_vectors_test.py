import json
from pathlib import Path
import unittest

from updater import deploy_corpus_recipe_shapes as shapes
from updater.deploy_corpus_verify import decode_strict


class LawNumberVectorsTest(unittest.TestCase):
    def test_go_law_recipe_verdicts(self):
        path = Path(__file__).resolve().parents[2] / 'github/testdata/law-recipe-vectors.json'
        for case in json.loads(path.read_bytes()):
            with self.subTest(case=case['name']):
                recipe = decode_strict(case['recipe'], 'recipe')
                checks = {'lexical': shapes.lexical_recipe, 'retrieval': shapes.retrieval_recipe,
                          'dense': shapes.dense_recipe}
                self.assertEqual(checks[case['kind']](recipe), case.get('shape_valid', case['valid']))
