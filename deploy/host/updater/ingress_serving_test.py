import copy
import json
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_deployment as deployment_state
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_episode_test import wal_over
from .ingress_reducer_test import Routes
from .ingress_vectors import HELD, canonical, deployment, h, journal, proof, state


A, B = h('image-a'), h('image-b')


def snapshot(active, status=None, target=None, previous=None):
    found = None if status is None else journal(target, previous, status)
    value = deployment(active, journal=found)
    if found is not None:
        value['accepted']['image'] = {'101': dict(hash=active, status='active')}
    return value


def steps(root):
    return [dict(kind='work', root=root, effect=0)] + [dict(kind='link-hold', target=name, before=None, after=HELD[name])
                                                       for name in ('marker', 'canonical')]


class ServingTargetTest(unittest.TestCase):
    def test_serving_target_follows_the_journal_status(self):
        for value, expected in ((snapshot(A, 'started', B, A), B), (snapshot(A, 'recovering', B, A), A),
                                (snapshot(B, 'stopped', B, A), A), (snapshot(B, 'activated', B, A), B),
                                (snapshot(A, 'rolled_back', B, A), A), (snapshot(A), A)):
            with self.subTest(status=(value['journal'] or {}).get('status')):
                self.assertEqual(deployment_state.serving_target(canonical(value) + b'\n'), expected)
        with self.assertRaises(codec.Invalid):
            deployment_state.serving_target(b'{"version":1}')


