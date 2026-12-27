import importlib
import json
from pathlib import Path
import sys
import unittest

from frameworks_test_support import (VECTORS, combination_cases, combination_steps, release_recipes, step_recipe,
                                     valid_steps)


class StepRecipeParityTest(unittest.TestCase):
    tree = 'github'

    def setUp(self):
        try:
            if self.tree == 'host':
                root = str(Path(__file__).parents[1] / 'host')
                if root not in sys.path:
                    sys.path.insert(0, root)
                self.steps = importlib.import_module('updater.deploy_frameworks_step_recipes')
                self.shapes = importlib.import_module('updater.deploy_frameworks_recipe_shapes')
                self.numbers = importlib.import_module('updater.deploy_recipe_numbers')
            else:
                self.steps = importlib.import_module('frameworks_steps')
                self.shapes = importlib.import_module('frameworks_recipe_shapes')
                self.numbers = importlib.import_module('recipe_numbers')
        except ImportError as error:
            self.fail('step recipe validator unavailable: ' + str(error))
        self.recipes = json.loads(json.dumps(release_recipes()), parse_float=self.numbers.parse_float)

    def test_validator_implementations_are_identical(self):
        github = Path(__file__).with_name('frameworks_steps.py')
        host = Path(__file__).parents[1] / 'host/updater/deploy_frameworks_step_recipes.py'
        self.assertEqual(github.read_bytes(), host.read_bytes())

    def test_step_rejects_excessive_nesting_with_value_error(self):
        nested = 'x'
        for _ in range(1100):
            nested = [nested]
        recipe = {'name': 'parse', 'version': 5, 'parameters': nested}
        with self.assertRaises(ValueError):
            self.steps.check_step('parse', recipe)

    def test_parser_shape_refuses_invalid_unicode(self):
        cases = json.loads(VECTORS.read_text())['step_cases']
        raw = next(case['recipe'] for case in cases if case['name'] == 'parse/5/valid')
        recipe = json.loads(raw, parse_float=self.numbers.parse_float)
        recipe['parameters']['parsers'][0]['id'] = '\ud800'
        with self.assertRaises(ValueError):
            self.steps.check_step('parse', recipe)

    def test_parser_registry_values_are_shape_checked_only(self):
        cases = json.loads(VECTORS.read_text())['step_cases']
        raw = next(case['recipe'] for case in cases if case['name'] == 'parse/5/valid')
        recipe = json.loads(raw, parse_float=self.numbers.parse_float)
        parser = recipe['parameters']['parsers'][0]
        parser.update(id='new-parser', revision='future-revision', source_sha256='a' * 64)
        self.steps.check_step('parse', recipe)
        parser['source_sha256'] = 'invalid'
        with self.assertRaises(ValueError):
            self.steps.check_step('parse', recipe)

    def test_only_the_four_release_combinations_are_accepted(self):
        cases = combination_cases()
        self.assertEqual({(case['schema'], case['snapshot'], case['parse'], case['record']) for case in cases if case['valid']},
                         {(2, 2, 5, 'controls/1'), (2, 3, 6, 'controls/1'), (2, 4, 7, 'controls/1'), (3, 4, 8, 'controls/2')})
        for case in cases:
            steps = json.loads(json.dumps(combination_steps(case)), parse_float=self.numbers.parse_float)
            with self.subTest(case=case['name']):
                if case['valid']:
                    self.steps.check_steps(steps, case['schema'])
                else:
                    with self.assertRaises(ValueError):
                        self.steps.check_steps(steps, case['schema'])

    def test_a_parse_recipe_names_the_record_schema_of_its_version(self):
        for version in (5, 6, 7, 8):
            recipe = step_recipe('parse', version)
            self.steps.check_step('parse', recipe)
            recipe['parameters']['schema'] = 'controls/1' if version == 8 else 'controls/2'
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, '^invalid frameworks parse recipe$'):
                self.steps.check_step('parse', recipe)

    def test_a_release_combination_needs_an_integer_schema_version(self):
        for schema, version in ((2, 2.0), (2, '2'), (2, True), (2, None), (3, 3.0), (3, '3'), (3, [3])):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, '^invalid frameworks release combination$'):
                self.steps.check_steps(valid_steps(schema), version)

    def test_go_generated_step_matrix(self):
        cases = json.loads(VECTORS.read_text())['step_cases']
        for case in cases:
            if case['scope'] == 'go-only':
                continue
            with self.subTest(case=case['name']):
                try:
                    recipe = json.loads(case['recipe'], parse_float=self.numbers.parse_float)
                    if case['kind'] in ('snapshot', 'parse', 'relate', 'chunk', 'embed'):
                        self.steps.check_step(case['kind'], recipe)
                    elif case['kind'] == 'retrieval':
                        self.shapes.check_retrieval(recipe, case['version'], True)
                    else:
                        dense = recipe if case['kind'] == 'dense' else self.recipes['dense']
                        lexical = recipe if case['kind'] == 'lexical' else self.recipes['lexical']
                        self.shapes.check_index(dense, lexical)
                    valid = True
                except ValueError:
                    valid = False
                self.assertEqual(valid, case['valid'])


class HostStepRecipeParityTest(StepRecipeParityTest):
    tree = 'host'
