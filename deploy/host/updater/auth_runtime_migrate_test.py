import base64
import json
import unittest
from unittest import mock

from updater import activation_test as fixture
from updater import deploy_host_runtime as runtime
from updater.deploy_io import CommandError, safe_line
from updater.deploy_run_notes import reason_of
from updater.test_user_support import fake_argv

OWNER_PASSWORD = b'synthetic-owner:/?#@ %'
RUNTIME_PASSWORD = b'synthetic-runtime:/?#@ %'
OWNER_URL = b'postgres://auth_owner:synthetic-owner%3A%2F%3F%23%40%20%25@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256'
RUNTIME_URL = b'postgres://auth_runtime:synthetic-runtime%3A%2F%3F%23%40%20%25@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256'
GRANTS_INPUT = b'synthetic auth-runtime-grants.sql\n'
CONSUMING = '[Container]\nSecret={},type=env,target=X\n'


class Crash(BaseException):
    pass


class MigrateFixture(fixture.ActivationFixture):
    def setUp(self):
        self.trace, self.replies, self.fail_label, self.crash_label = [], {}, None, None
        self.grants_state = 'current'
        super().setUp()
        self.podman = {'auth_db_password': OWNER_PASSWORD, 'auth_runtime_db_password': RUNTIME_PASSWORD}
        self.trace.clear()

    def declare(self, *urls):
        for number, url in enumerate(urls):
            (self.paths.quadlet / ('trachuan-unit%d.container' % number)).write_text(CONSUMING.format(url))

    def undeclare(self):
        for path in self.paths.quadlet.glob('trachuan-unit*.container'):
            path.unlink()

    def label(self, argv, data):
        if 'provision-auth-runtime' in argv:
            position = argv.index('provision-auth-runtime')
            return ':'.join(argv[position + 1:position + 3]) if argv[position + 1] == 'hba' else argv[position + 1]
        if 'psql' in argv and data == GRANTS_INPUT:
            return 'grants:' + ('check' if any('grants_mode=check' in word for word in argv) else 'apply')
        if argv[:3] == ['podman', 'secret', 'create']:
            return 'create:' + argv[-2]
        if argv[:4] == ['systemctl', '--user', 'start', 'trachuan-migrate.service']:
            return 'migrate'
        if argv[:3] == ['podman', 'secret', 'inspect']:
            return 'read:' + argv[-1]
        return None

    def runner(self, args, input=None, **kwargs):
        argv = fake_argv(args)
        label = self.label(argv, input)
        self.trace.append((label, argv, input))
        if label is not None and label == self.crash_label:
            self.crash_label = None
            raise Crash()
        if label is not None and label == self.fail_label:
            raise CommandError('injected failure', returncode=1)
        if label in self.replies:
            reply = self.replies[label]
            if isinstance(reply, BaseException):
                raise reply
            return reply
        if argv[:3] == ['podman', 'secret', 'exists']:
            if argv[-1] not in self.podman:
                raise CommandError('missing', returncode=1)
            return b''
        if argv[:3] == ['podman', 'secret', 'inspect']:
            if argv[-1] not in self.podman:
                raise CommandError('no such secret', returncode=125)
            return json.dumps([{'SecretData': self.podman[argv[-1]].decode()}]).encode()
        if argv[:3] == ['podman', 'secret', 'create']:
            self.podman[argv[-2]] = input
            return b'synthetic-id\n'
        if label and label.startswith('grants:'):
            return (self.grants_state if label.endswith('check') else 'applied').encode() + b'\n'
        return super().runner(args, input=input, **kwargs)

    def labels(self):
        return [label for label, _, _ in self.trace if label is not None and not label.startswith('read:')]

    def reads(self):
        return [label for label, _, _ in self.trace if label is not None and label.startswith('read:')]

    def sent(self, label):
        return next(data for name, _, data in self.trace if name == label)

    def assert_no_value(self):
        for _, argv, _ in self.trace:
            for value in (OWNER_PASSWORD, RUNTIME_PASSWORD, b'synthetic-owner%3A', b'synthetic-runtime%3A'):
                self.assertNotIn(value, ' '.join(argv).encode())


