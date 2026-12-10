from datetime import datetime, timezone
import importlib.util
import json
from pathlib import Path
import shutil
import tempfile
import time
import unittest
from unittest import mock

from updater.deploy_io import CommandError, StopRequested, stop
from updater import deploy_secrets_partition as partition
from updater.deploy_result import Result
from updater.deploy_secrets import Secrets
from updater.deploy_secrets_state import SecretsState
from updater.reopen_forward_test import ForwardFixture
from updater.secrets_ready_test import ReadyFixture
from updater.test_user_support import fake_argv
from watch import observations, signals


PORTAL = ('auth_admin_portal_db_password', 'server_admin_owner_email')
TOKEN = 'cloudflared_tunnel_token'
RUNTIME = 'auth_runtime_db_password'
PRIVATE = PORTAL + (TOKEN, RUNTIME)
HELD = PORTAL + ('auth_admin_portal_database_url', TOKEN)
PUBLIC = 11
TEMPLATES = Path(__file__).parents[1] / 'quadlet'
QUIET = 'Vault secrets reconciled; portal: not configured; connector: not configured'
OLD = '2026-01-01T00:00:00Z'


def install(directory):
    directory.mkdir(parents=True, exist_ok=True)
    for template in TEMPLATES.iterdir():
        (directory / template.name).write_bytes(template.read_bytes())


