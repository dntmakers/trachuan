import json
import unittest
from unittest import mock

from updater import deploy_ingress_edges as edges, deploy_run
from updater.deploy_ingress_edges import EdgeStopUnproven
from updater.activation_test import ActivationFixture, Crash
from updater.deploy_activate import ActivationDeferred, Activator
from updater.deploy_io import CommandError
from updater.deploy_ready import IDLE, OPEN, Reopen, combine, failed, line_of, merged
from updater.deploy_result import Result
from updater.deploy_state import State
from updater.reopen_report_test import ReportFixture


class SuccessWithheldTest(ReportFixture, unittest.TestCase):
    def during_corpus(self):
        seen = []

        def corpus(app, state, directory, mode, result):
            seen.append(self.result())
        patch = mock.patch.object(deploy_run.Updater, 'corpus', autospec=True, side_effect=corpus)
        patch.start()
        self.addCleanup(patch.stop)
        return seen

    def test_a_noop_does_not_publish_current_while_a_reopen_failure_is_remembered(self):
        self.break_with_a_new_version()
        self.app.phases = ('secrets', 'images', 'corpus')
        seen = self.during_corpus()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual((seen[0]['status'], seen[0]['step']), ('failed', 'ingress'))
        self.assertIn('ingress reopen failed', seen[0]['message'])

    def test_a_run_that_reopens_publishes_current_before_the_later_phases(self):
        self.app.phases = ('secrets', 'images', 'corpus')
        seen = self.during_corpus()
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(seen[0]['status'], 'current')

    def test_a_failure_remembered_from_recovery_blocks_a_verified_result(self):
        self.host.hold()
        self.installed['google_client_secret'] = self.bad
        self.paths.mode.write_text('verify\n')
        self.app.phases = ('images', 'corpus')
        seen = self.during_corpus()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual((seen[0]['status'], seen[0]['step']), ('failed', 'ingress'))

    def test_a_closure_by_broken_updater_state_blocks_current_before_the_later_phases(self):
        self.host.hold()
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.app.phases = ('images', 'corpus')
        seen = self.during_corpus()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual((seen[0]['status'], seen[0]['step']), ('failed', 'ingress'))
        self.assertIn('helper', seen[0]['message'])

    def test_a_pending_outcome_blocks_a_success_result(self):
        pending = Reopen('pending', 'ingress closed: secret replacement pending', None)
        result = Result(self.paths.result, self.paths.log)
        result.ingress = lambda: pending.reason
        for status in ('ok', 'current', 'verified', 'bootstrapped'):
            with self.subTest(status):
                result.write(status, 'complete', 'done')
                self.assertEqual((result.written['status'], result.written['step']), ('failed', 'ingress'))
                self.assertEqual(result.written['message'], pending.reason)
                self.assertNotEqual(result.written['last_success_at'], result.written['finished_at'])

    def test_a_later_failure_appends_to_the_ingress_failure_once(self):
        result = Result(self.paths.result, self.paths.log)
        result.ingress = lambda: 'ingress reopen failed; deploy hold kept: x'
        result.write('failed', 'images', 'image check failed')
        result.write('failed', 'images', 'image check failed; ingress reopen failed; deploy hold kept: x')
        self.assertEqual(result.written['message'], 'image check failed; ingress reopen failed; deploy hold kept: x')
        self.assertEqual(result.written['step'], 'ingress')

    def test_a_stopped_or_rolled_back_status_keeps_its_status_and_step(self):
        result = Result(self.paths.result, self.paths.log)
        result.ingress = lambda: 'ingress reopen failed; deploy hold kept: x'
        for status in ('stopped', 'rolled_back'):
            with self.subTest(status):
                result.write(status, 'recovery', 'recovered')
                self.assertEqual((result.written['status'], result.written['step']), (status, 'recovery'))
                self.assertTrue(result.written['message'].endswith('; ingress reopen failed; deploy hold kept: x'))

    def test_no_remembered_failure_changes_nothing(self):
        result = Result(self.paths.result, self.paths.log)
        result.ingress = lambda: None
        result.write('current', 'noop', 'manifest already seen')
        self.assertEqual((result.written['status'], result.written['message']), ('current', 'manifest already seen'))


