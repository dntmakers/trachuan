import json
import unittest
from unittest import mock

from updater import deploy_host
from updater import deploy_ingress_owed as owed
from updater import deploy_ingress_edges as edges
from updater.closing_class_test import ignoring_stops
from updater.closing_result_test import CrashedFixture
from updater.deploy_activate import Activator
from updater.deploy_host_holds import HostHolds
from updater.deploy_io import CommandError
from updater.deploy_result import Result


class RunStartRecoveryTest(CrashedFixture, unittest.TestCase):
    def run_stopped(self, error):
        self.crashed()
        self.app.phases = ('images',)
        with mock.patch.object(Activator, 'apply', side_effect=error):
            self.assertEqual(self.app.run(), 1)
        return json.loads(self.paths.result.read_bytes())

    def test_a_stopped_recovery_after_an_unclean_close_leads_with_the_outcome(self):
        first, second = self.unholdable()

        def failing(activator, *arguments):
            self.paths.hold.unlink(missing_ok=True)
            first.start()
            second.start()
            self.addCleanup(first.stop)
            self.addCleanup(second.stop)
            raise ValueError('rollback failed')
        self.crashed()
        self.app.phases = ('images',)
        with mock.patch.object(Activator, 'apply', failing):
            self.assertEqual(self.app.run(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'stopped')
        self.assertEqual(result['step'], 'recovery')
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record kept; rollback failed')

    def test_a_stopped_recovery_after_an_unproven_stop_leads_with_the_outcome(self):
        def failing(activator, *arguments):
            self.edge.systemctl('start', 'caddy')
            ignoring_stops(self.edge)
            raise ValueError('rollback failed')
        self.crashed()
        self.app.phases = ('images',)
        with mock.patch.object(Activator, 'apply', failing):
            self.assertEqual(self.app.run(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'stopped')
        self.assertEqual(result['message'], 'ingress close failed: caddy stop unproven; rollback failed')

    def test_a_stopped_recovery_after_a_clean_close_keeps_the_plain_reason(self):
        result = self.run_stopped(ValueError('rollback failed'))
        self.assertEqual(result['status'], 'stopped')
        self.assertEqual(result['message'], 'rollback failed')


class PhasedRecoveryTest(CrashedFixture, unittest.TestCase):
    def after_first(self, real):
        calls = []

        def action(*args, **kwargs):
            calls.append(1)
            if len(calls) == 1:
                return real(*args, **kwargs)
            raise OSError(28, 'no space')
        return action

    def failing_edge_probe(self, after):
        real = deploy_host.Host.probe

        def probe(host, edge=False):
            if edge:
                after()
                raise ValueError('edge probe failed')
            return real(host, edge)
        return mock.patch.object(deploy_host.Host, 'probe', probe)

    def phased(self, patch):
        self.crashed()
        self.app.phases = ('images',)
        with patch:
            self.assertEqual(self.app.run(), 1)
        return json.loads(self.paths.result.read_bytes())

    def test_a_rollback_failure_whose_close_persisted_neither_hold_nor_record_says_so(self):
        self.crashed()
        owed.abandon_intent(self.paths)
        self.paths.hold.unlink(missing_ok=True)

        def lost(*args, **kwargs):
            self.paths.hold.unlink(missing_ok=True)
            owed.abandon_intent(self.paths)
            raise ValueError('rollback failed')
        self.app.phases = ('images',)
        with mock.patch.object(HostHolds, 'set_hold', autospec=True, side_effect=self.after_first(HostHolds.set_hold)), \
                mock.patch.object(deploy_host, 'hold_canonical_absent', side_effect=OSError(28, 'no space')), \
                mock.patch.object(owed, 'intend', side_effect=self.after_first(owed.intend)), \
                mock.patch.object(Activator, 'apply', side_effect=lost):
            self.assertEqual(self.app.run(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'stopped')
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record unwritable; rollback failed')

    def test_an_edge_probe_failure_in_the_rollback_with_an_unproven_stop_leads_with_the_stop(self):
        result = self.phased(self.failing_edge_probe(lambda: ignoring_stops(self.edge)))
        self.assertEqual(result['message'], 'ingress close failed: caddy stop unproven; edge probe failed')

    def test_an_edge_probe_failure_in_the_rollback_with_a_failed_hold_leads_with_the_hold(self):
        started = []

        def after():
            for patch in self.unholdable():
                patch.start()
                started.append(patch)
        try:
            result = self.phased(self.failing_edge_probe(after))
        finally:
            for patch in started:
                patch.stop()
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record kept; edge probe failed')


class GateRefusedRollbackTest(CrashedFixture, unittest.TestCase):
    def test_a_rollback_whose_reopen_the_gate_refused_is_reported_as_closed_not_as_reopened(self):
        self.crashed()
        with mock.patch('updater.deploy_ready.gate_refusal', return_value='hold'):
            result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertEqual(result['message'], 'ingress stays closed: hold')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())

    def test_a_standalone_hold_before_the_failure_does_not_read_as_a_reopen(self):
        self.crashed()
        self.edge.hold()
        self.assertIsNotNone(self.edge.last_close)
        with mock.patch.object(Activator, 'recover', return_value='rolled_back'):
            result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['message'], 'deploy hold unavailable')

    def test_a_rollback_refused_for_an_updater_state_reason_is_not_reported_as_reopened(self):
        self.crashed()
        with mock.patch('updater.deploy_ready.gate_refusal', return_value='election'):
            result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertEqual(result['message'], 'ingress stays closed: election')
        self.assertFalse(self.caddy_open())

    def test_a_rollback_that_reopened_reports_the_reopen(self):
        self.crashed()
        result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertEqual(result['message'], 'ingress reopened by the rollback')


class ClosingOnlyFailureTest(CrashedFixture, unittest.TestCase):
    def test_a_closing_only_failure_followed_by_a_stopped_recovery_names_the_closer(self):
        self.crashed()
        with mock.patch.object(Activator, 'apply', side_effect=ValueError('rollback failed')):
            result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['status'], 'stopped')
        self.assertEqual(result['message'], 'deploy hold unavailable; rollback failed')

    def test_a_closing_only_failure_followed_by_a_rollback_that_reopened_says_nothing_stale(self):
        self.crashed()
        result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertNotIn('unavailable', result['message'])