def publisher():
    spec = importlib.util.spec_from_file_location(
        'unconfigured_publisher', Path(__file__).parents[1] / 'metrics' / 'publish-metrics.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class UnconfiguredFixture(ReadyFixture):
    def setUp(self):
        super().setUp()
        install(self.paths.host / 'quadlet')
        self.rules['secrets'].extend(PRIVATE)
        self.absent = set(PRIVATE)
        self.answers = {}
        self.role = b'0\n'
        self.reads, self.roles = [], 0
        self.start = self.now = int(time.time()) - 600
        self.provisioned = []
        inner = self.host.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if stop.requested() and not kwargs.get('cancel'):
                raise StopRequested('updater interrupted')
            if len(argv) > 2 and Path(argv[2]).name == 'deploy_vault.py':
                name = argv[-1]
                self.reads.append(name)
                code = self.answers.get(name, 'NotAuthorizedOrNotFound' if name in self.absent else None)
                if code is not None:
                    self.secret_calls.append((argv, input, kwargs))
                    raise CommandError('synthetic', code=code)
            if 'psql' in argv and input is not None and b'pg_roles' in input:
                self.roles += 1
                if isinstance(self.role, BaseException):
                    raise self.role
                return self.role
            return inner(args, input=input, **kwargs)
        self.host.runner = runner

    def run_once(self, force=False):
        self.reads, self.roles = [], 0
        self.secret_calls.clear()
        self.reconcile = Secrets(self.state, self.host, self.rules, clock=lambda: self.now)
        return self.reconcile.run(force=force)

    def held_checks(self):
        return [args[-1] for args, _, _ in self.secret_calls
                if args[:3] == ['podman', 'secret', 'exists'] and args[-1] in HELD]

    def connector_commands(self):
        return [args for args, _, _ in self.secret_calls if any('trachuan-cloudflared' in str(word) for word in args)]

    def stored(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def private_files(self):
        names = ('portal-secrets-state.json', 'connector-secrets-state.json')
        markers = ('portal-secret-hold', 'connector-secret-hold')
        return ([name for name in names if (self.paths.state / name).exists()] +
                [name for name in markers if (self.paths.holds_state / 'holds' / name).exists()])

    def assert_quiet(self):
        self.assertFalse(self.reconcile.failed)
        stored = self.stored()
        self.assertEqual((stored['status'], stored['message']), ('current', QUIET))
        self.assertEqual(stored['unconfigured'], ['portal', 'connector'])
        self.assertNotIn('kind', stored)
        self.assertEqual(self.private_files(), [])
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.connector_commands(), [])

    def assert_failed(self, scope, text):
        stored = self.stored()
        self.assertEqual((stored['status'], stored['kind']), ('failed', 'private'))
        self.assertIn(scope + ': ' + text, stored['message'])
        self.assertNotIn(scope + ': not configured', stored['message'])
        self.assertFalse(self.paths.hold.exists())

    def provide_portal(self):
        self.absent -= set(PORTAL)
        self.values.update(auth_admin_portal_db_password=b'synthetic-portal', server_admin_owner_email=b'owner@example.test')
        self.versions.update(dict.fromkeys(PORTAL, 1))

        def provision(allowed):
            self.provisioned.append(allowed)
            if not allowed:
                raise CommandError('operator hold required', returncode=75, code='OperatorHoldRequired')
        self.host.provision_admin_portal = provision


class ProductionShapeTest(UnconfiguredFixture, unittest.TestCase):
    def test_the_first_run_is_current_names_both_partitions_and_creates_nothing(self):
        self.assertTrue(self.run_once())
        self.assert_quiet()
        self.assertEqual(sorted(self.reads[PUBLIC:]), sorted(PORTAL + (TOKEN,)))
        self.assertEqual(len(self.reads), PUBLIC + 3)
        self.assertNotIn(RUNTIME, self.reads)
        self.assertEqual(sorted(self.held_checks()), sorted(HELD))
        self.assertEqual(self.roles, 1)

    def test_runs_inside_the_hour_read_nothing_and_the_hourly_run_probes_again(self):
        self.assertTrue(self.run_once())
        first = self.stored()
        for offset in (300, 600, 3599):
            with self.subTest(offset=offset):
                self.now = self.start + offset
                self.assertFalse(self.reconcile.due(False))
                self.assertTrue(self.run_once())
                self.assertEqual((self.reads, self.held_checks(), self.roles), ([], [], 0))
                self.assertEqual(self.connector_commands(), [])
                self.assertEqual(self.stored(), first)
                self.assertEqual(self.private_files(), [])
        self.now = self.start + 3600
        self.assertTrue(self.run_once())
        self.assertEqual(len(self.reads), PUBLIC + 3)
        self.assert_quiet()

    def test_a_forced_run_probes_and_stays_quiet(self):
        self.assertTrue(self.run_once())
        self.assertTrue(self.run_once(force=True))
        self.assertEqual(len(self.reads), PUBLIC + 3)
        self.assert_quiet()

    def test_the_metrics_and_the_watch_read_a_healthy_secret_result(self):
        self.assertTrue(self.run_once())
        path = self.paths.result.with_name('secrets.json')
        now = datetime.now(timezone.utc)
        module = publisher()
        metrics = dict(module.job_result(path, now, 'secrets', ('ok', 'current', 'failed', 'skipped'), ('failed',)))
        self.assertEqual(metrics['secrets_failed'], 0)
        self.assertLess(metrics['secrets_last_success_age_seconds'], 3600)
        self.assertEqual(module.unconfigured(module.read_result(path)), [('portal', 1), ('connector', 1)])
        value = observations.result(path, 'secrets')
        state = signals.fresh()
        data = dict(deploy=None, release=None, frameworks=None, secrets=value, backups={}, ready=None, corpus=None,
                    disk={}, memory=None, deploy_timer=False, deploying=False, deploy_timer_age=None)
        signals.observe(state, data, now.timestamp())
        self.assertEqual(state['signals']['secrets']['previous'], 'good')
        self.assertFalse(state['signals']['secrets']['firing'])

    def keep_result(self, **fields):
        value = dict(dict(status='current', step='secrets', message='Vault secrets reconciled', started_at=OLD,
                          finished_at=OLD, last_success_at=OLD), **fields)
        self.paths.result.with_name('secrets.json').write_text(json.dumps(value))

    def public_stamp(self):
        return SecretsState(self.paths.state / 'secrets-state.json').data['last_success_at']

    def test_a_result_without_the_list_makes_the_next_run_probe_once_with_the_public_stamp(self):
        self.assertTrue(self.run_once())
        self.keep_result()
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertEqual(sorted(self.reads), sorted(PORTAL + (TOKEN,)))
        self.assert_quiet()
        self.assertEqual(self.stored()['last_success_at'], self.public_stamp())
        written = self.stored()
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertEqual((self.reads, self.stored()), ([], written))

    def test_a_run_that_reads_nothing_rewrites_a_differing_list_once_with_the_public_stamp(self):
        self.assertTrue(self.run_once())
        self.keep_result(unconfigured=['portal'])
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertEqual((self.reads, self.held_checks(), self.roles), ([], [], 0))
        self.assert_quiet()
        self.assertEqual(self.stored()['last_success_at'], self.public_stamp())
        written = self.stored()
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertEqual((self.reads, self.stored()), ([], written))

    def test_a_run_that_clears_a_long_private_failure_reports_the_public_stamp(self):
        self.assertTrue(self.run_once())
        public = self.public_stamp()
        self.keep_result(status='failed', kind='private', message='portal: trace check failed: PostgreSQL role',
                         unconfigured=['connector'])
        self.now += 300
        self.assertTrue(self.run_once())
        self.assert_quiet()
        self.assertEqual(self.stored()['last_success_at'], public)
        stamp = datetime.fromisoformat(public.replace('Z', '+00:00'))
        self.assertLess((datetime.now(timezone.utc) - stamp).total_seconds(), 3600)

    def test_a_failed_result_keeps_the_stored_stamp(self):
        self.assertTrue(self.run_once())
        self.keep_result(unconfigured=['portal', 'connector'])
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={PORTAL[0]: 1}, pending={}, held=False, last_success_at=None)))
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertEqual((self.stored()['status'], self.stored()['last_success_at']), ('failed', OLD))

    def test_a_due_run_takes_the_stamp_of_its_public_reconciliation(self):
        self.keep_result(unconfigured=['portal', 'connector'])
        self.assertTrue(self.run_once())
        self.assertEqual(self.stored()['last_success_at'], self.public_stamp())
        self.assertNotEqual(self.public_stamp(), OLD)
        self.now += 3600
        self.assertTrue(self.run_once())
        self.assertEqual(self.stored()['last_success_at'], self.public_stamp())
        self.assertEqual(self.public_stamp(), self.reconcile.stamp())

    def test_without_any_stored_state_the_first_run_reports_its_own_public_stamp(self):
        self.assertFalse((self.paths.state / 'secrets-state.json').exists())
        self.assertFalse(self.paths.result.with_name('secrets.json').exists())
        self.assertTrue(self.run_once())
        self.assert_quiet()
        self.assertEqual(self.stored()['last_success_at'], self.public_stamp())
        self.assertIsNotNone(self.public_stamp())

    def test_an_unreadable_result_is_replaced_with_the_public_stamp(self):
        self.assertTrue(self.run_once())
        self.paths.result.with_name('secrets.json').write_text('{')
        self.now += 300
        self.assertTrue(self.run_once())
        self.assert_quiet()
        self.assertEqual(self.stored()['last_success_at'], self.public_stamp())

    def test_a_stored_vault_failure_is_kept_by_a_run_that_reads_nothing(self):
        for fields in (dict(), dict(unconfigured=['portal'])):
            with self.subTest(fields=fields):
                self.setUp()
                self.assertTrue(self.run_once())
                self.keep_result(status='failed', kind='vault', message='smtp_password: InternalServerError', **fields)
                before = self.stored()
                self.now += 300
                self.assertTrue(self.run_once())
                self.assertEqual((self.reads, self.stored()), ([], before))

    def test_the_runtime_password_is_never_skipped(self):
        self.assertTrue(self.run_once())
        files = {'quadlet/trachuan-server.container': b'[Container]\nSecret=auth_runtime_database_url,type=env,target=X\n'}
        self.assertEqual(self.reconcile.admit(files), ('unreadable', RUNTIME))

    def test_a_missing_public_name_is_a_vault_failure_as_before(self):
        self.absent.add('smtp_password')
        self.assertTrue(self.run_once())
        self.assertTrue(self.reconcile.failed)
        stored = self.stored()
        self.assertEqual((stored['status'], stored['kind'], stored['message']),
                         ('failed', 'vault', 'smtp_password: NotAuthorizedOrNotFound'))


