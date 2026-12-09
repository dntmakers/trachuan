import contextlib
import hashlib
import json
import os
from pathlib import Path
import shutil
import unittest
from unittest import mock

from updater import deploy_ingress_projection, run_test
from updater.deploy_ingress_codec import build
from updater.deploy_ingress_deploy_lock import DeployLockError
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections


CONFIGURATION = 'configuration or state invalid; bootstrap may be required'
STOP_CADDY = ['systemctl', '--user', 'stop', 'trachuan-caddy.service']
START_CADDY = ['systemctl', '--user', 'start', 'trachuan-caddy.service']


class RunOrderTest(run_test.RunTest):
    def log(self):
        if not self.paths.log.exists():
            return []
        return [json.loads(line) for line in self.paths.log.read_text().splitlines()]

    def warnings(self, step):
        return [item['message'] for item in self.log() if item.get('level') == 'warning' and item['step'] == step]

    def commands(self):
        return [args for args, _ in self.calls]

    def result(self):
        value = json.loads(self.paths.result.read_bytes())
        return value['status'], value['step'], value['message']

    def canonical_hold(self, data=b'held\n'):
        self.paths.hold.write_bytes(data)
        self.paths.hold.chmod(0o644)

    def election(self, boot='0' * 32):
        projection = (self.paths.holds_state / 'ingress-capability.json').read_bytes()
        return build('BootElection', dict(version=1, boot=boot, projection=hashlib.sha256(projection).hexdigest(), mode='legacy'))

    def elect_legacy(self):
        boot = self.paths.root / 'proc/sys/kernel/random/boot_id'
        boot.parent.mkdir(parents=True, exist_ok=True)
        boot.write_text('00000000-0000-0000-0000-000000000000\n')
        return (mock.patch('updater.deploy_ingress_elect._election', side_effect=lambda *args: (None, self.election())),
                mock.patch('updater.deploy_ingress_resume.running_version', return_value='a' * 64))

    @property
    def runtime(self):
        return self.paths.root / 'run/trachuan-ingress'

    @property
    def owed(self):
        return self.runtime / 'caddy-start-owed'

    def boot_initializer(self, boot, owe=False):
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        store = Projections(root_fd, self.paths.trusted_owner, self.paths.trusted_group)
        try:
            with acquire(root_fd, self.paths.trusted_owner, timeout=0) as lock:
                store.elect(self.election(boot), lock, owe=owe)
        finally:
            store.close()
            os.close(root_fd)

    def test_an_unsafe_deploy_lock_keeps_an_election_from_an_earlier_boot(self):
        self.boot_initializer('1' * 32)
        before = (self.runtime / 'election.json').read_bytes()
        self.paths.lock.touch()
        self.paths.lock.chmod(0o644)
        elect, version = self.elect_legacy()
        with elect, version:
            with self.assertRaises(DeployLockError):
                self.app.run()
            self.assertEqual((self.runtime / 'election.json').read_bytes(), before)
            self.paths.lock.chmod(0o600)
            self.assertEqual(self.app.run(), 0)
        self.assertEqual((self.runtime / 'election.json').read_bytes(), self.election().raw)

    def test_an_open_legacy_host_stops_no_edge(self):
        self.calls.clear()
        self.app.run()
        self.assertNotIn(STOP_CADDY, self.commands())
        self.assertEqual(self.warnings('holds'), [])

    def test_a_running_caddy_stops_at_the_next_run_for_a_hold_or_a_closed_ledger(self):
        cases = (('canonical hold', self.canonical_hold, 'hold'),
                 ('no projection', lambda: (self.paths.holds_state / 'ingress-capability.json').unlink(), 'projection'),
                 ('unreadable ledger', lambda: (self.paths.state / 'deploy-hold-ownership.json').write_bytes(b'{'), 'unreadable'))
        for label, prepare, reason in cases:
            with self.subTest(label):
                self.setUp()
                prepare()
                self.calls.clear()
                self.app.run()
                self.assertIn(STOP_CADDY, self.commands())
                self.assertEqual(self.warnings('holds'), ['edges stopped: ' + reason])

    def test_an_unproven_stop_fails_the_run_before_the_election(self):
        self.canonical_hold()
        runner = self.app.host.runner

        def stuck(args, **kwargs):
            if list(getattr(args, 'argv', args)) == STOP_CADDY:
                self.calls.append((STOP_CADDY, None))
                return b''
            return runner(args, **kwargs)
        self.app.host.runner = stuck
        publish, version = self.elect_legacy()
        with publish as called, version:
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result(), ('failed', 'holds', 'edge stop unproven'))
        self.assertEqual(called.call_count, 0)
        self.assertFalse(self.runtime.exists())

    def test_closers_hold_and_stop_caddy_while_a_backup_job_is_pending(self):
        self.paths.backup_lock.with_name('active-job').touch()
        cases = (('stopped journal', lambda: self.stopped_journal(), ('skipped', 'backup')),
                 ('contract refusal', lambda: (self.paths.state / 'contracts.json').write_bytes(b'{'), ('failed', 'recovery')))
        for label, prepare, outcome in cases:
            with self.subTest(label):
                self.paths.hold.unlink(missing_ok=True)
                (self.paths.holds_state / 'holds/deploy-hold').unlink(missing_ok=True)
                prepare()
                self.calls.clear()
                self.app.run()
                self.assertEqual(self.result()[:2], outcome)
                self.assertTrue(self.paths.hold.exists())
                self.assertIn(STOP_CADDY, self.commands())
                (self.paths.state / 'contracts.json').unlink(missing_ok=True)
                self.state.data['journal'] = None
                self.state.save()

    def stopped_journal(self):
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='stopped', step='recovery', authorization=None)
        self.state.save()

    def test_the_legacy_caddy_start_runs_after_recovery_only_on_a_reconciled_open_run(self):
        order = []
        recover = self.app_recover(order)
        publish, version = self.elect_legacy()
        runner = self.app.host.runner

        def record(args, **kwargs):
            if list(getattr(args, 'argv', args)) == START_CADDY:
                order.append('start')
            return runner(args, **kwargs)
        self.app.host.runner = record
        with publish, version, recover:
            self.app.run()
        self.assertEqual(order, ['recover', 'start'])
        self.assertEqual(self.warnings('election'), [])
        self.assertFalse(self.owed.exists())
        self.assertTrue((self.runtime / 'election.json').exists())

    def app_recover(self, order):
        original = run_test.r.Activator.recover

        def recover(activator):
            order.append('recover')
            return original(activator)
        return mock.patch('updater.deploy_run.Activator.recover', autospec=True, side_effect=recover)

    def test_a_skipped_start_writes_its_fixed_warning(self):
        cases = (('interrupted install', dict(interrupted_install=True), 'caddy start skipped: holds not reconciled'),
                 ('stopped journal', dict(enforce_stopped=True), 'caddy start skipped: ingress closed'),
                 ('pending secrets', dict(secret_pending=True), 'caddy start skipped: ingress closed'))
        for label, patched, message in cases:
            with self.subTest(label):
                self.setUp()
                patches = [mock.patch('updater.deploy_run.Activator.' + name, return_value=value)
                           for name, value in patched.items() if name != 'secret_pending']
                patches += [mock.patch.object(self.app, 'secret_pending', return_value=True)] if 'secret_pending' in patched else []
                patches += [mock.patch('updater.deploy_run.Activator.secure_ingress')]
                publish, version = self.elect_legacy()
                self.calls.clear()
                with publish, version:
                    for patch in patches:
                        patch.start()
                    try:
                        self.app.run()
                    finally:
                        for patch in patches:
                            patch.stop()
                self.assertNotIn(START_CADDY, self.commands())
                self.assertEqual(self.warnings('election'), [message])
                self.assertTrue(self.owed.exists())

    def test_an_owed_start_outlives_a_backup_early_return_and_starts_caddy_once(self):
        active = self.paths.backup_lock.with_name('active-job')
        active.touch()
        publish, version = self.elect_legacy()
        self.calls.clear()
        with publish, version:
            self.assertEqual(self.app.run(), 0)
            self.assertEqual(self.result()[:2], ('skipped', 'backup'))
            self.assertEqual(self.owed.read_bytes(),
                             hashlib.sha256((self.runtime / 'election.json').read_bytes()).hexdigest().encode() + b'\n')
            self.assertNotIn(START_CADDY, self.commands())
            active.unlink()
            self.app.run()
            self.assertFalse(self.owed.exists())
            self.app.run()
        self.assertEqual(self.commands().count(START_CADDY), 1)
        self.assertEqual(self.warnings('election'), [])

    def test_an_owed_start_outlives_a_recovery_early_return(self):
        self.state.data['journal'] = dict(target=self.new.hash, previous=self.old.hash, baseline=7, restart_postgres=False,
                                          status='rolled_back', step='complete', authorization=None)
        self.state.save()
        publish, version = self.elect_legacy()
        self.calls.clear()
        with publish, version, mock.patch('updater.deploy_run.Activator.recover', return_value='failed'):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()[:2], ('failed', 'recovery'))
        self.assertTrue(self.owed.exists())
        self.assertNotIn(START_CADDY, self.commands())
        self.app.run()
        self.assertEqual(self.commands().count(START_CADDY), 1)
        self.assertFalse(self.owed.exists())

    def test_after_a_reboot_an_election_without_an_owed_start_never_starts_caddy(self):
        self.boot_initializer('0' * 32, owe=True)
        shutil.rmtree(self.runtime)
        self.boot_initializer('1' * 32)
        self.calls.clear()
        self.app.run()
        self.assertNotIn(START_CADDY, self.commands())
        self.assertEqual(os.listdir(self.runtime), ['election.json'])
        self.assertEqual(self.warnings('election'), [])

    def mode_file(self, data, failure=None):
        self.paths.mode.write_bytes(data)
        self.paths.mode.chmod(0o644)
        real = Path.read_text

        def read_text(path, *args, **kwargs):
            if path == self.paths.mode and failure is not None:
                raise failure
            return real(path, *args, **kwargs)
        return mock.patch.object(Path, 'read_text', autospec=True, side_effect=read_text)

    def test_a_bad_mode_file_fails_at_configuration_after_steps_one_to_seven(self):
        cases = (('invalid', lambda: self.mode_file(b'bogus\n')),
                 ('not text', lambda: self.mode_file(b'\xff\n')),
                 ('missing', lambda: None),
                 ('unreadable', lambda: self.mode_file(b'verify\n', PermissionError('denied'))),
                 ('unsafe mode', lambda: (self.mode_file(b'verify\n'), self.paths.mode.chmod(0o664))[0]),
                 ('symlink', lambda: self.paths.mode.symlink_to(self.paths.policy)),
                 ('directory', lambda: self.paths.mode.mkdir()))
        for label, prepare in cases:
            for host in ('open', 'hold', 'stopped journal'):
                with self.subTest(label, host=host):
                    self.setUp()
                    if host == 'hold':
                        self.canonical_hold()
                    elif host == 'stopped journal':
                        self.stopped_journal()
                    self.boot_initializer('0' * 32, owe=True)
                    self.paths.mode.unlink()
                    reading = prepare() or contextlib.nullcontext()
                    order = []
                    self.calls.clear()
                    with self.app_recover(order), reading:
                        self.assertEqual(self.app.run(), 1)
                    self.assertEqual(self.result(), ('failed', 'configuration', CONFIGURATION))
                    self.assertEqual(order, [] if host == 'stopped journal' else ['recover'])
                    self.assertFalse(self.owed.exists())
                    self.assertEqual(self.warnings('holds'), ['edges stopped: hold'] if host == 'hold' else [])
                    self.assertEqual(STOP_CADDY in self.commands(), host != 'open')
                    self.assertEqual(self.commands().count(START_CADDY), {'open': 1, 'hold': 2, 'stopped journal': 0}[host])
                    self.assertEqual(self.warnings('election'), ['caddy start skipped: ingress closed'] if host == 'stopped journal' else [])
                    self.assertEqual(self.paths.hold.exists(), host == 'stopped journal')

    def test_an_interrupted_mode_read_stays_an_interruption(self):
        with self.mode_file(b'verify\n', InterruptedError('interrupted')):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result(), ('failed', 'configuration', 'command failed or run interrupted'))

    def test_a_transient_owed_read_error_fails_the_run_at_election_and_keeps_the_record(self):
        real_open, real_read = deploy_ingress_projection.open_file, deploy_ingress_projection.read_stable
        for reason, message in (('io', 'caddy-start-owed unreadable'), ('denied', 'caddy-start-owed permission denied')):
            with self.subTest(reason):
                self.setUp()

                def open_file(name, fd, label):
                    if name == 'caddy-start-owed' and reason == 'denied':
                        raise deploy_ingress_projection.Unreadable('denied', label + ' permission denied')
                    return real_open(name, fd, label)

                def read_stable(fd, limit, label, check):
                    if label == 'caddy-start-owed' and reason == 'io':
                        raise deploy_ingress_projection.Unreadable('io', label + ' unreadable')
                    return real_read(fd, limit, label, check)
                publish, version = self.elect_legacy()
                order = []
                self.calls.clear()
                with publish, version:
                    with mock.patch.object(deploy_ingress_projection, 'open_file', side_effect=open_file), \
                            mock.patch.object(deploy_ingress_projection, 'read_stable', side_effect=read_stable), \
                            self.app_recover(order):
                        self.assertEqual(self.app.run(), 1)
                    self.assertEqual(self.result(), ('failed', 'election', message))
                    self.assertEqual(order, ['recover'])
                    self.assertTrue(self.owed.exists())
                    self.assertNotIn(START_CADDY, self.commands())
                    self.app.run()
                self.assertEqual(self.commands().count(START_CADDY), 1)
                self.assertFalse(self.owed.exists())

    def test_a_failure_while_publishing_the_election_fails_at_election_before_any_closer(self):
        order = []
        with mock.patch('updater.deploy_run.publish_election', side_effect=TypeError('broken')), \
                mock.patch('updater.deploy_run.Activator.enforce_stopped', side_effect=AssertionError('closer ran')), \
                self.app_recover(order):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result(), ('failed', 'election', 'command failed or run interrupted'))
        self.assertEqual(order, [])

    def test_a_closer_failure_after_the_election_still_reports_recovery(self):
        with mock.patch('updater.deploy_run.Activator.enforce_stopped', side_effect=ValueError('closer failed')):
            self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result(), ('failed', 'recovery', 'closer failed'))

    def test_a_hold_written_after_the_edge_check_is_reopened_by_recovery_before_the_owed_start(self):
        original = run_test.r.Activator.recover

        def recover(activator):
            self.canonical_hold()
            return original(activator)
        publish, version = self.elect_legacy()
        self.calls.clear()
        with publish, version, mock.patch('updater.deploy_run.Activator.recover', autospec=True, side_effect=recover):
            self.app.run()
        self.assertEqual(self.commands().count(START_CADDY), 2)
        self.assertEqual(self.warnings('election'), [])
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.owed.exists())
        self.assertTrue((self.runtime / 'election.json').exists())

    def test_a_hold_written_after_recovery_skips_the_owed_start_on_the_live_closure_check(self):
        original, start = run_test.r.Activator.recover, run_test.r.start_election

        def recover(activator):
            recovered = original(activator)
            self.canonical_hold()
            return recovered
        publish, version = self.elect_legacy()
        self.calls.clear()
        with publish, version, mock.patch('updater.deploy_run.Activator.recover', autospec=True, side_effect=recover), \
                mock.patch('updater.deploy_run.start_election', side_effect=start) as started:
            self.app.run()
        self.assertEqual(started.call_count, 1)
        kwargs = dict(started.call_args.kwargs)
        self.assertEqual((kwargs.pop('reconciled'), kwargs.pop('closed'), kwargs.pop('outcome')), (True, False, None))
        self.assertEqual(kwargs, {})
        self.assertNotIn(START_CADDY, self.commands())
        self.assertEqual(self.warnings('election'), ['caddy start skipped: ingress closed'])
        self.assertFalse(self.owed.exists())
        self.assertTrue((self.runtime / 'election.json').exists())
        self.assertEqual(self.paths.hold.read_bytes(), b'held\n')

    def test_a_failed_start_keeps_the_owed_start_for_the_next_run(self):
        runner, failures = self.app.host.runner, [run_test.CommandError('command failed', returncode=1)]

        def flaky(args, **kwargs):
            if list(getattr(args, 'argv', args)) == START_CADDY and failures:
                self.calls.append((START_CADDY, None))
                raise failures.pop()
            return runner(args, **kwargs)
        self.app.host.runner = flaky
        publish, version = self.elect_legacy()
        self.calls.clear()
        with publish, version:
            self.app.run()
            self.assertEqual(self.warnings('election'), ['caddy start failed: command error'])
            self.assertTrue(self.owed.exists())
            self.app.run()
            self.assertFalse(self.owed.exists())
            self.app.run()
        self.assertEqual(self.commands().count(START_CADDY), 2)
        self.assertEqual(self.warnings('election'), ['caddy start failed: command error'])

NAMES = tuple(name for name in vars(RunOrderTest) if name.startswith('test_'))


def load_tests(loader, tests, pattern):
    suite = unittest.TestSuite()
    for name in NAMES:
        suite.addTest(RunOrderTest(name))
    return suite


if __name__ == '__main__':
    unittest.main()
