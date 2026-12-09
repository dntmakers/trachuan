from unittest import mock

from . import deploy_ingress_codec as codec
from .deploy_ingress_exec_services import ReplayPending
from .deploy_ingress_holds import Holds
from .ingress_exec_crash_test import Crash, cut
from .ingress_exec_fixture import HELD
from .ingress_exec_vectors import STATE_OLD, Vectors, expected_commit


class ReconcileHookTest(Vectors):
    def setUp(self):
        super().setUp()
        self.holds = Holds(self.root_fd, 0, self.group)
        self.addCleanup(self.holds.close)

    def reconcile(self, executor):
        order = []
        real = executor.reconcile_hook

        def hook(lock):
            order.append('replay')
            return real(lock)
        with self.acquire() as lock:
            original = self.holds._directories

            def directories():
                order.append('reconcile')
                return original()
            with mock.patch.object(self.holds, '_directories', directories):
                self.holds.reconcile(lock, replay=hook)
        return order

    def test_wal_replay_runs_before_reconcile_and_defers_edge_stop(self):
        marker, canonical_pin = self.pins(), self.pins()
        intent = self.initial(marker, canonical_pin)
        with cut('checkpoint', 1, 'after'), self.assertRaises(Crash):
            self.executor('crashed').run(intent)
        self.assertFalse(self.canonical.exists())
        executor = self.executor('hook')
        self.assertEqual(self.reconcile(executor)[:2], ['replay', 'reconcile'])
        self.assertEqual(self.ledger_path.read_bytes(), expected_commit(intent, self.r))
        self.assertTrue(self.same(self.canonical, canonical_pin) and self.same(self.marker, marker))
        self.assertEqual(self.services.calls, [])
        executor.finish()
        self.assertEqual((self.services.calls, self.services.held_during), ([('stop_edges',)], []))

    def test_a_pending_work_step_stops_reconcile_before_any_hold_change(self):
        raw, _, _ = self.committed_held()
        self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        intent = self.repair(raw, self.work_effects())
        with cut('publish', 1, 'after'), self.assertRaises(Crash):
            self.executor('crashed').run(intent)
        operator = self.state / 'holds/operator-hold'
        operator.write_bytes(HELD)
        operator.chmod(0o644)
        with self.assertRaises(ReplayPending):
            self.reconcile(self.executor('hook'))
        self.assertFalse((self.state / 'admin-hold').exists())
        self.assertEqual(self.ledger_path.read_bytes(), intent.ledger.raw)
        self.assertEqual(self.services.calls, [])

    def test_no_ledger_means_reconcile_alone(self):
        operator = self.state / 'holds/operator-hold'
        operator.write_bytes(HELD)
        operator.chmod(0o644)
        self.assertEqual(self.reconcile(self.executor('hook')), ['replay', 'reconcile'])
        self.assertEqual((self.state / 'admin-hold').read_bytes(), HELD)
        self.assertFalse(self.ledger_path.exists())

    def test_committed_ledger_is_left_alone(self):
        raw, _, _ = self.committed_held()
        self.permit.write_bytes(b'{}\n')
        self.reconcile(self.executor('hook'))
        self.assertEqual(self.ledger_path.read_bytes(), raw)
        self.assertTrue(self.permit.exists())
        self.assertIsNone(codec.decode_ledger(raw).value()['wal'])
