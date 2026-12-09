import copy
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .ingress_alias_groups_test import Chains
from .ingress_closure_test import World, ledger
from .ingress_table_space import Builders, Env, intent
from .ingress_vectors import digest, h, state


NOT_ACCOUNTED = 'discharge names a root that is not accounted for'
NOT_COMMITTED = 'committed bytes do not commit to the discharge source'
VERIFY, ACTIVATE = mode.objects_refs()['verify'], mode.objects_refs()['activate']


def named(source, roots):
    value = source.value()
    target = dict(value['state'], roots=sorted(set(value['state']['roots']) - set(roots)))
    wal = dict(id=h('discharge'), kind='discharge', before=source.source_sha256, after=digest(target),
               prior_release=reducer.committed_release(source), detail=dict(roots=sorted(roots)), steps=[], next=0,
               retain=dict(roots=sorted(roots), objects=[], pins=[]))
    return codec.build('Ledger', dict(version=1, state=target, wal=wal))


class DischargeAccountingTest(unittest.TestCase):
    def setUp(self):
        self.c = Chains()
        self.r = self.c.r
        c = self.c
        self.unit = dict(kind='unit', action='reset-caddy', gate=c.gate)
        self.other_gate = dict(c.gate, manifest=h('m2'))
        self.signed = [dict(kind='install', gate=self.other_gate), dict(kind='unit', action='reload-manager', gate=self.other_gate),
                       dict(kind='unit', action='reset-caddy', gate=self.other_gate)]

    def publish(self, source, roots, observed, committed=None):
        return reducer.validate_publish(source, named(source, roots), self.r, reducer.DischargeChecks(observed, committed))

    def verdicts(self, source, roots, cases, committed=None):
        for observed, expected in cases:
            with self.subTest(observed=observed, roots=roots):
                if expected:
                    published = self.publish(source, roots, observed, committed)
                    self.assertFalse(set(roots) & set(published.ledger.value()['state']['roots']))
                    continue
                with self.assertRaises(codec.Refused) as raised:
                    self.publish(source, roots, observed, committed)
                self.assertEqual(str(raised.exception), NOT_ACCOUNTED)

    def completed(self, kept, effects, action='reconcile'):
        root = self.c.root(*effects)
        value = state()
        value['roots'] = sorted(set(kept) | {root})
        wal = dict(id=h('work-' + action), kind='repair', before=h('older'), after=digest(value), prior_release='automatic',
                   detail=dict(action=action), steps=[dict(kind='work', root=root, effect=index) for index in range(len(effects))],
                   next=len(effects), retain=dict(roots=[], objects=[], pins=[]))
        pending = codec.build('Ledger', dict(version=1, state=value, wal=wal))
        return root, pending.raw, reducer.commit(pending.raw, self.r).ledger

    def test_a_file_or_secrets_effect_alone_is_accounted_at_its_before_or_after(self):
        c = self.c
        changed = c.root(dict(kind='file', target='state', before=c.s1, after=c.s2))
        created = c.root(dict(kind='file', target='state', before=None, after=c.s1))
        secret = c.root(c.e1)
        other = c.r.put(b'other\n')
        self.verdicts(c.committed(changed), [changed], (({'state': c.s2}, True), ({'state': c.s1}, True), ({'state': other}, False),
                                                       ({'state': None}, False), ({}, False), ({'contracts': c.s2}, False)))
        self.verdicts(c.committed(created), [created], (({'state': None}, True), ({'state': c.s1}, True), ({'state': c.s2}, False)))
        self.verdicts(c.committed(secret), [secret], (({'public-secrets': c.one}, True), ({'public-secrets': c.two}, True),
                                                     ({'public-secrets': c.p2}, False), ({'public-secrets': None}, False)))

    def test_the_mode_pair_is_accounted_only_at_verify(self):
        source = self.c.committed(mode.FORWARD, mode.INVERSE)
        self.verdicts(source, [mode.FORWARD, mode.INVERSE], (({'deploy-mode': VERIFY}, True), ({'deploy-mode': ACTIVATE}, False),
                                                             ({'deploy-mode': None}, False), ({}, False)))

    def test_a_chain_is_accounted_at_its_head_after_and_discharges_whole(self):
        c = self.c
        older, newer = c.root(c.e1), c.root(c.e2)
        source = c.committed(older, newer)
        self.verdicts(source, [older, newer], (({'public-secrets': c.three}, True), ({'public-secrets': c.p2}, False),
                                               ({'public-secrets': c.p3}, False), ({'public-secrets': c.two}, False),
                                               ({'public-secrets': c.one}, False)))
        for split in ([older], [newer]):
            self.verdicts(source, split, (({'public-secrets': c.three}, False),))

    def test_a_shared_mutation_discharges_every_root_that_carries_it(self):
        c = self.c
        effect = dict(kind='file', target='state', before=c.s1, after=c.s2)
        first, second = c.root(effect), c.root(effect, self.unit)
        _, pending, source = self.completed([first], [effect, self.unit])
        self.verdicts(source, [first], (({'state': c.s2}, False),), pending)
        self.verdicts(source, [first, second], (({'state': c.s2}, True),), pending)

    def test_unit_and_install_roots_need_the_commit_that_completed_them(self):
        for effects in ([self.unit], [dict(kind='install', gate=self.c.gate)],
                        [dict(kind='file', target='state', before=None, after=self.c.s1), self.unit]):
            root, pending, source = self.completed([], effects)
            observed = {'state': self.c.s1}
            with self.subTest(effects=[item['kind'] for item in effects]):
                self.verdicts(source, [root], ((observed, True),), pending)
                self.verdicts(source, [root], ((observed, False),))
                _, other, _ = self.completed([], [dict(kind='install', gate=self.other_gate)])
                with self.assertRaises(codec.Refused) as raised:
                    self.publish(source, [root], observed, other)
                self.assertEqual(str(raised.exception), NOT_COMMITTED)
                with self.assertRaises(codec.Refused) as raised:
                    self.publish(source, [root], observed, source.raw)
                self.assertEqual(str(raised.exception), NOT_COMMITTED)

    def test_a_completed_signed_install_root_discharges_older_unit_and_install_roots(self):
        older_unit, older_install = self.c.root(self.unit), self.c.root(dict(kind='install', gate=self.c.gate))
        signed, pending, source = self.completed([older_unit, older_install], self.signed, 'signed-install')
        self.verdicts(source, [signed, older_unit, older_install], (({}, True),), pending)
        self.verdicts(source, [signed], (({}, True),), pending)
        self.verdicts(source, [older_unit], (({}, False),), pending)
        self.verdicts(source, [signed, older_unit], (({}, False),))
        mixed = [self.signed[0], self.signed[1], dict(self.signed[2], gate=self.c.gate)]
        for effects, action in ((self.signed, 'reconcile'), ([self.signed[1], self.signed[0], self.signed[2]], 'signed-install'),
                                (mixed, 'signed-install'), (self.signed[:2], 'signed-install')):
            root, pending, source = self.completed([older_unit], effects, action)
            with self.subTest(action=action, effects=[(item['kind'], item.get('action')) for item in effects]):
                self.verdicts(source, [root], (({}, True),), pending)
                self.verdicts(source, [root, older_unit], (({}, False),), pending)

    def test_quarantine_and_foreign_roots_are_never_accounted_by_observation(self):
        world = World()
        self.r = world.resolver
        source = ledger(dict(state(), roots=[world.quarantine]))
        self.verdicts(source, [world.quarantine], (({}, False),))
        self.r = self.c.r
        c = self.c
        kept, stranger = c.root(dict(kind='file', target='state', before=None, after=c.s1)), c.root(c.e1)
        self.verdicts(c.committed(kept), [stranger], (({'public-secrets': c.one}, False),))

    def test_missing_or_malformed_checks_refuse(self):
        c = self.c
        root = c.root(dict(kind='file', target='state', before=None, after=c.s1))
        source = c.committed(root)
        for checks in (None, reducer.ActivateChecks(*[True] * 5), reducer.DischargeChecks([('state', None)], None),
                       reducer.DischargeChecks({'state': None}, 'text')):
            with self.subTest(checks=checks):
                with self.assertRaises(codec.Refused):
                    reducer.validate_publish(source, named(source, [root]), self.r, checks)

    def test_builder_discharges_exactly_the_accounted_closure(self):
        c = self.c
        state_root = c.root(dict(kind='file', target='state', before=c.s1, after=c.s2))
        older, newer = c.root(c.e1), c.root(c.e2)
        source = c.committed(state_root, older, newer, mode.FORWARD, mode.INVERSE)
        cases = (({'state': c.s2, 'public-secrets': c.p3, 'deploy-mode': ACTIVATE}, [state_root]),
                 ({'state': c.s1, 'public-secrets': c.three, 'deploy-mode': VERIFY}, [state_root, older, newer, mode.FORWARD, mode.INVERSE]),
                 ({'public-secrets': c.three}, [older, newer]), ({'deploy-mode': VERIFY}, [mode.FORWARD, mode.INVERSE]), ({}, None))
        for observed, expected in cases:
            with self.subTest(observed=observed):
                published = reducer.discharge(source.raw, self.r, wal_id=h('d'), observed=observed)
                if expected is None:
                    self.assertIsNone(published)
                    continue
                value = published.ledger.value()
                self.assertEqual(value['wal']['detail']['roots'], sorted(expected))
                self.assertEqual(set(value['state']['roots']), set(source.value()['state']['roots']) - set(expected))
                self.assertEqual(value['wal']['before'], source.sha256)
        signed, pending, source = self.completed([c.root(self.unit), state_root], self.signed, 'signed-install')
        published = reducer.discharge(source.raw, self.r, wal_id=h('d'), observed={}, committed=pending)
        self.assertEqual(published.ledger.value()['wal']['detail']['roots'], sorted([signed, c.root(self.unit)]))
        self.assertIsNone(reducer.discharge(source.raw, self.r, wal_id=h('d'), observed={}))
        with self.assertRaises(codec.Refused):
            reducer.discharge(pending, self.r, wal_id=h('d'), observed={})


