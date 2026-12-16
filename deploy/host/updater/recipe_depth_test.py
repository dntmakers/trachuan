import unittest

from updater.deploy_recipe_numbers import json_key, parse_law_float, preserve_recipes, same_json


class RecipeDepthTest(unittest.TestCase):
    def test_number_readers_accept_nine_hundred_nested_arrays(self):
        left = parse_law_float('1.0')
        right = 1
        for _ in range(900):
            left, right = [left], [right]
        left = preserve_recipes({'recipe': left})['recipe']
        self.assertTrue(same_json(left, right))
        self.assertEqual(json_key(left), json_key(right))
        self.assertEqual(hash(json_key(left)), hash(json_key(right)))
