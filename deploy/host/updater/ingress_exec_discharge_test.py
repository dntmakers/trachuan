from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_alias_groups_test import Chains
from .ingress_exec_failure_test import FailureVectors
from .ingress_exec_fixture import ref
from .ingress_exec_vectors import STATE_NEW, STATE_OLD
from .ingress_vectors import digest, h


STATE = 'var/lib/trachuan-deploy/state.json'


class ExecutorDischargeTest(FailureVectors):
    def finished(self, intent):
        raw = intent.ledger.raw
        while codec.decode_ledger(raw).value()['wal']['next'] < len(codec.decode_ledger(raw).value()['wal']['steps']):
            raw = reducer.advance(raw, self.r).raw
        return raw

    def ledger(self):
        return codec.decode_ledger(self.ledger_path.read_bytes()).value()

    def signed(self):
        gate = self.gate()
        return [dict(kind='install', gate=gate), dict(kind='unit', action='reload-manager', gate=gate),
                dict(kind='unit', action='reset-caddy', gate=gate)]

    def test_a_unit_root_discharges_with_the_commit_that_completed_it_and_otherwise_waits_for_re_execution(self):
        raw, _, _ = self.committed_held()
        unit = dict(kind='unit', action='reset-caddy', gate=self.gate())
        intent = self.repair(raw, [unit])
        root = intent.ledger.value()['wal']['steps'][0]['root']
        pending = self.finished(intent)
        self.assertEqual(self.executor('unit').run(intent).status, 'committed')
        committed = self.ledger_path.read_bytes()
        self.assertIsNone(self.executor('lost').discharge())
        self.assertEqual(self.ledger_path.read_bytes(), committed)
        self.assertEqual(self.ledger()['state']['roots'], [root])
        again = self.repair(committed, [unit], label='again')
        self.assertEqual(again.ledger.value()['state']['roots'], [root])
        self.assertEqual(self.executor('again').run(again).status, 'committed')
        self.assertEqual([call for call in self.services.calls if call[0] == 'unit'], [('unit', 'reset-caddy', h('unit-manifest'))] * 2)
        result = self.executor('discharge').discharge(self.finished(again))
        self.assertEqual(result.status, 'committed')
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertEqual((self.ledger()['state']['roots'], self.ledger()['wal']), ([], None))
        done = self.ledger_path.read_bytes()
        with self.assertRaises(codec.Refused):
            self.executor('stale').discharge(pending)
        self.assertEqual(self.ledger_path.read_bytes(), done)
        self.assertIsNone(self.executor('empty').discharge())

    def test_a_completed_signed_install_root_discharges_an_older_unit_root_with_it(self):
        raw, _, _ = self.committed_held()
        older = self.repair(raw, [dict(kind='unit', action='reset-caddy', gate=self.gate())], label='older')
        self.assertEqual(self.executor('older').run(older).status, 'committed')
        source = self.ledger_path.read_bytes()
        install = self.repair(source, self.signed(), action='signed-install', label='install')
        roots = install.ledger.value()['state']['roots']
        self.assertEqual(len(roots), 2)
        self.assertEqual(self.executor('install').run(install).status, 'committed')
        before = self.ledger_path.read_bytes()
        result = self.executor('discharge').discharge(self.finished(install))
        self.assertEqual(result.status, 'committed')
        self.assertEqual(self.ledger()['state']['roots'], [])
        self.assertEqual(codec.decode_ledger(before).value()['state']['roots'], roots)

    def test_an_alias_that_cannot_be_read_safely_keeps_its_root(self):
        raw, _, _ = self.committed_held()
        path = self.seed_alias(STATE, STATE_OLD)
        intent = self.repair(raw, [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(STATE_NEW))])
        self.assertEqual(self.executor('write').run(intent).status, 'committed')
        self.assertEqual(path.read_bytes(), STATE_NEW)
        committed = self.ledger_path.read_bytes()
        path.chmod(0o644)
        self.assertIsNone(self.executor('unsafe').discharge())
        self.assertEqual(self.ledger_path.read_bytes(), committed)
        path.chmod(0o600)
        path.write_bytes(b'{"other":1}\n')
        self.assertIsNone(self.executor('other').discharge())
        self.assertEqual(self.ledger_path.read_bytes(), committed)
        path.write_bytes(STATE_NEW)
        self.assertEqual(self.executor('safe').discharge().status, 'committed')
        self.assertEqual((self.ledger()['state']['roots'], path.read_bytes()), ([], STATE_NEW))

    def test_a_pending_intent_with_a_conflicting_alias_group_fences_at_replay(self):
        chains = Chains()
        for alias, roots in chains.conflicts():
            with self.subTest(alias=alias, roots=len(roots)):
                self.fresh()
                raw, _, _ = self.committed_held()
                for data in chains.r.data.values():
                    self.put(data)
                source = codec.decode_ledger(raw)
                target = dict(source.value()['state'], roots=sorted(set(roots)))
                wal = dict(id=h('conflict'), kind='repair', before=source.sha256, after=digest(target), prior_release='forbidden',
                           detail=dict(action='reconcile'), steps=[dict(kind='work', root=roots[-1], effect=0)], next=0,
                           retain=dict(roots=[], objects=[], pins=[]))
                broken = codec.build('Ledger', dict(version=1, state=target, wal=wal)).raw
                self.seed_ledger(broken)
                result = self.executor().replay()
                self.assertEqual((result.status, self.ledger_path.read_bytes()), ('fenced', broken))
                self.assertIn('%s has more than one unresolved mutation' % alias, result.reason)
                self.assertEqual(self.services.calls, [('stop_edges',)])
                self.assertFalse((self.root / STATE).exists())
                self.assertIsNone(self.executor('pending').discharge())
                self.assertEqual(self.ledger_path.read_bytes(), broken)
