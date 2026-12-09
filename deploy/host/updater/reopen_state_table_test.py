import json
import unittest
from unittest import mock

from updater import deploy_host, deploy_host_holds
from updater import deploy_ingress_edges as edges
from updater import deploy_ingress_owed as owed
from updater import deploy_ready
from updater.activation_test import Crash
from updater.deploy_io import CommandError, StopRequested, stop
from updater.deploy_ready import reopen_ingress
from updater.deploy_state import State
from updater.ingress_owed_test import elect_with_owed, owed_record
from updater.reopen_gate_test import Enabling
from updater.reopen_report_test import ReportFixture
from updater.test_user_support import fake_argv


INTENTS = ('none', 'opening', 'verified', 'verified other boot', 'unsafe')


class Arranged(ReportFixture):
    def intent_file(self):
        return self.paths.state / owed.INTENT

    def record(self, intent):
        contents = {'opening': owed.content(self.paths, 'opening'),
                    'verified': owed.content(self.paths, 'verified'),
                    'verified other boot': owed.content(self.paths, 'verified', boot='1' * 32),
                    'unsafe': b'tampered\n'}
        self.intent_file().write_bytes(contents[intent])
        self.intent_file().chmod(0o600)

    def caddy(self, action):
        self.host.user('systemctl', '--user', action, 'trachuan-caddy.service')

    def edge_probed(self):
        return any(args[:1] == ['curl'] and 'https://trachuan.vn/' in args for args, _, _ in self.secret_calls)


def expected(intent, owed_present, hold):
    if hold or intent in ('opening', 'unsafe'):
        return 'reopen'
    if intent == 'verified':
        return 'settle'
    return 'boot start' if owed_present else 'nothing'


class StateTableTest(Arranged, unittest.TestCase):
    def arrange(self, intent, owed_present, hold, running):
        if intent != 'none':
            self.record(intent)
        if owed_present:
            elect_with_owed(self.paths)
        if hold:
            self.host.hold_helper().set_hold('deploy')
            if running:
                self.caddy('start')
        elif not running:
            self.caddy('stop')

    def test_every_combination_has_exactly_one_outcome(self):
        for intent in INTENTS:
            for owed_present in (False, True):
                for hold in (False, True):
                    for running in (False, True):
                        row = (intent, owed_present, hold, running)
                        with self.subTest(row):
                            self.setUp()
                            self.arrange(*row)
                            self.secret_calls.clear()
                            before = self._edge_running['caddy']
                            self.app.phases = ('images',)
                            self.assertEqual(self.app.run(), 0)
                            self.assertEqual(self.result()['status'], 'current')
                            outcome = expected(intent, owed_present, hold)
                            self.assertFalse(self.paths.hold.exists())
                            self.assertIsNone(owed.intent_state(self.paths))
                            self.assertIsNone(owed_record(self.paths))
                            self.assertEqual(len(self.caddy_starts()), 0 if outcome in ('settle', 'nothing') else 1)
                            self.assertEqual(self.edge_probed(), outcome == 'reopen')
                            stops = [args for args in self.restarts() if 'trachuan-caddy.service' in args and args[2] == 'stop']
                            if outcome == 'reopen':
                                self.assertTrue(self._edge_running['caddy'])
                                self.assertEqual(bool(stops), hold or intent in ('opening', 'unsafe'))
                            else:
                                self.assertEqual(stops, [])
                                self.assertEqual(self._edge_running['caddy'], True if outcome == 'boot start' else before)


class BootIndependenceTest(Arranged, unittest.TestCase):
    def test_the_boot_never_changes_what_the_state_means(self):
        for boot in (None, '1' * 32, '-'):
            for state in ('opening', 'verified'):
                with self.subTest(boot=boot, state=state):
                    self.setUp()
                    self.intent_file().write_bytes(owed.content(self.paths, state, boot=boot))
                    self.intent_file().chmod(0o600)
                    self.assertEqual(owed.intent_state(self.paths), state)
                    self.secret_calls.clear()
                    self.app.phases = ('images',)
                    self.assertEqual(self.app.run(), 0)
                    self.assertEqual(len(self.caddy_starts()), 1 if state == 'opening' else 0)
                    self.assertIsNone(owed.intent_state(self.paths))


