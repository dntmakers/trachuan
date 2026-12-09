import copy
import hashlib
import json
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import World, ledger
from .ingress_invariants_test import rebuilt
from .ingress_reducer_test import OBSERVED, Routes
from .ingress_vectors import HELD, PIN_M, STEPS_CLOSE, digest, h, state


REPAIR = reducer.RepairLedgerChecks(observation=True, edges_stopped=True)
RAW = b'{"state": corrupt'


def quarantine_root(world, raw):
    r = world.resolver
    r.quarantine(world.nonce, data=raw)
    inventory = r.put(dict(version=1, nonce=world.nonce, ledger=dict(sha256=hashlib.sha256(raw).hexdigest(), bytes=len(raw)),
                           objects=[world.before], pins=[PIN_M]))
    return r.root(dict(version=1, kind='quarantine', inventory=inventory))


def quarantine_intent(world, before=None, kind='repair', raw=RAW, **state_changes):
    root = quarantine_root(world, raw)
    value = state('held', 'unowned')
    value.update(phase='blocked', blocked='quarantine', roots=[root], generation=h('q-gen'), transaction=h('q-tx'), holds=dict(kind='none'),
                 episode=dict(id=h('q-episode'), attempts=3, known=False))
    value.update(state_changes)
    detail = dict(action='quarantine') if kind == 'repair' else dict(cause='assertion')
    steps = [dict(kind='quarantine', root=root)] if kind == 'repair' else copy.deepcopy(STEPS_CLOSE)
    return codec.build('Ledger', dict(version=1, state=value, wal=dict(
        id=h('q-wal'), kind=kind, before=before or hashlib.sha256(raw).hexdigest(), after=digest(value), prior_release='forbidden',
        detail=detail, steps=steps, next=0, retain=dict(roots=[], objects=[], pins=[]))))


class CorruptSourceTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver

    def test_quarantine_repair_publishes_from_raw_corrupt_bytes(self):
        published = reducer.validate_publish(reducer.CorruptSource(RAW), quarantine_intent(self.world), self.r, REPAIR)
        self.assertEqual(published.ledger.value()['state']['blocked'], 'quarantine')

    def test_corrupt_source_rules(self):
        cases = dict(wrong_digest=(reducer.CorruptSource(RAW + b'x'), quarantine_intent(self.world), REPAIR),
                     no_checks=(reducer.CorruptSource(RAW), quarantine_intent(self.world), None),
                     not_quarantine=(reducer.CorruptSource(RAW), quarantine_intent(self.world, kind='close', roots=[self.world.quarantine],
                                                                                   holds=HELD),
                                     REPAIR),
                     known_episode=(reducer.CorruptSource(RAW), quarantine_intent(self.world, episode=dict(id=h('e'), attempts=3, known=True)),
                                    REPAIR),
                     decoded_source=(ledger(state('held', 'unowned')),
                                     quarantine_intent(self.world, before=ledger(state('held', 'unowned')).sha256), REPAIR))
        for name, (source, intent, supplied) in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(source, intent, self.r, supplied)


class CheckpointTest(unittest.TestCase):
    def setUp(self):
        self.world = World()
        self.r = self.world.resolver
        self.disk = reducer.supersede(ledger(state()).raw, self.r, generation=h('g'), transaction=h('t'), wal_id=h('w'), cause='failure',
                                      owner='steady', holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED)).ledger

    def test_only_next_plus_one_with_identical_bytes(self):
        proposed = reducer.advance(self.disk.raw, self.r)
        self.assertEqual(reducer.check_checkpoint(self.disk.raw, proposed.raw).raw, proposed.raw)
        two = codec.build('Ledger', rebuilt(proposed, lambda v: v['wal'].update(next=2)))
        changed = codec.build('Ledger', rebuilt(proposed, lambda v: v['wal']['detail'].update(cause='assertion')))
        noncanonical = json.dumps(json.loads(self.disk.raw), indent=1).encode()
        for name, disk, raw in (('two', self.disk.raw, two.raw), ('changed', self.disk.raw, changed.raw), ('same', self.disk.raw, self.disk.raw),
                                ('noncanonical-disk', noncanonical, proposed.raw), ('noncanonical-proposed', self.disk.raw, proposed.raw[:-1] + b' \n'),
                                ('committed-disk', ledger(state()).raw, proposed.raw)):
            with self.subTest(name=name):
                with self.assertRaises(codec.Invalid):
                    reducer.check_checkpoint(disk, raw)


class FailureClassificationTest(unittest.TestCase):
    def test_valid_closure_supersedes_into_blocked_manual(self):
        routes = Routes()
        _, intent = routes.activate()
        stale = json.loads(routes.r.data[intent.value()['state']['verification']['sha256']])
        stale['generation'] = h('stale')
        ref = routes.r.put(stale)
        pending = codec.build('Ledger', rebuilt(intent, lambda v: (v['state'].update(verification=ref), v['wal'].update(next=1))))
        with self.assertRaises(codec.Refused):
            reducer.commit(pending.raw, routes.r)
        outcome = reducer.classify_failure(pending.raw, routes.r, generation=h('f'), transaction=h('ft'), wal_id=h('fw'),
                                           holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED))
        self.assertIs(type(outcome), reducer.PublishedIntent)
        value = outcome.ledger.value()['state']
        self.assertEqual((value['owner'], value['release'], value['phase'], value['blocked']), ('unowned', 'forbidden', 'blocked', 'manual'))

    def test_invalid_closure_fences_and_leaves_the_ledger(self):
        world = World()
        broken = copy.deepcopy(world.resolver)
        del broken.data[world.pending['sha256']]
        outcome = reducer.classify_failure(world.reconcile().raw, broken, generation=h('f'), transaction=h('ft'), wal_id=h('fw'),
                                           holds=copy.deepcopy(HELD), observed=copy.deepcopy(OBSERVED))
        self.assertIs(type(outcome), reducer.Fence)
        self.assertTrue(outcome.reason)


if __name__ == '__main__':
    unittest.main()
