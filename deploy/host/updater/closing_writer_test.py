import ast
import json
import re
import unittest
from datetime import datetime, timezone
from pathlib import Path
from unittest import mock

from updater import deploy_host, deploy_ingress_edges as edges
from updater.closing_class_test import ignoring_stops
from updater.closing_record_test import Ordered
from updater.closing_result_test import CrashedFixture
from updater.deploy_activate import Activator
from updater.deploy_corpus_result import ReleaseResult
from updater.deploy_host_holds import HostHolds
from updater.deploy_ingress_closing import (HOLD_FAILED, MODE_UNREADABLE, RECORD_UNREMOVABLE, RECORD_UNWRITABLE, STOP_FAILED, UNPROVEN,
                                            Closer, reasons)
from updater.deploy_result import Result
from updater.deploy_state import State

UPDATER = Path(__file__).parent
WRITER = {'deploy_ingress_edges.py', 'deploy_result.py'}
HELPERS = re.compile(r'\b(closing_lead|closing_text|with_closing|hold_ingress|contract_hold)\b')
SKIPPED_SOURCES = {'hold_callers_registry.py'}
OTHER_RESULTS = {'deploy_result.py', 'deploy_corpus_result.py', 'deploy_ingress_executor.py'}
UNBOUND = {'deploy_host.py': 'appends log lines only', 'main.py': 'bound after the contract check',
           'proof.py': 'logs only'}
SITES = (
    ('deploy_corpus.py', 'advance', 'current'), ('deploy_corpus.py', 'check', 'waiting'), ('deploy_corpus.py', 'conclude', 'ok'),
    ('deploy_corpus.py', 'noop', '*'), ('deploy_corpus.py', 'recover', 'failed'), ('deploy_corpus.py', 'recover', 'verified'),
    ('deploy_corpus.py', 'run', 'failed'), ('deploy_corpus.py', 'run', 'waiting'), ('deploy_corpus.py', 'start', 'verified'),
    ('deploy_host_holds.py', 'reconciled', 'failed'), ('deploy_ingress_edges.py', 'edges_closed', 'failed'),
    ('deploy_ready.py', 'report_ingress', '*'), ('deploy_ready.py', 'unclean_exit', 'failed'),
    ('deploy_run.py', 'activate', '*'), ('deploy_run.py', 'activate', 'skipped'), ('deploy_run.py', 'apply_rollback', 'verified'),
    ('deploy_run.py', 'backup_pending', 'skipped'), ('deploy_run.py', 'bootstrap', 'failed'), ('deploy_run.py', 'bootstrap_locked', '*'),
    ('deploy_run.py', 'failure', '*'), ('deploy_run.py', 'phased', '*'), ('deploy_run.py', 'secrets', 'failed'),
    ('deploy_run.py', 'verified', 'verified'), ('deploy_run_notes.py', 'noop', '*'), ('deploy_secrets.py', 'attempt', '*'),
    ('deploy_secrets.py', 'attempt', 'failed'), ('main.py', 'main', 'failed'),
)


def sources():
    return [path for path in sorted(UPDATER.glob('*.py')) if not path.name.endswith('_test.py') and path.name not in SKIPPED_SOURCES]


def write_sites():
    found = set()
    for path in sources():
        stack = []

        class Visitor(ast.NodeVisitor):
            def visit_FunctionDef(self, node):
                stack.append(node.name)
                self.generic_visit(node)
                stack.pop()

            def visit_Call(self, node):
                function = node.func
                if isinstance(function, ast.Attribute) and function.attr == 'write':
                    owner = function.value
                    name = owner.id if isinstance(owner, ast.Name) else owner.attr if isinstance(owner, ast.Attribute) else None
                    if name == 'result':
                        first = node.args[0].value if node.args and isinstance(node.args[0], ast.Constant) else '*'
                        found.add((path.name, stack[-1] if stack else '', first))
                self.generic_visit(node)
        Visitor().visit(ast.parse(path.read_text()))
    return found


