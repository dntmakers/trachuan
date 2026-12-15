import json
from pathlib import Path
import unittest

from updater import deploy_frameworks_numbers as numbers
from updater import deploy_frameworks_recipe_shapes as shapes
from updater import deploy_frameworks_step_recipes as steps
from updater.deploy_io import canonical, parse_json
from updater.frameworks_verify_test import manifest


VECTORS = Path(__file__).resolve().parents[2] / 'github/testdata/frameworks-recipe-vectors.json'


class FrameworksRecipeMatrixTest(unittest.TestCase):
    def setUp(self):
        self.file = json.loads(VECTORS.read_text())
        self.recipes = parse_json(canonical(manifest()['recipes']), parse_float=numbers.parse_float)

    def parse(self, raw):
        return parse_json(raw, parse_float=numbers.parse_float)

    def test_step_cases_match_go(self):
        for case in self.file['step_cases']:
            if case['scope'] == 'go-only':
                continue
            with self.subTest(name=case['name']):
                try:
                    recipe = self.parse(case['recipe'])
                    if case['kind'] in ('snapshot', 'parse', 'relate', 'chunk', 'embed'):
                        steps.check_step(case['kind'], recipe)
                    elif case['kind'] == 'retrieval':
                        shapes.check_retrieval(recipe, case['version'], True)
                    else:
                        dense = recipe if case['kind'] == 'dense' else self.recipes['dense']
                        lexical = recipe if case['kind'] == 'lexical' else self.recipes['lexical']
                        shapes.check_index(dense, lexical)
                    valid = True
                except ValueError:
                    valid = False
                self.assertEqual(valid, case['valid'])

    def test_recipe_cases_match_go(self):
        for case in self.file['recipe_matrix']:
            with self.subTest(name=case['name']):
                try:
                    recipe = self.parse(case['recipe'])
                    kind = case['kind'].removesuffix('_pair')
                    if kind == 'draft':
                        shapes.check_retrieval(recipe, case['version'], False)
                    else:
                        recipes = self.parse(canonical(manifest()['recipes']))
                        recipes[kind] = recipe
                        shapes.check_recipe_shapes(recipes)
                    valid = True
                except ValueError:
                    valid = False
                self.assertEqual(valid, case['valid'])

    def test_number_cases_match_go(self):
        for case in self.file['number_cases']:
            with self.subTest(name=case['name']):
                try:
                    left = self.parse(case['left'])
                    if case['kind'] == 'integer':
                        valid = numbers.integer(left)
                    elif case['kind'] == 'float':
                        valid = numbers.floating(left)
                    elif case['kind'] == 'equal':
                        valid = numbers.same_json(left, self.parse(case['right']))
                    elif case['kind'] == 'dense':
                        shapes.check_index(left, self.recipes['lexical'])
                        valid = True
                    elif case['kind'] == 'retrieval':
                        shapes.check_retrieval(left, 4, True)
                        valid = True
                    else:
                        right = self.parse(case['right'])
                        shapes.check_index(left, self.recipes['lexical'])
                        shapes.check_index(right, self.recipes['lexical'])
                        valid = numbers.same_json(left, right)
                except (ValueError, OverflowError):
                    valid = False
                self.assertEqual(valid, case['valid'])
