import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .ingress_reducer_test import ACTIVATE, Routes, close
from .ingress_closure_test import ledger
from .ingress_discharge_test import named
from .ingress_vectors import h, state


class Crash(Exception):
    pass


class Machine:
    def __init__(self, resolver, durable, cut=None):
        self.r, self.durable, self.cut, self.count, self.writes = resolver, dict(durable), cut, 0, []

    def write(self, name, value):
        if self.cut is not None and self.count >= self.cut:
            raise Crash(name)
        self.count += 1
        self.durable[name] = value
        self.writes.append((name, value))

    def record(self):
        return codec.decode_ledger(self.durable['ledger'])

    def publish(self, intent):
        for data in intent.stage:
            self.r.put(data)
        self.write('ledger', intent.ledger.raw)

    def execute(self, record):
        step = reducer.authorized_step(record, self.r)
        if step.effect is not None:
            before, after = (self.r.data[step.effect[name]['sha256']] for name in ('before', 'after'))
            if self.durable['mode'] not in (before, after):
                raise codec.Refused('unexpected mode bytes')
            if self.durable['mode'] != after:
                self.write('mode', after)

    def run_activate(self, source, intent):
        reducer.validate_publish(source, intent, self.r, ACTIVATE)
        self.write('ledger', intent.raw)
        self.execute(self.record())
        self.write('ledger', reducer.advance(self.durable['ledger'], self.r).raw)
        self.write('ledger', reducer.commit(self.durable['ledger'], self.r).raw)

    def cancel(self, label):
        self.publish(close(self.record(), self.r, label))

    def finish_close(self):
        record = self.record()
        if record.value()['wal'] is None or record.value()['wal']['kind'] != 'close':
            return
        while record.value()['wal']['next'] < len(record.value()['wal']['steps']):
            self.execute(record)
            self.write('ledger', reducer.advance(record.raw, self.r).raw)
            record = self.record()
        self.write('ledger', reducer.commit(record.raw, self.r).raw)

    def compensate(self):
        self.finish_close()
        record = self.record()
        if mode.FORWARD not in closure.live_refs(record, self.r).roots:
            return
        generation = record.value()['state']['generation']
        if record.value()['wal'] is None:
            self.publish(reducer.compensation_intent(record.raw, self.r, wal_id=h('comp-' + generation)))
            record = self.record()
        if record.value()['wal']['kind'] == 'repair':
            if record.value()['wal']['next'] == 0:
                self.execute(record)
                self.write('ledger', reducer.advance(record.raw, self.r).raw)
            self.write('ledger', reducer.commit(self.durable['ledger'], self.r).raw)
            record = self.record()
        if record.value()['wal'] is None:
            intent = reducer.discharge(record.raw, self.r, wal_id=h('account-' + generation),
                                       observed={'deploy-mode': mode.ref(self.durable['mode'])})
            if intent is None:
                raise codec.Refused('unaccounted compensation')
            self.publish(intent)
            record = self.record()
        if record.value()['wal']['kind'] != 'discharge':
            raise codec.Refused('unaccounted compensation')
        self.write('ledger', reducer.commit(record.raw, self.r).raw)


class CompensationTest(unittest.TestCase):
    def test_aborted_activate_compensates_only_toward_verify_at_every_cut(self):
        routes = Routes()
        source, intent = routes.activate()
        r = routes.r
        vectors = 0
        for cut in range(5):
            machine = Machine(r, dict(ledger=source.raw, mode=b'verify\n'), cut)
            try:
                machine.run_activate(source, intent)
            except Crash:
                pass
            machine.cut = None
            pending = machine.record().value()['wal'] is not None
            policy = reducer.effective_release(machine.record())
            self.assertEqual(policy, 'automatic' if cut == 4 else 'operator')
            start = len(machine.writes)
            machine.cancel('%d-first' % cut)
            self.assertEqual(reducer.effective_release(machine.record()), policy)
            machine.cancel('%d-nested' % cut)
            self.assertEqual(reducer.effective_release(machine.record()), policy)
            machine.finish_close()
            self.assertEqual(machine.record().value()['state']['release'], policy)
            roots = closure.live_refs(machine.record(), r).roots
            self.assertEqual({mode.FORWARD, mode.INVERSE} <= roots, pending)
            trial = Machine(r, machine.durable)
            trial.compensate()
            for comp_cut in range(trial.count + 1):
                nested = Machine(r, machine.durable, comp_cut)
                try:
                    nested.compensate()
                except Crash:
                    pass
                nested.cut = None
                nested.cancel('%d-%d-one' % (cut, comp_cut))
                self.assertEqual(reducer.effective_release(nested.record()), policy)
                nested.cancel('%d-%d-two' % (cut, comp_cut))
                nested.finish_close()
                nested.compensate()
                nested.compensate()
                final = nested.record().value()
                with self.subTest(cut=cut, comp_cut=comp_cut):
                    self.assertEqual(nested.durable['mode'], b'activate\n' if cut == 4 else b'verify\n')
                    self.assertEqual(final['state']['release'], policy)
                    self.assertIsNone(final['wal'])
                    self.assertEqual(final['state']['episode'], source.value()['state']['episode'])
                    self.assertFalse({mode.FORWARD, mode.INVERSE} & closure.live_refs(nested.record(), r).roots)
                    self.assertNotIn(('mode', b'activate\n'), nested.writes)
                vectors += 1
            self.assertNotIn(('mode', b'activate\n'), machine.writes[start:])
        self.assertEqual(vectors, 22)

    def test_compensation_refuses_without_forward_or_with_wrong_mode(self):
        routes = Routes()
        with self.assertRaises(codec.Invalid):
            reducer.compensation_intent(ledger(state()).raw, routes.r, wal_id=h('none'))
        _, intent = routes.activate()
        machine = Machine(routes.r, dict(ledger=intent.raw, mode=b'activate\n'))
        machine.cancel('wrong-mode')
        machine.finish_close()
        record = machine.record()
        self.assertIsNone(reducer.discharge(record.raw, routes.r, wal_id=h('d'), observed={'deploy-mode': mode.ref(mode.ACTIVATE)}))
        pair = sorted((mode.FORWARD, mode.INVERSE))
        for observed in ({'deploy-mode': mode.ref(mode.ACTIVATE)}, {}):
            with self.assertRaises(codec.Refused):
                reducer.validate_publish(record, named(record, pair), routes.r, reducer.DischargeChecks(observed, None))
        reducer.validate_publish(record, named(record, pair), routes.r, reducer.DischargeChecks({'deploy-mode': mode.ref(mode.VERIFY)}, None))
        with self.assertRaises(codec.Invalid):
            reducer.compensation_intent(intent.raw, routes.r, wal_id=h('pending'))


if __name__ == '__main__':
    unittest.main()