class TraceTest(UnconfiguredFixture, unittest.TestCase):
    def portal_state(self):
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={'auth_admin_portal_db_password': 1}, pending={}, held=False, last_success_at=None)))

    def consumer(self, directory):
        directory.mkdir(parents=True, exist_ok=True)
        server = directory / 'trachuan-server.container'
        text = server.read_text() if server.exists() else '[Container]\n'
        server.write_text(text.replace('[Container]\n', '[Container]\nSecret=server_admin_owner_email,type=mount\n', 1))

    def test_each_portal_trace_turns_absence_into_the_existing_failure(self):
        traces = (
            ('stored version', self.portal_state),
            ('podman password', lambda: self.installed.update(auth_admin_portal_db_password=b'x')),
            ('podman email', lambda: self.installed.update(server_admin_owner_email=b'x')),
            ('podman url', lambda: self.installed.update(auth_admin_portal_database_url=b'x')),
            ('rendered consumer', lambda: self.consumer(self.paths.quadlet)),
            ('bundle consumer', lambda: self.consumer(self.paths.host / 'quadlet')),
            ('marker', lambda: self.marker('portal').write_bytes(b'held\n')),
            ('role', lambda: setattr(self, 'role', b'1\n')))
        for label, arrange in traces:
            with self.subTest(label):
                self.setUp()
                arrange()
                self.assertTrue(self.run_once())
                self.assert_failed('portal', 'auth_admin_portal_db_password: NotAuthorizedOrNotFound')
                self.assertIn('connector: not configured', self.stored()['message'])

    def test_each_connector_trace_turns_absence_into_the_existing_failure(self):
        traces = (
            ('stored version', lambda: (self.paths.state / 'connector-secrets-state.json').write_text(json.dumps(dict(
                versions={TOKEN: 1}, pending={}, held=False, last_success_at=None)))),
            ('podman token', lambda: self.installed.update(cloudflared_tunnel_token=b'x')),
            ('rendered unit', lambda: (self.paths.quadlet / 'trachuan-cloudflared.container').write_text('[Unit]\n')),
            ('marker', lambda: self.marker('connector').write_bytes(b'held\n')))
        for label, arrange in traces:
            with self.subTest(label):
                self.setUp()
                arrange()
                self.assertTrue(self.run_once())
                self.assert_failed('connector', TOKEN + ': NotAuthorizedOrNotFound')
                self.assertIn('portal: not configured', self.stored()['message'])

    def test_the_operator_hold_alone_is_not_a_trace_and_makes_no_run_due(self):
        self.host.holds().set_hold('operator')
        self.assertTrue(self.run_once())
        self.assert_quiet()
        self.now += 300
        self.assertFalse(self.reconcile.due(False))
        self.assertTrue(self.run_once())
        self.assertEqual(self.reads, [])

    def test_a_connector_template_in_the_host_bundle_is_a_trace(self):
        (self.paths.host / 'quadlet' / 'trachuan-cloudflared.container').write_text('[Container]\n')
        self.assertTrue(self.run_once())
        self.assert_failed('connector', TOKEN + ': NotAuthorizedOrNotFound')

    def test_a_unit_declaring_only_the_portal_url_is_a_trace(self):
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text().replace(
            '[Container]\n', '[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n', 1))
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': NotAuthorizedOrNotFound')

    def test_a_dangling_symlink_is_a_trace(self):
        for path in (lambda: self.paths.state / 'portal-secrets-state.json', lambda: self.marker('portal')):
            with self.subTest(path().name):
                self.setUp()
                path().symlink_to(self.paths.root / 'nowhere')
                self.assertTrue(self.run_once())
                self.assert_failed('portal', PORTAL[0] + ': NotAuthorizedOrNotFound')

    def test_the_bundle_templates_alone_leave_both_partitions_untraced(self):
        install(self.paths.quadlet)
        for scope, names in (('portal', PORTAL), ('connector', (TOKEN,))):
            self.assertFalse(partition.traced(self.paths, scope, list(names)))
        self.assertFalse((TEMPLATES / 'trachuan-cloudflared.container').exists())

    def test_a_deploy_hold_makes_the_run_due_and_the_probe_runs(self):
        self.assertTrue(self.run_once())
        self.now += 300
        self.host.hold_helper().set_hold('deploy')
        self.assertTrue(self.run_once())
        self.assertEqual(len(self.reads), PUBLIC + 3)
        self.assertEqual(self.stored()['message'], QUIET)
        self.assertEqual(self.private_files(), [])

    def test_a_trace_is_seen_in_a_run_that_does_not_probe(self):
        self.assertTrue(self.run_once())
        self.now += 300
        self.portal_state()
        self.assertTrue(self.run_once())
        self.assertEqual(self.reads, ['auth_admin_portal_db_password'])
        self.assert_failed('portal', 'auth_admin_portal_db_password: NotAuthorizedOrNotFound')

    def test_a_configured_partition_that_loses_vault_access_fails(self):
        self.provide_portal()
        self.host.holds().set_hold('operator')
        self.assertTrue(self.run_once())
        self.assertEqual(self.private_state('portal').data['versions'], dict.fromkeys(PORTAL, 1))
        self.absent |= set(PORTAL)
        self.now += 3600
        self.assertTrue(self.run_once())
        self.assert_failed('portal', 'auth_admin_portal_db_password: NotAuthorizedOrNotFound')
        self.assertFalse(self.marker('portal').exists())


