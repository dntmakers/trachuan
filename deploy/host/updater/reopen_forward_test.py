import json
import unittest
from unittest import mock

from updater import deploy_run
from updater import secrets_test as fixture
from updater.deploy_io import canonical
from updater.deploy_state import State
from updater.test_user_support import fake_argv


class ForwardFixture(fixture.SecretsFixture):
    activated = True
    real_gate = True

    def setUp(self):
        super().setUp()
        if self.activated:
            self.engine.activate(self.new)
        for directory in (self.paths.lock.parent, self.paths.backup_lock.parent, self.paths.mode.parent):
            directory.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.write_text('activate\n')
        self.paths.policy.write_bytes(canonical(self.rules))
        self.bad = b'synthetic-broken-value'
        self.healed = False
        self.app = deploy_run.Updater(self.paths, self.runner_with_fault)
        self.app.registry = mock.Mock()
        self.app.registry.fetch.return_value = self.new.directory
        self.app.registry.latest_rollback.return_value = None
        self.app.phases = ('secrets', 'images')
        patch = mock.patch('updater.deploy_run.Verifier.images')
        patch.start()
        self.addCleanup(patch.stop)
        patch = mock.patch.object(self.app.store, 'installed', side_effect=lambda state: self.host.installed_candidate())
        patch.start()
        self.addCleanup(patch.stop)
        self.reconcile.data['versions'] = dict(self.versions)
        self.reconcile.storage.save()

    def runner_with_fault(self, args, input=None, **kwargs):
        argv = fake_argv(args)
        broken = self.installed['google_client_secret'] == self.bad and not self.healed
        if broken and argv[:1] == ['curl'] and 'https://trachuan.vn/' in argv:
            return b'000'
        return self.secret_runner(args, input=input, **kwargs)

    def break_with_a_new_version(self):
        self.values['google_client_secret'] = self.bad
        self.versions['google_client_secret'] = 2

    def fix_with_a_new_version(self):
        self.values['google_client_secret'] = b'synthetic-fixed-value'
        self.versions['google_client_secret'] = 3

    def result(self):
        return json.loads(self.paths.result.read_bytes())

    def caddy_open(self):
        events = [args[2] for args in self.restarts() if 'trachuan-caddy.service' in args and args[2] in ('start', 'stop')]
        return events[-1:] == ['start']

    def fetched(self):
        return [args[-1] for args, _, _ in self.secret_calls if len(args) > 2 and args[2].endswith('deploy_vault.py')]


class ReopenFixForwardTest(ForwardFixture, unittest.TestCase):
    def test_a_failed_reopen_is_reported_and_never_ok_while_closed(self):
        self.break_with_a_new_version()
        self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('ingress reopen failed', report['message'])

    def test_a_corrected_vault_version_lands_while_the_hold_is_kept(self):
        self.break_with_a_new_version()
        self.assertEqual(self.app.run(), 1)
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 1)
        self.assertIn('google_client_secret', self.fetched())
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.result()['step'], 'ingress')
        self.fix_with_a_new_version()
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        self.assertEqual(self.result()['status'], 'current')
        self.assertEqual(self.installed['google_client_secret'], b'synthetic-fixed-value')

    def test_an_interrupt_during_the_reopen_still_propagates(self):
        self.break_with_a_new_version()
        with mock.patch('updater.deploy_secrets.reopen_ingress', side_effect=InterruptedError('stop')):
            self.assertEqual(self.app.run(), 1)
        self.assertNotEqual(self.result().get('step'), 'ingress')


class ActivationHealsTest(ForwardFixture, unittest.TestCase):
    activated = False

    def test_a_fixing_release_activates_while_the_reopen_keeps_failing(self):
        self.break_with_a_new_version()
        original = deploy_run.Activator.activate

        def activate(activator, *args, **kwargs):
            self.healed = True
            return original(activator, *args, **kwargs)
        with mock.patch.object(deploy_run.Activator, 'activate', autospec=True, side_effect=activate):
            self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(State(self.state.path).data['active'], self.new.hash)
        self.assertTrue(self.caddy_open())
        self.assertEqual(self.result()['status'], 'ok')


class RecoveryFromFailureTest(ForwardFixture, unittest.TestCase):
    def test_failure_runs_recovery_only_for_an_open_journal(self):
        self.app.phases = ('images',)
        self.app.registry.fetch.side_effect = ValueError('synthetic fetch failure')
        for status, calls in ((None, 1), ('rolled_back', 1), ('activated', 1), ('started', 2), ('recovering', 2), ('stopped', 1)):
            with self.subTest(status):
                self.state.data['journal'] = None if status is None else dict(
                    target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                    status=status, step='install', authorization=None)
                self.state.save()
                with mock.patch.object(deploy_run.Activator, 'recover', autospec=True, return_value=None) as recover:
                    self.app.run()
                self.assertEqual(recover.call_count, calls)


if __name__ == '__main__':
    unittest.main()
