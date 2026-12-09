import copy
import hashlib
import json
import unittest

from . import deploy_ingress_codec as codec
from .ingress_vectors import HELD, PIN_C, PIN_M, PIN_X, STEPS_CLOSE, digest, fixture, fixtures, h, state


VALID = b'{"state":{"admission":null,"blocked":"manual","episode":{"attempts":0,"id":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","known":true},"generation":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","holds":{"kind":"none"},"owner":"unowned","phase":"blocked","refusal":null,"release":"forbidden","roots":[],"stability":null,"transaction":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","verification":null},"version":1,"wal":null}\n'


def rejects(test, value):
    if 'wal' in value and value['wal'] is not None:
        value['wal']['after'] = digest(value['state'])
    with test.assertRaises(codec.Invalid):
        codec.build('Ledger', value)


class RecordTest(unittest.TestCase):
    def test_frozen_wire_shapes_validate(self):
        vectors = fixtures()
        self.assertEqual(len(vectors), 281)
        for vector in vectors:
            with self.subTest(name=vector['name']):
                if vector['type'] == 'CapabilitySelection':
                    vector['value']['updater'] = 'e' * 64
                codec.validate(vector['type'], vector['value'])

    def test_blocked_literal_round_trips_canonically(self):
        record = codec.decode_ledger(VALID)
        self.assertEqual(codec.encode_ledger(record), VALID)
        self.assertEqual(record.sha256, hashlib.sha256(VALID).hexdigest())
        self.assertEqual(record.source_sha256, record.sha256)

    def test_noncanonical_input_keeps_source_hash(self):
        raw = json.dumps(json.loads(VALID), indent=1).encode()
        record = codec.decode_ledger(raw)
        self.assertEqual(record.raw, VALID)
        self.assertEqual(record.source_sha256, hashlib.sha256(raw).hexdigest())
        self.assertNotEqual(record.source_sha256, record.sha256)

    def test_record_cannot_be_forged_or_mutated(self):
        with self.assertRaises(TypeError):
            codec.Record(object(), 'Ledger', {}, None)
        record = codec.decode_ledger(VALID)
        value = record.value()
        value['state']['release'] = 'automatic'
        self.assertEqual(record.value()['state']['release'], 'forbidden')
        with self.assertRaises(AttributeError):
            record.kind = 'Permit'
        with self.assertRaises(codec.Invalid):
            codec.encode_ledger(json.loads(VALID))

    def test_decode_rejects_bounds_duplicates_and_invalid_numbers(self):
        for raw in (VALID.replace(b'"version":1,', b'"version":1,"version":1,'),
                    VALID.replace(b'"version":1', b'"version":true'),
                    VALID.replace(b'"attempts":0', b'"attempts":false'),
                    VALID.replace(b'"attempts":0', b'"attempts":0.0'),
                    VALID.replace(b'"attempts":0', b'"attempts":NaN'),
                    b'\xff', b'', b' ' * 16385, b'{"state":null,"version":1,"wal":null}'):
            with self.subTest(raw=raw[:40]):
                with self.assertRaises(codec.Invalid):
                    codec.decode_ledger(raw)
        with self.assertRaises(codec.Invalid):
            codec.decode('Ledger', b'[' * 40 + b']' * 40)
        with self.assertRaises(codec.Invalid):
            codec.decode('Unknown', VALID)

    def test_rejects_unknown_field_and_invalid_state(self):
        for key, value in (('unknown', 1), ('phase', 'opening')):
            changed = json.loads(VALID)
            changed['state'][key] = value
            with self.subTest(key=key):
                with self.assertRaises(codec.Invalid):
                    codec.decode_ledger(json.dumps(changed).encode())

    def test_projection_records_have_four_kib_bound(self):
        value = fixture('runtime-permit')
        record = codec.build('Permit', value)
        self.assertEqual(codec.decode('Permit', record.raw).value(), value)
        with self.assertRaises(codec.Invalid):
            codec.decode('Permit', record.raw + b' ' * 4096)

    def test_hold_marker_pin_must_bind_exact_marker_bytes(self):
        ledger = fixture('ledger-steady-held')
        ledger['state']['holds']['marker']['sha256'] = 'd' * 64
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', ledger)

    def test_capability_requires_updater_digest(self):
        value = fixture('capability-enabled')
        with self.assertRaises(codec.Invalid):
            codec.validate('CapabilitySelection', value)
        value['updater'] = 'e' * 64
        codec.validate('CapabilitySelection', value)


