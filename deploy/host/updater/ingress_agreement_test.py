import copy
from functools import partial
import itertools
import json
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_guards_test import failing_activate
from .ingress_enablement_test import CLEAR, checks, projection, target
from .ingress_invariants_test import INIT, rebuilt
from .ingress_reducer_test import ACTIVATE, OBSERVED, TAKEOVER, Routes
from .ingress_vectors import BOOT, HELD, INVOCATION, digest, h, pin, proof, state


PHASE_ONE = reducer.PhaseOneChecks(root_request=True, locks_held=True)
ORDER = reducer.RELEASE_ORDER


def verdict(action):
    try:
        result = action()
    except codec.Invalid:
        return 'refused'
    return result.ledger.raw


def links(holds, observed):
    return [dict(kind='link-hold', target=name, before=observed[name], after=holds[name]) for name in ('marker', 'canonical')]


def hand_close(resolver, source, generation, transaction, wal_id, cause, owner, holds, observed, release=None, blocked=None, keep=True,
               episode_id=None):
    value = source.value()
    live = closure.live_refs(source, resolver)
    roots = set(live.roots) | ({mode.INVERSE} if mode.FORWARD in live.roots else set())
    policy = min(reducer.effective_release(source), release or 'automatic', key=ORDER.__getitem__)
    owner = 'unowned' if policy == 'forbidden' else owner
    blocked = (value['state']['blocked'] or blocked) if keep else blocked
    successor = dict(value['state'], generation=generation, transaction=transaction, owner=owner, release=policy, refusal=None,
                     phase='blocked' if blocked else 'held', blocked=blocked, admission=None, stability=None, verification=None,
                     roots=sorted(roots), holds=holds)
    stability = value['state']['stability']
    if episode_id is not None and stability is not None and stability['kind'] == 'stable':
        successor['episode'] = dict(id=episode_id, attempts=0, known=True)
    if blocked == 'budget' and value['state']['blocked'] != 'budget':
        successor['episode'] = dict(value['state']['episode'], attempts=3)
    wal = dict(id=wal_id, kind='close', before=source.source_sha256, after=digest(successor),
               prior_release=reducer.committed_release(source), detail=dict(cause=cause), steps=links(holds, observed), next=0,
               retain=dict(roots=[], objects=list(live.saved), pins=list(live.pins)))
    return codec.build('Ledger', dict(version=1, state=successor, wal=wal))


def hand_args(source, make, resolver, checks):
    return source, make(), resolver, checks


def set_field(section, field, item, value):
    value[section][field] = item


def set_complete(section, field, item, value):
    value[section][field] = item
    value['wal']['next'] = len(value['wal']['steps'])


def hand_initial(state_value, wal_id, detail, observed):
    wal = dict(id=wal_id, kind='close', before=None, after=digest(state_value), prior_release='forbidden', detail=detail,
               steps=links(state_value['holds'], observed), next=0, retain=dict(roots=[], objects=[], pins=[]))
    return codec.build('Ledger', dict(version=1, state=state_value, wal=wal))


class BuilderAgreementTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r
        _, pending = self.routes.activate()
        manual = state('blocked', 'unowned')
        budget = dict(state('held', 'steady'), phase='blocked', blocked='budget')
        self.sources = dict(held=ledger(state()), pending_activate=pending, manual=ledger(manual), budget=ledger(budget),
                            pending_unowned=codec.build('Ledger', dict(version=1, state=state('held', 'unowned'), wal=dict(
                                id=h('p'), kind='close', before=h('o'), after=digest(state('held', 'unowned')), prior_release='automatic',
                                detail=dict(cause='assertion'), steps=links(HELD, CLEAR), next=0,
                                retain=dict(roots=[], objects=[], pins=[])))))
        self.sources['budget_unowned'] = ledger(dict(state('held', 'unowned'), phase='blocked', blocked='budget'))
        for reason in ('evidence', 'capacity', 'quarantine'):
            self.sources[reason] = ledger(dict(state('held', 'unowned'), phase='blocked', blocked=reason))
        self.sources['quarantine_live'] = ledger(dict(state('held', 'unowned'), phase='blocked', blocked='quarantine',
                                                      roots=[self.routes.world.quarantine]))
        stable = state('open')
        stable.update(verification=self.r.put(proof(self.r, self.routes.snapshot)),
                      stability=dict(kind='stable', boot=BOOT, invocation=INVOCATION, first_ms='0', last_ms='300000'))
        self.sources['stable'] = ledger(stable)
        self.odd = pin('odd-canonical', 13, data=b'operator note\n')
        self.r.add_pins(self.odd)

    def agree(self, label, builder, hand):
        built = verdict(builder)
        try:
            manual = hand()
        except codec.Invalid:
            manual = None
        handled = 'refused' if manual is None else verdict(lambda: reducer.validate_publish(*manual))
        self.assertEqual(built, handled, label)
        return built

    def test_supersede_routes(self):
        seen = set()
        for name, source in self.sources.items():
            for owner in ('steady', 'unowned', 'contract-refusal', 'bootstrap'):
                for release in (None, 'forbidden', 'operator'):
                    for holds in (copy.deepcopy(HELD), dict(HELD, canonical=self.odd)):
                        for reuse, episode_id in ((False, None), (True, None), (False, h('episode-' + name))):
                            generation = source.value()['state']['generation'] if reuse else h('fresh-' + name)
                            kwargs = dict(generation=generation, transaction=h('tx-' + name + str(reuse)), wal_id=h('w-' + name),
                                          cause='failure', owner=owner, holds=holds, observed=copy.deepcopy(OBSERVED), release=release,
                                          episode_id=episode_id)
                            label = (name, owner, release, holds['canonical']['ino'], reuse, episode_id)
                            result = self.agree(label, partial(reducer.supersede, source.raw, self.r, **kwargs),
                                                partial(hand_args, source, partial(hand_close, self.r, source, **kwargs), self.r, None))
                            seen.add(result == 'refused')
        self.assertEqual(seen, {True, False})

    def test_supersede_blocker_entries(self):
        seen = set()
        spent = state()
        spent['episode']['attempts'] = 3
        sources = dict(held=ledger(state()), spent=ledger(spent), manual=self.sources['manual'], failing=failing_activate(self.routes),
                       passing=self.sources['pending_activate'])
        for (name, source), owner in itertools.product(sources.items(), ('steady', 'unowned')):
            for blocked in (None, 'budget', 'evidence', 'capacity', 'manual', 'quarantine'):
                for supplied in (None, reducer.EvidenceEntryChecks(True), reducer.EvidenceEntryChecks(False)):
                    kwargs = dict(generation=h('b-' + name), transaction=h('bt-' + name), wal_id=h('bw'), cause='failure', owner=owner,
                                  holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED), blocked=blocked)
                    result = self.agree((name, owner, blocked, supplied), partial(reducer.supersede, source.raw, self.r, checks=supplied, **kwargs),
                                        partial(hand_args, source, partial(hand_close, self.r, source, **kwargs), self.r, supplied))
                    seen.add(result == 'refused')
        self.assertEqual(seen, {True, False})

    def test_phase_one_routes(self):
        seen = set()
        for name, source in self.sources.items():
            for checks_value in (PHASE_ONE, None, reducer.PhaseOneChecks(True, False), reducer.EvidenceExitChecks(True, True, True),
                                 reducer.EvidenceExitChecks(True, True, False)):
                kwargs = dict(generation=h('p1-' + name), transaction=h('p1t-' + name), wal_id=h('p1w-' + name),
                              holds=copy.deepcopy(HELD), observed=copy.deepcopy(CLEAR))
                result = self.agree((name, checks_value), partial(reducer.phase_one_close, source.raw, self.r, checks=checks_value, **kwargs),
                                    partial(hand_args, source, partial(hand_close, self.r, source, cause='assertion', owner='unowned',
                                                                       release='forbidden', blocked=None, keep=False, **kwargs),
                                            self.r, checks_value))
                seen.add(result == 'refused')
        self.assertEqual(seen, {True, False})

    def test_initial_and_enablement_routes(self):
        seen = set()
        for owner in ('unowned', 'steady', 'activation'):
            for checks_value in (INIT, None, checks()):
                value = state('held', owner)
                result = self.agree((owner, type(checks_value).__name__),
                                    partial(reducer.initial_close, value, self.r, wal_id=h('i'), cause='assertion', observed=CLEAR,
                                            checks=checks_value),
                                    partial(hand_args, None, partial(hand_initial, value, h('i'), dict(cause='assertion'), CLEAR),
                                            self.r, checks_value))
                seen.add(result == 'refused')
        journal = dict(target=h('candidate'), previous=h('prev'), status='started', step='preparing')
        variants = (('automatic', b'activate\n', h('candidate'), {}), ('automatic', b'verify\n', h('candidate'), {}),
                    ('operator', None, h('candidate'), {}), ('automatic', b'activate\n', h('other'), {}),
                    ('automatic', b'activate\n', h('candidate'), dict(candidate=None, journal=journal)),
                    ('automatic', b'activate\n', h('candidate'), dict(candidate=None, journal=dict(journal, step='started'))),
                    ('automatic', b'activate\n', h('candidate'), dict(witnesses_linked=False)))
        for release, mode_bytes, manifest, extra in variants:
            value, supplied = target(release), checks(deploy_mode=mode_bytes, projection=projection(manifest), **extra)
            result = self.agree((release, mode_bytes, manifest, tuple(extra)),
                                partial(reducer.enablement_close, value, self.r, wal_id=h('e'), observed=CLEAR, checks=supplied),
                                partial(hand_args, None, partial(hand_initial, value, h('e'), dict(cause='enablement', claim=h('claim')),
                                                                 CLEAR), self.r, supplied))
            seen.add(result == 'refused')
        self.assertEqual(seen, {True, False})


