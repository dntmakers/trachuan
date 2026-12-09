import copy
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_order as order
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_invariants_test import INIT, complete, rebuilt
from .ingress_reducer_test import OBSERVED, TAKEOVER, Routes
from .ingress_vectors import BOOT, HELD, INVOCATION, PIN_C, PIN_M, fixture, fixtures, h, proof, state


PHASE_ONE = reducer.PhaseOneChecks(root_request=True, locks_held=True)


class GenerationRuleTest(unittest.TestCase):
    def test_one_table_names_minting_and_keeping_events(self):
        mints = {'close-failure', 'clear-manual', 'transfer-takeover', 'transfer-recovery', 'transfer-rollback',
                 'transfer-fix-forward', 'repair-quarantine'}
        seen = set()
        for vector in [v for v in fixtures() if v['type'] == 'WAL']:
            wal = vector['value']
            name = vector['name'][len('wal-'):]
            with self.subTest(name=name):
                self.assertEqual(order.mints_generation(wal), name in mints or name.startswith('close-'))
            seen.add(name)
        self.assertTrue(mints - {'close-failure'} <= seen)


class CommitAuthorityTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_commit_rechecks_every_step(self):
        other = self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='deploy-mode', before=None,
                                                                        after=self.r.put(b'activate'))]))
        verify = state('verified')
        verify.update(roots=[other], verification=self.r.put(proof(self.r, self.routes.snapshot)))
        source = ledger(state())
        done = ledger(verify, dict(kind='verify', detail=dict(purpose='steady'), steps=[dict(kind='work', root=other, effect=0)], next=1,
                                   before=source.sha256))
        with self.assertRaises(codec.Refused):
            reducer.commit(done.raw, self.r)
        held = state()
        held['roots'] = sorted([mode.FORWARD, mode.INVERSE])
        forward = ledger(held, dict(kind='repair', detail=dict(action='reconcile'),
                                    steps=[dict(kind='work', root=mode.FORWARD, effect=0)], next=1, before=source.sha256))
        with self.assertRaises(codec.Refused):
            reducer.commit(forward.raw, self.r)


class BlockerTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r
        self.manual = ledger(state('blocked', 'unowned'))

    def supersede(self, current, **extra):
        return reducer.supersede(current.raw, self.r, generation=h('g'), transaction=h('t'), wal_id=h('w'), cause='failure',
                                 owner='unowned', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED), **extra)

    def test_existing_blocker_wins_and_release_is_validated(self):
        result = self.supersede(self.manual, blocked='budget').ledger.value()['state']
        self.assertEqual(result['blocked'], 'manual')
        for bad in ('bogus', ''):
            with self.subTest(release=bad):
                with self.assertRaises(codec.Invalid):
                    self.supersede(self.manual, release=bad)

    def test_manual_blocker_leaves_only_through_phase_one(self):
        intent = reducer.phase_one_close(self.manual.raw, self.r, generation=h('p1'), transaction=h('p1-tx'), wal_id=h('p1-wal'),
                                         holds=copy.deepcopy(HELD), observed=dict(marker=None, canonical=None), checks=PHASE_ONE)
        value = intent.ledger.value()['state']
        self.assertEqual((value['phase'], value['blocked'], value['owner'], value['release']), ('held', None, 'unowned', 'forbidden'))
        self.assertEqual(value['episode'], self.manual.value()['state']['episode'])
        self.assertEqual(reducer.commit(complete(intent.ledger, self.r).raw, self.r).value()['state']['phase'], 'held')
        with self.assertRaises(codec.Refused):
            reducer.phase_one_close(self.manual.raw, self.r, generation=h('p1'), transaction=h('p1-tx'), wal_id=h('p1-wal'),
                                    holds=copy.deepcopy(HELD), observed=OBSERVED, checks=None)
        budget = state('held', 'steady')
        budget.update(phase='blocked', blocked='budget')
        with self.assertRaises(codec.Refused):
            reducer.phase_one_close(ledger(budget).raw, self.r, generation=h('p1'), transaction=h('p1-tx'), wal_id=h('p1-wal'),
                                    holds=copy.deepcopy(HELD), observed=OBSERVED, checks=PHASE_ONE)


class StateShapeTest(unittest.TestCase):
    def test_stability_only_in_open_and_forbidden_only_unowned(self):
        routes = Routes()
        _, intent = routes.takeover()
        stable = dict(kind='stable', boot=BOOT, invocation=INVOCATION, first_ms='0', last_ms='300000')
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', rebuilt(intent, lambda v: v['state'].update(stability=stable)))
        forbidden = state('held', 'steady')
        forbidden['release'] = 'forbidden'
        with self.assertRaises(codec.Invalid):
            reducer.initial_close(forbidden, Routes().r, wal_id=h('w'), cause='failure', observed=dict(marker=None, canonical=None), checks=INIT)

    def test_takeover_keeps_exact_roots(self):
        routes = Routes()
        source, intent = routes.takeover()
        added = codec.build('Ledger', rebuilt(intent, lambda v: v['state'].update(roots=sorted([mode.FORWARD, mode.INVERSE]))))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, added, routes.r, TAKEOVER)
        self.assertEqual(fixture('holds-held'), HELD)
        self.assertNotEqual(PIN_M, PIN_C)


if __name__ == '__main__':
    unittest.main()
