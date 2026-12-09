import copy
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_vectors import PIN_C, PIN_M, MemoryResolver, canonical, deployment, digest, h, state


NAME, LAST = 'google_client_secret', '2026-12-07T00:00:00Z'
HEAD = 'only the newest secrets effect of a partition runs'


def snapshot(versions, pending=None, last=None, held=False):
    return canonical(dict(versions=versions, pending=pending or {}, last_success_at=last, held=held)) + b'\n'


class Chains:
    def __init__(self):
        r = self.r = MemoryResolver()
        r.add_pins(PIN_M, PIN_C)
        for data in mode.objects().values():
            r.put(data)
        self.one = r.put(snapshot({NAME: 1}))
        self.p2, self.two = r.put(snapshot({NAME: 1}, {NAME: 2}, held=True)), r.put(snapshot({NAME: 2}, last=LAST))
        self.p3, self.three = r.put(snapshot({NAME: 1}, {NAME: 3}, held=True)), r.put(snapshot({NAME: 3}, last=LAST))
        self.p4, self.four = r.put(snapshot({NAME: 1}, {NAME: 4}, held=True)), r.put(snapshot({NAME: 4}, last=LAST))
        self.e1 = self.secrets(self.one, self.p2, self.two)
        self.e2 = self.secrets(self.p2, self.p3, self.three)
        self.e3 = self.secrets(self.p3, self.p4, self.four)
        self.s1, self.s2 = r.put(deployment(h('s1'))), r.put(deployment(h('s2')))
        self.gate = dict(manifest=h('m'), bundle=h('b'), contracts=r.put({'contracts': 'receipt'}), floor='101')

    @staticmethod
    def secrets(before, pending, after, partition='public'):
        return dict(kind='secrets', partition=partition, before=before, pending=pending, after=after)

    def root(self, *effects):
        return self.r.root(dict(version=1, kind='work', effects=[copy.deepcopy(effect) for effect in effects]))

    def committed(self, *roots):
        value = state()
        value['roots'] = sorted(set(roots))
        return ledger(value)

    def conflicts(self):
        state_one = self.root(dict(kind='file', target='state', before=None, after=self.s1))
        state_two = self.root(dict(kind='file', target='state', before=None, after=self.s2))
        third_mode = self.root(dict(kind='file', target='deploy-mode', before=None, after=mode.objects_refs()['verify']))
        through_before = self.secrets(self.one, self.p3, self.three)
        through_after = self.secrets(self.two, self.p3, self.three)
        branch = self.secrets(self.p2, self.p4, self.four)
        loop_a, loop_b = self.secrets(self.one, self.p2, self.two), self.secrets(self.p2, self.one, self.three)
        mixed = self.root(dict(kind='file', target='public-secrets', before=None, after=self.one))
        both = self.root(dict(kind='file', target='state', before=None, after=self.s1), dict(kind='file', target='state', before=self.s1,
                                                                                               after=self.s2))
        return (('state', [state_one, state_two]), ('deploy-mode', [mode.FORWARD, mode.INVERSE, third_mode]),
                ('public-secrets', [self.root(self.e1), self.root(through_before)]),
                ('public-secrets', [self.root(self.e1), self.root(through_after)]),
                ('public-secrets', [self.root(self.e1), self.root(self.e2), self.root(branch)]),
                ('public-secrets', [self.root(loop_a), self.root(loop_b)]), ('public-secrets', [self.root(self.e1), mixed]),
                ('state', [both]))

    def repair(self, source, root, effects=1):
        value = source.value()
        target = dict(value['state'], roots=sorted(set(value['state']['roots']) | {root}))
        wal = dict(id=h('repair'), kind='repair', before=source.sha256, after=digest(target), prior_release=value['state']['release'],
                   detail=dict(action='reconcile'), steps=[dict(kind='work', root=root, effect=index) for index in range(effects)],
                   next=0, retain=dict(roots=[], objects=[], pins=[]))
        return codec.build('Ledger', dict(version=1, state=target, wal=wal))


