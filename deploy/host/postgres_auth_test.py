"""Exercise the passwordless-connection check without a PostgreSQL service."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest

HOST = Path(__file__).resolve().parent
FAKE_PODMAN = r'''#!/usr/bin/env python3
import os, sys
args = sys.argv[1:]
mode = os.environ['POSTGRES_AUTH_TEST_MODE']
if not args or args[0] != 'exec': sys.exit(90)
if '/usr/local/bin/wait-postgres.sh' in args:
    if mode == 'unavailable': sys.exit(2)
    open(os.environ['POSTGRES_AUTH_TEST_READY'], 'w').close()
    sys.exit(0)
if not os.path.exists(os.environ['POSTGRES_AUTH_TEST_READY']): sys.exit(92)
if '/usr/local/bin/postgres-admin.sh' in args:
    if mode == 'unavailable': sys.exit(2)
    if any('pg_roles' in a for a in args):
        with open(os.environ['POSTGRES_AUTH_TEST_LOG'], 'a') as log: log.write('role\n')
        role = os.environ['POSTGRES_AUTH_TEST_ROLE']
        if role == 'error': print('ERROR:  query failed', file=sys.stderr); sys.exit(1)
        sys.stdout.write({'login': 't\n', 'nologin': 'f\n', 'absent': '', 'other': 't\nt\n'}[role]); sys.exit(0)
    if any('pg_hba_file_rules' in a for a in args):
        print('2' if mode == 'hba-errors' else '0'); sys.exit(0)
    print('1'); sys.exit(0)
for setting in ['PGPASSWORD=', 'PGPASSFILE=/dev/null']:
    if setting not in args: sys.exit(91)
# An empty PGSERVICE makes libpq look up a service named "" and fail for the wrong reason.
if any(a.startswith(('PGSERVICE=', 'PGHOSTADDR=')) for a in args): sys.exit(93)
host = args[args.index('--host') + 1]
if args[args.index('--username') + 1] == 'auth_admin_portal':
    with open(os.environ['POSTGRES_AUTH_TEST_LOG'], 'a') as log: log.write('portal\n')
    if args[args.index('--dbname') + 1] == 'auth': sys.exit(94)
    if mode == 'old-hba': print('fe_sendauth: no password supplied', file=sys.stderr); sys.exit(2)
    if mode == 'portal-open' and host == '127.0.0.1': print('1'); sys.exit(0)
    if mode == 'portal-password' and host == '/var/run/postgresql':
        print('fe_sendauth: no password supplied', file=sys.stderr); sys.exit(2)
    print('FATAL:  pg_hba.conf rejects connection for host', file=sys.stderr); sys.exit(2)
if mode == 'tcp-trust' and host == '127.0.0.1': print('1'); sys.exit(0)
if mode == 'socket-trust' and host == '/var/run/postgresql': print('1'); sys.exit(0)
message = 'connection refused' if mode == 'network-error' else 'fe_sendauth: no password supplied'
print(message, file=sys.stderr)
sys.exit(2)
'''


class PasswordCheckTest(unittest.TestCase):
    def run_check(self, mode, role="login"):
        with tempfile.TemporaryDirectory(prefix="trachuan-auth-test-") as work:
            fake = Path(work) / "podman"
            fake.write_text(FAKE_PODMAN)
            fake.chmod(0o755)
            log = Path(work) / "log"
            log.write_text("")
            env = dict(os.environ, PATH=work + os.pathsep + os.environ["PATH"], POSTGRES_AUTH_TEST_MODE=mode,
                       POSTGRES_AUTH_TEST_READY=str(Path(work) / "ready"), POSTGRES_AUTH_TEST_ROLE=role,
                       POSTGRES_AUTH_TEST_LOG=str(log))
            result = subprocess.run(["bash", str(HOST / "check-postgres-auth.sh")], env=env, text=True, capture_output=True)
            self.calls = log.read_text().splitlines()
            return result

    def test_authenticated_service_rejecting_passwordless_connections_passes(self):
        result = self.run_check("scram")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_trust_and_unavailable_services_fail_closed(self):
        for mode in ["tcp-trust", "socket-trust", "unavailable", "network-error"]:
            with self.subTest(mode=mode):
                result = self.run_check(mode)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("postgres-auth:", result.stderr)

    def test_hba_errors_and_portal_routes_outside_auth_fail_closed(self):
        for mode, message in [("hba-errors", "HBA file has errors"),
                              ("portal-open", "portal role reached another database"),
                              ("portal-password", "portal role was not rejected by HBA")]:
            with self.subTest(mode=mode):
                result = self.run_check(mode)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("postgres-auth: " + message, result.stderr)

    def test_portal_probe_runs_only_while_the_role_can_log_in(self):
        texts = {"absent": "; portal role absent\n", "nologin": "; portal role cannot log in\n"}
        for role, code in [("absent", 0), ("nologin", 0), ("login", 1)]:
            with self.subTest(role=role):
                result = self.run_check("old-hba", role)
                self.assertEqual(result.returncode, code, result.stderr)
                self.assertEqual(self.calls.count("role"), 1)
                self.assertEqual(self.calls.count("portal"), 0 if code == 0 else 1)
                if code:
                    self.assertIn("postgres-auth: portal role was not rejected by HBA", result.stderr)
                    continue
                self.assertTrue(result.stdout.endswith(texts[role]), result.stdout)
                for other in set(texts.values()) - {texts[role]}:
                    self.assertNotIn(other, result.stdout)
        result = self.run_check("scram")
        self.assertTrue(result.stdout.endswith("; cross-database portal connections rejected\n"), result.stdout)

    def test_an_unreadable_portal_role_fails_closed(self):
        for role in ["error", "other"]:
            with self.subTest(role=role):
                result = self.run_check("scram", role)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("postgres-auth: cannot inspect portal role", result.stderr)
                self.assertEqual(self.calls, ["role"])

    def test_bootstrap_and_repair_install_the_signed_hba(self):
        signed = (HOST / "admin-portal-pg_hba.conf").read_text()
        for name in ["bootstrap.sh", "repair-postgres-auth.sh"]:
            with self.subTest(script=name):
                script = (HOST / name).read_text()
                self.assertEqual(script.split("<<'HBA'\n", 1)[1].split("HBA\n", 1)[0], signed)
                self.assertIn('mv -f "$staged" "$pgdata/pg_hba.conf"', script)


if __name__ == "__main__":
    unittest.main()
