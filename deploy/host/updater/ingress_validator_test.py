import copy
import json
import pickle
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from . import deploy_ingress_rules as rules
from .ingress_closure_test import ledger
from .ingress_enablement_test import CLEAR, checks, target
from .ingress_invariants_test import INIT, rebuilt
from .ingress_reducer_test import ACTIVATE, OBSERVED, Routes
from .ingress_vectors import BOOT, HELD, INVOCATION, STEPS_CLOSE, digest, h, pin, proof, state


def pending_close(value, prior):
    return codec.build('Ledger', dict(version=1, state=value, wal=dict(
        id=h('pending-close'), kind='close', before=h('older'), after=digest(value), prior_release=prior, detail=dict(cause='assertion'),
        steps=copy.deepcopy(STEPS_CLOSE), next=0, retain=dict(roots=[], objects=[], pins=[]))))


def close_over(source, value, **wal):
    entry = dict(id=h('replacing-close'), kind='close', before=source.source_sha256, after=digest(value),
                 prior_release=reducer.committed_release(source), detail=dict(cause='failure'), steps=copy.deepcopy(STEPS_CLOSE),
                 next=0, retain=dict(roots=[], objects=[], pins=[]))
    entry.update(wal)
    return codec.build('Ledger', dict(version=1, state=value, wal=entry))


class SourceRuleTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_nested_close_cannot_undo_stricter_withdrawal(self):
        source = pending_close(state('held', 'unowned'), 'automatic')
        loosened = state()
        loosened.update(generation=h('g2'), transaction=h('t2'))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, close_over(source, loosened), self.r)

    def test_only_a_close_replaces_a_pending_wal(self):
        root = self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=None, after=self.r.put(b'x'))]))
        verified = state('verified')
        verified.update(roots=[root], verification=self.r.put(proof(self.r, self.routes.snapshot)))
        source = ledger(verified, dict(kind='verify', detail=dict(purpose='steady'), steps=[dict(kind='work', root=root, effect=0)]))
        reserved = copy.deepcopy(verified)
        reserved.update(admission=dict(kind='reserved', boot=BOOT, attempt=1, authority=dict(kind='automatic'),
                                       controller=dict(pid=100, start_ticks='500'), scope='all-clear'))
        reserved['episode']['attempts'] = 1
        intent = codec.build('Ledger', dict(version=1, state=reserved, wal=dict(
            id=h('reserve'), kind='reserve', before=source.source_sha256, after=digest(reserved), prior_release='automatic',
            detail=dict(authority=dict(kind='automatic')), steps=[], next=0, retain=dict(roots=[], objects=[], pins=[]))))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, intent, self.r)
        same_id = close_over(source, dict(state(), generation=h('g3'), transaction=h('t3'), roots=[root]), id=source.value()['wal']['id'])
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, same_id, self.r)

    def test_supersession_keeps_inverse_and_retained_proofs(self):
        _, source = self.routes.activate()
        value = dict(state(), generation=h('g4'), transaction=h('t4'), roots=[mode.FORWARD], owner='contract-refusal', release='operator')
        with self.assertRaises(codec.Invalid):
            close_over(source, value)
        value['roots'] = sorted([mode.FORWARD, mode.INVERSE])
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, close_over(source, value), self.r)

    def test_manual_blocker_needs_phase_one_and_keeps_episode(self):
        blocked = state('blocked', 'unowned')
        blocked['episode'].update(attempts=3, known=False)
        source = ledger(blocked)
        self.r.add_pins(HELD['marker'], HELD['canonical'])
        held = state('held', 'unowned')
        held.update(generation=h('g5'), transaction=h('t5'), episode=dict(id=h('reset'), attempts=0, known=True))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, close_over(source, held), self.r, reducer.PhaseOneChecks(True, True))
        held['episode'] = copy.deepcopy(blocked['episode'])
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, close_over(source, held), self.r)
        reducer.validate_publish(source, close_over(source, held), self.r, reducer.PhaseOneChecks(True, True))

    def test_published_intent_starts_at_first_step(self):
        source, intent = self.routes.activate()
        advanced = codec.build('Ledger', rebuilt(intent, lambda v: v['wal'].update(next=1)))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, advanced, self.r, ACTIVATE)


class IntentRuleTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_enablement_is_held_only_with_held_canonical_bytes(self):
        bad = target()
        bad.update(phase='blocked', blocked='manual')
        with self.assertRaises(codec.Invalid):
            reducer.enablement_close(bad, self.r, wal_id=h('e'), observed=CLEAR, checks=checks())
        bad = target()
        bad['holds']['canonical'] = pin('odd-canonical', 11, data=b'operator note\n')
        self.r.add_pins(bad['holds']['canonical'])
        with self.assertRaises(codec.Invalid):
            reducer.enablement_close(bad, self.r, wal_id=h('e'), observed=CLEAR, checks=checks())

    def test_initial_close_goes_through_the_validator(self):
        value = state('held', 'unowned')
        value['roots'] = [h('missing')]
        with self.assertRaises(codec.Invalid):
            reducer.initial_close(value, self.r, wal_id=h('init'), cause='assertion', observed=CLEAR, checks=INIT)

    def test_stale_proof_refused_for_verify_at_publish_and_commit(self):
        source = ledger(state())
        verified = state('verified')
        verified['verification'] = self.r.put(proof(self.r, self.routes.snapshot, generation=h('stale')))
        intent = codec.build('Ledger', dict(version=1, state=verified, wal=dict(
            id=h('verify'), kind='verify', before=source.source_sha256, after=digest(verified), prior_release='automatic',
            detail=dict(purpose='steady'), steps=[], next=0, retain=dict(roots=[], objects=[], pins=[]))))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, intent, self.r)
        with self.assertRaises(codec.Refused):
            reducer.commit(intent.raw, self.r)

    def test_step_execution_and_commit_rerun_intent_rules(self):
        _, intent = self.routes.activate()
        stale = json.loads(self.r.data[intent.value()['state']['verification']['sha256']])
        stale['generation'] = h('stale')
        ref = self.r.put(stale)
        stale_intent = codec.build('Ledger', rebuilt(intent, lambda v: v['state'].update(verification=ref)))
        with self.assertRaises(codec.Refused):
            reducer.authorized_step(stale_intent, self.r)
        with self.assertRaises(codec.Refused):
            reducer.advance(stale_intent.raw, self.r)
        bogus = json.loads(self.r.data[intent.value()['state']['verification']['sha256']])
        bogus['holds'] = '0' * 64
        bogus_ref = self.r.put(bogus)
        cases = [rebuilt(intent, lambda v: (v['state'].update(verification=bogus_ref), v['wal'].update(next=1))),
                 rebuilt(intent, lambda v: (v['state'].update(owner='bootstrap', release='operator'),
                                            v['wal'].update(prior_release='operator', next=1)))]
        _, takeover = self.routes.takeover()
        cases.append(rebuilt(takeover, lambda v: (v['state'].update(owner='steady', release='operator'),
                                                  v['wal'].update(prior_release='operator', next=2))))
        for value in cases:
            with self.subTest(owner=value['state']['owner']):
                with self.assertRaises(codec.Invalid):
                    reducer.commit(codec.build('Ledger', value).raw, self.r)


