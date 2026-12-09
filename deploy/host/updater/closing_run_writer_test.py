import json
import unittest
from unittest import mock

from updater import deploy_ingress_edges as edges
from updater import deploy_host
from updater import deploy_ingress_owed as owed
from updater.closing_class_test import ignoring_stops
from updater.closing_record_test import Ordered, secrets_message
from updater import closing_report_test
from updater.closing_result_test import CrashedFixture
from updater.deploy_activate import Activator
from updater.deploy_host_holds import HostHolds
from updater.deploy_ingress_closing import HOLD_FAILED as CLOSER_HOLD, MODE_UNREADABLE, UNPROVEN, reasons, without_closers
from updater.deploy_io import StopRequested
from updater.deploy_ready import Reopen, line_of, report_ingress
from updater.deploy_result import Result
from updater.deploy_state import State
from updater.deploy_secret_scope import close_ingress
from updater.deploy_secrets import Secrets
from updater.reopen_gate_test import Enabling

HOLD_FAILED = 'ingress close failed: ingress hold failed; reopen record kept'


class SecretsFallbackTest(closing_report_test.PreparePathTest):
    def test_a_vault_failure_after_a_close_whose_hold_failed_leads_in_every_result(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        self.app.phases = ('corpus',)
        with first, second, self.real_run_up_to_the_prepare(), mock.patch.object(Secrets, 'fetch', side_effect=ValueError('vault down')):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        release = json.loads(self.paths.result.with_name('release.json').read_bytes())
        self.assertEqual((report['status'], report['step']), ('failed', 'secrets'))
        self.assertEqual(report['message'], HOLD_FAILED + '; secret replacement pending')
        self.assertEqual(release['message'], HOLD_FAILED + '; secret replacement pending before corpus activation')
        self.assertEqual(self.secrets_json()['message'], HOLD_FAILED + '; vault: ReconcileError')

    def test_a_missing_secret_after_an_unclean_close_leads(self):
        newer = self.candidate(16, b'newer')
        self.app.registry.fetch.return_value = newer.directory
        self.app.phases = ('images',)

        def reconciled(host, activator, result, replay):
            self.paths.hold.unlink(missing_ok=True)
            first, second = self.unholdable()
            with first, second:
                edges.close_edges(self.edge)
            return True
        with mock.patch('updater.deploy_run.reconciled', reconciled), \
                mock.patch('updater.deploy_run.edges_closed', return_value=(True, None)), \
                mock.patch.object(Secrets, 'missing', return_value='a_secret'):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'secrets'))
        self.assertEqual(report['message'], HOLD_FAILED + '; secret missing: a_secret')



