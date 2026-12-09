import ast
from contextlib import ExitStack
import json
import unittest
from pathlib import Path, PosixPath
from unittest import mock

from updater import deploy_host, deploy_ready, deploy_run
from updater import deploy_ingress_edges as edges
from updater import deploy_ingress_owed as owed
from updater.activation_test import Crash
from updater.closing_record_test import EIO, Ordered, stop_words, secrets_message
from updater.deploy_activate import Activator
from updater.deploy_host_holds import HostHolds, reconciled
from updater.deploy_corpus_database import Database
from updater.deploy_activation_reconcile import Records
from updater.deploy_io import CommandError, StopRequested
from updater.deploy_result import Result
from updater.deploy_secret_scope import public_pending
from updater.deploy_state import State
from updater.portal_marker_test import PortalFixture
from updater.test_user_support import fake_argv


def advance_by_preparing(corpus, directory, mode, held):
    corpus.prepare_activation()
    return True


class PreparePathTest(Ordered, unittest.TestCase):
    def secrets_json(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())

    def rotate_with_nothing_persistable(self):
        self.fix_with_a_new_version()
        first, second = self.unholdable()
        self.app.phases = ('corpus',)
        self.secret_calls.clear()
        return first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')), \
            self.real_run_up_to_the_prepare()

    def real_run_up_to_the_prepare(self):
        stack = ExitStack()
        for owner, name, value in ((deploy_run.Corpus, 'provision', None), (deploy_run.Corpus, 'recovery', None),
                                   (deploy_run.Corpus, 'prune', None), (Database, 'discard_lists', None),
                                   (Database, 'catalog', {}), (Records, 'reconcile', None)):
            stack.enter_context(mock.patch.object(owner, name, return_value=value))
        stack.enter_context(mock.patch.object(deploy_run.Corpus, 'advance', autospec=True, side_effect=advance_by_preparing))
        return stack

    def test_a_blocked_close_during_the_corpus_prepare_fails_the_run_at_secrets_with_the_closer_failure(self):
        first, second, third, fourth = self.rotate_with_nothing_persistable()
        with first, second, third, fourth:
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('failed', 'secrets'))
        closing = 'ingress close failed: ingress hold failed; reopen record unwritable'
        self.assertEqual(report['message'], closing)
        stored = self.secrets_json()
        self.assertEqual((stored['status'], stored['kind']), ('failed', 'withheld'))
        self.assertEqual(stored['message'], closing)
        release = json.loads(self.paths.result.with_name('release.json').read_bytes())
        self.assertEqual((release['status'], release['message']), ('failed', closing))

    def test_the_next_run_is_due_and_reopens_once_the_state_is_writable(self):
        first, second, third, fourth = self.rotate_with_nothing_persistable()
        with first, second, third, fourth:
            self.app.run()
        self.app.phases = ('secrets', 'images')
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())

    def test_a_secrets_run_that_cannot_close_returns_not_proceed_and_never_records_a_vault_failure(self):
        self.fix_with_a_new_version()
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertTrue(self.reconcile.failed)
        self.assertEqual(secrets_message(self.paths), 'ingress close failed: ingress hold failed; reopen record unwritable')
        self.assertEqual(self.secrets_json()['kind'], 'withheld')
        self.assertTrue(self.reconcile.due(False))


