from updater.test_user_support import fake_runner
import base64
import json
import os
import re
from pathlib import Path
import subprocess
import tempfile
import unittest

from updater import activation_test as fixture
from updater.deploy_io import CommandError


PROBES = ('/usr/local/bin/postgres-admin.sh', '/run/secrets/activator_db_password')
FEED = ['/usr/local/bin/postgres-admin.sh', 'bash', '-s', '--', '--no-auth-tables']


class ProvisionTest(fixture.ActivationFixture, unittest.TestCase):
    def test_frameworks_pointer_grant_is_guarded_and_excludes_delete(self):
        script = (Path(__file__).parents[1] / 'provision-activator.sh').read_text()
        self.assertIn("SELECT 'GRANT SELECT, INSERT, UPDATE ON public.frameworks_release TO activator'\n"
                      "WHERE pg_catalog.to_regclass('public.frameworks_release') IS NOT NULL \\gexec", script)
        self.assertNotIn("'retired_release','frameworks_release'", script)

    def provision_input(self, *args):
        script = (Path(__file__).parents[1] / 'provision-activator.sh').read_text()
        with tempfile.NamedTemporaryFile('w', suffix='.secret') as secret:
            secret.write('synthetic-password')
            secret.flush()
            script = script.replace('/run/secrets/activator_db_password', secret.name)
            script = script.replace('/run/secrets/auth_db_password', secret.name)
            script = script.replace('/usr/local/bin/postgres-admin.sh', 'postgres_admin')
            fake = ('postgres_admin() { printf "PGOPTIONS=%s\\n" "${PGOPTIONS-}"; cat; }\n'
                    'timeout() { printf "PGOPTIONS=%s\\n" "${PGOPTIONS-}"; printf "ARG=%s\\n" "$@"; cat; }\n')
            result = subprocess.run(['bash', '-s', '--', *args], input=fake + script, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout

    def branches(self, text):
        session = text[text.index('GRANT CONNECT ON DATABASE auth TO activator;'):]
        revoke, grant = session.split('\\if :no_auth_tables\n', 1)[1].split('\\else\n', 1)
        return revoke, grant.split('\\endif', 1)[0]

    def test_the_flag_selects_the_branch_psql_runs(self):
        self.assertIn('ARG=no_auth_tables=off', self.provision_input())
        self.assertIn('ARG=no_auth_tables=on', self.provision_input('--no-auth-tables'))

    def test_without_the_flag_the_branch_grants_as_before(self):
        _, grant = self.branches(self.provision_input())
        self.assertIn('GRANT USAGE ON SCHEMA public TO activator;', grant)
        self.assertIn('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO activator', grant)
        self.assertIn('GRANT USAGE, SELECT ON SEQUENCE public.release_journal_id_seq TO activator', grant)
        self.assertIn('GRANT SELECT, INSERT, UPDATE ON public.frameworks_release TO activator', grant)
        self.assertNotIn('REVOKE', grant)

    def test_the_flag_branch_revokes_table_sequence_and_schema_rights_and_keeps_connect(self):
        text = self.provision_input('--no-auth-tables')
        revoke, _ = self.branches(text)
        self.assertIn('GRANT CONNECT ON DATABASE auth TO activator;', text.split('\\if :no_auth_tables')[0])
        self.assertIn("'REVOKE ALL ON SCHEMA public FROM activator'", revoke)
        self.assertIn("'REVOKE USAGE ON SCHEMA public FROM PUBLIC'", revoke)
        self.assertIn("'REVOKE ALL ON public.%I FROM activator, PUBLIC'", revoke)
        self.assertIn("ARRAY['corpus_release','frameworks_release','release_journal','retired_release']", revoke)
        self.assertIn('REVOKE ALL ON SEQUENCE public.release_journal_id_seq FROM activator, PUBLIC', revoke)
        self.assertNotIn('GRANT', revoke)

    def test_the_role_statements_run_with_and_without_the_flag(self):
        for args in ((), ('--no-auth-tables',)):
            with self.subTest(args=args):
                self.assertIn('ALTER ROLE activator RESET ALL;', self.provision_input(*args))

    def test_an_unknown_argument_stops_before_any_session(self):
        script = (Path(__file__).parents[1] / 'provision-activator.sh').read_text()
        with tempfile.NamedTemporaryFile('w', suffix='.secret') as secret:
            secret.write('synthetic-password')
            secret.flush()
            script = script.replace('/run/secrets/activator_db_password', secret.name)
            script = script.replace('/run/secrets/auth_db_password', secret.name)
            script = script.replace('/usr/local/bin/postgres-admin.sh', 'postgres_admin')
            fake = 'postgres_admin() { cat; }\ntimeout() { echo called; cat; }\n'
            for args in (['--unknown'], ['--no-auth-tables', 'extra']):
                result = subprocess.run(['bash', '-s', '--', *args], input=fake + script, capture_output=True, text=True)
                with self.subTest(args=args):
                    self.assertEqual(result.returncode, 2)
                    self.assertNotIn('called', result.stdout)

    def test_the_new_updater_passes_the_flag_on_every_provisioner_call(self):
        self.calls.clear()
        self.assertTrue(self.host.provision_activator())
        self.assertEqual(self.calls[-1][0][-5:], FEED)

    def test_activator_settings_are_reset_except_in_frameworks_databases(self):
        text = self.provision_input()
        self.assertIn('ALTER ROLE activator RESET ALL;\n', text)
        self.assertIn("pg_catalog.format('ALTER ROLE activator IN DATABASE %I RESET ALL', d.datname)", text)
        self.assertIn('FROM pg_catalog.pg_db_role_setting s', text)
        self.assertIn("d.datname OPERATOR(pg_catalog.!~) '^frameworks_[0-9]{8}(_[0-9]{1,2})?$' \\gexec", text)
        self.assertLess(text.index('ALTER ROLE activator LOGIN'), text.index('ALTER ROLE activator RESET ALL;'))

    def test_provisioner_session_searches_only_the_catalog(self):
        self.assertEqual(self.provision_input().splitlines()[0].split(' -c ')[-1], 'search_path=pg_catalog')

    def test_provision_feeds_the_installed_script_over_stdin(self):
        self.calls.clear()
        self.paths.host.joinpath('provision-activator.sh').write_bytes(b'activated bundle script\n')
        self.assertTrue(self.host.provision_activator())
        args = [call for call, _ in self.calls]
        self.assertEqual(args[:2], [['podman', 'exec', 'trachuan-postgres', 'test', '-r', path] for path in PROBES])
        self.assertEqual(args[2], ['podman', 'exec', '-i', '--env', 'PGREQUIREAUTH=scram-sha-256',
                                   'trachuan-postgres', *FEED])
        self.assertEqual(self.calls[2][1], b'activated bundle script\n')

    def test_missing_installed_script_is_not_provisioned_and_opens_no_container_session(self):
        self.paths.host.joinpath('provision-activator.sh').unlink()
        self.calls.clear()
        self.assertFalse(self.host.provision_activator())
        self.assertEqual(self.calls, [])

    def test_images_skip_provisioning_when_either_container_path_is_unreadable(self):
        for missing in PROBES:
            self.calls.clear()
            @fake_runner
            def runner(args, **kwargs):
                self.runner(args, **kwargs)
                if args[-3:] == ['test', '-r', missing]:
                    raise CommandError('unreadable mount', returncode=1)
                if 'provision-auth-runtime' in args:
                    return fixture.RUNTIME_REPLIES[args[args.index('provision-auth-runtime') + 1]]
                return b'success\n' if 'show' in args else b''
            self.host.runner = runner
            with self.subTest(missing=missing):
                self.host.migrate()
                args = [call for call, _ in self.calls]
                self.assertFalse(any(call[-len(FEED):] == FEED for call in args))
                self.assertTrue(any('start' in call and 'trachuan-migrate.service' in call for call in args))
                self.assertEqual(sum(call[-3:-1] == ['test', '-r'] for call in args), 2)

    def test_probe_errors_other_than_unreadable_fail_provisioning(self):
        @fake_runner
        def runner(args, **kwargs):
            if 'test' in args:
                raise CommandError('container unavailable', returncode=125)
            return self.runner(args, **kwargs)
        self.host.runner = runner
        with self.assertRaises(CommandError):
            self.host.provision_activator()

    def test_interrupted_first_upgrade_recovers_previous_unit_without_mounts(self):
        self.paths.postgres_unit.write_bytes(b'changed\n')
        self.crash_step = 'migrate'
        with self.assertRaises(fixture.Crash):
            self.engine.activate(self.new)
        self.calls.clear()
        @fake_runner
        def runner(args, **kwargs):
            if args[-3:-1] == ['test', '-r']:
                self.calls.append((args, kwargs.get('input')))
                raise CommandError('old unit has no provisioning mount', returncode=1)
            if args[-len(FEED):] == FEED:
                raise CommandError('provision script absent', returncode=127)
            return self.runner(args, **kwargs)
        self.host.runner = runner
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertEqual(self.state.data['active'], self.old.hash)
        self.assertEqual(self.state.data['journal']['status'], 'rolled_back')
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.paths.postgres_unit.read_bytes(),
                         self.old.files['quadlet/trachuan-postgres.container'].replace(
                             b'@POSTGRES_IMAGE@', self.old.manifest['images']['postgres'].encode()))

    def test_images_provision_after_postgres_and_before_migrate(self):
        self.engine.activate(self.new)
        args = [call for call, _ in self.calls]
        provision = next(i for i, a in enumerate(args) if a[-len(FEED):] == FEED)
        migration = next(i for i, a in enumerate(args) if 'trachuan-migrate.service' in a and 'start' in a)
        self.assertLess(provision, migration)

    def test_postgres_mounts_secret_and_provision_script(self):
        root = Path(__file__).parents[1]
        unit = (root/'quadlet/trachuan-postgres.container').read_text()
        self.assertIn('Secret=activator_db_password,type=mount,uid=999,gid=999,mode=0400', unit)
        self.assertIn('provision-activator.sh:/usr/local/bin/provision-activator.sh:ro,z', unit)
        script = (root/'provision-activator.sh').read_text()
        self.assertIn('log_min_error_statement=panic', script)
        self.assertIn('NOSUPERUSER NOCREATEROLE NOREPLICATION NOBYPASSRLS', script)


