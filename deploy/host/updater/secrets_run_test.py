from updater.test_user_support import fake_runner
import fcntl
import json
import unittest
from unittest import mock

from updater import activation_test as activation_fixture
from updater.activation_test import Crash
from updater import deploy_run
from updater import deploy_secrets_state
from updater import secrets_test as fixture
from updater.deploy_activate import Activator
from updater.deploy_ready import open_ingress
from updater.deploy_io import canonical, CommandError, stop, StopRequested
from pathlib import Path
from updater.deploy_result import ResultTooLarge
from updater.deploy_state import State
from updater.deploy_store import InstalledUnknown


class SecretsRunTest(fixture.SecretsFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.parent.mkdir(parents=True, exist_ok=True)
        self.paths.mode.write_text('activate\n')
        self.paths.policy.write_bytes(canonical(self.rules))
        self.app = deploy_run.Updater(self.paths, self.secret_runner)
        self.app.registry = mock.Mock()
        self.app.registry.fetch.return_value = self.new.directory
        self.app.registry.latest_rollback.return_value = None
        patch = mock.patch('updater.deploy_run.Verifier.images')
        patch.start()
        self.addCleanup(patch.stop)

    def test_run_installs_verified_candidate_lookup_before_hold_reconciliation(self):
        observed = []
        def reconcile(replay=None):
            observed.append(self.app.host.installed_candidate())
        with mock.patch.object(self.app.host, 'reconcile_holds', side_effect=reconcile), \
             mock.patch.object(self.app.store, 'installed', return_value=self.old):
            self.app.phases = ()
            self.assertEqual(self.app.run(), 0)
        self.assertEqual(observed, [self.old])

    def test_bootstrap_installs_candidate_lookup_only_after_identity_confirmation(self):
        self.state.path.unlink()
        self.app.registry.find.return_value = self.old.directory
        seen = []
        def confirm(candidate, caddy_held=False):
            seen.append(self.app.host.installed_candidate)
        def schema():
            seen.append(self.app.host.installed_candidate().hash)
            return 7
        with mock.patch.object(self.app.host, 'confirm', side_effect=confirm), \
             mock.patch.object(self.app.host, 'schema', side_effect=schema):
            self.assertEqual(self.app.bootstrap(self.old.hash, contracts=self.empty_contracts()), 0)
        self.assertEqual(seen, [None, self.old.hash])

    def test_bootstrap_identity_failure_does_not_install_candidate_lookup(self):
        self.state.path.unlink()
        self.app.registry.find.return_value = self.old.directory
        with mock.patch.object(self.app.host, 'confirm', side_effect=ValueError('identity mismatch')):
            self.assertEqual(self.app.bootstrap(self.old.hash, contracts=self.empty_contracts()), 1)
        self.assertIsNone(self.app.host.installed_candidate)

    def test_missing_portal_secret_does_not_fail_public_run(self):
        self.app.rules['secrets'].extend(['auth_admin_portal_db_password', 'server_admin_owner_email'])
        self.values.update(auth_admin_portal_db_password=b'portal-password', server_admin_owner_email=b'owner@example.test')
        self.versions.update(auth_admin_portal_db_password=1, server_admin_owner_email=1)
        self.vault_error = 'auth_admin_portal_db_password'
        self.app.phases = ('secrets',)
        with mock.patch.object(self.app.store, 'installed', side_effect=lambda state: self.host.installed_candidate()):
            self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse((self.paths.state / 'portal-secrets-state.json').exists())

    def test_pending_detection_secures_ingress_before_log_failure(self):
        (self.paths.state / 'secrets-state.json').write_bytes(b'{')
        with mock.patch.object(self.app.host, 'note', side_effect=OSError('log unavailable')):
            self.assertTrue(self.app.secret_pending())
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(any(args[:3] == ['systemctl', '--user', 'stop'] and
                            'trachuan-caddy.service' in args for args, _, _ in self.secret_calls))

    def test_unreadable_state_stops_ingress_before_receipt_failure(self):
        (self.paths.state / 'secrets-state.json').write_bytes(b'{')
        self.reconcile.storage = None
        self.reconcile.data = None
        for target, error in (('write', OSError('result unavailable')),
                              ('write', ResultTooLarge('result too large')),
                              ('append', OSError('log unavailable'))):
            with self.subTest(target=target, error=type(error).__name__):
                self.paths.hold.unlink(missing_ok=True)
                self.secret_calls.clear()
                with mock.patch('updater.deploy_secrets.SecretsResult.' + target, side_effect=error):
                    with self.assertRaises(type(error)):
                        self.reconcile.run()
                self.assertTrue(self.paths.hold.exists())
                self.assertTrue(any(args[:3] == ['systemctl', '--user', 'stop'] and
                                    'trachuan-caddy.service' in args for args, _, _ in self.secret_calls))

    def test_caddy_stop_is_attempted_when_hold_write_fails(self):
        (self.paths.state / 'secrets-state.json').write_bytes(b'{')
        self.reconcile.storage = None
        self.reconcile.data = None
        with mock.patch.object(self.host, 'hold', side_effect=OSError('hold unavailable')):
            self.reconcile.run()
        self.assertTrue(any(args[:3] == ['systemctl', '--user', 'stop'] and
                            'trachuan-caddy.service' in args for args, _, _ in self.secret_calls))

    def test_stop_on_secrets_edge_probe_stops_caddy(self):
        self.addCleanup(stop.clear)
        self.reconcile.data['versions'] = dict(self.versions)
        self.reconcile.storage.save()
        self.versions['google_client_secret'] = 2
        runner = self.app.host.runner
        calls = []
        @fake_runner
        def run(args, **kwargs):
            calls.append(args)
            if args[-1] == 'https://trachuan.vn/':
                stop.request()
                raise StopRequested('stop')
            return runner(args, **kwargs)
        self.app.host.runner = run
        self.assertEqual(self.app.run(), 1)
        probed = max(index for index, call in enumerate(calls) if call[-1] == 'https://trachuan.vn/')
        self.assertEqual(calls[probed + 1], ['systemctl', '--user', 'stop', 'trachuan-caddy.service'])
        self.assertEqual([call for call in calls[probed + 1:] if call[:3] == ['systemctl', '--user', 'stop']], [calls[probed + 1]])
        self.assertTrue(self.paths.hold.exists())
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'failed')
        self.assertIn('caddy stop unproven', result['message'])

    def test_stop_after_verified_secrets_keeps_caddy_running(self):
        self.addCleanup(stop.clear)
        self.reconcile.data['versions'] = dict(self.versions)
        self.reconcile.storage.save()
        self.versions['google_client_secret'] = 2
        self.app.phases = ('secrets', 'images')
        def later(*args):
            stop.request()
            raise StopRequested('stop')
        with mock.patch.object(self.app, 'images', side_effect=later):
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertNotEqual(self.secret_calls[-1][0], ['systemctl', '--user', 'stop', 'trachuan-caddy.service'])
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'failed')
    def test_secrets_state_save_obeys_read_limit(self):
        path = self.paths.state / 'secrets-state.json'
        storage = deploy_secrets_state.SecretsState(path)
        storage.save()
        previous = path.read_bytes()
        storage.data['pending']['smtp_password'] = 1
        with mock.patch.object(deploy_secrets_state, 'JSON_LIMIT', len(previous), create=True):
            with self.assertRaisesRegex(ValueError, 'secrets state too large'):
                storage.save()
        self.assertEqual(path.read_bytes(), previous)

    def test_secret_metadata_is_private_and_separate_from_image_state(self):
        main_fields = {'version', 'active', 'accepted', 'retained', 'failed', 'consumed',
                       'schemas', 'installed_bundle', 'journal'}
        before = self.state.path.read_bytes()
        self.app.phases = ('secrets',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertEqual(set(json.loads(self.state.path.read_bytes())), main_fields)
        path = self.paths.state / 'secrets-state.json'
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        metadata = json.loads(path.read_bytes())
        self.assertEqual(set(metadata), {'versions', 'pending', 'last_success_at', 'held'})
        self.assertEqual(metadata['versions'], self.versions)
        self.assertEqual(metadata['pending'], {})
        self.assertIsNotNone(metadata['last_success_at'])
        self.assertFalse(metadata['held'])

    def test_pre_secrets_bootstrap_state_and_absent_metadata_adopt(self):
        original = dict(version=1, active=self.old.hash,
                        accepted={'image': {'14': {'hash': self.old.hash, 'status': 'active'}},
                                  'rollback': {}, 'corpus': {}},
                        retained=[], failed=[], consumed=[], schemas={self.old.hash: 7},
                        installed_bundle=self.old.manifest['host_bundle']['sha256'], journal=None)
        self.state.path.write_bytes(canonical(original) + b'\n')
        path = self.paths.state / 'secrets-state.json'
        self.assertFalse(path.exists())
        self.app.phases = ('secrets',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(State(self.state.path).data, original)
        self.assertEqual(json.loads(path.read_bytes())['versions'], self.versions)
        self.assertEqual(self.restarts(), [])

    def test_unreadable_secret_state_keeps_held_journal(self):
        for raw in (b'{', b' ' * (1024 * 1024 + 1)):
            with self.subTest(size=len(raw)):
                self.setUp()
                self.crash_step = 'migrate'
                with self.assertRaises(activation_fixture.Crash):
                    self.engine.activate(self.new)
                self.assertTrue(self.paths.hold.exists())
                (self.paths.state / 'secrets-state.json').write_bytes(raw)
                self.app.phases = ('secrets',)
                self.assertEqual(self.app.run(), 1)
                self.assertTrue(self.paths.hold.exists())
                self.assertIn(State(self.state.path).data['journal']['status'], ('started', 'recovering'))
                result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
                self.assertEqual((result['status'], result['message']), ('failed', 'state: InvalidSecretsState'))
                events = [json.loads(line) for line in self.paths.log.read_bytes().splitlines()]
                self.assertTrue(any(event.get('message') == 'secret state unreadable; recovery withheld'
                                    for event in events))

    def test_invalid_metadata_with_pending_work_blocks_activation(self):
        metadata = dict(versions={}, pending={}, last_success_at=None, held=False)
        for pending in ({'smtp_password': 'invalid'}, {'server_signup_emails': 4}):
            with self.subTest(pending=pending):
                self.setUp()
                path = self.paths.state / 'secrets-state.json'
                raw = canonical(dict(metadata, pending=pending))
                path.write_bytes(raw)
                self.assertEqual(self.app.run(), 1)
                self.assertNotEqual(State(self.state.path).data['active'], self.new.hash)
                self.assertTrue(self.paths.hold.exists())
                self.assertEqual(path.read_bytes(), raw)
                result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
                self.assertEqual((result['status'], result['step']), ('failed', 'secrets'))

    def test_corrupt_secret_metadata_blocks_images(self):
        metadata = dict(versions={}, pending={}, last_success_at=None, held=False)
        cases = [b'{synthetic corrupt metadata', b'[]', b'null', b'{}',
                 canonical(dict(metadata, versions={'unlisted': 1})),
                 canonical(dict(metadata, held='invalid')),
                 canonical(dict(metadata, last_success_at='invalid'))]
        for raw in cases:
            with self.subTest(raw=raw):
                self.setUp()
                path = self.paths.state / 'secrets-state.json'
                path.write_bytes(raw)
                installed = dict(self.installed)
                self.assertEqual(self.app.run(), 1)
                self.assertEqual(State(self.state.path).data['active'], self.old.hash)
                self.assertEqual(self.installed, installed)
                self.assertEqual(path.read_bytes(), raw)
                result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
                self.assertEqual((result['status'], result['step']), ('failed', 'secrets'))
                self.assertTrue(self.paths.hold.exists())
                self.assertFalse(any('deploy_vault.py' in ' '.join(args) for args, _, _ in self.secret_calls))
                self.assert_safe()

    def test_rollback_reinstall_and_crash_preserve_main_state_fields(self):
        main_fields = {'version', 'active', 'accepted', 'retained', 'failed', 'consumed',
                       'schemas', 'installed_bundle', 'journal'}
        self.app.phases = ('secrets',)
        self.assertEqual(self.app.run(), 0)
        path = self.paths.state / 'secrets-state.json'
        metadata = path.read_bytes()
        self.crash_step = 'migrate'
        with self.assertRaises(activation_fixture.Crash):
            self.engine.activate(self.new)
        self.assertEqual(set(json.loads(self.state.path.read_bytes())), main_fields)
        install = self.host.install
        def interrupted_reinstall(directory):
            install(directory)
            self.assertEqual(directory, self.paths.bundles / self.old.manifest['host_bundle']['sha256'])
            self.assertEqual(set(json.loads(self.state.path.read_bytes())), main_fields)
            raise activation_fixture.Crash()
        with mock.patch.object(self.host, 'install', side_effect=interrupted_reinstall):
            with self.assertRaises(activation_fixture.Crash):
                self.engine.recover()
        self.assertEqual(set(json.loads(self.state.path.read_bytes())), main_fields)
        state = State(self.state.path)
        self.assertEqual(state.data['journal']['status'], 'recovering')
        self.assertEqual(Activator(state, self.store, self.host).recover(), 'rolled_back')
        self.assertEqual(State(self.state.path).data['active'], self.old.hash)
        self.assertEqual(set(json.loads(self.state.path.read_bytes())), main_fields)
        self.assertEqual(path.read_bytes(), metadata)

    def test_hourly_phase_and_force_before_image_activation(self):
        self.assertEqual(self.app.phases, ('secrets', 'images', 'corpus', 'frameworks'))
        self.app.phases = ('secrets', 'images')
        with mock.patch('updater.deploy_run.Secrets.run', return_value=True) as run:
            self.assertEqual(self.app.run(), 0)
        self.assertEqual(run.call_args_list, [mock.call(), mock.call(force=True)])

    def test_sdk_failure_allows_images_when_no_replacement_started(self):
        self.vault_error = 'google_client_secret'
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(State(self.state.path).data['active'], self.new.hash)
        self.assertEqual(json.loads(self.paths.result.with_name('secrets.json').read_bytes())['status'], 'failed')
        self.assert_safe()

    def test_pending_replacement_blocks_registry_and_activation(self):
        self.changed()
        self.state.save()
        self.fail_create = 'google_client_secret'
        with mock.patch.object(self.app.store, 'installed', side_effect=lambda state: self.host.installed_candidate()):
            self.assertEqual(self.app.run(), 1)
        self.app.registry.fetch.assert_not_called()
        self.assertEqual(json.loads(self.paths.result.read_bytes())['step'], 'secrets')
        self.assertEqual(State(self.state.path).data['active'], self.old.hash)
        self.assert_safe()

    def test_postgres_replacement_holds_backup_lock_and_waits(self):
        self.changed('backup_s3_key')
        self.state.save()
        original = self.app.host.postgres
        observed = []
        def postgres():
            with self.paths.backup_lock.open('r+') as file:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)
            observed.append(True)
            return original()
        self.app.host.postgres = postgres
        self.app.phases = ('secrets',)
        with mock.patch.object(self.app.store, 'installed', side_effect=lambda state: self.host.installed_candidate()):
            self.assertEqual(self.app.run(), 0)
        self.assertEqual(observed, [True])

    def test_activation_does_not_clear_hold_when_public_secret_remains_pending(self):
        self.trust()
        self.host.hold()
        with self.assertRaisesRegex(ValueError, 'secret replacement pending'):
            open_ingress(self.host, lambda: True)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts()))

    def test_pending_secrets_recover_before_activation_can_clear_hold(self):
        self.changed()
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.paths.hold.touch()
        self.fail_create = 'google_client_secret'
        with mock.patch('updater.deploy_run.Activator.recover') as recover:
            self.assertEqual(self.app.run(), 1)
        recover.assert_not_called()
        self.assertTrue(self.paths.hold.exists())

    def test_pending_failure_never_runs_image_recovery(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        with mock.patch.object(self.app.host, 'hold', side_effect=OSError('synthetic hold failure')), \
             mock.patch('updater.deploy_run.Activator.recover') as recover:
            self.vault_error = 'smtp_password'
            self.assertEqual(self.app.run(), 1)
        recover.assert_not_called()
        self.app.registry.fetch.assert_not_called()

    def test_a_settled_secret_never_lets_a_newer_release_overwrite_an_open_journal(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        later = self.candidate(16, b'later')
        self.app.registry.fetch.return_value = later.directory
        self.changed()
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.app.phases = ('secrets', 'images')
        with mock.patch.object(self.app.store, 'installed', side_effect=lambda state: self.host.installed_candidate()):
            self.assertEqual(self.app.run(), 1)
        journal = State(self.state.path).data['journal']
        self.assertEqual(journal['target'], self.new.hash)
        self.assertEqual(journal['status'], 'rolled_back')
        self.assertEqual(State(self.state.path).data['active'], self.old.hash)
        self.assertEqual(self.secret_state().data['pending'], {})
        self.assertNotIn(later.hash, json.dumps(State(self.state.path).data['journal']))

    def test_placeholder_does_not_disable_image_activation(self):
        self.app.rules['vault_id'] = 'ocid1.vault.REPLACE'
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(State(self.state.path).data['active'], self.new.hash)
        self.assertFalse(any('deploy_vault.py' in ' '.join(args) for args, _, _ in self.secret_calls))

class InterruptedInstallScopeTest(fixture.SecretsFixture, unittest.TestCase):
    PORTAL = ('auth_admin_portal_db_password', 'server_admin_owner_email')

    def setUp(self):
        super().setUp()
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        self.app = deploy_run.Updater(self.paths, self.secret_runner)
        self.state.data['installed_bundle'] = None
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='started', step='install', authorization=None)
        self.state.save()
        self.host.installed_candidate = lambda: self.store.installed(self.state)
        self.app.host.installed_candidate = self.host.installed_candidate

    def portal_marker(self, consumed):
        self.trust()
        self.app.rules['secrets'].extend(self.PORTAL)
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')
        if consumed:
            server = self.paths.quadlet / 'trachuan-server.container'
            server.write_text(server.read_text() + '\n[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n')

    def test_store_reports_an_unknown_installed_bundle_with_a_typed_error(self):
        with self.assertRaises(InstalledUnknown) as caught:
            self.store.installed(self.state)
        self.assertIsInstance(caught.exception, ValueError)

    def test_unconsumed_portal_marker_lets_recovery_run(self):
        self.portal_marker(False)
        self.assertFalse(self.app.secret_pending())
        self.assertFalse(self.paths.hold.exists())

    def test_consumed_portal_url_withholds_recovery(self):
        self.portal_marker(True)
        self.assertTrue(self.app.secret_pending())
        self.assertTrue(self.paths.hold.exists())

    def test_unreadable_rendered_units_are_not_public_for_the_portal_partition(self):
        self.portal_marker(True)
        (self.paths.quadlet / 'trachuan-caddy.container').unlink()
        self.assertFalse(self.app.secret_pending())
        self.assertFalse(self.paths.hold.exists())

    def test_public_partition_stays_public_when_rendered_units_are_unreadable(self):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        (self.paths.quadlet / 'trachuan-caddy.container').unlink()
        self.assertTrue(self.app.secret_pending())
        self.assertTrue(self.paths.hold.exists())

    def test_public_pending_secret_withholds_recovery_from_the_rendered_units(self):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        self.assertTrue(self.app.secret_pending())
        self.assertTrue(self.paths.hold.exists())

    def test_signed_bundle_mismatch_is_still_public_for_the_portal_partition(self):
        self.portal_marker(False)
        self.state.data['installed_bundle'] = self.old.manifest['host_bundle']['sha256']
        (self.paths.quadlet / 'trachuan-server.container').write_text('[Container]\n')
        self.assertTrue(self.app.secret_pending())

    def test_secrets_run_provisions_an_unconsumed_portal_without_holding_ingress(self):
        self.portal()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.order, [('provision', False, True, False)])
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(any('trachuan-cloudflared.service' in args for args in self.restarts()))

    def test_secrets_run_holds_ingress_when_the_server_consumes_the_portal_url(self):
        self.portal(consumed=True)
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(any('stop' in args and 'trachuan-caddy.service' in args for args in self.restarts()))
        self.assertIn('auth_admin_portal_database_url', self.installed)
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts()))


