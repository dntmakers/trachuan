import json
import unittest
from unittest import mock

from updater.deploy_io import CommandError
from updater.deploy_result import Result
from updater.secrets_ready_test import ReadyFixture
from updater.test_user_support import fake_argv


class PortalFixture(ReadyFixture):
    def settle(self, consumed=True):
        self.portal(consumed=consumed)
        names = {'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1}
        self.installed['auth_admin_portal_db_password'] = self.values['auth_admin_portal_db_password']
        self.installed['server_admin_owner_email'] = self.values['server_admin_owner_email']
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions=names, pending={}, held=False, last_success_at=None)))
        self.reconcile.data['versions'] = {k: v for k, v in self.versions.items() if k not in names}
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.reconcile.storage.save()
        self.secret_calls.clear()

    def render_connector(self):
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')

    def caddy_events(self):
        return [args[2] for args in self.restarts() if 'trachuan-caddy.service' in args and args[2] in ('start', 'stop')]

    def connector_stops(self):
        return [kwargs for args, _, kwargs in self.secret_calls
                if args[:4] == ['systemctl', '--user', 'stop', 'trachuan-cloudflared.service']]

    def failing(self, unit, action='start'):
        runner = self.host.runner

        def wrapped(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', action] and 'trachuan-' + unit + '.service' in argv:
                raise CommandError('synthetic failure')
            return runner(args, input=input, **kwargs)
        self.host.runner = wrapped


class MarkerOnlyTest(PortalFixture, unittest.TestCase):
    def test_marker_only_without_deploy_hold(self):
        self.settle()
        self.marker('portal').write_bytes(b'held\n')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_events(), [])
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(any('trachuan-server.service' in args and 'start' in args for args in self.restarts()))

    def test_unchanged_provision_failure_then_success(self):
        self.settle()
        self.provision_error = CommandError('synthetic')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_events(), [])
        self.provision_error = None
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_events(), [])
        self.assertEqual(self.result()['status'], 'current')

    def test_provision_failure_connector_running(self):
        self.settle()
        self.render_connector()
        self.provision_error = CommandError('synthetic')
        self.reconcile.run(force=True)
        self.assertTrue(self.marker('portal').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))
        self.assertEqual(self.caddy_events(), [])

    def test_recreate_failure_after_marker_only_provisioning(self):
        self.settle()
        self.marker('portal').write_bytes(b'held\n')
        self.failing('server')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_events(), [])

    def test_a_recreate_failure_after_provisioning_a_rotation_is_public_and_not_a_provisioning_failure(self):
        self.portal(consumed=True)
        self.failing('server')
        self.reconcile.run(force=True)
        self.assertTrue(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())
        self.assertNotIn('start', self.caddy_events())
        self.assertNotIn('provisioning', self.result()['message'])
        self.assertTrue(self.marker('portal').exists())

    def test_recreate_holds_ingress_before_it_stops_caddy(self):
        events = []
        runner = self.host.runner

        def wrapped(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', 'stop'] and 'trachuan-caddy.service' in argv:
                events.append('stop')
            return runner(args, input=input, **kwargs)
        self.host.runner = wrapped
        with mock.patch.object(self.host, 'hold', side_effect=lambda: events.append('hold')):
            self.reconcile.recreate({'server'})
        self.assertEqual(events[:2], ['hold', 'stop'])

    def test_a_rotation_with_an_intent_recreates_under_the_hold(self):
        self.portal(consumed=True)
        with mock.patch.object(type(self.reconcile), 'recreate') as recreate:
            self.reconcile.run(force=True)
        self.assertTrue(recreate.called)
        self.assertTrue(all(call.args[1] is True for call in recreate.call_args_list))

    def test_an_empty_recreate_neither_holds_nor_stops(self):
        with mock.patch.object(self.host, 'hold') as hold:
            self.reconcile.recreate(set())
        hold.assert_not_called()
        self.assertEqual(self.caddy_events(), [])


class QuietFailureTest(PortalFixture, unittest.TestCase):
    def test_a_portal_fetch_failure_with_nothing_pending_sets_no_marker_and_stops_nothing(self):
        self.settle()
        self.render_connector()
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.secrets_status(), 'failed')
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.connector_stops(), [])
        self.assertEqual(self.caddy_events(), [])
        self.assertFalse(self.paths.hold.exists())

    def test_a_connector_fetch_failure_with_nothing_pending_sets_no_marker_and_stops_nothing(self):
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.installed['cloudflared_tunnel_token'] = b'synthetic-token'
        self.render_connector()
        self.vault_error = 'cloudflared_tunnel_token'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.secrets_status(), 'failed')
        self.assertFalse(self.marker('connector').exists())
        self.assertEqual(self.connector_stops(), [])
        self.assertEqual(self.caddy_events(), [])

    def test_a_verify_failure_sets_the_marker_and_stops_cloudflared(self):
        self.settle(consumed=False)
        self.render_connector()
        self.marker('portal').write_bytes(b'held\n')
        with mock.patch.object(self.host, 'verify_connector', side_effect=ValueError('synthetic')):
            self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))
        self.assertEqual(self.caddy_events(), [])
        self.assertFalse(self.paths.hold.exists())


