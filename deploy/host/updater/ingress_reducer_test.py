import copy
import dataclasses
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from . import deploy_ingress_relations as relations
from .ingress_closure_test import World, ledger
from .ingress_vectors import HELD, PIN_C, PIN_M, STEPS_CLOSE, deployment, digest, h, proof, state


TAKEOVER = reducer.TakeoverChecks(root_request=True, phase_one=True, observation=True, pins=True, state_receipt_floor=True)
ACTIVATE = reducer.ActivateChecks(root_request=True, current_boot_invocation=True, fresh_checks=True, all_clear=True, mode_verify=True)
OBSERVED = dict(marker=PIN_M, canonical=PIN_C)
INIT = reducer.InitializationChecks(ledger_absent=True, independent_authority=True)


def close(record, resolver, label, owner=None):
    policy = reducer.effective_release(record)
    owner = owner or ('unowned' if policy == 'forbidden' else 'contract-refusal')
    return reducer.supersede(record.raw, resolver, generation=h('gen-' + label), transaction=h('tx-' + label),
                             wal_id=h('wal-' + label), cause='failure', owner=owner, holds=copy.deepcopy(HELD),
                             observed=copy.deepcopy(OBSERVED))


class Routes:
    def __init__(self):
        self.world = World()
        r = self.r = self.world.resolver
        for data in mode.objects().values():
            r.put(data)
        self.snapshot = r.put(deployment(h('admitted-image'), bundle=h('bundle')))

    def takeover(self):
        source_proof = proof(self.r, self.snapshot, nonce=h('phase-one'), purpose='bootstrap', mode='verify', history='new-baseline')
        source_state = state('verified', 'unowned')
        source_state['verification'] = self.r.put(source_proof)
        source = ledger(source_state)
        target_state = copy.deepcopy(source_state)
        target_state.update(owner='bootstrap', release='operator', generation=h('takeover-gen'), transaction=h('takeover-tx'))
        target_state['verification'] = self.r.put(dict(source_proof, nonce=h('rebound'), generation=h('takeover-gen'),
                                                       transaction=h('takeover-tx'), holds=digest(HELD)))
        wal = dict(id=h('takeover'), kind='transfer', before=source.sha256, after=digest(target_state), prior_release='forbidden',
                   detail=dict(route='takeover', source=self.snapshot, target=self.snapshot, verification=source_state['verification']),
                   steps=[dict(step, before=step['after']) for step in copy.deepcopy(STEPS_CLOSE)], next=0,
                   retain=dict(roots=[], objects=[], pins=[]))
        return source, codec.build('Ledger', dict(version=1, state=target_state, wal=wal))

    def activate(self):
        source_proof = proof(self.r, self.snapshot, nonce=h('bootstrap-proof'), purpose='bootstrap', mode='verify', history='new-baseline')
        source_state = state('open', 'bootstrap')
        source_state['admission']['authority'] = dict(kind='resume', verification=h('bootstrap-proof'))
        source_state['verification'] = self.r.put(source_proof)
        source = ledger(source_state)
        target_state = copy.deepcopy(source_state)
        target_state.update(owner='steady', release='automatic')
        target_state['verification'] = self.r.put(dict(source_proof, nonce=h('fresh-steady'), purpose='steady', mode='activate',
                                                       history='preserved', holds=digest(target_state['holds'])))
        wal = dict(id=h('activate'), kind='transfer', before=source.sha256, after=digest(target_state), prior_release='operator',
                   detail=dict(route='activate', source=self.snapshot, target=self.snapshot, verification=source_state['verification']),
                   steps=[dict(kind='work', root=mode.FORWARD, effect=0)], next=0,
                   retain=dict(roots=[], objects=[dict(kind='verification', value=source_state['verification'])], pins=[]))
        return source, codec.build('Ledger', dict(version=1, state=target_state, wal=wal))


def changed(record, update):
    value = record.value()
    update(value)
    if value['wal'] is not None:
        value['wal']['after'] = digest(value['state'])
    return codec.build('Ledger', value)


