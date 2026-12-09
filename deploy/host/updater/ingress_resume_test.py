import hashlib
import os
import unittest
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_deploy_lock as deploy_lock
from . import deploy_ingress_resume as resume
from .deploy_contract import Selection
from .deploy_host import Host
from .deploy_ingress_lock import acquire
from . import deploy_ingress_projection as projection
from .deploy_ingress_files import Unreadable
from .deploy_ingress_projection import Projections
from .deploy_io import CommandError, StopRequested
from .deploy_store import Paths
from .ingress_host_fixture import HostFixture
from .ingress_projection_test import selection
from .ingress_support_test import Contracts


BOOT = '0123456789abcdef0123456789abcdef'


class ResumeElectionTest(HostFixture):
    def setUp(self):
        super().setUp()
        self.paths = Paths(self.root)
        self.paths.trusted_owner, self.paths.trusted_group = self.owner, self.group
        self.write_state()
        self.election = self.root / 'run/trachuan-ingress/election.json'
        path = self.root / 'run/trachuan-deploy.lock'
        self.lock_fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o600)
        os.chmod(path, 0o600)
        self.addCleanup(os.close, self.lock_fd)
        import fcntl
        fcntl.flock(self.lock_fd, fcntl.LOCK_EX)

    def seed(self, mode='legacy'):
        import hashlib
        value = selection(mode=mode, helper=hashlib.sha256((self.libexec / 'ingress-hold.py').read_bytes()).hexdigest(),
                          updater=self.version, floor='0' if mode == 'legacy' else '15')
        path = self.state_dir / 'ingress-capability.json'
        path.write_bytes(value.raw)
        path.chmod(0o644)

    def run_resume(self):
        return resume.resume_election(self.paths, self.version, Contracts(Selection.of({})), lambda: BOOT, self.lock_fd)

    def test_missing_election_on_a_legacy_host_elects_under_the_held_lock(self):
        self.seed()
        self.assertEqual(self.run_resume(), ('elected', 'legacy'))
        self.assertTrue(self.election.exists())
        owed = self.election.with_name('caddy-start-owed')
        self.assertEqual(owed.read_bytes(), hashlib.sha256(self.election.read_bytes()).hexdigest().encode() + b'\n')
        owed.unlink()
        self.assertIsNone(self.run_resume())
        self.assertFalse(owed.exists())

    def test_blocked_projection_missing_state_or_projection_does_nothing(self):
        for label, prepare in (('blocked', lambda: self.seed('blocked')), ('no projection', lambda: None),
                               ('no state', lambda: (self.seed(), (self.deploy_dir / 'state.json').unlink())),
                               ('unreadable', lambda: (self.state_dir / 'ingress-capability.json').write_bytes(b'{}'))):
            with self.subTest(label):
                self.setUp()
                prepare()
                with mock.patch.object(resume, 'elect', side_effect=AssertionError('elected')):
                    self.assertIsNone(self.run_resume())
                self.assertFalse(self.election.exists())

    def test_only_a_current_valid_election_is_kept_and_anything_else_is_republished(self):
        self.seed()
        self.assertEqual(self.run_resume(), ('elected', 'legacy'))
        current, owed = self.election.read_bytes(), self.election.with_name('caddy-start-owed')
        owed.unlink()
        with mock.patch.object(resume, 'elect', side_effect=AssertionError('elected')):
            self.assertIsNone(self.run_resume())
        value = codec.decode('BootElection', current).value()
        stale = [codec.build('BootElection', dict(value, **change)).raw
                 for change in (dict(boot='f' * 32), dict(projection='f' * 64), dict(mode='enabled'))]
        cases = [(raw, 0o644) for raw in (*stale, b'{', b'', current[:-2])] + [(current, 0o600), (current, 0o664)]
        for raw, mode in cases:
            with self.subTest(raw=raw, mode=oct(mode)):
                self.election.write_bytes(raw)
                self.election.chmod(mode)
                self.assertEqual(self.run_resume(), ('elected', 'legacy'))
                self.assertEqual(self.election.read_bytes(), current)
                self.assertEqual(self.election.stat().st_mode & 0o777, 0o644)
                self.assertEqual(owed.read_bytes(), hashlib.sha256(current).hexdigest().encode() + b'\n')
                owed.unlink()
        self.election.parent.chmod(0o775)
        with mock.patch.object(resume, 'elect', return_value=('closed', 'x')) as called:
            self.assertEqual(self.run_resume(), ('closed', 'x'))
        called.assert_called_once()

    def test_resume_repairs_an_unfinished_runtime_directory_only_under_the_holds_lock(self):
        self.seed()
        self.election.parent.mkdir(mode=0o700)
        self.election.parent.chmod(0o700)
        with self.unlocked_repairs() as repairs:
            self.assertEqual(self.run_resume(), ('elected', 'legacy'))
        self.assertEqual(repairs, [])
        self.assertEqual(self.election.parent.stat().st_mode & 0o777, 0o755)
        self.assertTrue(self.election.exists())

    def test_inherited_lock_descriptor_is_passed(self):
        self.seed()
        with mock.patch.object(resume, 'elect', return_value=('closed', 'x')) as called:
            self.run_resume()
        self.assertEqual(called.call_args.kwargs['environ'], {deploy_lock.ENV: str(self.lock_fd)})
        self.assertIs(called.call_args.kwargs['owe'], True)



