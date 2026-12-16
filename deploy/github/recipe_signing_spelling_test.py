import json
from pathlib import Path
import unittest

import recipe_numbers


class SigningSpellingTest(unittest.TestCase):
    def test_go_generated_signing_verdicts(self):
        path = Path(__file__).parent / 'testdata/law-signing-spelling-vectors.json'
        for case in json.loads(path.read_bytes()):
            with self.subTest(name=case['name']):
                self.assertEqual(recipe_numbers.signing_number(case['token'], case['kind']), case['signable'])
