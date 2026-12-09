import json
import unittest
from unittest import mock

from updater import secrets_test as fixture
from updater.ingress_projection_test import selection
from updater.deploy_io import CommandError, stop, StopRequested
from updater.deploy_secrets import Secrets
from updater.deploy_user import check_cancel
from updater.test_user_support import fake_argv


class ReadyFixture(fixture.SecretsFixture):
    def setUp(self):
        super().setUp()
        self.trust()
        self.addCleanup(lambda: setattr(stop, 'flag', False))
        self.fail_at = None
        self.stop_at = None
        self.cancels = []
        self.steps = []
        inner = self.host.runner

        def runner(args, input=None, **kwargs):
            if stop.requested():
                if not kwargs.get('cancel'):
                    raise StopRequested('updater interrupted')
                check_cancel(args, kwargs.get('timeout', 300), input, kwargs.get('input_file'))
                self.cancels.append(fake_argv(args))
            argv = fake_argv(args)
            step = self.step(argv)
            self.steps.append(step)
            if step is not None and step == self.stop_at:
                stop.request()
                raise StopRequested('updater interrupted')
            if step is not None and step == self.fail_at:
                if argv[:1] == ['curl']:
                    return b'000'
                raise CommandError('synthetic failure')
            return inner(args, input=input, **kwargs)
        self.host.runner = runner
        self.reconcile = Secrets(self.state, self.host, self.rules, clock=lambda: 10000)

    def step(self, argv):
        if argv[:1] == ['curl']:
            return 'edge' if 'https://trachuan.vn/' in argv else 'loopback'
        if argv[:3] == ['systemctl', '--user', 'start'] and 'trachuan-caddy.service' in argv:
            return 'caddy'
        if argv[:3] == ['systemctl', '--user', 'start'] and 'trachuan-cloudflared.service' in argv:
            return 'connector'
        return None

    def reset(self, journal=None):
        self.paths.hold.unlink(missing_ok=True)
        (self.paths.holds_state / 'holds' / 'deploy-hold').unlink(missing_ok=True)
        self.state.data['journal'] = None
        if journal == 'terminal':
            self.journal('rolled_back')

    def journal(self, status):
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status=status, step='complete', authorization=None)

    def foreign_hold(self):
        self.host.hold_helper().set_hold('deploy')
        self.assertTrue(self.paths.hold.exists())

    def caddy_started(self):
        return any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts())

    def caddy_stopped(self):
        return any('stop' in args and 'trachuan-caddy.service' in args for args in self.restarts())

    def probes(self):
        return [args for args, _, _ in self.secret_calls if args[:1] == ['curl']]

    def result(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def private_portal(self, consumed):
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')
        if consumed:
            server = self.paths.quadlet / 'trachuan-server.container'
            server.write_text(server.read_text().replace(
                '[Container]\n', '[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n', 1))


class ReopenTest(ReadyFixture, unittest.TestCase):
    def test_a_hold_another_writer_set_is_reopened_after_readiness_for_each_journal(self):
        for label in ('none', 'terminal'):
            with self.subTest(label):
                self.reset(label)
                self.foreign_hold()
                self.secret_calls.clear()
                self.assertTrue(self.reconcile.run(force=True))
                self.assertFalse(self.paths.hold.exists())
                self.assertTrue(self.caddy_started())
                self.assertEqual(len(self.probes()), 2)

    def test_the_not_due_path_reopens_too(self):
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.reconcile.data['versions'] = dict(self.versions)
        self.reconcile.storage.save()
        self.foreign_hold()
        self.assertTrue(self.reconcile.run())
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())

    def test_nothing_is_reopened_while_the_journal_is_unfinished(self):
        for status in ('started', 'recovering', 'stopped'):
            with self.subTest(status):
                self.reset()
                self.journal(status)
                self.foreign_hold()
                self.secret_calls.clear()
                self.reconcile.run(force=True)
                self.assertTrue(self.paths.hold.exists())
                self.assertFalse(self.caddy_started())
                self.assertEqual(self.probes(), [])

    def test_the_connector_is_started_after_caddy_when_it_is_rendered(self):
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')
        self.reset('terminal')
        self.foreign_hold()
        self.secret_calls.clear()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.paths.hold.exists())
        started = [args[3] for args in self.restarts() if args[2] == 'start']
        self.assertEqual(started[-2:], ['trachuan-caddy.service', 'trachuan-cloudflared.service'])

    def test_without_a_hold_nothing_is_probed_or_started(self):
        self.reset()
        self.secret_calls.clear()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.caddy_started())
        self.assertEqual(self.probes(), [])

    def test_an_unconsumed_portal_marker_does_not_block_a_public_rotation_reopen(self):
        for label in ('none', 'terminal'):
            with self.subTest(label):
                self.reset(label)
                self.private_portal(False)
                self.changed()
                self.secret_calls.clear()
                self.assertTrue(self.reconcile.run(force=True))
                self.assertFalse(self.paths.hold.exists())
                self.assertTrue(self.caddy_started())
                self.assertTrue(self.marker('portal').exists())
                self.versions['google_client_secret'] = 1

    def test_a_consumed_portal_pending_record_keeps_the_hold(self):
        for label in ('none', 'terminal'):
            with self.subTest(label):
                self.reset(label)
                self.private_portal(True)
                self.foreign_hold()
                self.secret_calls.clear()
                self.assertTrue(self.reconcile.run(force=True))
                self.assertTrue(self.paths.hold.exists())
                self.assertFalse(self.caddy_started())
                self.assertEqual(self.private_state('portal').data['pending'], {'auth_admin_portal_db_password': 1})

    def test_a_public_pending_secret_keeps_the_hold(self):
        self.foreign_hold()
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.secret_calls.clear()
        with mock.patch.object(self.reconcile, 'reconcile', return_value=False):
            self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())
        self.assertEqual(len(self.probes()), 1)


