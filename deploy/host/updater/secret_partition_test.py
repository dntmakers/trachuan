import json
import unittest
from unittest import mock

from updater.deploy_io import CommandError, StopRequested, interrupted, stop
from updater.deploy_state import State
from updater.deploy_secret_scope import close_ingress, partition_public, public_pending
from updater.deploy_secrets import Secrets
from updater.deploy_secrets_work import public_work
from updater.portal_marker_test import PortalFixture
from updater.reopen_gate_test import Enabling
from updater.reopen_report_test import ReportFixture
from updater.reopen_forward_test import ForwardFixture
from updater.test_user_support import fake_argv


def creates(calls):
    return [args for args, _, _ in calls if args[:3] == ['podman', 'secret', 'create']]


class CloseOrderTest(unittest.TestCase):
    def setUp(self):
        patch = mock.patch('updater.deploy_ingress_edges.record_first', return_value=('legacy', None))
        patch.start()
        self.addCleanup(patch.stop)

    def test_ingress_is_held_before_the_edges_are_cancelled(self):
        host = mock.Mock()
        host.closes = 0
        host.cancel_edge.side_effect = lambda: setattr(host, 'proven', True)
        close_ingress(host)
        self.assertEqual([call[0] for call in host.method_calls if not call[0].startswith('paths')], ['hold', 'cancel_edge'])

    def test_a_failed_hold_still_cancels_the_edges(self):
        host = mock.Mock()
        host.closes = 0
        host.hold.side_effect = OSError('hold unavailable')
        host.cancel_edge.side_effect = lambda: setattr(host, 'proven', True)
        close_ingress(host)
        host.cancel_edge.assert_called_once_with()


class HoldFirstTest(ForwardFixture, unittest.TestCase):
    def watch(self):
        events = []
        inner = self.app.host.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', 'stop'] and 'trachuan-caddy.service' in argv:
                events.append('stop')
            if argv[:3] == ['systemctl', '--user', 'start'] and 'trachuan-caddy.service' in argv:
                events.append('start')
            if argv[:3] == ['podman', 'secret', 'create']:
                events.append('create')
            return inner(args, input=input, **kwargs)
        self.app.host.runner = runner
        real = self.app.host.hold

        def hold():
            events.append('hold')
            return real()
        patch = mock.patch.object(self.app.host, 'hold', side_effect=hold)
        patch.start()
        self.addCleanup(patch.stop)
        return events

    def test_a_public_rotation_holds_before_the_first_caddy_stop_and_the_first_secret_create(self):
        events = self.watch()
        self.fix_with_a_new_version()
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(events[0], 'hold')
        self.assertLess(events.index('hold'), events.index('stop'))
        self.assertLess(events.index('hold'), events.index('create'))

    def test_a_failed_reopen_holds_before_it_cancels_the_edges(self):
        self.break_with_a_new_version()
        events = self.watch()
        real = self.app.host.cancel_edge

        def cancel():
            events.append('cancel_edge')
            return real()
        with mock.patch.object(self.app.host, 'cancel_edge', side_effect=cancel):
            self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        after = events[events.index('start'):]
        self.assertLess(after.index('hold'), after.index('cancel_edge'))


class RotationGateTest(ForwardFixture, unittest.TestCase):
    def drift(self):
        helper = self.paths.libexec / 'ingress-hold.py'
        original = helper.read_bytes()
        helper.write_bytes(original + b'\n')
        return helper, original

    def test_a_public_rotation_is_withheld_while_the_gate_would_refuse_the_restart(self):
        helper, original = self.drift()
        before = self.installed['google_client_secret']
        self.fix_with_a_new_version()
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(creates(self.secret_calls), [])
        self.assertEqual(self.installed['google_client_secret'], before)
        self.assertFalse(any('trachuan-caddy.service' in args and args[2] == 'stop' for args in self.restarts()))
        self.assertFalse(self.paths.hold.exists())
        stored = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual(stored['status'], 'failed')
        self.assertIn('helper', stored['message'])
        helper.write_bytes(original)
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.installed['google_client_secret'], b'synthetic-fixed-value')

    def test_a_withheld_rotation_keeps_an_existing_pending_record(self):
        self.drift()
        self.fix_with_a_new_version()
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions=dict(self.versions), pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.secret_state().data['pending'], {'google_client_secret': 2})
        self.assertTrue(self.paths.hold.exists())