class CommitAgreementTest(unittest.TestCase):
    def test_intent_local_mutations_are_refused_at_publish_and_commit(self):
        routes = Routes()
        r = routes.r
        for route in ('takeover', 'activate'):
            source, intent = getattr(routes, route)()
            route_checks = TAKEOVER if route == 'takeover' else ACTIVATE
            reducer.validate_publish(source, intent, r, route_checks)
            proof = json.loads(r.data[intent.value()['state']['verification']['sha256']])
            mutations = dict(stale_generation=dict(proof, generation=h('stale')), stale_holds=dict(proof, holds='0' * 64),
                             same_nonce=dict(proof, nonce=json.loads(r.data[intent.value()['wal']['detail']['verification']['sha256']])['nonce']))
            for label, changed in mutations.items():
                ref = r.put(changed)
                with self.subTest(route=route, mutation=label):
                    published = codec.build('Ledger', rebuilt(intent, partial(set_field, 'state', 'verification', ref)))
                    complete = codec.build('Ledger', rebuilt(published, lambda v: v['wal'].update(next=len(v['wal']['steps']))))
                    with self.assertRaises(codec.Invalid):
                        reducer.validate_publish(source, published, r, route_checks)
                    with self.assertRaises(codec.Invalid):
                        reducer.commit(complete.raw, r)
            for label, section, field, item in (('owner', 'state', 'owner', 'activation' if route == 'activate' else 'steady'),
                                                ('prior', 'wal', 'prior_release', 'automatic')):
                with self.subTest(route=route, mutation=label):
                    try:
                        complete = codec.build('Ledger', rebuilt(intent, partial(set_complete, section, field, item)))
                    except codec.Invalid:
                        continue
                    with self.assertRaises(codec.Invalid):
                        reducer.commit(complete.raw, r)


if __name__ == '__main__':
    unittest.main()
