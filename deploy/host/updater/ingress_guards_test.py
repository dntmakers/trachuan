import copy
import hashlib
import json
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_enablement_test import CLAIM, CLEAR
from .ingress_episode_test import retry_checks, wal_over
from .ingress_invariants_test import INIT, rebuilt
from .ingress_reducer_test import OBSERVED, Routes
from .ingress_sources_test import RAW, REPAIR, quarantine_intent
from .ingress_vectors import ADMITTED, BOOT, CLEARED, HELD, INVOCATION, RESERVED, PIN_C, PIN_C2, PIN_M, PIN_M2, PIN_X, digest, fixture, h, pin, proof, state


PHASE_ONE = reducer.PhaseOneChecks(root_request=True, locks_held=True)
STABLE = dict(kind='stable', boot=BOOT, invocation=INVOCATION, first_ms='0', last_ms='300000')
BOUND = fixture('ledger-wal-bind')['state']['admission']
OBSERVATION = dict(kind='observed', boot=BOOT, invocation=INVOCATION, first_ms='0')


def blocked(reason, owner, attempts=3, known=False):
    value = dict(state('held', owner), phase='blocked', blocked=reason)
    value['episode'] = dict(id='c' * 64, attempts=attempts, known=known)
    return value


def renewed(value):
    return dict(value, episode=dict(id=h('renewed'), attempts=0, known=True))


def failing_activate(routes):
    _, intent = routes.activate()
    stale = json.loads(routes.r.data[intent.value()['state']['verification']['sha256']])
    stale['generation'] = h('stale')
    ref = routes.r.put(stale)
    return codec.build('Ledger', rebuilt(intent, lambda v: (v['state'].update(verification=ref), v['wal'].update(next=1))))


def classify(raw, resolver, holds=None):
    return reducer.classify_failure(raw, resolver, generation=h('f'), transaction=h('ft'), wal_id=h('fw'),
                                    holds=copy.deepcopy(holds or HELD), observed=copy.deepcopy(OBSERVED))


class RetryGuardTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def refused(self, source_value, target_value):
        source = ledger(source_value)
        with self.assertRaises(codec.Invalid):
            reducer.validate_publish(source, wal_over(source, target_value, 'retry', {}), self.r, retry_checks(source))

    def test_retry_never_resets_inside_another_blocker_or_unowned(self):
        for reason in ('quarantine', 'manual', 'evidence', 'capacity'):
            for owner in ('unowned', 'steady'):
                with self.subTest(reason=reason, owner=owner):
                    self.refused(blocked(reason, owner), renewed(blocked(reason, owner)))
        self.refused(blocked('budget', 'unowned'), renewed(blocked('budget', 'unowned')))
        self.refused(blocked('budget', 'unowned'), renewed(state('held', 'unowned')))
        unknown = dict(state('held', 'unowned'), episode=dict(id='c' * 64, attempts=3, known=False))
        self.refused(unknown, renewed(state('held', 'unowned')))

    def test_retry_never_lands_verified_on_a_stale_proof(self):
        spent = state()
        spent['episode']['attempts'] = 3
        stale = dict(state('verified'), verification=self.r.put(proof(self.r, self.routes.snapshot, generation=h('stale'))))
        self.refused(spent, renewed(stale))
        stale['episode']['attempts'] = 3
        self.refused(stale, renewed(stale))
        fresh = dict(state('verified'), verification=self.r.put(proof(self.r, self.routes.snapshot)))
        fresh['episode']['attempts'] = 3
        source = ledger(fresh)
        reducer.validate_publish(source, wal_over(source, renewed(fresh), 'retry', {}), self.r, retry_checks(source))

    def test_retry_resets_only_a_spent_owned_budget(self):
        for source_value, target_value in ((blocked('budget', 'steady', known=True), renewed(state())),
                                           (dict(state(), episode=dict(id='c' * 64, attempts=3, known=False)), renewed(state()))):
            source = ledger(source_value)
            reducer.validate_publish(source, wal_over(source, target_value, 'retry', {}), self.r, retry_checks(source))
        partial = state()
        partial['episode']['attempts'] = 2
        self.refused(partial, renewed(state()))


class CommitFailureGuardTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def manual(self, raw, owner, release=None):
        return reducer.supersede(raw, self.r, generation=h('m'), transaction=h('mt'), wal_id=h('mw'), cause='assertion', owner=owner,
                                 holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED), release=release, blocked='manual')

    def test_manual_close_needs_a_failing_pending_source_and_unowned_target(self):
        committed = ledger(state()).raw
        for owner, release in (('steady', 'automatic'), ('unowned', 'forbidden')):
            with self.subTest(owner=owner):
                with self.assertRaises(codec.Refused):
                    self.manual(committed, owner, release)
        _, passing = self.routes.activate()
        with self.assertRaises(codec.Refused):
            self.manual(passing.raw, 'unowned', 'forbidden')
        failing = failing_activate(self.routes)
        with self.assertRaises(codec.Refused):
            self.manual(failing.raw, 'steady')
        state_value = self.manual(failing.raw, 'unowned', 'forbidden').ledger.value()['state']
        self.assertEqual((state_value['owner'], state_value['blocked']), ('unowned', 'manual'))

    def test_classify_failure_refuses_committed_and_keeps_exact_bytes(self):
        with self.assertRaises(codec.Refused):
            classify(ledger(state()).raw, self.r)
        failing = failing_activate(self.routes)
        loose = json.dumps(json.loads(failing.raw), indent=1).encode()
        outcome = classify(loose, self.r)
        self.assertEqual(outcome.ledger.value()['wal']['before'], hashlib.sha256(loose).hexdigest())

    def test_classify_failure_fences_when_the_successor_exceeds_bounds(self):
        extra = [pin('extra-%d' % index, 40 + index) for index in range(6)]
        self.r.add_pins(PIN_M2, PIN_C2, *extra)
        value = dict(state('verified'), verification=self.r.put(proof(self.r, self.routes.snapshot, generation=h('stale'))))
        pending = ledger(value, dict(kind='verify', detail=dict(purpose='steady'), steps=[],
                                     retain=dict(roots=[], objects=[], pins=sorted(extra, key=lambda item: item['id']))))
        with self.assertRaises(codec.Refused):
            reducer.commit(pending.raw, self.r)
        outcome = classify(pending.raw, self.r, dict(kind='held', marker=PIN_M2, canonical=PIN_C2))
        self.assertIs(type(outcome), reducer.Fence)


class FirstInitializationGuardTest(unittest.TestCase):
    def setUp(self):
        self.r = Routes().r

    def initial(self, value, supplied):
        return reducer.initial_close(value, self.r, wal_id=h('i'), cause='assertion', observed=CLEAR, checks=supplied)

    def test_first_initialization_enters_only_guarded_evidence(self):
        for reason in ('budget', 'quarantine', 'manual', 'capacity'):
            for attempts, known in ((0, True), (3, False)):
                with self.subTest(reason=reason, attempts=attempts):
                    with self.assertRaises(codec.Refused):
                        self.initial(blocked(reason, 'unowned', attempts, known), INIT)
        evidence = blocked('evidence', 'unowned', 0, True)
        for supplied in (INIT, (INIT, reducer.EvidenceEntryChecks(False)), reducer.EvidenceEntryChecks(True)):
            with self.subTest(checks=supplied):
                with self.assertRaises(codec.Refused):
                    self.initial(evidence, supplied)
        published = self.initial(evidence, (INIT, reducer.EvidenceEntryChecks(True)))
        self.assertEqual(published.ledger.value()['state']['blocked'], 'evidence')


class CorruptSourceGuardTest(unittest.TestCase):
    def test_quarantine_inventory_binds_the_raw_corrupt_bytes(self):
        routes = Routes()
        world = routes.world
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(reducer.CorruptSource(RAW), quarantine_intent(world, before=hashlib.sha256(RAW).hexdigest(), raw=b''),
                                     routes.r, REPAIR)
        reducer.validate_publish(reducer.CorruptSource(RAW), quarantine_intent(world), routes.r, REPAIR)
        reducer.validate_publish(reducer.CorruptSource(b'x'), quarantine_intent(world, raw=b'x'), routes.r, REPAIR)


class StabilityGuardTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def open_value(self, stability, attempts=1):
        value = state('open')
        value['episode']['attempts'] = attempts
        value['admission']['attempt'] = attempts
        value.update(stability=stability, verification=self.r.put(proof(self.r, self.routes.snapshot)))
        return value

    def health(self, source_value, target_value):
        source = ledger(source_value)
        return reducer.validate_publish(source, wal_over(source, target_value, 'health', {}), self.r)

    def test_close_from_pending_never_reads_its_uncommitted_stability(self):
        pending = ledger(self.open_value(STABLE, 3), dict(kind='health', detail={}, steps=[], prior_release='automatic'))
        kwargs = dict(generation=h('g'), transaction=h('t'), wal_id=h('w'), cause='failure', owner='steady', holds=copy.deepcopy(HELD),
                      observed=copy.deepcopy(OBSERVED))
        with self.assertRaises(codec.Refused):
            reducer.supersede(pending.raw, self.r, episode_id=h('free'), **kwargs)
        kept = reducer.supersede(pending.raw, self.r, **kwargs).ledger.value()['state']['episode']
        self.assertEqual((kept['id'], kept['attempts']), ('c' * 64, 3))

    def test_health_moves_stability_forward_only(self):
        for before, after in ((STABLE, None), (STABLE, OBSERVATION), (OBSERVATION, None), (None, None),
                              (OBSERVATION, dict(OBSERVATION, first_ms='5')), (STABLE, dict(STABLE, last_ms='400000'))):
            with self.subTest(before=before, after=after):
                with self.assertRaises(codec.Refused):
                    self.health(self.open_value(before), self.open_value(after))
        self.health(self.open_value(None), self.open_value(OBSERVATION))
        self.health(self.open_value(OBSERVATION), self.open_value(STABLE))


class PendingExitGuardTest(unittest.TestCase):
    def test_phase_one_never_exits_a_blocker_from_a_pending_wal(self):
        routes = Routes()
        routes.r.add_pins(PIN_X)
        pending = codec.build('Ledger', fixture('ledger-wal-clear-manual'))
        with self.assertRaises(codec.Refused):
            reducer.phase_one_close(pending.raw, routes.r, generation=h('p1'), transaction=h('p1t'), wal_id=h('p1w'),
                                    holds=copy.deepcopy(HELD), observed=copy.deepcopy(CLEAR), checks=PHASE_ONE)


class BoundaryGuardTest(unittest.TestCase):
    def test_enable_claim_pins_are_distinct_held_witnesses(self):
        for claim in (dict(CLAIM, canonical=pin('odd', 11, data=b'not-held\n')), dict(CLAIM, canonical=dict(PIN_C, id=PIN_M['id'])),
                      dict(CLAIM, canonical=PIN_M)):
            with self.subTest(claim=claim['canonical']['id'][:8]):
                with self.assertRaises(codec.Invalid):
                    codec.build('EnableClaim', claim)
        self.assertEqual(codec.build('EnableClaim', CLAIM).value()['canonical'], PIN_C)

    def test_advance_refuses_noncanonical_disk_bytes(self):
        routes = Routes()
        published = reducer.supersede(ledger(state()).raw, routes.r, generation=h('g'), transaction=h('t'), wal_id=h('w'),
                                      cause='failure', owner='steady', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED))
        loose = json.dumps(json.loads(published.ledger.raw), indent=1).encode()
        with self.assertRaises(codec.Refused):
            reducer.advance(loose, routes.r)
        checkpoint = reducer.advance(published.ledger.raw, routes.r)
        self.assertEqual(reducer.check_checkpoint(checkpoint.before, checkpoint.raw).raw, checkpoint.raw)



def complete(intent):
    value = intent.value()
    value['wal']['next'] = len(value['wal']['steps'])
    return codec.build('Ledger', value)


class BoundFieldGuardTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r
        self.r.add_pins(PIN_X, PIN_M2, PIN_C2)
        self.proof = self.r.put(proof(self.r, self.routes.snapshot))
        self.resume = dict(kind='resume', verification=h('verification'))

    def refused_everywhere(self, source_value, target_value, kind, detail, steps=()):
        source = ledger(source_value)
        intent = wal_over(source, target_value, kind, detail, steps=list(steps))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, intent, self.r)
        with self.assertRaises(codec.Refused):
            reducer.commit(complete(intent).raw, self.r)

    def reserved(self, phase, **admission):
        value = dict(state(phase), verification=self.proof, admission=dict(RESERVED, **admission))
        value['episode']['attempts'] = 1
        if phase == 'opening':
            value['holds'] = copy.deepcopy(CLEARED)
        return value

    def test_owned_clear_keeps_the_held_pins(self):
        swapped = dict(self.reserved('verified'), phase='open-pending', holds=dict(kind='cleared', marker=PIN_M2, canonical=PIN_C2,
                                                                                    clearing=PIN_X))
        steps = [dict(kind='link-hold', target='marker', before=PIN_M2, after=PIN_X), dict(kind='unlink-hold', target='canonical',
                 before=PIN_C2), dict(kind='unlink-hold', target='marker', before=PIN_X)]
        self.refused_everywhere(self.reserved('verified'), swapped, 'clear', dict(kind='owned'), steps)
        kept = dict(swapped, holds=dict(CLEARED))
        steps = [dict(steps[0], before=PIN_M), dict(steps[1], before=PIN_C), steps[2]]
        source = ledger(self.reserved('verified'))
        reducer.validate_publish(source, wal_over(source, kept, 'clear', dict(kind='owned'), steps=steps), self.r)

    def test_bind_carries_the_reservation(self):
        source = self.reserved('opening', authority=self.resume)
        hijacked = dict(source, admission=dict(BOUND, boot='9' * 32, controller=dict(pid=999, start_ticks='9'), scope='public',
                                               authority=dict(kind='automatic')))
        self.refused_everywhere(source, hijacked, 'bind', {})
        for field, value in (('controller', dict(pid=999, start_ticks='9')), ('authority', dict(kind='automatic'))):
            with self.subTest(field=field):
                changed = dict(source, admission=dict(dict(BOUND, authority=self.resume), **{field: value}))
                record = ledger(source)
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(record, wal_over(record, changed, 'bind', {}), self.r)
        record = ledger(source)
        reducer.validate_publish(record, wal_over(record, dict(source, admission=dict(BOUND, authority=self.resume)), 'bind', {}), self.r)

    def test_admit_carries_the_binding(self):
        source = dict(self.reserved('opening'), admission=dict(BOUND, authority=self.resume))
        hijacked = dict(source, phase='open', admission=dict(ADMITTED, boot='9' * 32, invocation='9' * 32, scope='public',
                                                             authority=dict(kind='automatic')))
        self.refused_everywhere(source, hijacked, 'admit', {})
        record = ledger(source)
        moved = dict(source, phase='open', admission=dict(ADMITTED, authority=self.resume, invocation='8' * 32))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(record, wal_over(record, moved, 'admit', {}), self.r)
        reducer.validate_publish(record, wal_over(record, dict(moved, admission=dict(ADMITTED, authority=self.resume)), 'admit', {}),
                                 self.r)

    def test_journal_held_never_carries_a_stale_proof(self):
        snap = self.routes.snapshot
        root = self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=snap, after=snap)]))
        stale = self.r.put(proof(self.r, self.routes.snapshot, generation=h('stale')))
        target = dict(state(), generation=h('jg'), transaction=h('jt'), roots=[root], verification=stale)
        detail = dict(route='recovery', source=self.routes.snapshot, target=self.routes.snapshot, verification=self.proof)
        steps = [dict(kind='work', root=root, effect=0)] + [dict(kind='link-hold', target=name, before=None, after=HELD[name])
                                                            for name in ('marker', 'canonical')]
        source = ledger(state())
        with self.assertRaises(codec.Invalid):
            wal_over(source, target, 'transfer', detail, steps=steps)
        reducer.validate_publish(source, wal_over(source, dict(target, verification=None, release='operator'), 'transfer', detail,
                                                  steps=steps), self.r, reducer.JournalTransferChecks('recovery', True, True))

    def test_quarantine_repair_target_is_blocked_at_the_codec(self):
        world = self.routes.world
        held = quarantine_intent(world).value()
        held['state'].update(phase='held', blocked=None, holds=copy.deepcopy(HELD))
        held['wal']['after'] = digest(held['state'])
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', held)

    def test_reserve_binds_the_proof_boot(self):
        source = dict(state('verified'), verification=self.proof)
        target = self.reserved('verified', boot='9' * 32)
        self.refused_everywhere(source, target, 'reserve', dict(authority=dict(kind='automatic')))
        for scope in ('public',):
            with self.subTest(scope=scope):
                self.refused_everywhere(source, self.reserved('verified', scope=scope), 'reserve', dict(authority=dict(kind='automatic')))

    def test_manual_clear_adds_no_roots(self):
        root = self.routes.world.roots[1]
        source = ledger(state())
        target = dict(state('blocked', 'unowned'), generation=h('mg'), transaction=h('mt'), roots=[root])
        steps = fixture('ledger-wal-clear-manual')['wal']['steps']
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, wal_over(source, target, 'clear', dict(kind='manual'), steps=steps), self.r)
        reducer.validate_publish(source, wal_over(source, dict(target, roots=[]), 'clear', dict(kind='manual'), steps=steps), self.r)

if __name__ == '__main__':
    unittest.main()
