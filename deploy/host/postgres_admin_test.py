"""Exercise the administration wrapper environment without a PostgreSQL service."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest

HOST = Path(__file__).resolve().parent
NAMES = ('PGPASSWORD', 'PGUSER', 'PGPASSFILE', 'PGSERVICEFILE', 'PGREQUIREAUTH', 'PGSERVICE', 'PGHOSTADDR')
PRINT_ENV = 'for n in ' + ' '.join(NAMES) + '; do printf "%s=%s\\n" "$n" "${!n-<unset>}"; done'


class PostgresAdminTest(unittest.TestCase):
    def run_admin(self, password='synthetic-admin\n', inherited=None, args=None):
        with tempfile.TemporaryDirectory(prefix='trachuan-admin-test-') as directory:
            secret = Path(directory) / 'postgres_password'
            secret.write_text(password)
            script = Path(directory) / 'postgres-admin.sh'
            script.write_text((HOST / 'postgres-admin.sh').read_text().replace('/run/secrets/postgres_password', str(secret)))
            env = dict(os.environ, **(inherited or {}))
            return subprocess.run(['bash', str(script)] + (args or ['bash', '-c', PRINT_ENV]),
                                  env=env, text=True, capture_output=True)

    def environment(self, **kwargs):
        result = self.run_admin(**kwargs)
        self.assertEqual(result.returncode, 0, result.stderr)
        return dict(line.split('=', 1) for line in result.stdout.splitlines())

    def test_every_client_requires_scram_and_ignores_files_and_services(self):
        env = self.environment()
        self.assertEqual(env['PGREQUIREAUTH'], 'scram-sha-256')
        self.assertEqual(env['PGPASSWORD'], 'synthetic-admin')
        self.assertEqual(env['PGUSER'], 'postgres')
        self.assertEqual(env['PGPASSFILE'], '/dev/null')
        self.assertEqual(env['PGSERVICEFILE'], '/dev/null')
        self.assertEqual(env['PGSERVICE'], '<unset>')
        self.assertEqual(env['PGHOSTADDR'], '<unset>')

    def test_inherited_weaker_requirements_are_replaced(self):
        for value in ('none', '', 'password', 'md5', 'scram-sha-256,md5', '!scram-sha-256'):
            with self.subTest(value=value):
                self.assertEqual(self.environment(inherited={'PGREQUIREAUTH': value})['PGREQUIREAUTH'], 'scram-sha-256')

    def test_missing_password_and_arguments_fail_before_running_the_command(self):
        for kwargs in ({'password': '\n'}, {'password': ''}):
            with self.subTest(kwargs=kwargs):
                result = self.run_admin(args=['touch', '/nonexistent/ran'], **kwargs)
                self.assertEqual(result.returncode, 1)
                self.assertIn('missing password', result.stderr)
        result = subprocess.run(['bash', str(HOST / 'postgres-admin.sh')], text=True, capture_output=True)
        self.assertEqual(result.returncode, 1)
        self.assertIn('usage:', result.stderr)


if __name__ == '__main__':
    unittest.main()
