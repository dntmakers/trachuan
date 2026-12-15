from decimal import Decimal
import copy
import importlib
import json
from pathlib import Path
import sys
import unittest

from frameworks_test_support import release_recipes, vector_values


class RecipeShapesTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_recipe_shapes')
        self.numbers = importlib.import_module('frameworks_numbers')
        self.recipes = json.loads(json.dumps(release_recipes()), parse_float=Decimal)

    def refused(self, change):
        recipes = copy.deepcopy(self.recipes)
        change(recipes)
        with self.assertRaises(ValueError) as caught:
            self.module.check_recipe_shapes(recipes)
        self.assertNotIn('SENTINEL', str(caught.exception))

    def test_recipes_built_by_go_pass(self):
        self.module.check_recipe_shapes(self.recipes)

    def test_key_sets_match_the_go_recipes_in_the_vectors(self):
        parameters = vector_values()['step_build']['parameters']
        dense = parameters['dense_recipe']
        self.assertEqual(set(self.module.DENSE_1), set(dense))
        self.assertEqual(set(self.module.EMBEDDING), set(dense['document']))
        self.assertEqual(set(self.module.EMBEDDING), set(dense['query']))
        self.assertEqual(set(self.module.LEXICAL_1), set(parameters['lexical_recipe']))
        self.assertEqual(set(self.module.RETRIEVAL_2), set(parameters['retrieval_recipe']))
        self.assertEqual(set(self.module.CHUNK_1['parameters']), set(vector_values()['step_chunk']['parameters']))

    def test_unknown_or_missing_keys_refuse_at_every_level(self):
        paths = [('dense',), ('dense', 'document'), ('dense', 'query'), ('chunk',), ('chunk', 'parameters'), ('lexical',),
                 ('retrieval',), ('retrieval', 'rrf'), ('retrieval', 'abstention'), ('retrieval', 'source')]
        for path in paths:
            def target(recipes):
                value = recipes
                for key in path:
                    value = value[key]
                return value
            with self.subTest(path=path, change='extra'):
                self.refused(lambda recipes: target(recipes).update(note='LICENSED-SENTINEL'))
            with self.subTest(path=path, change='missing'):
                self.refused(lambda recipes: target(recipes).pop(next(iter(target(recipes)))))

    def test_chunk_rejects_incorrect_pinned_integer(self):
        for field, bad in (('limit', 513), ('prefix_format_version', 2)):
            with self.subTest(field=field):
                self.refused(lambda recipes: recipes['chunk']['parameters'].update({field: bad}))

    def test_unknown_versions_refuse(self):
        cases = [(name, version) for name, version in (('dense', 2), ('chunk', 2), ('lexical', 2), ('retrieval', 1), ('retrieval', 3))]
        cases += [('dense', value) for value in ('1', 1.0, True, None)]
        for name, version in cases:
            recipes = copy.deepcopy(self.recipes)
            recipes[name]['version'] = version
            with self.subTest(name=name, version=version), self.assertRaisesRegex(ValueError, 'unknown frameworks recipe version'):
                self.module.check_recipe_shapes(recipes)

    def test_value_types_refuse(self):
        changes = [lambda r: r['dense'].update(model=['list']), lambda r: r['dense'].update(dimensions='1024'),
                   lambda r: r['dense'].update(dimensions=True), lambda r: r['dense'].update(query_hash='x'),
                   lambda r: r['dense'].update(document_hash='A' * 64), lambda r: r['dense']['query'].update(truncation='no'),
                   lambda r: r['dense']['query'].update(token_cap=1.5), lambda r: r['dense']['document'].update(weights_sha256='x'),
                   lambda r: r['dense']['document'].update(resolved_revision='x'), lambda r: r['dense']['query'].update(model='x' * 201),
                   lambda r: r['dense']['query'].update(model='line\nbreak'), lambda r: r['chunk'].update(name='parse'),
                   lambda r: r['chunk']['parameters'].update(schema='chunks/2'), lambda r: r['chunk']['parameters'].update(limit='512'),
                   lambda r: r['lexical'].update(k1='1.2'), lambda r: r['lexical'].update(b=True), lambda r: r['lexical'].update(k1=float('inf')),
                   lambda r: r['retrieval'].update(dense_depth=1.5), lambda r: r['retrieval']['rrf'].update(k='60'),
                   lambda r: r['retrieval']['abstention'].update(threshold='0.5'), lambda r: r['retrieval']['abstention'].update(calibration_sha256='x'),
                   lambda r: r['retrieval']['source'].update(recipe_version='3')]
        for index, change in enumerate(changes):
            with self.subTest(index=index):
                self.refused(change)

    def test_numbers_outside_float_range_are_refused_with_field_path(self):
        for number in (9007199254740992, -9007199254740992, int(sys.float_info.max), -int(sys.float_info.max), sys.float_info.max):
            recipes = copy.deepcopy(self.recipes)
            recipes['lexical']['k1'] = number
            with self.subTest(number=number), self.assertRaises(ValueError):
                self.module.check_recipe_shapes(recipes)
        for number in (9007199254740993, -9007199254740993, 10**400, -(10**400), int(sys.float_info.max) + 1, -int(sys.float_info.max) - 1):
            recipes = copy.deepcopy(self.recipes)
            recipes['lexical']['k1'] = number
            with self.subTest(number=number), self.assertRaises(ValueError):
                self.module.check_recipe_shapes(recipes)

    def test_only_a_measured_retrieval_recipe_can_be_signed(self):
        placeholder = vector_values()['step_build']['parameters']['retrieval_recipe']
        self.refused(lambda recipes: recipes.update(retrieval=placeholder))
        self.refused(lambda recipes: recipes['retrieval'].update(status='placeholder'))
        self.refused(lambda recipes: recipes['retrieval']['abstention'].update(status='bootstrap-from-law'))

    def test_retrieval_two_rejects_values_outside_go_contract(self):
        changes = [lambda r: r.update(dense_depth=51), lambda r: r.update(lexical_depth=49),
                   lambda r: r['rrf'].update(k=61), lambda r: r['rrf'].update(dense_weight=2),
                   lambda r: r['rrf'].update(lexical_weight=1), lambda r: r['rrf'].update(routed_lexical_weight=0),
                   lambda r: r['abstention'].update(statistic='other'), lambda r: r['abstention'].update(threshold=3),
                   lambda r: r['source'].update(recipe_version=4)]
        for index, change in enumerate(changes):
            recipes = copy.deepcopy(self.recipes)
            change(recipes['retrieval'])
            with self.subTest(index=index), self.assertRaises(ValueError):
                self.module.check_recipe_shapes(recipes)

    def test_retrieval_four_shared_vectors(self):
        vectors = json.loads((Path(__file__).parent / 'testdata' / 'frameworks-recipe-vectors.json').read_text())
        for name, raw in vectors['retrieval_four']['measured_json'].items():
            recipes = copy.deepcopy(self.recipes)
            recipes['retrieval'] = json.loads(raw, parse_float=Decimal)
            with self.subTest(name=name):
                if name == 'valid':
                    self.module.check_recipe_shapes(recipes)
                else:
                    with self.assertRaises(ValueError):
                        self.module.check_recipe_shapes(recipes)

    def test_index_recipes_reject_valid_shape_with_wrong_values(self):
        for name, field, value in [('dense', 'model', 'other'), ('dense', 'dimensions', 1),
                                   ('lexical', 'k1', 1.3), ('lexical', 'algorithm', 'other')]:
            recipes = copy.deepcopy(self.recipes)
            recipes[name][field] = value
            with self.subTest(name=name, field=field), self.assertRaises(ValueError):
                self.module.check_recipe_shapes(recipes)

    def test_go_generated_recipe_matrix(self):
        vectors = json.loads((Path(__file__).parent / 'testdata' / 'frameworks-recipe-vectors.json').read_text())
        for case in vectors['recipe_matrix']:
            with self.subTest(name=case['name']):
                recipe = json.loads(case['recipe'], parse_float=Decimal)
                kind = case['kind'].removesuffix('_pair')
                recipes = copy.deepcopy(self.recipes)
                if kind != 'draft':
                    recipes[kind] = recipe
                def validate():
                    if kind == 'draft':
                        self.module.check_retrieval(recipe, case['version'], False)
                    else:
                        self.module.check_recipe_shapes(recipes)
                if case['valid']:
                    validate()
                else:
                    with self.assertRaises(ValueError):
                        validate()

    def test_recipe_numbers_refuse_long_mantissa_without_rejecting_other_json(self):
        raw = '0.' + '0' * 400
        value = self.numbers.parse_float(raw)
        self.assertFalse(self.numbers.floating(value))
        self.assertFalse(self.numbers.floating(self.numbers.parse_float('0e401')))

    def test_go_vectors_cover_mantissa_inside_retrieval(self):
        vectors = json.loads((Path(__file__).parent / 'testdata' / 'frameworks-recipe-vectors.json').read_text())
        cases = {case['name']: case for case in vectors['number_cases']}
        for digits, valid in ((400, True), (401, False), (4301, False)):
            case = cases.get('retrieval/mantissa-' + str(digits))
            with self.subTest(digits=digits):
                self.assertIsNotNone(case)
                self.assertEqual(case['valid'], valid)

    def test_go_number_verdicts(self):
        vectors = json.loads((Path(__file__).parent / 'testdata' / 'frameworks-recipe-vectors.json').read_text())
        def parse(raw):
            return json.loads(raw, parse_float=self.numbers.parse_float)
        for case in vectors['number_cases']:
            with self.subTest(name=case['name']):
                try:
                    left = parse(case['left'])
                    if case['kind'] == 'integer':
                        valid = self.numbers.integer(left)
                    elif case['kind'] == 'float':
                        valid = self.numbers.floating(left)
                    elif case['kind'] == 'equal':
                        valid = self.numbers.same_json(left, parse(case['right']))
                    elif case['kind'] == 'dense':
                        self.module.check_index(left, self.recipes['lexical'])
                        valid = True
                    elif case['kind'] == 'retrieval':
                        self.module.check_retrieval(left, 4, True)
                        valid = True
                    else:
                        right = parse(case['right'])
                        self.module.check_index(left, self.recipes['lexical'])
                        self.module.check_index(right, self.recipes['lexical'])
                        valid = self.numbers.same_json(left, right)
                except (ValueError, OverflowError):
                    valid = False
                self.assertEqual(valid, case['valid'])

    def test_the_recipe_set_is_closed(self):
        self.refused(lambda recipes: recipes.pop('chunk'))
        self.refused(lambda recipes: recipes.update(extra={'version': 1}))
        self.refused(lambda recipes: recipes.update(chunk=[]))


class HostRecipeShapesParityTest(RecipeShapesTest):
    def test_validator_definitions_are_identical(self):
        github = Path(__file__).with_name('frameworks_recipe_shapes.py')
        host = Path(__file__).parents[1] / 'host' / 'updater' / 'deploy_frameworks_recipe_shapes.py'
        self.assertEqual(github.read_bytes(), host.read_bytes())
        numbers = github.with_name('frameworks_numbers.py')
        host_numbers = host.with_name('deploy_frameworks_numbers.py')
        self.assertEqual(numbers.read_bytes(), host_numbers.read_bytes())

    def setUp(self):
        host_root = str(Path(__file__).parents[1] / 'host')
        if host_root not in sys.path:
            sys.path.insert(0, host_root)
        self.module = importlib.import_module('updater.deploy_frameworks_recipe_shapes')
        self.numbers = importlib.import_module('updater.deploy_frameworks_numbers')
        self.recipes = json.loads(json.dumps(release_recipes()), parse_float=Decimal)


if __name__ == '__main__':
    unittest.main()
