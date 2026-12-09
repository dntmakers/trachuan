from contextlib import contextmanager
import fcntl
import os
import unittest
from unittest import mock

from . import deploy_ingress_deploy_lock, deploy_ingress_executor, deploy_ingress_hold_command, deploy_ingress_lock
from . import deploy_ingress_owed
from . import deploy_ingress_reducer as reducer
from .deploy_ingress_codec import build, decode_ledger
from .deploy_ingress_edges import EdgeStopUnproven
from .deploy_ingress_exec_holds import create_pin
from .deploy_ingress_executor import Executor
from .deploy_ingress_failures import fold_note
from .deploy_ingress_manual import ManualRefused
from .deploy_ingress_objects import ProtectedStores
from .deploy_ingress_projection import Projections
from .deploy_io import stop
from .ingress_cli_test import CliFixture
from .ingress_edges_test import BOTH, CONNECTOR
from .ingress_exec_fixture import ALIAS_TABLE, FakeServices, exec_modules
from .ingress_projection_test import selection
from .ingress_store_vectors import _RootView
from .ingress_vectors import h, state


HELD = b'held\n'
FRESH = reducer.InitializationChecks(ledger_absent=True, independent_authority=True)


class HoldCommandFixture(CliFixture):
    def setUp(self):
        super().setUp()
        view = _RootView(self.owner)
        for module in (*exec_modules(), deploy_ingress_deploy_lock):
            patcher = mock.patch.object(module, 'os', view)
            patcher.start()
            self.addCleanup(patcher.stop)
        self.owner, self.group = 0, 0
        for path in (self.deploy_dir / 'ingress-objects', self.state_dir / '.deploy-hold-ownership'):
            path.mkdir(mode=0o700)
            path.chmod(0o700)
        (self.state_dir / 'backup').mkdir(mode=0o755)
        (self.state_dir / 'backup/backup.lock').touch()
        self.projection.write_bytes(selection().raw)
        self.projection.chmod(0o644)
        self.ledger_path = self.deploy_dir / 'deploy-hold-ownership.json'
        self.pins_dir = self.state_dir / '.deploy-hold-ownership'
        self.services = FakeServices(self.root)

    def lock(self, timeout=5):
        return deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=timeout)

    @contextmanager
    def executor(self, ctx, root_fd, host, lock):
        with ProtectedStores(root_fd, self.owner) as stores:
            executor = Executor(root_fd, stores, self.services, ALIAS_TABLE, acquire=lock, owner=self.owner, group=self.group)
            try:
                yield executor
            finally:
                executor.close()

    def committed_held(self):
        with self.executor(None, self.root_fd, None, self.lock) as executor:
            with self.lock() as lock:
                marker, canonical = create_pin(executor.stores, HELD, lock), create_pin(executor.stores, HELD, lock)
            value = state('held', 'unowned')
            value['holds'] = dict(kind='held', marker=marker, canonical=canonical)
            intent = reducer.initial_close(value, executor.resolver, wal_id=h('init'), cause='failure',
                                           observed=dict(marker=None, canonical=None), checks=FRESH)
            return executor.run(intent).ledger

    def blocked_evidence(self):
        raw = self.committed_held()
        with self.executor(None, self.root_fd, None, self.lock) as executor:
            pins = decode_ledger(raw).value()['state']['holds']
            pins = dict(marker=pins['marker'], canonical=pins['canonical'])
            intent = reducer.supersede(raw, executor.resolver, generation=h('g'), transaction=h('t'), wal_id=h('w'),
                                       cause='failure', owner='unowned', holds=dict(kind='held', **pins), observed=pins,
                                       blocked='evidence', checks=reducer.EvidenceEntryChecks(local_deterministic_cause=True))
            return executor.run(intent).ledger

    def snapshot(self):
        return (self.ledger_path.read_bytes() if self.ledger_path.exists() else None, sorted(os.listdir(self.pins_dir)),
                *(path.read_bytes() if path.exists() else None for path in (self.marker, self.canonical)))

    def busy(self):
        lock = self.lock(timeout=0)
        self.addCleanup(lock.release)
        return mock.patch.object(deploy_ingress_hold_command, 'HOLDS_WAIT', 0)