class ClosureCheckWritesTest(Ordered, unittest.TestCase):
    def run_images(self, *patches):
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(edges, '_caddy', return_value='projection'):
            for patch in patches:
                patch.start()
                self.addCleanup(patch.stop)
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'holds'))
        return report['message']

    def test_a_record_that_cannot_be_written_leads_with_the_hold_and_the_record(self):
        first, second = self.unholdable()
        message = self.run_images(first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')))
        self.assertEqual(message, 'ingress close failed: ingress hold failed; reopen record unwritable')

    def test_a_failed_closer_with_a_proven_stop_and_a_hold_is_named_alone(self):
        message = self.run_images(mock.patch.object(self.app.host, 'cancel_edge', side_effect=edges.CommandError('cancel timeout')))
        self.assertEqual(message, 'edge stop failed')

    def test_a_closure_proof_that_fails_after_a_clean_close_is_named_alone(self):
        real = edges.ensure_edges_closed

        def proof(host, forced=()):
            if forced:
                return real(host, forced)
            raise edges.EdgeStopUnproven('edge stop unproven: x')
        message = self.run_images(mock.patch.object(edges, 'ensure_edges_closed', proof))
        self.assertEqual(message, 'edge stop unproven')

    def test_a_closure_proof_that_fails_after_an_unclean_close_leads(self):
        first, second = self.unholdable()
        real = edges.ensure_edges_closed

        def proof(host, forced=()):
            if forced:
                return real(host, forced)
            raise edges.EdgeStopUnproven('edge stop unproven: x')
        message = self.run_images(first, second, mock.patch.object(edges, 'ensure_edges_closed', proof))
        self.assertEqual(message, HOLD_FAILED)


class UnremovableRecordTest(Enabling, Ordered, unittest.TestCase):
    def test_an_enabled_mode_record_that_cannot_be_removed_is_named(self):
        self.enable()
        self.record('opening')
        self.app.phases = ('images',)
        self.secret_calls.clear()
        with mock.patch.object(owed, 'abandon_intent', side_effect=OSError(5, 'input/output error')):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step'], report['message']), ('failed', 'holds', 'reopen record unremovable'))


class HoldCloseFieldsTest(Ordered, unittest.TestCase):
    def corrupt(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)

    def test_a_standalone_hold_in_an_unreadable_mode_leaves_the_unreadable_outcome(self):
        self.paths.hold.unlink(missing_ok=True)
        self.corrupt()
        with self.assertRaises(Exception):
            self.edge.hold()
        self.assertEqual(edges.closing_lead(self.edge, 'x'),
                         'ingress close failed: projection mode unreadable; no hold set; reopen record kept; x')

    def test_a_standalone_hold_that_failed_is_not_reused_once_a_hold_exists(self):
        first, second = self.unholdable()
        with first, second, self.assertRaises(OSError):
            self.edge.hold()
        self.assertFalse(self.edge.last_close.held)
        self.edge.hold_helper().set_hold('deploy')
        closes = self.edge.closes
        from updater.deploy_secret_scope import close_for_failure
        close_for_failure(self.edge)
        self.assertEqual(self.edge.closes, closes + 1)

    def test_a_marker_failure_with_the_canonical_hold_in_place_words_the_stop_style_as_held(self):
        self.paths.hold.unlink(missing_ok=True)
        with mock.patch.object(HostHolds, 'set_hold', side_effect=OSError(5, 'eio')), self.assertRaises(OSError):
            self.edge.hold()
        self.assertTrue(self.paths.hold.exists())
        self.edge.announce = True
        self.assertEqual(edges.closing_lead(self.edge, 'x'), 'ingress close failed: ingress hold set; caddy stopped; x')


class PendingRollbackTest(CrashedFixture, unittest.TestCase):
    def test_a_rollback_whose_reopen_waits_for_a_secret_reads_as_pending_not_reopened(self):
        self.crashed()
        pending = iter([False])
        with mock.patch.object(type(self.app), 'secret_pending', lambda app: next(pending, True)):
            result = self.failure(edges.ClosingBlocked('deploy hold unavailable'))
        self.assertEqual(result['status'], 'rolled_back')
        self.assertEqual(result['message'], 'ingress closed: secret replacement pending')
        self.assertNotIn('reopened', result['message'])


class ProvenanceRunTest(Ordered, unittest.TestCase):
    def pending(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()

    def test_a_pending_public_secret_close_with_an_unproven_stop_names_it_once(self):
        self.pending()
        self.app.phases = ('images',)
        self.edge.systemctl('start', 'caddy')
        ignoring_stops(self.edge)
        self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'recovery'))
        self.assertEqual(report['message'], 'ingress close failed: caddy stop unproven')

    def test_a_blocked_secrets_run_with_no_original_reason_names_the_stop_once_in_secrets_json(self):
        self.reconcile.host = self.edge
        self.edge.systemctl('start', 'caddy')
        ignoring_stops(self.edge)
        with mock.patch.object(Secrets, 'attempt', side_effect=lambda force: close_ingress(self.edge)):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(secrets_message(self.paths), 'ingress close failed: caddy stop unproven')

    def test_a_blocked_close_keeps_the_closer_when_the_outcome_has_no_words(self):
        self.reconcile.host = self.edge
        self.edge.hold()
        projection = self.paths.holds_state / 'ingress-capability.json'

        def attempt(force):
            projection.write_bytes(b'not json\n')
            return self.reconcile.closing_after('portal: auth_admin_portal_db_password: ReconcileError', close_ingress, self.edge)
        with mock.patch.object(Secrets, 'attempt', side_effect=attempt):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(secrets_message(self.paths),
                         'projection mode unreadable; edges stopped; portal: auth_admin_portal_db_password: ReconcileError')


