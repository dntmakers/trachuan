import hashlib
import json
import tempfile
import unittest
from pathlib import Path

from corpus_build_schema import verified_schema, verified_knowledge_report
from corpus_gap_policy import MIGRATION_REGISTRY_SHA256
from corpus_manifest import decode
from gap_profile import DETECTORS, DETECTOR_HASHES, RECIPE_HASHES


def contract(mode='observe'):
    detectors = json.loads(json.dumps(DETECTORS))
    next(item for item in detectors if item['id'] == 'knowledge_stale')['severity'] = 'blocking' if mode == 'enforce' else 'review'
    return dict(version=1, observation_contract='knowledge-stale-observation/1',
                gap_policy={'registry_sha256': MIGRATION_REGISTRY_SHA256, 'migrations': [
                    {'name': 'knowledge-stale/1', 'kind': 'knowledge_stale', 'mode': mode}]},
                evidence_recipe_sha256=RECIPE_HASHES[mode], detector_registry_sha256=DETECTOR_HASHES[mode],
                detectors=detectors, knowledge_sha256='none', knowledge_report_sha256='none')


class GapBuildTest(unittest.TestCase):
    def test_knowledge_report_is_bound_to_manifest_and_identity(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            report = json.dumps(dict(schema=2, country='vn', rel='20990101_1', knowledge_sha256='a' * 64,
                                     records=[], decisions=[])).encode()
            (path / 'knowledge-report.json').write_bytes(report)
            value = contract()
            value['knowledge_sha256'] = 'a' * 64
            value['knowledge_report_sha256'] = hashlib.sha256(report).hexdigest()
            lines = [value['knowledge_sha256'] + '  knowledge.yaml', value['knowledge_report_sha256'] + '  knowledge-report.json']
            expected = verified_knowledge_report(path, lines, value, 'vn', '20990101_1', decode)
            self.assertEqual(expected, (value['knowledge_report_sha256'], len(report)))
            for invalid in (lines[:-1], lines + [lines[-1]], [lines[0], 'b' * 64 + '  knowledge-report.json']):
                with self.subTest(lines=invalid), self.assertRaises(ValueError):
                    verified_knowledge_report(path, invalid, value, 'vn', '20990101_1', decode)
            with self.assertRaises(ValueError):
                verified_knowledge_report(path, lines, value, 'vn', '20990102_1', decode)

    def test_absent_pair_rejects_manifest_members_and_unsolicited_file(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            value = contract()
            self.assertIsNone(verified_knowledge_report(path, [], value, 'vn', '20990101_1', decode))
            with self.assertRaises(ValueError):
                verified_knowledge_report(path, ['a' * 64 + '  knowledge.yaml'], value, 'vn', '20990101_1', decode)
            (path / 'knowledge-report.json').write_bytes(b'{}')
            with self.assertRaises(ValueError):
                verified_knowledge_report(path, [], value, 'vn', '20990101_1', decode)

    def test_report_rejects_malformed_records(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            record = dict(id='claim-1', kind='relation', target_key='vn:1', outcome='applied', reason=None, observation=None)
            for changed in (dict(record, kind='other'), dict(record, outcome='applied', reason='text'),
                            dict(record, outcome='stale', reason='text', observation=None), dict(record, extra=1)):
                report = json.dumps(dict(schema=2, country='vn', rel='20990101_1', knowledge_sha256='a' * 64,
                                         records=[changed], decisions=[])).encode()
                (path / 'knowledge-report.json').write_bytes(report)
                value = contract()
                value['knowledge_sha256'] = 'a' * 64
                value['knowledge_report_sha256'] = hashlib.sha256(report).hexdigest()
                lines = [value['knowledge_sha256'] + '  knowledge.yaml', value['knowledge_report_sha256'] + '  knowledge-report.json']
                with self.subTest(record=changed), self.assertRaises(ValueError):
                    verified_knowledge_report(path, lines, value, 'vn', '20990101_1', decode)

    def test_profile_pins_and_exact_fields(self):
        from corpus_build_schema import validate_gap_contract
        for mode in ('observe', 'enforce'):
            value = contract(mode)
            self.assertEqual(validate_gap_contract({'gap_contract': value}), value)
            compact = lambda obj: json.dumps(obj, ensure_ascii=False, separators=(',', ':'))
            encoded = compact(value['detectors'])
            self.assertEqual(hashlib.sha256(('{"detectors":' + encoded + '}').encode()).hexdigest(), DETECTOR_HASHES[mode])
            policy = [MIGRATION_REGISTRY_SHA256, [['knowledge-stale/1', 'knowledge_stale', mode]]]
            policy_hash = 'sha256:' + hashlib.sha256(compact(policy).encode()).hexdigest()
            args = ['evidence', '3', DETECTOR_HASHES[mode], encoded,
                    'findings.json/3,identity.jsonl/1,changes.jsonl/1',
                    'tree-transcription-divergence/1:5*min<3*max', 'knowledge-stale-observation/1', policy_hash]
            self.assertEqual(hashlib.sha256('\x00'.join(args).encode()).hexdigest(), RECIPE_HASHES[mode])
            variants = []
            for field, wrong in [('version', True), ('observation_contract', 'other'),
                                 ('detector_registry_sha256', '0' * 64),
                                 ('evidence_recipe_sha256', '0' * 64), ('knowledge_sha256', 'a' * 64)]:
                changed = json.loads(json.dumps(value))
                changed[field] = wrong
                variants.append(changed)
            changed = json.loads(json.dumps(value))
            changed['detectors'][0]['version'] = True
            variants.append(changed)
            changed = json.loads(json.dumps(value))
            changed['detectors'].reverse()
            variants.append(changed)
            changed = json.loads(json.dumps(value))
            changed['extra'] = 1
            variants.append(changed)
            for changed in variants:
                with self.subTest(mode=mode, changed=changed), self.assertRaises(ValueError):
                    validate_gap_contract({'gap_contract': changed})
        self.assertIsNone(validate_gap_contract({}))
        with self.assertRaises(ValueError):
            validate_gap_contract({'Gap_Contract': {}})

    def test_invalid_gap_contract_is_refused(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            data = json.dumps({'schema_version': 9, 'gap_contract': {}}).encode()
            (path / 'build.json').write_bytes(data)
            lines = [hashlib.sha256(data).hexdigest() + '  build.json']
            with self.assertRaises(ValueError):
                verified_schema(path, lines, {'schema_version': 9}, None, decode)