class JournalOverOlderStateTest(unittest.TestCase):
    def test_a_journal_transfer_waits_for_the_discharge_of_the_older_state_root(self):
        env = Env()
        builders = Builders(env)
        older = env.root
        body = codec.decode('WorkRoot', env.r.data[older]).value()
        self.assertEqual([(item['kind'], item['target']) for item in body['effects']], [('file', 'state')])
        source = ledger(dict(state(), roots=[older]))
        new, kind, detail, steps, retain, checks, _ = builders.journal(source, source.value()['state'], True)
        with self.assertRaises(codec.Invalid) as raised:
            reducer.validate_publish(source, intent(source, new, kind, detail, steps, retain), env.r, checks)
        self.assertEqual(str(raised.exception), 'state has more than one unresolved mutation')
        same = env.r.root(dict(version=1, kind='work', effects=[dict(body['effects'][0], before=env.snapshot, after=env.snapshot),
                                                               dict(kind='install', gate=copy.deepcopy(env.routes.world.gate))]))
        repeat = ledger(dict(state(), roots=[same]))
        new, kind, detail, steps, retain, checks, _ = builders.journal(repeat, repeat.value()['state'], True)
        with self.assertRaises(codec.Refused) as raised:
            reducer.validate_publish(repeat, intent(repeat, new, kind, detail, steps, retain), env.r, checks)
        self.assertEqual(str(raised.exception), 'a journal transfer waits for the discharge of the older state root')
        cleared = reducer.discharge(source.raw, env.r, wal_id=h('d'), observed={'state': body['effects'][0]['before']})
        committed = reducer.commit(cleared.ledger.raw, env.r).ledger
        self.assertEqual(committed.value()['state']['roots'], [])
        new, kind, detail, steps, retain, checks, _ = builders.journal(committed, committed.value()['state'], True)
        published = reducer.validate_publish(committed, intent(committed, new, kind, detail, steps, retain), env.r, checks)
        self.assertEqual(published.ledger.value()['wal']['detail']['route'], 'recovery')
        self.assertTrue(closure.live_refs(published.ledger, env.r).groups)


if __name__ == '__main__':
    unittest.main()