class ProvenanceReleaseTest(closing_report_test.PreparePathTest):
    def test_the_release_result_names_an_unproven_stop_once(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.app.phases = ('corpus',)

        def advance(corpus, directory, mode, held):
            self.edge.systemctl('start', 'caddy')
            ignoring_stops(self.edge)
            corpus.prepare_activation()
            return True
        with mock.patch.object(closing_report_test, 'advance_by_preparing', advance), self.real_run_up_to_the_prepare(), \
                mock.patch.object(Secrets, 'attempt', side_effect=lambda force: close_ingress(self.app.host)):
            self.app.run()
        release = json.loads(self.paths.result.with_name('release.json').read_bytes())
        self.assertEqual(release['message'], 'ingress close failed: caddy stop unproven')
        self.assertEqual(self.result()['message'], 'ingress close failed: caddy stop unproven')



class UncleanExitTest(Ordered, unittest.TestCase):
    def failed_close(self):
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            edges.close_edges(self.edge)

    def warnings(self):
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()] if self.paths.log.exists() else []
        return [line['message'] for line in lines if line.get('level') == 'warning']

    def test_an_owner_refusal_does_not_hide_an_unclean_close_from_the_exit_status(self):
        self.failed_close()
        result = Result(self.paths.result, self.paths.log, host=self.edge)
        result.write('skipped', 'backup', 'backup cancellation unconfirmed; retry later')
        self.assertEqual(report_ingress(result, self.paths, Reopen('closed', 'hold', None), 0, True), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertEqual(report['message'], HOLD_FAILED + '; backup cancellation unconfirmed; retry later')
        self.assertIn('ingress stays closed: hold', self.warnings())

    def test_a_deploy_deferred_by_a_restore_hold_after_an_unclean_pending_close_exits_one(self):
        newer = self.candidate(16, b'newer')
        self.app.registry.fetch.return_value = newer.directory
        self.app.phases = ('images',)
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual(report['status'], 'failed')
        self.assertTrue(report['message'].startswith(HOLD_FAILED), report['message'])

    def test_an_oversized_rewrite_publishes_the_overflow_and_still_exits_one(self):
        self.app.phases = ('images',)

        def reconciled(host, activator, result, replay):
            self.failed_close()
            return True

        def noop(result, state, digest, manifest):
            result.write('current', 'noop', 'manifest already seen', digest, dict(manifest, release='r' * 300))
        with mock.patch('updater.deploy_run.reconciled', reconciled), \
                mock.patch('updater.deploy_run.edges_closed', return_value=(True, None)), \
                mock.patch('updater.deploy_run.noop', noop), \
                mock.patch('updater.deploy_result.RESULT_LIMIT', 600):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step'], report['message']), ('failed', 'result', 'result too large'))

    def test_a_success_status_with_an_ingress_line_is_still_led_by_the_close(self):
        self.failed_close()
        result = Result(self.paths.result, self.paths.log, host=self.edge)
        result.ingress = lambda: line_of(Reopen('closed', 'election', None))
        result.write('current', 'noop', 'manifest already seen')
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'ingress'))
        self.assertEqual(report['message'], HOLD_FAILED + '; ingress stays closed: election')


class ReopenResetRunTest(CrashedFixture, unittest.TestCase):
    def test_a_rollback_that_opened_caddy_and_failed_to_commit_does_not_claim_an_owner_hold(self):
        self.crashed()
        self.app.phases = ('images',)
        with mock.patch.object(State, 'activate', side_effect=ValueError('state commit failed')), \
                mock.patch('updater.deploy_activate.gate_refusal', return_value=None):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['message']), ('stopped', 'state commit failed'))
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()]
        self.assertNotIn('ingress stays closed: hold', [line['message'] for line in lines if line.get('level') == 'warning'])
        self.assertFalse(self.caddy_open())


class StopPathNamingTest(CrashedFixture, unittest.TestCase):
    def test_a_stop_time_failure_does_not_name_the_closer_beside_a_healthy_close(self):
        self.edge.hold()
        self.edge.edge_cancelled = True
        self.app.step = 'activate'
        error = edges.closer_failure('deploy hold unavailable', StopRequested('updater interrupted'))
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.app.host), None, error, ('a note',))
        self.assertEqual(self.result()['message'], 'a note; caddy stopped')


class RollbackProofTest(CrashedFixture, unittest.TestCase):
    def test_a_run_start_rollback_whose_stop_proof_fails_after_the_first_close_names_it_once(self):
        self.crashed()
        self.app.phases = ('images',)
        real, calls = deploy_host.prove_stopped, []

        def proof(host):
            calls.append(1)
            if len(calls) == 1:
                return real(host)
            host.proven = False
            raise edges.EdgeStopUnproven('edge stop unproven: x')
        with mock.patch.object(deploy_host, 'prove_stopped', proof):
            self.assertEqual(self.app.run(), 1)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('stopped', 'recovery'))
        self.assertEqual(report['message'], 'ingress close failed: caddy stop unproven')


