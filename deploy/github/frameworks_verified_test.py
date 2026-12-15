import importlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from frameworks_test_support import (PREVIOUS, REL, SENTINEL, VECTORS, bind, changes_bytes, digest, fake_dump, link_previous,
                                     release_sql, report_hash, state, use_fake_pg_restore, write_objects)


class FrameworksVerifiedTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_verified')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        use_fake_pg_restore(self, self.path / 'bin')

    def objects(self, value):
        directory = self.path / 'objects'
        write_objects(directory, value)
        return directory

    def test_verify_outputs_the_dump_digest_and_schema_version(self):
        value = state(schema_version=2)
        output = self.module.verify(REL, report_hash(value), self.objects(value))
        self.assertEqual(output, f"dump_sha256={digest(value['dump'])}\nschema_version=2\n")
        schema_one = state(schema_version=1)
        schema_one['build']['recipe']['parameters']['schema_sha256'] = 'fd1def7ada68f465bf4e319cd03dd0769f51613d1b8807d2d532ee5cd93fea15'
        bind(schema_one)
        with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
            self.module.verify(REL, report_hash(schema_one), self.objects(schema_one))

    def test_verify_reads_four_pair_and_dump(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']
        value = state()
        draft = json.loads(vectors['draft_json'])
        measured = json.loads(vectors['measured_json']['valid'])
        value['build']['recipe']['version'] = 4
        value['build']['recipe']['parameters']['retrieval_recipe'] = draft
        value['build']['retrieval_recipe'] = measured
        value['row']['retrieval_recipe'] = measured
        value['build']['calibration_sha256'] = measured['abstention']['calibration_sha256']
        value['report']['calibration_sha256'] = measured['abstention']['calibration_sha256']
        value['report']['threshold'] = measured['abstention']['threshold']
        row = 't\tframeworks\t2\t' + json.dumps(measured)
        value['dump'] = fake_dump(2, data=release_sql(2, [row]))
        bind(value)
        self.assertEqual(self.module.verify(REL, report_hash(value), self.objects(value)),
                         f"dump_sha256={digest(value['dump'])}\nschema_version=2\n")
        self.module.compare(REL, report_hash(value), self.objects(value), self.verified(value))

    def test_verify_refuses_consistent_metadata_over_a_dump_of_another_schema(self):
        value = state(schema_version=2)
        value['dump'] = fake_dump(1)
        bind(value)
        with self.assertRaisesRegex(ValueError, '^frameworks dump schema differs from release schema version$') as caught:
            self.module.verify(REL, report_hash(value), self.objects(value))
        self.assertNotIn(SENTINEL, str(caught.exception))

    def test_verification_refuses_rebound_dump_with_another_retrieval_recipe(self):
        for old, new in [(b'"version": 2', b'"version": 4'), (b'"threshold": 0.5', b'"threshold": 0.50000000000000001'),
                         (b'"k": 60', b'"k": 61')]:
            with self.subTest(field=old):
                value = state()
                self.assertIn(old, value['dump'])
                value['dump'] = value['dump'].replace(old, new)
                bind(value)
                with self.assertRaisesRegex(ValueError, 'dump retrieval recipe'):
                    self.module.verify(REL, report_hash(value), self.objects(value))

    def test_verify_inspects_the_archive_that_was_hashed(self):
        value = state()
        production = value['dump']
        value['dump'] = production.replace(b'"version": 2', b'"version": 4')
        self.assertNotEqual(production, value['dump'])
        directory = self.objects(bind(value))
        validate = self.module.validate_release

        def replace_after_hash(*args):
            facts = validate(*args)
            replacement = self.path / 'replacement'
            replacement.write_bytes(production)
            replacement.replace(directory / 'frameworks.dump')
            return facts

        with patch.object(self.module, 'validate_release', side_effect=replace_after_hash):
            with self.assertRaises(ValueError):
                self.module.verify(REL, report_hash(value), directory)

    def test_verify_and_compare_require_the_dispatched_report(self):
        value = state()
        for function in (lambda r: self.module.verify(REL, r, self.objects(value)),
                         lambda r: self.module.compare(REL, r, self.objects(value), self.verified(value))):
            with self.assertRaisesRegex(ValueError, 'report differs from the dispatched SHA-256'):
                function('0' * 64)

    def verified(self, value, **changes):
        return dict(dict(VERIFIED_DUMP_SHA256=digest(value['dump']), VERIFIED_SCHEMA_VERSION=str(value['row']['schema_version'])),
                    **changes)

    def test_compare_accepts_only_the_verified_dump_and_schema(self):
        value = state(schema_version=2)
        directory = self.objects(value)
        self.module.compare(REL, report_hash(value), directory, self.verified(value))
        for changes, pattern in (
                (dict(VERIFIED_DUMP_SHA256='0' * 64), '^frameworks dump differs from the verified dump$'),
                (dict(VERIFIED_SCHEMA_VERSION='1'), '^frameworks dump differs from the verified dump$'),
                (dict(VERIFIED_DUMP_SHA256=''), '^invalid verified dump SHA-256$'),
                (dict(VERIFIED_SCHEMA_VERSION='2.0'), '^invalid verified schema version$'),
                (dict(VERIFIED_SCHEMA_VERSION='02'), '^invalid verified schema version$'),
                (dict(VERIFIED_DUMP_SHA256='A' * 64), '^invalid verified dump SHA-256$')):
            with self.subTest(changes=changes), self.assertRaisesRegex(ValueError, pattern):
                self.module.compare(REL, report_hash(value), directory, self.verified(value, **changes))
        with self.assertRaisesRegex(ValueError, '^invalid verified dump SHA-256$'):
            self.module.compare(REL, report_hash(value), directory, {})

    def test_verify_and_compare_refuse_missing_or_mutated_sidecars(self):
        value = state(schema_version=2)
        for name, pattern in (('identity.jsonl', '^unknown identity\\.jsonl record kind$'),
                              ('changes.jsonl', '^baseline changes\\.jsonl must have zero records$')):
            with self.subTest(mutated=name):
                directory = self.objects(value)
                (directory / name).write_bytes((directory / name).read_bytes() + b'{"kind":"other"}\n')
                with self.assertRaisesRegex(ValueError, pattern) as caught:
                    self.module.verify(REL, report_hash(value), directory)
                self.assertNotIn(SENTINEL, str(caught.exception))
                with self.assertRaisesRegex(ValueError, pattern) as caught:
                    self.module.compare(REL, report_hash(value), directory, self.verified(value))
                self.assertNotIn(SENTINEL, str(caught.exception))
            with self.subTest(missing=name):
                directory = self.objects(value)
                (directory / name).unlink()
                with self.assertRaises(FileNotFoundError):
                    self.module.verify(REL, report_hash(value), directory)
                with self.assertRaises(FileNotFoundError):
                    self.module.compare(REL, report_hash(value), directory, self.verified(value))
        extra_version = ('{"access":"licensed","amends":null,"id":{"code":"fw-gamma","version":"1.0"},'
                         '"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,'
                         '"name":"Gamma ' + SENTINEL + '","ordinal":3,"publisher":"Synthetic","released":null,'
                         '"supersedes":null}\n').encode('utf-8')
        directory = self.objects(value)
        (directory / 'identity.jsonl').write_bytes((directory / 'identity.jsonl').read_bytes() + extra_version)
        with self.assertRaisesRegex(ValueError, '^identity\\.jsonl differs from build\\.json downstream$') as caught:
            self.module.verify(REL, report_hash(value), directory)
        self.assertNotIn(SENTINEL, str(caught.exception))
        with self.assertRaisesRegex(ValueError, '^identity\\.jsonl differs from build\\.json downstream$') as caught:
            self.module.compare(REL, report_hash(value), directory, self.verified(value))
        self.assertNotIn(SENTINEL, str(caught.exception))
        linked = link_previous(state(schema_version=2), state(PREVIOUS, schema_version=2))
        directory = self.objects(linked)
        (directory / 'changes.jsonl').write_bytes(changes_bytes(
            REL,
            previous=dict(rel=PREVIOUS, identity_sha256=linked['build']['downstream']['previous']['identity_sha256']),
            records=(dict(kind='control_added', id=dict(code='fw-alpha', version='1.0', citation=SENTINEL)),)))
        with self.assertRaisesRegex(ValueError, '^changes\\.jsonl differs from build\\.json downstream$') as caught:
            self.module.verify(REL, report_hash(linked), directory)
        self.assertNotIn(SENTINEL, str(caught.exception))
        with self.assertRaisesRegex(ValueError, '^changes\\.jsonl differs from build\\.json downstream$') as caught:
            self.module.compare(REL, report_hash(linked), directory, self.verified(linked))
        self.assertNotIn(SENTINEL, str(caught.exception))


if __name__ == '__main__':
    unittest.main()
