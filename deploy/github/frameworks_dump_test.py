import importlib
import json
import os
from pathlib import Path
import shutil
import tempfile
import time
import unittest
from unittest.mock import patch

from frameworks_test_support import SENTINEL, fake_dump, release_sql, schema_sql, use_fake_pg_restore, write_pg_restore


COREFOUNDATION_CHILD_VARIABLES = {'__CF_USER_TEXT_ENCODING'}


class FrameworksDumpTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_dump')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        use_fake_pg_restore(self, self.path / 'bin')

    def fake(self, **settings):
        path = write_pg_restore(self.path / ('pg_restore-' + str(len(list(self.path.glob('pg_restore-*'))))), **settings)
        patcher = patch.dict(os.environ, CORPUS_PG_RESTORE=str(path))
        patcher.start()
        self.addCleanup(patcher.stop)
        return path

    def dump(self, data):
        path = self.path / 'frameworks.dump'
        path.write_bytes(data)
        return path

    def refused(self, data, version, message):
        with self.assertRaisesRegex(ValueError, message) as caught:
            self.module.check_dump(self.dump(data), version)
        self.assertNotIn(SENTINEL, str(caught.exception))

    def test_versions_match_the_signer_digests(self):
        self.assertEqual(set(self.module.FACTS), set(importlib.import_module('frameworks_release').SCHEMA_SHA256))
        for version, facts in self.module.FACTS.items():
            self.assertEqual(facts, sorted(facts))

    def test_dump_of_each_version_passes_only_as_that_version(self):
        for version in (1, 2):
            with self.subTest(version=version):
                self.module.check_dump(self.dump(fake_dump(version)), version)
                self.refused(fake_dump(version), 3 - version, 'schema differs')
        self.refused(fake_dump(1), 3, 'unsupported frameworks schema version')

    def test_version_distinguishing_ddl_must_match(self):
        not_valid = schema_sql(1).replace(
            ",\n    CONSTRAINT source_file_text_source_check CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text])))",
            '') + ("ALTER TABLE public.source_file\n    ADD CONSTRAINT source_file_text_source_check CHECK ((text_source = ANY "
                   "(ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text]))) NOT VALID;\n")
        cases = {
            'evidence provenance in schema 1': (1, schema_sql(1, evidence=',\n    text_source text')),
            'missing evidence provenance': (2, schema_sql(2, evidence='')),
            'widened schema 1 sources': (1, schema_sql(1, sources=schema_sql(2).split('ARRAY[')[-1].split('])')[0])),
            'relabeled release check': (1, schema_sql(1, release='CHECK ((schema_version = 2))')),
            'unvalidated text source check': (1, not_valid),
            'repeated table': (1, schema_sql(1) + schema_sql(1)),
            'missing table': (1, schema_sql(1).replace('CREATE TABLE public.release (', 'CREATE TABLE public.other (')),
            'collated text source': (1, schema_sql(1).replace('    text_source text NOT NULL,',
                                                              '    text_source text COLLATE public.invented_ci NOT NULL,')),
            'collated evidence provenance': (2, schema_sql(2).replace('    text_source text,',
                                                                      '    text_source text COLLATE public.invented_ci,')),
        }
        for name, (version, schema) in cases.items():
            with self.subTest(name=name):
                self.refused(fake_dump(version, schema=schema), version, 'schema differs')

    def test_release_row_must_carry_the_version(self):
        cases = {
            'other version': release_sql(2),
            'two rows': release_sql(1, rows=['t\tframeworks\t1', 't\tframeworks\t1']),
            'no row': 'SET standard_conforming_strings = on;\n',
            'text value': release_sql(1, rows=['t\tframeworks\tone']),
            'short row': release_sql(1, rows=['t\t1']),
        }
        for name, data in cases.items():
            with self.subTest(name=name):
                self.refused(fake_dump(1, data=data), 1, 'release row differs')

    def test_pg_restore_must_be_version_18_or_newer_and_succeed(self):
        for version in ('16.4 (Ubuntu 16.4-1)', '17.2', 'unknown'):
            with self.subTest(version=version):
                self.fake(version=version)
                self.refused(fake_dump(1), 1, 'pg_restore 18 or newer is required')
        self.fake(version='19.0')
        self.module.check_dump(self.dump(fake_dump(1)), 1)
        self.fake(fail=True)
        self.refused(fake_dump(1), 1, 'could not read')
        self.fake()
        self.refused(b'not an archive ' + SENTINEL.encode(), 1, 'could not read')
        with self.assertRaisesRegex(ValueError, 'invalid frameworks dump'):
            self.module.check_dump(self.path / 'missing.dump', 1)
        self.fake(flood=self.module.LIMIT)
        self.refused(fake_dump(1), 1, 'exceeds size limit')

    def test_child_environment_holds_no_inherited_secrets(self):
        captured = self.path / 'environment.jsonl'
        self.fake(environment=captured)
        secrets = dict(GITHUB_TOKEN='SECRET-1', ACTIONS_ID_TOKEN_REQUEST_URL='SECRET-2', ACTIONS_ID_TOKEN_REQUEST_TOKEN='SECRET-3',
                       AWS_ACCESS_KEY_ID='SECRET-4', AWS_SECRET_ACCESS_KEY='SECRET-5', FRAMEWORKS_READ_KEY_ID='SECRET-6',
                       OCI_SECRET_VALUE='SECRET-7', COSIGN_KEY='SECRET-8', FAKE_LOG='SECRET-9')
        with patch.dict(os.environ, secrets):
            self.module.check_dump(self.dump(fake_dump(1)), 1)
        environments = [json.loads(line) for line in captured.read_text().splitlines()]
        self.assertEqual(len(environments), 3)
        for environment in environments:
            self.assertEqual(set(environment) - COREFOUNDATION_CHILD_VARIABLES, {'PATH', 'LC_ALL', 'TZ'})
            self.assertEqual((environment['LC_ALL'], environment['TZ']), ('C', 'UTC'))
            self.assertEqual(environment['PATH'], os.environ['PATH'])
            self.assertFalse([key for key in environment if key.startswith('AWS_') or '_KEY' in key or '_SECRET' in key])
            self.assertNotIn('SECRET-', json.dumps(environment))

    def test_one_deadline_bounds_reading_and_waiting_and_reaps_the_child(self):
        for name, settings in (('silent', dict(delay=60)), ('lingering', dict(delay_after=60))):
            with self.subTest(name=name):
                pid = self.path / (name + '.pid')
                self.fake(pid=pid, **settings)
                started = time.monotonic()
                with patch.object(self.module, 'TIMEOUT', 0.5):
                    self.refused(fake_dump(1), 1, 'timed out')
                self.assertLess(time.monotonic() - started, 30)
                with self.assertRaises(ProcessLookupError):
                    os.kill(int(pid.read_text()), 0)

    def test_missing_pg_restore_is_refused_and_path_is_the_fallback(self):
        with patch.dict(os.environ, CORPUS_PG_RESTORE=str(self.path / 'missing')):
            self.refused(fake_dump(1), 1, 'pg_restore 18 or newer is required')
        environment = {key: value for key, value in os.environ.items() if key != 'CORPUS_PG_RESTORE'}
        with patch.dict(os.environ, environment | dict(PATH=str(self.path / 'empty')), clear=True):
            self.refused(fake_dump(1), 1, 'pg_restore 18 or newer is required')
        python = os.path.dirname(shutil.which('python3'))
        with patch.dict(os.environ, environment | dict(PATH=str(self.path / 'bin') + os.pathsep + python), clear=True):
            self.module.check_dump(self.dump(fake_dump(1)), 1)


if __name__ == '__main__':
    unittest.main()
