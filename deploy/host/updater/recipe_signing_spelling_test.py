import json
from pathlib import Path
import unittest

from updater import deploy_recipe_numbers
from updater.recipe_vector_test_support import validate_cases as validate_vector_cases


def validate_cases(cases):
    validate_vector_cases(cases, spelling=True)


class SigningSpellingTest(unittest.TestCase):
    def test_go_generated_signing_verdicts(self):
        path = Path(__file__).resolve().parents[2] / 'github/testdata/law-signing-spelling-vectors.json'
        cases = json.loads(path.read_bytes())
        validate_cases(cases)
        for case in cases:
            with self.subTest(name=case['name']):
                self.assertEqual(deploy_recipe_numbers.signing_number(case['token'], case['kind']), case['signable'])