class ClosureCloserTest(Arranged, unittest.TestCase):
    def persistent(self, reason):
        return mock.patch.object(edges, '_caddy', return_value=reason)

    def stopped_events(self):
        return [args[2] for args in self.restarts() if 'trachuan-caddy.service' in args and args[2] in ('start', 'stop')]

    def test_a_hold_set_before_the_stop_proof_failed_leaves_the_record_written_first(self):
        def hold():
            self.paths.hold.write_bytes(b'held\n')
            raise edges.EdgeStopUnproven('edge stop unproven: x')
        self.app.phases = ('images',)
        with self.persistent('projection'), mock.patch.object(owed, 'intend', wraps=owed.intend) as intend, \
                mock.patch.object(self.app.host, 'hold', side_effect=hold):
            self.app.run()
        intend.assert_called()
        self.assertEqual((owed.intent_state(self.paths), self.paths.hold.exists()), ('opening', True))

    def test_an_interrupt_beats_a_record_that_cannot_be_written(self):
        from updater.deploy_result import Result

        def hold():
            raise StopRequested('updater interrupted')
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(edges, '_caddy', side_effect=['projection', None, None, None]), \
                mock.patch.object(self.host, 'hold', side_effect=hold), \
                mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            with self.assertRaises(StopRequested):
                edges.edges_closed(self.host, result)

    def test_the_record_is_written_before_the_hold_is_set(self):
        events = []
        real = self.app.host.hold_helper().__class__.set_hold

        def set_hold(helper, name):
            events.append(owed.intent_state(self.paths))
            return real(helper, name)
        self.app.phases = ('images',)
        with self.persistent('projection'), mock.patch.object(deploy_host_holds.HostHolds, 'set_hold', set_hold):
            self.app.run()
        self.assertEqual(events[:1], ['opening'])

    def test_a_failed_hold_and_a_failed_record_report_the_record_after_the_stop(self):
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with self.persistent('projection'), mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')), \
                mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.assertEqual(self.app.run(), 1)
        self.assertIn('stop', self.stopped_events())
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'holds'))
        self.assertIn('reopen record unwritable', self.result()['message'])

    def test_the_failed_closer_is_named(self):
        self.app.phases = ('images',)
        with self.persistent('projection'), mock.patch.object(self.app.host, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'holds'))
        self.assertIn('edge stop failed', self.result()['message'])
        self.assertTrue(self.paths.hold.exists())
        self.paths.hold.unlink()
        self.secret_calls.clear()
        self.app.phases = ('images',)
        with self.persistent('projection'), mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['message'], 'ingress close failed: ingress hold failed; reopen record kept')

    def test_a_rollback_that_reopens_a_newer_release_clears_the_broken_closure(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)
        self.app.registry.fetch.return_value = newer.directory
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with self.transient('unreadable'):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'rolled_back')
        self.assertNotIn('unreadable', self.result()['message'])
        self.assertTrue(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())

    def transient(self, reason):
        real = edges._caddy
        calls = []

        def caddy(*args, **kwargs):
            calls.append(1)
            return reason if len(calls) == 1 else real(*args, **kwargs)
        return mock.patch.object(edges, '_caddy', side_effect=caddy)

    def runs(self, *patches):
        self.app.phases = ('images',)
        for patch in patches:
            patch.start()
            self.addCleanup(patch.stop)
        first = self.app.run()
        for patch in patches:
            patch.stop()
        stop.clear()
        report, self.after_first = self.result(), (owed.intent_state(self.paths), self.paths.hold.exists())
        self.secret_calls.clear()
        return first, report, self.app.run()

    def assert_recovered(self, second):
        self.assertEqual(second, 0)
        self.assertEqual(self.result()['status'], 'current')
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_failed_stop_proof_leaves_the_hold_and_the_next_run_reopens(self):
        real = edges.stop_edge_for_interrupted_install

        def stopping(host, name):
            real(host, name)
            if name == 'caddy':
                raise ValueError('edge did not stop')
        first, report, second = self.runs(self.transient('unreadable'),
                                          mock.patch.object(edges, 'stop_edge_for_interrupted_install', side_effect=stopping))
        self.assertEqual((first, report['step']), (1, 'holds'))
        self.assertEqual(self.after_first, ('opening', True))
        self.assert_recovered(second)

    def test_a_sigterm_during_the_stop_proof_leaves_the_hold_and_the_next_run_reopens(self):
        real = edges.stop_edge_for_interrupted_install
        self.addCleanup(stop.clear)

        def stopping(host, name):
            real(host, name)
            if name == 'caddy':
                stop.request()
                raise StopRequested('updater interrupted')
        first, _, second = self.runs(self.transient('unreadable'),
                                     mock.patch.object(edges, 'stop_edge_for_interrupted_install', side_effect=stopping))
        self.assertEqual(first, 1)
        self.assertEqual(self.after_first, ('opening', True))
        self.assert_recovered(second)

    def test_a_failed_hold_leaves_the_record_so_the_next_run_holds_and_reopens(self):
        first, report, second = self.runs(self.transient('projection'),
                                          mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')))
        self.assertEqual((first, report['step']), (1, 'holds'))
        self.assertEqual(self.after_first, ('opening', False))
        self.assert_recovered(second)

    def test_an_interrupt_while_setting_the_closure_hold_propagates_and_the_next_run_reopens(self):
        self.addCleanup(stop.clear)

        def hold():
            stop.request()
            raise StopRequested('updater interrupted')
        first, _, second = self.runs(self.transient('unreadable'), mock.patch.object(self.app.host, 'hold', side_effect=hold))
        self.assertEqual(first, 1)
        self.assertEqual(self.after_first, ('opening', False))
        self.assert_recovered(second)


class DoubleFailureTest(Arranged, unittest.TestCase):
    def failing_everything_under_var_lib(self):
        real = owed._put

        def put(where, *args, **kwargs):
            if where == 'var':
                raise OSError(28, 'no space')
            return real(where, *args, **kwargs)
        return [mock.patch.object(owed, '_put', side_effect=put),
                mock.patch.object(deploy_host_holds.HostHolds, 'set_hold', side_effect=OSError(28, 'no space')),
                mock.patch.object(deploy_host, 'hold_canonical_absent', side_effect=OSError(28, 'no space'))]

    def run_with(self, patches, reason='unreadable'):
        real = edges._caddy
        calls = []

        def caddy(*args, **kwargs):
            calls.append(1)
            return reason if len(calls) == 1 else real(*args, **kwargs)
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', side_effect=caddy):
            for patch in patches:
                patch.start()
            try:
                return self.app.run()
            finally:
                for patch in patches:
                    patch.stop()

    def test_a_closure_that_could_not_be_held_or_recorded_under_var_lib_is_provable_under_run(self):
        self.assertEqual(self.run_with(self.failing_everything_under_var_lib()), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())
        self.assertFalse((self.paths.state / owed.INTENT).exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.result()['status'], 'current')
        self.assertTrue(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))

    def test_the_record_is_written_before_the_edges_stop(self):
        events = []
        real = self.app.host.cancel_edge

        def stopping():
            events.append(owed.intent_state(self.paths))
            return real()
        with mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')), \
                mock.patch.object(self.app.host, 'cancel_edge', side_effect=stopping):
            self.run_with([])
        self.assertEqual(events, ['opening'])

    def test_a_crash_between_the_stop_and_the_end_still_leaves_the_record(self):
        with mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')), \
                mock.patch.object(self.app.host, 'cancel_edge', side_effect=Crash()):
            with self.assertRaises(Crash):
                self.run_with([])
        self.assertEqual(owed.intent_state(self.paths), 'opening')

    def test_the_stop_runs_even_when_no_record_can_be_written_anywhere(self):
        with mock.patch.object(owed, '_put', side_effect=OSError(28, 'no space')), \
                mock.patch.object(self.app.host, 'hold', side_effect=OSError('hold unavailable')):
            self.assertEqual(self.run_with([]), 1)
        self.assertIn('reopen record unwritable', self.result()['message'])
        self.assertFalse(self.caddy_open())

    def test_a_hold_written_before_an_unproven_stop_names_the_stop(self):
        real = edges.ensure_edges_closed
        calls = []

        def ensure(host, forced=()):
            calls.append(1)
            if len(calls) == 1:
                raise edges.EdgeStopUnproven('edge stop unproven: x')
            return real(host, forced)
        with mock.patch.object(edges, 'ensure_edges_closed', side_effect=ensure):
            self.run_with([])
        self.assertEqual((self.result()['step'], self.result()['message']), ('holds', 'edge stop unproven'))
        self.assertTrue(self.paths.hold.exists())


