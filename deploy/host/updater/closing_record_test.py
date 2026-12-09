import errno
import json
import unittest
from pathlib import PosixPath
from unittest import mock

from updater import deploy_host, deploy_ready
from updater import deploy_ingress_edges as edges
from updater import deploy_ingress_owed as owed
from updater.activation_test import Crash
from updater.deploy_activate import Activator
from updater.deploy_ingress_closing import ClosingBlocked
from updater.deploy_host_holds import HostHolds, reconciled
from updater.deploy_io import CommandError, StopRequested
from updater.deploy_result import Result
from updater.deploy_secret_scope import close_ingress, public_pending
from updater.reopen_gate_test import Enabling
from updater.reopen_state_table_test import Arranged
from updater.test_user_support import fake_argv


EIO = OSError(errno.EIO, 'input/output error')


def secrets_message(paths):
    return json.loads(paths.result.with_name('secrets.json').read_bytes())['message']


def stop_words(host, close=True):
    closed = host.last_close
    if close and (closed is None or closed.held != edges.hold_present(host.paths)):
        closed = edges.close_edges(host)
    return '; ' + edges.describe_close(host, closed, 'stop')


class Ordered(Arranged):
    def setUp(self):
        super().setUp()
        self.edge = self.app.host
        self.stops = []
        inner = self.edge.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', 'stop'] and 'trachuan-caddy.service' in argv:
                self.stops.append(owed.intent_state(self.paths))
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner

    def unholdable(self):
        return (mock.patch.object(HostHolds, 'set_hold', side_effect=OSError(28, 'no space')),
                mock.patch.object(deploy_host, 'hold_canonical_absent', side_effect=OSError(28, 'no space')))

    def assert_recorded_first(self):
        self.assertTrue(self.stops)
        self.assertEqual(set(self.stops), {'opening'})
        self.assertFalse(self.paths.hold.exists())


class HostHoldTest(Ordered, unittest.TestCase):
    def test_a_failed_hold_write_records_before_the_stop(self):
        first, second = self.unholdable()
        with first, second, self.assertRaises(OSError):
            self.edge.hold()
        self.assert_recorded_first()

    def test_a_record_that_cannot_be_written_never_skips_the_hold_or_the_stop(self):
        with mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.edge.hold()
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())

    def test_an_interrupt_writing_the_record_still_holds_and_stops_then_propagates(self):
        with mock.patch.object(owed, 'intend', side_effect=StopRequested('updater interrupted')), \
                self.assertRaises(StopRequested):
            self.edge.hold()
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())

    def test_a_hold_present_at_entry_writes_no_record(self):
        self.edge.hold_helper().set_hold('deploy')
        with mock.patch.object(owed, 'intend') as intend:
            self.edge.hold()
        intend.assert_not_called()


class CallerOrderTest(Ordered, unittest.TestCase):
    def test_close_ingress_records_before_the_stop(self):
        first, second = self.unholdable()
        with first, second:
            close_ingress(self.edge)
        self.assert_recorded_first()

    def test_hold_ingress_records_before_the_stop(self):
        first, second = self.unholdable()
        with first, second:
            self.assertEqual(stop_words(self.edge), '; ingress hold failed; reopen record kept; caddy stopped')
        self.assert_recorded_first()

    def test_the_activator_records_before_the_stop(self):
        first, second = self.unholdable()
        with first, second, self.assertRaises(ClosingBlocked) as caught:
            Activator(self.state, self.store, self.edge).secure_ingress()
        self.assertIsInstance(caught.exception.__cause__, OSError)
        self.assert_recorded_first()

    def test_the_closure_check_records_before_the_stop(self):
        first, second = self.unholdable()
        self.app.phases = ('images',)
        with first, second, mock.patch.object(edges, '_caddy', return_value='projection'):
            self.assertEqual(self.app.run(), 1)
        self.assert_recorded_first()

    def test_a_record_that_cannot_be_written_fails_the_callers_that_leave_no_hold(self):
        first, second = self.unholdable()
        callers = (lambda: Activator(self.state, self.store, self.edge).secure_ingress(), lambda: close_ingress(self.edge))
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            for caller in callers:
                with self.subTest(caller), self.assertRaises((OSError, edges.RecordUnwritable)):
                    caller()
        self.assertFalse(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())

    def test_close_ingress_names_the_record_when_only_the_record_is_missing(self):
        with mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')), \
                mock.patch.object(self.edge, 'hold', return_value=None):
            with self.assertRaises(edges.RecordUnwritable):
                close_ingress(self.edge)

    def test_a_record_already_on_disk_makes_a_failed_rewrite_harmless(self):
        self.record('opening')
        first, second = self.unholdable()
        self.app.phases = ('images',)
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')), \
                mock.patch.object(edges, '_caddy', return_value='projection'):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['message'], 'ingress close failed: ingress hold failed; reopen record kept')
        self.assertEqual(owed.intent_state(self.paths), 'opening')


