import ast
import itertools
import json
import re
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

from updater import deploy_ingress_edges as edges
from updater import deploy_ingress_owed as owed
from updater.activation_test import Crash
from updater.closing_record_test import Ordered, stop_words, secrets_message
from updater.closing_report_test import fake_stop
from updater.deploy_activate import Activator
from updater.deploy_contract import ContractError
from updater.deploy_host_holds import reconciled
from updater.deploy_ingress_bootstrap import OWNED, RUN, next_step, skipped
from updater import deploy_ingress_closing as closing_module
from updater.deploy_ingress_closing import Closer, EdgeStopUnproven, words
from updater.deploy_io import CommandError, StopRequested, stop
from updater.deploy_ready import reopen_ingress
from updater.deploy_result import Result, ResultTooLarge
from updater.deploy_secret_scope import public_pending
from updater.deploy_state import State
from updater.ingress_owed_test import elect_with_owed
from updater.portal_marker_test import PortalFixture
from updater.test_user_support import fake_argv


def ignoring_stops(host):
    inner = host.runner

    def runner(args, input=None, **kwargs):
        if fake_stop(args):
            return b''
        return inner(args, input=input, **kwargs)
    host.runner = runner


class ProofIsRecordedStateTest(Ordered, unittest.TestCase):
    def test_an_interrupted_install_close_whose_stop_proof_fails_is_not_worded_stopped(self):
        self.state.data['installed_bundle'] = None
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.state.data['active'], baseline=1,
                                          restart_postgres=False, status='started', step='install', authorization=None)
        engine = Activator(self.state, self.store, self.edge)
        ignoring_stops(self.edge)
        self.assertIsNone(engine.secured(ValueError('install failed')))
        self.assertEqual(edges.closing_lead(self.edge, 'install failed'), 'ingress close failed: caddy stop unproven; install failed')
        self.assertFalse(self.edge.proven)
        self.assertEqual(stop_words(self.edge), '; caddy stop unproven')

    def test_a_hold_write_failure_that_masks_the_proof_and_a_timed_out_cancel_say_the_stop_failed(self):
        self.caddy('start')
        inner = self.edge.runner

        def runner(args, input=None, **kwargs):
            if fake_stop(args):
                raise CommandError('command timed out', reason='timeout')
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner
        first, second = self.unholdable()
        with first, second:
            text = stop_words(self.edge)
        self.assertTrue(text.endswith('; caddy stop failed'), text)
        self.assertFalse(self.edge.proven)

    def test_a_reopen_that_fails_with_both_proofs_failing_is_never_called_a_kept_hold(self):
        elect_with_owed(self.paths)
        self.edge.hold()
        inner = self.edge.runner
        started = []

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            if argv[:3] == ['systemctl', '--user', 'start'] and 'trachuan-caddy.service' in argv:
                started.append(1)
            if started and fake_stop(args):
                return b''
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner
        with mock.patch.object(owed, 'discharged', side_effect=OSError(28, 'no space')):
            outcome = reopen_ingress(self.edge, State(self.state.path).data, lambda: False)
        self.assertIn('ingress may be open unverified', outcome.reason)
        self.assertTrue(self._edge_running['caddy'])
        self.assertIsNotNone(self.edge.last_close)

    def test_every_close_starts_without_a_proof_so_a_stale_one_cannot_skip_it(self):
        self.edge.hold()
        self.assertTrue(self.edge.proven)
        self.edge.systemctl('start', 'caddy')
        self.edge.proven = True
        ignoring_stops(self.edge)
        closed = edges.close_edges(self.edge)
        self.assertFalse(closed.proven)
        self.assertIsNotNone(closed.stopping())

    def test_a_failed_proof_clears_the_proof(self):
        self.edge.proven = True
        ignoring_stops(self.edge)
        with self.assertRaises(EdgeStopUnproven):
            edges.ensure_edges_closed(self.edge, edges.EDGES)
        self.assertFalse(self.edge.proven)

    def test_a_proof_refused_by_a_stop_request_clears_the_proof(self):
        self.addCleanup(stop.clear)
        self.edge.proven = True
        stop.request()
        with self.assertRaises(EdgeStopUnproven):
            edges.prove_stopped(self.edge)
        self.assertFalse(self.edge.proven)

    def test_a_failed_interrupted_install_stop_clears_the_proof(self):
        self.edge.proven = True
        with mock.patch('updater.deploy_host_admin.stop_edges_for_interrupted_install', side_effect=ValueError('edge did not stop')):
            with self.assertRaises(ValueError):
                self.edge.stop_edges_for_interrupted_install()
        self.assertFalse(self.edge.proven)

    def test_a_passing_interrupted_install_stop_sets_the_proof(self):
        with mock.patch('updater.deploy_host_admin.stop_edges_for_interrupted_install'):
            self.edge.stop_edges_for_interrupted_install()
        self.assertTrue(self.edge.proven)


