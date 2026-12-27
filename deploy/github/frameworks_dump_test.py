from decimal import Decimal
import importlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from frameworks_test_support import (SENTINEL, VECTORS, combination_cases, combination_steps, fake_dump, release_recipes,
                                     release_sql, schema_sql, use_fake_pg_restore, valid_steps, write_pg_restore)


COREFOUNDATION_CHILD_VARIABLES = {'__CF_USER_TEXT_ENCODING'}


class FakeClock:
    def __init__(self):
        self.now = 0.0

    def __call__(self):
        return self.now


class FakeSelector:
    def __init__(self, clock, ready):
        self.clock, self.ready = clock, list(ready)

    def __enter__(self):
        return self

    def __exit__(self, *exception):
        return False

    def register(self, stream, events):
        self.stream = stream

    def select(self, timeout):
        self.clock.now += 1 if self.ready else timeout
        return [(self.stream, None)] if self.ready and self.ready.pop(0) else []


class FrameworksDumpTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_dump')
        self.retrieval = json.loads(json.dumps(release_recipes()['retrieval']), parse_float=Decimal)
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
            self.module.check_dump(self.dump(data), version, self.retrieval)
        self.assertNotIn(SENTINEL, str(caught.exception))

    def test_dump_recipe_float_spelling_never_produces_a_projection_hash(self):
        source = release_sql(2)
        self.assertIn('"dense_weight": 1', source)
        digest, allowed = self.module.check_row(source.replace('"dense_weight": 1', '"dense_weight": 1.0', 1),
                                                 2, self.retrieval)
        self.assertFalse(allowed)
        self.assertIsNone(digest)

    def test_dump_accepts_copy_escaped_parser_revision(self):
        original = valid_steps()['parse']
        updated = json.loads(json.dumps(original))
        updated['parameters']['parsers'][0]['revision'] = 'future\\revision'
        escaped = json.dumps(updated).replace('\\', '\\\\')
        script = release_sql(2).replace(json.dumps(original), escaped, 1)
        self.module.check_row(script, 2, self.retrieval)

    def test_dump_rejects_invalid_step_recipe(self):
        cases = json.loads(VECTORS.read_text())['step_cases']
        raw = next(case['recipe'] for case in cases if case['name'] == 'snapshot/2/parameters.public_floors')
        script = release_sql(2).replace(json.dumps(valid_steps()['snapshot']), raw)
        with self.assertRaises(ValueError):
            self.module.check_row(script, 2, self.retrieval)

    def test_dump_retrieval_four_vectors(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']['measured_json']
        for name, raw in vectors.items():
            retrieval = json.loads(raw, parse_float=Decimal)
            script = release_sql(2, ['t\tframeworks\t2\t' + raw])
            with self.subTest(name=name):
                if name == 'valid':
                    self.module.check_row(script, 2, retrieval)
                else:
                    with self.assertRaises(ValueError):
                        self.module.check_row(script, 2, retrieval)

    def test_versions_match_the_signer_digests(self):
        self.assertEqual(set(self.module.FACTS), set(importlib.import_module('frameworks_release').SCHEMA_SHA256))
        for version, facts in self.module.FACTS.items():
            self.assertEqual(facts, sorted(facts))

    def test_dump_accepts_only_schemas_two_and_three(self):
        for version in (2, 3):
            self.module.check_dump(self.dump(fake_dump(version)), version, self.retrieval)
        for actual, version in ((1, 2), (3, 2), (1, 3), (2, 3)):
            self.refused(fake_dump(actual), version, 'schema differs')
        for version in (1, 4, 2.0, 3.0, True, '2'):
            self.refused(fake_dump(2), version, 'unsupported frameworks schema version')

    def test_version_distinguishing_ddl_must_match(self):
        not_valid = schema_sql(2).replace(
            ",\n    CONSTRAINT source_file_text_source_check CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text, 'ocr_agent_corrected'::text])))",
            '') + ("ALTER TABLE public.source_file\n    ADD CONSTRAINT source_file_text_source_check CHECK ((text_source = ANY "
                   "(ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text, 'ocr_agent_corrected'::text]))) NOT VALID;\n")
        cases = {
            'missing evidence provenance': schema_sql(2, evidence=''),
            'narrowed schema 2 sources': schema_sql(2, sources=schema_sql(1).split('ARRAY[')[-1].split('])')[0]),
            'relabeled release check': schema_sql(2, release='CHECK ((schema_version = 1))'),
            'unvalidated text source check': not_valid,
            'repeated table': schema_sql(2) + schema_sql(2),
            'missing table': schema_sql(2).replace('CREATE TABLE public.release (', 'CREATE TABLE public.other ('),
            'collated text source': schema_sql(2).replace('    text_source text NOT NULL,',
                                                          '    text_source text COLLATE public.invented_ci NOT NULL,'),
            'collated evidence provenance': schema_sql(2).replace('    text_source text,',
                                                                  '    text_source text COLLATE public.invented_ci,'),
        }
        for name, schema in cases.items():
            with self.subTest(name=name):
                self.refused(fake_dump(2, schema=schema), 2, 'schema differs')

    def test_block_column_and_check_must_match_the_schema_version(self):
        check = ",\n    CONSTRAINT control_text_body_blocks_check CHECK ((jsonb_typeof(body_blocks) = 'array'::text))"
        column = ',\n    body_blocks jsonb'
        cases = {
            'missing column': (3, ''),
            'missing check': (3, column),
            'json column': (3, ',\n    body_blocks json' + check),
            'required column': (3, column + ' NOT NULL' + check),
            'weaker check': (3, column + check.replace("'array'", "'object'")),
            'schema 2 with the column': (2, column),
            'schema 2 with the column and check': (2, column + check),
        }
        for name, (version, blocks) in cases.items():
            with self.subTest(name=name):
                self.refused(fake_dump(version, schema=schema_sql(version, blocks=blocks)), version, 'schema differs')

    def test_dump_row_holds_one_of_the_four_release_combinations(self):
        for case in combination_cases():
            script = release_sql(case['schema'], steps=combination_steps(case))
            with self.subTest(case=case['name']):
                if case['valid']:
                    self.module.check_row(script, case['schema'], self.retrieval)
                else:
                    with self.assertRaisesRegex(ValueError, '^invalid frameworks dump step recipe$'):
                        self.module.check_row(script, case['schema'], self.retrieval)

    def test_release_row_must_carry_the_version(self):
        cases = {
            'other version': release_sql(1),
            'two rows': release_sql(2, rows=['t\tframeworks\t2', 't\tframeworks\t2']),
            'no row': 'SET standard_conforming_strings = on;\n',
            'text value': release_sql(2, rows=['t\tframeworks\ttwo']),
            'short row': release_sql(2, rows=['t\t2']),
        }
        for name, data in cases.items():
            with self.subTest(name=name):
                self.refused(fake_dump(2, data=data), 2, 'release row differs')

    def test_dump_requires_one_unambiguous_retrieval_recipe(self):
        original = release_sql(2)
        recipe = json.dumps(release_recipes()['retrieval'])
        def changed(old, new):
            self.assertIn(old, recipe)
            return original.replace(recipe, recipe.replace(old, new, 1), 1)
        for name, sql in {
            'missing': original.replace('retrieval_recipe', 'other', 1),
            'duplicate': original.replace('kind, rel', 'retrieval_recipe, rel', 1),
            'unknown': changed('"version": 2', '"version": 4'),
            'decimal': changed('"version": 2', '"version": 2.0'),
            'null': original.rsplit('\t', 1)[0] + '\t' + r'\N' + '\n\\.\n',
            'boolean': changed('"dense_weight": 1', '"dense_weight": true'),
            'duplicate key': changed('"version": 2', '"version": 4, "version": 2'),
            'malformed': changed('"version": 2', SENTINEL),
            'extra field': changed('"version": 2', '"version": 2, "unknown": 0'),
        }.items():
            with self.subTest(name=name):
                self.refused(fake_dump(2, data=sql), 2, 'dump retrieval recipe')

    def test_pg_restore_must_be_version_18_or_newer(self):
        for output, accepted in (('pg_restore (PostgreSQL) 18.1 (Ubuntu 18.1-1.pgdg24.04+1)\n', True),
                                 ('pg_restore (PostgreSQL) 19.0\n', True), ('pg_restore (PostgreSQL) 18\n', True),
                                 ('pg_restore (PostgreSQL) 17.2\n', False), ('pg_restore (PostgreSQL) 16.4 (Ubuntu)\n', False),
                                 ('pg_restore 18.1\n', False), ('unknown', False), ('', False)):
            with self.subTest(output=output), patch.object(self.module, 'run', return_value=output) as run:
                if accepted:
                    self.assertEqual(self.module.program(), os.environ['CORPUS_PG_RESTORE'])
                else:
                    with self.assertRaisesRegex(ValueError, 'pg_restore 18 or newer is required'):
                        self.module.program()
                run.assert_called_once_with([os.environ['CORPUS_PG_RESTORE'], '--version'])
        self.fake(version='16.4 (Ubuntu 16.4-1)')
        self.refused(fake_dump(2), 2, 'pg_restore 18 or newer is required')

    def test_failing_or_unreadable_archives_are_refused(self):
        self.fake(fail=True)
        self.refused(fake_dump(2), 2, 'could not read')
        self.fake()
        self.refused(b'not an archive ' + SENTINEL.encode(), 2, 'could not read')
        with self.assertRaisesRegex(ValueError, 'invalid frameworks dump'):
            self.module.check_dump(self.path / 'missing.dump', 2, self.retrieval)

    def test_child_environment_holds_no_inherited_secrets(self):
        capture = self.path / 'environment'
        capture.write_text('#!/usr/bin/env python3\nimport json, os\nprint(json.dumps(dict(os.environ)))\n')
        capture.chmod(0o755)
        secrets = dict(GITHUB_TOKEN='SECRET-1', ACTIONS_ID_TOKEN_REQUEST_URL='SECRET-2', ACTIONS_ID_TOKEN_REQUEST_TOKEN='SECRET-3',
                       AWS_ACCESS_KEY_ID='SECRET-4', AWS_SECRET_ACCESS_KEY='SECRET-5', FRAMEWORKS_READ_KEY_ID='SECRET-6',
                       OCI_SECRET_VALUE='SECRET-7', COSIGN_KEY='SECRET-8', FAKE_LOG='SECRET-9')
        with patch.dict(os.environ, secrets):
            environments = [json.loads(self.module.run([str(capture), '--version'])),
                            json.loads(self.module.run([str(capture), '--schema-only', '--file=-'], self.dump(fake_dump(2))))]
        for environment in environments:
            self.assertEqual(set(environment) - COREFOUNDATION_CHILD_VARIABLES, {'PATH', 'LC_ALL', 'TZ'})
            self.assertEqual((environment['LC_ALL'], environment['TZ']), ('C', 'UTC'))
            self.assertEqual(environment['PATH'], os.environ['PATH'])
            self.assertFalse([key for key in environment if key.startswith('AWS_') or '_KEY' in key or '_SECRET' in key])
            self.assertNotIn('SECRET-', json.dumps(environment))

    def collect(self, ready, written=b'', closed=True, code=0, wait_error=False):
        clock, waits = FakeClock(), []
        reader, writer = os.pipe()
        os.write(writer, written)
        if closed:
            os.close(writer)
        else:
            self.addCleanup(os.close, writer)

        class Process:
            stdout = os.fdopen(reader, 'rb')

            def wait(self, timeout):
                waits.append(timeout)
                if wait_error:
                    raise subprocess.TimeoutExpired('pg_restore', timeout)
                return code

        process = Process()
        self.addCleanup(process.stdout.close)
        try:
            return self.module.collect(process, clock, lambda: FakeSelector(clock, ready)), waits, clock
        except ValueError as error:
            return error, waits, clock

    def test_one_deadline_bounds_reading_and_waiting(self):
        timeout = self.module.TIMEOUT
        result, waits, clock = self.collect(ready=[True, True], written=b'listing')
        self.assertEqual(result, (0, b'listing'))
        self.assertEqual(waits, [timeout - 2])
        for name, settings in (('silent child', dict(ready=[], closed=False)),
                               ('lingering child', dict(ready=[True], written=b'partial', closed=False)),
                               ('slow exit', dict(ready=[True, True], written=b'listing', wait_error=True))):
            with self.subTest(name=name):
                error, waits, clock = self.collect(**settings)
                self.assertIsInstance(error, ValueError)
                self.assertEqual(str(error), 'pg_restore timed out reading the frameworks dump')
                self.assertLessEqual(clock.now, timeout + len(settings['ready']))
                self.assertTrue(all(wait <= timeout for wait in waits))
        with patch.object(self.module, 'LIMIT', 4):
            error, waits, _ = self.collect(ready=[True], written=b'listing')
        self.assertEqual(str(error), 'frameworks dump listing exceeds size limit')
        self.assertEqual(waits, [])

    def test_a_refused_child_is_killed_and_reaped(self):
        pid = self.path / 'child.pid'
        self.fake(pid=pid, linger=True)
        with patch.object(self.module, 'LIMIT', 256):
            self.refused(fake_dump(2), 2, 'exceeds size limit')
        with self.assertRaises(ProcessLookupError):
            os.kill(int(pid.read_text()), 0)

    def test_missing_pg_restore_is_refused_and_path_is_the_fallback(self):
        with patch.dict(os.environ, CORPUS_PG_RESTORE=str(self.path / 'missing')):
            self.refused(fake_dump(2), 2, 'pg_restore 18 or newer is required')
        environment = {key: value for key, value in os.environ.items() if key != 'CORPUS_PG_RESTORE'}
        with patch.dict(os.environ, environment | dict(PATH=str(self.path / 'empty')), clear=True):
            self.refused(fake_dump(2), 2, 'pg_restore 18 or newer is required')
        system = os.pathsep.join([str(self.path / 'bin'), '/usr/bin', '/bin'])
        with patch.dict(os.environ, environment | dict(PATH=system), clear=True):
            self.module.check_dump(self.dump(fake_dump(2)), 2, self.retrieval)


if __name__ == '__main__':
    unittest.main()
