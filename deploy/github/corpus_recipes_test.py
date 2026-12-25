import hashlib
import json
from pathlib import Path
import unittest

from corpus_recipes import LEXICAL_RECIPES, supported_lexical, validate_recipes
from corpus_test_support import recipe_fixture
from manifest import canonical
from signing import strict_json

CASES = Path(__file__).resolve().parents[1] / 'testdata/recipes/lexical.json'


def shared_cases():
    return json.loads(CASES.read_bytes())


def report_for(row, hashes):
    return dict(version=2, retrieval_recipe=row['retrieval_recipe'], recipes=hashes)


def row_with_lexical(recipe):
    row, hashes = recipe_fixture()
    raw = json.dumps(recipe, separators=(',', ':'))
    row['lexical_recipe'], row['recipe_hash_inputs']['lexical'] = recipe, raw
    hashes['lexical'] = hashlib.sha256(raw.encode()).hexdigest()
    return row, hashes


class LexicalRecipeTest(unittest.TestCase):
    def test_shared_cases_accept_exactly_recipes_one_and_two(self):
        cases = shared_cases()
        self.assertTrue(any(case.get('accept') for case in cases))
        for case in cases:
            recipe = strict_json(case['recipe'])
            with self.subTest(case=case['name']):
                if case.get('accept', False):
                    self.assertIs(supported_lexical(recipe), recipe)
                else:
                    with self.assertRaisesRegex(ValueError, '^unsupported lexical recipe$'):
                        supported_lexical(recipe)

    def test_supported_recipes_are_the_shared_compiled_recipes(self):
        named = {case['name']: strict_json(case['recipe']) for case in shared_cases()}
        self.assertEqual([canonical(recipe) for recipe in LEXICAL_RECIPES],
                         [canonical(named['recipe 1']), canonical(named['recipe 2'])])

    def test_signing_admits_release_rows_with_either_lexical_recipe(self):
        for recipe in LEXICAL_RECIPES:
            row, hashes = recipe_fixture(lexical=recipe)
            with self.subTest(version=recipe['version']):
                validate_recipes(row, report_for(row, hashes))

    def test_signing_refuses_other_lexical_recipes_with_consistent_hashes(self):
        for case in shared_cases():
            if case.get('accept', False):
                continue
            row, hashes = row_with_lexical(strict_json(case['recipe']))
            with self.subTest(case=case['name']), self.assertRaisesRegex(ValueError, '^unsupported lexical recipe$'):
                validate_recipes(row, report_for(row, hashes))
        row, hashes = row_with_lexical({'version': 1})
        with self.assertRaisesRegex(ValueError, '^unsupported lexical recipe$'):
            validate_recipes(row, report_for(row, hashes))

    def test_high_precision_lexical_hash_input_is_refused(self):
        row, hashes = row_with_lexical(LEXICAL_RECIPES[0])
        raw = row['recipe_hash_inputs']['lexical'].replace('1.2', '1.20000000000000001')
        row['recipe_hash_inputs']['lexical'] = raw
        hashes['lexical'] = hashlib.sha256(raw.encode()).hexdigest()
        with self.assertRaises(ValueError):
            validate_recipes(row, report_for(row, hashes))

    def test_report_recipe_refuses_float_spelling_for_integer_field(self):
        row, hashes = recipe_fixture()
        report = report_for(row, hashes)
        report['retrieval_recipe'] = dict(row['retrieval_recipe'], dense_depth=50.0)
        with self.assertRaises(ValueError):
            validate_recipes(row, report)

    def test_lexical_hash_input_must_still_match_the_row(self):
        row, hashes = recipe_fixture(lexical=LEXICAL_RECIPES[1])
        row['recipe_hash_inputs']['lexical'] = json.dumps(LEXICAL_RECIPES[0], separators=(',', ':'))
        with self.assertRaisesRegex(ValueError, '^lexical recipe differs from hash input$'):
            validate_recipes(row, report_for(row, hashes))


if __name__ == '__main__':
    unittest.main()