class CloserMappingTest(CrashedFixture, unittest.TestCase):
    def test_every_closer_error_maps_to_its_name(self):
        activator = Activator(self.state, self.store, self.edge)
        cases = ((edges.EdgeStopUnproven('edge stop unproven: x'), 'edge stop unproven'),
                 (CommandError('stop failed'), 'edge stop failed'),
                 (OSError(5, 'input/output error'), 'edge stop failed'))
        for error, name in cases:
            with self.subTest(name), self.assertRaises(edges.ClosingBlocked) as caught:
                activator.closing('edge stop failed', mock.Mock(side_effect=error))
            self.assertEqual(str(caught.exception), name)
            self.assertIs(caught.exception.__cause__, error)

    def test_an_unproven_stop_raised_inside_the_activation_names_edge_stop_unproven(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        real = self.host.systemctl

        def failing(action, *names):
            if action == 'stop' and 'caddy' in names and 'web' not in names:
                raise edges.EdgeStopUnproven('edge stop unproven: x')
            return real(action, *names)
        with mock.patch.object(self.host, 'systemctl', side_effect=failing):
            with self.assertRaises(edges.ClosingBlocked) as caught:
                self.engine.activate(newer)
        self.assertEqual(str(caught.exception), 'edge stop unproven')


class StandaloneHoldTest(CrashedFixture, unittest.TestCase):
    def test_record_first_leaves_the_last_close_alone(self):
        self.edge.last_close = marker = object()
        edges.record_first(self.edge)
        self.assertIs(self.edge.last_close, marker)

    def test_a_standalone_hold_that_fails_leaves_a_close_that_words_the_hold(self):
        first, second = self.unholdable()
        with first, second, self.assertRaises(OSError):
            self.edge.hold()
        self.assertEqual(edges.closing_lead(self.edge, 'later failure'),
                         'ingress close failed: ingress hold failed; reopen record kept; later failure')

    def test_a_standalone_hold_with_an_unproven_stop_leaves_a_close_that_words_the_stop(self):
        ignoring_stops(self.edge)
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.hold()
        self.assertEqual(edges.closing_lead(self.edge, 'later failure'), 'ingress close failed: caddy stop unproven; later failure')

    def test_a_clean_standalone_hold_replaces_an_earlier_unclean_close(self):
        self.failed_close()
        self.edge.hold()
        self.assertEqual(edges.closing_lead(self.edge, 'later failure'), 'later failure')


class ConnectorStartTest(CrashedFixture, unittest.TestCase):
    def test_a_connector_start_keeps_the_last_close_and_clears_the_proof(self):
        self.failed_close()
        before = self.edge.last_close
        with mock.patch.object(self.edge, 'user', return_value=b'active'):
            self.edge.start_connector()
        self.assertIs(self.edge.last_close, before)
        self.assertFalse(self.edge.proven)

    def test_a_failure_after_an_unclean_close_and_a_connector_start_still_names_the_outcome(self):
        self.failed_close()
        with mock.patch.object(self.edge, 'user', return_value=b'active'):
            self.edge.start_connector()
        self.app.host, self.app.step = self.edge, 'activate'
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.edge), None, ValueError('boom'))
        message = json.loads(self.paths.result.read_bytes())['message']
        self.assertTrue(message.startswith('ingress close failed: ingress hold failed; reopen record kept'), message)

    def test_a_caddy_start_clears_the_last_close(self):
        self.failed_close()
        self.edge.systemctl('start', 'caddy')
        self.assertIsNone(self.edge.last_close)