HOST = Path(__file__).parents[1]
PORTAL_PASSWORD = 'synthetic-portal:/?#@ %'
FAKE_PSQL = r'''#!/usr/bin/env python3
import os, sys
args = sys.argv[1:]
log = os.environ['FAKE_LOG']
with open(log, 'a') as out:
    out.write('psql ' + ' '.join(args) + '\n')
def value(flag):
    return args[args.index(flag) + 1] if flag in args else ''
user, database, command = value('--username'), value('--dbname'), value('--command')
if user == 'auth_admin_portal':
    if database != 'auth':
        print('FATAL:  pg_hba.conf rejects connection for host', file=sys.stderr)
        sys.exit(2)
    if os.environ.get('PGPASSWORD') != os.environ['FAKE_PASSWORD'] or os.environ.get('PGREQUIREAUTH') != 'scram-sha-256':
        print('FATAL:  password authentication failed', file=sys.stderr)
        sys.exit(2)
    if command == 'SELECT 1':
        print(os.environ.get('FAKE_AUTH', '1'))
        sys.exit(0)
    print('ERROR:  ' + os.environ.get('FAKE_PROBE', 'permission denied for table'), file=sys.stderr)
    sys.exit(1)
if command == 'SHOW hba_file':
    print(os.environ.get('FAKE_SHOW') or os.environ['PGDATA'] + '/pg_hba.conf')
elif 'rolcanlogin' in command:
    print(os.environ['FAKE_LOGIN'])
elif 'WHERE error IS NOT NULL' in command:
    print('0')
elif 'ORDER BY rule_number' in command:
    print(os.environ['FAKE_RULES'])
elif command:
    with open(log, 'a') as out:
        out.write('command ' + command + '\n')
else:
    data = sys.stdin.read()
    with open(log, 'a') as out:
        out.write('sql password=' + str(os.environ.get('ADMIN_PORTAL_DB_PASSWORD') == os.environ['FAKE_PASSWORD'])
                  + ' exact=' + str(data.encode() == open(os.environ['FAKE_SQL'], 'rb').read()) + '\n')
    if os.environ.get('FAKE_SQL_FAIL'):
        sys.exit(3)
'''
FAKE_PG_CTL = '''#!/usr/bin/env bash
printf 'pg_ctl %s hba=%s\\n' "$*" "$(cmp -s "$PGDATA/pg_hba.conf" "$FAKE_HBA" && echo signed || echo old)" >>"$FAKE_LOG"
'''
RULES = '\n'.join(('local|auth|auth_admin_portal|||scram-sha-256',
                   'host|auth|auth_admin_portal|127.0.0.1|255.255.255.255|scram-sha-256',
                   'host|auth|auth_admin_portal|::1|ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff|scram-sha-256',
                   'local|all|auth_admin_portal|||reject',
                   'host|all|auth_admin_portal|all||reject'))


