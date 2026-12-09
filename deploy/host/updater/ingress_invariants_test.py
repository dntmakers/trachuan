import copy
import json
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_deployment as deployment_refs
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_reducer_test import ACTIVATE, TAKEOVER, Routes, changed, close
from .ingress_vectors import ADMITTED, HELD, PIN_C, PIN_M, RESERVED, canonical, deployment, digest, fixture, h, state


INIT = reducer.InitializationChecks(ledger_absent=True, independent_authority=True)


def rebuilt(record, update):
    value = record.value()
    update(value)
    if value['wal'] is not None:
        value['wal']['after'] = digest(value['state'])
    return value


def complete(record, resolver):
    while record.value()['wal']['next'] < len(record.value()['wal']['steps']):
        record = reducer.advance(record.raw, resolver)
    return record


class UnresolvedRootTest(unittest.TestCase):
    def test_takeover_cannot_park_a_root_in_retain_and_drop_it(self):
        routes = Routes()
        root = routes.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=None,
                                                                         after=routes.r.put(b'r1'))]))
        source, intent = routes.takeover()
        source = codec.build('Ledger', rebuilt(source, lambda v: v['state'].update(roots=[root])))

        def park(value):
            value['state']['roots'] = []
            value['wal'].update(before=source.sha256, next=2)
            value['wal']['retain']['roots'] = [root]
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', rebuilt(intent, park))

    def test_non_discharge_wal_roots_must_stay_unresolved(self):
        for name in ('ledger-wal-close-failure', 'ledger-wal-verify-steady', 'ledger-wal-repair-reconcile', 'ledger-wal-transfer-recovery'):
            value = fixture(name)
            with self.subTest(name=name):
                codec.build('Ledger', value)
                value['wal']['retain']['roots'] = [h('parked')]
                value['wal']['after'] = digest(value['state'])
                with self.assertRaises(codec.Invalid):
                    codec.build('Ledger', value)
                value = fixture(name)
                value['state']['roots'] = [r for r in value['state']['roots'] if r not in {s.get('root') for s in value['wal']['steps']}]
                if any(s['kind'] == 'work' for s in value['wal']['steps']):
                    value['wal']['after'] = digest(value['state'])
                    with self.assertRaises(codec.Invalid):
                        codec.build('Ledger', value)


class AdmissionTest(unittest.TestCase):
    def test_held_blocked_and_verified_cannot_carry_forged_admission(self):
        for phase, admission in (('held', ADMITTED), ('blocked', RESERVED), ('verified', ADMITTED)):
            value = state(phase)
            value.update(admission=copy.deepcopy(admission))
            value['episode']['attempts'] = 1
            if phase == 'verified':
                value['verification'] = dict(sha256=h('v'), bytes=1)
            with self.subTest(phase=phase):
                with self.assertRaises(codec.Invalid):
                    codec.build('Ledger', dict(version=1, state=value, wal=None))

    def test_takeover_cannot_mint_admission(self):
        routes = Routes()
        _, intent = routes.takeover()
        for admission in (dict(ADMITTED, authority=dict(kind='resume', verification=h('rebound'))),
                          dict(RESERVED, authority=dict(kind='resume', verification=h('rebound')))):
            def mint(value, admission=admission):
                value['state']['admission'] = copy.deepcopy(admission)
                value['state']['episode']['attempts'] = 1
                value['wal']['next'] = 2
            with self.subTest(kind=admission['kind']):
                with self.assertRaises(codec.Invalid):
                    codec.build('Ledger', rebuilt(intent, mint))


