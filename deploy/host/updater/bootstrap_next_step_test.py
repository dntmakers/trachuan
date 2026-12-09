import json
import os
from types import SimpleNamespace
import unittest
from unittest import mock

from updater import deploy_ingress_hold_command as command
from updater import ingress_bootstrap_test as base
from updater.bootstrap_closed_start_test import ClosedStartTest
from updater.deploy_secrets_state import SecretsState
from updater.deploy_state import State


START = base.START
CLEAR_DEPLOY = 'caddy start skipped: deploy hold; next: trachuan-deploy hold clear deploy, then rerun bootstrap'
RESTORE = 'caddy start skipped: restore hold; next: trachuan-deploy hold clear restore once the restore is done, then '


class NextStepTest(base.BootstrapIngressTest):
    def setUp(self):
        super().setUp()
        patch = mock.patch('updater.deploy_ingress_resume.running_version', return_value=self.version)
        patch.start()
        self.addCleanup(patch.stop)

    def clear(self, name):
        ctx = SimpleNamespace(root=self.paths.root, owner=self.paths.trusted_owner, group=self.paths.trusted_group,
                              environ={}, runner=self.app.host.runner)
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            return command.clear_command(ctx, root_fd, name)
        finally:
            os.close(root_fd)

    def restore_hold(self):
        path = self.paths.holds_state / 'restore-hold'
        path.write_bytes(b'held\n')
        path.chmod(0o644)

    def skipped(self, message):
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('verify', message))
        self.assertNotIn(START, self.commands())

    def bootstrapped_host(self):
        self.surviving_state(self.target, 20, self.schema)
        self.paths.mode.write_text('verify\n')
        self.paths.mode.chmod(0o644)

    def run_next(self):
        self.app.phases = ()
        self.calls.clear()
        self.assertEqual(self.app.run(), 0)

    def assert_open(self):
        self.assertTrue(self._edge_running['caddy'])
        self.assertFalse(self.paths.hold.exists() or (self.paths.holds_state / 'restore-hold').exists())
        self.assertTrue(self.election.exists())

    def test_without_state_a_deploy_hold_names_the_clear_and_a_rerun_of_bootstrap(self):
        self.app.host.hold()
        self.skipped(CLEAR_DEPLOY)
        self.assertNotIn(base.TIMER, self.commands())
        self.assertEqual(self.clear('deploy'), 0)
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assertEqual(self.commands().count(START), 1)
        self.assert_open()

    def test_without_state_a_restore_hold_names_its_clear_and_a_rerun_of_bootstrap(self):
        self.restore_hold()
        self.skipped(RESTORE + 'rerun bootstrap')
        self.assertEqual(self.clear('restore'), 0)
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assert_open()

    def test_with_state_a_deploy_hold_names_the_run_that_reopens(self):
        self.bootstrapped_host()
        self.app.host.hold()
        self.skipped('caddy start skipped: deploy hold; next: trachuan-deploy run')
        self.assertNotIn(base.TIMER, self.commands())
        self.run_next()
        self.assert_open()

    def test_only_a_skip_the_updater_owns_enables_the_timer(self):
        for label, prepare, enabled in (
                ('deploy hold', lambda: self.app.host.hold(), False),
                ('restore hold', self.restore_hold, False),
                ('journal open', lambda: ClosedStartTest.journal(self, 'started'), True),
                ('public secret pending', lambda: (ClosedStartTest.rendered_units(self), ClosedStartTest.bootstrapped(self, 21),
                                                   ClosedStartTest.pending(self, 'secrets-state.json', {'google_client_secret': 2})),
                 True)):
            with self.subTest(label):
                self.setUp()
                if label != 'public secret pending':
                    self.bootstrapped_host()
                prepare()
                self.calls.clear()
                self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual(base.TIMER in self.commands(), enabled, self.message())

    def test_a_skip_that_names_the_run_enables_the_timer_or_says_it_could_not(self):
        self.bootstrapped_host()
        ClosedStartTest.journal(self, 'started')
        runner = self.app.host.runner

        def failing(args, **kwargs):
            if list(getattr(args, 'argv', args)) == base.TIMER:
                raise base.CommandError('timer enable failed', returncode=1)
            return runner(args, **kwargs)
        self.app.host.runner = failing
        self.skipped('caddy start skipped: deploy journal open; next: trachuan-deploy run; timer not enabled')

    def test_with_state_a_restore_hold_names_its_clear_and_then_the_run(self):
        self.bootstrapped_host()
        self.restore_hold()
        self.skipped(RESTORE + 'trachuan-deploy run')
        self.assertEqual(self.clear('restore'), 0)
        self.run_next()
        self.assert_open()


    def test_state_without_a_mode_file_is_treated_as_no_recorded_state(self):
        self.surviving_state(self.target, 20, self.schema)
        self.app.host.hold()
        self.skipped(CLEAR_DEPLOY)
        self.assertEqual(self.clear('deploy'), 0)
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assertEqual(self.paths.mode.read_text(), 'verify\n')
        self.assert_open()

    def test_state_without_a_mode_file_and_a_pending_public_secret_bootstraps_held_and_writes_the_mode(self):
        ClosedStartTest.rendered_units(self)
        self.surviving_state(self.target, 21, self.schema)
        ClosedStartTest.pending(self, 'secrets-state.json', {'google_client_secret': 2})
        self.skipped_held()
        self.assertEqual(self.paths.mode.read_text(), 'verify\n')

    def test_without_state_a_pending_public_secret_bootstraps_held_and_the_runs_reopen_once_it_is_replaced(self):
        ClosedStartTest.rendered_units(self)
        ClosedStartTest.pending(self, 'secrets-state.json', {'google_client_secret': 2})
        self.skipped_held()
        secrets = self.paths.state / 'secrets-state.json'

        def replaced(phase, *args, **kwargs):
            state = SecretsState(secrets)
            state.data['versions'].update(state.data['pending'])
            state.data['pending'] = {}
            state.save()
            return True
        self.app.phases = ('secrets',)
        with mock.patch('updater.deploy_run.Secrets.run', autospec=True, side_effect=replaced):
            self.app.run()
            self.assertEqual(SecretsState(secrets).data['pending'], {})
            self.assertFalse(self._edge_running['caddy'])
            self.assertEqual(self.app.run(), 0)
        self.assert_open()

    def skipped_held(self):
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('verify', 'caddy start skipped: public secret pending; next: trachuan-deploy run'))
        self.assertNotIn(START, self.commands())
        self.assertTrue(self.paths.hold.exists() and (self.paths.state / 'state.json').exists())

    def test_an_open_or_stopped_journal_without_a_mode_file_names_the_mode_write_before_the_run(self):
        for status, cause, then in (('started', 'deploy journal open', 'trachuan-deploy run'),
                                    ('stopped', 'deploy journal stopped', 'when the updater stops, in the deploy runbook')):
            with self.subTest(status):
                self.setUp()
                ClosedStartTest.rendered_units(self)
                ClosedStartTest.journal(self, status, mode=False)
                ClosedStartTest.pending(self, 'secrets-state.json', {'google_client_secret': 2})
                self.skipped('caddy start skipped: %s; next: write verify to /etc/trachuan/deploy-mode, then %s' % (cause, then))
                phases = []
                self.app.phases = ('secrets',)
                with mock.patch('updater.deploy_run.Secrets.run', autospec=True,
                                side_effect=lambda phase, *args, **kwargs: phases.append(1) or True):
                    self.assertEqual(self.app.run(), 1)
                    self.assertEqual((self.result_step(), phases), ('configuration', []))
                    self.assertEqual(State(self.paths.state / 'state.json').data['journal']['status'], status)
                    self.paths.mode.write_text('verify\n')
                    self.paths.mode.chmod(0o644)
                    self.app.run()
                self.assertEqual(phases, [1])

    def result_step(self):
        return json.loads(self.paths.result.read_bytes())['step']

def load_tests(loader, tests, pattern):
    return unittest.TestSuite(NextStepTest(name) for name in vars(NextStepTest) if name.startswith('test_'))


if __name__ == '__main__':
    unittest.main()