class GateRefusalTest(ReadyFixture, unittest.TestCase):
    def refuse(self, prepare):
        for label in ('none', 'terminal'):
            with self.subTest(label):
                self.reset(label)
                self.foreign_hold()
                prepare()
                self.secret_calls.clear()
                self.assertTrue(self.reconcile.run(force=True))
                self.assertTrue(self.paths.hold.exists())
                self.assertFalse(self.caddy_started())
                self.assertEqual(self.probes(), [])
                self.assertEqual(self.reconcile.reopen.kind, 'closed')

    def test_a_restore_hold_keeps_the_deploy_hold_without_probing(self):
        path = self.paths.holds_state / 'restore-hold'
        self.addCleanup(lambda: path.unlink(missing_ok=True))
        self.refuse(lambda: path.write_bytes(b'held\n'))

    def test_a_restore_marker_keeps_the_deploy_hold_without_probing(self):
        path = self.paths.holds_state / 'holds' / 'restore-hold'
        self.addCleanup(lambda: path.unlink(missing_ok=True))
        self.refuse(lambda: path.write_bytes(b'held\n'))

    def test_a_projection_that_is_not_legacy_keeps_the_hold(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        raw = projection.read_bytes()
        self.addCleanup(lambda: projection.write_bytes(raw))
        self.refuse(lambda: projection.write_bytes(selection(mode='enabled', floor='1').raw))

    def test_a_missing_projection_keeps_the_hold(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        raw = projection.read_bytes()
        self.addCleanup(lambda: projection.write_bytes(raw))
        self.refuse(lambda: projection.unlink(missing_ok=True))

    def test_an_unreadable_projection_keeps_the_hold(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        raw = projection.read_bytes()
        self.addCleanup(lambda: projection.write_bytes(raw))
        self.refuse(lambda: projection.write_bytes(b'{'))

    def test_the_hold_reopens_once_the_refusal_clears(self):
        path = self.paths.holds_state / 'restore-hold'
        self.foreign_hold()
        path.write_bytes(b'held\n')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.paths.hold.exists())
        path.unlink()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())


class ReopenFailureTest(ReadyFixture, unittest.TestCase):
    def test_each_failed_step_keeps_the_hold_without_blocking_the_phase_and_the_next_run_reopens(self):
        for step in ('loopback', 'caddy', 'edge'):
            for label in ('none', 'terminal'):
                with self.subTest(step=step, journal=label):
                    self.reset(label)
                    self.foreign_hold()
                    self.fail_at = step
                    self.secret_calls.clear()
                    self.assertTrue(self.reconcile.run(force=True))
                    self.assertFalse(self.reconcile.failed)
                    self.assertEqual(self.reconcile.reopen.kind, 'failed')
                    self.assertTrue(self.paths.hold.exists())
                    self.assertTrue(self.caddy_stopped())
                    report = self.result()
                    self.assertEqual(report['status'], 'failed')
                    self.assertIn('release', report['message'])
                    self.assertNotIn('pending', report['message'])
                    self.fail_at = None
                    self.secret_calls.clear()
                    self.assertTrue(self.reconcile.run(force=True))
                    self.assertFalse(self.paths.hold.exists())
                    self.assertTrue(self.caddy_started())

    def test_a_failed_public_rotation_release_is_finished_by_the_next_run(self):
        self.reset('terminal')
        self.changed()
        self.fail_at = 'edge'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.secret_state().data['pending'], {})
        self.fail_at = None
        self.secret_calls.clear()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())

    def test_a_failed_phase_does_not_attempt_the_reopen(self):
        self.foreign_hold()
        self.vault_error = 'google_client_secret'
        self.secret_calls.clear()
        self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())
        self.assertEqual(self.probes(), [])

    def test_a_failed_portal_rotation_never_reopens_even_when_the_classifier_is_clear(self):
        self.portal(consumed=True)
        self.provision_error = CommandError('synthetic')
        self.secret_calls.clear()
        with mock.patch('updater.deploy_secrets.public_pending', return_value=False):
            self.reconcile.run(force=True)
        self.assertTrue(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())

    def test_a_crash_after_the_state_is_committed_and_before_the_reopen_converges(self):
        self.reset('terminal')
        self.changed()
        with mock.patch('updater.deploy_secrets.reopen_ingress', side_effect=SystemExit):
            with self.assertRaises(SystemExit):
                self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.secret_state().data['pending'], {})
        self.secret_calls.clear()
        self.assertTrue(Secrets(self.state, self.host, self.rules, clock=lambda: 10000).run())
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())