class UnknownModeTest(Arranged, unittest.TestCase):
    def run_unknown(self):
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', return_value='unreadable'), mock.patch.object(edges, 'mode_of', return_value=None):
            return self.app.run()

    def test_an_unreadable_mode_stops_the_edges_writes_only_the_record_and_fails_the_run(self):
        self.assertEqual(self.run_unknown(), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertEqual(self.result()['step'], 'holds')
        self.assertEqual(self.result()['message'], 'ingress close failed: projection mode unreadable; no hold set; reopen record kept')

    def test_the_next_run_with_a_readable_legacy_mode_holds_and_reopens(self):
        self.run_unknown()
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(self.caddy_open())
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertFalse(self.paths.hold.exists())


class EnabledBrokenClosureTest(Enabling, Arranged, unittest.TestCase):
    def test_an_unreadable_mode_in_enabled_mode_leaves_a_record_the_next_run_removes(self):
        self.enable()
        self.app.phases = ('images',)
        self.app.run()
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', return_value='unreadable'), mock.patch.object(edges, 'mode_of', return_value=None):
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.secret_calls.clear()
        self.app.run()
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_broken_closure_in_enabled_mode_sets_no_hold_and_writes_no_record_but_fails_the_run(self):
        self.enable()
        self.app.phases = ('images',)
        self.app.run()
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', return_value='unreadable'):
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))
        self.assertIn('unreadable', self.result()['message'])


