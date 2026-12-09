import json
import unittest
from unittest import mock

from updater import deploy_ingress_owed as owed
from updater import deploy_run
from updater.deploy_io import CommandError, StopRequested, stop
from updater.deploy_state import State
from updater.reopen_forward_test import ForwardFixture
from updater.secrets_run_test import StopHoldReleaseTest
from updater.activation_test import ActivationFixture


class ReportFixture(ForwardFixture):
    def warnings(self):
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()]
        return [line for line in lines if line.get('level') == 'warning' and line.get('step') == 'ingress']

    def caddy_starts(self):
        return [args for args in self.restarts() if 'trachuan-caddy.service' in args and args[2] == 'start']


class ClosedByAnotherOwnerTest(ReportFixture, unittest.TestCase):
    def test_a_restore_hold_is_a_warning_that_names_the_reason(self):
        self.host.hold()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(self.paths.hold.exists())
        self.assertNotEqual(self.result()['status'], 'failed')
        self.assertEqual([line['message'] for line in self.warnings()], ['ingress stays closed: hold'])


class FailedReopenReportTest(ReportFixture, unittest.TestCase):
    def failed_ingress(self, code):
        self.assertEqual(code, 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('ingress reopen failed', report['message'])
        return report['message']

    def test_reopen_failure_with_corpus_failure(self):
        self.break_with_a_new_version()
        self.app.phases = ('secrets', 'images', 'corpus')
        with mock.patch.object(type(self.app), 'corpus', return_value=False):
            self.failed_ingress(self.app.run())
        self.assertTrue(self.paths.hold.exists())

    def test_reopen_failure_with_public_vault_blip(self):
        self.break_with_a_new_version()
        self.assertEqual(self.app.run(), 1)
        self.vault_error = 'smtp_username'
        code = self.app.run()
        self.assertEqual(code, 1)
        self.assertEqual(self.result()['step'], 'ingress')
        self.assertEqual(self.result()['status'], 'failed')
        self.assertTrue(self.paths.hold.exists())

    def test_a_later_failing_phase_keeps_its_reason_and_adds_the_ingress_failure(self):
        self.break_with_a_new_version()
        self.app.registry.fetch.side_effect = ValueError('synthetic fetch failure')
        message = self.failed_ingress(self.app.run())
        self.assertIn('synthetic fetch failure', message)

    def test_an_interrupted_run_still_reports_the_remembered_reopen_failure(self):
        self.break_with_a_new_version()
        self.addCleanup(lambda: setattr(stop, 'flag', False))

        def fetch(*args, **kwargs):
            stop.request()
            raise StopRequested('updater interrupted')
        self.app.registry.fetch.side_effect = fetch
        self.failed_ingress(self.app.run())

    def test_a_remembered_failure_is_reported_even_when_the_hold_could_not_be_set_again(self):
        self.break_with_a_new_version()
        self.secret_calls.clear()
        real = self.app.host.hold

        def hold():
            if self.caddy_starts():
                raise OSError('hold unavailable')
            return real()
        with mock.patch.object(self.app.host, 'hold', side_effect=hold):
            message = self.failed_ingress(self.app.run())
        self.assertIn('edges stopped without a hold; reopen record kept', message)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')

    def test_a_failed_reopen_is_not_retried_in_the_same_run_while_nothing_changed(self):
        self.break_with_a_new_version()
        self.app.phases = ('secrets', 'corpus')
        self.secret_calls.clear()

        def corpus(app, state, directory, mode, result):
            return app.secrets(state, directory, mode, result, force=True)
        with mock.patch.object(deploy_run.Updater, 'corpus', autospec=True, side_effect=corpus):
            self.failed_ingress(self.app.run())
        self.assertEqual(len(self.caddy_starts()), 1)

    def test_a_failed_reopen_is_retried_when_a_later_phase_replaced_a_secret(self):
        self.break_with_a_new_version()
        self.app.phases = ('secrets', 'corpus')

        def corpus(app, state, directory, mode, result):
            self.fix_with_a_new_version()
            return app.secrets(state, directory, mode, result, force=True)
        with mock.patch.object(deploy_run.Updater, 'corpus', autospec=True, side_effect=corpus):
            self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())

    def test_a_result_combined_with_a_failed_reopen_is_republished_when_a_later_phase_reopens(self):
        self.break_with_a_new_version()
        self.app.phases = ('secrets', 'images', 'corpus')
        seen = []

        def corpus(app, state, directory, mode, result):
            seen.append(self.result()['status'])
            self.fix_with_a_new_version()
            return app.secrets(state, directory, mode, result, force=True)
        with mock.patch.object(deploy_run.Updater, 'corpus', autospec=True, side_effect=corpus):
            self.assertEqual(self.app.run(), 0)
        self.assertEqual(seen, ['failed'])
        self.assertEqual((self.result()['status'], self.result()['step']), ('current', 'noop'))
        self.assertFalse(self.paths.hold.exists())

    def test_the_ingress_failure_is_logged_once(self):
        self.break_with_a_new_version()
        self.assertEqual(self.app.run(), 1)
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()]
        failed = [line for line in lines if line.get('status') == 'failed' and line.get('step') == 'ingress']
        self.assertEqual(len(failed), 1)

    def test_a_failure_remembered_from_recovery_is_reported_when_no_later_phase_reopens(self):
        self.host.hold()
        self.installed['google_client_secret'] = self.bad
        self.app.phases = ('images',)
        self.failed_ingress(self.app.run())
        self.assertTrue(self.paths.hold.exists())


