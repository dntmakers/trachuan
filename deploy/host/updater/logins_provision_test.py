from contextlib import redirect_stderr, redirect_stdout
import io
import unittest
from unittest import mock

from updater import auth_runtime_migrate_test as migrate
from updater import deploy_logins, main
from updater.deploy_ingress_deploy_lock import deploy_lock
from updater.deploy_io import CommandError
from updater.test_user_support import fake_argv

SERVER_PASSWORD = migrate.RUNTIME_PASSWORD


class LoginsFixture(migrate.MigrateFixture):
    def setUp(self):
        self.units = {name: dict(LoadState='loaded', ActiveState='inactive', MainPID='0', ControlPID='0')
                      for name in ('caddy', 'server', 'cloudflared')}
        self.containers = set()
        super().setUp()
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.out, self.err = io.StringIO(), io.StringIO()

    def runner(self, args, input=None, **kwargs):
        argv = fake_argv(args)
        if argv[:3] == ['systemctl', '--user', 'show'] and argv[3].startswith('--property=') and argv[-1].startswith('trachuan-'):
            unit = argv[-1][len('trachuan-'):-len('.service')]
            if unit in self.units and argv[3] != '--property=Result':
                self.trace.append((None, argv, input))
                return self.units[unit][argv[3][len('--property='):]].encode() + b'\n'
        if argv[:3] == ['podman', 'container', 'exists'] and argv[-1].startswith('trachuan-'):
            self.trace.append((None, argv, input))
            if argv[-1][len('trachuan-'):] in self.containers:
                return b''
            raise CommandError('absent', returncode=1)
        return super().runner(args, input=input, **kwargs)

    def run_logins(self):
        with redirect_stdout(self.out), redirect_stderr(self.err):
            return deploy_logins.run(self.paths, self.runner)

    def hold(self):
        self.paths.hold.parent.mkdir(parents=True, exist_ok=True)
        self.paths.hold.write_text('held\n')

    def refused(self, message):
        self.assertEqual(self.run_logins(), 1)
        self.assertIn(message, self.err.getvalue())
        self.assertEqual(self.labels(), [])
        self.assertNotIn(migrate.OWNER_PASSWORD.decode(), self.out.getvalue() + self.err.getvalue())


class FreshHostTest(LoginsFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.state.path.unlink()

    def test_a_fresh_host_provisions_without_a_deploy_hold(self):
        self.declare('auth_runtime_database_url')
        self.assertEqual(self.run_logins(), 0)
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'role', 'grants:check', 'login', 'create:auth_runtime_database_url'])
        self.assertEqual(self.podman['auth_runtime_database_url'], migrate.RUNTIME_URL)

    def test_it_prints_the_present_secret_line_and_fixed_step_lines_without_values(self):
        self.declare('auth_owner_database_url', 'auth_runtime_database_url')
        self.assertEqual(self.run_logins(), 0)
        self.assertEqual(self.out.getvalue().splitlines(), [
            'used present Podman secrets', 'logins: hba reloaded', 'logins: owner url', 'logins: migrate', 'logins: role',
            'logins: grants', 'logins: login', 'logins: runtime url', 'logins: provisioned'])
        self.assertEqual(self.err.getvalue(), '')
        self.assert_no_value()

    def test_it_never_reads_vault_writes_no_result_file_and_leaves_holds_alone(self):
        self.declare('auth_runtime_database_url')
        self.hold()
        self.paths.result.unlink(missing_ok=True)
        self.run_logins()
        self.assertFalse(any(any('deploy_vault.py' in word for word in argv) for _, argv, _ in self.trace))
        self.assertFalse(self.paths.result.exists())
        self.assertFalse(self.paths.result.with_name('secrets.json').exists())
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(any(argv[:3] == ['systemctl', '--user', 'start'] and any('caddy' in word for word in argv)
                             for _, argv, _ in self.trace))

    def test_a_missing_or_invalid_password_refuses_before_any_step(self):
        self.declare('auth_runtime_database_url')
        for name, value, message in (('auth_db_password', None, 'secret missing: auth_db_password'),
                                     ('auth_db_password', b'bad\nvalue', 'secret invalid: auth_db_password'),
                                     ('auth_runtime_db_password', None, 'secret missing: auth_runtime_db_password'),
                                     ('auth_runtime_db_password', b'', 'secret invalid: auth_runtime_db_password')):
            with self.subTest(name=name, value=value):
                self.podman.update(auth_db_password=migrate.OWNER_PASSWORD, auth_runtime_db_password=migrate.RUNTIME_PASSWORD)
                self.trace.clear()
                if value is None:
                    del self.podman[name]
                else:
                    self.podman[name] = value
                self.err.truncate(0), self.err.seek(0)
                self.refused(message)

    def test_the_runtime_password_is_not_required_while_no_unit_declares_the_login(self):
        del self.podman['auth_runtime_db_password']
        self.assertEqual(self.run_logins(), 0)
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'disable'])

    def test_a_failing_step_reports_only_the_error_class(self):
        self.declare('auth_runtime_database_url')
        self.fail_label = 'login'
        self.assertEqual(self.run_logins(), 1)
        self.assertEqual(self.err.getvalue(), 'deploy: logins provision failed at CommandError\n')
        self.assertNotIn('auth_runtime_database_url', self.podman)
        self.assert_no_value()