class HoldSetCommandTest(HoldCommandFixture):
    def raised(self, *argv):
        try:
            self.invoke(*argv)
        except BaseException as error:
            return type(error)
        return None

    def test_each_set_stops_its_forced_edges(self):
        for name, stopped in (('deploy', BOTH), ('restore', BOTH), ('operator', [CONNECTOR])):
            with self.subTest(name=name):
                self.setUp()
                self.assertEqual(self.invoke('hold', 'set', name), (0, ''))
                self.assertEqual(self.runner.stopped(), stopped)

    def test_a_failed_locked_set_still_stops_its_edges_and_names_the_hold(self):
        for name, stopped, written in (('deploy', BOTH, 'hold present'), ('restore', BOTH, 'hold not written'),
                                       ('operator', [CONNECTOR], 'hold not written')):
            with self.subTest(name=name):
                self.setUp()
                with self.busy():
                    code, errors = self.invoke('hold', 'set', name)
                self.assertEqual(code, 1)
                self.assertIn('deploy: hold set %s failed: ' % name, errors)
                self.assertTrue(errors.rstrip().endswith(written))
                self.assertEqual(self.runner.stopped(), stopped)

    def test_a_failed_locked_set_under_a_ledger_leaves_canonical_held(self):
        for prepare in (lambda: self.committed_held(), lambda: self.deploy_dir.chmod(0o777)):
            self.setUp()
            raw = prepare()
            self.canonical.unlink(missing_ok=True)
            with self.busy():
                self.assertEqual(self.invoke('hold', 'set', 'deploy')[0], 1)
            self.assertEqual(self.canonical.read_bytes(), HELD)
            self.assertEqual(self.runner.stopped(), BOTH)
            if raw is not None:
                self.assertEqual(self.ledger_path.read_bytes(), raw)

    def test_a_failed_set_prints_the_folded_notes(self):
        error = OSError('hold write failed')
        fold_note(error, 'permit revocation failed: ValueError()')
        with mock.patch.object(deploy_ingress_hold_command, '_locked_set', side_effect=error):
            code, errors = self.invoke('hold', 'set', 'restore')
        self.assertEqual(code, 1)
        self.assertIn('failed: hold write failed; permit revocation failed: ValueError(); hold not written', errors)

    def test_an_interrupted_set_writes_the_deploy_fallback_and_stops_its_edges_once(self):
        for name, target, stopped, canonical in (('deploy', 'set_hold', BOTH, HELD), ('restore', '_locked_set', BOTH, None),
                                                 ('operator', '_locked_set', [CONNECTOR], None)):
            with self.subTest(name=name):
                self.setUp()
                with mock.patch.object(deploy_ingress_hold_command, target, side_effect=KeyboardInterrupt):
                    self.assertIs(self.raised('hold', 'set', name), KeyboardInterrupt)
                self.assertEqual(self.canonical.read_bytes() if self.canonical.exists() else None, canonical)
                self.assertEqual(self.runner.stopped(), stopped)

    def test_an_interrupted_set_reraises_after_one_stop_attempt(self):
        for stop, raised in ((EdgeStopUnproven('edge stop unproven'), KeyboardInterrupt),
                             (OSError('bus closed'), KeyboardInterrupt), (SystemExit(3), SystemExit)):
            with self.subTest(stop=repr(stop)):
                self.setUp()
                with mock.patch.object(deploy_ingress_hold_command, 'set_hold', side_effect=KeyboardInterrupt), \
                        mock.patch.object(deploy_ingress_hold_command, 'ensure_edges_closed', side_effect=stop) as edges:
                    self.assertIs(self.raised('hold', 'set', 'deploy'), raised)
                self.assertEqual(edges.call_args_list, [mock.call(mock.ANY, ('caddy', 'cloudflared'))])
                self.assertEqual(self.canonical.read_bytes(), HELD)

    def test_a_set_after_a_stop_request_still_stops_its_edges(self):
        self.addCleanup(stop.clear)
        stop.request()
        code, errors = self.invoke('hold', 'set', 'deploy')
        self.assertEqual(code, 1)
        self.assertIn('edge stop unproven', errors)
        self.assertTrue(errors.rstrip().endswith('hold written'))
        self.assertEqual(self.runner.stopped(), BOTH)
        self.assertEqual(self.runner.running, set())

    def test_an_unproven_stop_fails_the_set_after_writing_the_hold(self):
        self.runner.stuck = {'caddy'}
        code, errors = self.invoke('hold', 'set', 'deploy')
        self.assertEqual(code, 1)
        self.assertIn('edge stop unproven', errors)
        self.assertTrue(errors.rstrip().endswith('hold written'))
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))


