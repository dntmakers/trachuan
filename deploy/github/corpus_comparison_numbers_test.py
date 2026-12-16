import copy
import json
import unittest

from corpus_comparison import same_recipes
from corpus_manifest_schema import decode
from corpus_previous import bind_previous_recipe
from corpus_test_support import recipe_fixture


class RecipeComparisonNumberTest(unittest.TestCase):
    def setUp(self):
        row, self.hashes = recipe_fixture()
        self.recipe = row['retrieval_recipe']
        self.recipe['abstention']['threshold'] = 0.75
        raw = json.dumps(self.recipe).replace('0.75', '0.75000000000000001')
        self.prior = dict(version=2, retrieval_recipe=decode(raw), recipes=self.hashes)

    def test_previous_recipe_refuses_extra_decimal_digits(self):
        with self.assertRaises(ValueError):
            bind_previous_recipe(self.prior, {'recipes': {'retrieval': self.recipe}})

    def test_comparison_refuses_extra_decimal_digits(self):
        current = dict(version=2, retrieval_recipe=copy.deepcopy(self.recipe), recipes=self.hashes)
        self.assertFalse(same_recipes(current, self.prior))
        self.prior['retrieval_recipe'] = decode(json.dumps(self.recipe).replace('0.75', '0.750'))
        self.assertTrue(same_recipes(current, self.prior))
