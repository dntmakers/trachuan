import os
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from .deploy_ingress_exec_files import Effects
from .deploy_ingress_exec_holds import link_hold
from .deploy_ingress_exec_services import Blocked, Foreign, NotRunning, ProbeHeld, ReplayPending, Stale, Superseded
from .deploy_ingress_failures import FenceIncomplete
from .deploy_ingress_journal import Journal
from . import deploy_ingress_reducer as reducer
from .deploy_ingress_files import Unreadable
from .ingress_exec_fixture import ref
from .ingress_exec_vectors import HELD, NEW, OLD, PENDING, STATE_NEW, STATE_OLD, Vectors, held
from .ingress_vectors import PIN_C, PIN_M, STEPS_CLOSE, digest, h, state


class FailureVectors(Vectors):
    def pin_ids(self):
        return sorted(name for name in os.listdir(self.pins_dir) if not name.startswith('.'))

    def pending(self, raw, effects):
        root = self.puts.put(dict(version=1, kind='work', effects=effects))['sha256']
        source = codec.decode_ledger(raw)
        target = dict(source.value()['state'], roots=[root])
        wal = dict(id=h('bad'), kind='repair', before=source.sha256, after=digest(target), prior_release='forbidden',
                   detail=dict(action='reconcile'), steps=[dict(kind='work', root=root, effect=0)], next=0,
                   retain=dict(roots=[], objects=[], pins=[]))
        record = codec.build('Ledger', dict(version=1, state=target, wal=wal))
        self.seed_ledger(record.raw)
        return record, root

    def fresh(self):
        self.doCleanups()
        self.setUp()

    def failing_intent(self):
        raw, _, _ = self.committed_held()
        for data in (mode.VERIFY, b'other\n'):
            self.put(data)
        self.pending(raw, [dict(kind='file', target='deploy-mode', before=ref(mode.VERIFY), after=ref(b'other\n'))])
        os.unlink(self.canonical)
        self.canonical.write_bytes(HELD)
        self.canonical.chmod(0o644)
        return self.pin_ids()

    def committed_steady(self):
        marker, canonical_pin = self.pins(), self.pins()
        with self.acquire() as lock:
            for name, pin in (('marker', marker), ('canonical', canonical_pin)):
                link_hold(self.stores, dict(kind='link-hold', target=name, before=None, after=pin), lock)
        value = state('held', 'steady')
        value['holds'] = held(marker, canonical_pin)
        raw = codec.build('Ledger', dict(version=1, state=value, wal=None)).raw
        self.seed_ledger(raw)
        return raw, marker, canonical_pin

    def assert_evidence(self, result, owner, release, roots=()):
        self.assertEqual(result.status, 'evidence')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertIsNone(value['wal'])
        found = value['state']
        self.assertEqual((found['phase'], found['blocked'], found['owner'], found['release']), ('blocked', 'evidence', owner, release))
        self.assertTrue(set(roots) <= set(found['roots']))
        self.assertTrue(self.same(self.marker, found['holds']['marker']) and self.same(self.canonical, found['holds']['canonical']))
        self.assertEqual(self.services.calls[-1], ('stop_edges',))
        return found