class UnconsumedTest(MigrateFixture, unittest.TestCase):
    def test_a1_runs_only_the_hba_check_the_migrate_unit_and_the_nologin_step(self):
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'disable'])
        self.assertEqual(self.reads(), [])
        self.assertEqual(self.podman['auth_runtime_db_password'], RUNTIME_PASSWORD)

    def test_a1_never_reads_a_runtime_password_even_when_one_exists_or_is_malformed(self):
        for value in (RUNTIME_PASSWORD, b'bad\nvalue'):
            self.trace.clear()
            self.podman['auth_runtime_db_password'] = value
            self.host.migrate()
            self.assertEqual(self.reads(), [])

    def test_a1_with_no_runtime_podman_secret_passes(self):
        del self.podman['auth_runtime_db_password']
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'disable'])

    def test_a1_writes_no_secret(self):
        self.host.migrate()
        self.assertFalse([label for label in self.labels() if label.startswith('create:')])

    def test_the_hba_step_may_install_only_under_the_operator_hold(self):
        with mock.patch.object(self.host, 'operator_held', return_value=True):
            self.host.migrate()
        self.assertEqual(self.labels()[0], 'hba:allow')

    def test_the_retired_unchanged_outcome_is_refused(self):
        self.replies['hba:check'] = b'provision-auth-runtime: hba unchanged\n'
        with self.assertRaises(ValueError):
            self.host.migrate()

    def test_a_configuration_file_error_surfaces_one_fixed_reason_and_never_the_stderr(self):
        for word, message in (('configuration file error', 'PostgreSQL configuration file error blocks the HBA reload'),
                              ('reload not confirmed', 'HBA reload not confirmed')):
            with self.subTest(word=word):
                self.setUp()
                self.replies['hba:check'] = CommandError('command failed', returncode=76, detail='podman exec: exit 76', safe=word)
                with self.assertRaises(ValueError) as error:
                    self.host.migrate()
                self.assertEqual(str(error.exception), message)
                self.assertEqual(reason_of(error.exception, ()), message)
                self.assertEqual(self.labels(), ['hba:check'])

    def test_any_other_safe_line_or_failure_stays_a_generic_command_error(self):
        for safe in (None, 'syntax error in /var/lib/secret'):
            with self.subTest(safe=safe):
                self.setUp()
                self.replies['hba:check'] = CommandError('command failed', returncode=1, detail='podman exec: exit 1', safe=safe)
                with self.assertRaises(CommandError):
                    self.host.migrate()

    def test_only_the_two_fixed_stderr_lines_match_the_safe_pattern(self):
        for text, found in ((b'provision-auth-runtime: configuration file error\n', 'configuration file error'),
                            (b'noise\nprovision-auth-runtime: reload not confirmed\n', 'reload not confirmed'),
                            (b'provision-auth-runtime: configuration file error in /secret\n', None),
                            (b'provision-auth-runtime: HBA has errors\n', None), (b'', None)):
            with self.subTest(text=text):
                self.assertEqual(safe_line(runtime.SAFE, text), found)

    def test_every_hba_outcome_is_accepted_and_reported(self):
        for word in ('installed', 'reloaded'):
            with self.subTest(word=word):
                self.setUp()
                steps = []
                self.replies['hba:check'] = ('provision-auth-runtime: hba %s\n' % word).encode()
                self.host.migrate(steps.append)
                self.assertEqual(steps[0], 'hba ' + word)

    def test_the_hba_step_carries_the_signed_bytes_on_stdin(self):
        self.host.migrate()
        self.assertEqual(self.sent('hba:check'), b'synthetic admin-portal-pg_hba.conf\n')

    def test_the_hba_exit_75_is_the_operator_hold_refusal(self):
        self.replies['hba:check'] = CommandError('held', returncode=75)
        with self.assertRaises(CommandError) as error:
            self.host.migrate()
        self.assertEqual(error.exception.code, 'OperatorHoldRequired')
        self.assertEqual(self.labels(), ['hba:check'])

    def test_a_failed_hba_step_stops_before_the_migrate_unit(self):
        self.fail_label = 'hba:check'
        with self.assertRaises(CommandError):
            self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check'])

    def test_a_failed_disable_step_fails_the_migration(self):
        self.fail_label = 'disable'
        with self.assertRaises(CommandError):
            self.host.migrate()

    def test_every_unexpected_script_line_is_refused(self):
        for label, reply in (('hba:check', b'ok\n'), ('hba:check', b'provision-auth-runtime: hba unchanged\nextra\n'),
                             ('hba:check', b'provision-auth-runtime: hba changed\n'), ('hba:check', b''),
                             ('disable', b'provision-auth-runtime: role ok\n'), ('disable', b'provision-auth-runtime: disable ok')):
            with self.subTest(label=label, reply=reply):
                self.setUp()
                self.replies[label] = reply
                with self.assertRaises(ValueError):
                    self.host.migrate()

    def test_absent_untrusted_or_partial_inputs_refuse_before_any_command(self):
        for name in runtime.INPUTS:
            with self.subTest(missing=name):
                path = self.paths.libexec / name
                kept = path.read_bytes()
                path.unlink()
                self.trace.clear()
                with self.assertRaises(OSError):
                    self.host.migrate()
                self.assertEqual(self.trace, [])
                path.write_bytes(kept)
                path.chmod(0o644)
        (self.paths.libexec / runtime.GRANTS).chmod(0o666)
        with self.assertRaises(ValueError):
            self.host.migrate()
        self.assertEqual(self.trace, [])

    def test_consumption_is_read_from_the_rendered_units_only(self):
        self.host.installed_candidate = lambda: self.fail('the candidate must not decide')
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'disable'])
        self.trace.clear()
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        self.assertEqual(self.labels()[-2:], ['login', 'create:auth_runtime_database_url'])

    def test_a_rolled_back_host_sets_nologin_without_a_password_and_a_roll_forward_logs_in(self):
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        self.trace.clear()
        self.undeclare()
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'disable'])
        self.assertEqual(self.reads(), [])
        self.trace.clear()
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'role', 'grants:check', 'login'])