class PartialTest(UnconfiguredFixture, unittest.TestCase):
    def present(self, name):
        self.absent.discard(name)
        self.values[name] = b'synthetic-present'
        self.versions[name] = 1

    def test_partial_presence_without_a_trace_fails_without_a_marker(self):
        for present, missing in ((PORTAL[1], PORTAL[0]), (PORTAL[0], PORTAL[1])):
            with self.subTest(present):
                self.setUp()
                self.present(present)
                self.assertTrue(self.run_once())
                self.assert_failed('portal', missing + ': NotAuthorizedOrNotFound')
                self.assertEqual(self.private_files(), [])
                self.assertEqual(self.connector_commands(), [])

    def test_a_name_created_and_deleted_again_returns_to_not_configured(self):
        self.present(PORTAL[1])
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': NotAuthorizedOrNotFound')
        self.absent.add(PORTAL[1])
        self.now += 300
        self.assertTrue(self.run_once())
        self.assert_quiet()

    def test_partial_presence_with_a_trace_fails_with_the_marker(self):
        self.present(PORTAL[1])
        self.installed[PORTAL[0]] = b'synthetic-old-password'
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': NotAuthorizedOrNotFound')
        self.assertTrue(self.marker('portal').exists())


class UnprovedTest(UnconfiguredFixture, unittest.TestCase):
    def test_another_vault_answer_fails_without_a_marker_and_is_retried_on_the_next_run(self):
        self.answers[PORTAL[0]] = 'InternalServerError'
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': InternalServerError')
        self.assertEqual(self.private_files(), [])
        self.assertIn('connector: not configured', self.stored()['message'])
        del self.answers[PORTAL[0]]
        self.now += 300
        self.assertFalse(self.reconcile.due(False))
        self.assertTrue(self.run_once())
        self.assertEqual(sorted(self.reads), sorted(PORTAL + (TOKEN,)))
        self.assert_quiet()
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertEqual(self.reads, [])

    def test_an_invalid_vault_value_fails_without_a_marker(self):
        self.absent.discard(PORTAL[0])
        self.values[PORTAL[0]] = b'bad\nvalue'
        self.versions[PORTAL[0]] = 1
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': InvalidPasswordForm')
        self.assertEqual(self.private_files(), [])

    def test_a_podman_check_that_cannot_answer_fails_without_a_marker(self):
        inner = self.host.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['podman', 'secret', 'exists'] and argv[-1] == TOKEN:
                raise CommandError('podman failed', returncode=125)
            return inner(args, input=input, **kwargs)
        self.host.runner = runner
        self.assertTrue(self.run_once())
        self.assert_failed('connector', 'trace check failed: Podman secrets')
        self.assertIn('portal: not configured', self.stored()['message'])
        self.assertEqual(self.private_files(), [])

    def test_a_role_check_that_cannot_answer_fails_without_a_marker(self):
        for answer in (CommandError('psql failed', returncode=2), b'maybe\n'):
            with self.subTest(answer=answer):
                self.setUp()
                self.role = answer
                self.assertTrue(self.run_once())
                self.assert_failed('portal', 'trace check failed: PostgreSQL role')
                self.assertEqual(self.private_files(), [])

    def test_a_failed_trace_check_after_another_vault_answer_reports_the_vault_answer(self):
        self.answers[PORTAL[0]] = 'InternalServerError'
        self.role = CommandError('psql failed', returncode=2)
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': InternalServerError')
        self.assertEqual(self.private_files(), [])

    def test_an_unreadable_unit_directory_is_a_trace(self):
        shutil.rmtree(self.paths.host / 'quadlet')
        (self.paths.host / 'quadlet').write_text('not a directory')
        self.assertTrue(self.run_once())
        self.assert_failed('portal', PORTAL[0] + ': NotAuthorizedOrNotFound')

    def test_a_stop_during_the_probe_propagates_and_creates_nothing(self):
        self.addCleanup(lambda: setattr(stop, 'flag', False))
        inner = self.host.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if len(argv) > 2 and Path(argv[2]).name == 'deploy_vault.py' and argv[-1] == PORTAL[1]:
                stop.request()
            return inner(args, input=input, **kwargs)
        self.host.runner = runner
        with self.assertRaises(StopRequested):
            self.run_once()
        self.assertEqual(self.private_files(), [])
        self.assertEqual(self.connector_commands(), [])


