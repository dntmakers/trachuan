import json
import unittest
from unittest import mock

from updater import deploy_ingress_edges as edges
from updater import deploy_ingress_owed as owed
from updater.activation_test import Crash
from updater.closing_class_test import ignoring_stops
from updater.closing_record_test import Ordered, secrets_message
from updater.deploy_activate import Activator
from updater.deploy_host_holds import HostHolds
from updater.deploy_io import CommandError, StopRequested, stop
from updater.deploy_result import Result
from updater.deploy_secret_scope import close_ingress, public_pending
from updater.deploy_state import State
from updater.portal_marker_test import PortalFixture
from updater.test_user_support import fake_argv


class CrashedFixture(Ordered):
    def crashed(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)

    def failure(self, error):
        self.app.step = 'activate'
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.app.host), State(self.state.path), error)
        return json.loads(self.paths.result.read_bytes())

    def failed_close(self, keep_record=True):
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        if keep_record:
            with first, second:
                edges.close_edges(self.edge)
            return
        owed.abandon_intent(self.paths)
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            edges.close_edges(self.edge)


class RolledBackResultTest(CrashedFixture, unittest.TestCase):
    def test_a_rollback_that_reopened_ingress_carries_no_closing_text_from_an_earlier_close(self):
        self.crashed()
        self.failed_close()
        self.assertIsNotNone(self.edge.last_close)
        result = self.failure(ValueError('migration failed'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertEqual(result['message'], 'migration failed')
        self.assertTrue(self.caddy_open())
        self.assertIsNone(self.edge.last_close)

    def test_a_closing_only_failure_before_a_rollback_that_reopened_says_nothing_stale(self):
        self.crashed()
        result = self.failure(edges.RecordUnwritable('reopen record unwritable'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertNotIn('unwritable', result['message'])
        self.assertNotIn('superseded', result['message'])

    def test_a_raw_closer_failure_in_the_recovery_reaches_the_result_through_the_describer(self):
        self.crashed()
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            result = self.failure(ValueError('migration failed'))
        self.assertTrue(result['message'].startswith('ingress close failed: ingress hold failed; reopen record kept'),
                        result['message'])
        self.assertIn('migration failed', result['message'])

    def test_a_rollback_that_did_not_reopen_keeps_the_outcome(self):
        self.crashed()
        self.failed_close(keep_record=False)
        with mock.patch.object(Activator, 'recover', return_value='rolled_back'):
            result = self.failure(ValueError('migration failed'))
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record unwritable; migration failed')


class OneCloseAfterAStartClearedTheLastOneTest(Ordered, unittest.TestCase):
    def test_a_start_inside_the_call_does_not_hide_that_no_close_happened(self):
        self.addCleanup(stop.clear)
        inner, after = self.edge.runner, []

        def runner(args, input=None, **kwargs):
            if stop.requested() and fake_argv(args)[:3] == ['systemctl', '--user', 'stop']:
                after.append(kwargs.get('cancel'))
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner
        self.edge.hold()
        self.assertIsNotNone(self.edge.last_close or self.edge.closes)

        def interrupted_after_a_start(*args):
            edges.edge_started(self.edge)
            stop.request()
            raise StopRequested('updater interrupted')
        with mock.patch('updater.deploy_secret_scope._public_pending', side_effect=interrupted_after_a_start):
            with self.assertRaises(StopRequested):
                public_pending(self.paths, self.edge, self.rules)
        self.assertEqual(after, [True])

    def test_a_close_made_inside_the_call_is_not_repeated_even_when_a_start_cleared_it(self):
        self.addCleanup(stop.clear)
        inner, after = self.edge.runner, []

        def runner(args, input=None, **kwargs):
            if stop.requested() and fake_argv(args)[:3] == ['systemctl', '--user', 'stop']:
                after.append(kwargs.get('cancel'))
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner

        def closes_then_a_start_clears_it(*args):
            stop.request()
            edges.close_edges(self.edge)
            edges.edge_started(self.edge, unverified=False)
            raise StopRequested('updater interrupted')
        with mock.patch('updater.deploy_secret_scope._public_pending', side_effect=closes_then_a_start_clears_it):
            with self.assertRaises(StopRequested):
                public_pending(self.paths, self.edge, self.rules)
        self.assertEqual(after, [True])


class NoLeakedOriginalTest(PortalFixture, unittest.TestCase):
    def test_a_private_partition_failure_does_not_name_a_later_public_closing_failure(self):
        self.settle(consumed=False)
        self.vault_error = 'auth_admin_portal_db_password'
        with mock.patch.object(self.reconcile, 'ready', side_effect=edges.RecordUnwritable('reopen record unwritable')):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(secrets_message(self.paths), 'reopen record unwritable')

    def test_the_longest_failure_text_keeps_the_whole_outcome_inside_the_160_characters_the_watch_keeps(self):
        outcome = 'projection mode unreadable; no hold set; reopen record unwritable; caddy stop unproven'
        error = edges.RecordUnwritable('x')
        error.original = 'portal: ' + 'auth_admin_portal_database_url' + ': ' + 'X' * 80
        with mock.patch.object(edges, 'describe_close', return_value=outcome):
            self.reconcile.host.last_close = object()
            self.reconcile.block(error)
        message = secrets_message(self.paths)
        self.assertLessEqual(len('ingress close failed: ' + outcome), 160)
        self.assertEqual(message[:160][:len('ingress close failed: ' + outcome)], 'ingress close failed: ' + outcome)
        self.assertGreater(len(message), 160)


class EveryClosingFailureGoesThroughTheDescriberTest(Ordered, unittest.TestCase):
    def test_a_stop_unproven_from_the_pending_check_reaches_the_result_through_the_describer(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        ignoring_stops(self.edge)
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 1)
        message = json.loads(self.paths.result.read_bytes())['message']
        self.assertTrue(message.startswith('ingress close failed: '), message)
        self.assertIn('caddy stop', message)
        self.assertNotEqual(message, 'caddy stop unproven')

    def test_a_record_failure_from_a_close_in_the_run_carries_the_hold_and_record_parts(self):
        first, second = self.unholdable()
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.app.phases = ('images',)
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.assertEqual(self.app.run(), 1)
        message = json.loads(self.paths.result.read_bytes())['message']
        self.assertIn('ingress hold failed; reopen record unwritable', message)


class RecoveryErrorKeepsTheClosingFailureTest(CrashedFixture, unittest.TestCase):
    def test_an_error_raised_by_the_recovery_leaves_the_state_text_in_front_of_the_original_reason(self):
        self.crashed()
        self.failed_close(keep_record=False)
        with mock.patch.object(Activator, 'recover', side_effect=edges.RecordUnwritable('reopen record unwritable')):
            result = self.failure(ValueError('migration failed'))
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record unwritable; migration failed')


class ShortCircuitTest(Ordered, unittest.TestCase):
    def test_the_closure_check_after_a_stop_request_raises_the_interrupt_and_issues_no_stop(self):
        self.addCleanup(stop.clear)
        self.edge.hold()
        issued = []
        inner = self.edge.runner

        def runner(args, input=None, **kwargs):
            if fake_argv(args)[:3] == ['systemctl', '--user', 'stop']:
                issued.append(1)
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner
        stop.request()
        with self.assertRaises(StopRequested):
            edges.edges_closed(self.edge, Result(self.paths.result, self.paths.log, host=self.edge))
        self.assertEqual(issued, [])

    def test_an_interrupt_inside_the_closure_proof_surfaces_as_the_interrupt_not_an_edge_failure(self):
        self.edge.hold()
        unproven = edges.EdgeStopUnproven('edge stop unproven: updater interrupted')
        unproven.__cause__ = StopRequested('updater interrupted')
        with mock.patch.object(edges, 'ensure_edges_closed', side_effect=unproven):
            with self.assertRaises(StopRequested):
                edges.edges_closed(self.edge, Result(self.paths.result, self.paths.log, host=self.edge))


class SurvivingMutantsTest(Ordered, unittest.TestCase):
    def test_a_result_too_large_after_a_withheld_rotation_still_closes_before_any_hold(self):
        from updater.deploy_result import ResultTooLarge
        from updater.deploy_secret_scope import IngressClosed
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.paths.hold.unlink(missing_ok=True)
        with mock.patch.object(self.reconcile, 'reconcile', side_effect=IngressClosed('hold')), \
                mock.patch.object(self.reconcile, 'conclude', side_effect=ResultTooLarge('result too large')):
            with self.assertRaises(ResultTooLarge):
                self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())

    def test_one_outcome_survives_from_securing_to_the_run_result(self):
        first, second = self.unholdable()
        engine = Activator(self.state, self.store, self.edge)
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            combined = engine.secured(ValueError('migration failed'))
        self.assertIsNone(combined)
        self.app.step = 'activate'
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.edge), None, ValueError('migration failed'))
        message = json.loads(self.paths.result.read_bytes())['message']
        self.assertEqual(message.count('ingress close failed'), 1, message)
        self.assertIn('migration failed', message)
        self.assertIn('reopen record unwritable', message)

    def test_a_proof_that_covers_only_the_connector_leaves_the_caddy_proof_unset(self):
        self.edge.proven = False
        edges.ensure_edges_closed(self.edge, edges.CONNECTOR)
        self.assertFalse(self.edge.proven)

    def test_close_ingress_names_a_stop_command_that_failed_when_nothing_proves_the_stop(self):
        unproven = edges.EdgeStopUnproven('edge stop unproven: x')
        with mock.patch.object(edges, 'ensure_edges_closed', side_effect=unproven), \
                mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            with self.assertRaisesRegex(edges.StopUnproven, 'caddy stop failed'):
                close_ingress(self.edge)


class PartitionCodeTest(PortalFixture, unittest.TestCase):
    def test_a_placeholder_vault_id_gives_the_same_code_in_the_partition_failure_list(self):
        self.settle(consumed=False)
        self.reconcile.rules['vault_id'] = 'REPLACE'
        with mock.patch.object(self.reconcile, 'portal', side_effect=ValueError('placeholder')):
            self.assertIn('portal: state: PlaceholderVault', self.reconcile.private())


class RawClosingFailuresTest(CrashedFixture, unittest.TestCase):
    def stopped_journal(self):
        journal = dict(target=self.new.hash, previous=self.state.data['active'], baseline=1, restart_postgres=False,
                       status='stopped', step='recovery', authorization=None)
        self.state.data['journal'] = journal
        self.state.save()

    def message(self):
        return json.loads(self.paths.result.read_bytes())['message']

    def test_a_stopped_journal_with_a_hold_that_cannot_be_written_reports_the_described_outcome(self):
        self.stopped_journal()
        first, second = self.unholdable()
        self.app.phases = ('images',)
        with first, second:
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.message(), 'ingress close failed: ingress hold failed; reopen record kept')

    def test_an_open_journal_with_a_hold_that_cannot_be_written_never_reports_the_bare_raw_text(self):
        self.crashed()
        first, second = self.unholdable()
        self.app.phases = ('images',)
        with first, second:
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.message(), 'deploy hold unavailable')

    def test_a_raw_closer_error_inside_the_recovery_with_a_hold_on_disk_gets_no_lead(self):
        self.crashed()
        first, second = self.unholdable()
        with first, second:
            result = self.failure(ValueError('migration failed'))
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(result['message'], 'migration failed')

    def test_a_raw_closer_error_inside_the_recovery_with_no_hold_leads_with_the_outcome(self):
        self.crashed()
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            result = self.failure(ValueError('migration failed'))
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record kept; migration failed')

    def test_the_one_place_that_raises_a_close_failure_wraps_a_raw_error_with_the_closer_name(self):
        first, second = self.unholdable()
        with first, second:
            closed = edges.close_edges(self.edge)
        failure = closed.failure()
        self.assertIsInstance(failure, edges.ClosingBlocked)
        self.assertIsInstance(failure.__cause__, OSError)
        self.assertEqual(str(failure), 'deploy hold unavailable')