class SecuredRuleTest(Ordered, unittest.TestCase):
    def corrupt(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)

    def test_a_reconcile_refusal_leads_with_the_outcome_of_a_close_that_persisted_nothing(self):
        self.corrupt()
        activator = Activator(self.state, self.store, self.edge)
        with mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            self.assertFalse(reconciled(self.edge, activator, Result(self.paths.result, self.paths.log, host=self.edge), None))
        self.assertEqual(self.result()['message'], 'ingress close failed: projection mode unreadable; no hold set; '
                         'reopen record unwritable; hold reconcile refused: projection unreadable')
        self.assertFalse(self.caddy_open())

    def test_a_reconcile_refusal_with_an_unreadable_mode_names_that_the_close_set_no_hold(self):
        self.corrupt()
        activator = Activator(self.state, self.store, self.edge)
        self.assertFalse(reconciled(self.edge, activator, Result(self.paths.result, self.paths.log, host=self.edge), None))
        self.assertEqual(self.result()['message'], 'ingress close failed: projection mode unreadable; no hold set; '
                         'reopen record kept; hold reconcile refused: projection unreadable')
        self.assertEqual(owed.intent_state(self.paths), 'opening')

    def test_a_reconcile_refusal_whose_close_worked_keeps_the_plain_message(self):
        activator = Activator(self.state, self.store, self.edge)
        with mock.patch.object(self.edge, 'reconcile_holds', side_effect=ValueError('refused')):
            self.assertFalse(reconciled(self.edge, activator, Result(self.paths.result, self.paths.log, host=self.edge), None))
        self.assertEqual(self.result()['message'], 'hold reconcile refused: holds directory unsafe or unreadable')
        self.assertTrue(self.paths.hold.exists())

    def after_first(self, real):
        calls = []

        def action(*args, **kwargs):
            calls.append(1)
            if len(calls) == 1:
                return real(*args, **kwargs)
            raise OSError(28, 'no space')
        return action

    def lose_everything(self, error, keep_record=True):
        def lost(*args, **kwargs):
            self.paths.hold.unlink(missing_ok=True)
            if not keep_record:
                owed.abandon_intent(self.paths)
            raise error
        return lost

    def failing_closer(self, keep_record):
        return (mock.patch.object(HostHolds, 'set_hold', autospec=True, side_effect=self.after_first(HostHolds.set_hold)),
                mock.patch.object(deploy_host, 'hold_canonical_absent', side_effect=OSError(28, 'no space')),
                mock.patch.object(owed, 'intend', side_effect=self.after_first(owed.intend)))

    def resulting(self, error):
        self.app.step, self.app.host = 'activate', self.host
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.host), None, error)
        return self.result()['message']

    def test_an_activation_failure_is_worded_from_the_close_state_with_the_original_reason_after_it(self):
        one, two, three = self.failing_closer(True)
        with one, two, three, mock.patch.object(self.host, 'migrate', side_effect=self.lose_everything(ValueError('migration failed'))):
            with self.assertRaises(ValueError) as caught:
                self.engine.activate(self.new)
        self.assertEqual(str(caught.exception), 'migration failed')
        self.assertEqual(self.resulting(caught.exception),
                         'ingress close failed: ingress hold failed; reopen record kept; migration failed')

    def test_an_activation_failure_whose_close_persisted_nothing_names_the_record(self):
        one, two, three = self.failing_closer(False)
        with one, two, three, mock.patch.object(self.host, 'migrate',
                                                side_effect=self.lose_everything(ValueError('migration failed'), False)):
            with self.assertRaises(ValueError) as caught:
                self.engine.activate(self.new)
        self.assertEqual(self.resulting(caught.exception),
                         'ingress close failed: ingress hold failed; reopen record unwritable; migration failed')

    def test_an_activation_failure_whose_close_is_proven_gets_no_lead_even_when_a_closer_raised(self):
        with mock.patch.object(self.host, 'migrate', side_effect=ValueError('migration failed')), \
                mock.patch.object(self.host, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            with self.assertRaisesRegex(ValueError, '^migration failed$') as caught:
                self.engine.activate(self.new)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.resulting(caught.exception), 'migration failed')

    def test_an_activation_that_failed_on_the_closing_failure_itself_is_worded_once(self):
        def hold_with_an_unreadable_mode():
            projection = self.paths.holds_state / 'ingress-capability.json'
            projection.write_bytes(b'not json\n')
            projection.chmod(0o644)
            self.host.hold()
        with mock.patch.object(self.host, 'migrate', side_effect=hold_with_an_unreadable_mode):
            with self.assertRaises(edges.ModeUnreadable) as caught:
                self.engine.activate(self.new)
        self.assertEqual(str(caught.exception), 'projection mode unreadable; edges stopped')
        self.assertEqual(self.resulting(caught.exception), 'projection mode unreadable; edges stopped')

    def test_a_failed_recovery_leaves_the_rollback_reason_alone_in_the_recovery_message(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)
        owed.abandon_intent(self.paths)
        self.paths.hold.unlink(missing_ok=True)
        one, two, three = self.failing_closer(False)
        with one, two, three, mock.patch.object(self.engine, 'apply',
                                                side_effect=self.lose_everything(ValueError('rollback failed'), False)):
            self.assertEqual(self.engine.recover(), 'stopped')
        self.assertEqual(self.engine.recovery_message, 'rollback failed')

    def test_a_rollback_that_fails_with_a_command_error_reports_that_error(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)
        error = CommandError('command failed', reason='timeout', detail='podman run: timeout')
        with mock.patch.object(self.engine, 'apply', side_effect=error):
            self.assertEqual(self.engine.recover(), 'stopped')
        self.assertNotEqual(self.engine.recovery_message, 'interrupted activation recovered')
        self.assertIn('timeout', self.engine.recovery_message)

    def test_an_interrupt_as_the_original_error_is_not_converted(self):
        with mock.patch.object(self.engine, 'secure_ingress', side_effect=OSError('hold unavailable')):
            self.assertIsNone(self.engine.secured(StopRequested('updater interrupted')))