class InitializedHostTest(LoginsFixture, unittest.TestCase):
    def test_it_refuses_without_the_deploy_hold(self):
        self.refused('deploy hold is not present')

    def test_it_runs_under_the_deploy_hold(self):
        self.hold()
        self.assertEqual(self.run_logins(), 0)
        self.assertTrue(self.paths.hold.exists())

    def test_it_refuses_while_caddy_or_the_server_or_a_rendered_connector_runs(self):
        self.hold()
        (self.paths.quadlet / 'trachuan-cloudflared.container').write_text('[Container]\nImage=x\n')
        for unit in ('caddy', 'server', 'cloudflared'):
            for field, value in (('ActiveState', 'active'), ('MainPID', '321'), ('ControlPID', '9')):
                with self.subTest(unit=unit, field=field):
                    self.units[unit][field] = value
                    self.trace.clear()
                    self.refused(unit + ' is not stopped')
                    self.units[unit][field] = {'ActiveState': 'inactive', 'MainPID': '0', 'ControlPID': '0'}[field]
                    self.err.truncate(0), self.err.seek(0)

    def test_it_refuses_while_a_container_remains(self):
        self.hold()
        for unit in ('caddy', 'server'):
            with self.subTest(unit=unit):
                self.containers = {unit}
                self.trace.clear()
                self.err.truncate(0), self.err.seek(0)
                self.refused(unit + ' is not stopped')

    def test_an_unloaded_unit_without_a_container_counts_as_stopped(self):
        self.hold()
        self.units['server']['LoadState'] = 'not-found'
        self.assertEqual(self.run_logins(), 0)

    def test_a_connector_that_is_not_rendered_is_not_inspected(self):
        self.hold()
        self.units['cloudflared']['ActiveState'] = 'active'
        self.assertEqual(self.run_logins(), 0)

    def test_a_running_deploy_makes_it_refuse(self):
        self.hold()
        with deploy_lock(self.paths):
            self.assertEqual(self.run_logins(), 1)
        self.assertIn('another deploy or backup is running', self.err.getvalue())
        self.assertEqual(self.labels(), [])

    def test_a_podman_probe_error_is_a_failure_not_a_pass(self):
        self.hold()
        self.replies = {}
        with mock.patch.object(deploy_logins, 'stopped', side_effect=CommandError('podman unavailable', returncode=125)):
            self.assertEqual(self.run_logins(), 1)
        self.assertEqual(self.labels(), [])


class CommandLineTest(unittest.TestCase):
    def test_the_command_is_registered_and_never_builds_the_updater(self):
        with mock.patch.object(main.os, 'geteuid', return_value=0), mock.patch.object(main.os, 'umask'), \
             mock.patch.object(main, 'Paths') as paths, mock.patch.object(main.deploy_logins, 'run', return_value=0) as run, \
             mock.patch.object(main, 'Updater') as updater, mock.patch.object(main, 'trusted') as trusted:
            self.assertEqual(main.main(['logins', 'provision']), 0)
        run.assert_called_once_with(paths.return_value)
        updater.assert_not_called()
        trusted.assert_not_called()

    def test_other_actions_and_a_non_root_caller_are_refused(self):
        with mock.patch.object(main.os, 'geteuid', return_value=0), mock.patch.object(main.os, 'umask'), \
             redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit):
                main.main(['logins', 'rotate'])
            with self.assertRaises(SystemExit):
                main.main(['logins'])
        with mock.patch.object(main.os, 'geteuid', return_value=1000):
            with self.assertRaises(SystemExit):
                main.main(['logins', 'provision'])


if __name__ == '__main__':
    unittest.main()
