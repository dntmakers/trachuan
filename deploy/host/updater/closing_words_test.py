import json
import unittest
from pathlib import PosixPath
from unittest import mock

from updater import deploy_ingress_edges as edges
from updater import deploy_ingress_owed as owed
from updater.closing_record_test import EIO, Ordered, stop_words, secrets_message
from updater.deploy_activate import Activator
from updater.deploy_io import CommandError, StopRequested, interrupted, stop
from updater.deploy_ready import reopen_ingress
from updater.deploy_result import ResultTooLarge
from updater.deploy_secret_scope import IngressClosed, close_ingress, public_pending
from updater.deploy_state import State
from updater.portal_marker_test import PortalFixture
from updater.ingress_owed_test import elect_with_owed, owed_record
from updater.deploy_ingress_resume import start_election
from updater.deploy_result import Result
from updater.world_test import FrameworksCase, LawCase


class HoldIngressWordsTest(Ordered, unittest.TestCase):
    def nothing_persists(self):
        first, second = self.unholdable()
        return first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space'))

    def test_a_healthy_close_says_only_that_caddy_stopped(self):
        self.assertEqual(stop_words(self.edge), '; caddy stopped')

    def test_hold_set_is_said_only_when_the_hold_file_is_present_after_a_stop_request(self):
        self.addCleanup(stop.clear)
        stop.request()
        text = stop_words(self.edge)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(text, '; ingress hold set; caddy stop unproven')

    def test_nothing_persisted_says_so_in_every_state_of_the_proof(self):
        for requested, ending in ((False, 'caddy stopped'), (True, 'caddy stop unproven')):
            with self.subTest(stop_requested=requested):
                self.setUp()
                self.addCleanup(stop.clear)
                one, two, three = self.nothing_persists()
                if requested:
                    stop.request()
                with one, two, three:
                    text = stop_words(self.edge)
                stop.clear()
                self.assertFalse(self.paths.hold.exists())
                self.assertEqual(text, '; ingress hold failed; reopen record unwritable; ' + ending)
                self.assertNotIn('hold set', text)

    def test_a_record_that_persisted_without_a_hold_says_so(self):
        first, second = self.unholdable()
        with first, second:
            self.assertEqual(stop_words(self.edge), '; ingress hold failed; reopen record kept; caddy stopped')

    def test_a_failed_cancel_after_a_proven_stop_is_not_a_failure(self):
        with mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            self.assertEqual(stop_words(self.edge), '; caddy stopped')

    def test_a_failed_cancel_with_no_proof_is_named_a_failed_stop(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)
        with mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            self.assertEqual(stop_words(self.edge),
                             '; projection mode unreadable; no hold set; reopen record kept; caddy stop failed')

    def test_a_close_already_done_in_the_run_is_described_not_repeated(self):
        first, second = self.unholdable()
        with first, second:
            text = stop_words(self.edge)
        self.edge.runner = mock.Mock(side_effect=AssertionError('closed again'))
        self.assertEqual(stop_words(self.edge), text)

    def test_a_close_is_repeated_when_the_hold_changed_since(self):
        stop_words(self.edge)
        self.paths.hold.unlink()
        first, second = self.unholdable()
        with first, second:
            self.assertEqual(stop_words(self.edge), '; ingress hold failed; reopen record kept; caddy stopped')

    def test_a_started_caddy_forgets_the_last_close(self):
        stop_words(self.edge)
        self.assertIsNotNone(self.edge.last_close)
        self.edge.systemctl('start', 'caddy')
        self.assertIsNone(self.edge.last_close)


class CancelEdgeUnderStopTest(Ordered, unittest.TestCase):
    def test_a_stop_request_skips_the_proof_and_reports_unproven_after_one_stop_command(self):
        self.addCleanup(stop.clear)
        self.edge.systemctl('start', 'caddy')
        stop.request()
        before = len(self.restarts())
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.cancel_edge()
        self.assertEqual(len(self.restarts()) - before, 1)
        self.assertTrue(self.edge.unverified_ingress)