class SecretsInterruptFirstTest(PortalFixture, unittest.TestCase):
    def test_an_interrupt_held_while_classifying_beats_a_blocked_close(self):
        with mock.patch.object(self.reconcile, 'scope', side_effect=StopRequested('updater interrupted')), \
                mock.patch('updater.deploy_secrets_close.close_ingress', side_effect=edges.RecordUnwritable('x')):
            with self.assertRaises(StopRequested):
                self.reconcile.secure_ingress({'google_client_secret'})

    def test_a_blocked_close_alone_is_raised(self):
        with mock.patch('updater.deploy_secrets_close.close_ingress', side_effect=edges.RecordUnwritable('x')):
            with self.assertRaises(edges.RecordUnwritable):
                self.reconcile.secure_ingress({'google_client_secret'})

    def test_an_interrupt_from_engaging_a_private_partition_beats_a_blocked_close(self):
        self.settle(consumed=False)
        self.vault_error = 'auth_admin_portal_db_password'
        with mock.patch.object(self.reconcile, 'partition_state', return_value=(True, True)), \
                mock.patch.object(self.reconcile, 'engage', return_value=StopRequested('updater interrupted')), \
                mock.patch.object(self.reconcile, 'secure_ingress', side_effect=edges.RecordUnwritable('x')):
            with self.assertRaises(StopRequested):
                self.reconcile.run(force=True)


class HoldProbeTest(Ordered, unittest.TestCase):
    def failing_probe(self):
        real = PosixPath.exists

        def exists(path, *args, **kwargs):
            if path == self.paths.hold:
                raise EIO
            return real(path, *args, **kwargs)
        return mock.patch.object(PosixPath, 'exists', exists)

    def test_the_probe_names_the_three_states(self):
        self.assertEqual(edges.hold_probe(self.paths), 'absent')
        self.paths.hold.write_bytes(b'held\n')
        self.assertEqual(edges.hold_probe(self.paths), 'present')
        with self.failing_probe():
            self.assertEqual(edges.hold_probe(self.paths), 'unreadable')
            self.assertFalse(edges.hold_present(self.paths))
            self.assertTrue(edges.hold_maybe(self.paths))

    def test_an_unreadable_hold_never_grants_the_rolled_back_commit(self):
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)
        engine = Activator(self.state, self.store, self.host)
        engine.after_failed_reopen = True
        self.error_step = 'rollback:edge'
        with self.failing_probe():
            self.assertEqual(engine.recover(), 'stopped')
        self.assertEqual(State(self.state.path).data['journal']['status'], 'stopped')

    def test_an_unreadable_hold_makes_the_secrets_phase_due_and_the_report_failed(self):
        self.reconcile.data['last_success_at'] = self.reconcile.stamp()
        self.assertFalse(self.reconcile.due(False))
        with self.failing_probe():
            self.assertTrue(self.reconcile.due(False))
            self.assertEqual(deploy_ready.settle(self.paths, None, True), ('failed', 'ingress closed; deploy hold kept'))

    def test_an_unreadable_hold_does_not_start_a_reopen(self):
        with self.failing_probe():
            self.assertEqual(deploy_ready.reopen_ingress(self.edge, State(self.state.path).data, lambda: False), deploy_ready.IDLE)


