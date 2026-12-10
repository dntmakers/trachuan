import base64
import os
import re
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import unittest

from updater.activation_finish_sql_test import BINARIES, MIGRATIONS, up
from updater.admin_portal_provision_isolated_test import require_production_postgres

HOST = Path(__file__).resolve().parents[1]
SCRIPT = (HOST / 'provision-auth-runtime.sh').read_text()
ROLE_SQL = (HOST / 'provision-auth-runtime.sql').read_text()
GRANTS = (HOST / 'auth-runtime-grants.sql').read_text()
PORTAL_SQL = (HOST / 'provision-admin-portal.sql').read_text()
PORTAL_SCRIPT = (HOST / 'provision-admin-portal.sh').read_text()
HBA8 = (HOST / 'admin-portal-pg_hba.conf').read_text()
RUNTIME_BLOCK = ('local auth auth_runtime scram-sha-256\n'
                 'host auth auth_runtime 127.0.0.1/32 scram-sha-256\n'
                 'host auth auth_runtime ::1/128 scram-sha-256\n'
                 'local all auth_runtime reject\n'
                 'host all auth_runtime all reject\n')
HBA13 = ''.join(HBA8.splitlines(True)[:5]) + RUNTIME_BLOCK + ''.join(HBA8.splitlines(True)[5:])
ADMIN, OWNER, RUNTIME = 'synthetic-admin-password', 'synthetic-owner-password', 'synthetic-runtime-password'
ROLLOUT = (HOST.parents[1] / 'docs' / 'design' / 'database-roles-rollout.md').read_text()
BLOCKING = re.search(r"^blocking_errors=\$\(cat <<'SQL'\n([^\n]*)\nSQL\n\)$", SCRIPT, re.M)
UNAPPLIABLE = ['listen_addresses', 'max_connections', 'shared_buffers']


def line(password):
    return base64.b64encode(password.encode()) + b'\n'