class AliasGroupTest(unittest.TestCase):
    def setUp(self):
        self.c = Chains()
        self.r = self.c.r

    def invalid(self, record, alias):
        with self.assertRaises(codec.Invalid) as raised:
            closure.live_refs(record, self.r)
        self.assertEqual(str(raised.exception), '%s has more than one unresolved mutation' % alias)

    def test_conflicting_alias_groups_make_the_closure_invalid(self):
        c = self.c
        for alias, roots in c.conflicts():
            with self.subTest(alias=alias, roots=len(roots)):
                self.invalid(c.committed(*roots), alias)
        state_one, state_two = c.conflicts()[0][1]
        pending = ledger(state(), dict(kind='discharge', detail=dict(roots=[state_two]), steps=[],
                                       retain=dict(roots=[state_two], objects=[], pins=[])))
        value = pending.value()
        value['state']['roots'] = [state_one]
        value['wal']['after'] = digest(value['state'])
        self.invalid(codec.build('Ledger', value), 'state')

    def test_publication_refuses_every_conflicting_group(self):
        c = self.c
        for alias, roots in c.conflicts():
            with self.subTest(alias=alias, roots=len(roots)):
                source = c.committed(*roots[:-1])
                with self.assertRaises(codec.Invalid) as raised:
                    reducer.validate_publish(source, c.repair(source, roots[-1]), self.r)
                self.assertEqual(str(raised.exception), '%s has more than one unresolved mutation' % alias)

    def test_allowed_groups_and_effects_that_mutate_no_alias(self):
        c = self.c
        same = dict(kind='file', target='state', before=None, after=c.s1)
        unit = dict(kind='unit', action='reset-caddy', gate=c.gate)
        live = closure.live_refs(c.committed(c.root(same), c.root(same, unit), c.root(dict(kind='install', gate=c.gate)),
                                             mode.FORWARD, mode.INVERSE, c.root(c.e1), c.root(c.e3), c.root(c.e2)), self.r)
        found = {group.alias: (group.shape, group.members) for group in live.groups}
        self.assertEqual(found['state'], ('single', (same,)))
        self.assertEqual(found['public-secrets'], ('chain', (c.e1, c.e2, c.e3)))
        self.assertEqual(found['deploy-mode'][0], 'mode')
        self.assertEqual(set(found), {'state', 'public-secrets', 'deploy-mode'})
        self.assertEqual({group.alias: group.roots for group in live.groups}['state'], frozenset({c.root(same), c.root(same, unit)}))
        no_alias = closure.live_refs(c.committed(c.root(unit), c.root(dict(kind='install', gate=c.gate))), self.r)
        self.assertEqual(no_alias.groups, ())

    def test_a_chain_linked_through_pending_publishes_and_only_its_head_runs(self):
        c = self.c
        older, newer, newest = c.root(c.e1), c.root(c.e2), c.root(c.e3)
        source = c.committed(older)
        published = reducer.validate_publish(source, c.repair(source, newer), self.r)
        self.assertEqual(set(published.ledger.value()['state']['roots']), {older, newer})
        source = c.committed(older, newer, newest)
        for root in (older, newer):
            with self.subTest(root=root):
                with self.assertRaises(codec.Refused) as raised:
                    reducer.validate_publish(source, c.repair(source, root), self.r)
                self.assertEqual(str(raised.exception), HEAD)
                with self.assertRaises(codec.Refused) as raised:
                    reducer.authorized_step(c.repair(source, root), self.r)
                self.assertEqual(str(raised.exception), HEAD)
        reducer.validate_publish(source, c.repair(source, newest), self.r)
        self.assertEqual(reducer.authorized_step(c.repair(source, newest), self.r).effect, c.e3)


if __name__ == '__main__':
    unittest.main()