class EnabledHoldTest(Enabling, Ordered, unittest.TestCase):
    def test_the_hold_in_enabled_mode_writes_no_record(self):
        self.enable()
        self.edge.hold()
        self.assertTrue(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))


class UnreadableHoldProbeTest(Ordered, unittest.TestCase):
    def failing_probe(self):
        real = PosixPath.exists

        def exists(path, *args, **kwargs):
            if path == self.paths.hold:
                raise EIO
            return real(path, *args, **kwargs)
        return mock.patch.object(PosixPath, 'exists', exists)

    def test_an_unreadable_hold_counts_as_absent(self):
        self.paths.hold.write_bytes(b'held\n')
        with self.failing_probe():
            self.assertFalse(edges.hold_present(self.paths))
        self.assertTrue(edges.hold_present(self.paths))

    def test_a_probe_that_fails_still_records_and_stops_and_the_next_run_reopens(self):
        self.app.phases = ('images',)
        with self.failing_probe(), mock.patch.object(edges, '_caddy', return_value='projection'):
            self.app.run()
        self.assertTrue(self.stops)
        self.assertEqual(set(self.stops), {'opening'})
        self.assertFalse(self.caddy_open())
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_probe_that_fails_with_no_record_and_no_hold_fails_the_run(self):
        first, second = self.unholdable()
        self.app.phases = ('images',)
        with first, second, self.failing_probe(), mock.patch.object(owed, 'intend', side_effect=EIO), \
                mock.patch.object(edges, '_caddy', return_value='projection'):
            self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.stops)
        self.assertFalse(self.caddy_open())
        self.assertEqual(self.result()['status'], 'failed')


class ReconcileOnDiskTest(Ordered, unittest.TestCase):
    def corrupt(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)

    def test_a_reconcile_that_fails_on_a_corrupt_projection_leaves_a_hold_or_a_record_and_stopped_edges(self):
        self.corrupt()
        result = Result(self.paths.result, self.paths.log, host=self.edge)
        activator = Activator(self.state, self.store, self.edge)
        self.assertFalse(reconciled(self.edge, activator, result, None))
        self.assertFalse(self.caddy_open())
        self.assertTrue(self.paths.hold.exists() or owed.intent_state(self.paths) == 'opening')
        self.assertTrue(self.stops)
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'holds'))

    def test_the_following_run_with_a_readable_projection_converges(self):
        self.corrupt()
        result = Result(self.paths.result, self.paths.log, host=self.edge)
        reconciled(self.edge, Activator(self.state, self.store, self.edge), result, None)
        self.open_gate()
        self.app.phases = ('images',)
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))


class FailedCloserNameTest(Arranged, unittest.TestCase):
    def failed(self, patches, unknown=False):
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', return_value='projection'):
            for patch in patches:
                patch.start()
                self.addCleanup(patch.stop)
            if unknown:
                patch = mock.patch.object(edges, 'mode_of', return_value=None)
                patch.start()
                self.addCleanup(patch.stop)
            self.assertEqual(self.app.run(), 1)
        return self.result()['message']

    def test_a_failed_stop_with_no_hold_closer_is_named_the_stop(self):
        message = self.failed([mock.patch.object(self.app.host, 'cancel_edge', side_effect=CommandError('cancel timeout'))])
        self.assertEqual(message, 'edge stop failed')

    def test_a_failed_stop_in_unknown_mode_is_named_the_stop(self):
        message = self.failed([mock.patch.object(self.app.host, 'cancel_edge', side_effect=CommandError('cancel timeout'))],
                              unknown=True)
        self.assertEqual(message, 'ingress close failed: projection mode unreadable; no hold set; reopen record kept; '
                         'caddy stop failed')

    def test_a_failed_marker_write_with_the_canonical_hold_and_the_stop_done_is_named_the_hold(self):
        message = self.failed([mock.patch.object(HostHolds, 'set_hold', side_effect=OSError(28, 'no space'))])
        self.assertEqual(message, 'deploy hold unavailable')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())

    def test_a_failed_hold_and_a_failed_stop_are_both_worded(self):
        message = self.failed([mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')),
                               mock.patch.object(self.app.host, 'cancel_edge', side_effect=CommandError('cancel timeout'))])
        self.assertEqual(message, 'ingress close failed: ingress hold failed; reopen record kept; caddy stop failed')


