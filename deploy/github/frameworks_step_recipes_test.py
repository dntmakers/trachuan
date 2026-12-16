import importlib
import json
from pathlib import Path
import sys
import unittest

from frameworks_test_support import VECTORS, release_recipes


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
                self.numbers = importlib.import_module('updater.deploy_frameworks_numbers')
            else:
                self.steps = importlib.import_module('frameworks_steps')
                self.shapes = importlib.import_module('frameworks_recipe_shapes')
                self.numbers = importlib.import_module('frameworks_numbers')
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

    def test_snapshot_parse_versions_are_bound(self):
        cases = json.loads(VECTORS.read_text())['step_cases']
        steps = {}
        for name, version in (('snapshot', 2), ('parse', 5), ('relate', 4), ('chunk', 1), ('embed', 1)):
            raw = next(case['recipe'] for case in cases if case['name'] == f'{name}/{version}/valid')
            steps[name] = json.loads(raw, parse_float=self.numbers.parse_float)
        self.assertTrue(hasattr(self.steps, 'check_steps'))
        for snapshot, parser in ((2, 5), (3, 6), (4, 7)):
            for name, version in (('snapshot', snapshot), ('parse', parser)):
                raw = next(case['recipe'] for case in cases if case['name'] == f'{name}/{version}/valid')
                steps[name] = json.loads(raw, parse_float=self.numbers.parse_float)
            with self.subTest(snapshot=snapshot, parser=parser):
                self.steps.check_steps(steps)
        raw = next(case['recipe'] for case in cases if case['name'] == 'parse/6/valid')
        steps['parse'] = json.loads(raw, parse_float=self.numbers.parse_float)
        with self.assertRaises(ValueError):
            self.steps.check_steps(steps)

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