PROBES = ('exists', 'is_file', 'is_dir', 'is_symlink', 'stat', 'lstat', 'resolve', 'samefile')
PATH_FORMS = ('exists', 'lexists', 'isfile', 'isdir', 'islink', 'getsize', 'realpath')
OS_FORMS = ('stat', 'lstat', 'access')


def touches_hold(node):
    return any(isinstance(part, ast.Attribute) and part.attr == 'hold' for part in ast.walk(node))


def direct_probes(source):
    found = []
    for node in ast.walk(ast.parse(source)):
        if not isinstance(node, ast.Call) or not isinstance(node.func, ast.Attribute):
            continue
        func = node.func
        on_hold = isinstance(func.value, ast.Attribute) and func.value.attr == 'hold' and func.attr in PROBES
        owner = ast.unparse(func.value)
        on_path = owner in ('os.path', 'path') and func.attr in PATH_FORMS and any(touches_hold(arg) for arg in node.args)
        on_os = owner == 'os' and func.attr in OS_FORMS and any(touches_hold(arg) for arg in node.args)
        if on_hold or on_path or on_os:
            found.append(node.lineno)
    return found


class ProductionProbeTest(unittest.TestCase):
    def test_no_production_module_other_than_the_edges_module_probes_the_deploy_hold_directly(self):
        found = []
        sources = sorted(Path(__file__).parent.glob('*.py'))
        for path in sources:
            if path.name.endswith('_test.py') or path.name.startswith(('test_', 'hold_callers')) or path.name == 'deploy_ingress_edges.py':
                continue
            found += [path.name + ':' + str(line) for line in direct_probes(path.read_text())]
        self.assertEqual(found, [])


class SharedPriorityTest(Ordered, unittest.TestCase):
    def unreadable(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)

    def test_a_stop_error_outranks_the_unreadable_mode_for_the_hold_and_for_the_close(self):
        self.unreadable()
        unproven = edges.EdgeStopUnproven('edge stop unproven: x')
        with mock.patch('updater.deploy_ingress_edges.ensure_edges_closed', side_effect=unproven):
            with self.assertRaises(edges.EdgeStopUnproven):
                self.edge.hold()
        with mock.patch.object(self.edge, 'cancel_edge', side_effect=CommandError('cancel timeout')):
            failure = edges.close_edges(self.edge).failure()
            self.assertIsInstance(failure, edges.ClosingBlocked)
            self.assertIsInstance(failure.__cause__, CommandError)

    def test_an_unwritten_record_outranks_the_unreadable_mode_for_the_hold_and_for_the_close(self):
        self.unreadable()
        with mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            with self.assertRaises(edges.RecordUnwritable):
                self.edge.hold()
            closed = edges.close_edges(self.edge)
        self.assertIsInstance(closed.blocked(), edges.RecordUnwritable)
        self.assertIsInstance(closed.failure(), edges.RecordUnwritable)

    def test_an_interrupt_from_the_record_alone_is_late_for_the_close(self):
        with mock.patch.object(owed, 'intend', side_effect=StopRequested('updater interrupted')):
            closed = edges.close_edges(self.edge)
        self.assertIsInstance(closed.late(), StopRequested)
        self.assertIsInstance(closed.blocked(), StopRequested)

    def test_a_blocked_close_with_a_readable_mode_and_a_hold_is_not_blocked(self):
        closed = edges.close_edges(self.edge)
        self.assertIsNone(closed.blocked())
        self.assertIsNone(closed.failure())