class EnabledIntentTest(Enabling, Arranged, unittest.TestCase):
    def test_a_record_in_enabled_mode_is_removed_and_nothing_is_touched(self):
        self.enable()
        self.app.phases = ('images',)
        self.app.run()
        for content in (b'tampered\n', owed.content(self.paths, 'opening')):
            with self.subTest(content):
                self.intent_file().write_bytes(content)
                self.intent_file().chmod(0o600)
                self.secret_calls.clear()
                self.assertEqual(self.app.run(), 0)
                self.assertFalse(self.paths.hold.exists())
                self.assertEqual([args[2] for args in self.restarts()
                                  if 'trachuan-caddy.service' in args and args[2] in ('start', 'stop')], [])
                self.assertIsNone(owed.intent_state(self.paths))
                self.assertEqual(self.result()['status'], 'current')


class DischargeWarningTest(Arranged, unittest.TestCase):
    def test_a_failed_discharge_after_a_verified_reopen_is_logged(self):
        self.host.hold()
        with mock.patch.object(owed, 'discharge_start', side_effect=OSError('busy')):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'open')
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()]
        notes = [line['message'] for line in lines if line.get('level') == 'warning' and line.get('step') == 'ingress']
        self.assertEqual(notes, ['verified reopen left its owed start and intent record'])
        self.assertEqual(owed.intent_state(self.paths), 'verified')


class BindingTest(Arranged, unittest.TestCase):
    def write(self, state='opening', boot=None):
        self.intent_file().write_bytes(owed.content(self.paths, state, boot=boot))
        self.intent_file().chmod(0o600)

    def test_a_record_names_only_the_boot_it_was_written_in(self):
        owed.intend(self.paths)
        self.assertEqual(self.intent_file().read_text(), 'updater reopen intent v1 opening boot=%s\n' % owed.current_boot(self.paths))
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertTrue(owed.same_boot(self.paths, 'opening'))

    def test_there_are_two_states_and_the_boot_never_changes_them(self):
        for boot in ('1' * 32, '-'):
            for state in ('opening', 'verified'):
                with self.subTest(boot=boot, state=state):
                    self.write(state, boot)
                    self.assertEqual(owed.intent_state(self.paths), state)

    def test_only_this_boots_record_has_the_boot_of_this_run(self):
        self.assertFalse(owed.same_boot(self.paths, 'opening'))
        self.write('opening', '1' * 32)
        self.assertFalse(owed.same_boot(self.paths, 'opening'))
        self.write('opening', '-')
        self.assertFalse(owed.same_boot(self.paths, 'opening'))
        self.write('verified')
        self.assertFalse(owed.same_boot(self.paths, 'opening'))
        self.write('opening')
        self.assertTrue(owed.same_boot(self.paths, 'opening'))
        self.intent_file().write_bytes(b'tampered\n')
        self.assertFalse(owed.same_boot(self.paths, 'opening'))

    def test_two_unreadable_boots_never_match(self):
        (self.paths.root / 'proc/sys/kernel/random/boot_id').unlink()
        for state in ('opening', 'verified'):
            self.write(state, '-')
            self.assertFalse(owed.same_boot(self.paths, state))
        self.assertFalse(owed.same_boot(self.paths, 'opening'))

    def test_an_unreadable_boot_on_this_side_never_matches(self):
        owed.intend(self.paths)
        (self.paths.root / 'proc/sys/kernel/random/boot_id').unlink()
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertFalse(owed.same_boot(self.paths, 'opening'))


class OwedRecordTest(Arranged, unittest.TestCase):
    def test_a_malformed_owed_record_is_discharged_and_starts_nothing(self):
        elect_with_owed(self.paths)
        (self.paths.root / 'run/trachuan-ingress/caddy-start-owed').write_bytes(b'garbage\n')
        (self.paths.root / 'run/trachuan-ingress/caddy-start-owed').chmod(0o600)
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.caddy_starts(), [])
        self.assertIsNone(owed_record(self.paths))


if __name__ == '__main__':
    unittest.main()