class LatestCloseWordsTheResultTest(CrashedFixture, unittest.TestCase):
    def test_an_unreadable_mode_activation_is_worded_once_from_the_latest_close(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        with mock.patch.object(edges, 'mode_of', return_value=None):
            with self.assertRaises(edges.ModeUnreadable) as caught:
                self.engine.activate(newer)
            result = self.failure(caught.exception)
        message = result['message']
        self.assertEqual(message.count('ingress close failed'), 1, message)
        self.assertTrue(message.startswith('ingress close failed: projection mode unreadable; no hold set; reopen record kept'),
                        message)

    def test_a_stale_activation_outcome_is_dropped_when_the_recovery_close_persisted_a_hold(self):
        self.crashed()
        self.failed_close(keep_record=False)
        with mock.patch('updater.deploy_store.Store.load', side_effect=ValueError('previous manifest unreadable')):
            result = self.failure(ValueError('migration failed'))
        self.assertEqual(result['status'], 'stopped')
        self.assertNotIn('reopen record unwritable', result['message'])
        self.assertEqual(result['message'], 'migration failed; previous manifest unreadable')


class SurvivingMutantTestsRound21(Ordered, unittest.TestCase):
    def test_an_interrupted_install_close_under_a_stop_request_reads_unproven_not_failed(self):
        self.addCleanup(stop.clear)
        stop.request()
        closed = edges.close_edges(self.edge, True)
        self.assertIsInstance(closed.errors[-1], StopRequested)
        self.assertEqual(edges.describe_close(self.edge, closed, 'stop'), 'caddy stop unproven')

    def test_the_running_check_treats_failed_as_stopped_and_active_or_activating_as_running(self):
        for state, running in (('failed', False), ('inactive', False), ('active', True), ('activating', True)):
            with self.subTest(state), mock.patch.object(edges, 'unit_property', return_value=state):
                self.assertEqual(edges._running(self.edge, 'caddy'), running)


class StateRuleTest(CrashedFixture, unittest.TestCase):
    def interrupted_install(self):
        self.state.data['installed_bundle'] = None
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.state.data['active'], baseline=1,
                                          restart_postgres=False, status='started', step='install', authorization=None)
        self.state.save()

    def test_a_rollback_of_an_interrupted_install_that_ends_failed_names_the_last_close(self):
        self.interrupted_install()
        ignoring_stops(self.edge)
        result = self.failure(ValueError('install failed'))
        self.assertEqual(result['message'], 'ingress close failed: caddy stop unproven; install failed')

    def test_an_earlier_failed_hold_does_not_hide_the_last_closes_unproven_stop(self):
        self.interrupted_install()
        self.failed_close()
        self.edge.systemctl('start', 'caddy')
        ignoring_stops(self.edge)
        result = self.failure(ValueError('install failed'))
        self.assertEqual(result['message'], 'ingress close failed: caddy stop unproven; install failed')
        self.assertNotIn('deploy hold unavailable', result['message'])

    def test_a_later_close_that_cannot_write_the_hold_still_leads_the_activation_failure(self):
        self.crashed()
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()

        def pending(app):
            close_ingress(app.host)
            return True
        with first, second, mock.patch.object(type(self.app), 'secret_pending', pending):
            result = self.failure(ValueError('migration failed'))
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record kept; migration failed')

    def test_a_rollback_whose_reopen_the_gate_refused_is_reported_as_closed_not_as_reopened(self):
        self.crashed()
        with mock.patch('updater.deploy_ready.gate_refusal', return_value='hold'):
            self.app.phases = ('images',)
            self.assertEqual(self.app.run(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'rolled_back')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())
        self.assertIn('ingress stays closed: hold', self.paths.log.read_text())

    def test_a_raw_hold_error_in_the_activation_names_the_closer(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        real = HostHolds.set_hold
        calls = []

        def once(holds, name):
            calls.append(name)
            if len(calls) == 1:
                raise OSError(5, 'input/output error')
            return real(holds, name)
        with mock.patch.object(HostHolds, 'set_hold', once):
            with self.assertRaises(edges.ClosingBlocked) as caught:
                self.engine.activate(newer)
        self.assertEqual(str(caught.exception), 'deploy hold unavailable')
        self.assertIsInstance(caught.exception.__cause__, OSError)
        self.app.host, self.app.step = self.host, 'activate'
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.edge), None, caught.exception)
        self.assertEqual(json.loads(self.paths.result.read_bytes())['message'], 'deploy hold unavailable')

    def test_a_raw_stop_error_in_the_activation_names_the_closer(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        real = self.host.systemctl

        def failing(action, *names):
            if action == 'stop' and 'caddy' in names and 'web' not in names:
                raise CommandError('stop failed')
            return real(action, *names)
        with mock.patch.object(self.host, 'systemctl', side_effect=failing):
            with self.assertRaises(edges.ClosingBlocked) as caught:
                self.engine.activate(newer)
        self.assertEqual(str(caught.exception), 'edge stop failed')

    def test_the_wrapper_text_for_an_unproven_stop_is_edge_stop_unproven(self):
        with mock.patch.object(self.edge, 'cancel_edge', side_effect=edges.EdgeStopUnproven('edge stop unproven: x')):
            failure = edges.close_edges(self.edge).failure()
        self.assertEqual(str(failure), 'edge stop unproven')
        self.assertIsInstance(failure.__cause__, edges.EdgeStopUnproven)
