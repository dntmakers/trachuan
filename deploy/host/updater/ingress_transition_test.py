import copy
import json
from pathlib import Path
import subprocess
import sys
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import ledger
from .ingress_invariants_test import rebuilt
from .ingress_reducer_test import ACTIVATE, Routes
from .ingress_vectors import BOOT, PIN_X, RESERVED, digest, fixture, h, proof, state


ROOT = Path(__file__).resolve().parents[3]


class PackageImportTest(unittest.TestCase):
    def test_generation_test_imports_from_worktree_root(self):
        result = subprocess.run([sys.executable, '-c', 'import deploy.host.updater.ingress_generation_test'], cwd=ROOT,
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr[-400:])


class TransitionSourceTest(unittest.TestCase):
    def setUp(self):
        self.routes = Routes()
        self.r = self.routes.r
        self.r.add_pins(PIN_X)
        self.old = ledger(state())

    def test_commit_applies_generation_rule_to_every_kind(self):
        manual = fixture('ledger-wal-clear-manual')
        manual['wal'].update(before=self.old.sha256, next=3, prior_release='automatic')
        manual = codec.build('Ledger', manual)
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(self.old, manual, self.r)
        root = self.r.root(dict(version=1, kind='work', effects=[dict(kind='file', target='state', before=None, after=self.r.put(b's'))]))
        verified = state('verified')
        verified.update(generation=h('new'), transaction=h('new-tx'), roots=[root],
                        verification=self.r.put(proof(self.r, self.routes.snapshot, generation=h('new'), transaction=h('new-tx'))))
        verify = codec.build('Ledger', dict(version=1, state=verified, wal=dict(
            id=h('v'), kind='verify', before=self.old.sha256, after=digest(verified), prior_release='automatic',
            detail=dict(purpose='steady'), steps=[dict(kind='work', root=root, effect=0)], next=1,
            retain=dict(roots=[], objects=[], pins=[]))))
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(self.old, verify, self.r)
        with self.assertRaises(codec.Refused):
            reducer.validate_publish(None, verify, self.r)

    def test_admission_transitions_rely_only_on_fresh_proof(self):
        def verified(generation, admission):
            value = state('verified')
            value['verification'] = self.r.put(proof(self.r, self.routes.snapshot, generation=generation))
            if admission:
                value.update(admission=copy.deepcopy(RESERVED))
                value['episode']['attempts'] = 1
            return value
        for generation, expected in ((h('stale'), codec.Refused), ('a' * 64, None)):
            source = ledger(verified(generation, False))
            target = verified(generation, True)
            intent = codec.build('Ledger', dict(version=1, state=target, wal=dict(
                id=h('r'), kind='reserve', before=source.sha256, after=digest(target), prior_release='automatic',
                detail=dict(authority=dict(kind='automatic')), steps=[], next=0, retain=dict(roots=[], objects=[], pins=[]))))
            with self.subTest(generation=generation):
                if expected:
                    with self.assertRaises(expected):
                        reducer.validate_publish(source, intent, self.r)
                    with self.assertRaises(expected):
                        reducer.commit(intent.raw, self.r)
                else:
                    reducer.validate_publish(source, intent, self.r)
                    self.assertEqual(reducer.commit(intent.raw, self.r).value()['state']['admission'], RESERVED)

    def test_activate_fresh_proof_binds_successor_holds(self):
        source, intent = self.routes.activate()
        reducer.check_increase(source, intent, self.r, ACTIVATE)
        bad = json.loads(self.r.data[intent.value()['state']['verification']['sha256']])
        bad['holds'] = '0' * 64
        ref = self.r.put(bad)
        changed = codec.build('Ledger', rebuilt(intent, lambda v: v['state'].update(verification=ref)))
        with self.assertRaises(codec.Refused):
            reducer.check_increase(source, changed, self.r, ACTIVATE)


class CrashReplayTest(unittest.TestCase):
    def test_published_intent_commits_after_crash_without_source(self):
        routes = Routes()
        source, intent = routes.activate()
        reducer.validate_publish(source, intent, routes.r, ACTIVATE)
        disk = intent.raw
        del source, intent
        found = codec.decode_ledger(disk)
        step = reducer.authorized_step(found, routes.r)
        self.assertEqual(step.root, json.loads(mode.objects()['forward']))
        committed = reducer.commit(reducer.advance(disk, routes.r).raw, routes.r)
        self.assertEqual((committed.value()['wal'], committed.value()['state']['release']), (None, 'automatic'))

    def test_commit_refuses_pending_intent_failing_an_intent_local_rule(self):
        routes = Routes()
        _, intent = routes.activate()
        stale = json.loads(routes.r.data[intent.value()['state']['verification']['sha256']])
        stale['generation'] = h('stale')
        ref = routes.r.put(stale)
        pending = codec.build('Ledger', rebuilt(intent, lambda v: (v['state'].update(verification=ref), v['wal'].update(next=1))))
        with self.assertRaises(codec.Refused):
            reducer.commit(pending.raw, routes.r)


class StabilityAndPairTest(unittest.TestCase):
    def test_stability_binds_admitted_identity(self):
        for stability in (dict(kind='stable', boot='9' * 32, invocation='0' * 32, first_ms='0', last_ms='300000'),
                          dict(kind='observed', boot=BOOT, invocation='0' * 32, first_ms='0'),
                          dict(kind='observed', boot='9' * 32, invocation='2' * 32, first_ms='0')):
            value = state('open', 'steady')
            value.update(verification=dict(sha256=h('v'), bytes=1), stability=stability)
            with self.subTest(stability=stability):
                with self.assertRaises(codec.Invalid):
                    codec.build('Ledger', dict(version=1, state=value, wal=None))

    def test_discharge_never_splits_mode_pair(self):
        value = state()
        value['roots'] = [mode.FORWARD]
        with self.assertRaises(codec.Invalid):
            codec.build('Ledger', dict(version=1, state=value, wal=dict(
                id=h('d'), kind='discharge', before=h('o'), after=digest(value), prior_release='automatic',
                detail=dict(roots=[mode.INVERSE]), steps=[], next=0, retain=dict(roots=[mode.INVERSE], objects=[], pins=[]))))


if __name__ == '__main__':
    unittest.main()