class PortalRotationGateTest(PortalFixture, unittest.TestCase):
    def test_a_public_portal_rotation_is_withheld_while_the_gate_would_refuse_the_restart(self):
        self.settle(consumed=True)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(creates(self.secret_calls), [])
        self.assertEqual(self.caddy_events(), [])
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertIn('helper', json.loads(self.paths.result.with_name('secrets.json').read_bytes())['message'])


class ExecutorRotationTest(PortalFixture, unittest.TestCase):
    def test_a_rotation_without_an_intent_does_not_ask_the_gate(self):
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        work = self.reconcile.plan({'google_client_secret': (2, b'synthetic-rotated')})
        self.assertTrue(public_work(self.reconcile, work))
        self.assertEqual(len(creates(self.secret_calls)), 1)


class ClassificationTest(PortalFixture, unittest.TestCase):
    def pend(self, name='google_client_secret'):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={name: 2}, held=False, last_success_at=None)))

    def failing(self, error):
        self.host.installed_candidate = mock.Mock(side_effect=error)

    def test_a_command_error_while_classifying_pending_secrets_holds_ingress(self):
        self.pend()
        self.failing(CommandError('cosign failed'))
        self.assertTrue(public_pending(self.paths, self.host, self.rules))
        self.assertTrue(self.paths.hold.exists())

    def test_any_error_while_classifying_pending_secrets_holds_ingress(self):
        for error in (RuntimeError('unexpected'), KeyError('files'), TypeError('shape')):
            with self.subTest(type(error).__name__):
                self.paths.hold.unlink(missing_ok=True)
                self.pend()
                self.failing(error)
                self.assertTrue(public_pending(self.paths, self.host, self.rules))
                self.assertTrue(self.paths.hold.exists())

    def test_an_unclassifiable_portal_partition_is_public_and_a_connector_partition_is_not(self):
        self.failing(CommandError('cosign failed'))
        self.assertTrue(partition_public(self.host, self.paths.quadlet, {'x'}, ['x'], 'portal'))
        self.assertFalse(partition_public(self.host, self.paths.quadlet, {'x'}, ['x'], 'connector'))
        self.assertTrue(partition_public(self.host, self.paths.quadlet, None, ['x'], 'portal'))

    def test_an_interrupt_while_classifying_still_propagates(self):
        cancelled = CommandError('cancelled')
        cancelled.__cause__ = InterruptedError('stop')
        self.addCleanup(lambda: setattr(stop, 'flag', False))
        for error in (StopRequested('updater interrupted'), InterruptedError('stop'), cancelled):
            with self.subTest(type(error).__name__):
                stop.request()
                self.failing(error)
                with self.assertRaises(type(error)):
                    partition_public(self.host, self.paths.quadlet, {'x'}, ['x'], 'portal')

    def test_the_failure_handler_closes_ingress_when_the_classification_fails(self):
        self.failing(CommandError('cosign failed'))
        self.reconcile.secure_ingress({'google_client_secret'})
        self.assertTrue(self.paths.hold.exists())

    def test_a_private_portal_rotation_that_cannot_be_classified_is_withheld_without_closing_ingress(self):
        self.settle(consumed=False)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        self.failing(CommandError('cosign failed'))
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(creates(self.secret_calls), [])
        self.assertEqual(self.caddy_events(), [])
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertEqual(self.secrets_status(), 'failed')

    def test_a_rotation_that_cannot_be_classified_is_withheld(self):
        self.changed()
        self.failing(CommandError('cosign failed'))
        self.secret_calls.clear()
        self.assertFalse(self.reconcile.run(force=True) and not self.reconcile.failed)
        self.assertEqual(creates(self.secret_calls), [])
        self.assertEqual(self.caddy_events(), [])