class SecretStateNoteTest(Ordered, unittest.TestCase):
    def notes(self):
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()] if self.paths.log.exists() else []
        return [line['message'] for line in lines if 'unreadable; recovery withheld' in line.get('message', '')]

    def test_the_note_is_written_only_when_the_secret_state_is_unreadable(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.assertTrue(public_pending(self.paths, self.edge, self.rules))
        self.assertEqual(self.notes(), [])
        (self.paths.state / 'secrets-state.json').write_bytes(b'garbage')
        self.assertTrue(public_pending(self.paths, self.edge, self.rules))
        self.assertEqual(len(self.notes()), 1)


class CancelEdgeProofTest(Ordered, unittest.TestCase):
    def ignore_stops(self):
        inner = self.edge.runner

        def runner(args, input=None, **kwargs):
            argv = fake_stop(args)
            if argv:
                return b''
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner

    def test_a_stop_that_exits_0_but_leaves_caddy_running_stays_unverified(self):
        self.edge.systemctl('start', 'caddy')
        self.assertTrue(self.edge.unverified_ingress)
        self.ignore_stops()
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.cancel_edge()
        self.assertTrue(self.edge.unverified_ingress)
        self.assertTrue(self.edge.edge_cancelled)

    def test_a_proven_stop_clears_the_flag(self):
        self.edge.systemctl('start', 'caddy')
        self.edge.cancel_edge()
        self.assertFalse(self.edge.unverified_ingress)
        self.assertFalse(self.caddy_open())

    def test_a_cancel_on_a_host_that_proved_nothing_proves_the_stop(self):
        before = len(self.restarts())
        self.edge.cancel_edge()
        self.assertGreater(len(self.restarts()) - before, 1)
        self.assertTrue(self.edge.proven)

    def test_a_cancel_after_the_hold_proved_the_stop_adds_no_proof_commands(self):
        self.edge.hold()
        before = len(self.restarts())
        self.edge.cancel_edge()
        self.assertEqual(len(self.restarts()) - before, 1)

    def test_a_stop_that_exits_0_with_the_mode_unreadable_is_unproven_not_stopped(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)
        self.ignore_stops()
        self.assertTrue(stop_words(self.edge).endswith('; caddy stop unproven'))

    def test_a_proven_stop_with_the_mode_unreadable_is_stopped(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)
        self.assertTrue(stop_words(self.edge).endswith('; caddy stopped'))

    def test_the_failed_reopen_wording_does_not_claim_a_stop_that_was_not_proven(self):
        self.edge.systemctl('start', 'caddy')
        self.ignore_stops()
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.cancel_edge()
        owed.abandon_intent(self.paths)
        self.record('opening')
        self.assertEqual(deploy_ready.failed(self.edge, ValueError('edge probe failed')).reason,
                         'ingress reopen failed; ingress may be open unverified: edge probe failed')

    def test_hold_ingress_names_an_unproven_stop(self):
        self.edge.systemctl('start', 'caddy')
        self.ignore_stops()
        self.assertTrue(stop_words(self.edge).endswith('; caddy stop unproven'))

    def test_a_proven_hold_clears_the_unverified_flag(self):
        self.edge.systemctl('start', 'caddy')
        self.edge.hold()
        self.assertFalse(self.edge.unverified_ingress)


def fake_stop(args):
    argv = fake_argv(args)
    return argv[:3] == ['systemctl', '--user', 'stop'] and any('trachuan-caddy' in item for item in argv)
