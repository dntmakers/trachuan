import fcntl
import os
import unittest
from unittest import mock

from updater import deploy_ingress_codec as codec
from updater import deploy_ingress_deploy_lock as deploy_lock
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections
from updater.deploy_ingress_support import HOLDS_WAIT

from updater import deploy_ingress_cli as cli
from updater import deploy_ingress_owed as owed
from updater.ingress_cli_test import CliFixture


class OperatorHoldTest(CliFixture):
    def clearing(self):
        self.marker.write_bytes(b'clearing\n')
        self.marker.chmod(0o644)
        self.canonical.write_bytes(b'held\n')
        self.canonical.chmod(0o644)

    def record(self, state='opening', boot='-'):
        path = self.deploy_dir / owed.INTENT
        path.write_bytes(('updater reopen intent v1 %s boot=%s\n' % (state, boot)).encode())
        path.chmod(0o600)
        return path

    def boot(self, value):
        path = self.root / 'proc/sys/kernel/random/boot_id'
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text('%s-%s-%s-%s-%s\n' % (value[:8], value[8:12], value[12:16], value[16:20], value[20:]))
        return value

    def test_reconcile_restores_a_clearing_deploy_marker_that_nothing_proves(self):
        self.clearing()
        self.assertEqual(self.invoke('hold', 'reconcile')[0], 0)
        self.assertEqual(self.canonical.read_bytes(), b'held\n')
        self.assertEqual(self.marker.read_bytes(), b'held\n')

    def test_reconcile_restores_a_clearing_deploy_marker_whatever_a_record_says(self):
        for content in (None, b'updater reopen intent v1 opening boot=-\n'):
            with self.subTest(content):
                self.clearing()
                if content is not None:
                    self.record().write_bytes(content)
                self.assertEqual(self.invoke('hold', 'reconcile')[0], 0)
                self.assertEqual(self.canonical.read_bytes(), b'held\n')
                self.assertEqual(self.marker.read_bytes(), b'held\n')

    def test_the_operators_clear_stays_cleared_and_removes_the_reopen_record(self):
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        path = self.record()
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertFalse(self.marker.exists() or self.canonical.exists() or path.exists())
        self.assertEqual(self.invoke('hold', 'reconcile')[0], 0)
        self.assertFalse(self.canonical.exists())

    def test_the_operators_clear_removes_a_record_that_is_a_directory_too(self):
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        (self.deploy_dir / owed.INTENT).mkdir()
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertFalse((self.deploy_dir / owed.INTENT).exists())

    def owe(self):
        election = codec.build('BootElection', dict(version=1, boot='0' * 32, mode='legacy', projection='a' * 64))
        store = Projections(self.root_fd, self.owner, self.group)
        try:
            with acquire(self.root_fd, self.owner, timeout=HOLDS_WAIT) as lock:
                store.elect(election, lock, owe=True)
        finally:
            store.close()

    def owed(self):
        store = Projections(self.root_fd, self.owner, self.group)
        try:
            return store.owed_record()
        finally:
            store.close()

    def test_the_operators_clear_discharges_an_owed_start_the_updater_recorded_in_this_boot(self):
        for state in ('opening', 'verified'):
            with self.subTest(state):
                self.setUp()
                boot = self.boot('a' * 32)
                self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
                self.owe()
                path = self.record(state, boot)
                self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
                self.assertIsNone(self.owed())
                self.assertFalse(path.exists())

    def test_a_record_from_an_earlier_boot_keeps_the_boot_time_owed_start(self):
        earlier = self.boot('a' * 32)
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        path = self.record('opening', earlier)
        self.boot('b' * 32)
        self.owe()
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertTrue(self.owed())
        self.assertFalse(path.exists() or self.canonical.exists())

    def test_a_record_or_a_boot_that_cannot_be_read_keeps_the_owed_start(self):
        for label, boot, recorded in (('verified unbound', 'a' * 32, '-'), ('no current boot', None, 'a' * 32),
                                      ('neither', None, '-')):
            with self.subTest(label):
                self.setUp()
                if boot is not None:
                    self.boot(boot)
                self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
                self.owe()
                path = self.record('verified', recorded)
                self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
                self.assertTrue(self.owed())
                self.assertFalse(path.exists())

    def deploy_lock_free(self):
        fd = os.open(self.root / 'run' / deploy_lock.NAME, os.O_RDONLY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return False
        finally:
            os.close(fd)
        return True

    def busy_deploy_lock(self):
        fd = os.open(self.root / 'run' / deploy_lock.NAME, os.O_RDWR | os.O_CREAT, 0o600)
        os.chmod(self.root / 'run' / deploy_lock.NAME, 0o600)
        self.addCleanup(os.close, fd)
        fcntl.flock(fd, fcntl.LOCK_EX)
        return fd

    def test_clear_deploy_fails_while_an_updater_holds_the_deploy_lock_and_writes_nothing(self):
        from updater import deploy_ingress_hold_command as command
        boot = self.boot('a' * 32)
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        self.owe()
        path = self.record('opening', boot)
        self.busy_deploy_lock()
        for present in (False, True):
            with self.subTest(ledger=present), \
                    mock.patch.object(command, 'ledger_present', return_value=present), \
                    mock.patch.object(command, '_manual', side_effect=AssertionError('manual clear ran')):
                self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (1, 'deploy: hold clear deploy failed: deploy lock busy\n'))
                self.assertTrue(self.marker.exists() and self.canonical.exists() and path.exists())
                self.assertTrue(self.owed())

    def test_clear_deploy_runs_on_an_inherited_deploy_lock(self):
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        self.environ = {deploy_lock.ENV: str(self.busy_deploy_lock())}
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertFalse(self.marker.exists() or self.canonical.exists())

    def test_the_raw_clear_and_its_release_run_under_the_deploy_lock(self):
        seen = []
        real = owed.released_by_operator

        def release(*args):
            seen.append((self.holds_lock_free(), self.deploy_lock_free()))
            return real(*args)
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        with mock.patch.object(owed, 'released_by_operator', side_effect=release):
            self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertEqual(seen, [(False, False)])

    def test_the_operators_clear_keeps_a_boot_time_owed_start(self):
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        self.owe()
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertTrue(self.owed())

    def test_a_refused_manual_clear_keeps_the_record(self):
        from updater import deploy_ingress_hold_command as command
        path = self.record()
        with mock.patch.object(command, 'ledger_present', return_value=True), mock.patch.object(command, '_manual', return_value=1):
            self.assertEqual(self.invoke('hold', 'clear', 'deploy')[0], 1)
        self.assertTrue(path.exists())

    def test_clearing_another_hold_leaves_the_record(self):
        path = self.record()
        self.assertEqual(self.invoke('hold', 'set', 'restore'), (0, ''))
        self.assertEqual(self.invoke('hold', 'clear', 'restore'), (0, ''))
        self.assertTrue(path.exists())


    def test_a_record_that_cannot_be_removed_refuses_the_clear_before_anything_changes(self):
        def deep():
            path = self.deploy_dir / owed.INTENT
            for index in range(owed.PURGE_DEPTH + 1):
                path = path / str(index)
            path.mkdir(parents=True)

        def unsafe_runtime():
            runtime = self.root / 'run/trachuan-ingress'
            runtime.mkdir(exist_ok=True)
            runtime.chmod(0o775)
        for label, prepare, cause in (('deep squat', deep, 'reopen record directory too deep'),
                                      ('unsafe runtime', unsafe_runtime, 'unsafe ingress runtime directory')):
            with self.subTest(label):
                self.setUp()
                boot = self.boot('a' * 32)
                self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
                self.owe()
                self.record('opening', boot)
                if label == 'deep squat':
                    (self.deploy_dir / owed.INTENT).unlink()
                prepare()
                owed_start = self.root / 'run/trachuan-ingress/caddy-start-owed'
                before = (self.marker.read_bytes(), self.canonical.read_bytes(), owed_start.read_bytes())
                self.assertEqual(self.invoke('hold', 'clear', 'deploy'),
                                 (1, 'deploy: hold clear deploy refused: reopen record not removable: %s; nothing written\n' % cause))
                self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes(), owed_start.read_bytes()), before)
                self.assertTrue((self.deploy_dir / owed.INTENT).is_dir() if label == 'deep squat'
                                else (self.deploy_dir / owed.INTENT).is_file())

    def test_a_release_that_fails_after_the_check_keeps_the_hold_and_names_the_command(self):
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        path = self.record('opening', self.boot('a' * 32))
        with mock.patch.object(owed, 'abandon_intent', side_effect=OSError('read-only')):
            self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (1, 'deploy: hold clear deploy failed: read-only\n'))
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (b'held\n', b'held\n'))
        self.assertTrue(path.exists())

if __name__ == '__main__':
    unittest.main()
