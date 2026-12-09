import copy
import hashlib
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from .ingress_vectors import (HELD, PIN_C, PIN_M, STEPS_CLOSE, MemoryResolver, deployment, digest, h, journal, pin,
                              proof, state)


RECEIPT = b'{"baselines":{"serving_state_v1":{"producer_floor":5,"reader_floor":4}},"enable":["serving_state_v1"],"version":1}\n'


def ledger(state_value, wal=None):
    if wal is not None:
        wal = dict(dict(id=h('wal'), before=h('old'), prior_release=state_value['release'], next=0,
                        retain=dict(roots=[], objects=[], pins=[])), **wal)
        wal['after'] = digest(state_value)
    return codec.build('Ledger', dict(version=1, state=state_value, wal=wal))


class World:
    def __init__(self):
        r = self.resolver = MemoryResolver()
        r.add_pins(PIN_M, PIN_C)
        self.before = r.put(b'{"versions":{"a":1}}\n')
        self.pending = r.put(b'{"versions":{"a":1},"pending":{"a":2}}\n')
        self.after = r.put(b'{"versions":{"a":2}}\n')
        self.contracts = r.put({'contracts': 'receipt'})
        self.gate = dict(manifest=h('unit-manifest'), bundle=h('unit-bundle'), contracts=self.contracts, floor='101')
        secret = dict(kind='secrets', partition='public', before=self.before, pending=self.pending, after=self.after)
        self.receipt = r.put(RECEIPT)
        self.roots = [r.root(dict(version=1, kind='work', effects=effects)) for effects in (
            [secret, copy.deepcopy(secret)], [dict(kind='file', target='state', before=self.before, after=r.put(deployment(h('target-1'))))],
            [dict(kind='file', target='contracts', before=None, after=self.receipt)],
            [dict(kind='file', target='connector-secrets', before=self.before, after=self.after),
             dict(kind='unit', action='reset-caddy', gate=self.gate)])]
        self.empty = r.put(b'')
        self.nonce = h('quarantine')
        r.quarantine(self.nonce, data=b'')
        r.quarantine(self.nonce, data=r.data[self.before['sha256']])
        r.quarantine(self.nonce, value=PIN_M)
        inventory = r.put(dict(version=1, nonce=self.nonce, ledger=self.empty, objects=[self.before], pins=[PIN_M]))
        self.quarantine = r.root(dict(version=1, kind='quarantine', inventory=inventory))
        portal = r.put({'portal': 1})
        self.provisioning = r.put(dict(version=1, candidate=h('candidate'), secrets=portal, shell=h('shell'), sql=h('sql'), hba=h('hba')))
        self.refusal = r.put(dict(version=1, category='contract', state=dict(kind='bytes', value=self.before),
                                  contracts=dict(kind='unreadable', reason='corrupt', fingerprint=hashlib.sha256(b'').hexdigest()),
                                  manifest=None, floor='101', secrets=dict(public=self.pending, portal=portal, connector=None), attempt=None))
        self.snapshot = r.put(deployment(h('active'), retained=[h('retained')], bundle=h('installed')))
        self.proof = r.put(proof(r, self.snapshot, provisioning=self.provisioning, refusal=self.refusal,
                                 secrets=dict(public=self.after, portal=portal, connector=None)))

    def reconcile(self, next_index=1):
        value = state()
        value.update(roots=sorted([self.roots[3], self.roots[0], self.roots[2], self.roots[1], self.quarantine]))
        steps = [dict(kind='work', root=self.roots[0], effect=1), dict(kind='work', root=self.roots[2], effect=0)]
        return ledger(value, dict(kind='repair', detail=dict(action='reconcile'), steps=steps, next=next_index,
                                  retain=dict(roots=sorted([self.roots[1], self.quarantine]),
                                              objects=[dict(kind='verification', value=self.proof)], pins=[])))


def snapshot(live):
    return (live.roots, live.objects, live.object_hashes, live.pin_ids, live.quarantined_objects, live.quarantined_pins,
            live.manifests, live.bundles)


class LiveRefsTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver

    def test_closure_covers_every_edge_regardless_of_cursor(self):
        w = self.world
        live = closure.live_refs(w.reconcile(), self.r)
        self.assertEqual(live.roots, frozenset(w.roots + [w.quarantine]))
        for ref in (w.before, w.pending, w.after, w.contracts, w.provisioning, w.refusal, w.snapshot, w.proof):
            self.assertIn(ref['sha256'], live.object_hashes)
        self.assertEqual(live.pin_ids, frozenset({PIN_M['id'], PIN_C['id']}))
        self.assertNotIn(w.empty['sha256'], live.object_hashes)
        self.assertEqual(live.quarantined_objects, frozenset({(w.nonce, w.empty['sha256']), (w.nonce, w.before['sha256'])}))
        self.assertEqual(live.quarantined_pins, frozenset({(w.nonce, PIN_M['id'])}))
        self.assertEqual(live.manifests, frozenset({h('unit-manifest'), h('manifest'), h('candidate'), h('active'), h('retained')}))
        self.assertEqual(live.bundles, frozenset({h('unit-bundle'), h('bundle'), h('installed')}))
        self.assertIn(('deployment', w.snapshot['sha256']), live.objects)
        self.assertIn(('provisioning', w.provisioning['sha256']), live.objects)
        self.assertEqual(live.saved, (dict(kind='verification', value=w.proof),))
        self.assertTrue(live.release_prune_blocked)
        expected = snapshot(live)
        for cursor in range(3):
            with self.subTest(cursor=cursor):
                self.assertEqual(snapshot(closure.live_refs(w.reconcile(cursor), self.r)), expected)

    def test_traversal_order_is_deterministic(self):
        first = MemoryResolver()
        first.__dict__.update(copy.deepcopy(self.r.__dict__))
        first.calls = []
        closure.live_refs(self.world.reconcile(), first)
        second = MemoryResolver()
        second.__dict__.update(copy.deepcopy(self.r.__dict__))
        second.calls = []
        closure.live_refs(self.world.reconcile(2), second)
        self.assertEqual(first.calls, second.calls)

    def test_stable_held_pins_live_with_null_wal(self):
        live = closure.live_refs(ledger(state()), self.r)
        self.assertEqual(live.pin_ids, frozenset({PIN_M['id'], PIN_C['id']}))
        self.assertEqual(live.pins, tuple(sorted((PIN_M, PIN_C), key=lambda item: item['id'])))
        self.assertFalse(live.release_prune_blocked)
        self.assertEqual(live.roots, frozenset())

    def test_discharge_detail_root_stays_live(self):
        w = self.world
        live = closure.live_refs(ledger(state(), dict(kind='discharge', detail=dict(roots=[w.roots[3]]), steps=[],
                                                      retain=dict(roots=[w.roots[3]], objects=[], pins=[]))), self.r)
        self.assertEqual(live.roots, frozenset({w.roots[3]}))

    def test_typed_saved_object_retains_children(self):
        w = self.world
        live = closure.live_refs(ledger(state(), dict(kind='close', detail=dict(cause='failure'), steps=copy.deepcopy(STEPS_CLOSE),
                                                      retain=dict(roots=[], objects=[dict(kind='verification', value=w.proof)], pins=[]))), self.r)
        for ref in (w.provisioning, w.refusal, w.snapshot, w.pending):
            self.assertIn(ref['sha256'], live.object_hashes)

    def test_transfer_snapshots_contribute_contract_artifacts(self):
        w = self.world
        open_journal = self.r.put(deployment(h('old'), retained=[h('kept')], failed=[h('failed')], bundle=None,
                                             journal=journal(h('target'), h('previous'), 'recovering')))
        stopped = self.r.put(deployment(h('new'), failed=[h('failed-2')], bundle=h('b2'),
                                        journal=journal(h('stopped-target'), h('stopped-previous'), 'stopped')))
        value = state(owner='activation')
        root = w.roots[1]
        value['roots'] = [root]
        record = ledger(value, dict(kind='transfer', detail=dict(route='recovery', source=open_journal, target=stopped, verification=w.proof),
                                    steps=[dict(kind='work', root=root, effect=0)] + copy.deepcopy(STEPS_CLOSE)))
        live = closure.live_refs(record, self.r)
        self.assertTrue({h('old'), h('kept'), h('target'), h('previous'), h('new'), h('b2')} <= live.manifests | live.bundles)
        for absent in (h('failed'), h('failed-2'), h('stopped-target'), h('stopped-previous')):
            self.assertNotIn(absent, live.manifests)
        self.assertIn(dict(kind='payload', value=open_journal), live.saved)

    def test_invalid_deployment_snapshot_aborts(self):
        w = self.world
        bad = self.r.put({'active': 'synthetic'})
        value = state(owner='activation')
        value['roots'] = [w.roots[1]]
        record = ledger(value, dict(kind='transfer', detail=dict(route='recovery', source=bad, target=w.snapshot, verification=w.proof),
                                    steps=[dict(kind='work', root=w.roots[1], effect=0)] + copy.deepcopy(STEPS_CLOSE)))
        with self.assertRaises(codec.Invalid):
            closure.live_refs(record, self.r)

    def test_takeover_requires_snapshot_equal_to_verification_state(self):
        w = self.world
        other = self.r.put(deployment(h('other')))
        value = state('verified', 'bootstrap')
        value['verification'] = self.r.put(proof(self.r, other, nonce=h('fresh')))
        record = ledger(value, dict(kind='transfer', prior_release='forbidden',
                                    detail=dict(route='takeover', source=other, target=other, verification=w.proof),
                                    steps=copy.deepcopy(STEPS_CLOSE)))
        with self.assertRaises(codec.Invalid):
            closure.live_refs(record, self.r)

    def test_activate_requires_canonical_mode_root_and_fresh_steady_proof(self):
        w = self.world
        for data in mode.objects().values():
            self.r.put(data)
        source = self.r.put(proof(self.r, w.snapshot, nonce=h('source'), purpose='bootstrap', mode='verify', history='new-baseline'))
        fresh = self.r.put(proof(self.r, w.snapshot, nonce=h('fresh')))
        value = state('open', 'steady')
        value['admission']['authority'] = dict(kind='resume', verification=h('source'))
        value['verification'] = fresh

        def build(root=mode.FORWARD, verification=fresh):
            changed = copy.deepcopy(value)
            changed['verification'] = verification
            return ledger(changed, dict(kind='transfer', prior_release='operator',
                                        detail=dict(route='activate', source=w.snapshot, target=w.snapshot, verification=source),
                                        steps=[dict(kind='work', root=root, effect=0)]))
        closure.live_refs(build(), self.r)
        with self.assertRaises(codec.Invalid):
            closure.live_refs(build(root=mode.INVERSE), self.r)
        with self.assertRaises(codec.Invalid):
            closure.live_refs(build(verification=source), self.r)
        stale = self.r.put(proof(self.r, w.snapshot, nonce=h('stale'), purpose='bootstrap', mode='verify', history='new-baseline'))
        with self.assertRaises(codec.Invalid):
            closure.live_refs(build(verification=stale), self.r)

    def test_broken_evidence_is_invalid_not_empty(self):
        w = self.world
        cases = []
        missing = copy.deepcopy(self.r)
        del missing.data[w.pending['sha256']]
        cases.append(('missing-object', missing, w.reconcile()))
        absent_root = state()
        absent_root['roots'] = [h('absent-root')]
        cases.append(('missing-root', self.r, ledger(absent_root)))
        changed = copy.deepcopy(self.r)
        changed.pins[PIN_M['id']]['ino'] = '999'
        cases.append(('changed-pin', changed, w.reconcile()))
        alias = copy.deepcopy(self.r)
        alias.qpins.clear()
        cases.append(('missing-quarantine-pin', alias, w.reconcile()))
        wrong = copy.deepcopy(self.r)
        wrong.data[w.after['sha256']] = b'{"versions":{"a":3}}\n'
        cases.append(('changed-bytes', wrong, w.reconcile()))
        extra = copy.deepcopy(self.r)
        value = state()
        extras = [extra.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=None,
                                                                        after=extra.put(('extra-%d' % index).encode()))]))
                  for index in range(4)]
        value['roots'] = sorted(w.roots + extras)
        cases.append(('ninth-root', extra, ledger(value, dict(kind='discharge', detail=dict(roots=[w.quarantine]), steps=[],
                                                              retain=dict(roots=[w.quarantine], objects=[], pins=[])))))
        for raw in (b'{"version":1,"version":1}', b'\xff', b'{'):
            corrupt = copy.deepcopy(self.r)
            value = state('verified')
            value['verification'] = corrupt.put(raw)
            cases.append(('corrupt-metadata', corrupt, ledger(value)))
        for name, resolver, record in cases:
            with self.subTest(name=name):
                with self.assertRaises(codec.Invalid):
                    closure.live_refs(record, resolver)

    def test_conflicting_role_or_size_binding_is_invalid(self):
        w = self.world
        value = state('verified')
        value.update(verification=w.proof, refusal=w.proof)
        with self.assertRaises(codec.Invalid):
            closure.live_refs(ledger(value), self.r)
        root = self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=None,
                                                                       after=dict(w.after, bytes=w.after['bytes'] + 1))]))
        value = state()
        value['roots'] = sorted([root, w.roots[0]])
        with self.assertRaises(codec.Invalid):
            closure.live_refs(ledger(value), self.r)

    def test_step_root_kind_and_effect_index_must_match_root(self):
        w = self.world
        for steps, kind in (([dict(kind='work', root=w.roots[1], effect=1)], 'reconcile'),
                            ([dict(kind='work', root=w.quarantine, effect=0)], 'reconcile'),
                            ([dict(kind='quarantine', root=w.roots[1])], 'quarantine')):
            value = state('blocked', 'unowned')
            value['roots'] = sorted({step['root'] for step in steps})
            with self.subTest(steps=steps):
                with self.assertRaises(codec.Invalid):
                    closure.live_refs(ledger(value, dict(kind='repair', detail=dict(action=kind), steps=steps)), self.r)

    def test_inventory_members_are_opaque_leaves(self):
        w = self.world
        older = self.r.put(b'{"version":1,"kind":"quarantine","inventory":{"sha256":"' + b'0' * 64 + b'","bytes":5}}\n')
        self.r.quarantine(h('outer'), data=self.r.data[older['sha256']])
        self.r.quarantine(h('outer'), data=b'')
        outer = self.r.put(dict(version=1, nonce=h('outer'), ledger=w.empty, objects=[older], pins=[]))
        root = self.r.root(dict(version=1, kind='quarantine', inventory=outer))
        value = state('blocked', 'unowned')
        value.update(roots=[root], blocked='quarantine')
        live = closure.live_refs(ledger(value), self.r)
        self.assertIn((h('outer'), older['sha256']), live.quarantined_objects)
        self.assertNotIn(older['sha256'], live.object_hashes)

    def test_pin_identity_conflict_across_fields_is_invalid(self):
        other = pin('marker', 99)
        self.r.add_pins(other)
        value = state()
        record = dict(version=1, state=value, wal=dict(id=h('w'), kind='close', before=h('o'), after=digest(value), prior_release='automatic',
                                                       detail=dict(cause='failure'), steps=copy.deepcopy(STEPS_CLOSE), next=0,
                                                       retain=dict(roots=[], objects=[], pins=[other])))
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', record)
        self.assertEqual(HELD['marker'], PIN_M)


if __name__ == '__main__':
    unittest.main()