class OwnerUrlTest(MigrateFixture, unittest.TestCase):
    def test_the_owner_url_is_written_before_the_migrate_unit_and_only_when_it_differs(self):
        self.declare('auth_owner_database_url')
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'create:auth_owner_database_url', 'migrate', 'disable'])
        self.assertEqual(self.podman['auth_owner_database_url'], OWNER_URL)
        self.trace.clear()
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'disable'])
        self.assert_no_value()

    def test_an_owner_password_rotation_rewrites_the_url_before_the_migrate_unit(self):
        self.declare('auth_owner_database_url')
        self.host.migrate()
        self.trace.clear()
        self.podman['auth_db_password'] = b'synthetic-rotated'
        self.host.migrate()
        self.assertEqual(self.labels()[:3], ['hba:check', 'create:auth_owner_database_url', 'migrate'])
        self.assertEqual(self.podman['auth_owner_database_url'], OWNER_URL.replace(b'synthetic-owner%3A%2F%3F%23%40%20%25', b'synthetic-rotated'))

    def test_an_invalid_or_missing_owner_password_refuses_before_the_migrate_unit(self):
        self.declare('auth_owner_database_url')
        for value in (b'bad\npassword', b'', b'a' * 1025, b'\xff'):
            with self.subTest(value=value[:8]):
                self.trace.clear()
                self.podman['auth_db_password'] = value
                with self.assertRaises(ValueError):
                    self.host.migrate()
                self.assertNotIn('migrate', self.labels())
        del self.podman['auth_db_password']
        with self.assertRaises(CommandError):
            self.host.migrate()

    def test_the_owner_url_is_not_written_while_no_unit_declares_it(self):
        self.host.migrate()
        self.assertNotIn('auth_owner_database_url', self.podman)