class TransferCase(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r
        self.root = self.routes.world.roots[1]

    def budget(self, owner='activation', known=True, release='automatic'):
        value = dict(state('held', owner), phase='blocked', blocked='budget', release=release)
        value['episode'] = dict(id='c' * 64, attempts=3, known=known)
        return value

    def transfer(self, source_value, source_snapshot, target_snapshot, route='rollback', effect=None, **changes):
        source = ledger(source_value)
        before, after = self.r.put(source_snapshot), self.r.put(target_snapshot)
        root = self.r.root(dict(version=1, kind='work', effects=[effect or dict(kind='file', target='state', before=before, after=after)]))
        target = dict(source_value, phase='held', blocked=None, generation=h('tg'), transaction=h('tt'), roots=sorted(set(source_value['roots']) | {root}),
                      verification=None, episode=dict(id=h('new-episode'), attempts=0, known=True))
        target.update(changes)
        detail = dict(route=route, source=before, target=after, verification=None)
        return source, wal_over(source, target, 'transfer', detail, steps=steps(root))

    def publish(self, source, intent, checks=None):
        route = intent.value()['wal']['detail']['route']
        return reducer.validate_publish(source, intent, self.r, checks or reducer.JournalTransferChecks(route, True, True))



class BudgetTransferTest(TransferCase):
    def test_rollback_from_blocked_budget_reopens_with_a_new_episode(self):
        source, intent = self.transfer(self.budget(), snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A))
        published = self.publish(source, intent)
        raw = published.ledger.raw
        for _ in intent.value()['wal']['steps']:
            raw = reducer.advance(raw, self.r).raw
        committed = reducer.commit(raw, self.r).value()['state']
        self.assertEqual((committed['blocked'], committed['episode']), (None, dict(id=h('new-episode'), attempts=0, known=True)))

    def test_same_serving_target_never_leaves_budget(self):
        for label, before, after in (('previous fails during rollback', snapshot(A, 'recovering', B, A), snapshot(A, 'rolled_back', B, A)),
                                     ('A to B to A', snapshot(A), snapshot(A, 'rolled_back', B, A)),
                                     ('stopped', snapshot(B, 'stopped', B, A), snapshot(A, 'rolled_back', B, A))):
            for episode in (None, self.budget()['episode']):
                with self.subTest(case=label, kept=episode is not None):
                    changes = {} if episode is None else dict(episode=episode, release='operator')
                    source, intent = self.transfer(self.budget(), before, after, **changes)
                    with self.assertRaises(codec.Refused):
                        self.publish(source, intent)

    def test_unknown_history_and_unowned_budget_are_refused(self):
        for value in (self.budget(known=False), self.budget('unowned', release='forbidden')):
            for episode in (dict(value['episode'], id=h('new-episode'), attempts=0, known=True), value['episode']):
                with self.subTest(owner=value['owner'], known=value['episode']['known'], kept=episode == value['episode']):
                    source, intent = self.transfer(value, snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A),
                                                   owner=value['owner'], release=value['release'], episode=episode)
                    with self.assertRaises(codec.Refused):
                        self.publish(source, intent)

    def test_target_changing_keeps_effective_release_and_same_target_caps_operator(self):
        moved = (snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A))
        source, intent = self.transfer(self.budget(), *moved, release='operator')
        with self.assertRaises(codec.Refused):
            self.publish(source, intent)
        held = dict(state('held', 'activation'))
        held['episode']['attempts'] = 2
        stopped = (snapshot(B, 'stopped', B, A), snapshot(B, 'stopped', B, A))
        for release, accepted in (('automatic', False), ('operator', True)):
            with self.subTest(release=release):
                source, intent = self.transfer(held, *stopped, route='recovery', release=release, episode=held['episode'])
                if accepted:
                    self.publish(source, intent)
                else:
                    with self.assertRaises(codec.Refused):
                        self.publish(source, intent)

    def test_non_blocked_episode_follows_the_serving_target(self):
        held = state('held', 'activation')
        held['episode']['attempts'] = 2
        moved = (snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A))
        source, intent = self.transfer(held, *moved, episode=held['episode'])
        with self.assertRaises(codec.Refused):
            self.publish(source, intent)
        source, intent = self.transfer(held, *moved)
        self.publish(source, intent)
        same = (snapshot(A), snapshot(A))
        source, intent = self.transfer(held, *same, release='operator')
        with self.assertRaises(codec.Refused):
            self.publish(source, intent)
        source, intent = self.transfer(held, *same, release='operator', episode=held['episode'])
        self.publish(source, intent)

    def test_steady_becomes_activation_only_when_opening_a_journal(self):
        steady = state('held', 'steady')
        steady['episode']['attempts'] = 2
        opening = (snapshot(A), snapshot(A, 'started', B, A))
        source, intent = self.transfer(steady, *opening, route='fix-forward', owner='activation')
        self.publish(source, intent)
        source, intent = self.transfer(steady, snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A), owner='activation')
        with self.assertRaises(codec.Refused):
            self.publish(source, intent)

    def test_transfer_verification_is_null_only_for_a_held_landing(self):
        held = state('held', 'activation')
        source, intent = self.transfer(held, snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A))
        value = intent.value()
        verified = copy.deepcopy(value)
        fresh = self.r.put(proof(self.r, value['wal']['detail']['target'], generation=h('tg'), transaction=h('tt')))
        verified['state'].update(phase='verified', verification=fresh)
        verified['wal']['after'] = codec.digest(verified['state'])
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', verified)
        stale = copy.deepcopy(value)
        stale['state']['verification'] = self.r.put(proof(self.r, self.routes.snapshot, generation=h('tg'), transaction=h('tt')))
        stale['wal']['after'] = codec.digest(stale['state'])
        with self.assertRaises(codec.Invalid):
            reducer.validate_publish(source, codec.build('Ledger', stale), self.r)
        takeover = self.routes.takeover()[1].value()
        takeover['wal']['detail']['verification'] = None
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', takeover)
        self.assertIsNone(json.loads(json.dumps(value))['wal']['detail']['verification'])



def complete(intent):
    value = intent.value()
    value['wal']['next'] = len(value['wal']['steps'])
    return codec.build('Ledger', value)


