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

    def test_signable_uses_captured_evaluate_if_file_changes_after_validation(self):
        value = state()
        directory = self.objects(value)
        env = dict(VERIFIED_DUMP_SHA256=digest(value['dump']), VERIFIED_SCHEMA_VERSION='2',
                   VERIFIED_ROW_SHA256=self.module.row_sha256(value['row']), VERIFIED_RECIPES_PLAIN='1')
        original = self.module.validate_release
        path = directory / 'evaluate.json'
        def swap(*args):
            result = original(*args)
            path.write_bytes(path.read_bytes().replace(b'"limit": 8', b'"limit": 8.0', 1))
            return result
        with patch.object(self.module, 'validate_release', side_effect=swap):
            self.module.signable(REL, report_hash(value), directory, env)

    def test_dump_changed_between_hash_and_restore_is_refused(self):
        from types import SimpleNamespace
        from upload_source import HeldFile
        value = state()
        directory = self.objects(value)
        source = directory / 'frameworks.dump'
        def replace_during_restore(dump, version, retrieval, expected):
            original = source.read_bytes()
            source.write_bytes(b'x' * len(original))
            return 'a' * 64, True
        with patch.object(HeldFile, 'stat', lambda item: SimpleNamespace(st_size=item.identity[0])), \
                patch('frameworks_verified.check_dump', side_effect=replace_during_restore), self.assertRaises(ValueError):
            self.module.verify(REL, report_hash(value), directory)

    def test_verify_outputs_the_dump_digest_and_schema_version(self):
        value = state(schema_version=2)
        output = self.module.verify(REL, report_hash(value), self.objects(value))
        self.assertEqual(output, f"dump_sha256={digest(value['dump'])}\nschema_version=2\n"
                                 f"row_sha256={self.module.row_sha256(value['row'])}\nrecipes_plain=1\n")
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
                         f"dump_sha256={digest(value['dump'])}\nschema_version=2\n"
                         f"row_sha256={self.module.row_sha256(value['row'])}\nrecipes_plain=1\n")
        self.module.compare(REL, report_hash(value), self.objects(value), self.verified(value))

    def test_signing_refuses_nonplain_dump_numbers_but_verification_accepts(self):
        for token, number in (('1e0', 1.0), ('1E0', 1.0), ('-0.0', 0.0), ('-0', 0.0), ('1e-7', 1e-7)):
            value = state()
            value['row']['retrieval_recipe']['abstention']['threshold'] = number
            value['build']['retrieval_recipe']['abstention']['threshold'] = number
            value['report']['threshold'] = number
            dumped = json.dumps(value['row']['retrieval_recipe'])
            old = '"threshold": ' + json.dumps(number)
            self.assertIn(old, dumped)
            dumped = dumped.replace(old, '"threshold": ' + token, 1)
            value['dump'] = fake_dump(2, data=release_sql(2, ['t\tframeworks\t2\t' + dumped]))
            bind(value)
            directory = self.objects(value)
            output = self.module.verify(REL, report_hash(value), directory)
            verified = dict(line.split('=', 1) for line in output.splitlines())
            with self.subTest(token=token):
                self.assertEqual(verified.get('recipes_plain'), '0')
                env = self.verified(value, VERIFIED_ROW_SHA256=verified['row_sha256'], VERIFIED_RECIPES_PLAIN='0')
                with self.assertRaisesRegex(ValueError, 'plain'):
                    self.module.signable(REL, report_hash(value), directory, env)

    def test_verify_refuses_dump_count_mismatch(self):
        value = state()
        value['dump'] = fake_dump(2, data=release_sql(2, controls=99))
        bind(value)
        directory = self.objects(value)
        with self.assertRaisesRegex(ValueError, 'release row'):
            self.module.verify(REL, report_hash(value), directory)

    def test_signing_refuses_nonplain_step_numbers(self):
        value = state()
        old, new = b'"citation_min_bytes": 1', b'"citation_min_bytes": 1e0'
        self.assertIn(old, value['dump'])
        value['dump'] = value['dump'].replace(old, new, 1)
        bind(value)
        directory = self.objects(value)
        output = self.module.verify(REL, report_hash(value), directory)
        verified = dict(line.split('=', 1) for line in output.splitlines())
        self.assertEqual(verified['recipes_plain'], '0')
        env = self.verified(value, VERIFIED_ROW_SHA256=verified['row_sha256'], VERIFIED_RECIPES_PLAIN='0')
        with self.assertRaisesRegex(ValueError, 'plain'):
            self.module.signable(REL, report_hash(value), directory, env)

    def test_signable_requires_plain_verified_dump(self):
        value = state()
        directory = self.objects(value)
        for plain in (None, '', '0', 'true', '01'):
            with self.subTest(plain=plain), self.assertRaisesRegex(ValueError, 'not plain'):
                self.module.signable(REL, report_hash(value), directory, self.verified(value, VERIFIED_RECIPES_PLAIN=plain))

    def test_signable_requires_verified_pair(self):
        from frameworks_test_support import state_four
        value = state_four()
        with self.assertRaisesRegex(ValueError, 'not signable'):
            self.module.signable(REL, report_hash(value), self.objects(value), self.verified(value))
        value = state()
        self.module.signable(REL, report_hash(value), self.objects(value), self.verified(value))

    def test_signable_refuses_dump_and_export_with_different_recipe_bytes(self):
        value = state()
        value['row']['retrieval_recipe']['abstention']['threshold'] = 0.0
        value['build']['retrieval_recipe']['abstention']['threshold'] = 0.0
        value['report']['threshold'] = 0.0
        dumped = json.loads(json.dumps(value['row']['retrieval_recipe']))
        dumped['abstention']['threshold'] = 0
        value['dump'] = fake_dump(2, data=release_sql(2, ['t\tframeworks\t2\t' + json.dumps(dumped)]))
        bind(value)
        directory = self.objects(value)
        output = self.module.verify(REL, report_hash(value), directory)
        verified = self.verified(value, VERIFIED_ROW_SHA256=dict(line.split('=', 1) for line in output.splitlines())['row_sha256'])
        with self.assertRaisesRegex(ValueError, 'release row differs'):
            self.module.signable(REL, report_hash(value), directory, verified)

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
                recipe = json.dumps(value['row']['retrieval_recipe']).encode()
                self.assertIn(old, recipe)
                self.assertIn(recipe, value['dump'])
                value['dump'] = value['dump'].replace(recipe, recipe.replace(old, new), 1)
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
        return dict(dict(VERIFIED_DUMP_SHA256=digest(value['dump']), VERIFIED_SCHEMA_VERSION=str(value['row']['schema_version']),
                         VERIFIED_ROW_SHA256=self.module.row_sha256(value['row']), VERIFIED_RECIPES_PLAIN='1'), **changes)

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