class AbsentSecretTest(PortalFixture, unittest.TestCase):
    def want_token(self):
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.render_connector()
        self.vault_error = 'cloudflared_tunnel_token'

    def test_a_wanted_token_absent_from_vault_and_podman_engages_the_connector_partition(self):
        self.want_token()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('connector').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))
        self.assertEqual(self.caddy_events(), [])
        self.assertFalse(self.paths.hold.exists())

    def test_a_wanted_token_present_in_podman_does_not_engage_the_partition(self):
        self.want_token()
        self.installed['cloudflared_tunnel_token'] = b'synthetic-token'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.marker('connector').exists())
        self.assertEqual(self.connector_stops(), [])

    def test_a_partial_portal_without_a_trace_fails_without_engaging_the_partition(self):
        self.portal(consumed=False)
        self.render_connector()
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.secrets_status(), 'failed')
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.connector_stops(), [])
        self.assertFalse(self.paths.hold.exists())

    def test_a_partial_portal_with_a_podman_trace_engages_the_partition(self):
        self.portal(consumed=False)
        self.render_connector()
        self.installed['server_admin_owner_email'] = b'owner@example.test'
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))
        self.assertFalse(self.paths.hold.exists())

    def test_an_unknown_podman_state_engages_the_partition(self):
        self.want_token()
        self.installed['cloudflared_tunnel_token'] = b'synthetic-token'
        real = Secrets.exists

        def exists(secrets, name):
            if name == 'cloudflared_tunnel_token':
                raise CommandError('podman failed', returncode=125)
            return real(secrets, name)
        with mock.patch.object(Secrets, 'exists', autospec=True, side_effect=exists):
            self.reconcile.run(force=True)
        self.assertTrue(self.marker('connector').exists())


class AbsentCheckTest(PortalFixture, unittest.TestCase):
    def test_a_missing_derived_url_engages_the_portal_partition(self):
        self.settle(consumed=False)
        del self.installed['auth_admin_portal_database_url']
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())

    def test_a_stop_while_checking_presence_propagates_and_engages_nothing(self):
        self.settle(consumed=False)
        self.render_connector()
        self.vault_error = 'auth_admin_portal_db_password'
        self.addCleanup(lambda: setattr(stop, 'flag', False))
        inner = self.host.runner

        def runner(args, input=None, **kwargs):
            if fake_argv(args)[:3] == ['podman', 'secret', 'exists']:
                stop.request()
            return inner(args, input=input, **kwargs)
        self.host.runner = runner
        with self.assertRaises(StopRequested):
            self.reconcile.run(force=True)
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(any(kwargs.get('cancel') for kwargs in self.connector_stops()))


class StopDuringFetchTest(PortalFixture, unittest.TestCase):
    def test_a_stop_while_fetching_a_settled_partition_engages_nothing(self):
        self.settle()
        self.render_connector()
        self.addCleanup(lambda: setattr(stop, 'flag', False))
        real = self.reconcile.fetch

        def fetch(name):
            if name == 'auth_admin_portal_db_password':
                stop.request()
                raise StopRequested('updater interrupted')
            return real(name)
        with mock.patch.object(self.reconcile, 'fetch', side_effect=fetch):
            with self.assertRaises(StopRequested):
                self.reconcile.run()
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(any(kwargs.get('cancel') for kwargs in self.connector_stops()))