class UnreadableModeTest(Enabling, Ordered, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.enable()
        self.projection = self.paths.holds_state / 'ingress-capability.json'
        self.readable = self.projection.read_bytes()
        self.projection.write_bytes(b'not json\n')
        self.assertIsNone(edges.mode_of(self.paths))

    def assert_stopped_on_the_record_alone(self):
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertTrue(self.stops)
        self.assertEqual(set(self.stops), {'opening'})

    def test_host_hold_records_stops_sets_no_hold_and_raises(self):
        with self.assertRaises(edges.ModeUnreadable):
            self.edge.hold()
        self.assert_stopped_on_the_record_alone()

    def test_close_ingress_records_stops_sets_no_hold_and_raises(self):
        with self.assertRaises(edges.ModeUnreadable):
            close_ingress(self.edge)
        self.assert_stopped_on_the_record_alone()

    def test_hold_ingress_records_stops_sets_no_hold_and_says_the_hold_failed(self):
        self.assertEqual(stop_words(self.edge), '; projection mode unreadable; no hold set; reopen record kept; caddy stopped')
        self.assert_stopped_on_the_record_alone()

    def test_the_activator_records_stops_sets_no_hold_and_raises(self):
        with self.assertRaises(edges.ModeUnreadable):
            Activator(self.state, self.store, self.edge).secure_ingress()
        self.assert_stopped_on_the_record_alone()

    def test_the_interrupted_install_variant_follows_the_same_rule(self):
        closed = edges.close_edges(self.edge, True)
        self.assertIsInstance(closed.failure(), edges.ModeUnreadable)
        self.assert_stopped_on_the_record_alone()

    def test_a_pending_public_secret_fails_the_run_on_the_record_alone(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        with self.assertRaises(edges.ModeUnreadable):
            public_pending(self.paths, self.edge, self.rules)
        self.assert_stopped_on_the_record_alone()

    def test_the_real_reconcile_path_fails_the_run_and_the_next_readable_enabled_run_removes_the_record(self):
        self.app.phases = ('images',)
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 1)
        self.assert_stopped_on_the_record_alone()
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'holds'))
        self.assertFalse(self.caddy_open())
        self.projection.write_bytes(self.readable)
        self.secret_calls.clear()
        self.app.run()
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))


class WriteOnceTest(Ordered, unittest.TestCase):
    def test_one_close_writes_the_record_once_through_the_hold(self):
        for close in (lambda: edges.close_edges(self.edge), lambda: close_ingress(self.edge),
                      lambda: Activator(self.state, self.store, self.edge).secure_ingress(), self.edge.hold):
            with self.subTest(close):
                self.paths.hold.unlink(missing_ok=True)
                owed.abandon_intent(self.paths)
                with mock.patch.object(owed, 'intend', wraps=owed.intend) as intend:
                    close()
                self.assertEqual(intend.call_count, 1)

    def test_a_failed_record_write_is_not_retried_by_the_hold(self):
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')) as intend:
            edges.close_edges(self.edge)
        self.assertEqual(intend.call_count, 1)


class PersistedTest(Ordered, unittest.TestCase):
    def test_an_unsafe_record_does_not_count_as_written(self):
        self.record('unsafe')
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            closed = edges.close_edges(self.edge)
        self.assertTrue(closed.fatal)
        self.assertIsInstance(closed.blocked(), edges.RecordUnwritable)

    def test_a_hold_set_after_a_failed_record_write_is_not_fatal(self):
        with mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            closed = edges.close_edges(self.edge)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(closed.fatal)
        self.assertIsNone(closed.blocked())

    def test_a_stat_error_on_the_hold_does_not_escape_the_held_check(self):
        self.record('opening')
        real = PosixPath.exists

        def exists(path, *args, **kwargs):
            if path == self.paths.hold:
                raise EIO
            return real(path, *args, **kwargs)
        result = Result(self.paths.result, self.paths.log, host=self.edge)
        with mock.patch.object(PosixPath, 'exists', exists):
            closed, _ = edges.edges_closed(self.edge, result)
        self.assertTrue(closed)
        self.assertTrue(self.stops)


class FatalRecordRunTest(Ordered, unittest.TestCase):
    def test_a_pending_public_secret_with_no_hold_and_no_record_fails_the_run_naming_the_residual(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        first, second = self.unholdable()
        self.app.phases = ('secrets', 'images')
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.caddy_open())
        self.assertEqual(self.result()['status'], 'failed')
        self.assertIn('reopen record unwritable', self.result()['message'])