class EngagedFailureTest(PortalFixture, unittest.TestCase):
    def pend(self, names):
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={name: 1 for name in names}, held=False, last_success_at=None)))

    def test_a_pending_record_without_a_marker_still_engages_the_failure(self):
        self.settle(consumed=False)
        self.render_connector()
        self.pend(['auth_admin_portal_db_password'])
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))
        self.assertFalse(self.paths.hold.exists())

    def test_an_unreadable_portal_record_engages_the_failure_even_when_private(self):
        self.portal(consumed=False)
        self.render_connector()
        (self.paths.state / 'portal-secrets-state.json').write_text('{')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))

    def test_the_pending_names_alone_decide_whether_a_failure_is_public(self):
        self.settle(consumed=True)
        self.pend(['server_admin_owner_email'])
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_events(), [])


class UnreadablePortalStateTest(PortalFixture, unittest.TestCase):
    def test_an_unreadable_portal_state_is_public_when_the_server_consumes_it(self):
        self.portal(consumed=True)
        (self.paths.state / 'portal-secrets-state.json').write_text('{')
        self.assertFalse(self.reconcile.run(force=True) and not self.reconcile.failed)
        self.assertTrue(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())
        self.assertIn('stop', self.caddy_events())

    def test_an_unreadable_portal_state_stays_private_when_nothing_consumes_it(self):
        self.portal(consumed=False)
        (self.paths.state / 'portal-secrets-state.json').write_text('{')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())