class PortalWrapperTest(unittest.TestCase):
    def run_wrapper(self, mode='allow', login='', hba=None, link=False, **env):
        with tempfile.TemporaryDirectory() as work:
            work = Path(work)
            for name, text in (('psql', FAKE_PSQL), ('pg_ctl', FAKE_PG_CTL)):
                (work / name).write_text(text)
                (work / name).chmod(0o755)
            data = work / 'data'
            data.mkdir()
            signed = (HOST / 'admin-portal-pg_hba.conf').read_bytes()
            (data / 'pg_hba.conf').write_bytes(signed if hba is None else hba)
            log = work / 'log'
            log.touch()
            staged = work / ('.admin-portal-hba.' + 'a' * 32)
            staged.write_bytes(signed)
            staged.chmod(0o600)
            stat = work / 'stat'
            stat.write_text('#!/usr/bin/env python3\nimport os, sys\ns = os.stat(sys.argv[-1])\n'
                            'print(f"{s.st_uid}:{s.st_mode & 0o777:o}")\n')
            stat.chmod(0o755)
            script = (HOST / 'provision-admin-portal.sh').read_text().replace(
                r'/var/run/postgresql/\.admin-portal-hba\.', re.escape(str(work)) + r'/\.admin-portal-hba\.')
            stdin = base64.b64encode(PORTAL_PASSWORD.encode()) + b'\n' + (HOST / 'provision-admin-portal.sql').read_bytes()
            if link:
                (work / 'real').write_bytes((data / 'pg_hba.conf').read_bytes())
                (data / 'pg_hba.conf').unlink()
                (data / 'pg_hba.conf').symlink_to(work / 'real')
            environment = dict(os.environ, PATH=str(work) + os.pathsep + os.environ['PATH'], PGDATA=str(data),
                               FAKE_LOG=str(log), FAKE_PASSWORD=PORTAL_PASSWORD, FAKE_LOGIN=login, FAKE_RULES=RULES,
                               FAKE_HBA=str(HOST / 'admin-portal-pg_hba.conf'),
                               FAKE_SQL=str(HOST / 'provision-admin-portal.sql'), PGREQUIREAUTH='scram-sha-256')
            environment.update(env)
            result = subprocess.run(['bash', '-c', script, 'provision-admin-portal', mode, str(staged)], input=stdin,
                                    env=environment, capture_output=True)
            self.assertFalse(staged.exists())
            installed = (data / 'pg_hba.conf').read_bytes() if not link else b''
            leftovers = sorted(path.name for path in data.iterdir())
            return result, log.read_text(), installed, leftovers

    def test_first_provisioning_orders_nologin_sql_hba_reload_denials_then_login(self):
        result, log, installed, leftovers = self.run_wrapper(login='', hba=b'host all all all scram-sha-256\n')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, b'provision-admin-portal: ok\n')
        self.assertEqual(installed, (HOST / 'admin-portal-pg_hba.conf').read_bytes())
        self.assertEqual(leftovers, ['pg_hba.conf'])
        lines = log.splitlines()
        sql = next(i for i, line in enumerate(lines) if line.startswith('sql '))
        reload = next(i for i, line in enumerate(lines) if line.startswith('pg_ctl '))
        denial = next(i for i, line in enumerate(lines) if '--username auth_admin_portal --dbname postgres' in line)
        login = lines.index('command ALTER ROLE auth_admin_portal LOGIN')
        auth = next(i for i, line in enumerate(lines) if '--dbname auth --command SELECT 1' in line)
        self.assertEqual(sorted((sql, reload, denial, login, auth)), [sql, reload, denial, login, auth])
        self.assertIn('login_off=on', lines[sql - 1])
        self.assertEqual(lines[sql], 'sql password=True exact=True')
        self.assertIn('reload -D', lines[reload])
        self.assertTrue(lines[reload].endswith('hba=signed'))
        self.assertTrue(any('--host /var/run/postgresql --port 5432 --username auth_admin_portal --dbname postgres' in line
                            for line in lines[reload:login]))
        self.assertTrue(any('--host 127.0.0.1 --port 5432 --username auth_admin_portal --dbname postgres' in line
                            for line in lines[login:]))
        for statement in ('CREATE TEMP TABLE', 'SELECT note FROM public.framework_entitlement ', 'public.account ',
                          'goose_db_version', 'nextval'):
            self.assertTrue(any(statement in line for line in lines[auth:]), statement)
        self.assertNotIn(PORTAL_PASSWORD, log)
        self.assertNotIn(base64.b64encode(PORTAL_PASSWORD.encode()).decode(), log)

    def test_check_mode_refuses_initial_or_changed_policy_before_mutation(self):
        for login, hba in (('', None), ('f', None), ('t', b'host all all all scram-sha-256\n')):
            with self.subTest(login=login, changed=hba is not None):
                result, log, installed, leftovers = self.run_wrapper('check', login=login, hba=hba)
                self.assertEqual(result.returncode, 75)
                self.assertFalse(any(line.startswith(('sql ', 'pg_ctl ')) for line in log.splitlines()))
                self.assertEqual(installed, hba or (HOST / 'admin-portal-pg_hba.conf').read_bytes())
                self.assertEqual(leftovers, ['pg_hba.conf'])

    def test_unchanged_proved_policy_checks_without_toggling_login(self):
        result, log, _, _ = self.run_wrapper('check', login='t')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('login_off=off', log)
        self.assertNotIn('NOLOGIN', log)
        self.assertNotIn('ALTER ROLE auth_admin_portal LOGIN', log)
        self.assertIn('pg_ctl reload', log)

    def test_failures_after_enabling_login_return_the_role_to_nologin(self):
        for env in (dict(FAKE_AUTH='0'), dict(FAKE_PROBE='relation does not exist')):
            with self.subTest(env=env):
                result, log, _, _ = self.run_wrapper(login='', **env)
                self.assertEqual(result.returncode, 1)
                self.assertTrue(log.rstrip().endswith('command ALTER ROLE auth_admin_portal NOLOGIN'))

    def test_failures_before_login_keep_the_role_nologin(self):
        for env in (dict(FAKE_RULES='local|all|all|||scram-sha-256'), dict(FAKE_SQL_FAIL='1')):
            with self.subTest(env=env):
                result, log, _, _ = self.run_wrapper(login='', **env)
                self.assertEqual(result.returncode, 1)
                self.assertNotIn('ALTER ROLE auth_admin_portal LOGIN', log)

    def test_symlinked_or_foreign_hba_file_is_refused(self):
        for options in (dict(link=True), dict(FAKE_SHOW='/etc/postgresql/pg_hba.conf')):
            with self.subTest(options=options):
                result, log, _, _ = self.run_wrapper(login='t', **options)
                self.assertEqual(result.returncode, 1)
                self.assertIn(b'unexpected hba_file', result.stderr)
                self.assertFalse(any(line.startswith(('sql ', 'pg_ctl ')) for line in log.splitlines()))

    def test_password_and_sql_are_logged_nowhere_and_sessions_disable_logging(self):
        script = (HOST / 'provision-admin-portal.sh').read_text()
        self.assertTrue(script.startswith('#!/usr/bin/env bash\nset +x\n'))
        for setting in ('log_statement=none', 'log_min_error_statement=panic', 'track_activities=off',
                        'password_encryption=scram-sha-256'):
            self.assertIn(setting, script)
        sql = (HOST / 'provision-admin-portal.sql').read_text()
        self.assertIn('\\getenv portal_password ADMIN_PORTAL_DB_PASSWORD', sql)
        self.assertIn("pg_catalog.format('ALTER ROLE auth_admin_portal PASSWORD %L', :'portal_password') \\gexec", sql)
        self.assertNotIn('GRANT SELECT ON', sql)
        self.assertLess(sql.index('GRANT CONNECT ON DATABASE auth TO auth_owner'), sql.index('REVOKE ALL ON DATABASE auth FROM PUBLIC'))
        self.assertLess(sql.index("CREATE ROLE auth_admin_portal NOLOGIN"), sql.index('\\if :login_off'))