class JournalBindingTest(TransferCase):
    def moved(self, value=None, **changes):
        return self.transfer(value or self.budget(), snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A), **changes)

    def test_verified_landing_needs_a_fresh_proof_of_the_target(self):
        source, intent = self.moved()
        value = intent.value()
        target_ref = value['wal']['detail']['target']
        for label, fresh in (('stale', proof(self.r, target_ref, generation=h('stale'), holds='0' * 64)),
                             ('other state', proof(self.r, self.routes.snapshot, generation=h('tg'), transaction=h('tt')))):
            with self.subTest(proof=label):
                changed = copy.deepcopy(value)
                changed['state'].update(phase='verified', verification=self.r.put(fresh))
                changed['wal']['detail']['verification'] = self.r.put(proof(self.r, value['wal']['detail']['source']))
                changed['wal']['after'] = codec.digest(changed['state'])
                record = codec.build('Ledger', changed)
                with self.assertRaises(codec.Refused):
                    self.publish(source, record)
                with self.assertRaises(codec.Refused):
                    reducer.commit(complete(record).raw, self.r)
        changed = copy.deepcopy(value)
        changed['state'].update(phase='verified', verification=self.r.put(proof(self.r, target_ref, generation=h('tg'), transaction=h('tt'))))
        changed['wal']['detail']['verification'] = self.r.put(proof(self.r, value['wal']['detail']['source']))
        changed['wal']['after'] = codec.digest(changed['state'])
        self.publish(source, codec.build('Ledger', changed))

    def test_transfer_must_write_its_snapshots_through_the_state_effect(self):
        other = self.r.put(snapshot(B))
        receipt = self.r.put(b'{"baselines":{"serving_state_v1":{"producer_floor":5,"reader_floor":4}},'
                             b'"enable":["serving_state_v1"],"version":1}\n')
        for label, effect in (('unrelated', dict(kind='file', target='contracts', before=None, after=receipt)),
                              ('wrong after', dict(kind='file', target='state', before=None, after=other))):
            with self.subTest(effect=label):
                source, intent = self.moved(effect=effect)
                with self.assertRaises(codec.Refused):
                    self.publish(source, intent)
                with self.assertRaises(codec.Refused):
                    reducer.commit(complete(intent).raw, self.r)

    def test_transfer_needs_journal_checks(self):
        source, intent = self.moved(route='recovery')
        for checks in (None, reducer.JournalTransferChecks('recovery', False, True), reducer.JournalTransferChecks('recovery', True, False),
                       reducer.JournalTransferChecks('rollback', True, True)):
            with self.subTest(checks=checks):
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(source, intent, self.r, checks)
        self.publish(source, intent)

    def test_detail_source_is_the_source_proof_state(self):
        held = dict(state('verified', 'activation'), verification=self.r.put(proof(self.r, self.routes.snapshot)))
        held['episode']['attempts'] = 2
        source, intent = self.transfer(held, snapshot(A, 'started', B, A), snapshot(A, 'rolled_back', B, A))
        with self.assertRaises(codec.Refused):
            self.publish(source, intent)
        own = self.routes.snapshot
        source, intent = self.transfer(held, json.loads(self.r.data[own['sha256']]), snapshot(A, 'rolled_back', B, A),
                                       release='automatic')
        self.publish(source, intent)


class CloseOwnerTest(unittest.TestCase):
    def test_steady_only_by_a_steady_close_from_open(self):
        routes = Routes()
        r = routes.r
        kwargs = dict(generation=h('g'), transaction=h('t'), wal_id=h('w'), holds=copy.deepcopy(HELD),
                      observed=dict(marker=None, canonical=None))
        held = ledger(state('held', 'activation'))
        for cause in ('failure', 'steady'):
            with self.subTest(cause=cause):
                with self.assertRaises(codec.Refused):
                    reducer.supersede(held.raw, r, cause=cause, owner='steady', **kwargs)
        reducer.supersede(held.raw, r, cause='failure', owner='activation', **kwargs)
        opened = dict(state('open', 'steady'), verification=r.put(proof(r, routes.snapshot)))
        opened['owner'] = 'activation'
        opened['admission']['scope'] = 'public'
        source = ledger(opened)
        with self.assertRaises(codec.Refused):
            reducer.supersede(source.raw, r, cause='failure', owner='steady', **kwargs)
        reducer.supersede(source.raw, r, cause='steady', owner='steady', **kwargs)


if __name__ == '__main__':
    unittest.main()