class ReleaseTest(unittest.TestCase):
    def test_effective_release_is_stricter_meet(self):
        base = ledger(state(), dict(kind='close', detail=dict(cause='failure'), steps=copy.deepcopy(STEPS_CLOSE)))
        for committed, intended, expected in (('forbidden', 'automatic', 'forbidden'), ('operator', 'operator', 'operator'),
                                              ('automatic', 'operator', 'operator'), ('automatic', 'forbidden', 'forbidden'),
                                              ('operator', 'automatic', 'operator')):
            def update(value, committed=committed, intended=intended):
                owner = dict(forbidden='unowned', operator='bootstrap', automatic='steady')[intended]
                value['state'].update(release=intended, owner=owner)
                value['wal'].update(prior_release=committed, before=None if committed == 'forbidden' else h('old'))
                if committed == 'forbidden' and intended != 'forbidden':
                    value['state']['owner'] = 'activation'
                    value['wal']['detail'] = dict(cause='enablement', claim=h('claim'))
            if committed == 'operator' and intended == 'automatic':
                with self.assertRaises(codec.Invalid):
                    changed(base, update)
                continue
            record = changed(base, update)
            with self.subTest(committed=committed, intended=intended):
                self.assertEqual(reducer.committed_release(record), committed)
                self.assertEqual(reducer.effective_release(record), expected)
        self.assertEqual(reducer.effective_release(ledger(state())), 'automatic')


class SupersedeTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver

    def test_a_forbidden_cap_always_closes_unowned(self):
        routes = Routes()
        _, pending = routes.takeover()
        self.assertEqual((pending.value()['state']['owner'], reducer.effective_release(pending)), ('bootstrap', 'forbidden'))
        checks = reducer.EvidenceEntryChecks(local_deterministic_cause=True)
        kwargs = dict(generation=h('ev-g'), transaction=h('ev-t'), wal_id=h('ev-w'), cause='failure', holds=copy.deepcopy(HELD),
                      observed=copy.deepcopy(OBSERVED), blocked='evidence', checks=checks)
        intent = reducer.supersede(pending.raw, routes.r, owner='bootstrap', **kwargs)
        value = intent.ledger.value()['state']
        self.assertEqual((value['owner'], value['release'], value['blocked']), ('unowned', 'forbidden', 'evidence'))
        for owner in ('bootstrap', 'steady', 'public-secret', 'contract-refusal'):
            with self.subTest(owner=owner):
                with self.assertRaises(codec.Invalid):
                    kept = changed(intent.ledger, lambda value, owner=owner: value['state'].update(owner=owner))
                    reducer.validate_publish(pending, kept, routes.r, checks)

    def test_repeated_supersession_keeps_complete_closure(self):
        current = self.world.reconcile()
        expected = closure.live_refs(current, self.r)
        for index in range(20):
            intent = close(current, self.r, 'owner-%d' % index)
            self.assertEqual(intent.stage, ())
            live = closure.live_refs(intent.ledger, self.r)
            self.assertEqual(live.roots, expected.roots)
            self.assertTrue(expected.object_hashes <= live.object_hashes)
            self.assertTrue(expected.pin_ids <= live.pin_ids)
            value = intent.ledger.value()
            self.assertEqual(value['wal']['before'], current.sha256)
            self.assertEqual(value['wal']['prior_release'], reducer.committed_release(current))
            self.assertEqual(value['state']['episode'], current.value()['state']['episode'])
            self.assertEqual((value['state']['phase'], value['state']['admission'], value['state']['verification']), ('held', None, None))
            current = intent.ledger
        self.assertEqual(close(current, self.r, 'again').ledger.raw, close(current, self.r, 'again').ledger.raw)

    def test_supersede_rejects_reused_identity_and_wrong_owner(self):
        current = self.world.reconcile()
        with self.assertRaises(codec.Invalid):
            reducer.supersede(current.raw, self.r, generation='a' * 64, transaction=h('t'), wal_id=h('w'), cause='failure',
                              owner='steady', holds=copy.deepcopy(HELD), observed=OBSERVED)
        with self.assertRaises(codec.Invalid):
            close(current, self.r, 'unowned-auto', owner='unowned')
        forbidden = close(close(ledger(state('blocked', 'unowned')), self.r, 'one').ledger, self.r, 'two')
        self.assertEqual(forbidden.ledger.value()['state']['owner'], 'unowned')
        self.assertEqual(close(forbidden.ledger, self.r, 'bootstrap', owner='bootstrap').ledger.value()['state']['owner'], 'unowned')

    def test_capacity_overflow_is_invalid(self):
        current = self.world.reconcile()
        value = current.value()
        extra = [self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=None,
                                                                         after=self.r.put(b'x%d' % i))])) for i in range(4)]
        value['state']['roots'] = sorted(set(value['state']['roots'] + extra) - {self.world.quarantine})
        value['wal'] = dict(value['wal'], kind='discharge', detail=dict(roots=[self.world.quarantine]), steps=[], next=0,
                            retain=dict(roots=[self.world.quarantine], objects=[], pins=[]), after=digest(value['state']))
        crowded = codec.build('Ledger', value)
        with self.assertRaises(codec.Invalid):
            closure.live_refs(crowded, self.r)
        with self.assertRaises(codec.Invalid):
            close(crowded, self.r, 'crowded')

    def test_nested_stricter_withdrawal_keeps_committed_frontier(self):
        value = state('held', 'unowned')
        current = codec.build('Ledger', dict(version=1, state=value, wal=dict(
            id=h('strict'), kind='close', before=h('auto'), after=digest(value), prior_release='automatic', detail=dict(cause='assertion'),
            steps=copy.deepcopy(STEPS_CLOSE), next=0, retain=dict(roots=[], objects=[], pins=[]))))
        self.world.resolver.add_pins(PIN_M, PIN_C)
        for index in range(5):
            current = close(current, self.r, 'strict-%d' % index).ledger
            self.assertEqual(current.value()['wal']['prior_release'], 'automatic')
            self.assertEqual(reducer.effective_release(current), 'forbidden')

    def test_initial_close_uses_forbidden_frontier(self):
        target = state('held', 'unowned')
        record = reducer.initial_close(target, self.r, wal_id=h('init'), cause='assertion', observed=dict(marker=None, canonical=None),
                                       checks=INIT).ledger
        self.assertIsNone(record.value()['wal']['before'])
        self.assertEqual(reducer.effective_release(record), 'forbidden')
        closed = reducer.advance(reducer.advance(record.raw, self.r).raw, self.r)
        self.assertEqual(reducer.commit(closed.raw, self.r).value()['state']['release'], 'forbidden')
        with self.assertRaises(codec.Invalid):
            reducer.initial_close(state('held', 'bootstrap'), self.r, wal_id=h('b'), cause='assertion', observed=dict(marker=None, canonical=None),
                                  checks=INIT)
        with self.assertRaises(codec.Invalid):
            reducer.initial_close(state('verified', 'bootstrap'), self.r, wal_id=h('x'), cause='assertion', observed=OBSERVED, checks=INIT)


