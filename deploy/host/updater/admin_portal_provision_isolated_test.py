import base64
import os
import re
import select
import signal
from pathlib import Path
import shutil
import socket
import subprocess
import struct
import tempfile
import unittest

from updater.activation_finish_sql_test import BINARIES
from updater.provision_test import FAKE_PSQL, FAKE_PG_CTL, RULES


ROOT = Path(__file__).resolve().parents[1]


@unittest.skipUnless(all(BINARIES), 'PostgreSQL programs are not installed')
class PortalSQLTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        initdb, cls.pg_ctl, _, cls.psql = BINARIES
        cls.work = tempfile.mkdtemp(prefix='portal-sql-', )
        cls.addClassCleanup(shutil.rmtree, cls.work, True)
        cls.data = str(Path(cls.work) / 'data')
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            cls.port = str(sock.getsockname()[1])
        env = {'PATH': '/opt/homebrew/bin:/usr/bin:/bin', 'LC_ALL': 'C'}
        result = subprocess.run([initdb, '-D', cls.data, '-A', 'trust', '-U', 'postgres'], capture_output=True, env=env)
        if result.returncode:
            raise AssertionError(result.stderr.decode())
        subprocess.run([cls.pg_ctl, '-D', cls.data, '-o', f"-c listen_addresses=127.0.0.1 -c unix_socket_directories=. -p {cls.port}",
                        '-w', 'start', '-l', str(Path(cls.work) / 'log')], check=True, capture_output=True, env=env, cwd=cls.work)
        cls.addClassCleanup(cls.stop)
        cls.run_sql('postgres', 'CREATE ROLE auth_owner;')
        cls.run_sql('postgres', 'CREATE DATABASE auth OWNER auth_owner;')
        cls.run_sql('auth', '''SET ROLE auth_owner;
CREATE TABLE public.framework_entitlement (id int, email text, scope text, granted_at text, granted_by text, revoked_at text, revoked_by text, revoke_reason text, note text);
CREATE TABLE public.framework_entitlement_event (id int, entitlement_id int, occurred_at text, actor text, action text, email text, scope text, reason text, note text);
CREATE TABLE public.account (id int);
CREATE TABLE public.goose_db_version (id int);
CREATE SEQUENCE public.framework_entitlement_id_seq;
CREATE FUNCTION public.account_email(text) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT $1';
RESET ROLE;''')

    @classmethod
    def stop(cls):
        subprocess.run([cls.pg_ctl, '-D', cls.data, '-m', 'immediate', '-w', 'stop'], capture_output=True)

    @classmethod
    def run_sql(cls, database, sql, check=True, policy='off'):
        env = {'PATH': '/usr/bin:/bin', 'ADMIN_PORTAL_DB_PASSWORD': 'synthetic-password',
               'PGOPTIONS': '-c search_path=pg_catalog'}
        result = subprocess.run([cls.psql, '-XqAt', '-v', 'ON_ERROR_STOP=1', '-v', 'login_off=on',
                                 '-v', f'check_policy={policy}', '-h', '127.0.0.1', '-p', cls.port,
                                 '-U', 'postgres', '-d', database], input=sql, text=True,
                                capture_output=True, env=env)
        if check and result.returncode:
            raise AssertionError(result.stderr)
        return result

    def provision(self, policy='off', check=True):
        return self.run_sql('auth', (ROOT / 'provision-admin-portal.sql').read_text(), check, policy)

    def test_live_wrapper_hba_and_interruption(self):
        work = Path(self.work)
        for name in ('stat', 'realpath', 'timeout'):
            binary = shutil.which('g' + name) or shutil.which(name)
            (work / name).symlink_to(binary)
        original = (ROOT / 'admin-portal-pg_hba.conf').read_text()
        hba = original.replace('local all all scram-sha-256',
                               'local all postgres trust\nhost all postgres 127.0.0.1/32 trust\nlocal all all scram-sha-256')
        staged = work / ('.admin-portal-hba.' + 'a' * 32)
        script = (ROOT / 'provision-admin-portal.sh').read_text().replace(
            r'/var/run/postgresql/\.admin-portal-hba\.', re.escape(str(work)) + r'/\.admin-portal-hba\.')
        script = script.replace('/var/run/postgresql', '127.0.0.1').replace('--port 5432', '--port ' + self.port)
        environment = {'PATH': f'{work}:/opt/homebrew/bin:/usr/bin:/bin', 'PGDATA': self.data, 'LC_ALL': 'C'}
        payload = base64.b64encode(b'synthetic-password') + b'\n' + (ROOT / 'provision-admin-portal.sql').read_bytes()
        staged.write_text(hba)
        staged.chmod(0o600)
        stopped = script.replace("admin --dbname postgres --command 'ALTER ROLE auth_admin_portal LOGIN' >/dev/null || fail 'cannot enable login'",
                                 "admin --dbname postgres --command 'ALTER ROLE auth_admin_portal LOGIN' >/dev/null || fail 'cannot enable login'\n printf 'enabled\\n'\n kill -STOP $$")
        process = subprocess.Popen(['bash', '-c', stopped, 'wrapper', 'allow', str(staged)], cwd=work,
                                   env=environment, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            process.stdin.write(payload)
            process.stdin.close()
            process.stdin = None
            self.assertTrue(select.select([process.stdout], [], [], 60)[0], 'wrapper did not enable login')
            self.assertEqual(process.stdout.readline(), b'enabled\n', process.stderr.read().decode() if process.poll() is not None else '')
            _, status = os.waitpid(process.pid, os.WUNTRACED)
            self.assertTrue(os.WIFSTOPPED(status))
            os.kill(process.pid, signal.SIGTERM)
            os.kill(process.pid, signal.SIGCONT)
            _, stderr = process.communicate(timeout=60)
            self.assertNotEqual(process.returncode, 0, stderr.decode())
        finally:
            if process.poll() is None:
                process.kill()
            process.communicate(timeout=10)
        self.assertEqual(self.run_sql('postgres', "SELECT rolcanlogin FROM pg_roles WHERE rolname='auth_admin_portal';").stdout.strip(), 'f')
        self.assertFalse(staged.exists())
        staged.write_text(hba)
        staged.chmod(0o600)
        result = subprocess.run(['bash', '-c', script, 'wrapper', 'allow', str(staged)], cwd=work,
                                env=environment, input=payload, capture_output=True, timeout=90)
        self.assertEqual(result.returncode, 0, result.stderr.decode())
        self.assertEqual(result.stdout, b'provision-admin-portal: ok\n')
        self.assertEqual((Path(self.data) / 'pg_hba.conf').read_text(), hba)
        self.assertFalse(staged.exists())
        denied = subprocess.run([self.psql, '-Xw', '-h', '127.0.0.1', '-p', self.port, '-U', 'auth_admin_portal',
                                 '-d', 'postgres', '-c', 'SELECT 1'], cwd=work, env=environment,
                                capture_output=True, timeout=10)
        self.assertNotEqual(denied.returncode, 0)
        self.assertIn(b'pg_hba.conf rejects connection', denied.stderr)
        startup = b'user\0auth_admin_portal\0database\0postgres\0\0'
        message = struct.pack('!II', len(startup) + 8, 196608) + startup
        socket_probe = "import socket,sys; s=socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); s.sendall(bytes.fromhex(sys.argv[2])); sys.stdout.buffer.write(s.recv(4096))"
        denied = subprocess.run(['/usr/bin/python3', '-c', socket_probe, 'data/.s.PGSQL.' + self.port, message.hex()],
                                cwd=work, env=environment, capture_output=True, timeout=10, check=True)
        self.assertIn(b'pg_hba.conf rejects connection', denied.stdout)
        staged.write_text(hba)
        staged.chmod(0o600)
        healthy = script.replace("if [[ $reset == on && $login == t ]]; then\n admin --dbname postgres --command 'ALTER ROLE auth_admin_portal NOLOGIN' >/dev/null || fail 'cannot disable login'",
                                 "if [[ $reset == on && $login == t ]]; then\n fail 'login unexpectedly toggled'")
        result = subprocess.run(['bash', '-c', healthy, 'wrapper', 'check', str(staged)], cwd=work,
                                env=environment, input=payload, capture_output=True, timeout=90)
        self.assertEqual(result.returncode, 0, result.stderr.decode())
        self.run_sql('auth', 'REVOKE SELECT (id) ON public.framework_entitlement FROM auth_admin_portal;')
        staged.write_text(hba)
        staged.chmod(0o600)
        guard = b"\\if :check_policy\n\\else\nDO $$ BEGIN IF (SELECT rolcanlogin FROM pg_catalog.pg_roles WHERE rolname='auth_admin_portal') THEN RAISE EXCEPTION 'login was not disabled'; END IF; END $$;\n\\endif\n"
        result = subprocess.run(['bash', '-c', script, 'wrapper', 'allow', str(staged)], cwd=work,
                                env=environment, input=base64.b64encode(b'synthetic-password') + b'\n' + guard + (ROOT / 'provision-admin-portal.sql').read_bytes(),
                                capture_output=True, timeout=90)
        self.assertEqual(result.returncode, 0, result.stderr.decode())
        self.assertEqual(self.run_sql('postgres', "SELECT rolcanlogin FROM pg_roles WHERE rolname='auth_admin_portal';").stdout.strip(), 't')

    def test_policy_hold_and_effective_privileges(self):
        self.provision()
        self.provision(policy='on')
        self.run_sql('auth', 'REVOKE SELECT (id) ON public.framework_entitlement FROM auth_admin_portal;')
        denied = self.provision(policy='on', check=False)
        self.assertNotEqual(denied.returncode, 0)
        self.assertIn('portal operator hold required', denied.stderr)
        self.provision()
        self.run_sql('auth', 'CREATE SCHEMA extra; GRANT CREATE ON SCHEMA extra TO PUBLIC;')
        denied = self.provision(check=False)
        self.assertNotEqual(denied.returncode, 0)
        self.assertIn('excessive portal schema privileges', denied.stderr)
        self.run_sql('auth', 'REVOKE CREATE ON SCHEMA extra FROM PUBLIC; GRANT USAGE ON SCHEMA public TO auth_admin_portal WITH GRANT OPTION;')
        denied = self.provision(check=False)
        self.assertNotEqual(denied.returncode, 0)
        self.assertIn('unexpected portal grant option', denied.stderr)
        self.run_sql('auth', 'REVOKE GRANT OPTION FOR USAGE ON SCHEMA public FROM auth_admin_portal;')
        self.run_sql('auth', 'CREATE VIEW information_schema.synthetic_extra AS SELECT 1 AS value; GRANT SELECT ON information_schema.synthetic_extra TO PUBLIC;')
        denied = self.provision(check=False)
        self.assertNotEqual(denied.returncode, 0)
        self.run_sql('auth', 'DROP VIEW information_schema.synthetic_extra;')
        self.run_sql('auth', 'GRANT SELECT ON pg_catalog.pg_authid TO auth_admin_portal;')
        denied = self.provision(check=False)
        self.assertNotEqual(denied.returncode, 0)
        self.run_sql('auth', 'REVOKE SELECT ON pg_catalog.pg_authid FROM auth_admin_portal; GRANT SELECT ON pg_catalog.pg_authid TO PUBLIC;')
        denied = self.provision(check=False)
        self.assertNotEqual(denied.returncode, 0)


class PortalWrapperIsolatedTest(unittest.TestCase):
    def test_sql_failure_disables_existing_login_and_removes_staged_hba(self):
        with tempfile.TemporaryDirectory(prefix='portal-wrapper-', ) as directory:
            work = Path(directory)
            for name, content in (('psql', FAKE_PSQL), ('pg_ctl', FAKE_PG_CTL)):
                path = work / name
                path.write_text(content)
                path.chmod(0o755)
            (work / 'stat').symlink_to(shutil.which('gstat') or shutil.which('stat'))
            data = work / 'data'
            data.mkdir()
            signed = (ROOT / 'admin-portal-pg_hba.conf').read_bytes()
            (data / 'pg_hba.conf').write_bytes(signed)
            staged = work / ('.admin-portal-hba.' + 'a' * 32)
            staged.write_bytes(signed)
            staged.chmod(0o600)
            log = work / 'log'
            log.touch()
            script = (ROOT / 'provision-admin-portal.sh').read_text().replace(
                r'/var/run/postgresql/\.admin-portal-hba\.', re.escape(str(work)) + r'/\.admin-portal-hba\.')
            environment = {'PATH': f'{work}:/opt/homebrew/bin:/usr/bin:/bin', 'PGDATA': str(data),
                           'FAKE_LOG': str(log), 'FAKE_PASSWORD': 'synthetic', 'FAKE_LOGIN': 't',
                           'FAKE_RULES': RULES, 'FAKE_HBA': str(staged), 'FAKE_SQL_FAIL': '1'}
            result = subprocess.run(['bash', '-c', script, 'wrapper', 'check', str(staged)],
                                    input=base64.b64encode(b'synthetic') + b'\nSELECT 1;\n',
                                    env=environment, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('command ALTER ROLE auth_admin_portal NOLOGIN', log.read_text())
            self.assertFalse(staged.exists(), result.stderr.decode())
