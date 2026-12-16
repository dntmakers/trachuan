import json
import unittest

from updater.corpus_verify_test import manifest
from updater.deploy_corpus_database import Database


class RestoredNumberTest(unittest.TestCase):
    def test_restored_threshold_with_extra_digits_is_refused(self):
        signed = manifest()
        signed['recipes']['retrieval']['abstention']['threshold'] = 0.75
        restored = {key: signed[key] for key in ('country', 'rel', 'schema_version', 'recipes')}
        raw = json.dumps(restored).replace('0.75', '0.75000000000000001')
        class Fake:
            def on_target(self, row, query):
                return raw
        with self.assertRaisesRegex(ValueError, 'restored release row differs'):
            Database.validate(Fake(), {'manifest': signed})