class OneClosePerInterruptTest(Ordered, unittest.TestCase):
    def counted(self):
        inner, after = self.edge.runner, []

        def runner(args, input=None, **kwargs):
            if stop.requested() and fake_argv(args)[:3] == ['systemctl', '--user', 'stop']:
                after.append(kwargs.get('cancel'))
            return inner(args, input=input, **kwargs)
        self.edge.runner = runner
        return after

    def test_the_pending_check_at_run_start_closes_once_after_a_stop_request(self):
        self.addCleanup(stop.clear)
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        after = self.counted()
        stop.request()
        with self.assertRaises(StopRequested):
            public_pending(self.paths, self.edge, self.rules)
        self.assertEqual(after, [True])
        self.assertIsNotNone(self.edge.last_close)

    def test_the_wrapper_closes_when_the_interrupt_came_before_any_close(self):
        self.addCleanup(stop.clear)
        after = self.counted()
        stop.request()
        with mock.patch('updater.deploy_secret_scope._public_pending', side_effect=StopRequested('updater interrupted')):
            with self.assertRaises(StopRequested):
                public_pending(self.paths, self.edge, self.rules)
        self.assertEqual(after, [True])

    def test_a_reopen_interrupted_after_the_start_closes_once_and_records_the_close(self):
        self.addCleanup(stop.clear)
        elect_with_owed(self.paths)
        self.edge.hold()
        after = self.counted()

        def probe(*args, **kwargs):
            stop.request()
            raise StopRequested('updater interrupted')
        with mock.patch.object(self.edge, 'probe', side_effect=probe):
            with self.assertRaises(StopRequested):
                reopen_ingress(self.edge, State(self.state.path).data, lambda: False)
        self.assertEqual(after, [True])
        self.assertIsNotNone(self.edge.last_close)
        self.assertEqual(stop_words(self.edge), stop_words(self.edge))
        self.assertEqual(after, [True])


class FailureWordsTest(Ordered, unittest.TestCase):
    def failure(self, error, notes=()):
        self.app.step = 'activate'
        self.app.failure(Result(self.paths.result, self.paths.log, host=self.edge), None, error, notes)
        return json.loads(self.paths.result.read_bytes())['message']

    def test_a_close_already_made_in_the_run_is_worded_once_for_a_contract_error(self):
        first, second = self.unholdable()
        with first, second:
            edges.close_edges(self.edge)
            message = self.failure(ContractError('journal contracts'))
        self.assertEqual(message.count('ingress close failed'), 1, message)
        self.assertTrue(message.endswith('journal contracts'), message)

    def test_a_contract_error_without_an_outcome_gets_the_closing_outcome_first_when_it_failed(self):
        first, second = self.unholdable()
        with first, second:
            message = self.failure(ContractError('journal contracts'))
        self.assertEqual(message, 'ingress close failed: ingress hold failed; reopen record kept; caddy stopped; journal contracts')

    def test_a_healthy_close_after_a_contract_error_is_appended(self):
        self.assertEqual(self.failure(ContractError('journal contracts')), 'journal contracts; caddy stopped')

    def test_a_proven_cancelled_edge_after_a_stop_request_is_worded_stopped(self):
        self.addCleanup(stop.clear)
        self.edge.hold()
        self.edge.edge_cancelled = True
        stop.request()
        self.assertTrue(self.failure(StopRequested('updater interrupted')).endswith('; caddy stopped'))

    def test_a_cancelled_edge_that_is_not_proven_after_a_stop_request_is_worded_unproven(self):
        self.addCleanup(stop.clear)
        self.edge.edge_cancelled, self.edge.proven = True, False
        stop.request()
        message = self.failure(StopRequested('updater interrupted'))
        self.assertTrue(message.startswith('ingress close failed: '), message)
        self.assertIn('caddy stop unproven', message)


