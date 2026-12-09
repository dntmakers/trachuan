import os
import shutil
import stat
import unittest
from unittest import mock

from updater import deploy_activate
from updater import deploy_ingress_owed as owed
from updater.activation_test import ActivationFixture, Crash
from updater import deploy_host, deploy_host_holds, deploy_ready
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections
from updater.deploy_ingress_support import HOLDS_WAIT
from updater import deploy_ingress_edges as edges
from updater.deploy_io import StopRequested
from updater.deploy_ready import reopen_ingress
from updater.deploy_state import State
from updater.reopen_report_test import ReportFixture
from updater.test_user_support import fake_argv


def owed_record(paths):
    root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        store = Projections(root_fd, paths.trusted_owner, paths.trusted_group)
        try:
            return store.owed_record()
        finally:
            store.close()
    finally:
        os.close(root_fd)


def elect_with_owed(paths):
    root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        store = Projections(root_fd, paths.trusted_owner, paths.trusted_group)
        try:
            with acquire(root_fd, paths.trusted_owner, timeout=HOLDS_WAIT) as lock:
                store.elect(store.election(), lock, owe=True)
        finally:
            store.close()
    finally:
        os.close(root_fd)


class OwedStartTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def test_a_legacy_election_records_and_discharges_an_owed_start(self):
        self.assertIsNone(owed_record(self.paths))
        owed.owe_start(self.paths)
        self.assertTrue(owed_record(self.paths))
        owed.owe_start(self.paths)
        self.assertTrue(owed_record(self.paths))
        owed.discharge_start(self.paths)
        self.assertIsNone(owed_record(self.paths))

    def test_an_enabled_election_owes_nothing(self):
        self.elect_boot('enabled')
        owed.owe_start(self.paths)
        self.assertIsNone(owed_record(self.paths))

    def test_without_an_election_there_is_nothing_to_owe(self):
        (self.paths.root / 'run/trachuan-ingress/election.json').unlink()
        with self.assertRaises(ValueError):
            owed.owe_start(self.paths)
        self.assertIsNone(owed_record(self.paths))

    def test_discharging_nothing_changes_nothing(self):
        owed.discharge_start(self.paths)
        self.assertIsNone(owed_record(self.paths))


class HoldRemovalTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def clearing_marker(self):
        self.host.hold()
        marker = self.paths.holds_state / 'holds' / 'deploy-hold'
        marker.write_bytes(b'clearing\n')
        return marker

    def test_reconcile_restores_a_hold_whose_clear_the_open_function_never_began(self):
        marker = self.clearing_marker()
        self.host.reconcile_holds()
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(marker.read_bytes(), b'held\n')

    def test_reconcile_restores_a_hold_whose_canonical_file_is_gone(self):
        marker = self.clearing_marker()
        self.paths.hold.unlink()
        self.host.reconcile_holds()
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(marker.read_bytes(), b'held\n')

    def test_the_holds_store_restores_a_clearing_marker_by_default(self):
        marker = self.clearing_marker()
        with self.host.hold_helper()._locked() as (holds, lock):
            holds.reconcile(lock)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(marker.read_bytes(), b'held\n')

    def test_a_clearing_marker_is_always_restored_whatever_a_record_says(self):
        contents = (None, 'opening', 'verified', b'tampered\n')
        for content in contents:
            with self.subTest(content):
                self.setUp()
                marker = self.clearing_marker()
                if content is not None:
                    data = owed.content(self.paths, content) if isinstance(content, str) else content
                    self.paths.state.joinpath(owed.INTENT).write_bytes(data)
                    self.paths.state.joinpath(owed.INTENT).chmod(0o600)
                self.host.reconcile_holds()
                self.assertTrue(self.paths.hold.exists())
                self.assertEqual(marker.read_bytes(), b'held\n')

    def test_a_missing_holds_directory_removes_the_canonical_hold_only_under_the_lock(self):
        self.host.hold()
        shutil.rmtree(self.paths.holds_state / 'holds')
        with mock.patch('updater.deploy_host_holds.acquire', wraps=deploy_host_holds.acquire) as lock:
            self.host.clear_hold()
        self.assertEqual(lock.call_count, 2)
        self.assertFalse(self.paths.hold.exists())


class IntentRecordTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def path(self):
        return self.paths.state / owed.INTENT

    def test_the_record_is_fixed_content_root_0600(self):
        self.assertIsNone(owed.intent_state(self.paths))
        owed.intend(self.paths)
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertEqual(self.path().read_bytes(), owed.content(self.paths, 'opening'))
        self.assertEqual(stat.S_IMODE(self.path().stat().st_mode), 0o600)
        owed.intend(self.paths)
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        owed.settle_intent(self.paths)
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        owed.verify_intent(self.paths)
        self.assertEqual(owed.intent_state(self.paths), 'verified')
        owed.settle_intent(self.paths)
        self.assertIsNone(owed.intent_state(self.paths))
        owed.settle_intent(self.paths)

    def test_a_write_drops_the_other_copy_and_abandon_drops_every_copy(self):
        first, second = self.paths.state / owed.INTENT, self.paths.root / 'run/trachuan-ingress' / owed.INTENT
        second.write_bytes(owed.content(self.paths, 'verified'))
        second.chmod(0o600)
        owed.intend(self.paths)
        self.assertTrue(first.exists())
        self.assertFalse(second.exists())
        second.write_bytes(owed.content(self.paths, 'opening'))
        second.chmod(0o600)
        owed.abandon_intent(self.paths)
        self.assertFalse(first.exists())
        self.assertFalse(second.exists())

    def test_an_unreadable_or_unsafe_record_is_unsafe(self):
        def content():
            self.path().write_bytes(b'other\n')
            self.path().chmod(0o600)

        def mode():
            self.path().write_bytes(owed.content(self.paths, 'opening'))
            self.path().chmod(0o644)

        def link():
            self.path().symlink_to(self.paths.state / 'elsewhere')

        def directory():
            self.path().mkdir()

        def unreadable():
            self.path().write_bytes(owed.content(self.paths, 'opening'))
            self.path().chmod(0o000)
        for name, make in (('content', content), ('mode', mode), ('link', link), ('directory', directory),
                           ('unreadable', unreadable)):
            with self.subTest(name):
                self.path().chmod(0o600) if self.path().exists() and not self.path().is_symlink() else None
                if self.path().is_dir():
                    self.path().rmdir()
                else:
                    self.path().unlink(missing_ok=True)
                make()
                self.assertEqual(owed.intent_state(self.paths), 'unsafe')

    def test_a_record_that_cannot_be_inspected_is_unsafe(self):
        real = os.stat

        def denied(path, *args, **kwargs):
            if path == owed.INTENT:
                raise PermissionError('denied')
            return real(path, *args, **kwargs)
        with mock.patch.object(owed.os, 'stat', side_effect=denied):
            self.assertEqual(owed.intent_state(self.paths), 'unsafe')

    def test_a_record_owned_by_another_user_is_unsafe(self):
        owed.intend(self.paths)
        self.paths.trusted_owner += 1
        self.assertEqual(owed.intent_state(self.paths), 'unsafe')

    def test_the_discharge_removes_the_record_after_the_owed_start(self):
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        owed.discharged(self.paths)
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertIsNone(owed_record(self.paths))

    def test_a_failed_discharge_keeps_the_record_with_the_owed_start(self):
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        with mock.patch.object(owed, 'discharge_start', side_effect=OSError('busy')):
            owed.discharged(self.paths)
        self.assertEqual(owed.intent_state(self.paths), 'verified')
        self.assertTrue(owed_record(self.paths))

    def test_the_open_function_writes_the_record_before_the_owed_start_and_removes_it_last(self):
        seen = {}
        clear = self.host.clear_hold

        def clearing():
            seen['clear'] = (owed.intent_state(self.paths), bool(owed_record(self.paths)))
            return clear()
        self.host.hold()
        with mock.patch.object(self.host, 'clear_hold', side_effect=clearing):
            deploy_ready.open_ingress(self.host, lambda: False)
        self.assertEqual(seen['clear'], ('opening', True))
        self.assertIsNone(owed.intent_state(self.paths))


class ActivationOwedStartTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def test_the_activation_owes_the_start_before_it_clears_the_hold_and_discharges_after_the_probe(self):
        seen = {}
        clear, probe = self.host.clear_hold, self.host.probe

        def clearing():
            seen.setdefault('clear', owed_record(self.paths))
            return clear()

        def probing(edge=False):
            if edge:
                seen['probe'] = owed_record(self.paths)
            return probe(edge=edge)
        with mock.patch.object(self.host, 'clear_hold', side_effect=clearing), \
                mock.patch.object(self.host, 'probe', side_effect=probing):
            self.engine.activate(self.new)
        self.assertTrue(seen['clear'])
        self.assertTrue(seen['probe'])
        self.assertIsNone(owed_record(self.paths))

    def test_a_crash_between_the_clear_and_the_start_leaves_the_owed_start(self):
        real = self.host.systemctl

        def systemctl(action, *names):
            if action == 'start' and 'caddy' in names:
                raise Crash()
            return real(action, *names)
        with mock.patch.object(self.host, 'systemctl', side_effect=systemctl), \
                mock.patch.object(deploy_activate.Activator, 'secure_ingress'), \
                self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(owed_record(self.paths))

    def test_a_refused_clear_owes_nothing(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        with self.assertRaises(deploy_activate.ActivationDeferred):
            self.engine.activate(self.new)
        self.assertIsNone(owed_record(self.paths))


class UnsettledSkipTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def test_a_remembered_unsettled_reopen_skips_the_owed_start_and_keeps_the_record(self):
        from updater.deploy_ingress_resume import start_election
        from updater.deploy_ready import Reopen
        from updater.deploy_result import Result
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        result = Result(self.paths.result, self.paths.log)
        with mock.patch('updater.deploy_ingress_resume.start_caddy') as start:
            start_election(self.paths, self.host, result, reconciled=True, closed=False,
                           outcome=Reopen('failed', 'ingress reopen failed', None))
        start.assert_not_called()
        self.assertTrue(owed_record(self.paths))

    def test_an_opening_record_survives_step_7_and_a_verified_one_is_removed(self):
        from updater.deploy_ingress_resume import start_election
        from updater.deploy_result import Result
        result = Result(self.paths.result, self.paths.log)
        owed.intend(self.paths)
        self.host.hold()
        start_election(self.paths, self.host, result, reconciled=True, closed=False)
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        owed.verify_intent(self.paths)
        start_election(self.paths, self.host, result, reconciled=True, closed=False)
        self.assertIsNone(owed.intent_state(self.paths))


class ClosureHoldTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def closed(self, reason, scope=None):
        from updater.deploy_result import Result
        result = Result(self.paths.result, self.paths.log)
        if scope == 'connector':
            patch = mock.patch.object(edges, '_connector', return_value=reason)
            with mock.patch.object(edges, '_caddy', return_value=None), patch:
                return edges.edges_closed(self.host, result), result
        with mock.patch.object(edges, '_caddy', side_effect=[reason, None, None, None]):
            return edges.edges_closed(self.host, result), result

    def test_an_updater_broken_public_closure_sets_the_deploy_hold_and_is_returned(self):
        for reason in ('unreadable', 'projection'):
            with self.subTest(reason):
                self.paths.hold.unlink(missing_ok=True)
                (done, broken), _ = self.closed(reason)
                self.assertTrue(done)
                self.assertEqual(broken, reason)
                self.assertTrue(self.paths.hold.exists())

    def test_a_closure_another_owner_holds_sets_no_deploy_hold(self):
        (done, broken), _ = self.closed('ledger')
        self.assertTrue(done)
        self.assertIsNone(broken)
        self.assertFalse(self.paths.hold.exists())

    def test_a_connector_only_closure_never_holds_public_caddy(self):
        for reason in ('unreadable', 'hold'):
            with self.subTest(reason):
                (done, broken), _ = self.closed(reason, 'connector')
                self.assertTrue(done)
                self.assertIsNone(broken)
                self.assertFalse(self.paths.hold.exists())

    def test_an_interrupt_behind_an_edge_stop_failure_propagates_as_the_interrupt(self):
        from updater.deploy_result import Result
        failure = edges.EdgeStopUnproven('edge stop unproven: updater interrupted')
        failure.__cause__ = StopRequested('updater interrupted')
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(edges, '_caddy', side_effect=['unreadable', None, None, None]), \
                mock.patch.object(self.host, 'hold', side_effect=failure):
            with self.assertRaises(StopRequested):
                edges.edges_closed(self.host, result)

    def test_a_record_that_cannot_be_removed_is_reported_and_never_raised(self):
        from updater.deploy_result import Result
        owed.intend(self.paths)
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(owed, 'intent_state', return_value='opening'), \
                mock.patch.object(owed, 'abandon_intent', side_effect=OSError('read-only')), \
                mock.patch.object(edges, 'mode_of', return_value='enabled'):
            self.assertEqual(edges.edges_closed(self.host, result), (False, None))
        self.assertEqual((result.written['status'], result.written['step']), ('failed', 'holds'))

    def test_an_error_raised_while_an_interrupt_was_handled_is_an_interrupt(self):
        from updater.deploy_result import Result
        try:
            try:
                raise StopRequested('updater interrupted')
            except StopRequested:
                raise OSError('hold write failed')
        except OSError as error:
            caught = error
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(edges, '_caddy', side_effect=['unreadable', None, None, None]), \
                mock.patch.object(self.host, 'hold', side_effect=caught):
            with self.assertRaises(StopRequested):
                edges.edges_closed(self.host, result)
        self.assertIsNone(result.written)

    def test_a_closure_whose_hold_cannot_be_set_fails_the_run(self):
        with mock.patch.object(self.host, 'hold', side_effect=OSError('hold unavailable')):
            (done, broken), result = self.closed('unreadable')
        self.assertFalse(done)
        self.assertEqual((result.written['status'], result.written['step']), ('failed', 'holds'))


class BrokenClosureRunTest(ReportFixture, unittest.TestCase):
    def inactive_caddy(self):
        self.runner_with_fault(['systemctl', '--user', 'stop', 'trachuan-caddy.service'])
        self.secret_calls.clear()

    def test_the_hold_is_set_even_when_caddy_is_already_stopped_and_the_run_reports_it(self):
        self.inactive_caddy()
        self.app.phases = ('images',)
        with mock.patch.object(edges, '_caddy', return_value='unreadable'):
            self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertIn('unreadable', report['message'])
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        self.assertEqual(self.result()['status'], 'current')

    def transient(self):
        real = edges._caddy
        calls = []

        def caddy(*args, **kwargs):
            calls.append(1)
            return 'unreadable' if len(calls) == 1 else real(*args, **kwargs)
        return mock.patch.object(edges, '_caddy', side_effect=caddy)

    def test_the_broken_closure_stays_remembered_when_the_run_ends_at_a_backup(self):
        self.paths.backup_lock.with_name('active-job').touch()
        self.app.phases = ('images',)
        with self.transient():
            self.assertEqual(self.app.run(), 1)
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))
        self.assertIn('unreadable', self.result()['message'])

    def test_the_broken_closure_stays_remembered_when_recovery_reports_nothing(self):
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='stopped', step='recovery', authorization=None)
        self.state.save()
        self.app.phases = ('images',)
        with self.transient():
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'stopped')
        self.assertIn('unreadable', self.result()['message'])

    def test_an_operator_hold_closes_the_connector_and_never_public_caddy(self):
        self.host.holds().set_hold('operator')
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(any('trachuan-caddy.service' in args and args[2] == 'stop' for args in self.restarts()))

    def test_a_connector_state_that_cannot_be_read_never_holds_public_caddy(self):
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(edges, '_connector', return_value='unreadable'):
            self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(any('trachuan-caddy.service' in args and args[2] == 'stop' for args in self.restarts()))


class HousekeepingTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def test_a_rollback_that_returned_early_leaves_the_hold_to_the_reopen_path(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        answers = iter([True])
        engine = deploy_activate.Activator(self.state, self.store, self.host,
                                           public_pending=lambda: next(answers, False))
        self.calls.clear()
        self.assertEqual(engine.recover(), 'rolled_back')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(any('start' in args and 'trachuan-caddy.service' in args for args, _ in self.calls))
        self.assertIsNone(owed_record(self.paths))

    def test_a_transient_refusal_at_the_rollback_edge_leaves_the_hold_to_the_reopen_path(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        engine = deploy_activate.Activator(self.state, self.store, self.host)
        real = deploy_ready.gate_refusal
        seen = []

        def refusal(paths):
            seen.append(1)
            return 'unreadable' if len(seen) == 1 else real(paths)
        self.calls.clear()
        with mock.patch('updater.deploy_ready.gate_refusal', side_effect=refusal):
            self.assertEqual(engine.recover(), 'rolled_back')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(any('start' in args and 'trachuan-caddy.service' in args for args, _ in self.calls))
        self.assertIsNone(owed_record(self.paths))

    def test_a_hold_set_after_the_edge_probe_is_not_cleared_by_the_activation(self):
        real = self.host.probe

        def probe(edge=False):
            real(edge=edge)
            if edge:
                self.host.hold()
        self.calls.clear()
        with mock.patch.object(self.host, 'probe', side_effect=probe):
            self.engine.activate(self.new)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(len([1 for args, _ in self.calls if args[:3] == ['systemctl', '--user', 'start']
                              and 'trachuan-caddy.service' in args]), 1)


class ReopenOwedStartTest(ReportFixture, unittest.TestCase):
    def edge_probes(self):
        return [args for args, _, _ in self.secret_calls if args[:1] == ['curl'] and 'https://trachuan.vn/' in args]

    def reopen(self):
        return reopen_ingress(self.host, State(self.state.path).data, lambda: False)

    def test_the_reopen_owes_the_start_before_it_clears_the_hold_and_discharges_when_caddy_is_verified(self):
        self.host.hold()
        seen = {}
        clear, probe = self.host.clear_hold, self.host.probe

        def clearing():
            seen['clear'] = owed_record(self.paths)
            return clear()

        def probing(edge=False):
            if edge:
                seen['probe'] = owed_record(self.paths)
            return probe(edge=edge)
        with mock.patch.object(self.host, 'clear_hold', side_effect=clearing), \
                mock.patch.object(self.host, 'probe', side_effect=probing):
            outcome = self.reopen()
        self.assertEqual(outcome.kind, 'open')
        self.assertTrue(seen['clear'])
        self.assertTrue(seen['probe'])
        self.assertIsNone(owed_record(self.paths))

    def test_a_crash_between_the_clear_and_the_start_is_started_by_the_next_run(self):
        self.host.hold()
        real = self.host.systemctl

        def systemctl(action, *names):
            if action == 'start' and 'caddy' in names:
                raise Crash()
            return real(action, *names)
        with mock.patch.object(self.host, 'systemctl', side_effect=systemctl), \
                mock.patch('updater.deploy_ready.close_edges'), \
                self.assertRaises(Crash):
            self.reopen()
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(owed_record(self.paths))
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(len(self.caddy_starts()), 1)
        self.assertTrue(self.edge_probes())
        self.assertIsNone(owed_record(self.paths))
        self.assertTrue(self.caddy_open())
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.caddy_starts(), [])

    def test_a_run_never_starts_a_caddy_that_has_neither_a_hold_nor_an_owed_start(self):
        self.runner_with_fault(['systemctl', '--user', 'stop', 'trachuan-caddy.service'])
        self.assertIsNone(owed_record(self.paths))
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.caddy_starts(), [])

    def test_a_failed_reopen_that_re_set_the_hold_releases_the_owed_start_and_the_next_reopen_verifies_caddy(self):
        self.break_with_a_new_version()
        self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        self.assertIsNone(owed_record(self.paths))
        self.assertIsNone(owed.intent_state(self.paths))
        self.fix_with_a_new_version()
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed_record(self.paths))
        self.assertTrue(self.caddy_open())

    def lose_the_hold_after_a_failed_reopen(self):
        self.break_with_a_new_version()
        self.secret_calls.clear()
        real = self.app.host.hold

        def hold():
            if self.caddy_starts():
                raise OSError('hold unavailable')
            return real()
        with mock.patch.object(self.app.host, 'hold', side_effect=hold):
            self.assertEqual(self.app.run(), 1)

    def test_the_run_that_lost_the_hold_does_not_start_caddy_again(self):
        self.lose_the_hold_after_a_failed_reopen()
        self.assertEqual(len(self.caddy_starts()), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(owed_record(self.paths))
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))
        self.assertIn('edges stopped without a hold; reopen record kept', self.result()['message'])

    def test_the_next_run_probes_the_owed_start_the_updater_recorded_and_closes_on_failure(self):
        self.lose_the_hold_after_a_failed_reopen()
        self.secret_calls.clear()
        with mock.patch.object(self.app.host, 'probe', wraps=self.app.host.probe) as probe:
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(len(self.caddy_starts()), 1)
        self.assertIn(mock.call(edge=True), probe.call_args_list)
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self.caddy_open())
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))
        self.assertIn('ingress reopen failed', self.result()['message'])
        self.fix_with_a_new_version()
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertIsNone(owed_record(self.paths))
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        self.assertEqual(self.result()['status'], 'current')

    def test_the_hold_is_set_before_the_owed_start_is_finished(self):
        self.host.hold()
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        self.host.clear_hold()
        events = []
        real_hold = self.app.host.hold

        def hold():
            events.append('hold')
            return real_hold()
        inner = self.app.host.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', 'start'] and 'trachuan-caddy.service' in argv:
                events.append('start')
            return inner(args, input=input, **kwargs)
        self.app.host.runner = runner
        self.app.phases = ('images',)
        with mock.patch.object(self.app.host, 'hold', side_effect=hold):
            self.assertEqual(self.app.run(), 0)
        self.assertLess(events.index('hold'), events.index('start'))
        self.assertTrue(self.caddy_open())

    def test_a_transient_unreadable_closure_sets_the_hold_and_the_same_run_reopens(self):
        self.host.hold()
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        self.host.clear_hold()
        real = edges._caddy
        flips = []

        def caddy(*args, **kwargs):
            flips.append(1)
            return 'unreadable' if len(flips) <= 3 else real(*args, **kwargs)
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', side_effect=caddy):
            self.app.run()
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.caddy_open())
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertIsNone(owed_record(self.paths))

    def test_a_failed_start_of_an_owed_start_the_updater_recorded_fails_the_run(self):
        self.host.hold()
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        self.host.clear_hold()
        real = self.app.host.runner

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', 'start'] and 'trachuan-caddy.service' in argv:
                raise deploy_host.CommandError('start failed')
            return real(args, input=input, **kwargs)
        self.app.host.runner = runner
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual((self.result()['status'], self.result()['step']), ('failed', 'ingress'))

    def test_an_owed_start_the_updater_recorded_starts_the_connector(self):
        self.host.hold()
        owed.intend(self.paths)
        owed.owe_start(self.paths)
        self.host.clear_hold()
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(deploy_host.Host, 'start_connector_if_clear') as connector:
            self.assertEqual(self.app.run(), 0)
        connector.assert_called_once_with()
        self.assertEqual(len(self.caddy_starts()), 1)

    def test_a_boot_time_owed_start_keeps_its_own_rules(self):
        elect_with_owed(self.paths)
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(deploy_host.Host, 'start_connector_if_clear') as connector:
            self.assertEqual(self.app.run(), 0)
        connector.assert_not_called()
        self.assertEqual(len(self.caddy_starts()), 1)
        self.assertEqual(self.edge_probes(), [])
        self.assertIsNone(owed_record(self.paths))

    def test_an_interrupt_while_discharging_propagates(self):
        for error in (InterruptedError('stop'), StopRequested('updater interrupted')):
            with self.subTest(type(error).__name__):
                with mock.patch.object(owed, 'discharge_start', side_effect=error):
                    with self.assertRaises(type(error)):
                        owed.discharged(self.paths)

    def test_an_interrupt_while_closing_after_a_failed_reopen_propagates(self):
        self.host.hold()
        with mock.patch.object(self.host, 'probe', side_effect=deploy_host.CommandError('probe failed')), \
                mock.patch.object(self.host, 'hold', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(StopRequested):
                self.reopen()

    def test_a_discharge_failure_does_not_close_a_verified_caddy(self):
        self.host.hold()
        with mock.patch.object(owed, 'discharge_start', side_effect=OSError('busy')):
            outcome = self.reopen()
        self.assertEqual(outcome.kind, 'open')
        self.assertFalse(self.paths.hold.exists())


if __name__ == '__main__':
    unittest.main()