class SurvivingMutantTest(Ordered, unittest.TestCase):
    def test_an_activation_keeps_reopen_record_unwritable_over_an_ordinary_hold_error(self):
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            with self.assertRaises(edges.RecordUnwritable):
                self.engine.activate(self.new)

    def test_an_interrupt_while_writing_the_record_is_late_even_when_the_mode_is_unreadable(self):
        with mock.patch.object(edges, 'mode_of', return_value=None), \
                mock.patch.object(owed, 'intend', side_effect=StopRequested('updater interrupted')):
            closed = edges.close_edges(self.edge)
        self.assertEqual(closed.steps, [edges.STOP_FAILED])
        self.assertIsInstance(closed.late(), StopRequested)

    def test_a_hold_that_cannot_be_read_does_not_count_as_persisted(self):
        real = PosixPath.exists

        def exists(path, *args, **kwargs):
            if path == self.paths.hold:
                raise EIO
            return real(path, *args, **kwargs)
        with mock.patch.object(PosixPath, 'exists', exists), \
                mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            closed = edges.close_edges(self.edge)
        self.assertTrue(closed.fatal)

    def test_a_failed_reopen_keeps_the_record_and_the_owed_start_when_the_hold_cannot_be_read(self):
        elect_with_owed(self.paths)
        self.edge.hold()
        unreadable = []
        real = PosixPath.exists

        def exists(path, *args, **kwargs):
            if unreadable and path == self.paths.hold:
                raise EIO
            return real(path, *args, **kwargs)

        def probe(*args, **kwargs):
            unreadable.append(1)
            raise ValueError('edge probe failed')
        with mock.patch.object(PosixPath, 'exists', exists), mock.patch.object(self.edge, 'probe', side_effect=probe):
            outcome = reopen_ingress(self.edge, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'failed')
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertTrue(owed_record(self.paths))

    def test_a_skipped_start_keeps_the_owed_record_when_the_hold_cannot_be_read(self):
        elect_with_owed(self.paths)
        self.paths.hold.write_bytes(b'held\n')
        real = PosixPath.exists

        def exists(path, *args, **kwargs):
            if path == self.paths.hold:
                raise EIO
            return real(path, *args, **kwargs)
        with mock.patch.object(PosixPath, 'exists', exists):
            start_election(self.paths, self.edge, Result(self.paths.result, self.paths.log, host=self.edge), reconciled=True, closed=True)
        self.assertTrue(owed_record(self.paths))

    def test_a_hold_with_an_unproven_stop_is_never_called_a_failed_hold(self):
        self.edge.systemctl('start', 'caddy')
        engine = Activator(self.state, self.store, self.edge)
        unproven = edges.EdgeStopUnproven('edge stop unproven: x')
        with mock.patch('updater.deploy_ingress_edges.ensure_edges_closed', side_effect=unproven), \
                mock.patch.object(edges, 'ensure_edges_closed', side_effect=unproven):
                self.assertIsNone(engine.secured(ValueError('migration failed')))
        text = edges.closing_lead(self.edge, 'migration failed')
        self.assertEqual(text, 'ingress close failed: caddy stop unproven; migration failed')
        self.assertNotIn('hold failed', text)