class WithheldReconcileTest(PortalFixture, unittest.TestCase):
    def rotate(self):
        self.settle(consumed=True)
        portal = ('auth_admin_portal_db_password', 'server_admin_owner_email')
        self.reconcile.data['versions'] = {k: v for k, v in self.versions.items() if k not in portal}
        self.reconcile.storage.save()
        self.versions['google_client_secret'] = 2
        self.secret_calls.clear()

    def stored(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def test_a_withheld_rotation_does_not_skip_the_private_partitions(self):
        self.rotate()
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['status'], 'failed')
        self.assertIn('rotation withheld: updater state: helper', self.stored()['message'])
        self.assertIn('portal: ', self.stored()['message'])

    def test_every_state_that_withholds_a_public_rotation_makes_the_run_due(self):
        portal = self.paths.state / 'portal-secrets-state.json'
        pending = json.dumps(dict(versions={}, pending={'auth_admin_portal_db_password': 2}, held=False, last_success_at=None))

        def public_record():
            self.reconcile.data['pending'] = {'google_client_secret': 2}
            self.reconcile.storage.save()
        for name, arrange, withholds in (
                ('public record', public_record, True),
                ('portal record', lambda: portal.write_text(pending), None),
                ('unreadable portal record', lambda: portal.write_text('garbage'), None),
                ('missing portal record', lambda: portal.unlink(), None)):
            with self.subTest(name):
                self.setUp()
                self.settle(consumed=True)
                self.assertFalse(self.reconcile.due(False))
                helper = self.paths.libexec / 'ingress-hold.py'
                helper.write_bytes(helper.read_bytes() + b'\n')
                arrange()
                found = public_pending(self.paths, self.host, self.rules)
                if withholds is not None:
                    self.assertEqual(found, withholds)
                if found:
                    self.assertTrue(self.reconcile.due(False))

    def test_a_withheld_rotation_with_a_private_failure_is_failed_not_skipped(self):
        self.rotate()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['status'], 'failed')

    def test_owner_withheld_rotation_survives_private_failure_and_retries_after_recovery(self):
        self.rotate()
        self.values['google_client_secret'] = b'synthetic-rotated-public'
        restore = self.paths.holds_state / 'restore-hold'
        restore.write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['status'], 'failed')
        self.assertIn('portal: ', self.stored()['message'])
        self.assertIn('rotation withheld: ingress closed (hold)', self.stored()['message'])
        self.reconcile = Secrets(self.state, self.host, self.rules, clock=lambda: 10000)
        fetch = self.reconcile.fetch
        with mock.patch.object(self.reconcile, 'fetch', wraps=fetch) as calls:
            self.assertTrue(self.reconcile.run())
            self.assertNotIn('google_client_secret', [call.args[0] for call in calls.call_args_list])
            self.assertIn('portal: ', self.stored()['message'])
            self.assertIn('rotation withheld: ingress closed (hold)', self.stored()['message'])
            self.vault_error = None
            calls.reset_mock()
            self.assertTrue(self.reconcile.run())
            self.assertNotIn('google_client_secret', [call.args[0] for call in calls.call_args_list])
            self.assertEqual(self.stored()['status'], 'skipped')
            self.assertIn('rotation withheld: ingress closed (hold)', self.stored()['message'])
            restore.unlink()
            calls.reset_mock()
            self.assertTrue(self.reconcile.run())
            self.assertIn('google_client_secret', [call.args[0] for call in calls.call_args_list])
            self.assertEqual(self.installed['google_client_secret'], self.values['google_client_secret'])
            self.assertNotEqual(self.stored()['status'], 'failed')

    def test_hourly_public_probe_is_not_repeated_while_private_failure_persists(self):
        self.rotate()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        last_success = self.reconcile.data['last_success_at']
        self.reconcile.clock = lambda: 13600
        fetch = self.reconcile.fetch
        with mock.patch.object(self.reconcile, 'fetch', wraps=fetch) as calls:
            self.assertTrue(self.reconcile.run())
            self.assertIn('google_client_secret', [call.args[0] for call in calls.call_args_list])
            checked = self.stored()['withheld_checked_at']
            self.assertEqual(self.reconcile.data['last_success_at'], last_success)
            resumed = Secrets(self.state, self.host, self.rules, clock=lambda: 13600)
            self.assertFalse(resumed.due(False))
            calls.reset_mock()
            self.assertTrue(self.reconcile.run())
            self.assertNotIn('google_client_secret', [call.args[0] for call in calls.call_args_list])
            self.assertEqual(self.stored()['withheld_checked_at'], checked)
            self.assertIn('portal: ', self.stored()['message'])
            self.assertIn('rotation withheld: ingress closed (hold)', self.stored()['message'])
            self.reconcile.clock = lambda: 17200
            calls.reset_mock()
            self.assertTrue(self.reconcile.run())
            self.assertIn('google_client_secret', [call.args[0] for call in calls.call_args_list])

    def test_an_invalid_or_future_probe_timestamp_does_not_delay_a_due_run(self):
        self.rotate()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.reconcile.clock = lambda: 13600
        path = self.paths.result.with_name('secrets.json')
        for checked in ('not-a-time', '2099-01-01T00:00:00Z', None):
            with self.subTest(checked=checked):
                value = self.stored()
                value['withheld_checked_at'] = checked
                path.write_text(json.dumps(value))
                self.assertTrue(self.reconcile.due(False))

    def test_a_missing_public_success_remains_due_after_a_withheld_probe(self):
        self.rotate()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.reconcile.data['last_success_at'] = None
        self.reconcile.storage.save()
        self.assertTrue(self.reconcile.due(False))

    def test_owner_hold_can_clear_before_private_recovery(self):
        self.rotate()
        self.values['google_client_secret'] = b'synthetic-rotated-public'
        restore = self.paths.holds_state / 'restore-hold'
        restore.write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        restore.unlink()
        self.assertTrue(self.reconcile.run())
        self.assertIn('portal: ', self.stored()['message'])
        self.assertIn('rotation withheld: ingress closed (hold)', self.stored()['message'])
        self.assertNotEqual(self.installed['google_client_secret'], self.values['google_client_secret'])
        self.vault_error = None
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['status'], 'skipped')
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.installed['google_client_secret'], self.values['google_client_secret'])

    def test_a_withheld_rotation_with_a_pending_record_fails_and_says_so(self):
        self.rotate()
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['status'], 'failed')
        self.assertIn('secret replacement pending', self.stored()['message'])
        self.assertTrue(self.paths.hold.exists())

    def test_a_withheld_rotation_with_a_consumed_portal_pending_record_fails_and_says_so(self):
        self.rotate()
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 2}, held=False, last_success_at=None)))
        self.assertFalse(self.reconcile.run(force=True))
        self.assertIn('secret replacement pending', self.stored()['message'])
        self.assertTrue(self.paths.hold.exists())

    def pending_portal_only(self):
        self.settle(consumed=True)
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1},
            pending={'auth_admin_portal_db_password': 2}, held=False, last_success_at=None)))
        self.secret_calls.clear()

    def test_a_consumed_portal_rotation_withheld_while_the_public_partition_is_current_does_not_proceed(self):
        self.pending_portal_only()
        self.assertFalse(self.reconcile.run(force=True))
        self.assertIn('secret replacement pending', self.stored()['message'])
        self.assertTrue(self.paths.hold.exists())

    def test_a_vault_failure_with_a_public_portal_record_pending_does_not_proceed_and_closes_ingress(self):
        self.pending_portal_only()
        self.vault_error = 'google_client_secret'
        self.assertTrue(public_pending(self.paths, self.host, self.rules))
        self.paths.hold.unlink(missing_ok=True)
        self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['kind'], 'vault')
        self.assertTrue(self.paths.hold.exists())

    def test_a_pending_portal_record_makes_an_unforced_run_due_and_it_does_not_proceed(self):
        self.pending_portal_only()
        self.assertTrue(self.reconcile.due(False))
        self.assertFalse(self.reconcile.run())
        self.assertIn('secret replacement pending', self.stored()['message'])

    def test_an_owner_held_withheld_rotation_alone_is_skipped(self):
        self.rotate()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['status'], 'skipped')