class ConsumedTest(MigrateFixture, unittest.TestCase):
    ORDER = ['hba:check', 'migrate', 'role', 'grants:check', 'login', 'create:auth_runtime_database_url']

    def test_the_full_sequence_runs_in_the_designed_order(self):
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        self.assertEqual(self.labels(), self.ORDER)
        self.assertEqual(self.podman['auth_runtime_database_url'], RUNTIME_URL)
        self.assert_no_value()

    def test_both_urls_follow_their_steps(self):
        self.declare('auth_owner_database_url', 'auth_runtime_database_url')
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'create:auth_owner_database_url', 'migrate', 'role', 'grants:check',
                                         'login', 'create:auth_runtime_database_url'])

    def test_the_password_reaches_the_script_only_on_stdin_as_one_base64_line(self):
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        line = base64.b64encode(RUNTIME_PASSWORD) + b'\n'
        self.assertEqual(self.sent('role'), line + b'synthetic provision-auth-runtime.sql\n')
        self.assertEqual(self.sent('login'), line)
        self.assertEqual(self.sent('disable') if 'disable' in self.labels() else b'', b'')
        self.assert_no_value()

    def test_the_grant_client_passes_both_settings_explicitly_and_check_is_read_only(self):
        self.declare('auth_runtime_database_url')
        self.grants_state = 'drift'
        self.host.migrate()
        options = {label: next(word for word in argv if word.startswith('PGOPTIONS='))
                   for label, argv, _ in self.trace if label in ('grants:check', 'grants:apply')}
        for mode in ('check', 'apply'):
            self.assertIn('-c trachuan.grants_mode=' + mode, options['grants:' + mode])
            self.assertIn('-c trachuan.grants_drift=off', options['grants:' + mode])
        self.assertIn('-c default_transaction_read_only=on', options['grants:check'])
        self.assertNotIn('read_only', options['grants:apply'])

    def test_drifted_grants_apply_before_the_login_proof(self):
        self.declare('auth_runtime_database_url')
        self.grants_state = 'drift'
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'role', 'grants:check', 'grants:apply', 'login',
                                         'create:auth_runtime_database_url'])

    def test_an_unexpected_check_or_apply_answer_refuses_before_the_login(self):
        self.declare('auth_runtime_database_url')
        for answers in ({'grants:check': b'other\n'}, {'grants:check': b'drift\n', 'grants:apply': b'current\n'},
                        {'grants:check': b'drift\n', 'grants:apply': b''}):
            with self.subTest(answers=answers):
                self.setUp()
                self.declare('auth_runtime_database_url')
                self.replies.update(answers)
                with self.assertRaises(ValueError):
                    self.host.migrate()
                self.assertNotIn('login', self.labels())
                self.assertNotIn('auth_runtime_database_url', self.podman)

    def test_each_failing_step_stops_every_later_step_and_leaves_the_url_unwritten(self):
        for failing in ('role', 'grants:check', 'login', 'hba:check', 'migrate'):
            with self.subTest(failing=failing):
                self.setUp()
                self.declare('auth_runtime_database_url')
                self.fail_label = failing
                with self.assertRaises(CommandError):
                    self.host.migrate()
                self.assertEqual(self.labels(), self.ORDER[:self.ORDER.index(failing) + 1])
                self.assertNotIn('auth_runtime_database_url', self.podman)

    def test_an_invalid_missing_or_unreadable_runtime_password_refuses_before_the_role_step(self):
        self.declare('auth_runtime_database_url')
        for value in (b'bad\npassword', b'', b'a' * 1025, b'\xff', b'nul\0byte'):
            with self.subTest(value=value[:8]):
                self.trace.clear()
                self.podman['auth_runtime_db_password'] = value
                with self.assertRaises(ValueError):
                    self.host.migrate()
                self.assertNotIn('role', self.labels())
        del self.podman['auth_runtime_db_password']
        with self.assertRaises(CommandError):
            self.host.migrate()

    def test_a_rotation_leaves_the_url_and_the_login_agreeing_only_after_the_proof(self):
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        self.trace.clear()
        self.podman['auth_runtime_db_password'] = b'synthetic-rotated'
        self.host.migrate()
        self.assertEqual(self.podman['auth_runtime_database_url'], RUNTIME_URL.replace(b'synthetic-runtime%3A%2F%3F%23%40%20%25', b'synthetic-rotated'))
        self.assertLess(self.labels().index('login'), self.labels().index('create:auth_runtime_database_url'))

    def test_a_rerun_with_unchanged_state_writes_no_secret(self):
        self.declare('auth_runtime_database_url')
        self.host.migrate()
        self.trace.clear()
        self.host.migrate()
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'role', 'grants:check', 'login'])

    def test_every_script_reply_is_checked(self):
        self.declare('auth_runtime_database_url')
        for label, reply in (('role', b'provision-auth-runtime: login ok\n'), ('login', b'provision-auth-runtime: role ok\n'),
                             ('login', b'')):
            with self.subTest(label=label, reply=reply):
                self.setUp()
                self.declare('auth_runtime_database_url')
                self.replies[label] = reply
                with self.assertRaises(ValueError):
                    self.host.migrate()