class RotationConnectorStopTest(PortalFixture, unittest.TestCase):
    def test_connector_stop_failure_during_consumed_rotation(self):
        self.portal(consumed=True)
        self.render_connector()
        names = {k: v for k, v in self.versions.items() if not k.startswith(('auth_admin', 'server_admin'))}
        self.reconcile.data['versions'] = names
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.reconcile.storage.save()
        runner = self.host.runner

        def wrapped(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:4] == ['systemctl', '--user', 'stop', 'trachuan-cloudflared.service'] and not kwargs.get('cancel'):
                raise CommandError('synthetic connector stop failure')
            return runner(args, input=input, **kwargs)
        self.host.runner = wrapped
        self.secret_calls.clear()
        self.assertFalse(self.reconcile.run(force=True))
        self.assertTrue(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(self.marker('portal').exists())
        self.assertTrue(any(kwargs.get('cancel') for kwargs in self.connector_stops()))
        self.assertNotIn('start', self.caddy_events())
        self.assertEqual(set(self.private_state('portal').data['pending']),
                         {'auth_admin_portal_db_password', 'server_admin_owner_email'})


class NotDueResultTest(PortalFixture, unittest.TestCase):
    def stored(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def test_a_not_due_run_never_replaces_or_clears_a_stored_vault_failure(self):
        self.settle(consumed=False)
        self.vault_error = 'google_client_secret'
        self.reconcile.data['versions'].pop('google_client_secret')
        self.reconcile.run(force=True)
        failure = self.stored()
        self.assertEqual(failure['status'], 'failed')
        self.assertTrue(failure['message'].startswith('google_client_secret'))
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.reconcile.storage.save()
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['message'], failure['message'])
        self.vault_error = None
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['status'], 'failed')
        self.assertEqual(self.stored()['message'], failure['message'])

    def test_a_not_due_skipped_result_never_overwrites_a_stored_vault_failure(self):
        self.settle(consumed=True)
        Result(self.paths.result.with_name('secrets.json'), self.paths.log).write(
            'failed', 'secrets', 'google_client_secret: NotAuthorizedOrNotFound')
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['status'], 'failed')
        self.assertEqual(self.stored()['message'], 'google_client_secret: NotAuthorizedOrNotFound')

    def test_the_ingress_withheld_failure_is_rechecked_by_the_next_run(self):
        self.settle(consumed=False)
        Result(self.paths.result.with_name('secrets.json'), self.paths.log).write(
            'failed', 'secrets', 'rotation withheld: updater state: helper')
        self.assertTrue(self.reconcile.due(False))
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['status'], 'current')

    def test_the_kind_is_a_stored_field_and_not_read_from_the_message(self):
        from updater.deploy_secrets_work import stored_failure
        path = self.paths.result.with_name('secrets.json')
        result = Result(path, self.paths.log)
        for kind in ('vault', 'private', 'withheld'):
            for message in ('portal: x; rotation withheld: updater state: helper', 'anything at all'):
                with self.subTest(kind=kind, message=message):
                    result.write('failed', 'secrets', message, kind=kind)
                    self.assertEqual(stored_failure(path), kind)
        result.write('skipped', 'secrets', 'rotation withheld: ingress closed (hold)', kind='withheld')
        self.assertEqual(stored_failure(path), 'withheld')
        result.write('skipped', 'secrets', 'x')
        self.assertIsNone(stored_failure(path))

    def test_composite_kind_restores_only_valid_owner_reasons(self):
        from updater.deploy_secrets_work import stored_failure, stored_withheld
        path = self.paths.result.with_name('secrets.json')
        result = Result(path, self.paths.log)
        for reason in ('hold', 'ledger', 'enabled'):
            with self.subTest(reason=reason):
                result.write('failed', 'secrets', 'synthetic', kind='private_withheld_' + reason)
                self.assertEqual(stored_failure(path), 'private')
                self.assertEqual(stored_withheld(path), reason)
        for kind in ('private_withheld_helper', 'private_withheld_', 'private_withheld_hold_extra'):
            with self.subTest(kind=kind):
                result.write('failed', 'secrets', 'synthetic', kind=kind)
                self.assertIsNone(stored_failure(path))
                self.assertIsNone(stored_withheld(path))
        result.write('skipped', 'secrets', 'synthetic', kind='private_withheld_hold')
        self.assertIsNone(stored_failure(path))
        self.assertIsNone(stored_withheld(path))

    def test_public_probe_time_is_read_only_for_a_composite_failure(self):
        from updater.deploy_secrets_work import stored_checked
        path = self.paths.result.with_name('secrets.json')
        value = dict(status='failed', kind='private_withheld_hold', withheld_checked_at='1970-01-01T02:46:40Z')
        path.write_text(json.dumps(value))
        self.assertEqual(stored_checked(path), '1970-01-01T02:46:40Z')
        for kind in ('private', 'withheld', 'private_withheld_helper'):
            with self.subTest(kind=kind):
                value['kind'] = kind
                path.write_text(json.dumps(value))
                self.assertIsNone(stored_checked(path))

    def test_a_file_without_the_field_is_still_decoded_by_its_old_prefixes(self):
        import json as j
        from updater.deploy_secrets_work import stored_failure
        path = self.paths.result.with_name('secrets.json')
        for message, kind in (('portal: state: X', 'private'), ('connector: connector: X', 'private'),
                              ('release: X', 'private'), ('google_client_secret: X', 'vault'),
                              ('rotation withheld: updater state: helper', 'withheld'),
                              ('portal: state: X; rotation withheld: updater state: helper', 'withheld'),
                              ('secret replacement pending; rotation withheld: ingress closed (hold)', 'withheld')):
            for status in ('failed', 'skipped'):
                path.write_text(j.dumps(dict(status=status, message=message, step='secrets')))
                self.assertEqual(stored_failure(path), kind if status == 'failed' or kind == 'withheld' else None)

    def test_a_composite_failure_with_a_withheld_rotation_is_rechecked_by_the_next_run(self):
        self.settle(consumed=True)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['kind'], 'withheld')
        self.assertTrue(self.reconcile.due(False))

    def test_a_stored_owner_held_skip_is_rechecked_by_the_next_run(self):
        self.settle(consumed=True)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        restore = self.paths.holds_state / 'restore-hold'
        restore.write_bytes(b'held\n')
        self.assertTrue(self.reconcile.run())
        self.assertEqual((self.stored()['status'], self.stored()['kind']), ('skipped', 'withheld'))
        restore.unlink()
        self.assertTrue(self.reconcile.due(False))
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.stored()['status'], 'current')

    def test_a_due_run_stores_the_kind_of_its_result(self):
        self.settle(consumed=True)
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.stored()['kind'], 'withheld')
        helper.write_bytes(helper.read_bytes()[:-1])
        self.provision_error = CommandError('synthetic')
        self.reconcile.run(force=True)
        self.assertEqual((self.stored()['status'], self.stored()['kind']), ('failed', 'private'))
        self.provision_error = None
        self.reconcile.run(force=True)
        self.assertNotIn('kind', self.stored())

    def test_an_unknown_kind_is_not_a_failure_kind(self):
        from updater.deploy_secrets_work import stored_failure
        path = self.paths.result.with_name('secrets.json')
        for status in ('failed', 'skipped'):
            path.write_text(json.dumps(dict(status=status, kind='bogus', message='rotation withheld: updater state: x')))
            self.assertIsNone(stored_failure(path))

    def test_a_vault_failure_is_stored_with_its_kind(self):
        self.settle(consumed=False)
        self.vault_error = 'google_client_secret'
        self.reconcile.data['versions'].pop('google_client_secret', None)
        self.reconcile.run(force=True)
        self.assertEqual((self.stored()['status'], self.stored()['kind']), ('failed', 'vault'))

    def test_a_stored_vault_failure_does_not_make_a_run_due(self):
        self.settle(consumed=False)
        Result(self.paths.result.with_name('secrets.json'), self.paths.log).write(
            'failed', 'secrets', 'google_client_secret: NotAuthorizedOrNotFound')
        self.assertFalse(self.reconcile.due(False))

    def test_a_not_due_run_clears_each_private_failure_kind_it_can_recheck(self):
        self.settle(consumed=False)
        for message in ('portal: state: CommandError', 'connector: connector: ReconcileError', 'release: CommandError'):
            with self.subTest(message):
                Result(self.paths.result.with_name('secrets.json'), self.paths.log).write('failed', 'secrets', message)
                self.assertTrue(self.reconcile.run())
                self.assertEqual(self.stored()['status'], 'current')


if __name__ == '__main__':
    unittest.main()
