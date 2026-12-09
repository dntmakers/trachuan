from pathlib import Path
import re
import unittest
from unittest.mock import patch

import corpus_rules


class CorpusRulesTest(unittest.TestCase):
    def test_cutoff_literal_stays_on_one_line(self):
        text = Path(corpus_rules.__file__).read_text()
        self.assertIsNotNone(re.search(r"^LEGACY_CUTOFF = \{'vn': '20261118_2'\}$", text, re.MULTILINE))
        self.assertEqual(corpus_rules.LEGACY_CUTOFF, {'vn': '20261118_2'})

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_2'}, clear=True)
    def test_upload_and_first_signing_take_the_older_shape_only_at_the_cutoff(self):
        allowed = {rel: corpus_rules.older_shape_allowed('vn', rel)
                   for rel in ('20990101', '20990102_1', '20990102_2', '20990102_10', '20990102_3')}
        self.assertEqual(allowed, {'20990101': False, '20990102_1': False, '20990102_2': True, '20990102_10': False,
                                   '20990102_3': False})

    def test_country_without_cutoff_never_takes_the_older_shape(self):
        self.assertFalse(corpus_rules.older_shape_allowed('us', '20000101_1'))

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_2'}, clear=True)
    def test_first_signing_without_a_decision_needs_exactly_the_cutoff(self):
        allowed = {rel: corpus_rules.first_signing_allowed('vn', rel, {})
                   for rel in ('20990101_1', '20990102_1', '20990102_2', '20990102_3')}
        self.assertEqual(allowed, {'20990101_1': False, '20990102_1': False, '20990102_2': True, '20990102_3': False})
        self.assertFalse(corpus_rules.first_signing_allowed('us', '20990102_2', {}))

    def test_first_signing_with_a_decision_is_not_limited_by_the_cutoff(self):
        for field in corpus_rules.DECISION_FIELDS:
            self.assertTrue(corpus_rules.first_signing_allowed('vn', '20990103_1', {field: 'a' * 64}))

    def test_decision_fields_are_the_two_report_hashes_and_the_three_evidence_hashes(self):
        self.assertEqual(corpus_rules.DECISION_FIELDS, ('eval_report_sha256', 'previous_report_sha256', 'findings_sha256',
                                                        'identity_sha256', 'changes_sha256'))
        for field in corpus_rules.DECISION_FIELDS:
            self.assertTrue(corpus_rules.has_decision({field: 'none'}))
        self.assertFalse(corpus_rules.has_decision({'complete': True}))

    def test_status_endpoint_serves_only_vietnam(self):
        corpus_rules.require_status_country('vn')
        with self.assertRaises(ValueError):
            corpus_rules.require_status_country('us')


if __name__ == '__main__':
    unittest.main()
