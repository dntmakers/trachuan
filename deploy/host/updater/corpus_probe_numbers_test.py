import json
import unittest

from updater.corpus_verify_test import description, manifest
from updater import deploy_corpus_verify as verify
from updater import deploy_corpus_probe as probe


class ProbeNumberTest(unittest.TestCase):
    def test_legacy_probe_rejects_extra_lexical_digits(self):
        signed = manifest()
        report = description(signed)
        raw = json.dumps(report).replace('"k1": 1.2', '"k1": 1.20000000000000001')
        parsed = verify.decode_report(raw)
        self.assertFalse(verify.compatible(signed, parsed))

    def test_v2_probe_rejects_extra_lexical_digits(self):
        signed = manifest()
        report = description(signed)
        report['version'] = 2
        report['running_query']['protocol_version'] = 1
        report['lexical_recipes'] = [report.pop('lexical_recipe')]
        report['retrieval_recipes'][0]['abstention'].pop('threshold', None)
        report['retrieval_recipes'][0]['abstention'].pop('calibration_sha256', None)
        raw = json.dumps(report).replace('"k1": 1.2', '"k1": 1.20000000000000001')
        with self.assertRaises(ValueError):
            probe.parse(raw, 'describe')