class PortalProvisionHostTest(fixture.ActivationFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.paths.trusted_owner = os.getuid()
        self.paths.trusted_group = self.paths.root.stat().st_gid
        self.paths.libexec.mkdir(parents=True, exist_ok=True)
        self.paths.libexec.chmod(0o755)
        for name in ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf'):
            (self.paths.libexec / name).write_bytes((HOST / name).read_bytes())
            (self.paths.libexec / name).chmod(0o755 if name.endswith('.sh') else 0o644)
        self.portal_calls = []
        self.portal_output = b'provision-admin-portal: ok\n'
        self.portal_error = None
        self.host.runner = self.portal_runner

    @fake_runner
    def portal_runner(self, args, input=None, **kwargs):
        self.portal_calls.append((args, input))
        if args[:3] == ['podman', 'secret', 'inspect']:
            return json.dumps([{'SecretData': PORTAL_PASSWORD}]).encode()
        if 'provision-admin-portal' in args:
            if self.portal_error:
                raise self.portal_error
            return self.portal_output
        return b''

    def test_password_travels_only_in_stdin_with_signed_inputs(self):
        self.host.provision_admin_portal(True)
        stage_args, hba = next(call for call in self.portal_calls if 'stage' in call[0])
        args, data = next(call for call in self.portal_calls if 'provision-admin-portal' in call[0])
        stage = stage_args[-1]
        self.assertRegex(stage, r'^/var/run/postgresql/\.admin-portal-hba\.[0-9a-f]{32}$')
        self.assertIn('umask 077', stage_args[-3])
        self.assertIn('set -C', stage_args[-3])
        self.assertEqual(hba, (HOST / 'admin-portal-pg_hba.conf').read_bytes())
        self.assertEqual(args[:8], ['podman', 'exec', '-i', '--env', 'PGREQUIREAUTH=scram-sha-256', 'trachuan-postgres',
                                    '/usr/local/bin/postgres-admin.sh', 'bash'])
        self.assertEqual(args[8:], ['-c', (HOST / 'provision-admin-portal.sh').read_text(), 'provision-admin-portal', 'allow', stage])
        password, sql = data.split(b'\n', 1)
        self.assertEqual(base64.b64decode(password), PORTAL_PASSWORD.encode())
        self.assertEqual(sql, (HOST / 'provision-admin-portal.sql').read_bytes())
        self.assertEqual(self.portal_calls[-1], (['podman', 'exec', 'trachuan-postgres',
                                                   '/usr/local/bin/postgres-admin.sh', 'rm', '-f', '--', stage], None))
        for call_args, call_input in self.portal_calls:
            self.assertNotIn(PORTAL_PASSWORD, ' '.join(call_args))
            if call_args != args:
                self.assertNotEqual(call_input, data)
        self.portal_calls.clear()
        self.host.provision_admin_portal(False)
        check_args, _ = next(call for call in self.portal_calls if 'provision-admin-portal' in call[0])
        self.assertEqual(check_args[-2], 'check')

    def test_hold_refusal_and_unconfirmed_output_fail(self):
        self.portal_error = CommandError('failed', returncode=75)
        with self.assertRaises(CommandError) as raised:
            self.host.provision_admin_portal(False)
        self.assertEqual(raised.exception.code, 'OperatorHoldRequired')
        stage = next(args[-1] for args, _ in self.portal_calls if 'stage' in args)
        self.assertEqual(self.portal_calls[-1][0][-4:], ['rm', '-f', '--', stage])
        self.portal_calls.clear()
        self.portal_error = None
        self.portal_output = b''
        with self.assertRaises(ValueError):
            self.host.provision_admin_portal(True)
        stage = next(args[-1] for args, _ in self.portal_calls if 'stage' in args)
        self.assertEqual(self.portal_calls[-1][0][-4:], ['rm', '-f', '--', stage])

    def test_untrusted_or_missing_inputs_open_no_container_session(self):
        script = self.paths.libexec / 'provision-admin-portal.sh'
        for change in ('group-writable', 'symlink', 'missing', 'directory'):
            with self.subTest(change=change):
                script.unlink(missing_ok=True)
                script.write_bytes((HOST / 'provision-admin-portal.sh').read_bytes())
                script.chmod(0o755)
                self.paths.libexec.chmod(0o755)
                if change == 'group-writable':
                    script.chmod(0o775)
                elif change == 'symlink':
                    script.unlink()
                    script.symlink_to(HOST / 'provision-admin-portal.sh')
                elif change == 'missing':
                    script.unlink()
                else:
                    self.paths.libexec.chmod(0o775)
                self.portal_calls.clear()
                with self.assertRaises((OSError, ValueError)):
                    self.host.provision_admin_portal(True)
                self.assertEqual(self.portal_calls, [])
        self.paths.libexec.chmod(0o755)