class FirstConfigurationTest(UnconfiguredFixture, unittest.TestCase):
    def test_the_first_probe_that_finds_the_names_provisions_as_before(self):
        self.assertTrue(self.run_once())
        self.provide_portal()
        self.host.holds().set_hold('operator')
        self.now += 3600
        self.assertTrue(self.run_once())
        self.assertEqual(self.provisioned, [True])
        self.assertEqual(self.private_state('portal').data['versions'], dict.fromkeys(PORTAL, 1))
        for name in HELD[:3]:
            self.assertIn(name, self.installed)
        self.assertFalse(self.marker('portal').exists())
        stored = self.stored()
        self.assertEqual((stored['status'], stored['message']),
                         ('current', 'Vault secrets reconciled; connector: not configured'))

    def test_without_the_operator_hold_the_first_configuration_fails_as_before(self):
        self.provide_portal()
        self.assertTrue(self.run_once())
        self.assert_failed('portal', 'provisioning: OperatorHoldRequired')
        self.assertTrue(self.marker('portal').exists())
        self.host.holds().set_hold('operator')
        self.now += 300
        self.assertTrue(self.run_once())
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.stored()['status'], 'current')


class PresentTest(unittest.TestCase):
    def test_a_path_that_cannot_be_inspected_counts_as_present(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'file').write_text('x')
            self.assertFalse(partition.present(root / 'missing'))
            self.assertTrue(partition.present(root / 'file' / 'below'))
            with mock.patch('updater.deploy_secrets_partition.os.lstat', side_effect=PermissionError('denied')):
                self.assertTrue(partition.present(root / 'missing'))