class PartitionInterruptTest(PortalFixture, unittest.TestCase):
    def test_every_interrupt_form_while_classifying_a_pending_portal_closes_ingress(self):
        self.portal(consumed=True)
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        cancelled = CommandError('cancelled')
        cancelled.__cause__ = InterruptedError('stop')
        for error in (StopRequested('updater interrupted'), InterruptedError('stop'), cancelled):
            with self.subTest(type(error).__name__):
                self.paths.hold.unlink(missing_ok=True)
                self.host.installed_candidate = mock.Mock(side_effect=error)
                with self.assertRaises((StopRequested, InterruptedError, CommandError)) as caught:
                    self.reconcile.run(force=True)
                self.assertTrue(interrupted(caught.exception))
                self.assertTrue(self.paths.hold.exists())


class EngageClosersTest(PortalFixture, unittest.TestCase):
    def test_every_closer_runs_and_a_late_interrupt_is_raised_after_a_plain_failure(self):
        self.portal(consumed=False)
        self.render_connector()
        self.installed['server_admin_owner_email'] = b'owner@example.test'
        self.vault_error = 'auth_admin_portal_db_password'
        with mock.patch('updater.deploy_host.HostHolds.set_private', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(StopRequested):
                self.reconcile.run(force=True)
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))


class WithheldReportFixture(ReportFixture):
    def secrets_json(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def withheld_run(self):
        self.fix_with_a_new_version()
        self.secret_calls.clear()
        return self.app.run()

    def assert_nothing_rotated(self, edges_kept=True):
        self.assertEqual(creates(self.secret_calls), [])
        if edges_kept:
            self.assertFalse(any('trachuan-caddy.service' in args and args[2] == 'stop' for args in self.restarts()))


class ConsumedPortalPendingActivationTest(WithheldReportFixture, unittest.TestCase):
    activated = False

    def test_an_activation_cannot_start_caddy_while_a_consumed_portal_secret_is_pending(self):
        self.portal(consumed=True)
        names = ('auth_admin_portal_db_password', 'server_admin_owner_email')
        self.app.rules['secrets'].extend(names)
        for name in names:
            self.installed[name] = self.values[name]
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 2}, held=False, last_success_at=None)))
        patch = mock.patch('updater.deploy_host.Host.provision_admin_portal')
        patch.start()
        self.addCleanup(patch.stop)
        self.vault_error = 'auth_admin_portal_db_password'
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual([args for args in self.restarts() if 'trachuan-caddy.service' in args and args[2] == 'start'], [])
        self.assertEqual(State(self.state.path).data['active'], self.old.hash)


