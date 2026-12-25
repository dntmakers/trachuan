import json
import unittest

from updater.corpus_verify_test import manifest
from updater.deploy_corpus_release_row import validate


class ReleaseRowTest(unittest.TestCase):
    def test_restored_row_validation_rejects_changed_and_accepts_matching_projection(self):
        signed = manifest()
        row = {'manifest': signed}
        projection = {key: signed[key] for key in ('country', 'rel', 'schema_version', 'recipes')}
        validate(lambda row, query: json.dumps(projection), row)
        projection['schema_version'] += 1
        with self.assertRaisesRegex(ValueError, 'restored release row differs'):
            validate(lambda row, query: json.dumps(projection), row)
