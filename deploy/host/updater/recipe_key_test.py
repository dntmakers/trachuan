import unittest

from updater.deploy_corpus_probe import members
from updater.deploy_corpus_verify import decode_strict
from updater.deploy_recipe_numbers import json_key


class RecipeKeyTest(unittest.TestCase):
    def test_equal_number_spellings_have_one_key(self):
        values = ('1', '1.0', '1e0')
        keys = [json_key(decode_strict('{"recipe":{"v":' + value + '}}', 'recipe')) for value in values]
        self.assertEqual(len(set(keys)), 1)
        keys = [json_key(decode_strict('{"recipe":{"v":' + value + '}}', 'recipe')) for value in ('-0', '0')]
        self.assertEqual(len(set(keys)), 1)

    def test_equivalent_values_are_duplicate_probe_entries(self):
        for values in (('1', '1.0'), ('1', '1e0'), ('-0', '0')):
            entries = [decode_strict('{"recipe":{"v":' + value + '}}', 'recipe') for value in values]
            with self.subTest(values=values), self.assertRaises(ValueError):
                members(entries, lambda value: True)

    def test_inadmissible_numbers_are_refused(self):
        for value in ('1e401', '1.' + '0' * 400):
            with self.subTest(value=value), self.assertRaises(ValueError):
                json_key(decode_strict('{"recipe":{"v":' + value + '}}', 'recipe'))
