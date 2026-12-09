import json
import unittest
from unittest import mock

from updater import deploy_ingress_edges as edges
from updater.deploy_ingress_edges import gate_refusal, owner_held
from updater.deploy_io import CommandError, StopRequested
from updater.deploy_io import interrupt_of, interrupted, stop
from updater.deploy_user import UserCommand
from updater.test_user_support import fake_runner
from updater.deploy_ingress_edges import closers, run_closers
from updater.deploy_ingress_closing import ClosingBlocked
from updater.closing_record_test import stop_words
from updater.deploy_secret_scope import close_ingress, closing, public_pending
from updater.deploy_ready import PENDING, Reopen, report_ingress, stopped
from updater.deploy_result import Result
from updater.ingress_projection_test import selection
from updater.reopen_report_test import ReportFixture


HELD_BY_ANOTHER_OWNER = ('hold', 'ledger', 'enabled')
UPDATER_BROKEN = ('unreadable', 'projection', 'election', 'helper')


class ClosingTest(unittest.TestCase):
    def setUp(self):
        patch = mock.patch('updater.deploy_ingress_edges.record_first', return_value=('legacy', None))
        patch.start()
        self.addCleanup(patch.stop)

    def host(self):
        host = mock.Mock()
        calls = []
        for name in ('hold', 'cancel_edge', 'hold_for_interrupted_install', 'stop_edges_for_interrupted_install'):
            setattr(host, name, lambda name=name: calls.append(name))
        return host, calls

    def test_one_function_closes_with_the_hold_first_for_every_caller(self):
        host, calls = self.host()
        self.assertEqual(run_closers(closers(host)), [None, None])
        self.assertEqual(calls, ['hold', 'cancel_edge'])

    def test_the_interrupted_install_variant_uses_its_own_proofs(self):
        host, calls = self.host()
        run_closers(closers(host, True))
        self.assertEqual(calls, ['hold_for_interrupted_install', 'stop_edges_for_interrupted_install'])

    def test_one_walker_finds_the_interrupt_behind_a_cause_or_a_context(self):
        def contaminated():
            try:
                raise StopRequested('updater interrupted')
            except StopRequested:
                raise ValueError('closing failed')
        self.assertIsInstance(closing(contaminated), StopRequested)
        self.assertIsInstance(closing(mock.Mock(side_effect=StopRequested('x'))), StopRequested)
        cancelled = CommandError('cancelled')
        cancelled.__cause__ = InterruptedError('stop')
        self.assertIsInstance(closing(mock.Mock(side_effect=cancelled)), InterruptedError)
        self.assertIsNone(closing(mock.Mock(side_effect=ValueError('plain'))))

    def test_interrupted_and_the_closer_agree_on_every_chain(self):
        try:
            try:
                raise StopRequested('updater interrupted')
            except StopRequested:
                raise OSError('hold write failed')
        except OSError as context_only:
            chains = [context_only]
        chained = CommandError('x')
        chained.__cause__ = InterruptedError('stop')
        for error in (*chains, chained, ValueError('plain'), StopRequested('s')):
            with self.subTest(repr(error)):
                self.assertEqual(interrupted(error), interrupt_of(error) is not None)


