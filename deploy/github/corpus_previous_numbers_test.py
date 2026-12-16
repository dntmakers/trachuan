import json
import unittest

from corpus_manifest_schema import decode
from corpus_previous import bind_previous_recipe
from corpus_test_support import retrieval_recipe


class PreviousRecipeNumberTest(unittest.TestCase):
    def test_integer_recipe_field_rejects_decimal_spelling(self):
        valid = retrieval_recipe()
        encoded = json.dumps(valid).replace('"dense_depth": 50', '"dense_depth": 50.0')
        invalid = decode(encoded)
        manifest = {'recipes': {'retrieval': valid}}
        with self.assertRaises(ValueError):
            bind_previous_recipe({'version': 2, 'retrieval_recipe': invalid}, manifest)
        with self.assertRaises(ValueError):
            bind_previous_recipe({'version': 2, 'retrieval_recipe': valid}, {'recipes': {'retrieval': invalid}})