class StaleOutcomeTest(ReportFixture, unittest.TestCase):
    activated = False

    def test_a_rollback_that_reopens_caddy_clears_the_remembered_failure(self):
        self.break_with_a_new_version()
        self.host.hold()
        original = deploy_run.Activator.activate

        def activate(activator, *args, **kwargs):
            self.healed = True
            self.error_step = 'migrate'
            return original(activator, *args, **kwargs)
        with mock.patch.object(deploy_run.Activator, 'activate', autospec=True, side_effect=activate):
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        report = self.result()
        self.assertEqual(report['status'], 'rolled_back')
        self.assertNotIn('ingress reopen failed', report['message'])
        self.assertNotIn('hold kept', report['message'])

    def test_a_rollback_that_cannot_reopen_keeps_the_remembered_failure(self):
        self.break_with_a_new_version()
        self.host.hold()
        original = deploy_run.Activator.activate

        def activate(activator, *args, **kwargs):
            self.error_step = 'migrate'
            return original(activator, *args, **kwargs)
        with mock.patch.object(deploy_run.Activator, 'activate', autospec=True, side_effect=activate):
            self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        self.assertIn('ingress reopen failed', self.result()['message'])


class DeferredReportTest(ReportFixture, unittest.TestCase):
    activated = False

    def deferred(self, step, done):
        state = State(self.state.path)
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(deploy_run.Activator, 'activate', side_effect=ActivationDeferred('hold')):
            self.app.activate(state, result, step, done, self.new)
        return result.written

    def test_a_deferred_rollback_reports_its_own_step_and_manifest(self):
        manifest = dict(release='r-3', sequence=3)
        written = self.deferred('rollback', ('ok', 'rollback', 'authorized rollback activated', 'a' * 64, manifest))
        self.assertEqual((written['status'], written['step']), ('skipped', 'rollback'))
        self.assertEqual((written['manifest_hash'], written['release'], written['sequence']), ('a' * 64, 'r-3', 3))
        self.assertIn('activation deferred', written['message'])

    def test_a_deferred_activation_keeps_the_caller_manifest(self):
        manifest = dict(release='r-9', sequence=9)
        self.app.manifest = dict(release='other', sequence=1)
        written = self.deferred('activate', ('ok', 'complete', 'release activated', 'b' * 64, manifest))
        self.assertEqual((written['step'], written['sequence']), ('activate', 9))

    def test_a_deferred_activation_after_a_failed_reopen_reports_both(self):
        self.break_with_a_new_version()
        self.host.hold()
        with mock.patch('updater.deploy_activate.gate_refusal', return_value='hold'):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('activation deferred', report['message'])
        self.assertIn('ingress reopen failed', report['message'])
        self.assertIsNone(State(self.state.path).data['journal'])

    def test_helper_drift_defers_the_activation_and_fails_the_run(self):
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        for _ in range(2):
            self.assertEqual(self.app.run(), 1)
            report = self.result()
            self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
            self.assertIn('activation deferred', report['message'])
            self.assertIn('helper', report['message'])
        self.assertIsNone(State(self.state.path).data['journal'])

    def test_a_restore_hold_defers_the_activation_with_status_skipped_and_exit_0(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(self.app.run(), 0)
        self.assertEqual((self.result()['status'], self.result()['step']), ('skipped', 'activate'))

    def test_a_deferred_activation_still_writes_its_ingress_line(self):
        self.host.hold()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(self.app.run(), 0)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('skipped', 'activate'))
        self.assertEqual([line['message'] for line in self.warnings()], ['ingress stays closed: hold'])


class FailureOrderTest(ReportFixture, unittest.TestCase):
    def failing_run(self, status):
        self.app.phases = ('images',)
        self.app.registry.fetch.side_effect = ValueError('synthetic fetch failure')
        self.state.data['journal'] = None if status is None else dict(
            target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
            status=status, step='install', authorization=None)
        self.state.save()
        with mock.patch.object(deploy_run.Updater, 'secret_pending', autospec=True, return_value=False) as pending, \
                mock.patch.object(deploy_run.Activator, 'recover', autospec=True, return_value=None):
            self.app.run()
        return pending.call_count

    def test_the_pending_check_does_not_run_again_when_no_recovery_is_due(self):
        for status in (None, 'activated', 'rolled_back'):
            with self.subTest(status):
                self.assertEqual(self.failing_run(status), 1)

    def test_the_pending_check_runs_when_a_recovery_is_due(self):
        for status in ('started', 'recovering', 'stopped'):
            with self.subTest(status):
                self.assertEqual(self.failing_run(status), 2)


class RollbackAfterFailedReopenTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def failing_at_the_edge(self, name, error):
        real = getattr(self.host, name)

        def action(*args, **kwargs):
            if State(self.state.path).data['journal']['step'] == 'rollback:edge':
                raise error
            return real(*args, **kwargs)
        patch = mock.patch.object(self.host, name, side_effect=action)
        patch.start()
        self.addCleanup(patch.stop)

    def rollback(self, step, hold=None, cancel=None):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        engine = Activator(self.state, self.store, self.host)
        engine.after_failed_reopen = True
        self.error_step = step
        if hold is not None:
            self.failing_at_the_edge('hold', hold)
        if cancel is not None:
            self.failing_at_the_edge('cancel_edge', cancel)
        return engine.recover(), engine

    def test_a_rollback_whose_edge_fails_with_the_hold_kept_commits_rolled_back(self):
        status, _ = self.rollback('rollback:edge')
        self.assertEqual(status, 'rolled_back')
        self.assertEqual(State(self.state.path).data['journal']['status'], 'rolled_back')
        self.assertTrue(self.paths.hold.exists())

    def test_a_rollback_edge_failure_without_a_hold_ends_stopped(self):
        status, _ = self.rollback('rollback:edge', hold=OSError('hold unavailable'))
        self.assertEqual(status, 'stopped')
        self.assertEqual(State(self.state.path).data['journal']['status'], 'stopped')
        self.assertFalse(self.paths.hold.exists())

    def test_a_rollback_edge_failure_with_ingress_unverified_ends_stopped(self):
        real = edges.ensure_edges_closed

        def proof(host, forced=()):
            if State(self.state.path).data['journal']['step'] == 'rollback:edge':
                raise EdgeStopUnproven('edge stop unproven: x')
            return real(host, forced)
        with mock.patch.object(edges, 'ensure_edges_closed', side_effect=proof):
            status, _ = self.rollback('rollback:edge', cancel=CommandError('stop failed'))
        self.assertEqual(status, 'stopped')
        self.assertEqual(State(self.state.path).data['journal']['status'], 'stopped')

    def test_a_rollback_edge_failure_whose_hold_proved_the_stop_commits_rolled_back(self):
        status, _ = self.rollback('rollback:edge', cancel=CommandError('stop failed'))
        self.assertEqual(status, 'rolled_back')
        self.assertTrue(self.paths.hold.exists())

    def test_a_rollback_failing_before_the_edge_ends_stopped(self):
        status, _ = self.rollback('rollback:migrate')
        self.assertEqual(status, 'stopped')
        self.assertEqual(State(self.state.path).data['journal']['status'], 'stopped')


class FailedMessageTest(ReportFixture, unittest.TestCase):
    def test_the_hold_is_kept_only_when_it_exists_and_ingress_is_verified(self):
        self.host.hold()
        self.assertIn('deploy hold kept', failed(self.host, ValueError('x')).reason)
        self.host.proven = False
        self.assertIn('ingress may be open unverified', failed(self.host, ValueError('x')).reason)
        self.host.proven = True
        self.paths.hold.unlink()
        self.assertIn('edges stopped without a hold', failed(self.host, ValueError('x')).reason)


class MergedOutcomeTest(unittest.TestCase):
    def test_an_idle_or_missing_outcome_never_replaces_a_remembered_one(self):
        failed, closed = Reopen('failed', 'x', None), Reopen('closed', 'helper', None)
        for old in (None, failed, closed):
            self.assertIs(merged(old, None), old)
            self.assertIs(merged(old, IDLE), old)
        self.assertIs(merged(failed, OPEN), OPEN)
        self.assertIs(merged(failed, closed), closed)
        self.assertIs(merged(None, failed), failed)

    def test_a_withheld_outcome_never_replaces_a_remembered_failure(self):
        failed, held = Reopen('failed', 'x', None), Reopen('closed', 'hold', None)
        self.assertIs(combine(failed, IDLE, held), failed)
        self.assertIs(combine(None, IDLE, held), held)
        self.assertIs(combine(None, OPEN, held), held)
        self.assertIs(combine(failed, OPEN, held), held)


class RememberedOutcomeTest(ReportFixture, unittest.TestCase):
    def test_a_phase_that_reports_idle_keeps_the_remembered_failure_and_the_result(self):
        self.app.reopen = Reopen('failed', 'ingress reopen failed; deploy hold kept: x', None)
        result = Result(self.paths.result, self.paths.log)
        result.ingress = lambda: line_of(self.app.reopen)
        result.write('current', 'noop', 'manifest already seen')
        stub = mock.Mock()
        stub.run.return_value = True
        stub.failed, stub.reopen, stub.withheld = False, IDLE, None
        stub.missing.return_value = None
        with mock.patch('updater.deploy_run.Secrets', return_value=stub):
            self.assertTrue(self.app.secrets(State(self.state.path), self.paths.state, 'activate', result))
        self.assertEqual(self.app.reopen.kind, 'failed')
        self.assertEqual((result.written['status'], result.written['step']), ('failed', 'ingress'))


class LastOutcomeTest(unittest.TestCase):
    def test_the_ingress_line_names_only_a_failed_or_pending_outcome(self):
        for outcome, line in ((None, None), (Reopen('open', '', None), None), (Reopen('idle', '', None), None),
                              (Reopen('closed', 'hold', None), None), (Reopen('failed', 'x', None), 'x'),
                              (Reopen('pending', 'y', None), 'y')):
            with self.subTest(outcome):
                self.assertEqual(line_of(outcome), line)


if __name__ == '__main__':
    unittest.main()