class RuntimePostgres(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        require_production_postgres(BINARIES, os.environ.get('CI'))
        initdb, cls.pg_ctl, _, cls.psql = BINARIES
        cls.work = tempfile.mkdtemp(prefix='runtime-pg-', dir='/tmp')
        cls.addClassCleanup(shutil.rmtree, cls.work, True)
        cls.data = str(Path(cls.work) / 'data')
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            cls.port = str(sock.getsockname()[1])
        cls.bin = Path(cls.pg_ctl).parent
        cls.tools = Path(cls.work) / 'tools'
        cls.tools.mkdir()
        for name in ('stat', 'realpath', 'timeout', 'base64', 'mktemp', 'cmp', 'head', 'seq'):
            binary = shutil.which('g' + name) or shutil.which(name)
            (cls.tools / name).symlink_to(binary)
        pwfile = Path(cls.work) / 'pwfile'
        pwfile.write_text(ADMIN + '\n')
        subprocess.run([initdb, '-D', cls.data, '-A', 'scram-sha-256', '-U', 'postgres', '-E', 'UTF8', '--pwfile', str(pwfile)],
                       check=True, capture_output=True, env={'PATH': str(cls.bin) + ':/usr/bin:/bin', 'LC_ALL': 'C'})
        with (Path(cls.data) / 'postgresql.conf').open('a') as conf:
            conf.write("\nlisten_addresses = '*'\nmax_connections = 100\nshared_buffers = 128MB\nmax_locks_per_transaction = 65\n")
        cls.env = {'PATH': str(cls.tools) + os.pathsep + str(cls.bin) + ':/usr/bin:/bin', 'LC_ALL': 'C'}
        cls.preloaded = bool(list(Path(subprocess.run([str(cls.bin / 'pg_config'), '--pkglibdir'], capture_output=True, text=True, env=cls.env).stdout.strip() or '/nonexistent').glob('pg_stat_statements.*')))
        preload = ' -c shared_preload_libraries=pg_stat_statements' if cls.preloaded else ''
        subprocess.run([cls.pg_ctl, '-D', cls.data, '-o', f"-c listen_addresses=127.0.0.1 -c max_connections=50 -c shared_buffers=64MB{preload} -c unix_socket_directories={cls.work} -p {cls.port}",
                        '-w', 'start', '-l', str(Path(cls.work) / 'log')], check=True, capture_output=True, env=cls.env)
        cls.addClassCleanup(cls.stop)
        cls.initial_hba = (Path(cls.data) / 'pg_hba.conf').read_bytes()
        cls.script = SCRIPT.replace('/var/run/postgresql', cls.work).replace('--port 5432', '--port ' + cls.port)

    @classmethod
    def stop(cls):
        subprocess.run([cls.pg_ctl, '-D', cls.data, '-m', 'immediate', '-w', 'stop'], capture_output=True, env=cls.env)

    def setUp(self):
        hba = Path(self.data) / 'pg_hba.conf'
        hba.write_bytes(self.initial_hba)
        hba.chmod(0o600)
        self.reload()
        self.sql('postgres', "DROP DATABASE IF EXISTS auth; DROP ROLE IF EXISTS auth_runtime; DROP ROLE IF EXISTS activator; DROP ROLE IF EXISTS auth_admin_portal; DROP ROLE IF EXISTS bystander; DROP ROLE IF EXISTS corpus_reader; DROP ROLE IF EXISTS auth_owner;")
        self.sql('postgres', "CREATE ROLE auth_owner LOGIN PASSWORD '" + OWNER + "'; CREATE DATABASE auth OWNER auth_owner;")
        for path in sorted(MIGRATIONS.glob('*.sql')):
            self.sql('auth', 'SET ROLE auth_owner;\n' + up(path))
        self.sql('auth', 'SET ROLE auth_owner; CREATE TABLE public.goose_db_version (id serial PRIMARY KEY, version_id bigint NOT NULL, is_applied boolean NOT NULL, tstamp timestamp DEFAULT now())')

    def reload(self):
        subprocess.run([self.pg_ctl, 'reload', '-D', self.data], check=True, capture_output=True, env=self.env)

    def sql(self, database, text, user='postgres', password=ADMIN, check=True, options=''):
        env = dict(self.env, PGPASSWORD=password, PGOPTIONS='-c search_path=public,pg_catalog ' + options)
        result = subprocess.run([self.psql, '-XqAt', '-v', 'ON_ERROR_STOP=1', '-h', '127.0.0.1', '-p', self.port, '-U', user,
                                 '-d', database], input=text, text=True, capture_output=True, env=env)
        if check and result.returncode:
            raise AssertionError(result.stderr)
        return result

    def value(self, text, database='postgres'):
        return self.sql(database, text).stdout.strip()

    def provision(self, *args, stdin=b'', check=True):
        env = dict(self.env, PGDATA=self.data, PGPASSWORD=ADMIN)
        result = subprocess.run(['bash', '-c', self.script, 'provision-auth-runtime', *args], input=stdin,
                                capture_output=True, env=env)
        if check:
            self.assertEqual(result.returncode, 0, result.stderr.decode())
        return result

    def hba(self, text, mode='allow', check=True):
        return self.provision('hba', mode, stdin=text.encode(), check=check)

    def role(self, password=RUNTIME):
        return self.provision('role', stdin=line(password) + ROLE_SQL.encode())

    def grants(self, mode, check=True, drift=True):
        options = '-c statement_timeout=30s -c lock_timeout=5s -c trachuan.grants_mode=' + mode
        if drift:
            options += ' -c trachuan.grants_drift=off'
        if mode == 'check':
            options += ' -c default_transaction_read_only=on'
        return self.sql('auth', GRANTS, user='auth_owner', password=OWNER, check=check, options=options)

    def catalog_versions(self):
        return (self.value("SELECT coalesce(string_agg(oid || ':' || xmin::text, ',' ORDER BY oid), '') FROM pg_authid WHERE rolname = 'auth_runtime'"),
                self.value("SELECT string_agg(oid || ':' || xmin::text, ',' ORDER BY oid) FROM pg_class WHERE relnamespace = 'public'::regnamespace", 'auth'),
                self.value("SELECT xmin::text || datacl::text FROM pg_database WHERE datname = 'auth'"))

    def provisioned(self):
        self.hba(HBA13)
        self.role()
        self.assertEqual(self.grants('apply').stdout.strip(), 'applied')


class HbaTest(RuntimePostgres):
    def live(self):
        return (Path(self.data) / 'pg_hba.conf').read_text()

    def load_time(self):
        return self.value("SELECT pg_catalog.date_part('epoch', pg_catalog.pg_conf_load_time())")

    def runtime_route(self):
        self.sql('postgres', "DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'auth_runtime') THEN CREATE ROLE auth_runtime NOLOGIN; END IF; END $$")
        return self.sql('postgres', 'SELECT 1', user='auth_runtime', password='synthetic-wrong', check=False).stderr

    def patched(self, old, new, *arguments, stdin):
        return self.edited(((old, new),), *arguments, stdin=stdin)

    def edited(self, edits, *arguments, stdin):
        script = self.script
        for old, new in edits:
            self.assertIn(old, script)
            script = script.replace(old, new)
        env = dict(self.env, PGDATA=self.data, PGPASSWORD=ADMIN)
        return subprocess.run(['bash', '-c', script, 'provision-auth-runtime', *arguments], input=stdin.encode(),
                              capture_output=True, env=env)

    def blocking(self):
        return self.value(BLOCKING.group(1))

    def error_rows(self):
        return self.value("SELECT coalesce(string_agg(coalesce(name, '<none>') || ':' || error, ',' ORDER BY seqno), '') FROM pg_file_settings WHERE error IS NOT NULL")

    def identity(self):
        info = (Path(self.data) / 'pg_hba.conf').stat()
        return info.st_ino, info.st_mtime_ns, (Path(self.data) / 'pg_hba.conf').read_bytes()

    def test_the_script_reads_and_stamps_no_file_time(self):
        for word in ('touch', 'mtime', "stat -c '%.9Y'", "stat -c '%Y'"):
            self.assertNotIn(word, SCRIPT)

    def test_install_reloads_once_and_a_rerun_reloads_and_confirms_without_a_file_change(self):
        self.assertEqual(self.hba(HBA8).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertEqual(self.live(), HBA8)
        self.assertEqual(oct((Path(self.data) / 'pg_hba.conf').stat().st_mode & 0o777), '0o600')
        before, loaded = self.identity(), self.load_time()
        self.assertEqual(self.hba(HBA8, 'check').stdout, b'provision-auth-runtime: hba reloaded\n')
        self.assertEqual(self.identity(), before)
        self.assertNotEqual(self.load_time(), loaded)

    def test_a_crash_between_the_swap_and_the_reload_is_repaired_by_the_next_run(self):
        self.assertNotIn('pg_hba.conf rejects connection', self.runtime_route())
        loaded = self.load_time()
        crashed = self.patched("pg_ctl reload -D \"$pgdata\" >/dev/null || fail 'reload failed'", 'kill -KILL $$', 'hba', 'allow', stdin=HBA13)
        self.assertEqual(crashed.returncode, -9)
        self.assertEqual(self.live(), HBA13)
        self.assertEqual(self.load_time(), loaded)
        self.assertNotIn('pg_hba.conf rejects connection', self.runtime_route())
        swapped = self.identity()
        self.assertEqual(self.hba(HBA13, 'check').stdout, b'provision-auth-runtime: hba reloaded\n')
        self.assertIn('pg_hba.conf rejects connection', self.runtime_route())
        self.assertEqual(self.identity(), swapped)
        settled = self.load_time()
        self.assertNotEqual(settled, loaded)
        self.assertEqual(self.hba(HBA13, 'check').stdout, b'provision-auth-runtime: hba reloaded\n')
        self.assertEqual(self.identity(), swapped)
        self.assertNotEqual(self.load_time(), settled)

    def test_an_old_file_time_cannot_hide_an_unloaded_file(self):
        crashed = self.patched("pg_ctl reload -D \"$pgdata\" >/dev/null || fail 'reload failed'", 'kill -KILL $$', 'hba', 'allow', stdin=HBA13)
        self.assertEqual(crashed.returncode, -9)
        os.utime(Path(self.data) / 'pg_hba.conf', (1, 1))
        self.assertNotIn('pg_hba.conf rejects connection', self.runtime_route())
        self.assertEqual(self.hba(HBA13, 'check').stdout, b'provision-auth-runtime: hba reloaded\n')
        self.assertIn('pg_hba.conf rejects connection', self.runtime_route())

    def test_the_reload_is_confirmed_by_a_load_after_the_steps_own_request(self):
        run = self.patched("pg_ctl reload -D \"$pgdata\" >/dev/null || fail 'reload failed'", 'true', 'hba', 'check', stdin=HBA8)
        self.assertEqual(run.returncode, 1)
        self.assertIn(b'reload not confirmed', run.stderr)

    def configured(self, text):
        return self.configured_text((Path(self.data) / 'postgresql.conf').read_text() + '\n' + text + '\n')

    def configured_text(self, text):
        conf = Path(self.data) / 'postgresql.conf'
        kept = conf.read_bytes()
        conf.write_bytes(text.encode())
        def restore():
            conf.write_bytes(kept)
            before = self.value('SELECT pg_catalog.clock_timestamp()')
            self.reload()
            for _ in range(100):
                if self.value(f"SELECT coalesce(pg_catalog.pg_conf_load_time() > '{before}'::timestamptz, false)") == 't':
                    break
        self.addCleanup(restore)
        return restore

    def test_the_host_shape_has_exactly_the_three_settings_that_cannot_be_applied_and_no_blocking_error(self):
        self.assertEqual(self.error_rows(), ','.join(name + ':setting could not be applied' for name in UNAPPLIABLE))
        self.assertEqual(self.value("SELECT count(*) FROM pg_file_settings WHERE error IS NOT NULL AND NOT applied"), '3')
        self.assertEqual(self.blocking(), '0')

    def test_the_reload_is_confirmed_on_the_host_shape(self):
        loaded = self.load_time()
        self.assertEqual(self.hba(HBA13).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertNotEqual(self.load_time(), loaded)
        self.assertIn('pg_hba.conf rejects connection', self.runtime_route())
        self.assertEqual(self.error_rows(), ','.join(name + ':setting could not be applied' for name in UNAPPLIABLE))

    def test_a_preloaded_library_prefix_with_an_invalid_name_does_not_stop_the_confirmation(self):
        if not self.preloaded:
            self.skipTest('pg_stat_statements is not installed')
        self.configured('pg_stat_statements.bogus = 1')
        self.assertIn('pg_stat_statements.bogus:setting could not be applied', self.error_rows())
        self.assertEqual(self.blocking(), '0')
        loaded = self.load_time()
        self.assertEqual(self.hba(HBA13).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertNotEqual(self.load_time(), loaded)
        self.assertIn('pg_hba.conf rejects connection', self.runtime_route())

    def test_a_removed_postmaster_setting_does_not_stop_the_confirmation(self):
        conf = Path(self.data) / 'postgresql.conf'
        self.configured_text(conf.read_text().replace('max_locks_per_transaction = 65\n', ''))
        removed = 'parameter "max_locks_per_transaction" cannot be changed without restarting the server'
        self.assertIn('<none>:' + removed, self.error_rows())
        self.assertEqual(self.blocking(), '0')
        loaded = self.load_time()
        self.assertEqual(self.hba(HBA13).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertNotEqual(self.load_time(), loaded)
        self.assertIn('pg_hba.conf rejects connection', self.runtime_route())
        self.assertIn('<none>:' + removed, self.error_rows())

    def test_settings_that_cannot_be_applied_never_read_as_a_configuration_file_error(self):
        run = self.edited((("pg_ctl reload -D \"$pgdata\" >/dev/null || fail 'reload failed'", 'true'),
                           ('reload_attempts=100', 'reload_attempts=3')), 'hba', 'check', stdin=HBA8)
        self.assertEqual(self.blocking(), '0')
        self.assertEqual(run.returncode, 1)
        self.assertEqual(run.stderr, b'provision-auth-runtime: reload not confirmed\n')

    def test_a_bad_value_for_a_reloadable_setting_does_not_stop_the_confirmation(self):
        self.configured("log_min_messages = 'bogus'")
        self.assertEqual(self.blocking(), '0')
        loaded = self.load_time()
        self.assertEqual(self.hba(HBA13).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertNotEqual(self.load_time(), loaded)
        self.assertIn('pg_hba.conf rejects connection', self.runtime_route())

    def test_each_blocking_class_is_named_while_the_server_still_loads_the_hba_rules(self):
        self.assertNotIn('pg_hba.conf rejects connection', self.runtime_route())
        for text in ('this is not a setting', 'no_such_param = 1', "include 'missing.conf'", 'My-Ext.bad.name.x = 1'):
            with self.subTest(text=text):
                self.setUp()
                restore = self.configured(text)
                self.assertEqual(self.blocking(), '1')
                loaded = self.load_time()
                for mode in ('check', 'check'):
                    run = self.hba(HBA13, mode, check=False)
                    self.assertEqual(run.returncode, 76)
                    self.assertEqual(run.stderr, b'provision-auth-runtime: configuration file error\n')
                    self.assertEqual(run.stdout, b'')
                    for word in (b'missing', b'no_such', b'bad.name', b'not a setting'):
                        self.assertNotIn(word, run.stderr)
                self.assertEqual(self.load_time(), loaded)
                self.assertIn('pg_hba.conf rejects connection', self.runtime_route())
                restore()

    def test_the_pre_tag_query_in_the_rollout_note_is_the_scripts_diagnosis_query(self):
        self.assertIsNotNone(BLOCKING)
        self.assertEqual(ROLLOUT.count(BLOCKING.group(1)), 1)

    def test_equal_bytes_whose_rules_do_not_match_the_signed_file_fail_closed(self):
        self.hba(HBA8)
        run = self.patched('[[ $rules == "$1" ]]', "[[ $rules == 'different' ]]", 'hba', 'check', stdin=HBA8)
        self.assertEqual(run.returncode, 1)
        self.assertIn(b'unexpected HBA rules', run.stderr)

    def test_thirteen_line_file_verifies_and_the_eight_line_file_replaces_it(self):
        self.assertEqual(self.hba(HBA13).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertEqual(self.hba(HBA8).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertEqual(self.live(), HBA8)

    def test_a_changed_portal_block_needs_the_operator_hold_while_the_portal_can_log_in(self):
        self.hba(HBA8)
        self.sql('postgres', "CREATE ROLE auth_admin_portal LOGIN PASSWORD 'synthetic-portal'")
        changed = HBA8.replace('local auth auth_admin_portal scram-sha-256', 'local auth auth_admin_portal reject', 1)
        refused = self.hba(changed, 'check', check=False)
        self.assertEqual(refused.returncode, 75)
        self.assertEqual(self.live(), HBA8)
        self.assertEqual(self.hba(changed, 'allow').stdout, b'provision-auth-runtime: hba installed\n')
        self.assertEqual(self.live(), changed)

    def test_a_changed_portal_block_is_free_while_the_portal_is_absent_or_nologin(self):
        changed = HBA8.replace('local auth auth_admin_portal scram-sha-256', 'local auth auth_admin_portal reject', 1)
        self.assertEqual(self.hba(changed, 'check').stdout, b'provision-auth-runtime: hba installed\n')
        self.sql('postgres', 'CREATE ROLE auth_admin_portal NOLOGIN')
        self.assertEqual(self.hba(HBA8, 'check').stdout, b'provision-auth-runtime: hba installed\n')

    def test_an_unchanged_portal_block_installs_without_the_hold_while_the_portal_logs_in(self):
        self.hba(HBA8)
        self.sql('postgres', "CREATE ROLE auth_admin_portal LOGIN PASSWORD 'synthetic-portal'")
        self.assertEqual(self.hba(HBA13, 'check').stdout, b'provision-auth-runtime: hba installed\n')

    def test_unsupported_oversized_or_unterminated_input_installs_nothing(self):
        before = self.live()
        for text in (HBA8 + 'host all all 10.0.0.0/8 trust\n', HBA8 + 'local all all scram-sha-256 extra\n',
                     HBA8 + '# comment\n', '', 'x' * 5000, HBA8.rstrip('\n') + '\nhost all all 0.0.0.0/0'):
            with self.subTest(size=len(text)):
                self.assertNotEqual(self.hba(text, check=False).returncode, 0)
                self.assertEqual(self.live(), before)


class FirstReloadTest(RuntimePostgres):
    def setUp(self):
        pass

    def test_pending_restart_is_empty_until_the_first_reload_and_names_the_three_settings_after_the_step(self):
        pending = "SELECT coalesce(string_agg(name, ',' ORDER BY name), '') FROM pg_settings WHERE pending_restart"
        self.assertEqual(self.value(pending), '')
        self.assertEqual(self.hba(HBA8).stdout, b'provision-auth-runtime: hba installed\n')
        self.assertEqual(self.value(pending), ','.join(UNAPPLIABLE))


class SharedHbaTest(RuntimePostgres):
    PORTAL = 'synthetic-portal-password'

    def portal_script(self):
        text = PORTAL_SCRIPT.replace(r'/var/run/postgresql/\.admin-portal-hba\.', re.escape(self.work) + r'/\.admin-portal-hba\.')
        return text.replace('/var/run/postgresql', self.work).replace('--port 5432', '--port ' + self.port)

    def portal(self, mode):
        staged = Path(self.work) / ('.admin-portal-hba.' + 'a' * 32)
        staged.write_text(HBA8)
        staged.chmod(0o600)
        env = dict(self.env, PGDATA=self.data, PGPASSWORD=ADMIN)
        return subprocess.run(['bash', '-c', self.portal_script(), 'provision-admin-portal', mode, str(staged)],
                              input=line(self.PORTAL) + PORTAL_SQL.encode(), capture_output=True, env=env)

    def identity(self):
        info = (Path(self.data) / 'pg_hba.conf').stat()
        return info.st_ino, info.st_mtime_ns, (Path(self.data) / 'pg_hba.conf').read_bytes()

    def load_time(self):
        return self.value("SELECT pg_catalog.date_part('epoch', pg_catalog.pg_conf_load_time())")

    def test_the_portal_after_the_runtime_step_finds_equal_bytes_and_reinstalls_nothing(self):
        self.hba(HBA8)
        before = self.identity()
        run = self.portal('allow')
        self.assertEqual((run.returncode, run.stdout), (0, b'provision-admin-portal: ok\n'), run.stderr)
        self.assertEqual(self.identity(), before)
        again = self.portal('check')
        self.assertEqual((again.returncode, again.stdout), (0, b'provision-admin-portal: ok\n'), again.stderr)
        self.assertEqual(self.identity(), before)

    def test_the_runtime_step_after_the_portal_finds_equal_bytes_and_reloads_without_a_file_change(self):
        run = self.portal('allow')
        self.assertEqual(run.returncode, 0, run.stderr)
        before, loaded = self.identity(), self.load_time()
        self.assertEqual(before[2], HBA8.encode())
        self.assertEqual(self.hba(HBA8, 'check').stdout, b'provision-auth-runtime: hba reloaded\n')
        self.assertEqual(self.identity(), before)
        self.assertNotEqual(self.load_time(), loaded)

    def test_a_host_without_the_portal_installs_the_file_without_the_hold(self):
        self.assertEqual(self.value("SELECT count(*) FROM pg_roles WHERE rolname = 'auth_admin_portal'"), '0')
        self.assertEqual(self.hba(HBA13, 'check').stdout, b'provision-auth-runtime: hba installed\n')


class RoleTest(RuntimePostgres):
    def test_creates_a_nologin_scram_role_and_a_rerun_writes_nothing(self):
        self.assertEqual(self.role().stdout, b'provision-auth-runtime: role ok\n')
        row = self.value("SELECT rolcanlogin::text || rolsuper::text || rolcreatedb::text || rolcreaterole::text || rolreplication::text || rolbypassrls::text FROM pg_roles WHERE rolname = 'auth_runtime'")
        self.assertEqual(row, 'falsefalsefalsefalsefalsefalse')
        self.assertTrue(self.value("SELECT rolpassword LIKE 'SCRAM-SHA-256$%' FROM pg_authid WHERE rolname = 'auth_runtime'") == 't')
        before = self.catalog_versions()
        self.assertEqual(self.role('synthetic-other-password').stdout, b'provision-auth-runtime: role ok\n')
        self.assertEqual(self.catalog_versions(), before)

    def test_an_existing_role_keeps_its_password_and_login(self):
        self.role()
        self.sql('postgres', 'ALTER ROLE auth_runtime LOGIN')
        verifier = self.value("SELECT rolpassword FROM pg_authid WHERE rolname = 'auth_runtime'")
        self.role('synthetic-other-password')
        self.assertEqual(self.value("SELECT rolpassword FROM pg_authid WHERE rolname = 'auth_runtime'"), verifier)
        self.assertEqual(self.value("SELECT rolcanlogin::text FROM pg_roles WHERE rolname = 'auth_runtime'"), 'true')

    def test_attributes_and_settings_are_enforced(self):
        self.role()
        self.sql('postgres', "ALTER ROLE auth_runtime CREATEDB BYPASSRLS; ALTER ROLE auth_runtime SET work_mem = '1GB'; ALTER ROLE auth_runtime IN DATABASE auth SET work_mem = '1GB'")
        self.role()
        self.assertEqual(self.value("SELECT rolcreatedb::text || rolbypassrls::text FROM pg_roles WHERE rolname = 'auth_runtime'"), 'falsefalse')
        self.assertEqual(self.value("SELECT count(*) FROM pg_db_role_setting WHERE setrole = 'auth_runtime'::regrole"), '0')

    def test_ownership_membership_and_parameter_grants_are_refused(self):
        for setup, cleanup in (("CREATE TABLE public.runtime_owned (id int); ALTER TABLE public.runtime_owned OWNER TO auth_runtime", None),
                               ("GRANT pg_read_all_data TO auth_runtime", None),
                               ("GRANT SET ON PARAMETER log_statement TO auth_runtime", None)):
            with self.subTest(setup=setup):
                self.setUp()
                self.role()
                self.sql('auth' if 'TABLE' in setup else 'postgres', setup)
                result = self.provision('role', stdin=line(RUNTIME) + ROLE_SQL.encode(), check=False)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(b'provisioning failed', result.stderr)

    def test_output_never_carries_the_password(self):
        result = self.provision('role', stdin=line('synthetic-leak-check') + ROLE_SQL.encode())
        self.assertNotIn(b'synthetic-leak-check', result.stdout + result.stderr)
        bad = self.provision('role', stdin=b'not base64!\n' + ROLE_SQL.encode(), check=False)
        self.assertNotEqual(bad.returncode, 0)

    def test_disable_sets_nologin_only_when_the_role_can_log_in(self):
        self.assertEqual(self.provision('disable').stdout, b'provision-auth-runtime: disable ok\n')
        self.assertEqual(self.value("SELECT count(*) FROM pg_roles WHERE rolname = 'auth_runtime'"), '0')
        self.role()
        before = self.catalog_versions()
        self.provision('disable')
        self.assertEqual(self.catalog_versions(), before)
        self.sql('postgres', 'ALTER ROLE auth_runtime LOGIN')
        self.provision('disable')
        self.assertEqual(self.value("SELECT rolcanlogin::text FROM pg_roles WHERE rolname = 'auth_runtime'"), 'false')


class GrantsTest(RuntimePostgres):
    def test_check_reports_drift_and_apply_converges(self):
        self.role()
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')
        self.assertEqual(self.grants('apply').stdout.strip(), 'applied')
        self.assertEqual(self.grants('check').stdout.strip(), 'current')

    def test_a_passing_check_writes_nothing(self):
        self.role()
        self.grants('apply')
        before = self.catalog_versions()
        for _ in range(2):
            self.assertEqual(self.grants('check').stdout.strip(), 'current')
        self.assertEqual(self.catalog_versions(), before)

    def test_a_failing_check_writes_nothing(self):
        self.role()
        before = self.catalog_versions()
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')
        self.assertEqual(self.catalog_versions(), before)

    def test_check_mode_refuses_every_write(self):
        self.role()
        result = self.sql('auth', 'CREATE TABLE public.probe (id int)', user='auth_owner', password=OWNER, check=False,
                          options='-c default_transaction_read_only=on')
        self.assertNotEqual(result.returncode, 0)

    def test_drift_from_public_grants_is_found_and_repaired(self):
        self.role()
        self.grants('apply')
        for statement in ('GRANT EXECUTE ON FUNCTION public.account_email(text) TO PUBLIC',
                          'GRANT USAGE ON SCHEMA public TO PUBLIC',
                          'GRANT SELECT ON public.account TO PUBLIC',
                          'GRANT USAGE ON SEQUENCE public.mail_outbox_id_seq TO PUBLIC',
                          'GRANT TEMPORARY ON DATABASE auth TO PUBLIC',
                          'GRANT CREATE ON SCHEMA public TO PUBLIC',
                          'ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner GRANT EXECUTE ON ROUTINES TO PUBLIC'):
            with self.subTest(statement=statement):
                self.sql('auth', statement, user='auth_owner', password=OWNER)
                self.assertEqual(self.grants('check').stdout.strip(), 'drift')
                self.assertEqual(self.grants('apply').stdout.strip(), 'applied')
                self.assertEqual(self.grants('check').stdout.strip(), 'current')

    def test_a_missing_owner_routine_default_row_is_drift(self):
        self.role()
        self.grants('apply')
        self.sql('auth', 'ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner GRANT EXECUTE ON ROUTINES TO PUBLIC', user='auth_owner', password=OWNER)
        self.assertEqual(self.value("SELECT count(*) FROM pg_default_acl WHERE defaclobjtype = 'f'", 'auth'), '0')
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')
        self.assertEqual(self.grants('apply').stdout.strip(), 'applied')
        self.assertEqual(self.grants('check').stdout.strip(), 'current')

    def test_an_owner_routine_row_without_the_owner_privilege_is_refused(self):
        self.role()
        self.grants('apply')
        self.sql('auth', 'ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner REVOKE EXECUTE ON ROUTINES FROM auth_owner', user='auth_owner', password=OWNER)
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')
        failed = self.grants('apply', check=False)
        self.assertNotEqual(failed.returncode, 0)
        self.assertIn('unsafe object privileges', failed.stderr)

    def test_planted_default_privileges_are_refused_and_rolled_back(self):
        self.role()
        self.grants('apply')
        self.sql('postgres', 'CREATE ROLE activator')
        self.sql('auth', 'ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner GRANT SELECT ON TABLES TO activator', user='auth_owner', password=OWNER)
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')
        failed = self.grants('apply', check=False)
        self.assertNotEqual(failed.returncode, 0)
        self.assertIn('unsafe object privileges', failed.stderr)
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')

    def test_surprises_refuse_in_both_modes(self):
        self.role()
        cases = ((self.sql, 'auth', 'CREATE SCHEMA planted', 'unexpected auth schema'),
                 (self.sql, 'postgres', 'ALTER ROLE auth_runtime CREATEDB', 'unsafe privileges'),
                 (self.sql, 'auth', 'CREATE TABLE public.planted (id int); ALTER TABLE public.planted OWNER TO auth_runtime', 'unexpected auth ownership'),
                 (self.sql, 'postgres', 'GRANT pg_read_all_data TO auth_runtime', 'unsafe privileges'))
        for run, database, statement, message in cases:
            with self.subTest(statement=statement):
                self.setUp()
                self.role()
                run(database, statement)
                for mode in ('check', 'apply'):
                    failed = self.grants(mode, check=False)
                    self.assertNotEqual(failed.returncode, 0)
                    self.assertIn(message, failed.stderr)

    def test_a_foreign_owner_of_an_application_object_is_refused(self):
        self.role()
        self.sql('postgres', 'CREATE ROLE activator')
        self.sql('auth', 'ALTER TABLE public.account OWNER TO activator')
        for mode in ('check', 'apply'):
            failed = self.grants(mode, check=False)
            self.assertNotEqual(failed.returncode, 0)
            self.assertIn('unexpected auth ownership', failed.stderr)

    HOSTILE = ("ALTER ROLE auth_owner SET {name} = '{value}'", "ALTER DATABASE auth SET {name} = '{value}'",
               "ALTER ROLE auth_owner IN DATABASE auth SET {name} = '{value}'")

    def preset(self, name, value):
        for template in self.HOSTILE:
            self.sql('postgres', template.format(name=name, value=value))

    def test_a_preset_drift_answer_cannot_force_drift(self):
        self.role()
        self.grants('apply')
        for with_option in (True, False):
            with self.subTest(option=with_option):
                self.preset('trachuan.grants_drift', 'on')
                self.assertEqual(self.grants('check', drift=with_option).stdout.strip(), 'current')
                self.assertEqual(self.grants('apply', drift=with_option).stdout.strip(), 'applied')

    def test_a_preset_mode_cannot_flip_the_explicit_one(self):
        self.role()
        before = self.catalog_versions()
        self.preset('trachuan.grants_mode', 'apply')
        self.assertEqual(self.grants('check').stdout.strip(), 'drift')
        self.assertEqual(self.catalog_versions(), before)
        self.preset('trachuan.grants_mode', 'check')
        self.assertEqual(self.grants('apply').stdout.strip(), 'applied')
        self.assertEqual(self.grants('check').stdout.strip(), 'current')

    def test_an_unknown_mode_is_refused_in_every_form(self):
        self.role()
        before = self.catalog_versions()
        for mode in ('bogus', 'CHECK', 'check;', 'on'):
            with self.subTest(mode=mode):
                failed = self.grants(mode, check=False)
                self.assertNotEqual(failed.returncode, 0)
                self.assertIn('unknown grants mode', failed.stderr)
        self.assertEqual(self.catalog_versions(), before)

    def test_a_preset_unknown_mode_is_refused_when_nothing_overrides_it(self):
        self.role()
        self.preset('trachuan.grants_mode', 'bogus')
        failed = self.sql('auth', GRANTS, user='auth_owner', password=OWNER, check=False)
        self.assertIn('unknown grants mode', failed.stderr)

    def test_the_owner_and_other_roles_keep_working_after_apply(self):
        self.role()
        self.grants('apply')
        self.sql('auth', "INSERT INTO public.corpus_release (country, active_db, activated_at, activated_by) VALUES ('vn', 'corpus_vn_20990101', now(), 'test') ON CONFLICT DO NOTHING; SELECT count(*) FROM public.release_journal", user='auth_owner', password=OWNER)
        self.sql('postgres', "CREATE ROLE activator LOGIN PASSWORD 'synthetic-activator'; GRANT CONNECT ON DATABASE auth TO activator")
        self.sql('auth', "GRANT USAGE ON SCHEMA public TO activator; GRANT SELECT, INSERT, UPDATE, DELETE ON public.corpus_release, public.release_journal, public.retired_release TO activator; GRANT USAGE, SELECT ON SEQUENCE public.release_journal_id_seq TO activator", user='auth_owner', password=OWNER)
        self.assertEqual(self.sql('auth', 'SELECT count(*) FROM public.corpus_release; SELECT pg_try_advisory_lock(7)', user='activator', password='synthetic-activator').stdout.split(), ['1', 't'])
        self.assertEqual(self.grants('check').stdout.strip(), 'current')


class SchemaUsageTest(RuntimePostgres):
    PORTAL = 'synthetic-portal-password'
    ACTIVATOR = 'synthetic-activator-password'

    def provision_portal(self):
        env = dict(self.env, PGPASSWORD=ADMIN, ADMIN_PORTAL_DB_PASSWORD=self.PORTAL, PGOPTIONS='-c search_path=pg_catalog')
        result = subprocess.run([self.psql, '-XqAt', '-v', 'ON_ERROR_STOP=1', '-v', 'login_off=on', '-v', 'check_policy=off',
                                 '-h', '127.0.0.1', '-p', self.port, '-U', 'postgres', '-d', 'auth'], input=PORTAL_SQL, text=True,
                                capture_output=True, env=env)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.sql('postgres', 'ALTER ROLE auth_admin_portal LOGIN')

    def provision_activator(self):
        self.sql('postgres', "CREATE ROLE activator LOGIN PASSWORD '" + self.ACTIVATOR + "'; GRANT CONNECT ON DATABASE auth TO activator")
        self.sql('auth', "REVOKE ALL ON SCHEMA public FROM activator; REVOKE USAGE ON SCHEMA public FROM PUBLIC", user='auth_owner', password=OWNER)

    def exercise(self):
        owner = self.sql('auth', "SELECT count(*) FROM public.account; CREATE TABLE public.owner_probe (id int); DROP TABLE public.owner_probe",
                         user='auth_owner', password=OWNER).stdout.split()
        portal = self.sql('auth', "SELECT count(*) FROM (SELECT email, scope FROM public.framework_entitlement LIMIT 0) t; SELECT public.account_email('a@example.test')",
                          user='auth_admin_portal', password=self.PORTAL).stdout.split()
        lock = self.sql('auth', 'SELECT pg_try_advisory_lock(7), count(*) FROM pg_catalog.pg_database', user='activator',
                        password=self.ACTIVATOR, options='-c search_path=pg_catalog').stdout.strip().split('|')[0]
        return owner, portal, lock

    def test_each_production_login_keeps_its_work_after_apply_in_either_order(self):
        self.provision_activator()
        self.role()
        for portal_first in (True, False):
            with self.subTest(portal_first=portal_first):
                self.setUp()
                self.provision_activator()
                self.role()
                if portal_first:
                    self.provision_portal()
                self.grants('apply')
                if not portal_first:
                    self.provision_portal()
                owner, portal, lock = self.exercise()
                self.assertEqual(owner, ['0'])
                self.assertEqual(portal, ['0', 'a@example.test'])
                self.assertEqual(lock, 't')
                self.assertEqual(self.grants('check').stdout.strip(), 'current')

    def test_no_production_login_depends_on_the_public_schema_grant(self):
        self.provision_activator()
        self.provision_portal()
        self.role()
        self.assertEqual(self.value("SELECT has_schema_privilege('activator', 'public', 'USAGE')::text", 'auth'), 'false')
        for role in ('auth_owner', 'auth_admin_portal'):
            self.assertEqual(self.value("SELECT has_schema_privilege('%s', 'public', 'USAGE')::text" % role, 'auth'), 'true')
        before = self.exercise()
        self.grants('apply')
        self.assertEqual(self.exercise(), before)
        self.assertEqual(self.value("SELECT has_schema_privilege('auth_runtime', 'public', 'USAGE')::text", 'auth'), 'true')

    def test_a_role_with_only_the_public_grant_loses_the_schema_after_apply(self):
        self.role()
        self.sql('postgres', "CREATE ROLE bystander LOGIN PASSWORD 'synthetic-bystander'; GRANT CONNECT ON DATABASE auth TO bystander")
        self.assertEqual(self.value("SELECT has_schema_privilege('bystander', 'public', 'USAGE')::text", 'auth'), 'true')
        self.grants('apply')
        self.assertEqual(self.value("SELECT has_schema_privilege('bystander', 'public', 'USAGE')::text", 'auth'), 'false')

    def test_the_corpus_reader_cannot_connect_to_auth_before_or_after_apply(self):
        self.sql('postgres', "CREATE ROLE corpus_reader LOGIN PASSWORD 'synthetic-reader'")
        self.sql('postgres', 'REVOKE ALL ON DATABASE auth FROM PUBLIC')
        self.role()
        self.grants('apply')
        denied = self.sql('auth', 'SELECT 1', user='corpus_reader', password='synthetic-reader', check=False)
        self.assertIn('permission denied for database', denied.stderr)


class LoginTest(RuntimePostgres):
    def login(self, password=RUNTIME, check=True):
        return self.provision('login', stdin=line(password), check=check)

    def test_login_proves_the_routes_and_privileges_then_a_rerun_writes_nothing(self):
        self.provisioned()
        self.assertEqual(self.login().stdout, b'provision-auth-runtime: login ok\n')
        self.assertEqual(self.value("SELECT rolcanlogin::text FROM pg_roles WHERE rolname = 'auth_runtime'"), 'true')
        before = self.catalog_versions()
        self.assertEqual(self.login().stdout, b'provision-auth-runtime: login ok\n')
        self.assertEqual(self.catalog_versions(), before)

    def test_a_rotated_password_lands_through_the_login_step(self):
        self.provisioned()
        self.login()
        self.login('synthetic-rotated-password')
        self.assertEqual(self.sql('auth', 'SELECT 1', user='auth_runtime', password='synthetic-rotated-password').stdout.strip(), '1')
        self.assertNotEqual(self.sql('auth', 'SELECT 1', user='auth_runtime', password=RUNTIME, check=False).returncode, 0)

    def test_the_eight_line_file_cannot_admit_the_login(self):
        self.hba(HBA8)
        self.role()
        self.grants('apply')
        failed = self.login(check=False)
        self.assertNotEqual(failed.returncode, 0)
        self.assertIn(b'runtime role was not rejected by HBA', failed.stderr)
        self.assertEqual(self.value("SELECT rolcanlogin::text FROM pg_roles WHERE rolname = 'auth_runtime'"), 'false')

    def test_missing_grants_fail_the_read_probe_and_leave_no_password_in_output(self):
        self.hba(HBA13)
        self.role()
        failed = self.login(check=False)
        self.assertNotEqual(failed.returncode, 0)
        self.assertNotIn(RUNTIME.encode(), failed.stdout + failed.stderr)

    def test_the_login_reaches_no_other_database_and_probes_are_denied(self):
        self.provisioned()
        self.login()
        other = self.sql('postgres', 'SELECT 1', user='auth_runtime', password=RUNTIME, check=False)
        self.assertIn('pg_hba.conf rejects connection', other.stderr)
        for statement in ('CREATE TEMP TABLE t ()', 'SELECT note FROM public.framework_entitlement',
                          'SELECT * FROM public.goose_db_version'):
            denied = self.sql('auth', statement, user='auth_runtime', password=RUNTIME, check=False)
            self.assertIn('permission denied', denied.stderr)


if __name__ == '__main__':
    unittest.main()
