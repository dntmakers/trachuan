import copy
import json
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_reducer_test import Routes
from .ingress_vectors import PIN_C, PIN_M, digest, fixture, h, pin, state


CLAIM = dict(version=1, nonce=h('claim'), manifest=h('candidate'), marker=PIN_M, canonical=PIN_C)
CLEAR = dict(marker=None, canonical=None)
CANDIDATE = h('candidate')


def projection(manifest=CANDIDATE, mode='enabled'):
    return codec.build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode=mode, selection=h('s'),
                                                   manifest=manifest, helper=h('helper'), updater=h('updater'), floor='101'))


def checks(**changes):
    values = dict(ledger_absent=True, projection=projection(), claim=codec.build('EnableClaim', CLAIM), witnesses_linked=True,
                  deploy_mode=b'activate\n', candidate=CANDIDATE)
    values.update(changes)
    return reducer.EnablementChecks(**values)


def target(release='automatic'):
    value = state('held', 'activation')
    value['release'] = release
    return value


class EnableClaimTest(unittest.TestCase):
    def test_round_trip_is_canonical(self):
        record = codec.build('EnableClaim', CLAIM)
        self.assertEqual(codec.decode('EnableClaim', record.raw).value(), CLAIM)
        self.assertEqual(codec.decode('EnableClaim', json.dumps(CLAIM, indent=2).encode()).raw, record.raw)

    def test_rejections(self):
        raws = [json.dumps(dict(CLAIM, extra=1)).encode(), json.dumps(dict(CLAIM, version=True)).encode(),
                json.dumps(dict(CLAIM, marker=dict(PIN_M, dev=1))).encode(),
                json.dumps(dict(CLAIM, marker=dict(PIN_M, dev='01'))).encode(),
                json.dumps(dict(CLAIM, canonical=dict(PIN_C, ino='0'))).encode(),
                json.dumps(dict(CLAIM, canonical=dict(dev='1', ino='11'))).encode(),
                json.dumps(CLAIM).encode() + b' ' * 4096, b'{"version":1,"version":1}']
        for raw in raws:
            with self.subTest(raw=raw[:60]):
                with self.assertRaises(codec.Invalid):
                    codec.decode('EnableClaim', raw)


class EnablementCloseTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r

    def close(self, value=None, **changes):
        return reducer.enablement_close(value or target(), self.r, wal_id=h('enable'), observed=CLEAR, checks=checks(**changes))

    def test_valid_claim_owns_first_initialization_held_only(self):
        intent = self.close()
        value = intent.ledger.value()
        self.assertEqual(value['wal']['detail'], dict(cause='enablement', claim=h('claim')))
        self.assertEqual((value['state']['owner'], value['state']['release'], value['state']['phase']), ('activation', 'automatic', 'held'))
        self.assertEqual(reducer.effective_release(intent.ledger), 'forbidden')
        recovery = self.close(candidate=None, journal=dict(target=CANDIDATE, previous=h('prev'), status='started', step='preparing'))
        self.assertEqual(recovery.ledger.value()['state']['owner'], 'activation')
        operator = self.close(target('operator'), deploy_mode=b'verify\n')
        self.assertEqual(operator.ledger.value()['state']['release'], 'operator')
        self.close(target('operator'), deploy_mode=None)

    def test_refused_preconditions(self):
        cases = dict(ledger_present=dict(ledger_absent=False), manifest=dict(projection=projection(h('other'))),
                     not_enabled=dict(projection=projection(mode='blocked')),
                     claim_nonce=dict(claim=codec.build('EnableClaim', dict(CLAIM, nonce=h('other')))),
                     unlinked=dict(witnesses_linked=False), candidate=dict(candidate=h('other')),
                     recovery_status=dict(candidate=None, journal=dict(target=CANDIDATE, previous=h('prev'), status='recovering', step='preparing')),
                     recovery_step=dict(candidate=None, journal=dict(target=CANDIDATE, previous=h('prev'), status='started', step='started')),
                     recovery_target=dict(candidate=None, journal=dict(target=h('other'), previous=h('prev'), status='started', step='preparing')),
                     both_cases=dict(journal=dict(target=CANDIDATE, previous=h('prev'), status='started', step='preparing')),
                     verify_grant=dict(deploy_mode=b'verify\n'), unknown_grant=dict(deploy_mode=None),
                     sloppy_mode=dict(deploy_mode=b'activate'))
        for name, change in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(codec.Refused):
                    if name == 'claim_nonce':
                        intent = self.close()
                        reducer.validate_publish(None, intent.ledger, self.r, checks(**change))
                    else:
                        self.close(**change)
        intent = self.close()
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(None, intent.ledger, self.r, reducer.InitializationChecks(True, True))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(codec.build('Ledger', dict(version=1, state=state(), wal=None)), intent.ledger, self.r, checks())

    def test_claimed_inodes_are_the_held_witnesses(self):
        other = copy.deepcopy(target())
        other['holds']['marker'] = pin('unclaimed-marker', 12)
        self.r.add_pins(other['holds']['marker'])
        with self.assertRaises(codec.Refused):
            self.close(other)

    def test_cause_only_on_first_initialization(self):
        value = fixture('ledger-wal-close-failure')
        value['wal']['detail'] = dict(cause='enablement', claim=h('claim'))
        value['state'].update(owner='activation')
        value['wal']['after'] = digest(value['state'])
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', value)
        plain = target()
        with self.assertRaises(codec.Invalid):
            reducer.initial_close(plain, self.r, wal_id=h('w'), cause='assertion', observed=CLEAR, checks=reducer.InitializationChecks(True, True))

    def test_pending_enablement_commits_after_crash_without_source(self):
        disk = self.close().ledger.raw
        record = reducer.advance(reducer.advance(disk, self.r).raw, self.r)
        committed = reducer.commit(record.raw, self.r)
        self.assertEqual((committed.value()['wal'], committed.value()['state']['release']), (None, 'automatic'))


if __name__ == '__main__':
    unittest.main()