class HalfInstalledSecretsTest(fixture.SecretsFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.parent.mkdir(parents=True, exist_ok=True)
        self.paths.mode.write_text('activate\n')
        self.paths.policy.write_bytes(canonical(self.rules))

    def crash(self, step):
        self.crash_step = step
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.assertTrue(self.paths.hold.exists())

    def pending_portal(self):
        self.portal(consumed=True)
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')

    def caddy_started(self):
        return any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts())

    def test_half_installed_release_with_a_known_bundle_keeps_the_hold_through_a_portal_secret(self):
        self.crash('configure')
        self.assertIsNotNone(State(self.state.path).data['installed_bundle'])
        self.pending_portal()
        self.secret_calls.clear()
        self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())

    def test_half_installed_release_with_a_known_bundle_keeps_the_hold_through_a_public_secret(self):
        self.crash('configure')
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.secret_calls.clear()
        self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())

    def test_stopped_journal_keeps_the_hold_through_a_portal_secret(self):
        self.crash('configure')
        self.state.data['journal']['status'] = 'stopped'
        self.state.save()
        self.pending_portal()
        self.secret_calls.clear()
        self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())

    def test_null_bundle_without_an_interrupted_journal_fails_closed_on_unreadable_units(self):
        self.trust()
        self.app = deploy_run.Updater(self.paths, self.secret_runner)
        self.app.host.installed_candidate = lambda: self.store.installed(self.state)
        self.state.data['installed_bundle'] = None
        self.state.save()
        self.app.rules['secrets'].extend(('auth_admin_portal_db_password', 'server_admin_owner_email'))
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        (self.paths.quadlet / 'trachuan-caddy.container').unlink()
        with self.assertRaises(ValueError) as caught:
            self.store.installed(self.state)
        self.assertNotIsInstance(caught.exception, InstalledUnknown)
        self.assertTrue(self.app.secret_pending())
        self.assertTrue(self.paths.hold.exists())

    def unreadable_units(self):
        self.portal()
        self.state.data['installed_bundle'] = None
        self.state.save()
        self.host.installed_candidate = lambda: self.store.installed(self.state)
        (self.paths.quadlet / 'trachuan-caddy.container').unlink()

    def test_null_bundle_without_an_interrupted_journal_stops_the_portal_failure_on_unreadable_units(self):
        self.unreadable_units()
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        self.reconcile.private()
        self.assertTrue(self.reconcile.failed)
        self.assertTrue(self.paths.hold.exists())

    def test_null_bundle_with_nothing_pending_keeps_the_portal_failure_private(self):
        self.unreadable_units()
        self.assertTrue(self.reconcile.private())
        self.assertFalse(self.reconcile.failed)
        self.assertFalse(self.paths.hold.exists())

    def test_stopped_journal_with_a_null_bundle_does_not_clear_the_connector_hold_unverified(self):
        self.portal()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')
        self.state.data['installed_bundle'] = None
        self.state.data['journal'] = {'status': 'stopped', 'target': self.new.hash, 'previous': self.old.hash}
        self.host.installed_candidate = lambda: self.store.installed(self.state)
        self.reconcile.run(force=True)
        self.assertTrue(self.marker('connector').exists())
        self.assertEqual(self.private_state('connector').data['pending'], {'cloudflared_tunnel_token': 1})

    def test_pending_secret_that_no_unit_consumes_does_not_claim_the_edge_is_closed(self):
        self.trust()
        self.app = deploy_run.Updater(self.paths, self.secret_runner)
        self.app.host.installed_candidate = self.host.installed_candidate
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text('\n'.join(line for line in server.read_text().splitlines()
                                    if not line.startswith('Secret=smtp_username,')) + '\n')
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'smtp_username': 1}, held=False, last_success_at=None)))
        self.assertFalse(self.app.secret_pending())
        self.assertFalse(self.paths.hold.exists())


