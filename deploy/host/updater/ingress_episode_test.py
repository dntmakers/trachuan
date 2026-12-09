import copy
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_exits as exits
from . import deploy_ingress_order as order
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import World, ledger
from .ingress_reducer_test import OBSERVED
from .ingress_validator_test import close_over
from .ingress_vectors import BOOT, HELD, INVOCATION, RESERVED, digest, fixtures, h, proof, state


PHASE_ONE = reducer.PhaseOneChecks(root_request=True, locks_held=True)
LOCAL = reducer.EvidenceExitChecks(root_request=True, locks_held=True, local_files_valid=True)
STABLE = dict(kind='stable', boot=BOOT, invocation=INVOCATION, first_ms='0', last_ms='300000')


def wal_over(source, value, kind, detail, **extra):
    entry = dict(id=h('w-' + kind), kind=kind, before=source.source_sha256, after=digest(value),
                 prior_release=reducer.committed_release(source), detail=detail, steps=[], next=0,
                 retain=dict(roots=[], objects=[], pins=[]))
    entry.update(extra)
    return codec.build('Ledger', dict(version=1, state=value, wal=entry))


def retry_checks(source, fresh=True):
    return reducer.RetryChecks(expect_generation=source.value()['state']['generation'], fresh_checks=fresh)


class EpisodeTableTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver

    def test_one_table_covers_every_fixture_wal(self):
        expected = {'close': 'close', 'verify': 'kept', 'reserve': 'plus-one', 'clear': 'kept', 'launch': 'kept', 'bind': 'kept',
                    'admit': 'kept', 'transfer': 'journal', 'health': 'kept', 'retry': 'new', 'discharge': 'kept'}
        for vector in fixtures():
            if vector['type'] != 'WAL':
                continue
            wal = vector['value']
            want = 'initial' if wal['before'] is None else ('new-unknown' if wal['kind'] == 'repair' and wal['detail']['action'] == 'quarantine'
                                                           else 'kept' if wal['kind'] == 'repair'
                                                           else 'close' if wal['kind'] == 'clear' and wal['detail']['kind'] == 'manual'
                                                           else 'kept' if wal['kind'] == 'transfer' and wal['detail']['route'] in ('takeover', 'activate')
                                                           else expected[wal['kind']])
            with self.subTest(name=vector['name']):
                self.assertEqual(order.episode_effect(wal), want)

    def test_close_keeps_episode_unless_predecessor_was_stable(self):
        source = ledger(state())
        changed = dict(state(), generation=h('g'), transaction=h('t'), episode=dict(id=h('e'), attempts=0, known=True))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, close_over(source, changed), self.r)
        stable = state('open')
        stable.update(stability=STABLE, verification=self.r.put(proof(self.r, self.world.snapshot)))
        source = ledger(stable)
        kept = dict(state(), generation=h('g2'), transaction=h('t2'), episode=copy.deepcopy(stable['episode']))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, close_over(source, kept), self.r)
        kwargs = dict(generation=h('g3'), transaction=h('t3'), wal_id=h('w3'), cause='failure', owner='steady', holds=copy.deepcopy(HELD),
                      observed=copy.deepcopy(OBSERVED))
        with self.assertRaises(codec.Refused):
            reducer.supersede(source.raw, self.r, **kwargs)
        episode = reducer.supersede(source.raw, self.r, episode_id=h('next-episode'), **kwargs).ledger.value()['state']['episode']
        self.assertEqual(episode, dict(id=h('next-episode'), attempts=0, known=True))

    def test_reserve_adds_one_and_verify_keeps(self):
        snapshot = self.world.snapshot
        verified = state('verified')
        verified['verification'] = self.r.put(proof(self.r, snapshot))
        source = ledger(verified)
        for attempts, expected in ((1, None), (2, codec.Refused)):
            target = copy.deepcopy(verified)
            target.update(admission=dict(RESERVED, attempt=attempts))
            target['episode']['attempts'] = attempts
            intent = wal_over(source, target, 'reserve', dict(authority=dict(kind='automatic')))
            with self.subTest(attempts=attempts):
                if expected:
                    with self.assertRaises(expected):
                        reducer.validate_publish(source, intent, self.r)
                else:
                    reducer.validate_publish(source, intent, self.r)
        target = copy.deepcopy(verified)
        target['episode']['attempts'] = 1
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, wal_over(source, target, 'verify', dict(purpose='steady')), self.r)

    def test_reserve_needs_operator_release_and_automatic_authority_needs_automatic(self):
        resume = dict(kind='resume', verification=h('verification'))
        cases = (('steady', 'automatic', dict(kind='automatic'), True), ('steady', 'automatic', resume, True),
                 ('steady', 'operator', dict(kind='automatic'), False), ('steady', 'operator', resume, True),
                 ('bootstrap', 'operator', resume, True), ('unowned', 'forbidden', resume, False))
        for owner, release, authority, accepted in cases:
            with self.subTest(owner=owner, release=release, authority=authority['kind']):
                verified = dict(state('verified', owner), release=release)
                verified['verification'] = self.r.put(proof(self.r, self.world.snapshot))
                source = ledger(verified)
                target = copy.deepcopy(verified)
                scope = 'all-clear' if authority['kind'] == 'resume' else 'all-clear' if owner == 'steady' else 'public'
                target.update(admission=dict(RESERVED, attempt=1, authority=authority, scope=scope))
                target['episode']['attempts'] = 1
                if accepted:
                    reducer.validate_publish(source, wal_over(source, target, 'reserve', dict(authority=authority)), self.r)
                else:
                    with self.assertRaises(codec.Invalid):
                        reducer.validate_publish(source, wal_over(source, target, 'reserve', dict(authority=authority)), self.r)

    def test_retry_is_a_new_episode_with_checks(self):
        spent = state()
        spent['episode']['attempts'] = 3
        source = ledger(spent)
        fresh = dict(spent, episode=dict(id=h('retry-episode'), attempts=0, known=True))
        reducer.validate_publish(source, wal_over(source, fresh, 'retry', {}), self.r, retry_checks(source))
        for value, supplied in ((spent, retry_checks(source)), (fresh, None), (fresh, retry_checks(source, False)),
                                (fresh, reducer.RetryChecks(expect_generation=h('stale'), fresh_checks=True)),
                                (dict(fresh, episode=dict(spent['episode'], attempts=0)), retry_checks(source))):
            with self.subTest(value=value['episode'], checks=supplied):
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(source, wal_over(source, value, 'retry', {}), self.r, supplied)


class BlockerExitTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver

    def blocked(self, reason, owner='steady', roots=()):
        value = state('held', owner)
        value.update(phase='blocked', blocked=reason, roots=sorted(roots))
        if reason in ('budget', 'quarantine'):
            value['episode'].update(attempts=3)
        return ledger(value)

    def phase_one(self, source, checks=PHASE_ONE):
        return reducer.phase_one_close(source.raw, self.r, generation=h('p1'), transaction=h('p1t'), wal_id=h('p1w'),
                                       holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED), checks=checks)

    def test_table_names_one_exit_per_blocker(self):
        self.assertEqual({key[0] for key in exits.BLOCKER_EXITS}, {'manual', 'budget', 'quarantine', 'evidence', 'capacity'})

    def test_phase_one_exits(self):
        for source in (self.blocked('manual', 'unowned'), self.blocked('budget', 'unowned'), self.blocked('quarantine', 'unowned')):
            with self.subTest(blocked=source.value()['state']['blocked']):
                self.phase_one(source)
        with self.assertRaises(codec.Refused):
            self.phase_one(self.blocked('quarantine', 'unowned', [self.world.quarantine]))
        with self.assertRaises(codec.Refused):
            self.phase_one(self.blocked('budget'))

    def test_evidence_and_capacity_need_empty_roots_and_valid_local_files(self):
        for reason in ('evidence', 'capacity'):
            with self.subTest(reason=reason):
                self.phase_one(self.blocked(reason, 'unowned'), LOCAL)
                with self.assertRaises(codec.Refused):
                    self.phase_one(self.blocked(reason, 'unowned'), PHASE_ONE)
                with self.assertRaises(codec.Refused):
                    self.phase_one(self.blocked(reason, 'unowned'), reducer.EvidenceExitChecks(True, True, False))
                with self.assertRaises(codec.Refused):
                    self.phase_one(self.blocked(reason, 'unowned', [self.world.roots[1]]), LOCAL)

    def test_budget_exits_only_by_retry_on_an_owned_ledger(self):
        source = self.blocked('budget')
        target = dict(state(), episode=dict(id=h('retry'), attempts=0, known=True))
        reducer.validate_publish(source, wal_over(source, target, 'retry', {}), self.r, retry_checks(source))
        unowned = self.blocked('budget', 'unowned')
        target = dict(state('held', 'unowned'), episode=dict(id=h('retry'), attempts=0, known=True))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(unowned, wal_over(unowned, target, 'retry', {}), self.r, retry_checks(unowned))

    def test_unnamed_exits_are_refused(self):
        source = self.blocked('manual', 'unowned')
        target = dict(state('held', 'unowned'), episode=dict(id=h('retry'), attempts=0, known=True))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, wal_over(source, target, 'retry', {}), self.r, retry_checks(source))
        evidence = self.blocked('evidence', 'unowned')
        moved = dict(state('held', 'unowned'), phase='blocked', blocked='capacity', generation=h('g'), transaction=h('t'))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(evidence, close_over(evidence, moved), self.r, PHASE_ONE)


if __name__ == '__main__':
    unittest.main()