class InitializationTest(unittest.TestCase):
    def test_owned_initialization_needs_clear_paths_and_authority(self):
        routes = Routes()
        for observed in (dict(marker=None, canonical=PIN_C), dict(marker=None, canonical=None)):
            with self.assertRaises(codec.Invalid):
                reducer.initial_close(state('held', 'steady'), routes.r, wal_id=h('init'), cause='failure', observed=observed, checks=INIT)
        with self.assertRaises(codec.Refused):
            reducer.initial_close(state('held', 'unowned'), routes.r, wal_id=h('init'), cause='failure',
                                  observed=dict(marker=None, canonical=None), checks=None)
        legacy = reducer.initial_close(state('held', 'unowned'), routes.r, wal_id=h('legacy'), cause='failure',
                                       observed=dict(marker=PIN_M, canonical=PIN_C), checks=INIT).ledger
        reducer.validate_publish(None, legacy, routes.r, INIT)
        self.assertEqual(reducer.commit(complete(legacy, routes.r).raw, routes.r).value()['state']['owner'], 'unowned')
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(None, legacy, routes.r)
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(ledger(state()), legacy, routes.r, INIT)


class StepAuthorityTest(unittest.TestCase):
    def test_advance_refuses_unauthorized_step(self):
        routes = Routes()
        held = state()
        held['roots'] = sorted([mode.FORWARD, mode.INVERSE])
        forward = ledger(held, dict(kind='repair', detail=dict(action='reconcile'), steps=[dict(kind='work', root=mode.FORWARD, effect=0)]))
        with self.assertRaises(codec.Refused):
            reducer.advance(forward.raw, routes.r)

    def test_non_activate_mode_writes_must_be_exact_verify(self):
        routes = Routes()
        for after in (b'activate', b'activate \n', b'other\n'):
            other = routes.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='deploy-mode', before=None,
                                                                              after=routes.r.put(after))]))
            verify = state('verified')
            verify.update(roots=[other], verification=routes.r.put(dict(json.loads(routes.r.data[state_proof(routes)['sha256']]))))
            record = ledger(verify, dict(kind='verify', detail=dict(purpose='steady'), steps=[dict(kind='work', root=other, effect=0)]))
            with self.subTest(after=after):
                with self.assertRaises(codec.Refused):
                    reducer.authorized_step(record, routes.r)


def state_proof(routes):
    _, intent = routes.activate()
    return intent.value()['state']['verification']


class RecordBoundaryTest(unittest.TestCase):
    def test_source_hash_cannot_be_forged_and_attributes_cannot_be_deleted(self):
        value = json.loads(fixture_raw())
        with self.assertRaises(TypeError):
            codec.build('Ledger', value, source='not-a-hash')
        record = codec.build('Ledger', value)
        with self.assertRaises(AttributeError):
            del record.kind
        with self.assertRaisesRegex(TypeError, 'records come only'):
            codec.Record(object(), 'Ledger', value, None)


def fixture_raw():
    return canonical(fixture('ledger-unowned-blocked'))


class TargetShapeTest(unittest.TestCase):
    def test_manual_clear_target_and_pins(self):
        value = fixture('ledger-wal-clear-manual')
        value['wal']['steps'][0]['after'] = PIN_M
        value['wal']['steps'][2]['before'] = PIN_C
        value['state']['blocked'] = 'quarantine'
        value['state']['holds'] = copy.deepcopy(HELD)
        value['wal']['after'] = digest(value['state'])
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', value)
        for field, bad in (('blocked', 'quarantine'), ('holds', copy.deepcopy(HELD))):
            value = fixture('ledger-wal-clear-manual')
            value['state'][field] = bad
            value['wal']['after'] = digest(value['state'])
            with self.subTest(field=field):
                with self.assertRaises(codec.Invalid):
                    codec.build('Ledger', value)
        value = fixture('ledger-wal-clear-manual')
        value['wal']['steps'][2]['before'] = PIN_M
        value['wal']['after'] = digest(value['state'])
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', value)

    def test_transfer_target_phase(self):
        value = fixture('ledger-wal-transfer-takeover')
        value['state'].update(phase='blocked', blocked='manual')
        value['wal']['after'] = digest(value['state'])
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', value)


class IdentityTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def test_activate_keeps_generation_and_takeover_mints(self):
        source, intent = self.routes.activate()
        old = source.value()['state']
        self.assertEqual((intent.value()['state']['generation'], intent.value()['state']['transaction']),
                         (old['generation'], old['transaction']))
        reducer.check_increase(source, intent, self.r, ACTIVATE)
        proof = json.loads(self.r.data[intent.value()['state']['verification']['sha256']])
        proof.update(generation=h('minted'), transaction=h('minted-tx'))
        ref = self.r.put(proof)
        minted = codec.build('Ledger', rebuilt(intent, lambda v: v['state'].update(generation=h('minted'), transaction=h('minted-tx'),
                                                                                   verification=ref)))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, minted, self.r, ACTIVATE)
        source, intent = self.routes.takeover()
        old = source.value()['state']
        proof = json.loads(self.r.data[intent.value()['state']['verification']['sha256']])
        proof.update(generation=old['generation'], transaction=old['transaction'])
        ref = self.r.put(proof)
        kept = codec.build('Ledger', rebuilt(intent, lambda v: v['state'].update(generation=old['generation'],
                                                                                 transaction=old['transaction'], verification=ref)))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, kept, self.r, TAKEOVER)

    def test_source_proof_must_bind_source_identity(self):
        source, intent = self.routes.takeover()
        proof = json.loads(self.r.data[source.value()['state']['verification']['sha256']])
        proof['generation'] = h('unrelated')
        ref = self.r.put(proof)
        source = codec.build('Ledger', rebuilt(source, lambda v: v['state'].update(verification=ref)))
        intent = codec.build('Ledger', rebuilt(intent, lambda v: (v['wal'].update(before=source.sha256),
                                                                   v['wal']['detail'].update(verification=ref))))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, intent, self.r, TAKEOVER)
        source, intent = self.routes.activate()
        unbound = changed(source, lambda v: v['state']['admission']['authority'].update(verification=h('other')))
        intent = codec.build('Ledger', rebuilt(intent, lambda v: (v['wal'].update(before=unbound.sha256),
                                                                   v['state']['admission']['authority'].update(verification=h('other')))))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(unbound, intent, self.r, ACTIVATE)

    def test_takeover_links_start_from_observed_source_pins(self):
        source, intent = self.routes.takeover()
        moved = codec.build('Ledger', rebuilt(intent, lambda v: v['wal']['steps'][0].update(before=PIN_C)))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, moved, self.r, TAKEOVER)

    def test_every_activate_or_takeover_commit_is_checked(self):
        source, intent = self.routes.activate()
        same = codec.build('Ledger', rebuilt(intent, lambda v: v['wal'].update(prior_release='automatic', next=1)))
        with self.assertRaises(codec.Refused):
            reducer.commit(same.raw, self.r)
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(source, same, self.r, ACTIVATE)


class WithdrawalTest(unittest.TestCase):
    def test_supersede_can_tighten_and_keeps_blocked(self):
        routes = Routes()
        current = ledger(state('held', 'steady'))
        intent = reducer.supersede(current.raw, routes.r, generation=h('g'), transaction=h('t'), wal_id=h('w'), cause='assertion',
                                   owner='unowned', holds=copy.deepcopy(HELD), observed=dict(marker=PIN_M, canonical=PIN_C),
                                   release='forbidden')
        self.assertEqual(reducer.effective_release(intent.ledger), 'forbidden')
        with self.assertRaises(codec.Invalid):
            close(current, routes.r, 'loosen', owner='unowned')
        blocked = state('held', 'unowned')
        blocked.update(phase='blocked', blocked='quarantine')
        blocked['episode'].update(attempts=3, known=False)
        result = close(ledger(blocked), routes.r, 'quarantined').ledger.value()['state']
        self.assertEqual((result['phase'], result['blocked']), ('blocked', 'quarantine'))


class SnapshotAndCorpusTest(unittest.TestCase):
    def test_boolean_snapshot_version_is_invalid(self):
        raw = canonical(deployment(h('active'))).replace(b'"version":1', b'"version":true')
        with self.assertRaises(codec.Invalid):
            deployment_refs.artifacts(raw)


if __name__ == '__main__':
    unittest.main()
