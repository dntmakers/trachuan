from collections import Counter
import hashlib
import json
from pathlib import Path
import unittest

import corpus_recipes
from corpus_manifest_schema import decode
from corpus_recipe_shapes import EMBEDDING
from corpus_test_support import recipe_fixture
from recipe_numbers import admissible_recipe
from recipe_vector_test_support import validate_cases


class LawNumberVectorsTest(unittest.TestCase):
    def test_go_law_recipe_verdicts(self):
        cases = json.loads((Path(__file__).parent / 'testdata/law-recipe-vectors.json').read_bytes())
        validate_cases(cases)
        expected = Counter(case['kind'] for case in cases)
        self.assertEqual(set(expected), {'dense', 'lexical', 'retrieval', 'chunk'})
        seen = Counter()
        for case in cases:
            self.assertIs(type(case['valid']), bool)
            if case['kind'] != 'chunk':
                self.assertIs(type(case['shape_valid']), bool)
            seen[case['kind']] += 1
            with self.subTest(case=case['name']):
                try:
                    recipe = decode(case['recipe'])
                    if case['kind'] == 'lexical':
                        corpus_recipes.supported_lexical(recipe)
                    elif case['kind'] == 'retrieval':
                        corpus_recipes.supported_retrieval(recipe)
                    elif case['kind'] == 'dense':
                        row, hashes = recipe_fixture()
                        row['dense_recipe'] = recipe
                        for name in ('query', 'document'):
                            raw = json.dumps({key: recipe[name][key] for key in EMBEDDING[0]},
                                             ensure_ascii=False, separators=(',', ':'))
                            row['recipe_hash_inputs'][name] = raw
                            hashes[name] = hashlib.sha256(raw.encode()).hexdigest()
                        corpus_recipes.validate_recipes(row, dict(version=2, retrieval_recipe=row['retrieval_recipe'],
                                                                  recipes=hashes))
                    elif case['kind'] == 'chunk' and not admissible_recipe(recipe):
                        raise ValueError('invalid chunk recipe')
                except (ValueError, KeyError, TypeError):
                    actual = False
                else:
                    actual = True
                self.assertEqual(actual, case['valid'])
        self.assertEqual(seen, expected)