class InterruptionTest(MigrateFixture, unittest.TestCase):
    def test_interrupting_an_activation_after_each_step_never_opens_caddy_and_recovery_completes(self):
        order = ['hba:check', 'migrate', 'role', 'grants:check', 'login', 'create:auth_runtime_database_url']
        for crash in order:
            with self.subTest(crash=crash):
                self.setUp()
                self.declare('auth_runtime_database_url')
                self.crash_label = crash
                with self.assertRaises(Crash):
                    self.engine.activate(self.new)
                started = [argv for _, argv, _ in self.trace if argv == ['systemctl', '--user', 'start', 'trachuan-caddy.service']]
                self.assertEqual(started, [])
                self.assertEqual(fixture.State(self.state.path).data['journal']['status'], 'started')
                self.trace.clear()
                self.undeclare()
                self.assertEqual(self.engine.recover(), 'rolled_back')
                self.assertEqual(self.labels()[-1], 'disable')
                self.assertNotIn('role', self.labels())

    def test_an_image_only_release_with_the_same_host_bundle_activates_with_the_login_steps(self):
        self.declare('auth_runtime_database_url')
        self.engine.activate(self.new)
        directory = self.paths.state / '16'
        directory.mkdir()
        manifest = json.loads((self.new.directory / 'manifest.json').read_bytes())
        manifest['sequence'] = 16
        (directory / 'host-bundle.tar.gz').write_bytes((self.new.directory / 'host-bundle.tar.gz').read_bytes())
        (directory / 'manifest.json').write_bytes(fixture.canonical(manifest))
        (directory / 'manifest.sigstore.json').write_bytes(b'{}')
        later = fixture.Candidate.read(directory, self.rules, self.runner)
        self.assertEqual(later.manifest['host_bundle'], self.new.manifest['host_bundle'])
        self.state.accept('image', later.hash, 16)
        self.trace.clear()
        self.engine.activate(later)
        self.assertEqual(self.labels(), ['hba:check', 'migrate', 'role', 'grants:check', 'login'])

    def test_a_completed_activation_writes_the_url_before_the_server_starts(self):
        self.declare('auth_runtime_database_url')
        self.engine.activate(self.new)
        self.assertEqual(self.podman['auth_runtime_database_url'], RUNTIME_URL)
        names = [label or ' '.join(argv) for label, argv, _ in self.trace]
        self.assertLess(names.index('create:auth_runtime_database_url'),
                        names.index('systemctl --user start trachuan-server.service trachuan-web.service'))


if __name__ == '__main__':
    unittest.main()