START = ['systemctl', '--user', 'start', 'trachuan-caddy.service']
SHOW = ['systemctl', '--user', 'show', '--property=ActiveState', '--value', 'trachuan-caddy.service']


class Runner:
    def __init__(self, state=b'active\n', failure=None):
        self.calls, self.state, self.failure = [], state, failure

    def __call__(self, command, **kwargs):
        argv = list(command.argv)
        self.calls.append((argv, kwargs))
        if argv == START and self.failure is not None:
            raise self.failure
        return self.state


ELECTION = codec.build('BootElection', dict(version=1, boot=BOOT, projection='a' * 64, mode='legacy'))
ELECTED = (None, ('elected', 'legacy'), ('elected', 'enabled'))


class BarrierStartTest(HostFixture):
    def setUp(self):
        super().setUp()
        self.paths = Paths(self.root)
        self.paths.trusted_owner, self.paths.trusted_group = self.owner, self.group
        self.runtime = self.root / 'run/trachuan-ingress'
        self.owed = self.runtime / 'caddy-start-owed'
        self.projection = self.state_dir / 'ingress-capability.json'
        self.projection.write_bytes(selection().raw)
        self.projection.chmod(0o644)

    def elect(self, owe=True, election=ELECTION):
        store = Projections(self.root_fd, self.owner, self.group)
        try:
            with acquire(self.root_fd, self.owner, timeout=0) as lock:
                store.elect(election, lock, owe=owe)
        finally:
            store.close()

    def publish(self, outcome, runner):
        host, result = Host(self.paths, runner=runner), []
        effect = dict(side_effect=outcome) if isinstance(outcome, BaseException) else dict(return_value=outcome)
        with mock.patch.object(resume, 'running_version', return_value='a' * 64), \
                mock.patch.object(resume, 'resume_election', **effect):
            self.assertIsNone(resume.publish_election(host.paths, None, host, result))
        self.assertEqual(runner.calls, [])
        return result

    def start(self, runner, reconciled=True, closed=False):
        host, result = Host(self.paths, runner=runner), []
        resume.start_election(self.paths, host, result, reconciled=reconciled, closed=closed)
        self.assertEqual((host.unverified_ingress, host.edge_cancelled), (False, False))
        return result

    def messages(self, result):
        self.assertEqual({(item['level'], item['step']) for item in result} - {('warning', 'election')}, set())
        return [item['message'] for item in result]

    def test_publish_reports_only_a_closed_election(self):
        for outcome in (*ELECTED, ('closed', 'support mismatch'), ValueError('broken')):
            with self.subTest(outcome=repr(outcome)):
                result = self.publish(outcome, Runner())
                self.assertEqual(self.messages(result), [] if outcome in ELECTED else
                                 ['ingress election closed: ' + ('support mismatch' if isinstance(outcome, tuple)
                                                                 else 'undecided: ValueError')])

    def test_publish_never_runs_without_an_installed_updater(self):
        with mock.patch.object(resume, 'running_version', return_value=None), \
                mock.patch.object(resume, 'resume_election', side_effect=AssertionError('elected')):
            self.assertIsNone(resume.publish_election(None, None, None, []))

    def test_an_owed_legacy_start_runs_once_then_reads_its_state_and_is_removed(self):
        self.elect()
        runner = Runner()
        self.assertEqual(self.start(runner), [])
        self.assertEqual([argv for argv, _ in runner.calls], [START, SHOW])
        self.assertGreater(runner.calls[0][1]['timeout'], 180)
        self.assertNotIn('cancel', runner.calls[0][1])
        self.assertFalse(self.owed.exists())
        self.assertTrue((self.runtime / 'election.json').exists())
        runner.calls.clear()
        self.assertEqual(self.start(runner), [])
        self.assertEqual(runner.calls, [])

    def test_a_failed_start_or_inactive_caddy_is_only_a_fixed_warning(self):
        cases = (('failed', Runner(state=b'failed\n'), [START, SHOW], 'failed'),
                 ('activating', Runner(state=b'activating\n'), [START, SHOW], 'activating'),
                 ('timeout', Runner(failure=CommandError('command timed out', reason='timeout')), [START], 'timeout'),
                 ('command', Runner(failure=CommandError('command failed', returncode=1)), [START], 'command error'),
                 ('os', Runner(failure=OSError('unavailable')), [START], 'command error'),
                 ('value', Runner(failure=ValueError('invalid user command')), [START], 'command error'))
        for label, runner, calls, reason in cases:
            with self.subTest(label):
                self.elect()
                result = self.start(runner)
                self.assertEqual([argv for argv, _ in runner.calls], calls)
                self.assertEqual(self.messages(result), ['caddy start failed: ' + reason])
                self.assertTrue(self.owed.exists())
        runner = Runner()
        self.assertEqual(self.start(runner), [])
        self.assertEqual([argv for argv, _ in runner.calls], [START, SHOW])
        self.assertFalse(self.owed.exists())

    def test_an_interruption_stops_the_run_and_keeps_the_owed_start(self):
        interrupted = CommandError('command failed')
        interrupted.__cause__ = InterruptedError()
        for failure in (interrupted, StopRequested('updater interrupted'), KeyboardInterrupt()):
            with self.subTest(type(failure).__name__):
                self.elect()
                with self.assertRaises(type(failure)):
                    self.start(Runner(failure=failure))
                self.assertTrue(self.owed.exists())

    def test_a_run_without_reconciled_holds_or_with_a_closer_skips_and_removes_the_owed_start_only_under_a_deploy_hold(self):
        for held in (True, False):
            for reconciled, closed, message in ((False, False, 'caddy start skipped: holds not reconciled'),
                                                (False, True, 'caddy start skipped: holds not reconciled'),
                                                (True, True, 'caddy start skipped: ingress closed')):
                with self.subTest(held=held, reconciled=reconciled, closed=closed):
                    self.setUp()
                    self.elect()
                    if held:
                        (self.state_dir / 'deploy-hold').write_bytes(b'held\n')
                    runner = Runner()
                    self.assertEqual(self.messages(self.start(runner, reconciled=reconciled, closed=closed)), [message])
                    self.assertEqual(runner.calls, [])
                    self.assertEqual(self.owed.exists(), not held)

    def test_a_closure_found_at_the_start_skips_and_removes_the_owed_start_only_under_a_deploy_hold(self):
        cases = (('canonical deploy hold', lambda: (self.state_dir / 'deploy-hold').write_bytes(b'held\n')),
                 ('canonical restore hold', lambda: (self.state_dir / 'restore-hold').write_bytes(b'held\n')),
                 ('no projection', lambda: self.projection.unlink()),
                 ('blocked projection', lambda: self.projection.write_bytes(selection(mode='blocked', floor='15').raw)),
                 ('unreadable projection', lambda: self.projection.chmod(0o600)),
                 ('ledger not open', lambda: (self.deploy_dir / 'deploy-hold-ownership.json').write_bytes(b'{')))
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                self.elect()
                prepare()
                runner = Runner()
                self.assertEqual(self.messages(self.start(runner)), ['caddy start skipped: ingress closed'])
                self.assertEqual(runner.calls, [])
                self.assertEqual(self.owed.exists(), label != 'canonical deploy hold')
                self.assertTrue((self.runtime / 'election.json').exists())

    def test_a_discharge_removes_only_the_record_it_acted_on(self):
        other = codec.build('BootElection', dict(version=1, boot='f' * 32, projection='a' * 64, mode='legacy'))
        for label, change in (('republished owing', lambda: self.elect(election=other)),
                              ('republished owing nothing', lambda: self.elect(owe=False, election=other)),
                              ('withdrawn', lambda: self.owed.unlink())):
            with self.subTest(label):
                self.setUp()
                self.elect()
                runner = Runner()

                def start(command, **kwargs):
                    if list(command.argv) == START:
                        change()
                    return runner(command, **kwargs)
                self.assertEqual(self.start(start), [])
                self.assertEqual([argv for argv, _ in runner.calls], [START, SHOW])
                expected = hashlib.sha256(other.raw).hexdigest().encode() + b'\n'
                self.assertEqual(self.owed.read_bytes() if self.owed.exists() else None,
                                 expected if label == 'republished owing' else None)

    def test_a_transient_read_error_fails_the_start_and_keeps_the_owed_record(self):
        real_open, real_read = projection.open_file, projection.read_stable
        for name in ('caddy-start-owed', 'election.json'):
            for reason in ('io', 'denied'):
                with self.subTest(name=name, reason=reason):
                    self.setUp()
                    self.elect()
                    before = self.owed.read_bytes()

                    def open_file(target, fd, label):
                        if target == name and reason == 'denied':
                            raise Unreadable('denied', label + ' permission denied')
                        return real_open(target, fd, label)

                    def read_stable(fd, limit, label, check):
                        if label == name and reason == 'io':
                            raise Unreadable('io', label + ' unreadable')
                        return real_read(fd, limit, label, check)
                    runner = Runner()
                    with mock.patch.object(projection, 'open_file', side_effect=open_file), \
                            mock.patch.object(projection, 'read_stable', side_effect=read_stable), \
                            self.assertRaises(Unreadable) as caught:
                        self.start(runner)
                    self.assertEqual(caught.exception.reason, reason)
                    self.assertEqual(runner.calls, [])
                    self.assertEqual(self.owed.read_bytes(), before)
                    runner = Runner()
                    self.assertEqual(self.start(runner), [])
                    self.assertEqual([argv for argv, _ in runner.calls], [START, SHOW])
                    self.assertFalse(self.owed.exists())

    def test_without_an_owed_start_naming_the_election_nothing_starts_or_warns(self):
        other = codec.build('BootElection', dict(version=1, boot='f' * 32, projection='a' * 64, mode='legacy'))
        cases = (('reboot', lambda: None),
                 ('runtime only', lambda: (self.runtime.mkdir(mode=0o755), self.runtime.chmod(0o755))),
                 ('no record', lambda: self.elect(owe=False)),
                 ('other election', lambda: (self.elect(), (self.runtime / 'election.json').write_bytes(other.raw))),
                 ('withdrawn', lambda: (self.elect(), (self.runtime / 'election.json').unlink())),
                 ('malformed', lambda: (self.elect(), self.owed.write_bytes(b'0' * 64 + b'\n'))),
                 ('unsafe', lambda: (self.elect(), self.owed.chmod(0o644))))
        for label, prepare in cases:
            for reconciled, closed in ((True, False), (False, False), (True, True)):
                with self.subTest(label, reconciled=reconciled, closed=closed):
                    self.setUp()
                    prepare()
                    runner = Runner()
                    self.assertEqual(self.start(runner, reconciled=reconciled, closed=closed), [])
                    self.assertEqual(runner.calls, [])
                    self.assertFalse(os.path.lexists(self.owed))


if __name__ == '__main__':
    unittest.main()