class UpdaterShapeTest(ForwardFixture, unittest.TestCase):
    def setUp(self):
        self.vault = []
        super().setUp()
        install(self.paths.host / 'quadlet')
        self.app.rules['secrets'].extend(PRIVATE)

    def runner_with_fault(self, args, input=None, **kwargs):
        argv = fake_argv(args)
        if len(argv) > 2 and Path(argv[2]).name == 'deploy_vault.py':
            self.vault.append(argv[-1])
            if argv[-1] in PRIVATE:
                self.secret_calls.append((argv, input, kwargs))
                raise CommandError('synthetic', code='NotAuthorizedOrNotFound')
        if 'psql' in argv and input is not None and b'pg_roles' in input and b'auth_admin_portal' in input:
            return b'0\n'
        return super().runner_with_fault(args, input=input, **kwargs)

    def age(self, seconds):
        path = self.paths.state / 'secrets-state.json'
        data = json.loads(path.read_bytes())
        stamp = datetime.fromtimestamp(datetime.now(timezone.utc).timestamp() - seconds, timezone.utc)
        data['last_success_at'] = stamp.isoformat(timespec='seconds').replace('+00:00', 'Z')
        path.write_text(json.dumps(data))

    def test_the_updater_on_the_production_shape_stays_quiet_and_reads_vault_hourly(self):
        for label, arrange, reads in (('first', None, PUBLIC + 3), ('second', None, 0), ('third', None, 0),
                                      ('an hour later', lambda: self.age(3700), PUBLIC + 3)):
            with self.subTest(label):
                if arrange:
                    arrange()
                self.vault.clear()
                self.secret_calls.clear()
                self.assertEqual(self.app.run(), 0)
                self.assertEqual(len(self.vault), reads)
                self.assertNotIn(RUNTIME, self.vault)
                self.assertIn(self.result()['status'], ('ok', 'current'))
                stored = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
                self.assertEqual((stored['status'], stored['message']), ('current', QUIET))
                self.assertEqual(stored['unconfigured'], ['portal', 'connector'])
                self.assertEqual([args for args, _, _ in self.secret_calls
                                  if any('trachuan-cloudflared' in str(word) for word in args)], [])
                for name in ('portal-secret-hold', 'connector-secret-hold'):
                    self.assertFalse((self.paths.holds_state / 'holds' / name).exists())
                for name in ('portal-secrets-state.json', 'connector-secrets-state.json'):
                    self.assertFalse((self.paths.state / name).exists())
                self.assertFalse(self.paths.hold.exists())


if __name__ == '__main__':
    unittest.main()