class InterruptedInstallRunTest(fixture.SecretsFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        for directory in (self.paths.lock.parent, self.paths.backup_lock.parent, self.paths.mode.parent):
            directory.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.write_text('activate\n')
        self.crash_step = 'install'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.state.data['installed_bundle'] = None
        self.state.save()
        self.assertIsNone(State(self.state.path).data['installed_bundle'])
        self.assertEqual(State(self.state.path).data['journal']['status'], 'started')
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        self.consumed = False
        self.app = deploy_run.Updater(self.paths, self.render_runner)
        self.app.registry = mock.Mock()
        self.app.registry.fetch.return_value = self.new.directory
        self.app.registry.latest_rollback.return_value = None
        self.app.phases = ('secrets',)
        patch = mock.patch('updater.deploy_run.Verifier.images')
        patch.start()
        self.addCleanup(patch.stop)
        real = self.app.store.installed
        patch = mock.patch.object(self.app.store, 'installed', side_effect=lambda state: (
            real(state) if state.data['installed_bundle'] is None else self.host.installed_candidate()))
        patch.start()
        self.addCleanup(patch.stop)

    @fixture.fake_runner
    def render_runner(self, args, input=None, **kwargs):
        if any(word.endswith('install.sh') for word in args) and 'install-closed.sh' not in ' '.join(args):
            self.render()
        return self.secret_runner(args, input=input, **kwargs)

    def render(self):
        for path in (Path(__file__).parents[1] / 'quadlet').glob('*.container'):
            self.paths.quadlet.joinpath(path.name).write_bytes(path.read_bytes())
        if self.consumed:
            server = self.paths.quadlet / 'trachuan-server.container'
            server.write_text(server.read_text() + '\n[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n')

    def portal_state(self, consumed):
        self.portal()
        self.app.rules['secrets'].extend(('auth_admin_portal_db_password', 'server_admin_owner_email'))
        patch = mock.patch('updater.deploy_host.Host.provision_admin_portal')
        patch.start()
        self.addCleanup(patch.stop)
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')
        self.consumed = consumed
        if consumed:
            server = self.paths.quadlet / 'trachuan-server.container'
            server.write_text(server.read_text() + '\n[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n')

    def started(self, unit):
        return any('start' in args and 'trachuan-' + unit + '.service' in args for args in self.restarts())

    def test_unconsumed_portal_marker_runs_recovery_and_reopens_ingress(self):
        self.portal_state(False)
        self.secret_calls.clear()
        self.app.run()
        state = State(self.state.path)
        self.assertEqual(state.data['journal']['status'], 'rolled_back')
        self.assertEqual(state.data['installed_bundle'], self.old.manifest['host_bundle']['sha256'])
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.started('caddy'))

    def test_missing_unit_with_an_unconsumed_portal_marker_recovers_and_reopens_ingress(self):
        self.portal_state(False)
        (self.paths.quadlet / 'trachuan-caddy.container').unlink()
        self.secret_calls.clear()
        self.app.run()
        state = State(self.state.path)
        self.assertEqual(state.data['journal']['status'], 'rolled_back')
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.started('caddy'))

    def test_missing_unit_with_a_consumed_portal_url_recovers_then_keeps_the_hold_for_the_secrets_phase(self):
        self.portal_state(True)
        (self.paths.quadlet / 'trachuan-caddy.container').unlink()
        self.secret_calls.clear()
        self.app.run()
        state = State(self.state.path)
        self.assertEqual(state.data['journal']['status'], 'rolled_back')
        self.assertEqual(state.data['installed_bundle'], self.old.manifest['host_bundle']['sha256'])
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.started('caddy'))
        self.assertEqual(self.private_state('portal').data['pending'], {'auth_admin_portal_db_password': 1})
        self.app.run()
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.started('caddy'))

    def test_pending_secret_the_target_does_not_consume_but_the_previous_bundle_does_does_not_wedge_recovery(self):
        self.portal_state(False)
        self.consumed = True
        self.secret_calls.clear()
        self.app.run()
        state = State(self.state.path)
        self.assertEqual(state.data['journal']['status'], 'rolled_back')
        self.assertEqual(state.data['installed_bundle'], self.old.manifest['host_bundle']['sha256'])
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.started('caddy'))
        self.app.run()
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.marker('portal').exists())
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.started('caddy'))

    def test_consumed_portal_url_withholds_recovery_and_keeps_ingress_closed(self):
        self.portal_state(True)
        self.secret_calls.clear()
        with mock.patch.object(deploy_run.Activator, 'recover', autospec=True, return_value=None) as recover:
            self.app.run()
        recover.assert_not_called()
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.started('caddy'))
        self.assertEqual(self.private_state('portal').data['pending'], {})