class StopPathsTest(ReadyFixture, unittest.TestCase):
    def connector_stops(self):
        return [kwargs for args, _, kwargs in self.secret_calls
                if args[:4] == ['systemctl', '--user', 'stop', 'trachuan-cloudflared.service']]

    def render_connector(self):
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')

    def test_a_real_stop_during_the_release_converges_on_the_next_run(self):
        for step in ('loopback', 'caddy', 'edge'):
            with self.subTest(step):
                stop.flag = False
                self.reset('terminal')
                self.foreign_hold()
                self.stop_at = step
                with self.assertRaises(StopRequested):
                    self.reconcile.run(force=True)
                self.assertTrue(self.paths.hold.exists())
                self.assertTrue(self.cancels)
                stop.flag = False
                self.stop_at = None
                self.secret_calls.clear()
                self.assertTrue(self.reconcile.run(force=True))
                self.assertFalse(self.paths.hold.exists())
                self.assertTrue(self.caddy_started())

    def test_a_real_stop_during_a_portal_failure_stops_cloudflared_through_the_cancel_safe_command(self):
        self.portal()
        self.render_connector()

        def provision(allowed):
            stop.request()
            raise CommandError('synthetic')
        with mock.patch.object(self.host, 'provision_admin_portal', side_effect=provision):
            self.reconcile.run(force=True)
        self.assertEqual([kwargs.get('cancel') for kwargs in self.connector_stops()], [True])
        self.assertTrue(self.marker('portal').exists())

    def test_a_real_stop_during_a_connector_failure_stops_cloudflared_through_the_cancel_safe_command(self):
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.render_connector()
        runner = self.host.runner

        def stopping(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['podman', 'secret', 'create'] and argv[-2] == 'cloudflared_tunnel_token':
                stop.request()
                raise CommandError('synthetic secret value must not escape')
            return runner(args, input=input, **kwargs)
        self.host.runner = stopping
        self.reconcile.run(force=True)
        self.assertEqual([kwargs.get('cancel') for kwargs in self.connector_stops()][-1:], [True])
        self.assertTrue(self.marker('connector').exists())

    def test_the_cancel_safe_connector_stop_uses_a_bounded_cancel_command(self):
        self.host.cancel_connector()
        self.assertEqual(self.connector_stops(), [dict(timeout=10, cancel=True)])


class SettledPortalTest(ReadyFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.portal(consumed=True)
        names = {'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1}
        self.installed['auth_admin_portal_db_password'] = self.values['auth_admin_portal_db_password']
        self.installed['server_admin_owner_email'] = self.values['server_admin_owner_email']
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions=names, pending={}, held=False, last_success_at=None)))
        self.secret_calls.clear()

    def caddy_stops(self):
        return [args for args in self.restarts() if 'stop' in args and 'trachuan-caddy.service' in args]

    def test_a_vault_blip_on_a_settled_portal_never_closes_public_caddy(self):
        self.vault_error = 'auth_admin_portal_db_password'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.secrets_status(), 'failed')
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_stops(), [])
        self.assertFalse(self.marker('portal').exists())
        self.assertIn('portal: ', self.result()['message'])

    def test_a_provisioning_failure_with_an_unchanged_password_stays_private(self):
        self.provision_error = CommandError('synthetic')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_stops(), [])

    def test_a_not_due_run_clears_a_stored_private_failure(self):
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.reconcile.storage.save()
        self.vault_error = 'auth_admin_portal_db_password'
        self.reconcile.run(force=True)
        self.assertEqual(self.result()['status'], 'failed')
        self.vault_error = None
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.result()['status'], 'current')

    def test_a_not_due_run_keeps_a_stored_vault_failure(self):
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.reconcile.storage.save()
        self.vault_error = 'google_client_secret'
        self.reconcile.run(force=True)
        self.assertEqual(self.result()['status'], 'failed')
        self.vault_error = None
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.result()['status'], 'failed')

    def test_a_vault_blip_with_only_the_portal_marker_set_stays_private_even_when_consumed(self):
        self.marker('portal').write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.reconcile.run(force=True)
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.secrets_status(), 'failed')
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_stops(), [])

    def test_a_pending_changed_password_is_public_when_provisioning_fails(self):
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        self.provision_error = CommandError('synthetic')
        self.reconcile.run(force=True)
        self.assertTrue(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())

    def test_a_blip_on_an_unconsumed_pending_portal_stays_private(self):
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text().replace(
            'Secret=auth_admin_portal_database_url,type=env,target=SERVER_ADMIN_AUTH_DATABASE_URL\n', ''))
        self.marker('portal').write_bytes(b'held\n')
        self.vault_error = 'auth_admin_portal_db_password'
        self.reconcile.run(force=True)
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())