class WithheldRotationReportTest(WithheldReportFixture, unittest.TestCase):
    def test_a_restore_hold_withholds_with_a_warning_and_the_run_exits_0(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(self.withheld_run(), 0)
        self.assert_nothing_rotated(edges_kept=False)
        self.assertNotEqual(self.result()['status'], 'failed')
        self.assertEqual(self.secrets_json()['status'], 'skipped')
        self.assertIn('hold', self.secrets_json()['message'])
        self.assertIn('ingress stays closed: hold', [line['message'] for line in self.warnings()])

    def test_the_updaters_own_broken_state_fails_the_run_and_the_result_agrees(self):
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertEqual(self.withheld_run(), 1)
        self.assert_nothing_rotated()
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))
        self.assertIn('rotation withheld: updater state: helper', self.result()['message'])
        self.assertNotIn('ingress stays closed', self.result()['message'])
        self.assertEqual(self.secrets_json()['status'], 'failed')
        self.assertEqual(self.secrets_json()['message'], 'rotation withheld: updater state: helper')


class WithheldEnabledReportTest(Enabling, WithheldReportFixture, unittest.TestCase):
    def test_an_enabled_projection_withholds_with_a_warning_and_the_run_exits_0(self):
        self.enable()
        self.assertEqual(self.withheld_run(), 0)
        self.assert_nothing_rotated(edges_kept=False)
        self.assertNotEqual(self.result()['status'], 'failed')
        self.assertIn('ingress stays closed: enabled', [line['message'] for line in self.warnings()])


class WithheldPortalReportTest(WithheldReportFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.portal(consumed=True)
        names = ('auth_admin_portal_db_password', 'server_admin_owner_email')
        self.app.rules['secrets'].extend(names)
        for name in names:
            self.installed[name] = self.values[name]
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions=dict.fromkeys(names, 1), pending={}, held=False, last_success_at=None)))
        patch = mock.patch('updater.deploy_host.Host.provision_admin_portal')
        patch.start()
        self.addCleanup(patch.stop)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        self.secret_calls.clear()

    def test_a_public_portal_rotation_withheld_by_broken_state_fails_the_run(self):
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertEqual(self.app.run(), 1)
        self.assert_nothing_rotated()
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))
        self.assertEqual(self.private_state('portal').data['pending'], {})

    def test_a_public_portal_rotation_withheld_by_another_owner_warns_and_exits_0(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(self.app.run(), 0)
        self.assert_nothing_rotated(edges_kept=False)
        self.assertIn('ingress stays closed: hold', [line['message'] for line in self.warnings()])


class ProvisioningFlagTest(PortalFixture, unittest.TestCase):
    def rotate(self):
        self.settle(consumed=False)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2

    def test_the_flag_is_set_only_while_the_provisioner_runs(self):
        self.rotate()
        seen = []
        patch = mock.patch.object(self.host, 'provision_admin_portal',
                                  side_effect=lambda allowed: seen.append(self.reconcile.provisioning))
        patch.start()
        self.addCleanup(patch.stop)
        self.assertFalse(self.reconcile.provisioning)
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(seen, [True])
        self.assertFalse(self.reconcile.provisioning)

    def test_a_provisioning_failure_engages_the_partition_and_the_flag_does_not_outlive_the_run(self):
        self.settle()
        self.provision_error = CommandError('synthetic')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertFalse(self.reconcile.provisioning)

    def test_the_flag_never_engages_the_next_partition(self):
        self.settle()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.installed['cloudflared_tunnel_token'] = b'synthetic-token'
        self.render_connector()
        self.provision_error = CommandError('synthetic')
        self.vault_error = 'cloudflared_tunnel_token'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertFalse(self.marker('connector').exists())


if __name__ == '__main__':
    unittest.main()