class RecordedStateClearedTest(Ordered, unittest.TestCase):
    def test_a_new_close_replaces_the_last_one(self):
        self.edge.last_close = marker = object()
        edges.close_edges(self.edge)
        self.assertIsInstance(self.edge.last_close, edges.Closed)
        self.assertIsNot(self.edge.last_close, marker)

    def test_a_run_forgets_the_last_close(self):
        self.edge.last_close = object()
        seen = []
        with mock.patch.object(type(self.app), 'locked', side_effect=lambda result: seen.append(self.app.host.last_close) or 0):
            self.app.run()
        self.assertEqual(seen, [None])


class PendingHandlersCloseTest(PortalFixture, unittest.TestCase):
    def pending(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()
        self.paths.hold.unlink(missing_ok=True)

    def test_a_result_too_large_with_a_public_secret_pending_closes_ingress(self):
        self.pending()
        with mock.patch.object(self.reconcile, 'conclude', side_effect=ResultTooLarge('result too large')):
            with self.assertRaises(ResultTooLarge):
                self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())

    def test_a_non_exception_failure_with_a_public_secret_pending_closes_ingress(self):
        self.pending()
        with mock.patch.object(self.reconcile, 'reconcile', side_effect=KeyboardInterrupt()):
            with self.assertRaises(KeyboardInterrupt):
                self.reconcile.run(force=True)
        self.assertTrue(self.paths.hold.exists())


class BlockedFailureNameTest(Ordered, unittest.TestCase):
    def blocked_after(self, error, setup=lambda: None):
        self.reconcile.host = self.edge
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')), \
                mock.patch.object(self.reconcile, 'reconcile', side_effect=error):
            setup()
            self.assertFalse(self.reconcile.run(force=True))
        return secrets_message(self.paths)

    def pending(self):
        self.reconcile.data['pending'] = {'google_client_secret': 2}
        self.reconcile.storage.save()

    def test_the_vault_handler_and_the_block_name_the_same_failure(self):
        self.pending()
        text = self.blocked_after(ValueError('boom'))
        self.assertRegex(text, r'^ingress close failed: ingress hold failed; reopen record unwritable; [a-z_0-9]+: ReconcileError$')

    def test_a_placeholder_vault_keeps_its_code(self):
        self.pending()
        self.reconcile.rules['vault_id'] = 'REPLACE'
        text = self.blocked_after(ValueError('boom'))
        self.assertTrue(text.startswith('ingress close failed: ') and text.endswith('PlaceholderVault'), text)

    def test_a_blocked_close_during_a_result_too_large_lets_the_overflow_publish_through(self):
        self.pending()
        self.reconcile.host = self.edge
        first, second = self.unholdable()
        with first, second, mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')), \
                mock.patch.object(self.reconcile, 'reconcile', return_value=False), \
                mock.patch.object(self.reconcile, 'conclude', side_effect=ResultTooLarge('result too large')):
            with self.assertRaises(ResultTooLarge):
                self.reconcile.run(force=True)


class PartitionFailureNameTest(PortalFixture, unittest.TestCase):
    def test_a_blocked_close_after_a_partition_failure_keeps_the_partition_prefix(self):
        self.settle(consumed=False)
        self.vault_error = 'auth_admin_portal_db_password'
        with mock.patch.object(self.reconcile, 'partition_state', return_value=(True, False)), \
                mock.patch('updater.deploy_secrets_close.close_ingress', create=True), \
                mock.patch.object(self.reconcile, 'secure_ingress', side_effect=edges.RecordUnwritable('reopen record unwritable')):
            self.assertFalse(self.reconcile.run(force=True))
        self.assertEqual(secrets_message(self.paths),
                         'reopen record unwritable; portal: auth_admin_portal_db_password: NotAuthorizedOrNotFound')


