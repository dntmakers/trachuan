import json
from pathlib import Path
import unittest

from updater import deploy_recipe_numbers


class SigningSpellingTest(unittest.TestCase):
    def test_go_generated_signing_verdicts(self):
        path = Path(__file__).resolve().parents[2] / 'github/testdata/law-signing-spelling-vectors.json'
        for case in json.loads(path.read_bytes()):
            with self.subTest(name=case['name']):
                self.assertEqual(deploy_recipe_numbers.signing_number(case['token'], case['kind']), case['signable'])