class FailureStopTest(ReportFixture, unittest.TestCase):
    def test_a_stop_during_the_pending_check_of_a_failure_still_writes_the_result(self):
        self.app.phases = ('images',)
        self.app.registry.fetch.side_effect = ValueError('synthetic fetch failure')
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='stopped', step='recovery', authorization=None)
        self.state.save()
        self.addCleanup(lambda: setattr(stop, 'flag', False))
        calls = []

        def pending(paths, host, rules):
            calls.append(1)
            if len(calls) > 1:
                stop.request()
                raise StopRequested('updater interrupted')
            return False
        with mock.patch('updater.deploy_run.public_pending', side_effect=pending):
            self.assertEqual(self.app.run(), 1)
        self.assertGreater(len(calls), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'fetch'))


class HeldAtTheEndTest(ReportFixture, unittest.TestCase):
    def test_a_run_never_ends_current_while_the_hold_exists_and_the_gate_is_open(self):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        self.app.phases = ('images',)
        code = self.app.run()
        self.assertEqual(code, 1)
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))


class StoppedJournalTest(ReportFixture, unittest.TestCase):
    activated = False

    def test_a_stopped_journal_keeps_its_hold_without_an_ingress_failure(self):
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='stopped', step='recovery', authorization=None)
        self.state.save()
        self.paths.mode.write_text('verify\n')
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.result()['status'], 'verified')


class UnrelatedReleaseTest(ReportFixture, unittest.TestCase):
    activated = False

    def test_unrelated_release_with_broken_edge(self):
        self.break_with_a_new_version()
        code = self.app.run()
        data = State(self.state.path).data
        self.assertEqual(code, 1)
        self.assertEqual(data['journal']['status'], 'rolled_back')
        self.assertEqual(data['active'], self.old.hash)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.result()['status'], 'rolled_back')
        self.assertIn('ingress reopen failed', self.result()['message'])
        self.fix_with_a_new_version()
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())

    def test_vault_fix_with_journal_none(self):
        self.app.phases = ('secrets',)
        self.break_with_a_new_version()
        self.assertEqual(self.app.run(), 1)
        self.assertIsNone(State(self.state.path).data['journal'])
        self.fix_with_a_new_version()
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())


class RecoverInterruptTest(ActivationFixture, unittest.TestCase):
    def test_recover_propagates_an_interrupt_from_the_terminal_reopen(self):
        self.engine.activate(self.new)
        self.host.hold()
        for error in (InterruptedError('stop'), StopRequested('stop')):
            with self.subTest(type(error).__name__):
                with mock.patch.object(self.engine, 'resume_ingress', side_effect=error):
                    with self.assertRaises(type(error)):
                        self.engine.recover()


if __name__ == '__main__':
    unittest.main()