class WriterScanTest(unittest.TestCase):
    def test_only_the_writer_names_the_closing_helpers(self):
        named = [path.name for path in sources() if path.name not in WRITER and HELPERS.search(path.read_text())]
        self.assertEqual(named, [])

    def test_only_the_edges_module_builds_the_closing_text(self):
        built = [path.name for path in sources() if 'ingress close failed' in path.read_text()]
        self.assertEqual(built, ['deploy_ingress_edges.py'])

    def test_every_result_write_site_is_in_the_table(self):
        self.assertEqual(write_sites(), set(SITES))

    def test_every_result_object_is_bound_to_a_host_or_is_listed_with_its_reason(self):
        unbound = set()
        for path in sources():
            for node in ast.walk(ast.parse(path.read_text())):
                if (isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id in ('Result', 'ReleaseResult')
                        and not any(keyword.arg == 'host' for keyword in node.keywords)
                        and not (node.func.id == 'ReleaseResult' and len(node.args) > 4)):
                    unbound.add(path.name)
        self.assertEqual(unbound - OTHER_RESULTS, set(UNBOUND))


class WriterTable:
    STATUSES = ('ok', 'verified', 'current', 'skipped', 'waiting', 'failed', 'stopped', 'rolled_back', 'bootstrapped')

    def writers(self):
        clock = lambda: datetime(2026, 1, 1, tzinfo=timezone.utc).timestamp()
        return (('result', Result(self.paths.result, self.paths.log, host=self.edge), self.paths.result),
                ('secrets', Result(self.paths.result.with_name('secrets.json'), self.paths.log, host=self.edge),
                 self.paths.result.with_name('secrets.json')),
                ('release', ReleaseResult(self.paths, clock, 'release', list, self.edge), self.paths.result.with_name('release.json')))

    def test_every_status_of_every_writer_leads_with_the_outcome(self):
        self.make_unclean()
        for label, writer, path in self.writers():
            for status in self.STATUSES:
                with self.subTest(label=label, status=status):
                    writer.write(status, 'step', 'a reason')
                    self.assertEqual(json.loads(path.read_bytes())['message'], 'ingress close failed: ' + self.OUTCOME + '; a reason')

    def test_a_reason_raised_by_a_closer_is_replaced_by_the_outcome_and_a_plain_one_is_not(self):
        self.make_unclean()
        for name in (HOLD_FAILED, STOP_FAILED, UNPROVEN, RECORD_UNWRITABLE, RECORD_UNREMOVABLE, MODE_UNREADABLE):
            with self.subTest(name):
                self.assertEqual(edges.closing_lead(self.edge, name), 'ingress close failed: ' + self.OUTCOME)
                self.assertEqual(edges.closing_lead(self.edge, reasons('cause', name)), 'ingress close failed: ' + self.OUTCOME + '; cause')
                self.assertEqual(edges.closing_lead(self.edge, reasons(name, 'cause')), 'ingress close failed: ' + self.OUTCOME + '; cause')
                self.assertEqual(edges.closing_lead(self.edge, str(name)), 'ingress close failed: ' + self.OUTCOME + '; ' + name)

    def test_the_text_of_a_closing_failure_is_marked_where_it_is_raised(self):
        for error in (edges.ClosingBlocked('x'), edges.RecordUnwritable('reopen record unwritable'), edges.StopUnproven('caddy stop unproven')):
            self.assertIsInstance(str(error), Closer)
        self.assertNotIsInstance(str(ValueError('x')), Closer)


class HoldFailedTableTest(WriterTable, Ordered, unittest.TestCase):
    OUTCOME = 'ingress hold failed; reopen record kept'

    def make_unclean(self):
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            edges.close_edges(self.edge)


class StopUnprovenTableTest(WriterTable, Ordered, unittest.TestCase):
    OUTCOME = 'caddy stop unproven'

    def make_unclean(self):
        self.edge.systemctl('start', 'caddy')
        ignoring_stops(self.edge)
        edges.close_edges(self.edge)


