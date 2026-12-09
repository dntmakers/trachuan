import os
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .deploy_ingress_exec_services import Stale
from .deploy_ingress_executor import Executor
from .ingress_exec_vectors import CLEARING, NEW, OLD, STATE_NEW, STATE_OLD, Vectors, expected_commit, held, sha
from .ingress_vectors import canonical, h, state


class RunTest(Vectors):
    def assert_holds(self, marker, canonical_pin):
        self.assertTrue(self.same(self.marker, marker))
        self.assertTrue(self.same(self.canonical, canonical_pin))

    def test_initial_close_runs_to_commit_and_revokes_the_permit_first(self):
        marker, canonical_pin = self.pins(), self.pins()
        intent = self.initial(marker, canonical_pin)
        self.permit.write_bytes(b'{}\n')
        result = self.executor().run(intent)
        self.assertEqual((result.status, result.ledger), ('committed', expected_commit(intent, self.r)))
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assert_holds(marker, canonical_pin)
        self.assertFalse(self.permit.exists())
        self.assertEqual((self.services.calls, self.services.held_during), ([('stop_edges',)], []))

    def test_supersession_replaces_the_observed_pins(self):
        raw, marker, canonical_pin = self.committed_held()
        new_marker, new_canonical = self.pins(), self.pins()
        intent = self.supersede(raw, held(new_marker, new_canonical), dict(marker=marker, canonical=canonical_pin))
        result = self.executor().run(intent)
        self.assertEqual(result.ledger, expected_commit(intent, self.r))
        self.assert_holds(new_marker, new_canonical)
        self.assertEqual([name for name in os.listdir(self.pins_dir) if name.startswith('.')], [])

    def test_supersession_reusing_pins_links_nothing_new(self):
        raw, marker, canonical_pin = self.committed_held()
        inodes = (os.stat(self.marker).st_ino, os.stat(self.canonical).st_ino)
        pins = dict(marker=marker, canonical=canonical_pin)
        intent = self.supersede(raw, held(marker, canonical_pin), pins)
        self.assertEqual(self.executor().run(intent).ledger, expected_commit(intent, self.r))
        self.assertEqual((os.stat(self.marker).st_ino, os.stat(self.canonical).st_ino), inodes)

    def test_manual_clear_publishes_clearing_then_removes_both(self):
        raw, marker, canonical_pin = self.committed_held()
        intent = self.manual_clear(raw, marker, canonical_pin, self.pins(CLEARING))
        result = self.executor().run(intent)
        self.assertEqual(result.ledger, expected_commit(intent, self.r))
        self.assertFalse(self.marker.exists() or self.canonical.exists())
        self.assertEqual(self.services.calls, [('stop_edges',)])

    def test_work_effects_run_outside_the_holds_lock(self):
        raw, _, _ = self.committed_held()
        state_file = self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        secrets_file = self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)
        intent = self.repair(raw, self.work_effects())
        result = self.executor().run(intent)
        self.assertEqual(result.ledger, expected_commit(intent, self.r))
        self.assertEqual((state_file.read_bytes(), secrets_file.read_bytes()), (STATE_NEW, NEW))
        self.assertEqual([call[0] for call in self.services.calls],
                         ['secrets_approved', 'reconcile_secrets', 'verify_secrets', 'unit', 'install', 'stop_edges'])
        self.assertEqual(self.services.held_during, [])

    def test_activate_commits_while_the_admitted_invocation_runs(self):
        intent = self.activate()
        result = self.executor().run(intent)
        self.assertEqual(result.ledger, expected_commit(intent, self.r))
        admission = intent.ledger.value()['state']['admission']
        self.assertEqual(self.services.calls[-1], ('running', admission['boot'], admission['invocation']))
        self.assertEqual(self.services.held_during, [])

    def test_activate_with_a_stopped_invocation_closes_into_held_with_both_mode_roots(self):
        intent = self.activate()
        self.services.is_running = False
        result = self.executor().run(intent)
        self.assertEqual(result.status, 'aborted')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        found = value['state']
        self.assertIsNone(value['wal'])
        self.assertEqual((found['phase'], found['blocked'], found['release'], found['admission']), ('held', None, 'operator', None))
        self.assertEqual(found['roots'], sorted([mode.FORWARD, mode.INVERSE]))
        self.assertTrue(self.same(self.marker, found['holds']['marker']) and self.same(self.canonical, found['holds']['canonical']))
        self.assertEqual((self.root / 'etc/trachuan/deploy-mode').read_bytes(), mode.ACTIVATE)
        self.stores.objects.read_named(mode.INVERSE, 16384)
        self.assertEqual(self.services.calls[-1], ('stop_edges',))
        self.assertEqual(self.services.held_during, [])

    def test_activate_from_a_stable_source_with_a_stopped_invocation_keeps_the_pending_episode(self):
        admission = state('open')['admission']
        stable = dict(kind='stable', boot=admission['boot'], invocation=admission['invocation'], first_ms='0', last_ms='300000')
        intent = self.activate(stable)
        self.services.is_running = False
        result = self.executor().run(intent)
        self.assertEqual(result.status, 'aborted')
        found = codec.decode_ledger(self.ledger_path.read_bytes()).value()['state']
        self.assertEqual((found['phase'], found['stability'], found['episode']), ('held', None, intent.ledger.value()['state']['episode']))
        self.assertEqual(self.services.calls[-1], ('stop_edges',))

    def quarantine(self):
        raw = b'{"corrupt":'
        nonce = h('quarantine')
        objects = self.root / 'var/lib/trachuan-deploy/ingress-objects'
        for path in ('quarantine', 'quarantine/' + nonce, 'quarantine/%s/objects' % nonce):
            (objects / path).mkdir(mode=0o700)
        stored = objects / ('quarantine/%s/objects/%s' % (nonce, sha(raw)))
        stored.write_bytes(raw)
        stored.chmod(0o600)
        inventory = self.puts.put(dict(version=1, nonce=nonce, ledger=dict(sha256=sha(raw), bytes=len(raw)), objects=[], pins=[]))
        root = self.puts.put(dict(version=1, kind='quarantine', inventory=inventory))['sha256']
        value = state('held', 'unowned')
        value.update(phase='blocked', blocked='quarantine', roots=[root], generation=h('q-gen'), transaction=h('q-tx'),
                     holds=dict(kind='none'), episode=dict(id=h('q-episode'), attempts=3, known=False))
        wal = dict(id=h('q-wal'), kind='repair', before=sha(raw), after=sha(canonical(value)), prior_release='forbidden',
                   detail=dict(action='quarantine'), steps=[dict(kind='quarantine', root=root)], next=0,
                   retain=dict(roots=[], objects=[], pins=[]))
        intent = reducer.validate_publish(reducer.CorruptSource(raw), codec.build('Ledger', dict(version=1, state=value, wal=wal)), self.r,
                                          reducer.RepairLedgerChecks(observation=True, edges_stopped=True))
        self.seed_ledger(raw)
        return intent, stored

    def tree(self):
        return sorted((str(path.relative_to(self.root)), path.stat().st_ino) for path in self.root.rglob('*'))

    def test_quarantine_repair_from_corrupt_bytes(self):
        intent, _ = self.quarantine()
        self.assertEqual(self.executor().run(intent).ledger, expected_commit(intent, self.r))

    def test_quarantine_step_creates_no_file(self):
        intent, _ = self.quarantine()
        seen, real = [], Executor._apply

        def apply(executor, step, raw):
            before = self.tree()
            result = real(executor, step, raw)
            seen.append((step.step['kind'], self.tree() == before))
            return result
        with mock.patch.object(Executor, '_apply', apply):
            self.assertEqual(self.executor().run(intent).ledger, expected_commit(intent, self.r))
        self.assertEqual(seen, [('quarantine', True)])

    def test_intent_rules_refuse_a_missing_quarantine_member_before_the_step(self):
        intent, stored = self.quarantine()
        os.unlink(stored)
        with self.assertRaises(codec.Invalid):
            reducer.authorized_step(intent.ledger.raw, self.r)
        applied = []
        with mock.patch.object(Executor, '_apply', lambda executor, step, raw: applied.append(step)):
            result = self.executor().run(intent)
        self.assertEqual((result.status, applied), ('fenced', []))
        self.assertEqual(self.ledger_path.read_bytes(), intent.ledger.raw)
        self.assertFalse(stored.exists())
        self.assertEqual(self.services.calls, [('stop_edges',)])

    def test_publication_refuses_a_changed_source(self):
        raw, marker, canonical_pin = self.committed_held()
        intent = self.supersede(raw, held(marker, canonical_pin), dict(marker=marker, canonical=canonical_pin))
        self.seed_ledger(raw[:-1] + b' \n')
        with self.assertRaises(Stale):
            self.executor().run(intent)
        self.assertEqual(self.ledger_path.read_bytes(), raw[:-1] + b' \n')
