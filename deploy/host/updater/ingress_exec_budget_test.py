import json
import os
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_executor
from .deploy_ingress_exec_services import ProbeHeld, Superseded
from .ingress_exec_failure_test import FailureVectors
from .ingress_exec_fixture import ref
from .ingress_exec_vectors import NEW, OLD, PENDING, STATE_NEW, STATE_OLD, expected_commit


def record(wal, cursor, attempts):
    return (json.dumps(dict(version=1, wal=wal, next=cursor, attempts=attempts), sort_keys=True, separators=(',', ':')) + '\n').encode()


class CommitStopTest(FailureVectors):
    def test_a_commit_landing_held_stops_edges(self):
        raw, _, _ = self.committed_steady()
        self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        intent = self.repair(raw, [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(STATE_NEW))])
        result = self.executor().run(intent)
        self.assertEqual(result.ledger, expected_commit(intent, self.r))
        self.assertEqual(codec.decode_ledger(result.ledger).value()['state']['phase'], 'held')
        self.assertEqual((self.services.calls, self.services.held_during), ([('stop_edges',)], []))

    def test_a_commit_landing_open_does_not_stop_edges(self):
        intent = self.activate()
        self.executor().run(intent)
        self.assertNotIn(('stop_edges',), self.services.calls)


class ReplayBoundTest(FailureVectors):
    def unit_intent(self):
        raw, _, _ = self.committed_steady()
        return self.repair(raw, [dict(kind='unit', action='reset-caddy', gate=self.gate())])

    def wal(self, intent):
        return intent.ledger.value()['wal']['id']

    def pending_runs(self, intent, count, error):
        for index in range(count):
            with self.assertRaises(type(error)):
                if index == 0:
                    self.executor().run(intent)
                else:
                    self.executor().replay()
            self.assertEqual(self.ledger_path.read_bytes(), intent.ledger.raw)

    def assert_budget(self, result, intent):
        self.assertEqual(result.status, 'budget')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertIsNone(value['wal'])
        found = value['state']
        self.assertEqual((found['phase'], found['blocked'], found['owner'], found['release'], found['episode']['attempts']),
                         ('blocked', 'budget', 'steady', 'automatic', 3))
        self.assertEqual(found['episode']['id'], intent.ledger.value()['state']['episode']['id'])
        self.assertTrue(set(intent.ledger.value()['state']['roots']) <= set(found['roots']))
        self.assertTrue(self.same(self.marker, found['holds']['marker']) and self.same(self.canonical, found['holds']['canonical']))
        self.assertFalse(os.path.lexists(self.replay_path))
        self.assertEqual(self.services.calls[-1], ('stop_edges',))

    def test_three_spent_replays_then_the_fourth_closes_into_owned_budget(self):
        intent = self.unit_intent()
        self.services.late = ('unit', OSError('manager busy'))
        self.pending_runs(intent, 3, OSError('manager busy'))
        self.assertEqual(self.replay_path.read_bytes(), record(self.wal(intent), 0, 3))
        self.assertEqual(os.stat(self.replay_path).st_mode & 0o777, 0o600)
        self.assert_budget(self.executor().replay(), intent)
        self.assertEqual(self.services.effects_run, ['unit'] * 3)

    def test_the_record_is_durable_before_the_effect_runs(self):
        intent = self.unit_intent()
        seen, real = [], self.services._effect

        def effect(name):
            seen.append(self.replay_path.read_bytes())
            real(name)
        self.services._effect = effect
        self.services.late = ('unit', OSError('manager busy'))
        self.pending_runs(intent, 2, OSError('manager busy'))
        self.assertEqual(seen, [record(self.wal(intent), 0, 1), record(self.wal(intent), 0, 2)])

    def test_a_read_failure_before_any_side_effect_spends_nothing(self):
        intent = self.unit_intent()
        self.services.fail = ('unit', OSError('D-Bus read failed'))
        self.pending_runs(intent, 5, OSError('D-Bus read failed'))
        self.assertFalse(os.path.lexists(self.replay_path))
        self.assertEqual(self.services.effects_run, [])
        self.services.fail = None
        self.assertEqual(self.executor().replay().status, 'committed')

    def test_a_corrupt_or_unsafe_record_closes_at_once(self):
        cases = ((b'{', 0o600), (b'', 0o600), (record('0' * 64, 0, 1)[:-1], 0o600), (b'{"attempts":4,"next":0,"version":1,"wal":"%s"}\n', 0o600),
                 (None, 0o644), (None, 0o600), (None, 0o700))
        for data, mode in cases:
            with self.subTest(data=data, mode=mode):
                self.fresh()
                intent = self.unit_intent()
                if data is None and mode == 0o700:
                    self.replay_path.mkdir()
                elif data is None and mode == 0o600:
                    self.replay_path.mkdir()
                    self.replay_path.rmdir()
                    os.symlink(self.ledger_path, self.replay_path)
                else:
                    payload = record(self.wal(intent), 0, 1) if data is None else data.replace(b'%s', self.wal(intent).encode())
                    self.seed_alias('var/lib/trachuan-deploy/ingress-replay.json', payload, mode)
                result = self.executor().run(intent)
                self.assert_budget(result, intent)
                self.assertEqual(self.services.effects_run, [])

    def test_a_record_for_another_wal_or_cursor_restarts_at_one(self):
        for wal, cursor in (('0' * 64, 0), (None, 1)):
            with self.subTest(wal=wal, cursor=cursor):
                self.fresh()
                intent = self.unit_intent()
                self.seed_alias('var/lib/trachuan-deploy/ingress-replay.json', record(wal or self.wal(intent), cursor, 3))
                self.services.late = ('unit', OSError('manager busy'))
                self.pending_runs(intent, 1, OSError('manager busy'))
                self.assertEqual(self.replay_path.read_bytes(), record(self.wal(intent), 0, 1))

    def test_each_cursor_has_its_own_count(self):
        raw, _, _ = self.committed_steady()
        intent = self.repair(raw, [dict(kind='unit', action='reload-manager', gate=self.gate()),
                                   dict(kind='unit', action='reset-caddy', gate=self.gate())])
        failures = [None, OSError('manager busy')]
        real = self.services._effect

        def effect(name):
            failure = failures.pop(0) if failures else None
            self.services.effects_run.append(name)
            if failure is not None:
                raise failure
        self.services._effect = effect
        with self.assertRaises(OSError):
            self.executor().run(intent)
        self.assertEqual(self.replay_path.read_bytes(), record(self.wal(intent), 1, 1))
        self.services._effect = real
        result = self.executor().replay()
        self.assertEqual(result.status, 'committed')
        self.assertFalse(os.path.lexists(self.replay_path))

    def test_a_failed_forget_after_the_commit_still_reports_the_commit(self):
        intent = self.unit_intent()
        with mock.patch.object(deploy_ingress_executor, 'forget', side_effect=OSError('directory sync failed')):
            result = self.executor().run(intent)
        self.assertEqual(result.status, 'committed')
        self.assertEqual(result.reason, 'replay record not removed')
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertIsNone(codec.decode_ledger(result.ledger).value()['wal'])
        self.assertEqual(self.replay_path.read_bytes(), record(self.wal(intent), 0, 1))
        self.assertIsNone(self.executor().replay())
        self.assertFalse(os.path.lexists(self.replay_path))

    def test_a_failed_forget_during_a_budget_close_keeps_the_close_reason(self):
        intent = self.unit_intent()
        self.seed_alias('var/lib/trachuan-deploy/ingress-replay.json', b'{', 0o600)
        with mock.patch.object(deploy_ingress_executor, 'forget', side_effect=OSError('directory sync failed')):
            result = self.executor().run(intent)
        self.assertEqual(result.status, 'budget')
        self.assertIn('replay budget', result.reason)
        self.assertTrue(result.reason.endswith('; replay record not removed'))

    def test_a_replay_removes_only_a_well_formed_record_naming_another_wal(self):
        for label, payload, kept in (('another wal', lambda wal: record('0' * 64, 0, 3), False),
                                     ('same wal', lambda wal: record(wal, 1, 3), True),
                                     ('malformed', lambda wal: b'{', True)):
            with self.subTest(label):
                self.fresh()
                intent = self.unit_intent()
                self.services.fail = ('unit', OSError('D-Bus read failed'))
                self.pending_runs(intent, 1, OSError('D-Bus read failed'))
                data = payload(self.wal(intent))
                self.seed_alias('var/lib/trachuan-deploy/ingress-replay.json', data)
                with self.assertRaises(OSError):
                    self.executor().replay()
                self.assertEqual(self.replay_path.read_bytes() if os.path.lexists(self.replay_path) else None,
                                 data if kept else None)

    def test_a_stale_record_that_cannot_be_removed_is_tolerated(self):
        intent = self.unit_intent()
        self.services.fail = ('unit', OSError('D-Bus read failed'))
        self.pending_runs(intent, 1, OSError('D-Bus read failed'))
        self.seed_alias('var/lib/trachuan-deploy/ingress-replay.json', record('0' * 64, 0, 3))
        self.services.fail = None
        with mock.patch('updater.deploy_ingress_replay_bound.remove', side_effect=OSError('read-only file system')):
            self.assertEqual(self.executor().replay().status, 'committed')
        self.assertEqual(self.services.effects_run, ['unit'])

    def test_a_close_deletes_the_record(self):
        intent = self.unit_intent()
        self.services.late = ('unit', OSError('manager busy'))
        self.pending_runs(intent, 1, OSError('manager busy'))
        self.services.fail = ('unit', Superseded('caddy is not inactive after reset-failed'))
        self.assertEqual(self.executor().replay().status, 'superseded')
        self.assertFalse(os.path.lexists(self.replay_path))

    def test_secret_reconciliation_spends_but_an_approval_read_failure_does_not(self):
        raw, _, _ = self.committed_steady()
        self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)
        intent = self.repair(raw, [dict(kind='secrets', partition='public', before=ref(OLD), pending=ref(PENDING), after=ref(NEW))])
        self.services.fail = ('secrets_approved', OSError('vault unreachable'))
        self.pending_runs(intent, 4, OSError('vault unreachable'))
        self.assertFalse(os.path.lexists(self.replay_path))
        self.services.fail, self.services.verify_status = None, 'incomplete'
        for _ in range(3):
            with self.assertRaises(ProbeHeld):
                self.executor().replay()
        self.assertEqual(self.replay_path.read_bytes(), record(self.wal(intent), 0, 3))
        self.assert_budget(self.executor().replay(), intent)
        self.assertEqual(self.services.effects_run, ['reconcile_secrets'] * 3)

    def test_an_install_read_failure_before_the_installer_spends_nothing(self):
        raw, _, _ = self.committed_steady()
        intent = self.repair(raw, [dict(kind='install', gate=self.gate())])
        self.services.fail = ('install', OSError('retained release read failed'))
        self.pending_runs(intent, 5, OSError('retained release read failed'))
        self.assertFalse(os.path.lexists(self.replay_path))
        self.assertEqual(self.services.effects_run, [])

    def test_install_spends_before_the_installer_runs(self):
        raw, _, _ = self.committed_steady()
        intent = self.repair(raw, [dict(kind='install', gate=self.gate())])
        seen, real = [], self.services._effect

        def effect(name):
            seen.append(self.replay_path.read_bytes())
            real(name)
        self.services._effect = effect
        self.services.late = ('install', OSError('installer exit 1'))
        self.pending_runs(intent, 1, OSError('installer exit 1'))
        self.assertEqual(seen, [record(self.wal(intent), 0, 1)])