class HoldInterruptPriorityTest(Ordered, unittest.TestCase):
    def test_an_interrupt_in_the_stop_proof_beats_the_hold_failure(self):
        first, _ = self.unholdable()
        with first, mock.patch.object(edges, 'ensure_edges_closed', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(StopRequested):
                self.edge.hold()

    def test_an_interrupt_in_the_stop_proof_beats_an_unproven_stop_after_a_set_hold(self):
        with mock.patch.object(edges, 'ensure_edges_closed', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(StopRequested):
                self.edge.hold()
        self.assertTrue(self.paths.hold.exists())

    def test_an_interrupt_writing_the_record_beats_a_failed_canonical_fallback(self):
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(StopRequested):
                self.edge.hold()
        self.assertTrue(self.stops)

    def test_an_ordinary_hold_failure_is_raised_when_nothing_is_interrupted(self):
        first, second = self.unholdable()
        with first, second, self.assertRaises(OSError):
            self.edge.hold()

    def test_a_non_exception_failure_wins_over_an_interrupt_from_the_record(self):
        with mock.patch.object(HostHolds, 'set_hold', side_effect=KeyboardInterrupt()), \
                mock.patch.object(owed, 'intend', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(KeyboardInterrupt):
                self.edge.hold()

    def test_a_non_exception_failure_still_stops_the_edges_then_propagates(self):
        with mock.patch.object(HostHolds, 'set_hold', side_effect=KeyboardInterrupt()):
            with self.assertRaises(KeyboardInterrupt):
                self.edge.hold()
        self.assertTrue(self.stops)


class ActivatorInterruptTest(Ordered, unittest.TestCase):
    def securing(self, outcomes):
        values = iter(outcomes)

        def secure():
            outcome = next(values)
            if outcome is not None:
                raise outcome
        return mock.patch.object(self.engine, 'secure_ingress', side_effect=secure)

    def test_an_interrupt_securing_after_a_failed_activation_is_raised(self):
        with mock.patch.object(self.host, 'migrate', side_effect=ValueError('migration failed')), \
                self.securing([StopRequested('updater interrupted')]):
            with self.assertRaises(StopRequested):
                self.engine.activate(self.new)

    def test_an_ordinary_failure_securing_after_a_failed_activation_keeps_the_original_error(self):
        with mock.patch.object(self.host, 'migrate', side_effect=ValueError('migration failed')), \
                self.securing([OSError('hold unavailable')]):
            with self.assertRaisesRegex(ValueError, 'migration failed'):
                self.engine.activate(self.new)

    def test_an_interrupt_securing_after_a_failed_recovery_is_raised(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)
        with mock.patch.object(self.engine, 'apply', side_effect=ValueError('rollback failed')), \
                self.securing([None, StopRequested('updater interrupted')]):
            with self.assertRaises(StopRequested):
                self.engine.recover()

    def test_an_interrupt_securing_after_a_refused_reconcile_is_raised(self):
        with mock.patch.object(self.edge, 'reconcile_holds', side_effect=OSError('holds directory unsafe')), \
                self.securing([StopRequested('updater interrupted')]):
            with self.assertRaises(StopRequested):
                reconciled(self.edge, self.engine, Result(self.paths.result, self.paths.log, host=self.edge), None)


class FailedReopenWordingTest(Ordered, unittest.TestCase):
    def reason(self, hold=False, record=False, proven=False):
        self.paths.hold.unlink(missing_ok=True)
        owed.abandon_intent(self.paths)
        if hold:
            self.paths.hold.write_bytes(b'held\n')
        if record:
            self.record('opening')
        self.edge.proven = proven
        return deploy_ready.failed(self.edge, ValueError('edge probe failed')).reason

    def test_each_state_the_failed_reopen_leaves_is_named(self):
        prefix = 'ingress reopen failed; '
        for case, held in (
                (dict(hold=True, proven=True), 'deploy hold kept'),
                (dict(record=True, proven=True), 'edges stopped without a hold; reopen record kept'),
                (dict(proven=True), 'edges stopped without a hold or a reopen record'),
                (dict(record=True), 'ingress may be open unverified'),
                (dict(hold=True), 'ingress may be open unverified'),
                (dict(), 'ingress may be open unverified')):
            with self.subTest(case):
                self.assertEqual(self.reason(**case), prefix + held + ': edge probe failed')