class OutcomeLeadsTest(Ordered, unittest.TestCase):
    def test_the_outcome_leads_a_reconcile_refusal_and_the_longest_outcome_fits_the_cut(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(b'not json\n')
        projection.chmod(0o644)
        with mock.patch.object(owed, 'intend', side_effect=OSError(28, 'no space')):
            reconciled(self.edge, Activator(self.state, self.store, self.edge), Result(self.paths.result, self.paths.log, host=self.edge), None)
        message = json.loads(self.paths.result.read_bytes())['message']
        self.assertTrue(message.startswith('ingress close failed: projection mode unreadable; no hold set; reopen record unwritable'),
                        message)
        self.assertIn('hold reconcile refused: projection unreadable', message)
        self.assertLessEqual(len('ingress close failed: ' + max(OUTPUTS, key=len)), 160)

    def test_the_closing_outcome_leads_in_the_run_result_and_the_recovery_message(self):
        first, second = self.unholdable()
        ignoring_stops(self.edge)
        self.edge.systemctl('start', 'caddy')
        with first, second:
            edges.close_edges(self.edge)
        self.assertEqual(edges.closing_lead(self.edge, 'a very long original reason'),
                         'ingress close failed: ingress hold failed; reopen record kept; caddy stop unproven; a very long original reason')

    def test_a_healthy_stop_time_close_is_appended_to_the_reason(self):
        self.edge.hold()
        self.edge.announce = True
        self.assertEqual(edges.closing_lead(self.edge, 'reason'), 'reason; caddy stopped')


def outputs():
    found = set()
    errors = (None, OSError('x'), EdgeStopUnproven('x'))
    stops = (None, CommandError('x'), EdgeStopUnproven('x'))
    for held, recorded, unreadable, unwritten, proven, hold_error, stop_error in itertools.product(
            (True, False), (True, False), (True, False), (True, False), (True, False), errors, stops):
        facts = SimpleNamespace(held=held, recorded=recorded, hold_error=hold_error, stop_error=stop_error, unreadable=unreadable,
                                unwritten=unwritten, proven=proven)
        for style in ('cause', 'stop', 'reopen'):
            found.add(words(facts, style))
    found.discard(None)
    return found


OUTPUTS = outputs()
TOKENS = ('ingress hold set', 'ingress hold failed', 'projection mode unreadable; no hold set', 'reopen record kept',
          'reopen record unwritable', 'caddy stopped', 'caddy stop failed', 'caddy stop unproven', 'deploy hold kept',
          'edges stopped without a hold; reopen record kept', 'edges stopped without a hold or a reopen record',
          'ingress may be open unverified')
SPLIT = re.compile('(?:' + '|'.join(re.escape(token) for token in sorted(TOKENS, key=len, reverse=True)) + ')(?:; |$)')


def made_of_tokens(text):
    return SPLIT.sub('', text) == ''


RUNBOOKS = ('deploy-holds.md', 'hold-commands.md', 'bootstrap-start.md')
STEMS = ('ingress close', 'ingress hold', 'ingress reopen', 'ingress may', 'reopen record', 'caddy stop', 'caddy start',
         'edge stop', 'edges stopped', 'deploy hold', 'deploy journal', 'projection mode', 'hold reconcile', 'deploy: hold',
         'ledger', 'state missing', 'configuration or', 'unsafe ingress', 'unsafe deploy', 'pin cleanup', 'public secret',
         'restore hold', 'nothing written', 'no hold', 'timer not', 'ingress stays', 'caddy drop-in')
STEM = re.compile(r'(?<![\w-])(?:' + '|'.join(re.escape(stem) for stem in STEMS) + ')')
PREFIXES = ('deploy: hold clear deploy ', 'failed: ', 'refused: ', 'ingress close failed: ', 'hold reconcile refused: ',
            'ingress stays closed: ', 'caddy start skipped: ', 'next: ', 'edges stopped: ')
TEMPLATES = frozenset((
    '; pin cleanup failed: <error>',
    'caddy start skipped: <cause>; next: <step>',
    'deploy: hold clear deploy failed: <cause>',
    'deploy: hold clear deploy failed: <cause>; ledger blocked manual',
    'deploy: hold clear deploy refused: <cause>; nothing written',
    'deploy: hold clear deploy refused: reopen record not removable: <cause>; nothing written',
    'edge stop unproven: <cause>',
    'ingress close failed: <outcome>',
    'ingress close failed: <outcome>; <activation reason>',
    'ingress close failed: <outcome>; <rollback error>',
    'interrupted activation recovered; ingress stays closed: <reason>',
    '<error>; ingress stays closed: <reason>',
    'ingress close failed: <outcome>; ingress stays closed: election',
    'projection mode unreadable; edges stopped; <name>: <code>',
    'projection mode unreadable; edges stopped; portal: <name>: <code>',
    'ingress close failed: <outcome>; <cause>',
    'ingress close failed: projection mode unreadable; no hold set; reopen record kept; <activation error>',
    'ingress close failed: projection mode unreadable; no hold set; reopen record kept; hold reconcile refused: <cause>',
    'ingress closed: <reason>',
    'ingress reopen failed; <state>: <cause>',
    'ingress stays closed: <reason>',
    'ledger <status>: <reason>',
    'ledger blocked: <blocker>',
    'reopen record not released: <cause>',
))


CLOSING = frozenset(('reopen record unwritable', 'projection mode unreadable; edges stopped', 'caddy stop failed',
                     'caddy stop unproven'))
CLOSERS = frozenset(str(value) for value in vars(closing_module).values() if isinstance(value, Closer))
ROLLED_BACK = 'ingress reopened by the rollback'
RETIRED = ('superseded by the rollback', 'superseded by a later close in the run', 'earlier close failure')
LEAD = 'ingress close failed: '
TAILS = ('; <activation error>', '; <activation reason>', '; <cause>', '; <rollback error>', '; hold reconcile refused: <cause>')
TIMER = '; timer not enabled'
DESCRIBED = re.compile('|'.join(re.escape(token) for token in sorted(TOKENS, key=len, reverse=True)))


def constants(*names):
    host = Path(__file__).parents[1]
    paths = [host / 'updater' / name for name in names] if names else [*host.glob('updater/*.py'), host / 'ingress-hold.py']
    return {node.value for path in paths if not path.name.endswith('_test.py') and not path.name.startswith('hold_callers')
            for node in ast.walk(ast.parse(path.read_text())) if isinstance(node, ast.Constant) and isinstance(node.value, str)}


def bootstrap_messages():
    causes = ('deploy journal stopped', 'deploy journal open', 'restore hold', 'deploy hold', 'public secret pending',
              *('ingress closed: ' + reason for reason in ('unreadable', 'projection', 'ledger')))
    found, timed = set(), set()
    for cause in causes:
        for recorded in (True, False):
            for unready in (True, False):
                found.add(skipped(cause, recorded, unready))
                if cause in OWNED and next_step(cause, recorded, unready) == RUN:
                    timed.add(skipped(cause, recorded, unready) + TIMER)
    return found | timed


BOOTSTRAP = bootstrap_messages()
DROPINS = frozenset(text for text in constants('deploy_host_admin.py') if text.startswith('caddy drop-in '))
REQUIRED = frozenset((skipped('public secret pending', True), skipped('deploy journal open', False, True),
                      skipped('deploy journal stopped', False, True), TIMER, ROLLED_BACK, *CLOSERS, *DROPINS))
PARTS = {part for message in (constants() | set(TOKENS) | OUTPUTS | BOOTSTRAP) for part in message.split('; ')}


def known(part):
    return part in PARTS or any(part.startswith(prefix) and known(part[len(prefix):]) for prefix in PREFIXES)


def led_problem(rest):
    if rest.startswith('<outcome>'):
        return None
    parts = rest.split('; ')
    for cut in range(len(parts), 0, -1):
        if '; '.join(parts[:cut]) in OUTPUTS:
            follow = parts[cut:]
            if follow and (follow[0] in TOKENS or follow[0] in CLOSERS):
                return 'outcome parts out of order, or a closer name after the outcome'
            return None
    return 'not a whole describer output in its order'


def described_problem(span):
    body = span[2:] if span.startswith('; ') else span
    if body.startswith(LEAD):
        return led_problem(body[len(LEAD):])
    if '<' in body:
        body = next((body[:-len(tail)] for tail in TAILS if body.endswith(tail)), body)
    if body in OUTPUTS or (span == body and body in TOKENS):
        return None
    return 'not a whole describer output in its order'


def quoted_message_problem(span):
    if not STEM.search(span):
        return None
    if '<' in span and span not in TEMPLATES:
        return 'not a declared template'
    if span.startswith('caddy start skipped: ') and '<' not in span and span not in BOOTSTRAP:
        return 'not a message bootstrap produces'
    if span.startswith(LEAD) or DESCRIBED.search(span):
        problem = described_problem(span)
        if problem:
            return problem
    if '<' in span:
        return None
    body = span[2:] if span.startswith('; ') else span
    unknown = [part for part in body.split('; ') if not known(part)]
    return 'no code produces %r' % unknown if unknown else None


def spans_of(text):
    return re.findall(r'`([^`\n]+)`', re.sub(r'```.*?```', '', text, flags=re.S))


def runbook_texts():
    return {name: (Path(__file__).parents[3] / 'docs/runbooks' / name).read_text() for name in RUNBOOKS}


def runbook_problems(texts):
    quoted = {span for text in texts.values() for span in spans_of(text)}
    problems = ['%s quotes %r: %s' % (name, span, quoted_message_problem(span))
                for name, text in sorted(texts.items()) for span in sorted(set(spans_of(text))) if quoted_message_problem(span)]
    problems += ['the runbooks no longer quote %r' % span for span in sorted((REQUIRED | TEMPLATES) - quoted)]
    problems += ['%s still has the retired wording %r' % (name, phrase)
                 for name, text in sorted(texts.items()) for phrase in RETIRED if phrase in text]
    return problems


class RunbookMatchesDescriberTest(unittest.TestCase):
    runbook = (Path(__file__).parents[3] / 'docs/runbooks/deploy-holds.md').read_text()

    def test_every_describer_output_is_made_of_documented_tokens(self):
        for text in OUTPUTS:
            with self.subTest(text):
                self.assertTrue(made_of_tokens(text), text)

    def test_every_token_is_in_the_runbook(self):
        for token in TOKENS:
            with self.subTest(token):
                self.assertTrue(token in self.runbook, token)

    def test_the_drop_in_messages_come_from_the_code(self):
        self.assertIn('caddy drop-in present', DROPINS)
        self.assertGreaterEqual(len(DROPINS), 5)

    def test_the_closing_errors_are_the_codes_own_text(self):
        self.assertIn('ingress stays closed: ', constants('deploy_ready.py'))
        closing = constants('deploy_ingress_closing.py', 'deploy_ingress_edges.py')
        self.assertEqual((CLOSING | CLOSERS) - closing, set())
        self.assertIn(ROLLED_BACK, constants('deploy_run.py'))
        self.assertEqual([phrase for phrase in RETIRED if any(phrase in text for text in constants())], [])

    def test_every_quoted_message_is_produced_whole_and_every_required_one_is_quoted(self):
        self.assertEqual(runbook_problems(runbook_texts()), [])

    def test_a_mutated_runbook_fails(self):
        texts = runbook_texts()
        mutations = {
            'wrong next step': (skipped('deploy journal open', False, True),
                                'caddy start skipped: deploy journal open; next: trachuan-deploy hold clear deploy, then rerun bootstrap'),
            'held step changed': (skipped('public secret pending', True),
                                  'caddy start skipped: public secret pending; next: fix it, then rerun bootstrap'),
            'reordered outcome': ('ingress close failed: ingress hold failed; reopen record unwritable',
                                  'ingress close failed: reopen record unwritable; ingress hold failed'),
            'invented outcome': ('ingress close failed: ingress hold failed; reopen record unwritable', 'ingress close failed: ledger absent'),
            'dropped timer suffix': (TIMER, 'timer failure'),
            'dropped held message': (skipped('public secret pending', True), 'held message'),
            'dropped mode message': (skipped('deploy journal stopped', False, True), 'mode message'),
            'dropped rollback reason': (ROLLED_BACK, 'rollback reason'),
            'invented drop-in message': ('caddy drop-in search loop', 'caddy drop-in loop detected'),
            'retired wording': (ROLLED_BACK, ROLLED_BACK + '`, `earlier close failure'),
        }
        for label, (old, new) in mutations.items():
            with self.subTest(label):
                where = next((name for name, text in texts.items() if '`%s`' % old in text), None)
                self.assertIsNotNone(where, old)
                mutated = dict(texts, **{where: texts[where].replace('`%s`' % old, '`%s`' % new)})
                self.assertNotEqual(runbook_problems(mutated), [])

    def test_only_an_owned_cause_carries_the_timer_suffix(self):
        self.assertIn(skipped('deploy journal open', True) + TIMER, BOOTSTRAP)
        self.assertNotIn(skipped('deploy hold', True) + TIMER, BOOTSTRAP)
        self.assertIsNotNone(quoted_message_problem(skipped('restore hold', True) + TIMER))

    def test_a_misspelt_message_or_template_fails(self):
        for span in ('reopen record unwritabel', 'ingress close faild: <outcome>; <cause>', 'ingress close failed: caddy stop unprovn',
                     '; caddy stoped', 'deploy: hold clear deploy refused: ledger presence unknwn; nothing written',
                     'reopen record unwritable; ingress hold failed', 'ingress close failed: ledger absent',
                     'ingress close failed: reopen record unwritable',
                     'ingress close failed: ingress hold failed; reopen record kept; edge stop failed'):
            with self.subTest(span):
                self.assertIsNotNone(quoted_message_problem(span))
        for span in ('ingress close failed: ingress hold failed; reopen record unwritable', 'edges stopped: unfinished reopen',
                     TIMER, skipped('deploy journal open', False, True),
                     'ingress close failed: ingress hold failed; reopen record kept; ' + skipped('public secret pending', True),
                     'deploy: hold clear deploy failed: deploy lock busy', 'trachuan-deploy hold clear deploy'):
            with self.subTest(span):
                self.assertIsNone(quoted_message_problem(span))
