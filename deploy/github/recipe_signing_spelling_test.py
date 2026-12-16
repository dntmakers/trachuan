import json
from pathlib import Path
import unittest

import recipe_numbers
from recipe_vector_test_support import validate_cases as validate_vector_cases


def validate_cases(cases):
    validate_vector_cases(cases, spelling=True)


class SigningSpellingTest(unittest.TestCase):
    def test_go_generated_signing_verdicts(self):
        path = Path(__file__).parent / 'testdata/law-signing-spelling-vectors.json'
        cases = json.loads(path.read_bytes())
        validate_cases(cases)
        for case in cases:
            with self.subTest(name=case['name']):
                self.assertEqual(recipe_numbers.signing_number(case['token'], case['kind']), case['signable'])