class WalOrderTest(unittest.TestCase):
    def test_initial_close_allows_null_before_only_with_forbidden_frontier(self):
        ledger = fixture('ledger-wal-close-assertion')
        ledger['wal'].update(before=None, prior_release='forbidden')
        rejects(self, copy.deepcopy(ledger))
        ledger['state'].update(owner='unowned', release='forbidden')
        ledger['wal']['after'] = digest(ledger['state'])
        self.assertIsNone(codec.build('Ledger', ledger).value()['wal']['before'])
        ledger['wal']['prior_release'] = 'automatic'
        rejects(self, ledger)
        verify = fixture('ledger-wal-verify-steady')
        verify['wal'].update(before=None, prior_release='forbidden')
        verify['state']['release'] = 'forbidden'
        verify['state']['owner'] = 'unowned'
        rejects(self, verify)

    def test_close_links_marker_then_canonical_to_held_target(self):
        base = fixture('ledger-wal-close-failure')
        for steps in (list(reversed(STEPS_CLOSE)), STEPS_CLOSE[:1], STEPS_CLOSE + [dict(kind='unlink-hold', target='canonical', before=PIN_C)]):
            ledger = copy.deepcopy(base)
            ledger['wal']['steps'] = copy.deepcopy(steps)
            rejects(self, ledger)
        ledger = copy.deepcopy(base)
        ledger['wal']['steps'][1]['after'] = PIN_M
        rejects(self, ledger)
        for field, value in (('admission', fixture('admission-reserved-automatic')), ('verification', {'sha256': h('v'), 'bytes': 1}),
                             ('phase', 'verified')):
            ledger = copy.deepcopy(base)
            ledger['state'][field] = value
            rejects(self, ledger)
        ledger = copy.deepcopy(base)
        ledger['state'].update(phase='blocked', blocked='budget')
        codec.build('Ledger', dict(ledger, wal=dict(ledger['wal'], after=digest(ledger['state']))))

    def test_clear_pins_match_cleared_holds(self):
        ledger = fixture('ledger-wal-clear-owned')
        ledger['wal']['steps'][1]['before'] = PIN_M
        rejects(self, ledger)
        ledger = fixture('ledger-wal-clear-owned')
        ledger['state']['phase'] = 'opening'
        rejects(self, ledger)
        ledger = fixture('ledger-wal-clear-manual')
        ledger['state'].update(owner='steady', release='automatic')
        rejects(self, ledger)

    def test_transfer_step_shapes(self):
        recovery = fixture('ledger-wal-transfer-recovery')
        work, marker, canonical = recovery['wal']['steps']
        for steps in ([marker, canonical], [marker, work, canonical], [work, canonical, marker], [work, marker]):
            ledger = copy.deepcopy(recovery)
            ledger['wal']['steps'] = copy.deepcopy(steps)
            rejects(self, ledger)
        takeover = fixture('ledger-wal-transfer-takeover')
        takeover['wal']['steps'].insert(0, copy.deepcopy(work))
        rejects(self, takeover)
        activate = fixture('ledger-wal-transfer-activate')
        for steps in ([], [work, work], [marker]):
            ledger = copy.deepcopy(activate)
            ledger['wal']['steps'] = copy.deepcopy(steps)
            rejects(self, ledger)
        activate['wal']['steps'][0]['effect'] = 1
        rejects(self, activate)

    def test_verify_repair_and_admission_phase_shapes(self):
        verify = fixture('ledger-wal-verify-steady')
        verify['wal']['steps'] = [dict(kind='quarantine', root=h('q'))]
        rejects(self, verify)
        verify = fixture('ledger-wal-verify-steady')
        verify['state']['phase'] = 'held'
        verify['state']['verification'] = None
        rejects(self, verify)
        quarantine = fixture('ledger-wal-repair-quarantine')
        quarantine['wal']['steps'] = [dict(kind='work', root=h('w'), effect=0)]
        rejects(self, quarantine)
        reconcile = fixture('ledger-wal-repair-reconcile')
        reconcile['wal']['steps'] = [dict(kind='quarantine', root=h('q'))]
        rejects(self, reconcile)
        for name, phase in (('ledger-wal-launch', 'open'), ('ledger-wal-bind', 'open'), ('ledger-wal-admit', 'opening'),
                            ('ledger-wal-reserve-automatic', 'held'), ('ledger-wal-health', 'held')):
            ledger = fixture(name)
            ledger['state']['phase'] = phase
            with self.subTest(name=name):
                rejects(self, ledger)
        reserve = fixture('ledger-wal-reserve-automatic')
        reserve['wal']['detail']['authority'] = dict(kind='resume', verification=h('other'))
        rejects(self, reserve)

    def test_discharge_roots_are_retained_and_removed_from_state(self):
        ledger = fixture('ledger-wal-discharge')
        root = ledger['wal']['detail']['roots'][0]
        ledger['wal']['retain']['roots'] = []
        rejects(self, ledger)
        ledger = fixture('ledger-wal-discharge')
        ledger['state']['roots'] = [root]
        rejects(self, ledger)
        ledger = fixture('ledger-wal-discharge')
        ledger['wal']['detail']['roots'] = []
        rejects(self, ledger)

    def test_wal_shape_alone_checks_step_kinds(self):
        wal = fixture('wal-clear-owned')
        wal['steps'] = list(reversed(wal['steps']))
        with self.assertRaises(codec.Invalid):
            codec.validate('WAL', wal)

    def test_all_fixture_ledgers_satisfy_order_rules(self):
        for vector in fixtures():
            if vector['type'] == 'Ledger':
                with self.subTest(name=vector['name']):
                    codec.build('Ledger', vector['value'])

    def test_generated_state_builder_is_valid(self):
        codec.build('Ledger', dict(version=1, state=state(), wal=None))
        held = state()
        self.assertEqual(held['holds'], HELD)
        self.assertEqual(PIN_X['bytes'], 9)


if __name__ == '__main__':
    unittest.main()