class SecretsStopTest(fixture.SecretsFixture, unittest.TestCase):
    def test_forced_reconcile_propagates_interruption(self):
        with mock.patch.object(self.reconcile, 'fetch', side_effect=InterruptedError('stop')):
            with self.assertRaises(InterruptedError):
                self.reconcile.run(force=True)

    def stopping(self):
        self.host.installed_candidate = self.stopping_candidate()

    def caddy_stopped(self):
        return any('stop' in args and 'trachuan-caddy.service' in args for args in self.restarts())

    def test_stop_during_classification_of_a_pending_portal_rotation_closes_ingress_before_reraising(self):
        self.portal(consumed=True)
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'auth_admin_portal_db_password': 1}, held=False, last_success_at=None)))
        self.stopping()
        with self.assertRaises(StopRequested):
            self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(self.caddy_stopped())
        self.assertTrue(self.marker('portal').exists())

    def test_stop_during_classification_with_nothing_pending_leaves_ingress_open(self):
        self.portal(consumed=True)
        self.installed['auth_admin_portal_db_password'] = b'synthetic-old'
        self.installed['server_admin_owner_email'] = self.values['server_admin_owner_email']
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        self.stopping()
        with self.assertRaises(StopRequested):
            self.reconcile.run(force=True)
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.marker('portal').exists())

    def test_stop_during_portal_provisioning_keeps_the_private_hold(self):
        self.portal()
        self.provision_error = StopRequested('updater interrupted')
        with self.assertRaises(StopRequested):
            self.reconcile.run(force=True)
        self.assertTrue(self.marker('portal').exists())
        self.assertFalse(self.paths.hold.exists())

    def test_stop_during_secure_ingress_classification_still_holds_and_stops_caddy(self):
        self.reconcile.data['pending'] = {'google_client_secret': 1}
        self.reconcile.storage.save()
        self.stopping()
        with self.assertRaises(StopRequested):
            self.reconcile.secure_ingress()
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(self.caddy_stopped())

    def test_stop_during_pending_classification_closes_ingress_before_reraising(self):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        app = deploy_run.Updater(self.paths, self.secret_runner)
        app.host.installed_candidate = self.stopping_candidate()
        with self.assertRaises(StopRequested):
            app.secret_pending()
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(self.caddy_stopped())

    def stopping_candidate(self):
        self.addCleanup(lambda: setattr(stop, 'flag', False))

        def installed():
            stop.request()
            raise StopRequested('updater interrupted')
        return installed