class StopRequestedTest(ReportFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.addCleanup(lambda: setattr(stop, 'flag', False))

    def test_hold_ingress_after_a_stop_reports_that_the_hold_is_set_and_the_edge_stop_unproven(self):
        stop.request()
        suffix = stop_words(self.host)
        self.assertEqual(suffix, '; ingress hold set; caddy stop unproven')
        self.assertTrue(self.paths.hold.exists())

    def test_close_ingress_after_a_stop_raises_the_interrupt_itself(self):
        stop.request()
        with self.assertRaises(StopRequested):
            close_ingress(self.host)
        self.assertTrue(self.paths.hold.exists())

    def test_the_pending_check_after_a_stop_raises_the_interrupt_not_an_edge_failure(self):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        stop.request()
        with self.assertRaises(StopRequested):
            public_pending(self.paths, self.host, self.rules)
        self.assertTrue(self.paths.hold.exists())

    def test_every_interrupt_form_closes_ingress_while_classifying_and_propagates(self):
        (self.paths.state / 'secrets-state.json').write_text(json.dumps(dict(
            versions={}, pending={'google_client_secret': 2}, held=False, last_success_at=None)))
        cancelled = CommandError('cancelled')
        cancelled.__cause__ = InterruptedError('stop')
        for error in (StopRequested('updater interrupted'), InterruptedError('stop'), cancelled):
            with self.subTest(type(error).__name__):
                self.paths.hold.unlink(missing_ok=True)
                self.host.installed_candidate = mock.Mock(side_effect=error)
                with self.assertRaises(type(error)):
                    public_pending(self.paths, self.host, self.rules)
                self.assertTrue(self.paths.hold.exists())


class SecureIngressTest(ReportFixture, unittest.TestCase):
    def test_the_interrupt_behind_an_edge_failure_is_the_error_raised(self):
        from updater.deploy_activate import Activator
        from updater.deploy_ingress_edges import EdgeStopUnproven
        failure = EdgeStopUnproven('edge stop unproven: updater interrupted')
        failure.__cause__ = StopRequested('updater interrupted')
        engine = Activator(self.state, self.app.store, self.host)
        with mock.patch.object(self.host, 'hold', side_effect=failure):
            with self.assertRaises(StopRequested):
                engine.secure_ingress()

    def test_a_plain_failure_is_still_the_first_error(self):
        from updater.deploy_activate import Activator
        engine = Activator(self.state, self.app.store, self.host)
        with mock.patch.object(self.host, 'hold', side_effect=OSError('hold unavailable')):
            with self.assertRaises(ClosingBlocked) as caught:
                engine.secure_ingress()
        self.assertIsInstance(caught.exception.__cause__, OSError)


class HonourStopTest(unittest.TestCase):
    def setUp(self):
        self.addCleanup(lambda: setattr(stop, 'flag', False))

        @fake_runner
        def runner(args, **kwargs):
            return b'ran'
        self.runner = runner

    def test_every_command_form_honours_a_stop_request(self):
        self.assertEqual(self.runner(['systemctl', 'status']), b'ran')
        stop.request()
        for command in (['systemctl', 'status'], UserCommand('podman', ('ps',)), ('plain', 'tuple')):
            with self.subTest(command):
                with self.assertRaises(StopRequested):
                    self.runner(command)

    def test_a_cancel_command_is_checked_in_every_form(self):
        stop.request()
        caddy = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')
        self.assertEqual(self.runner(UserCommand(caddy[0], caddy[1:]), cancel=True, timeout=10), b'ran')
        for command in (UserCommand('podman', ('ps',)), ['curl', 'http://127.0.0.1/'], ('podman', 'ps'), list(caddy)):
            with self.subTest(command):
                with self.assertRaises(ValueError):
                    self.runner(command, cancel=True, timeout=10)


class OwnerMappingTest(unittest.TestCase):
    def test_one_function_names_the_closures_another_owner_holds(self):
        for reason in HELD_BY_ANOTHER_OWNER:
            self.assertTrue(owner_held(reason), reason)
        for reason in UPDATER_BROKEN:
            self.assertFalse(owner_held(reason), reason)

    def test_an_unknown_reason_is_never_held_by_another_owner(self):
        self.assertFalse(owner_held('anything else'))
        self.assertFalse(owner_held(None))


class RefusalReportTest(ReportFixture, unittest.TestCase):
    def reported(self, outcome, reached=True):
        result = Result(self.paths.result, self.paths.log)
        result.write('current', 'noop', 'manifest already seen')
        code = report_ingress(result, self.paths, outcome, 0, reached)
        return code, json.loads(self.paths.result.read_bytes())

    def test_a_closure_another_owner_holds_is_a_warning_and_keeps_the_result(self):
        for reason in HELD_BY_ANOTHER_OWNER:
            with self.subTest(reason):
                code, report = self.reported(Reopen('closed', reason, None))
                self.assertEqual(code, 0)
                self.assertEqual((report['status'], report['step']), ('current', 'noop'))
                self.assertEqual(self.warnings()[-1]['message'], 'ingress stays closed: ' + reason)

    def test_the_updaters_own_broken_state_fails_the_run_at_ingress(self):
        for reason in UPDATER_BROKEN:
            with self.subTest(reason):
                code, report = self.reported(Reopen('closed', reason, None))
                self.assertEqual(code, 1)
                self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
                self.assertIn(reason, report['message'])

    def test_a_pending_outcome_is_reported_as_failed(self):
        code, report = self.reported(PENDING)
        self.assertEqual(code, 1)
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertEqual(report['message'], PENDING.reason)

    def test_the_refusal_branch_with_no_outcome_keeps_the_result_for_another_owner(self):
        self.host.hold()
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        code, report = self.reported(None)
        self.assertEqual(code, 0)
        self.assertEqual(report['status'], 'current')
        self.assertEqual(self.warnings()[-1]['message'], 'ingress stays closed: hold')

    def test_the_refusal_branch_with_no_outcome_fails_the_run_for_broken_updater_state(self):
        self.host.hold()
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        code, report = self.reported(None)
        self.assertEqual(code, 1)
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('helper', report['message'])

    def test_an_open_gate_with_a_hold_and_no_outcome_fails_the_run(self):
        self.host.hold()
        code, report = self.reported(None)
        self.assertEqual(code, 1)
        self.assertEqual(report['message'], 'ingress closed; deploy hold kept')

    def test_a_run_that_never_reached_the_phases_adds_nothing(self):
        self.host.hold()
        code, report = self.reported(None, reached=False)
        self.assertEqual((code, report['status']), (0, 'current'))


class StoppedStateTest(ReportFixture, unittest.TestCase):
    def test_unreadable_state_is_not_stopped(self):
        self.state.path.write_bytes(b'{')
        self.assertFalse(stopped(self.paths))

    def test_any_error_reading_the_state_is_not_stopped(self):
        with mock.patch('updater.deploy_ready.deploy_state.State', side_effect=KeyError('journal')):
            self.assertFalse(stopped(self.paths))

    def test_an_interrupt_reading_the_state_propagates(self):
        for error in (StopRequested('updater interrupted'), InterruptedError('stop')):
            with self.subTest(type(error).__name__):
                with mock.patch('updater.deploy_ready.deploy_state.State', side_effect=error):
                    with self.assertRaises(type(error)):
                        stopped(self.paths)

    def test_a_stopped_journal_is_stopped(self):
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='stopped', step='recovery', authorization=None)
        self.state.save()
        self.assertTrue(stopped(self.paths))

    def test_an_unreadable_state_with_a_hold_and_an_open_gate_fails_closed(self):
        self.host.hold()
        self.state.path.write_bytes(b'{')
        result = Result(self.paths.result, self.paths.log)
        result.write('current', 'noop', 'manifest already seen')
        self.assertEqual(report_ingress(result, self.paths, None, 0, True), 1)