class HoldClearCommandTest(HoldCommandFixture):
    def test_clear_deploy_under_a_ledger_lands_blocked_manual_and_stops_both_edges(self):
        raw = self.committed_held()
        self.runner.calls.clear()
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        value = decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertIsNone(value['wal'])
        self.assertEqual((value['state']['phase'], value['state']['blocked'], value['state']['owner'], value['state']['release'],
                          value['state']['holds']), ('blocked', 'manual', 'unowned', 'forbidden', dict(kind='none')))
        self.assertNotEqual(value['state']['generation'], decode_ledger(raw).value()['state']['generation'])
        self.assertFalse(self.marker.exists() or self.canonical.exists())
        self.assertEqual(self.runner.stopped(), BOTH)
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertEqual(decode_ledger(self.ledger_path.read_bytes()).value()['state']['blocked'], 'manual')

    def test_clear_deploy_pins_a_foreign_live_entry_before_removing_it(self):
        self.committed_held()
        self.canonical.unlink()
        self.canonical.write_bytes(b'deployment held\n')
        self.canonical.chmod(0o644)
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertFalse(self.marker.exists() or self.canonical.exists())
        self.assertEqual(decode_ledger(self.ledger_path.read_bytes()).value()['state']['blocked'], 'manual')

    def test_clear_deploy_with_unknown_ledger_presence_writes_nothing(self):
        self.invoke('hold', 'set', 'deploy')
        before = self.snapshot()
        self.runner.calls.clear()
        self.deploy_dir.chmod(0o777)
        code, errors = self.invoke('hold', 'clear', 'deploy')
        self.assertEqual(code, 1)
        self.assertIn('ledger presence unknown; nothing written', errors)
        self.deploy_dir.chmod(0o700)
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.runner.calls, [])

    def test_clear_deploy_refuses_a_ledger_blocked_other_than_manual(self):
        self.blocked_evidence()
        before = self.snapshot()
        code, errors = self.invoke('hold', 'clear', 'deploy')
        self.assertEqual(code, 1)
        self.assertIn('refused: ledger blocked: evidence; nothing written', errors)
        self.assertEqual(self.snapshot(), before)

    def test_a_failed_manual_clear_prints_the_folded_notes(self):
        self.committed_held()
        for error, outcome in ((ManualRefused('ledger absent'), 'refused: ledger absent; pin cleanup failed: OSError(); nothing written'),
                               (OSError('wal write failed'), 'failed: wal write failed; pin cleanup failed: OSError()')):
            with self.subTest(error=error):
                fold_note(error, 'pin cleanup failed: OSError()')
                with mock.patch.object(deploy_ingress_hold_command, 'manual_clear', side_effect=error):
                    code, errors = self.invoke('hold', 'clear', 'deploy')
                self.assertEqual(code, 1)
                self.assertEqual(errors, 'deploy: hold clear deploy %s\n' % outcome)

    def test_clear_deploy_refuses_while_a_wal_stays_pending(self):
        raw = self.committed_held()
        with self.executor(None, self.root_fd, None, self.lock) as executor:
            pins = decode_ledger(raw).value()['state']['holds']
            pins = dict(marker=pins['marker'], canonical=pins['canonical'])
            intent = reducer.supersede(raw, executor.resolver, generation=h('g'), transaction=h('t'), wal_id=h('w'),
                                       cause='failure', owner='unowned', holds=dict(kind='held', **pins), observed=pins)
        self.ledger_path.write_bytes(intent.ledger.raw)
        before = self.snapshot()
        with mock.patch.object(deploy_ingress_executor, 'link_hold', side_effect=OSError('transient')):
            code, errors = self.invoke('hold', 'clear', 'deploy')
        self.assertEqual(code, 1)
        self.assertIn('deploy: hold clear deploy failed: transient', errors)
        self.assertEqual(self.snapshot(), before)

    def test_clear_deploy_needs_the_deploy_and_backup_locks(self):
        self.committed_held()
        before = self.snapshot()
        path = self.root / 'run/trachuan-deploy.lock'
        fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o600)
        self.addCleanup(os.close, fd)
        fcntl.flock(fd, fcntl.LOCK_EX)
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (1, 'deploy: hold clear deploy failed: deploy lock busy\n'))
        fcntl.flock(fd, fcntl.LOCK_UN)
        (self.state_dir / 'backup/backup.lock').unlink()
        self.assertEqual(self.invoke('hold', 'clear', 'deploy')[0], 1)
        self.assertEqual(self.snapshot(), before)

    def test_clear_deploy_lends_its_deploy_lock_to_replayed_effects(self):
        self.committed_held()
        real, seen = self.executor, []

        @contextmanager
        def executor(ctx, root_fd, host, lock):
            fd = host.deploy_lock_fd
            seen.append((host, fd is not None and os.fstat(fd).st_ino == os.stat(self.root / 'run/trachuan-deploy.lock').st_ino))
            with real(ctx, root_fd, host, lock) as value:
                yield value
        self.executor = executor
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        (host, lent), = seen
        self.assertTrue(lent)
        self.assertIsNone(host.deploy_lock_fd)

    def record(self, boot='-'):
        path = self.deploy_dir / deploy_ingress_owed.INTENT
        path.write_bytes(('updater reopen intent v1 opening boot=%s\n' % boot).encode())
        path.chmod(0o600)
        view = mock.patch.object(deploy_ingress_owed, 'os', _RootView(os.getuid()))
        view.start()
        self.addCleanup(view.stop)
        return path

    def free(self, name):
        fd = os.open(self.root / 'run' / name, os.O_RDONLY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return False
        finally:
            os.close(fd)
        return True

    def owe(self):
        election = build('BootElection', dict(version=1, boot='a' * 32, mode='legacy', projection='a' * 64))
        store = Projections(self.root_fd, self.owner, self.group)
        try:
            with self.lock() as lock:
                store.elect(election, lock, owe=True)
        finally:
            store.close()

    def owed_start(self):
        store = Projections(self.root_fd, self.owner, self.group)
        try:
            return store.owed_record()
        finally:
            store.close()

    def test_a_committed_clear_releases_the_record_by_the_boot_rule_under_both_locks(self):
        for label, recorded in (('this boot', 'a' * 32), ('earlier boot', 'b' * 32)):
            with self.subTest(label):
                self.setUp()
                boot = self.root / 'proc/sys/kernel/random/boot_id'
                boot.parent.mkdir(parents=True)
                boot.write_text('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa\n')
                self.owe()
                self.committed_held()
                path = self.record(recorded)
                seen, real = [], deploy_ingress_owed.released_by_operator

                def release(*args):
                    seen.append((self.free('trachuan-deploy.lock'), self.free('trachuan-holds.lock')))
                    return real(*args)
                with mock.patch.object(deploy_ingress_owed, 'released_by_operator', side_effect=release):
                    self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
                self.assertEqual(seen, [(False, False)])
                self.assertFalse(path.exists())
                self.assertEqual(self.owed_start() is None, label == 'this boot')

    def test_a_committed_clear_whose_edge_stop_fails_still_releases_the_record(self):
        self.committed_held()
        path = self.record()
        self.runner.stuck = {'caddy'}
        code, errors = self.invoke('hold', 'clear', 'deploy')
        self.assertEqual(code, 1)
        self.assertIn('ledger blocked manual', errors)
        self.assertEqual(decode_ledger(self.ledger_path.read_bytes()).value()['state']['blocked'], 'manual')
        self.assertFalse(path.exists())

    def test_a_record_that_cannot_be_removed_refuses_before_the_manual_clear(self):
        self.committed_held()
        self.record().unlink()
        nested = self.deploy_dir / deploy_ingress_owed.INTENT
        for index in range(deploy_ingress_owed.PURGE_DEPTH + 1):
            nested = nested / str(index)
        nested.mkdir(parents=True)
        before = self.snapshot()
        code, errors = self.invoke('hold', 'clear', 'deploy')
        self.assertEqual((code, errors), (1, 'deploy: hold clear deploy refused: reopen record not removable: '
                                             'reopen record directory too deep; nothing written\n'))
        self.assertEqual(self.snapshot(), before)

    def test_clearing_another_hold_under_a_ledger_is_the_raw_clear(self):
        raw = self.committed_held()
        self.assertEqual(self.invoke('hold', 'set', 'operator'), (0, ''))
        self.assertEqual(self.invoke('hold', 'clear', 'operator'), (0, ''))
        self.assertFalse((self.state_dir / 'holds/operator-hold').exists() or (self.state_dir / 'admin-hold').exists())
        self.assertEqual(self.ledger_path.read_bytes(), raw)


if __name__ == '__main__':
    unittest.main()