class StopHoldReleaseTest(fixture.SecretsFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        for directory in (self.paths.lock.parent, self.paths.backup_lock.parent, self.paths.mode.parent):
            directory.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.write_text('activate\n')
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        self.app = deploy_run.Updater(self.paths, self.secret_runner)
        self.app.registry = mock.Mock()
        self.app.registry.latest_rollback.return_value = None
        self.app.phases = ('secrets',)
        self.stop_next = False
        patch = mock.patch('updater.deploy_run.Verifier.images')
        patch.start()
        self.addCleanup(patch.stop)
        patch = mock.patch.object(self.app.store, 'installed', side_effect=self.candidate_or_stop)
        patch.start()
        self.addCleanup(patch.stop)
        self.portal()
        self.app.rules['secrets'].extend(('auth_admin_portal_db_password', 'server_admin_owner_email'))
        patch = mock.patch('updater.deploy_host.Host.provision_admin_portal', side_effect=self.provision)
        patch.start()
        self.addCleanup(patch.stop)

    def candidate_or_stop(self, state):
        if self.stop_next:
            self.addCleanup(lambda: setattr(stop, 'flag', False))
            stop.request()
            raise StopRequested('updater interrupted')
        return self.host.installed_candidate()

    def provision(self, allowed):
        if self.provision_error:
            raise self.provision_error

    def caddy_started(self):
        return any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts())

    def caddy_open(self):
        events = [args[2] for args in self.restarts()
                  if 'trachuan-caddy.service' in args and args[2] in ('start', 'stop')]
        return events[-1:] == ['start']

    def consume(self):
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text().replace(
            '[Container]\n', '[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n', 1))

    def test_a_hold_another_writer_set_is_reopened_once_the_portal_work_settles(self):
        self.host.hold()
        self.secret_calls.clear()
        self.app.run()
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.marker('portal').exists())

    def test_an_unconsumed_portal_that_cannot_settle_does_not_keep_the_hold(self):
        self.host.hold()
        self.provision_error = CommandError('synthetic')
        self.secret_calls.clear()
        self.app.run()
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())

    def test_the_hold_stays_while_a_consumed_portal_cannot_settle(self):
        self.consume()
        self.host.hold()
        self.provision_error = CommandError('synthetic')
        self.secret_calls.clear()
        self.app.run()
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())
        self.provision_error = None
        self.app.run()
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())

    def test_a_stop_while_classifying_with_nothing_pending_leaves_ingress_open(self):
        self.consume()
        self.installed['auth_admin_portal_db_password'] = b'synthetic-old'
        self.installed['server_admin_owner_email'] = self.values['server_admin_owner_email']
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        self.stop_next = True
        self.app.run()
        self.stop_next = False
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.marker('portal').exists())


class PortalRecreateTest(fixture.SecretsFixture, unittest.TestCase):
    def caddy_started(self):
        return any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts())

    def test_a_failed_reopen_keeps_the_hold_and_the_next_run_finishes_it(self):
        self.portal(consumed=True)
        with mock.patch.object(self.host, 'clear_hold', side_effect=OSError('hold unavailable')):
            self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.private_state('portal').data['pending'], {})
        self.assertFalse(self.marker('portal').exists())
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_started())
        self.secret_calls.clear()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())

    def test_a_marker_without_pending_work_never_recreates_and_the_hold_is_still_reopened(self):
        self.portal(consumed=True)
        names = {'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1}
        self.installed['auth_admin_portal_db_password'] = b'synthetic-old'
        self.installed['server_admin_owner_email'] = self.values['server_admin_owner_email']
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions=names, pending={}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')
        self.host.hold()
        self.secret_calls.clear()
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_started())
        self.assertFalse(any('start' in args and 'trachuan-server.service' in args for args in self.restarts()))
        self.assertFalse(self.marker('portal').exists())


if __name__ == '__main__':
    unittest.main()
