import unittest

from updater.deploy_recipe_numbers import parse_law_float, same_json


class ForeignFloat(float):
    pass


class UnknownRecipeNumberTest(unittest.TestCase):
    def test_unknown_types_raise_with_the_type_name(self):
        for left, right in ((ForeignFloat(0.5), 0.5), (0.5, ForeignFloat(0.5)),
                            ({'value': ForeignFloat(0.5)}, {'value': 0.5}),
                            ({'extra': ForeignFloat(0.5)}, {'other': 0.5}),
                            ([1, ForeignFloat(0.5)], [1])):
            with self.subTest(left=type(left).__name__, right=type(right).__name__), self.assertRaisesRegex(TypeError, 'ForeignFloat'):
                same_json(left, right)

    def test_unrelated_unicode_case_pairs_are_not_folded(self):
        from updater.deploy_recipe_numbers import admissible_recipe
        self.assertTrue(admissible_recipe({'ä': 1, 'Ä': 2}))

    def test_inadmissible_values_under_unmatched_entries_fail(self):
        bad = parse_law_float('1e401')
        self.assertFalse(same_json({'extra': bad}, {'other': 1}))
        self.assertFalse(same_json([1, bad], [1]))
        for left, right in (({'bad': bad, 'foreign': ForeignFloat(1)}, {}),
                            ([bad, ForeignFloat(1)], [])):
            with self.subTest(left=type(left).__name__), self.assertRaisesRegex(TypeError, 'ForeignFloat'):
                same_json(left, right)
