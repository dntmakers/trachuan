import copy
import json
from pathlib import Path
import sys
import unittest

import corpus_number_vectors_test as github_law
import recipe_signing_spelling_test as github_spelling

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'host'))
from updater import corpus_number_vectors_test as host_law
from updater import recipe_signing_spelling_test as host_spelling


class VectorIntegrityTest(unittest.TestCase):
    def test_rejects_empty_missing_duplicate_unknown_or_unbalanced_cases(self):
        folder = Path(__file__).parent / 'testdata'
        for modules, name in (((github_law, host_law), 'law-recipe-vectors.json'),
                              ((github_spelling, host_spelling), 'law-signing-spelling-vectors.json')):
            cases = json.loads((folder / name).read_bytes())
            for module in modules:
                module.validate_cases(cases)
                mutations = [[], cases + [copy.deepcopy(cases[0])],
                             [case for case in cases if case['kind'] != cases[0]['kind']],
                             [dict(case, unknown=True) if index == 0 else case for index, case in enumerate(cases)],
                             [dict(case, kind='unknown') if index == 0 else case for index, case in enumerate(cases)],
                             [dict(case, **{('signable' if name.startswith('law-signing') else 'valid'): True})
                              for case in cases]]
                if not name.startswith('law-signing'):
                    mutations.append([dict(case, shape_valid=True) if case['kind'] != 'chunk' else case
                                      for case in cases])
                    mutations.append([{key: value for key, value in case.items() if key != 'shape_valid'}
                                      if case['kind'] == 'dense' else case for case in cases])
                for index, changed in enumerate(mutations):
                    with self.subTest(module=module.__name__, mutation=index), self.assertRaises(ValueError):
                        module.validate_cases(changed)