class IngressLineTest(Ordered, unittest.TestCase):
    def test_a_closer_reason_and_an_ingress_line_are_not_repeated_beside_the_outcome(self):
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            edges.close_edges(self.edge)
        result = Result(self.paths.result, self.paths.log, host=self.edge)
        result.ingress = lambda: line_of(Reopen('closed', 'election', None))
        result.write('failed', 'activate', str(edges.ClosingBlocked('deploy hold unavailable')))
        self.assertEqual(self.result()['message'], HOLD_FAILED + '; ingress stays closed: election')


class RepeatedReasonTest(unittest.TestCase):
    def test_a_reason_is_never_repeated_in_one_message(self):
        self.assertEqual(reasons('state commit failed', 'state commit failed'), 'state commit failed')
        self.assertEqual(reasons(reasons('a', 'b'), 'b', 'c'), 'a; b; c')

    def test_a_plain_and_a_marked_part_with_the_same_text_leave_one_unmarked_copy(self):
        for order in (('deploy hold unavailable', CLOSER_HOLD), (CLOSER_HOLD, 'deploy hold unavailable')):
            with self.subTest(order):
                merged = reasons(*order)
                self.assertEqual(str(merged), 'deploy hold unavailable')
                self.assertEqual(without_closers(merged), 'deploy hold unavailable')
        self.assertEqual(without_closers(reasons('cause', CLOSER_HOLD)), 'cause')

    def test_a_plain_part_equal_to_one_segment_of_a_closer_does_not_break_it(self):
        merged = reasons('edges stopped', MODE_UNREADABLE)
        self.assertEqual(str(merged), 'edges stopped; projection mode unreadable; edges stopped')
        self.assertEqual(without_closers(merged), 'edges stopped')

    def test_two_parts_that_share_a_tail_both_stay_whole(self):
        merged = reasons('copy failed; disk full', 'restore failed; disk full')
        self.assertEqual(str(merged), 'copy failed; disk full; restore failed; disk full')
        self.assertEqual(without_closers(merged), str(merged))

    def test_a_joined_reason_keeps_its_marks_when_it_is_joined_again(self):
        merged = reasons(reasons('cause', UNPROVEN), 'cause', 'other')
        self.assertEqual(str(merged), 'cause; edge stop unproven; other')
        self.assertEqual(without_closers(merged), 'cause; other')
        self.assertEqual(without_closers(UNPROVEN), '')
        self.assertEqual(without_closers('plain; text'), 'plain; text')


class RepeatedCommitFailureTest(CrashedFixture, unittest.TestCase):
    def run_twice(self, refusal):
        newer = self.candidate(16, b'newer')
        self.app.registry.fetch.return_value = newer.directory
        self.app.phases = ('images',)
        real, calls, gates = State.activate, [], []

        def activate(state, *args, **kwargs):
            calls.append(1)
            if len(calls) == 1:
                return real(state, *args, **kwargs)
            raise ValueError('state commit failed')

        def gate(paths):
            gates.append(1)
            return None if len(gates) == 1 else refusal
        with mock.patch.object(State, 'activate', activate), mock.patch('updater.deploy_activate.gate_refusal', side_effect=gate):
            self.assertEqual(self.app.run(), 1)
        return self.result()

    def test_an_activation_and_a_rollback_that_fail_with_the_same_reason_say_it_once(self):
        report = self.run_twice(None)
        self.assertEqual((report['status'], report['message']), ('stopped', 'state commit failed'))

    def test_the_same_with_an_updater_state_refusal_keeps_the_line_after_it(self):
        report = self.run_twice('election')
        self.assertEqual(report['message'], 'state commit failed; ingress stays closed: election')

    def test_a_recovery_whose_commit_fails_under_an_owner_hold_only_warns(self):
        self.crashed()
        self.app.phases = ('images',)
        with mock.patch.object(State, 'activate', side_effect=ValueError('state commit failed')), \
                mock.patch('updater.deploy_activate.gate_refusal', return_value='hold'):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['message'], 'state commit failed')
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()]
        self.assertIn('ingress stays closed: hold', [line['message'] for line in lines if line.get('level') == 'warning'])