class OwnerAndReserveRelationTest(unittest.TestCase):
    def test_a_close_capped_to_forbidden_requires_unowned(self):
        old, wal = state('verified', 'bootstrap'), dict(detail=dict(cause='failure'))
        close_owner = relations.OWNER['close-owner']
        for owner, release, allowed in (('bootstrap', 'forbidden', False), ('public-secret', 'forbidden', False),
                                        ('contract-refusal', 'forbidden', False), ('unowned', 'forbidden', True),
                                        ('bootstrap', 'operator', True), ('public-secret', 'operator', True)):
            with self.subTest(owner=owner, release=release):
                new = dict(old, owner=owner, release=release)
                self.assertEqual(close_owner('close', old, new, wal, None), allowed)

    def test_reserve_needs_a_release_that_carries_its_authority(self):
        reserve, automatic, resume = relations.ADMISSION['reserve'], dict(kind='automatic'), dict(kind='resume', verification=h('v'))
        old = state('verified', 'steady')
        for release, authority, allowed in (('automatic', automatic, True), ('automatic', resume, True), ('operator', resume, True),
                                            ('operator', automatic, False), ('forbidden', resume, False), ('forbidden', automatic, False)):
            with self.subTest(release=release, authority=authority['kind']):
                new = dict(old, release=release, episode=dict(old['episode'], attempts=1),
                           admission=dict(kind='reserved', attempt=1, authority=authority, scope='all-clear'))
                self.assertEqual(reserve('reserve', old, new, dict(detail=dict(authority=authority)), None), allowed)


class CursorTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_advance_and_commit_require_cursor_order(self):
        _, intent = self.routes.takeover()
        with self.assertRaises(codec.Refused):
            reducer.commit(intent.raw, self.r)
        first = reducer.advance(intent.raw, self.r)
        self.assertEqual(first.value()['wal']['next'], 1)
        self.assertEqual(first.value()['wal']['before'], intent.value()['wal']['before'])
        done = reducer.advance(first.raw, self.r)
        with self.assertRaises(codec.Refused):
            reducer.advance(done.raw, self.r)
        with self.assertRaises(codec.Refused):
            reducer.advance(reducer.commit(ledger(state()).raw, self.r).raw, self.r)

    def test_increase_publish_needs_matching_source_and_checks(self):
        for route in ('takeover', 'activate'):
            source, intent = getattr(self.routes, route)()
            checks = TAKEOVER if route == 'takeover' else ACTIVATE
            done = intent
            while done.value()['wal']['next'] < len(done.value()['wal']['steps']):
                done = reducer.advance(done.raw, self.r)
            with self.subTest(route=route):
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(None, intent, self.r, checks)
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(ledger(state()), intent, self.r, checks)
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(source, intent, self.r, None)
                reducer.validate_publish(source, intent, self.r, checks)
                committed = reducer.commit(done.raw, self.r)
                self.assertIsNone(committed.value()['wal'])
                self.assertEqual(reducer.effective_release(committed.ledger), intent.value()['state']['release'])


class IncreaseTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_takeover_exact_proofs(self):
        source, intent = self.routes.takeover()
        reducer.check_increase(source, intent, self.r, TAKEOVER)
        for field in (f.name for f in dataclasses.fields(TAKEOVER)):
            with self.subTest(missing=field):
                with self.assertRaises(codec.Refused):
                    reducer.check_increase(source, intent, self.r, dataclasses.replace(TAKEOVER, **{field: False}))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, intent, self.r, ACTIVATE)
        for name, update in (('budget', lambda v: v['state']['episode'].update(attempts=1)),
                             ('generation', lambda v: v['state'].update(generation='a' * 64))):
            with self.subTest(name=name):
                with self.assertRaises(codec.Refused):
                    reducer.check_increase(source, changed(intent, update), self.r, TAKEOVER)
        held = changed(source, lambda v: v['state'].update(phase='held'))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(held, intent, self.r, TAKEOVER)

    def test_takeover_rebound_proof_must_keep_inputs(self):
        source, intent = self.routes.takeover()
        bad = self.r.put(proof(self.r, self.routes.snapshot, nonce=h('rebound'), generation=h('takeover-gen'),
                               transaction=h('takeover-tx'), purpose='steady', mode='activate', history='preserved'))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, changed(intent, lambda v: v['state'].update(verification=bad)), self.r, TAKEOVER)

    def test_activate_exact_proofs(self):
        source, intent = self.routes.activate()
        reducer.check_increase(source, intent, self.r, ACTIVATE)
        for field in (f.name for f in dataclasses.fields(ACTIVATE)):
            with self.subTest(missing=field):
                with self.assertRaises(codec.Refused):
                    reducer.check_increase(source, intent, self.r, dataclasses.replace(ACTIVATE, **{field: False}))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, intent, self.r, None)
        for name, update in (('held-source', lambda v: v['state'].update(phase='verified', admission=None, holds=copy.deepcopy(HELD),
                                                                             episode=dict(v['state']['episode'], attempts=0))),):
            with self.subTest(name=name):
                with self.assertRaises(codec.Refused):
                    reducer.check_increase(changed(source, update), intent, self.r, ACTIVATE)
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, changed(intent, lambda v: v['state']['episode'].update(id='d' * 64)), self.r, ACTIVATE)


class AuthorizedStepTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_only_current_wal_step_is_executable(self):
        _, intent = self.routes.activate()
        step = reducer.authorized_step(intent, self.r)
        self.assertEqual((step.index, step.effect['target']), (0, 'deploy-mode'))
        done = reducer.advance(intent.raw, self.r)
        with self.assertRaises(codec.Refused):
            reducer.authorized_step(done.raw, self.r)
        with self.assertRaises(codec.Refused):
            reducer.authorized_step(ledger(state()), self.r)
        held = state()
        held['roots'] = sorted([mode.FORWARD, mode.INVERSE])
        forward = ledger(held, dict(kind='repair', detail=dict(action='reconcile'), steps=[dict(kind='work', root=mode.FORWARD, effect=0)]))
        with self.assertRaises(codec.Refused):
            reducer.authorized_step(forward, self.r)
        inverse = ledger(held, dict(kind='repair', detail=dict(action='reconcile'), steps=[dict(kind='work', root=mode.INVERSE, effect=0)]))
        self.assertEqual(reducer.authorized_step(inverse, self.r).effect['after'], mode.objects_refs()['verify'])
        verify = state('verified')
        verify.update(roots=sorted([mode.FORWARD, mode.INVERSE]), verification=self.r.put(proof(self.r, self.routes.snapshot)))
        with self.assertRaises(codec.Refused):
            reducer.authorized_step(ledger(verify, dict(kind='verify', detail=dict(purpose='steady'),
                                                        steps=[dict(kind='work', root=mode.INVERSE, effect=0)])), self.r)
        other = self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='deploy-mode', before=None,
                                                                        after=mode.objects_refs()['activate'])]))
        verify['roots'] = [other]
        with self.assertRaises(codec.Refused):
            reducer.authorized_step(ledger(verify, dict(kind='verify', detail=dict(purpose='steady'),
                                                        steps=[dict(kind='work', root=other, effect=0)])), self.r)
        closing = ledger(state(), dict(kind='close', detail=dict(cause='failure'), steps=copy.deepcopy(STEPS_CLOSE)))
        self.assertEqual(reducer.authorized_step(closing, self.r).step['kind'], 'link-hold')


if __name__ == '__main__':
    unittest.main()