class SecretsRunClosingTest(Ordered, unittest.TestCase):
    def pending(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()

    def secrets_json(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def test_a_blocked_close_raised_while_handling_an_interrupt_lets_the_interrupt_through(self):
        self.pending()
        with mock.patch.object(self.reconcile, 'reconcile', side_effect=StopRequested('updater interrupted')), \
                mock.patch('updater.deploy_secret_scope.close_ingress', side_effect=edges.RecordUnwritable('reopen record unwritable')):
            with self.assertRaises(StopRequested):
                self.reconcile.run(force=True)
        self.assertFalse(self.paths.result.with_name('secrets.json').exists())

    def test_a_blocked_close_clears_a_withheld_rotation_so_the_run_reports_the_closing_failure(self):
        self.fix_with_a_new_version()
        with mock.patch.object(self.reconcile, 'reconcile', side_effect=IngressClosed('hold')), \
                mock.patch.object(self.reconcile, 'conclude', side_effect=edges.RecordUnwritable('reopen record unwritable')):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertIsNone(self.reconcile.withheld)
        self.assertIsNone(self.reconcile.reopen)
        self.assertEqual(secrets_message(self.paths), 'reopen record unwritable')

    def test_a_blocked_close_after_a_vault_failure_names_both(self):
        self.pending()
        self.vault_error = 'google_client_secret'
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(secrets_message(self.paths), 'ingress close failed: ingress hold failed; reopen record unwritable; google_client_secret: NotAuthorizedOrNotFound')
        self.assertEqual(self.secrets_json()['kind'], 'withheld')


class ProbeFormsTest(unittest.TestCase):
    def test_every_form_of_a_direct_hold_probe_is_flagged_and_other_calls_are_not(self):
        from updater.closing_report_test import direct_probes
        flagged = direct_probes('''
paths.hold.exists()
paths.hold.is_file()
paths.hold.stat()
paths.hold.lstat()
os.path.exists(paths.hold)
os.path.lexists(self.paths.hold)
os.stat(paths.hold)
os.lstat(self.paths.hold)
''')
        self.assertEqual(len(flagged), 8)
        self.assertEqual(direct_probes('paths.hold.read_bytes()\nos.path.join(paths.state, "x")\npaths.holds_state.exists()'), [])


class PrepareMessageMixin:
    def test_a_described_closing_failure_reaches_the_release_result(self):
        self.prepare.return_value = 'ingress close failed: ingress hold failed; reopen record unwritable'
        self.assertFalse(self.run_phase('activate'))
        self.assertEqual((self.result()['status'], self.result()['message']),
                         ('failed', 'ingress close failed: ingress hold failed; reopen record unwritable'))

    def test_a_plain_refusal_keeps_the_pending_message(self):
        self.prepare.return_value = False
        self.assertFalse(self.run_phase('activate'))
        self.assertEqual(self.result()['message'], 'secret replacement pending before ' + self.kind.label + ' activation')


class LawPrepareTest(PrepareMessageMixin, LawCase, unittest.TestCase):
    pass


class FrameworksPrepareTest(PrepareMessageMixin, FrameworksCase, unittest.TestCase):
    pass


class ProvenStaysFreshTest(Ordered, unittest.TestCase):
    def proven(self):
        self.edge.proven, self.edge.last_close = True, object()

    def assert_forgotten(self):
        self.assertFalse(self.edge.proven)
        self.assertIsNone(self.edge.last_close)

    def test_a_caddy_start_through_the_host_forgets_the_proof(self):
        self.proven()
        self.edge.systemctl('start', 'caddy')
        self.assert_forgotten()

    def test_a_connector_start_forgets_the_proof_but_keeps_the_last_close(self):
        self.proven()
        kept = self.edge.last_close
        with self.assertRaises(ValueError):
            self.edge.start_connector()
        self.assertFalse(self.edge.proven)
        self.assertIs(self.edge.last_close, kept)

    def test_the_election_and_bootstrap_start_forgets_the_proof(self):
        from updater.deploy_ingress_resume import start_caddy
        self.proven()
        start_caddy(self.edge, Result(self.paths.result, self.paths.log, host=self.edge))
        self.assert_forgotten()

    def test_a_reopen_forgets_the_proof(self):
        self.edge.hold()
        self.assertTrue(self.edge.proven)
        outcome = reopen_ingress(self.edge, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'open')
        self.assertFalse(self.edge.proven)

    def test_a_run_starts_with_no_proof(self):
        seen = []
        self.proven()
        with mock.patch.object(type(self.app), 'locked', side_effect=lambda result: seen.append(self.app.host.proven) or 0):
            self.app.run()
        self.assertEqual(seen, [False])
        self.assertIsNone(self.app.host.last_close)

    def test_a_stale_proof_never_lets_cancel_edge_skip_the_proof(self):
        self.edge.hold()
        self.edge.systemctl('start', 'caddy')
        self.ignore_stops()
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.cancel_edge()

    def ignore_stops(self):
        inner = self.edge.runner

        def runner(args, input=None, **kwargs):
            from updater.closing_report_test import fake_stop
            if fake_stop(args):
                return b''
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner


class StopWordsTest(Ordered, unittest.TestCase):
    def ignore_stops(self):
        ProvenStaysFreshTest.ignore_stops(self)

    def test_a_cancel_refused_under_a_stop_request_is_never_worded_stopped(self):
        self.addCleanup(stop.clear)
        self.edge.systemctl('start', 'caddy')
        stop.request()
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.cancel_edge()
        self.assertTrue(self.edge.edge_cancelled)
        self.assertTrue(stop_words(self.edge, False).endswith('; caddy stop unproven'))

    def test_a_failed_hold_proof_and_a_failed_cancel_say_the_stop_failed(self):
        first, second = self.unholdable()
        unproven = edges.EdgeStopUnproven('edge stop unproven: x')
        with first, second, mock.patch('updater.deploy_ingress_edges.ensure_edges_closed', side_effect=unproven), \
                mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            self.assertEqual(stop_words(self.edge), '; ingress hold failed; reopen record kept; caddy stop failed')

    def test_a_proven_stop_is_worded_stopped_whatever_a_closer_raised(self):
        with mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            self.assertEqual(stop_words(self.edge), '; caddy stopped')


class StopBlocksPublicPendingTest(Ordered, unittest.TestCase):
    def ignore_stops(self):
        ProvenStaysFreshTest.ignore_stops(self)

    def test_close_ingress_raises_when_the_stop_is_unproven_with_the_hold_set(self):
        self.ignore_stops()
        with self.assertRaises(edges.StopUnproven):
            close_ingress(self.edge)
        self.assertTrue(self.paths.hold.exists())

    def test_close_ingress_raises_when_the_stop_is_unproven_and_the_hold_failed(self):
        self.ignore_stops()
        first, second = self.unholdable()
        with first, second, self.assertRaises(edges.StopUnproven):
            close_ingress(self.edge)
        self.assertFalse(self.paths.hold.exists())

    def test_close_ingress_is_quiet_when_the_stop_is_proven_even_if_the_stop_command_failed(self):
        with mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            close_ingress(self.edge)

    def test_a_pending_public_secret_with_caddy_possibly_running_fails_instead_of_reporting_pending(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.ignore_stops()
        with self.assertRaises(edges.StopUnproven):
            public_pending(self.paths, self.edge, self.rules)

    def test_the_secrets_run_names_the_unproven_stop_and_does_not_proceed(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.ignore_stops()
        self.reconcile.host = self.edge
        self.assertFalse(self.reconcile.run(force=True))
        self.assertIn('caddy stop unproven', secrets_message(self.paths))


class SecretsSwallowTest(Ordered, unittest.TestCase):
    def test_a_result_too_large_is_not_swallowed_by_the_closing_wrapper(self):
        self.reconcile.host = self.edge
        with mock.patch('updater.deploy_secrets.SecretsResult.write', side_effect=ResultTooLarge('result too large')):
            with self.assertRaises(ResultTooLarge):
                self.reconcile.run(force=True)

    def test_a_result_too_large_while_blocking_is_not_swallowed_either(self):
        self.reconcile.host = self.edge
        with mock.patch.object(self.reconcile, 'conclude', side_effect=edges.RecordUnwritable('reopen record unwritable')), \
                mock.patch('updater.deploy_secrets_close.Result.write', side_effect=ResultTooLarge('result too large')):
            with self.assertRaises(ResultTooLarge):
                self.reconcile.run(force=True)


class PrivatePartitionBlockedTest(PortalFixture, unittest.TestCase):
    def test_a_blocked_close_inside_a_private_partition_is_not_recorded_as_a_partition_failure(self):
        self.settle(consumed=False)
        with mock.patch.object(self.reconcile, 'portal', side_effect=edges.RecordUnwritable('reopen record unwritable')):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(secrets_message(self.paths), 'reopen record unwritable')
        stored = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual((stored['kind'], stored['message']), ('withheld', 'reopen record unwritable'))
