import copy
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import World, ledger
from .ingress_episode_test import STABLE
from .ingress_reducer_test import OBSERVED, Routes, TAKEOVER
from .ingress_validator_test import close_over
from .ingress_vectors import BOOT, HELD, INVOCATION, PIN_X, digest, fixture, h, proof, state


EVIDENCE = reducer.EvidenceEntryChecks(local_deterministic_cause=True)


class BlockerEntryTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver

    def close(self, source, blocked, checks=None):
        return reducer.supersede(source.raw, self.r, generation=h('g-' + blocked), transaction=h('t-' + blocked), wal_id=h('w'),
                                 cause='failure', owner='steady', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED),
                                 blocked=blocked, checks=checks)

    def test_close_may_set_budget_evidence_or_capacity_with_held_holds(self):
        spent = state()
        spent['episode']['attempts'] = 3
        value = self.close(ledger(spent), 'budget').ledger.value()['state']
        self.assertEqual((value['phase'], value['blocked'], value['holds']['kind']), ('blocked', 'budget', 'held'))
        self.close(ledger(state()), 'capacity')
        self.close(ledger(state()), 'evidence', EVIDENCE)

    def test_entry_guards(self):
        with self.assertRaises(codec.Refused):
            self.close(ledger(state()), 'evidence')
        with self.assertRaises(codec.Refused):
            self.close(ledger(state()), 'evidence', reducer.EvidenceEntryChecks(local_deterministic_cause=False))
        for reason in ('quarantine', 'manual'):
            with self.subTest(reason=reason):
                with self.assertRaises(codec.Refused):
                    self.close(ledger(state()), reason)

    def test_a_budget_close_spends_the_source_episode(self):
        for attempts in (0, 2, 3):
            source = state()
            source['episode']['attempts'] = attempts
            with self.subTest(attempts=attempts):
                value = self.close(ledger(source), 'budget').ledger.value()['state']
                self.assertEqual(value['episode'], dict(source['episode'], attempts=3))

    def test_a_hand_built_budget_close_must_spend_the_episode_exactly(self):
        source = ledger(state())
        for episode, refused in ((dict(state()['episode'], attempts=3), False), (state()['episode'], True),
                                 (dict(state()['episode'], attempts=2), True), (dict(id=h('other'), attempts=3, known=True), True)):
            closed = dict(state(), phase='blocked', blocked='budget', generation=h('bg'), transaction=h('bt'), episode=episode)
            with self.subTest(episode=episode):
                if refused:
                    with self.assertRaises(codec.Refused):
                        reducer.validate_publish(source, close_over(source, closed), self.r)
                else:
                    reducer.validate_publish(source, close_over(source, closed), self.r)
        spent = dict(state(), phase='blocked', blocked='budget')
        spent['episode']['attempts'] = 3
        spent = ledger(spent)
        kept = dict(spent.value()['state'], generation=h('kg'), transaction=h('kt'))
        reducer.validate_publish(spent, close_over(spent, kept), self.r)

    def test_a_hold_assertion_never_clears_a_blocker(self):
        for reason in ('budget', 'evidence', 'capacity', 'quarantine', 'manual'):
            source = dict(state('held', 'unowned'), phase='blocked', blocked=reason)
            source['episode']['attempts'] = 3
            source = ledger(source)
            cleared = dict(state('held', 'unowned'), generation=h('c'), transaction=h('ct'), episode=copy.deepcopy(source.value()['state']['episode']))
            with self.subTest(reason=reason):
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(source, close_over(source, cleared), self.r)
                kept = reducer.supersede(source.raw, self.r, generation=h('k'), transaction=h('kt'), wal_id=h('kw'), cause='failure',
                                         owner='unowned', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED))
                self.assertEqual(kept.ledger.value()['state']['blocked'], reason)
        owned = dict(state(), phase='blocked', blocked='budget')
        owned['episode']['attempts'] = 3
        owned = ledger(owned)
        held = dict(state(), generation=h('o'), transaction=h('ot'), episode=copy.deepcopy(owned.value()['state']['episode']))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(owned, close_over(owned, held), self.r, reducer.PhaseOneChecks(True, True))


class EpisodeDeltaTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r
        self.r.add_pins(PIN_X)

    def stable_source(self):
        value = state('open')
        value.update(stability=STABLE, verification=self.r.put(proof(self.r, self.routes.snapshot)))
        return ledger(value)

    def test_manual_clear_starts_new_episode_after_stable(self):
        source = self.stable_source()
        manual = fixture('ledger-wal-clear-manual')
        for episode, expected in ((copy.deepcopy(source.value()['state']['episode']), codec.Refused),
                                  (dict(id=h('next'), attempts=0, known=True), None)):
            value = copy.deepcopy(manual)
            value['state'].update(episode=episode, generation=h('m'), transaction=h('mt'))
            value['wal'].update(before=source.source_sha256, prior_release='automatic', after=digest(value['state']))
            intent = codec.build('Ledger', value)
            with self.subTest(episode=episode['id']):
                if expected:
                    with self.assertRaises(expected):
                        reducer.validate_publish(source, intent, self.r)
                else:
                    reducer.validate_publish(source, intent, self.r)

    def test_stability_null_except_open_and_kept_by_activate(self):
        for phase in ('held', 'verified', 'blocked'):
            value = state(phase)
            if phase == 'verified':
                value['verification'] = dict(sha256=h('v'), bytes=1)
            value['stability'] = dict(STABLE, boot=BOOT, invocation=INVOCATION)
            with self.subTest(phase=phase):
                with self.assertRaises(codec.Invalid):
                    codec.build('Ledger', dict(version=1, state=value, wal=None))
        source, intent = self.routes.activate()
        dropped = codec.build('Ledger', dict(version=1, state=dict(source.value()['state'], stability=STABLE), wal=None))
        moved = intent.value()
        moved['state']['stability'] = None
        moved['wal']['before'] = dropped.sha256
        moved['wal']['after'] = digest(moved['state'])
        with self.assertRaises(codec.Refused):
            reducer.check_increase(dropped, codec.build('Ledger', moved), self.r, reducer.ActivateChecks(True, True, True, True, True))
        self.assertTrue(TAKEOVER)


if __name__ == '__main__':
    unittest.main()