class FailureTest(FailureVectors):
    def test_failing_intent_rules_supersede_to_blocked_manual(self):
        raw, marker, canonical_pin = self.committed_held()
        for data in (mode.VERIFY, b'other\n'):
            self.put(data)
        record, root = self.pending(raw, [dict(kind='file', target='deploy-mode', before=ref(mode.VERIFY), after=ref(b'other\n'))])
        self.permit.write_bytes(b'{}\n')
        result = self.executor('blocked').replay()
        self.assertEqual(result.status, 'blocked')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertIsNone(value['wal'])
        state_value = value['state']
        self.assertEqual((state_value['phase'], state_value['blocked'], state_value['owner'], state_value['release']),
                         ('blocked', 'manual', 'unowned', 'forbidden'))
        self.assertEqual((state_value['holds'], state_value['roots']), (held(marker, canonical_pin), [root]))
        self.assertTrue(self.same(self.marker, marker) and self.same(self.canonical, canonical_pin))
        self.assertFalse(self.permit.exists())
        self.assertEqual(self.services.calls, [('stop_edges',)])
        self.assertFalse((self.root / 'etc/trachuan/deploy-mode').exists())

    def test_unsafe_live_hold_during_rehold_fences(self):
        raw, _, _ = self.committed_held()
        for data in (mode.VERIFY, b'other\n'):
            self.put(data)
        record, _ = self.pending(raw, [dict(kind='file', target='deploy-mode', before=ref(mode.VERIFY), after=ref(b'other\n'))])
        os.unlink(self.canonical)
        self.canonical.write_bytes(HELD)
        self.canonical.chmod(0o600)
        pins = self.pin_ids()
        result = self.executor().replay()
        self.assertEqual((result.status, self.ledger_path.read_bytes()), ('fenced', record.raw))
        self.assertEqual((self.pin_ids(), self.canonical.read_bytes()), (pins, HELD))
        self.assertEqual(self.services.calls, [('stop_edges',)])

    def test_invalid_closure_fences_and_leaves_the_ledger(self):
        value = state('held', 'unowned')
        value['holds'] = held(PIN_M, PIN_C)
        wal = dict(id=h('broken'), kind='close', before=None, after=digest(value), prior_release='forbidden',
                   detail=dict(cause='failure'), steps=STEPS_CLOSE, next=0, retain=dict(roots=[], objects=[], pins=[]))
        broken = codec.build('Ledger', dict(version=1, state=value, wal=wal)).raw
        self.seed_ledger(broken)
        self.permit.write_bytes(b'{}\n')
        result = self.executor().replay()
        self.assertEqual((result.status, result.ledger), ('fenced', broken))
        self.assertEqual(self.ledger_path.read_bytes(), broken)
        self.assertFalse(self.permit.exists())
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))
        self.assertEqual((self.services.calls, self.services.held_during), ([('stop_edges',)], []))
        self.assertEqual(self.pin_ids(), [])

    def test_fence_is_best_effort_when_the_runtime_directory_is_unsafe(self):
        self.seed_ledger(b'{"state":')
        os.chmod(self.root / 'run/trachuan-ingress', 0o777)
        with self.assertRaises(FenceIncomplete) as caught:
            self.executor().replay()
        self.assertEqual([type(error) for error in caught.exception.failures], [Unreadable])
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))
        self.assertEqual(self.services.calls, [('stop_edges',)])
        self.assertEqual(self.ledger_path.read_bytes(), b'{"state":')

    def test_rehold_pins_are_dropped_on_any_classification_error(self):
        pins = self.failing_intent()
        with mock.patch.object(reducer, 'classify_failure', side_effect=OSError('boom')), self.assertRaises(OSError):
            self.executor().replay()
        self.assertEqual(self.pin_ids(), pins)

    def test_rehold_pins_are_dropped_when_publication_fails(self):
        pins = self.failing_intent()
        with mock.patch.object(Journal, 'publish', side_effect=OSError('disk')), self.assertRaises(OSError):
            self.executor().replay()
        self.assertEqual(self.pin_ids(), pins)

    def test_executor_stops_are_not_value_errors(self):
        for kind in (ReplayPending, Blocked, ProbeHeld):
            self.assertFalse(issubclass(kind, ValueError))
            self.assertTrue(kind.reason)
        self.assertEqual(len({ReplayPending.reason, Blocked.reason, ProbeHeld.reason}), 3)
        self.assertFalse(issubclass(Superseded, (Foreign, ProbeHeld, codec.Invalid)))
        self.assertTrue(issubclass(NotRunning, Superseded))

    def test_undecodable_ledger_fences(self):
        self.seed_ledger(b'{"state":')
        result = self.executor().replay()
        self.assertEqual((result.status, self.ledger_path.read_bytes()), ('fenced', b'{"state":'))
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))

    def test_foreign_hold_blocks_evidence_without_overwriting(self):
        raw, marker, canonical_pin = self.committed_held()
        new = held(self.pins(), self.pins())
        intent = self.supersede(raw, new, dict(marker=marker, canonical=canonical_pin))
        os.unlink(self.canonical)
        self.canonical.write_bytes(HELD)
        self.canonical.chmod(0o644)
        inode = os.stat(self.canonical).st_ino
        found = self.assert_evidence(self.executor().run(intent), 'unowned', 'forbidden')
        self.assertEqual(os.stat(self.canonical).st_ino, inode)
        self.assertEqual(found['holds']['marker'], new['marker'])

    def test_foreign_file_blocks_evidence_keeping_owner_policy_and_roots(self):
        raw, marker, canonical_pin = self.committed_steady()
        state_file = self.seed_alias('var/lib/trachuan-deploy/state.json', b'{"other":1}\n')
        intent = self.repair(raw, [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(STATE_NEW))])
        root = intent.ledger.value()['state']['roots']
        found = self.assert_evidence(self.executor().run(intent), 'steady', 'automatic', root)
        self.assertEqual(found['holds'], held(marker, canonical_pin))
        self.assertEqual(state_file.read_bytes(), b'{"other":1}\n')

    def secret_effect(self, before=OLD, pending=PENDING, after=NEW):
        return dict(kind='secrets', partition='public', before=None if before is None else ref(before), pending=ref(pending),
                    after=ref(after))

    def assert_superseded(self, result, owner, release, roots):
        self.assertEqual(result.status, 'superseded')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertIsNone(value['wal'])
        found = value['state']
        self.assertEqual((found['phase'], found['blocked'], found['owner'], found['release']), ('held', None, owner, release))
        self.assertTrue(set(roots) <= set(found['roots']))
        self.assertTrue(self.same(self.marker, found['holds']['marker']) and self.same(self.canonical, found['holds']['canonical']))
        self.assertEqual(self.services.calls[-1], ('stop_edges',))
        self.assertNotIn(('stop_edges',), self.services.held_during)
        return found

    def test_changed_secret_approval_and_blocked_live_checks_supersede_into_held(self):
        cases = (('approval changed', OLD, 'approved', False, ['secrets_approved']),
                 ('live checks blocked', NEW, 'verify_status', 'blocked', ['secrets_approved', 'verify_secrets']))
        for name, current, field, value, calls in cases:
            with self.subTest(case=name):
                self.fresh()
                raw, _, _ = self.committed_steady()
                secrets_file = self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', current)
                intent = self.repair(raw, [self.secret_effect()])
                setattr(self.services, field, value)
                self.permit.write_bytes(b'{}\n')
                found = self.assert_superseded(self.executor().run(intent), 'steady', 'automatic', intent.ledger.value()['state']['roots'])
                self.assertEqual(found['holds']['kind'], 'held')
                self.assertEqual([call[0] for call in self.services.calls], calls + ['stop_edges'])
                self.assertEqual(secrets_file.read_bytes(), current)
                self.assertFalse(self.permit.exists())

    def test_blocked_live_checks_after_reconciliation_supersede_into_held(self):
        raw, _, _ = self.committed_held()
        self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)
        intent = self.repair(raw, [self.secret_effect()])
        self.services.verify_status = 'blocked'
        self.assert_superseded(self.executor().run(intent), 'unowned', 'forbidden', intent.ledger.value()['state']['roots'])
        self.assertEqual([call[0] for call in self.services.calls],
                         ['secrets_approved', 'reconcile_secrets', 'verify_secrets', 'stop_edges'])

    def test_incomplete_live_checks_after_reconciliation_stay_pending(self):
        raw, _, _ = self.committed_held()
        self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)
        intent = self.repair(raw, [self.secret_effect()])
        self.services.verify_status = 'incomplete'
        self.permit.write_bytes(b'{}\n')
        pins = self.pin_ids()
        with self.assertRaises(ProbeHeld):
            self.executor().run(intent)
        self.assertEqual(self.ledger_path.read_bytes(), intent.ledger.raw)
        self.assertNotIn(('stop_edges',), self.services.calls)
        self.assertEqual(self.pin_ids(), pins)
        self.assertFalse(self.permit.exists())

    def test_superseded_unit_effect_closes_into_held_and_stops_edges(self):
        raw, _, _ = self.committed_steady()
        intent = self.repair(raw, [dict(kind='unit', action='reset-caddy', gate=self.gate())])
        self.services.fail = ('unit', Superseded('caddy is not inactive after reset-failed'))
        result = self.executor().run(intent)
        self.assert_superseded(result, 'steady', 'automatic', intent.ledger.value()['state']['roots'])
        self.assertEqual(result.reason, 'caddy is not inactive after reset-failed')

    def test_publication_refuses_secret_snapshots_outside_the_legacy_rules(self):
        name = 'google_client_secret'
        v2 = b'{"held":false,"last_success_at":null,"pending":{},"reconciled":{},"version":2}\n'
        other = b'{"held":true,"last_success_at":null,"pending":{"auth_admin_portal_db_password":2},"versions":{}}\n'
        stale = b'{"held":true,"last_success_at":null,"pending":{"%s":2},"versions":{"%s":3}}\n' % (name.encode(), name.encode())
        cases = (dict(before=v2), dict(pending=v2), dict(after=v2), dict(pending=other), dict(after=OLD), dict(pending=OLD),
                 dict(pending=stale), dict(before=None))
        for case in cases:
            with self.subTest(case=case):
                self.fresh()
                raw, _, _ = self.committed_held()
                with self.assertRaises(codec.Refused):
                    self.repair(raw, [self.secret_effect(**case)], extra=(v2, other, stale))
                self.assertEqual(self.ledger_path.read_bytes(), raw)

    def test_replay_fails_an_intent_whose_secret_snapshot_is_not_legacy(self):
        raw, marker, canonical_pin = self.committed_held()
        v2 = b'{"held":false,"last_success_at":null,"pending":{},"reconciled":{},"version":2}\n'
        self.put(v2)
        for data in (OLD, PENDING):
            self.put(data)
        self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)
        record, root = self.pending(raw, [self.secret_effect(after=v2)])
        result = self.executor('blocked').replay()
        self.assertEqual(result.status, 'blocked')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertIsNone(value['wal'])
        self.assertEqual((value['state']['phase'], value['state']['blocked'], value['state']['owner']), ('blocked', 'manual', 'unowned'))
        self.assertEqual((value['state']['holds'], value['state']['roots']), (held(marker, canonical_pin), [root]))
        self.assertEqual(self.services.calls, [('stop_edges',)])
        self.assertEqual((self.root / 'var/lib/trachuan-deploy/secrets-state.json').read_bytes(), OLD)

    def test_transient_read_leaves_the_intent_pending(self):
        raw, _, _ = self.committed_held()
        intent = self.repair(raw, [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(STATE_NEW))])
        with mock.patch.object(Effects, 'current', side_effect=Unreadable('io', 'state unreadable')), self.assertRaises(Unreadable):
            self.executor().run(intent)
        self.assertEqual(self.ledger_path.read_bytes(), intent.ledger.raw)

    def test_superseding_ledger_over_the_pin_bound_fences(self):
        raw, marker, canonical_pin = self.committed_held()
        extra = [self.pins() for _ in range(6)]
        for data in (mode.VERIFY, b'other\n'):
            self.put(data)
        root = self.puts.put(dict(version=1, kind='work', effects=[
            dict(kind='file', target='deploy-mode', before=ref(mode.VERIFY), after=ref(b'other\n'))]))['sha256']
        source = codec.decode_ledger(raw)
        target = dict(source.value()['state'], roots=[root])
        wal = dict(id=h('bound'), kind='repair', before=source.sha256, after=digest(target), prior_release='forbidden',
                   detail=dict(action='reconcile'), steps=[dict(kind='work', root=root, effect=0)], next=0,
                   retain=dict(roots=[], objects=[], pins=sorted(extra, key=lambda pin: pin['id'])))
        record = codec.build('Ledger', dict(version=1, state=target, wal=wal))
        self.seed_ledger(record.raw)
        for path in (self.marker, self.canonical):
            os.unlink(path)
            path.write_bytes(HELD)
            path.chmod(0o644)
        pins, inodes = self.pin_ids(), [os.stat(path).st_ino for path in (self.marker, self.canonical)]
        result = self.executor().replay()
        self.assertEqual((result.status, self.ledger_path.read_bytes()), ('fenced', record.raw))
        self.assertIn('active pin bound', result.reason)
        self.assertEqual(self.pin_ids(), pins)
        self.assertEqual([os.stat(path).st_ino for path in (self.marker, self.canonical)], inodes)

    def test_transient_adapter_failure_leaves_the_intent_for_replay(self):
        raw, _, _ = self.committed_held()
        self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)
        intent = self.repair(raw, self.work_effects())
        self.services.fail = ('unit', OSError('manager busy'))
        with self.assertRaises(OSError):
            self.executor().run(intent)
        self.assertEqual(codec.decode_ledger(self.ledger_path.read_bytes()).value()['wal']['next'], 2)
        self.services.fail = None
        self.assertEqual(self.executor().replay().status, 'committed')

    def test_a_changed_ledger_stops_a_stale_process(self):
        raw, _, _ = self.committed_held()
        intent = self.repair(raw, [dict(kind='unit', action='reset-caddy', gate=self.gate())])
        foreign = intent.ledger.raw[:-1] + b' \n'

        def unit(action, gate, after_install, spend):
            self.seed_ledger(foreign)
        self.services.unit = unit
        with self.assertRaises(Stale):
            self.executor().run(intent)
        self.assertEqual(self.ledger_path.read_bytes(), foreign)