class DrivenSitesTest(Ordered, unittest.TestCase):
    def failed_close(self):
        self.paths.hold.unlink(missing_ok=True)
        first, second = self.unholdable()
        with first, second:
            edges.close_edges(self.edge)

    def test_a_skipped_backup_after_an_unclean_close_leads_and_does_not_exit_zero(self):
        self.app.phases = ('images',)
        self.paths.backup_lock.with_name('active-job').write_text('x')

        def reconciled(host, activator, result, replay):
            self.failed_close()
            return True
        with mock.patch('updater.deploy_run.reconciled', reconciled), \
                mock.patch('updater.deploy_run.edges_closed', return_value=(True, None)):
            self.assertEqual(self.app.run(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual((result['status'], result['step']), ('failed', 'ingress'))
        self.assertEqual(result['message'], 'ingress close failed: ingress hold failed; reopen record kept; '
                         'backup cancellation unconfirmed; retry later')

    def test_a_skipped_backup_after_a_clean_close_keeps_its_status_and_exits_zero(self):
        self.app.phases = ('images',)
        self.paths.backup_lock.with_name('active-job').write_text('x')
        self.assertEqual(self.app.run(), 0)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual((result['status'], result['message']), ('skipped', 'backup cancellation unconfirmed; retry later'))

    def test_a_failure_status_is_kept_and_only_its_message_is_led(self):
        self.failed_close()
        writer = Result(self.paths.result, self.paths.log, host=self.edge)
        writer.write('stopped', 'recovery', 'rollback failed')
        self.assertEqual(edges_status(self, writer), 1)
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'stopped')

    def test_a_secrets_conclusion_after_an_unclean_close_leads_in_secrets_json(self):
        self.reconcile.host = self.edge
        self.failed_close()
        with mock.patch.object(self.reconcile, 'reconcile', return_value=False), \
                mock.patch.object(self.reconcile, 'private', return_value='portal: a_secret: ReconcileError'):
            self.reconcile.run(force=True)
        stored = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual(stored['message'], 'ingress close failed: ingress hold failed; reopen record kept; portal: a_secret: ReconcileError')

    def test_an_unproven_stop_in_the_hold_before_a_public_rotation_reaches_the_run_result(self):
        self.fix_with_a_new_version()
        self.app.phases = ('secrets',)
        self.edge.systemctl('start', 'caddy')
        ignoring_stops(self.edge)
        self.assertEqual(self.app.run(), 1)
        report = json.loads(self.paths.result.read_bytes())
        self.assertEqual((report['status'], report['step']), ('failed', 'secrets'))
        self.assertTrue(report['message'].startswith('ingress close failed: caddy stop unproven; '), report['message'])
        stored = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertTrue(stored['message'].startswith('ingress close failed: caddy stop unproven; '), stored['message'])


def edges_status(case, writer):
    from updater.deploy_ready import unclean_exit
    return unclean_exit(writer, 0)


class StandaloneHoldEntryTest(Ordered, unittest.TestCase):
    def test_a_standalone_hold_starts_like_every_other_close(self):
        self.edge.proven, self.edge.last_close, self.edge.closes = True, object(), 4
        seen = []

        def proof(host):
            seen.append((host.proven, host.last_close, host.closes))
        with mock.patch.object(deploy_host, 'prove_stopped', proof):
            self.edge.hold()
        self.assertEqual(seen, [(False, None, 5)])

    def test_a_hold_inside_a_close_is_counted_once(self):
        before = self.edge.closes
        edges.close_edges(self.edge)
        self.assertEqual(self.edge.closes, before + 1)


class ReopenResetTest(CrashedFixture, unittest.TestCase):
    def test_a_rollback_that_opened_caddy_and_then_failed_to_commit_reports_the_new_closure(self):
        self.crashed()
        self.app.phases = ('images',)
        with mock.patch.object(State, 'activate', side_effect=ValueError('state commit failed')), \
                mock.patch('updater.deploy_activate.gate_refusal', return_value='projection'):
            self.assertEqual(self.app.run(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'stopped')
        self.assertEqual(result['message'], 'state commit failed; ingress stays closed: projection')
        self.assertFalse(self.caddy_open())

    def test_the_activator_forgets_an_open_after_it_closes_again(self):
        activator = Activator(self.state, self.store, self.edge)
        activator.opened = True
        with mock.patch('updater.deploy_activate.gate_refusal', return_value='hold'):
            activator.secured(ValueError('x'))
        self.assertFalse(activator.opened)
        self.assertEqual((activator.reopen.kind, activator.reopen.reason), ('closed', 'hold'))


class GateRefusedRunTest(Ordered, unittest.TestCase):
    def run_with(self, reason):
        newer = self.candidate(16, b'newer')
        self.app.registry.fetch.return_value = newer.directory
        self.app.phases = ('images',)
        real, calls = HostHolds.set_hold, []

        def once(holds, name):
            calls.append(name)
            if len(calls) == 1:
                raise OSError(5, 'input/output error')
            return real(holds, name)
        with mock.patch.object(HostHolds, 'set_hold', once), mock.patch('updater.deploy_ready.gate_refusal', return_value=reason):
            self.assertEqual(self.app.run(), 1)
        return json.loads(self.paths.result.read_bytes())

    def test_an_owner_held_refusal_reads_the_same_as_an_updater_state_refusal(self):
        for reason in ('hold', 'election'):
            with self.subTest(reason):
                result = self.run_with(reason)
                self.assertEqual((result['status'], result['message']), ('rolled_back', 'ingress stays closed: ' + reason))
                self.setUp()