class BoundaryTest(unittest.TestCase):
    def test_enablement_close_refuses_bad_checks(self):
        routes = Routes()
        from .ingress_enablement_test import projection
        for bad in (checks(claim=projection()), None):
            with self.subTest(bad=type(bad).__name__):
                with self.assertRaises(codec.Refused):
                    reducer.enablement_close(target(), routes.r, wal_id=h('e'), observed=CLEAR, checks=bad)

    def test_validate_wraps_errors_and_stability_invocation(self):
        value = state('open', 'steady')
        value.update(admission=None, verification=dict(sha256=h('v'), bytes=1),
                     stability=dict(kind='observed', boot=BOOT, invocation=INVOCATION, first_ms='0'))
        with self.assertRaises(codec.Invalid):
            codec.validate('State', value)
        with self.assertRaises(codec.Invalid):
            codec.validate('NotARecord', {})
        with self.assertRaises(codec.Invalid):
            codec.validate('Stability', dict(kind='observed', boot=BOOT, invocation='0' * 32, first_ms='0'))

    def test_published_intent_is_token_guarded(self):
        routes = Routes()
        published = reducer.supersede(ledger(state()).raw, routes.r, generation=h('g'), transaction=h('t'), wal_id=h('w'),
                                      cause='failure', owner='steady', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED))
        self.assertIs(type(published), rules.PublishedIntent)
        with self.assertRaises(TypeError):
            rules.PublishedIntent(object(), published.ledger, ())
        with self.assertRaises(AttributeError):
            published.ledger = None
        with self.assertRaises(AttributeError):
            del published.stage


class IssuedTest(unittest.TestCase):
    def setUp(self):
        routes = Routes()
        self.r = routes.r
        self.published = reducer.supersede(ledger(state()).raw, self.r, generation=h('g'), transaction=h('t'), wal_id=h('w'),
                                           cause='failure', owner='steady', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED))
        self.first = reducer.advance(self.published.ledger.raw, self.r)
        self.second = reducer.advance(self.first.raw, self.r)
        self.committed = reducer.commit(self.second.raw, self.r)

    def real(self):
        return (self.published, self.first, self.second, self.committed)

    def test_reducer_outputs_are_issued(self):
        self.assertEqual([type(item) for item in self.real()],
                         [rules.PublishedIntent, rules.Checkpoint, rules.Checkpoint, rules.Committed])
        for item in self.real():
            with self.subTest(kind=type(item).__name__):
                self.assertTrue(rules.issued(item))
                self.assertTrue(reducer.issued(item))
                self.assertIs(type(item.ledger), codec.Record)
        self.assertEqual(self.first.before, self.published.ledger.raw)
        self.assertEqual(self.committed.before, self.second.raw)
        for item in self.real()[1:]:
            self.assertEqual(item.raw, item.ledger.raw)
            self.assertEqual(item.value(), item.ledger.value())
        self.assertEqual(self.first.value()['wal']['next'], 1)
        self.assertIsNone(self.committed.value()['wal'])

    def test_forged_and_foreign_objects_are_not_issued(self):
        for item in self.real():
            forged = object.__new__(type(item))
            for name in type(item).__slots__:
                if name != '__weakref__':
                    object.__setattr__(forged, name, getattr(item, name))
            with self.subTest(kind=type(item).__name__):
                self.assertFalse(rules.issued(forged))
        for other in (None, b'', self.second.ledger, self.second.raw, object()):
            self.assertFalse(rules.issued(other))

    def test_direct_construction_is_refused(self):
        for kind in (rules.PublishedIntent, rules.Checkpoint, rules.Committed):
            with self.subTest(kind=kind.__name__):
                with self.assertRaises(TypeError):
                    kind(object(), self.second.ledger, b'')

    def test_issued_objects_are_immutable_and_cannot_be_copied_or_pickled(self):
        for item in self.real():
            with self.subTest(kind=type(item).__name__):
                for duplicate in (copy.copy, copy.deepcopy, pickle.dumps, lambda value: pickle.dumps(value, 0)):
                    with self.assertRaises(TypeError):
                        duplicate(item)
                with self.assertRaises(AttributeError):
                    item.ledger = None
                with self.assertRaises(AttributeError):
                    del item.ledger
                self.assertTrue(rules.issued(item))


if __name__ == '__main__':
    unittest.main()