class BrokenStateRunTest(ReportFixture, unittest.TestCase):
    def test_helper_drift_fails_the_run(self):
        self.host.hold()
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('helper', report['message'])
        self.assertTrue(self.paths.hold.exists())

    def test_a_withdrawn_election_fails_the_run(self):
        self.host.hold()
        (self.paths.root / 'run/trachuan-ingress/election.json').unlink()
        self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('election', report['message'])

    def test_an_unreadable_projection_fails_the_run(self):
        self.host.hold()
        (self.paths.holds_state / 'ingress-capability.json').write_bytes(b'not a projection')
        self.assertEqual(gate_refusal(self.paths), 'unreadable')
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'failed')
        self.assertTrue(self.paths.hold.exists())

    def test_an_absent_projection_fails_the_run(self):
        self.host.hold()
        (self.paths.holds_state / 'ingress-capability.json').unlink()
        self.assertEqual(gate_refusal(self.paths), 'projection')
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'failed')

    def test_a_blocked_projection_fails_the_run(self):
        self.host.hold()
        (self.paths.holds_state / 'ingress-capability.json').write_bytes(selection(mode='blocked', floor='15').raw)
        self.assertEqual(gate_refusal(self.paths), 'projection')
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'failed')


class RefusalNeverRaisesTest(ReportFixture, unittest.TestCase):
    def test_any_error_in_the_projection_store_is_unreadable(self):
        for error in (OSError('no run'), RuntimeError('unexpected'), KeyError('mode')):
            with self.subTest(type(error).__name__):
                with mock.patch.object(edges, 'Projections', side_effect=error):
                    self.assertEqual(gate_refusal(self.paths), 'unreadable')

    def test_a_runtime_root_that_is_a_file_is_an_election_refusal(self):
        (self.paths.root / 'run').rename(self.paths.root / 'run-moved')
        (self.paths.root / 'run').write_bytes(b'not a directory')
        self.assertEqual(gate_refusal(self.paths), 'election')
        self.assertIn('election', UPDATER_BROKEN)

    def test_an_error_after_the_store_opened_is_unreadable(self):
        with mock.patch.object(edges, 'election_current', side_effect=RuntimeError('unexpected')):
            self.assertEqual(gate_refusal(self.paths), 'unreadable')


if __name__ == '__main__':
    unittest.main()