class PostCommitConnectorTest(ReadyFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.portal(consumed=True)
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')
        patch = mock.patch.object(self.host, 'verify_connector')
        patch.start()
        self.addCleanup(patch.stop)

    def committed_marker(self):
        names = {'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1}
        self.installed['auth_admin_portal_db_password'] = self.values['auth_admin_portal_db_password']
        self.installed['server_admin_owner_email'] = self.values['server_admin_owner_email']
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions=names, pending={}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')
        self.secret_calls.clear()

    def caddy_stops(self):
        return [args for args in self.restarts() if 'stop' in args and 'trachuan-caddy.service' in args
                and 'trachuan-web.service' not in args]

    def test_a_failed_connector_start_after_a_committed_portal_rotation_never_closes_caddy(self):
        self.committed_marker()
        self.fail_at = 'connector'
        self.reconcile.run(force=True)
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.marker('portal').exists())
        self.assertTrue(self.marker('connector').exists())
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_stops(), [])
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.secrets_status(), 'failed')
        report = self.result()
        self.assertEqual(report['status'], 'failed')
        self.assertEqual(report['message'], 'connector: connector: ReconcileError')
        self.assertTrue(any(kwargs.get('cancel') for args, _, kwargs in self.secret_calls
                            if args[:4] == ['systemctl', '--user', 'stop', 'trachuan-cloudflared.service']))

    def test_the_connector_is_started_at_most_once_per_private_pass(self):
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.installed['cloudflared_tunnel_token'] = b'synthetic-token'
        (self.paths.state / 'connector-secrets-state.json').write_text(json.dumps(dict(
            versions={'cloudflared_tunnel_token': 1}, pending={}, held=False, last_success_at=None)))
        self.committed_marker()
        self.fail_at = 'connector'
        self.reconcile.run(force=True)
        self.assertEqual(self.steps.count('connector'), 1)
        self.assertTrue(self.marker('connector').exists())

    def test_a_stop_during_the_connector_start_after_a_commit_never_closes_caddy(self):
        self.committed_marker()
        self.stop_at = 'connector'
        with self.assertRaises(StopRequested):
            self.reconcile.run(force=True)
        self.assertTrue(self.marker('connector').exists())
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.caddy_stops(), [])

    def test_a_rotation_whose_connector_start_fails_still_leaves_caddy_open(self):
        self.fail_at = 'connector'
        self.secret_calls.clear()
        self.reconcile.run(force=True)
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())
        self.assertFalse(self.reconcile.failed)


if __name__ == '__main__':
    unittest.main()
