import json
import sys
import unittest

from updater.deploy_corpus_database import Database
from updater.deploy_corpus_kind import FRAMEWORKS, LAW
from updater.deploy_frameworks_steps import SAFE, STEPS
from updater.deploy_io import command, CommandError, describe
from updater.deploy_release_target import LockLost
from updater.frameworks_steps_test import COMBINATIONS, StepsFixture, step_recipes
from updater.frameworks_verify_test import rules


class FrameworksValidateTest(StepsFixture, unittest.TestCase):
    def test_validate_reads_release_row_in_a_guarded_session_after_the_settings_check(self):
        self.steps.validate(self.row)
        self.assertEqual(self.names(), ['effective', 'validate'])
        args, _ = self.call('validate')
        self.assert_activator(args, self.name)
        sql = self.sql('validate')
        self.assert_guard_first(sql, 'FROM public.release WHERE singleton')
        self.assertNotIn('country', sql)
        for column in ("'kind',kind", "'versions',version_count", "'controls',control_count",
                       'SELECT pg_catalog.json_build_object(', 'pg_catalog.json_build_object(\'versions\''):
            self.assertIn(column, sql)

    def test_validate_accepts_and_checks_restored_step_recipes(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')},
                        kind='frameworks', steps=step_recipes())
        self.responses['validate'] = json.dumps(expected).encode()
        self.steps.validate(self.row)
        expected['steps']['snapshot']['parameters']['public_floors'] = 'changed'
        self.responses['validate'] = json.dumps(expected).encode()
        with self.assertRaises(ValueError):
            self.steps.validate(self.row)

    def test_validate_accepts_only_the_four_release_combinations(self):
        for case in json.loads(COMBINATIONS.read_text()):
            steps = step_recipes(min(max(case['snapshot'], 2), 4), min(max(case['parse'], 5), 8))
            steps['snapshot']['version'], steps['parse']['version'] = case['snapshot'], case['parse']
            steps['parse']['parameters']['schema'] = case['record']
            row = dict(self.row, manifest=dict(self.m, schema_version=case['schema']))
            self.responses['validate'] = json.dumps(dict(
                {key: row['manifest'][key] for key in ('rel', 'schema_version', 'recipes', 'counts')},
                kind='frameworks', steps=steps)).encode()
            with self.subTest(case=case['name']):
                if case['valid']:
                    self.steps.validate(row)
                else:
                    with self.assertRaisesRegex(ValueError, '^restored release row differs from manifest$'):
                        self.steps.validate(row)

    def test_validate_refuses_any_difference_from_manifest(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        changes = [dict(expected, rel='20990101'), dict(expected, schema_version=1), dict(expected, kind='law'),
                   {key: value for key, value in expected.items() if key != 'kind'},
                   dict(expected, counts=dict(expected['counts'], versions=expected['counts']['versions'] + 1)),
                   dict(expected, counts=dict(expected['counts'], controls=expected['counts']['controls'] - 1)),
                   dict(expected, recipes=dict(expected['recipes'], chunk={'version': 2}))]
        for value in [json.dumps(change).encode() for change in changes] + [b'\n', b'{"rel":', b'[]']:
            self.responses['validate'] = value
            with self.subTest(value=value), self.assertRaisesRegex(ValueError, 'release row'):
                self.steps.validate(self.row)

    def test_validate_refuses_rounded_recipe_number(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        expected['recipes']['retrieval']['abstention']['threshold'] = 0.75
        for old, new in ((b'"threshold": 0.75', b'"threshold": 0.75000000000000001'),
                         (b'"k1": 1.2', b'"k1": 1.20000000000000001'),
                         (b'"lexical_weight": 0.5', b'"lexical_weight": 0.50000000000000001'),
                         (b'"dense_depth": 50', b'"dense_depth": 50.0')):
            raw = json.dumps(expected).encode()
            self.assertIn(old, raw)
            self.responses['validate'] = raw.replace(old, new)
            with self.subTest(field=old), self.assertRaisesRegex(ValueError, 'release row'):
                self.steps.validate(self.row)

    def test_validate_refuses_noninteger_row_metadata(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        raw = json.dumps(expected).encode()
        for old, new in ((b'"schema_version": 2', b'"schema_version": 2.0'),
                         (b'"versions": 3', b'"versions": 3e0')):
            self.assertIn(old, raw)
            self.responses['validate'] = raw.replace(old, new)
            with self.subTest(field=old), self.assertRaises(ValueError):
                self.steps.validate(self.row)

    def test_validate_refuses_zero_with_exponent_over_400(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        expected['recipes']['retrieval']['abstention']['threshold'] = 0.0
        self.responses['validate'] = json.dumps(expected).encode().replace(b'"threshold": 0.0', b'"threshold": 0e400')
        self.steps.validate(self.row)
        for token in (b'0e401', b'0e999999999999999999', b'0e9999999999999999999'):
            self.responses['validate'] = json.dumps(expected).encode().replace(b'"threshold": 0.0', b'"threshold": ' + token)
            with self.subTest(token=token), self.assertRaises(ValueError):
                self.steps.validate(self.row)

    def test_validate_accepts_integer_and_decimal_float_equivalence(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        expected['recipes']['retrieval']['abstention']['threshold'] = 1.0
        self.responses['validate'] = json.dumps(expected).encode().replace(b'"threshold": 1.0', b'"threshold": 1')
        self.steps.validate(self.row)

    def test_validate_accepts_signed_zero_equivalence(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        expected['recipes']['retrieval']['abstention']['threshold'] = 0.0
        raw = json.dumps(expected).encode()
        for token in (b'-0', b'-0.0', b'0'):
            self.responses['validate'] = raw.replace(b'"threshold": 0.0', b'"threshold": ' + token)
            with self.subTest(token=token):
                self.steps.validate(self.row)

    def test_validate_refuses_decimal_exponent_outside_parser_range(self):
        expected = dict({key: self.m[key] for key in ('rel', 'schema_version', 'recipes', 'counts')}, kind='frameworks', steps=step_recipes())
        raw = json.dumps(expected).encode().replace(b'"k1": 1.2', b'"k1": 1e9999999999999999999999')
        self.responses['validate'] = raw
        with self.assertRaises(ValueError):
            self.steps.validate(self.row)

    def test_validate_refuses_law_names_before_any_session(self):
        with self.assertRaisesRegex(ValueError, 'invalid frameworks database name'):
            self.steps.validate(dict(self.row, database_name='corpus_vn_20990102'))
        self.assertEqual(self.calls, [])

    def test_validate_refuses_settings_before_reading_the_row(self):
        self.responses['effective'] = b'panic,panic,-1,all\n'
        with self.assertRaisesRegex(ValueError, '^frameworks log settings refused$'):
            self.steps.validate(self.row)
        self.assertEqual(self.names(), ['effective'])


class FrameworksSmokeTest(StepsFixture, unittest.TestCase):
    def test_smoke_checks_the_catalog_verifies_the_target_and_runs_no_prewarm(self):
        self.steps.smoke(self.row, 'server-image')
        self.assertEqual(self.names(), ['shared', 'schema', 'check', 'verify', 'release-check', 'verify'])
        self.assertIn("'relation corpus_reader SELECT'", self.sql('check'))
        args, kwargs = self.call('release-check')
        self.assertEqual(args, ['podman', 'run', '--name', args[3], '--label', 'trachuan.updater=' + args[3].removeprefix('trachuan-updater-smoke-'), '--network=host', '--read-only', '--cap-drop=ALL',
                                '--security-opt=no-new-privileges', '--env-file', str(self.paths.host / 'server.env'),
                                '--secret', 'server_corpus_database_url,type=env,target=SERVER_CORPUS_DATABASE_URL',
                                'server-image', 'release-check', '--kind', 'frameworks', '--database', self.name])
        self.assertIs(kwargs['safe'], SAFE)
        self.assertEqual(kwargs['timeout'], 150)

    def test_retained_database_passes_the_catalog_check_before_the_release_check(self):
        row = dict(self.row, mode='retained')
        self.steps.smoke(row, 'server-image')
        self.assertEqual(self.names(), ['shared', 'schema', 'check', 'verify', 'release-check', 'verify'])
        self.assert_activator(self.call('check')[0], self.name)
        self.assertIn('release_target', self.sql('check'))
        self.assertIn("('extension','vector',NULL)", self.sql('check'))
        self.calls.clear()
        self.responses['check'] = b'setting\n'
        with self.assertRaisesRegex(ValueError, '^frameworks database setting differs from image schema version$'):
            self.steps.smoke(row, 'server-image')
        self.assertNotIn('release-check', self.names())

    def test_smoke_requires_ok_status(self):
        for value in (
                b'{"status":"failed"}\n',
                b'{"status":"failed","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":2,"edge_kinds_present":3}\n',
                b'[]\n',
                b'{"status":"ok"}\n',
                b'{"status":"ok","search_hits":1,"read_items":1}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":2}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":2,"edge_kinds_present":3,"extra":1}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":0,"mapping_pair_checks":2,"edge_kinds_present":3}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":true,"mapping_pair_checks":2,"edge_kinds_present":3}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":-1,"edge_kinds_present":3}\n',
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":2,"edge_kinds_present":"3"}\n'):
            self.responses['release-check'] = value
            with self.subTest(value=value), self.assertRaisesRegex(ValueError, '^frameworks release-check did not report ok$'):
                self.steps.smoke(self.row, 'server-image')
        for value in (
                b'{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":2,"edge_kinds_present":3}\n',
                b'{"status":"ok","search_hits":0,"read_items":0,"mapping_handle_checks":1,"mapping_pair_checks":0,"edge_kinds_present":0}\n'):
            self.responses['release-check'] = value
            with self.subTest(value=value):
                self.steps.smoke(self.row, 'server-image')

    def test_dead_advisory_lock_refuses_smoke(self):
        self.db.holder.poll.return_value = 1
        with self.assertRaisesRegex(LockLost, 'activation advisory lock lost'):
            self.steps.smoke(self.row, 'server-image')
        self.assertEqual(self.calls, [])

    def test_release_check_database_names_are_checked_per_kind(self):
        with self.assertRaisesRegex(ValueError, 'invalid frameworks database name'):
            self.db.describe('server-image', 'corpus_vn_20990102')
        law = Database(self.db.host, rules(), LAW)
        with self.assertRaisesRegex(ValueError, 'invalid corpus database name'):
            law.describe('server-image', self.name)
        self.assertEqual(self.calls, [])


class FrameworksCauseTest(unittest.TestCase):
    def test_safe_release_check_line_grammar(self):
        expected_steps = (
            'configuration', 'create reader pool', 'connect reader', 'log settings', 'release row',
            'release identity or schema', 'create smoke key', 'open engine', 'engine release identity', 'text blocks',
            'edge source version', 'evidence dependencies', 'control law evidence',
            'search', 'search hits', 'read', 'read result',
            'mapping targets', 'mappings handle', 'mappings handle result',
            'mappings pair', 'mappings pair result', 'mappings absent handle', 'mappings absent pair',
        )
        self.assertEqual(STEPS, expected_steps)
        for line, cause in (('server: frameworks release-check search: SQLSTATE 42P01',
                             'frameworks release-check search: SQLSTATE 42P01'),
                            ('server: frameworks release-check evidence dependencies: SQLSTATE 42P01',
                             'frameworks release-check evidence dependencies: SQLSTATE 42P01'),
                            ('server: frameworks release-check open engine: Go type serve.failure',
                             'frameworks release-check open engine: Go type serve.failure'),
                            ('server: frameworks release-check text blocks: Go type serve.failure',
                             'frameworks release-check text blocks: Go type serve.failure'),
                            ('server: frameworks release-check log settings: Go type *errors.errorString',
                             'frameworks release-check log settings: Go type *errors.errorString')):
            self.assertEqual(SAFE.fullmatch(line)[1], cause)
        for line in ('server: frameworks release-check search: SQLSTATE 42P01 invented',
                     'server: frameworks release-check search: invented licensed text',
                     'server: frameworks release-check search: Go type invented text',
                     'frameworks release-check search: SQLSTATE 42P01',
                     'server: frameworks release-check invented step: SQLSTATE 42P01',
                     'server: frameworks release-check search results: SQLSTATE 42P01',
                     'server: invalid release-check arguments'):
            self.assertIsNone(SAFE.fullmatch(line))
        for step in expected_steps:
            line = 'server: frameworks release-check ' + step + ': Go type serve.failure'
            self.assertEqual(SAFE.fullmatch(line)[1], line[len('server: '):])

    def test_command_keeps_only_the_last_safe_stderr_line(self):
        script = ('import sys; sys.stderr.write("Error: invented licensed marker\\n"'
                  '"server: frameworks release-check read: SQLSTATE 57014\\n"); sys.exit(1)')
        with self.assertRaises(CommandError) as raised:
            command([sys.executable, '-I', '-c', script], safe=SAFE)
        self.assertEqual(raised.exception.safe, 'frameworks release-check read: SQLSTATE 57014')
        with self.assertRaises(CommandError) as raised:
            command([sys.executable, '-I', '-c', 'import sys; sys.stderr.write("invented marker\\n"); sys.exit(1)'],
                    safe=SAFE)
        self.assertIsNone(raised.exception.safe)
        with self.assertRaises(CommandError) as raised:
            command([sys.executable, '-I', '-c', script])
        self.assertIsNone(raised.exception.safe)
        for separator in ('\\r', '\\x1c', '\\x85', '\\u2028'):
            joined = ('import sys; sys.stderr.write("server: frameworks release-check read: SQLSTATE 57014' + separator +
                      'invented licensed marker\\n"); sys.exit(1)')
            with self.subTest(separator=separator), self.assertRaises(CommandError) as raised:
                command([sys.executable, '-I', '-c', joined], safe=SAFE)
            self.assertIsNone(raised.exception.safe)

    def test_frameworks_cause_is_program_exit_and_safe_line_only(self):
        error = CommandError('command failed', detail='podman run: exit 1',
                             safe='frameworks release-check search: SQLSTATE 42P01')
        self.assertEqual(FRAMEWORKS.cause(error), 'podman run: exit 1: frameworks release-check search: SQLSTATE 42P01')
        error = CommandError('command failed', detail='pg_restore: exit 1: pg_restore: error: invented licensed marker')
        self.assertEqual(FRAMEWORKS.cause(error), 'pg_restore: exit 1')
        self.assertIsNone(FRAMEWORKS.cause(CommandError('command failed')))
        self.assertIsNone(LAW.cause(CommandError('command failed')))

    def test_law_cause_keeps_only_program_and_exit(self):
        wrapper = ['podman', 'exec', 'trachuan-postgres']
        for program, stderr, cause in (
                (['pg_restore', '--no-password'], b'pg_restore: error: invented dump text', 'pg_restore: exit 1'),
                (['psql', '-XqAt'], b'ERROR: invented row text', 'psql: exit 1'),
                (['createdb', 'corpus_vn_20990101'], b'invented', 'createdb: exit 1'),
                (['oras', 'resolve', 'ghcr.io/x:1'], b'Error: not found', 'oras resolve: exit 1'),
                (['cosign', 'verify-blob', '/tmp/x.json'], b'Error: no match', 'cosign verify-blob: exit 1'),
                (['oras', 'resolve', 'ghcr.io/x:1'], b'password=invented', 'oras resolve: exit 1')):
            with self.subTest(program=program[0], stderr=stderr):
                detail = describe(wrapper + program, stderr, 1)
                self.assertEqual(LAW.cause(CommandError('command failed', detail=detail)), cause)


if __name__ == '__main__':
    unittest.main()
