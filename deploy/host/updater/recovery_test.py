import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import unittest
from unittest import mock

from updater.activation_test import ActivationFixture, Crash
from updater.test_user_support import fake_argv, fake_runner
from updater.deploy_user import UserCommand
from updater.deploy_ingress_closing import ClosingBlocked
from updater.deploy_io import CommandError, StopRequested, canonical, stop
from updater.deploy_state import State
from updater.deploy_verify import pull_image
from updater.deploy_run import Updater


class TransferTest(ActivationFixture, unittest.TestCase):
    def setUp(self):
        previous = os.umask(0o077)
        self.addCleanup(os.umask, previous)
        super().setUp()
        self.transfers = []
        self.host.runner = self.separate_user

    def separate_user(self, args, input=None, **kwargs):
        if not isinstance(args, UserCommand):
            return self.runner(args, input=input, **kwargs)
        args = fake_argv(args)
        for arg in args:
            if arg.startswith(str(self.paths.bundles)) or arg.startswith(str(self.paths.state)):
                raise CommandError('separate user cannot traverse root private paths')
        if args[:3] == ['python3', '-I', '-c']:
            destination = Path(args[-2])
            self.assertIn(destination.parent, (self.paths.quadlet, self.paths.user_units,
                                              self.paths.host / 'quadlet', self.paths.host / 'systemd'))
            result = subprocess.run([sys.executable, *args[1:]], input=input, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.transfers.append((destination, input))
            self.assertEqual(destination.read_bytes(), input)
            self.assertEqual(destination.stat().st_uid, os.getuid())
            self.assertEqual(destination.stat().st_mode & 0o777, int(args[-1], 8))
            return result.stdout
        return self.runner(args, input=input, **kwargs)

    def test_recovery_streams_private_bundle_content_to_user_destination(self):
        self.paths.postgres_unit.write_bytes(b'changed\n')
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        directory = self.store.unpack(self.old)
        self.assertEqual(directory.stat().st_mode & 0o777, 0o700)
        self.assertEqual(self.engine.recover(), 'rolled_back')
        wanted = self.old.files['quadlet/trachuan-postgres.container'].replace(
            b'@POSTGRES_IMAGE@', self.old.manifest['images']['postgres'].encode())
        self.assertIn((self.paths.postgres_unit, wanted), self.transfers)

    def test_bundle_installer_streams_every_user_directory_template(self):
        steps = Path(__file__).parents[1] / 'install-steps.sh'
        source = steps.read_text()
        directory = self.store.unpack(self.old)
        (directory / 'systemd').mkdir()
        (directory / 'systemd/trachuan-backup.service').write_bytes(b'[Service]\n')
        for name in ('systemd', 'quadlet'):
            (self.paths.host / name).mkdir()
        helper = steps.parent / 'updater/deploy_transfer.py'
        (directory / 'updater').mkdir()
        (directory / 'updater/deploy_transfer.py').write_bytes(helper.read_bytes())
        source = source.replace('/srv/trachuan/host/', str(self.paths.host) + '/')
        user = self.paths.root / 'user-runner.py'
        user.write_text('import pathlib, subprocess, sys\n'
                        'args = sys.argv[1:]\n'
                        'private = sys.argv[1]\n'
                        'assert not any(arg.startswith(private) for arg in args[1:])\n'
                        'assert args[1:4] == ["python3", "-I", "-c"]\n'
                        'raise SystemExit(subprocess.run(args[1:]).returncode)\n')
        prelude = ('set -euo pipefail\n' + source +
                   'bundle=' + shlex.quote(str(directory)) + '\n'
                   'fail() { exit 1; }\n'
                   'as_user() { ' + shlex.join([sys.executable, str(user), str(directory)]) + ' "$@"; }\n')
        result = subprocess.run(['bash', '-c', prelude + 'install_host_templates\n'], capture_output=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        for name in ('systemd', 'quadlet'):
            for template in (directory / name).iterdir():
                destination = self.paths.host / name / template.name
                self.assertEqual(destination.read_bytes(), template.read_bytes())
                self.assertEqual(destination.stat().st_mode & 0o777, 0o644)


class CachedImageTest(unittest.TestCase):
    def setUp(self):
        self.image = 'ghcr.io/dannyota/trachuan-postgres@sha256:' + 'a' * 64
        self.calls = []

    def test_cached_digest_is_inspected_without_registry_pull(self):
        def runner(args, **kwargs):
            args = fake_argv(args)
            self.calls.append(args)
            if 'pull' in args:
                raise CommandError('registry unavailable')
            return canonical([{'RepoDigests': [self.image]}])
        pull_image(self.image, runner)
        self.assertEqual(self.calls, [['podman', 'image', 'inspect', self.image]])

    def test_absent_image_is_pulled_then_digest_checked(self):
        cached = []
        def runner(args, **kwargs):
            args = fake_argv(args)
            self.calls.append(args)
            if 'pull' in args:
                cached.append(True)
                return b''
            if not cached:
                raise CommandError('absent', returncode=1)
            return canonical([{'RepoDigests': [self.image]}])
        pull_image(self.image, runner)
        self.assertEqual([args[1:-1] for args in self.calls],
                         [['image', 'inspect'], ['image', 'exists'], ['pull'], ['image', 'inspect']])

    def test_local_storage_failure_does_not_pull(self):
        def runner(args, **kwargs):
            args = fake_argv(args)
            self.calls.append(args)
            raise CommandError('storage unavailable', returncode=125)
        with self.assertRaises(CommandError):
            pull_image(self.image, runner)
        self.assertFalse(any('pull' in args for args in self.calls))

    def test_cached_and_pulled_digest_mismatches_are_rejected(self):
        for cached in (False, True):
            with self.subTest(cached=cached):
                present = [cached]
                def runner(args, **kwargs):
                    args = fake_argv(args)
                    if 'pull' in args:
                        present[0] = True
                        return b''
                    if not present[0]:
                        raise CommandError('absent', returncode=1)
                    return canonical([{'RepoDigests': []}])
                with self.assertRaisesRegex(ValueError, 'local digest mismatch'):
                    pull_image(self.image, runner)


def timed_out():
    try:
        raise subprocess.TimeoutExpired('host command', 600)
    except subprocess.TimeoutExpired as error:
        try:
            raise CommandError('command failed') from error
        except CommandError as wrapped:
            return wrapped


class PullRetryTest(unittest.TestCase):
    def setUp(self):
        self.image = 'ghcr.io/dannyota/trachuan-postgres@sha256:' + 'a' * 64
        self.calls = []
        self.pulls = []

    def runner_for(self, pull_results, digests):
        pending = list(pull_results)
        pulled = []
        def runner(args, **kwargs):
            args = fake_argv(args)
            self.calls.append(args)
            if 'pull' in args:
                self.pulls.append((args, kwargs))
                result = pending.pop(0)
                if result is not None:
                    raise result
                pulled.append(True)
                return b''
            if not pulled:
                raise CommandError('absent', returncode=1)
            return canonical([{'RepoDigests': digests}])
        return runner

    def inspects_after_pull(self):
        index = max(i for i, args in enumerate(self.calls) if 'pull' in args)
        return [args for args in self.calls[index + 1:] if 'inspect' in args]

    def test_timeout_is_retried_once_with_same_arguments(self):
        runner = self.runner_for([timed_out(), None], [self.image])
        pull_image(self.image, runner)
        self.assertEqual(len(self.pulls), 2)
        self.assertEqual(self.pulls[0], self.pulls[1])
        self.assertEqual(self.pulls[0][1], {'timeout': 600})
        self.assertEqual(len(self.inspects_after_pull()), 1)

    def test_second_timeout_raises_without_inspect(self):
        runner = self.runner_for([timed_out(), timed_out()], [self.image])
        with self.assertRaises(CommandError):
            pull_image(self.image, runner)
        self.assertEqual(len(self.pulls), 2)
        self.assertEqual(self.calls[-1][1:], ['pull', self.image])

    def test_other_pull_failure_is_not_retried(self):
        runner = self.runner_for([CommandError('failed', returncode=125)], [self.image])
        with self.assertRaises(CommandError):
            pull_image(self.image, runner)
        self.assertEqual(len(self.pulls), 1)

    def test_stop_request_is_not_retried(self):
        try:
            raise InterruptedError('stop')
        except InterruptedError as stop:
            try:
                raise CommandError('command failed') from stop
            except CommandError as wrapped:
                error = wrapped
        runner = self.runner_for([error], [self.image])
        with self.assertRaises(CommandError) as caught:
            pull_image(self.image, runner)
        self.assertIs(caught.exception, error)
        self.assertEqual(len(self.pulls), 1)

    def test_digest_mismatch_after_retried_pull_is_rejected(self):
        runner = self.runner_for([timed_out(), None], [])
        with self.assertRaisesRegex(ValueError, 'local digest mismatch'):
            pull_image(self.image, runner)
        self.assertEqual(len(self.pulls), 2)


class RecoveryCacheTest(ActivationFixture, unittest.TestCase):
    def test_postgres_recovery_with_cached_image_ignores_unavailable_registry(self):
        self.paths.postgres_unit.write_bytes(b'changed\n')
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        def runner(args, **kwargs):
            args = fake_argv(args)
            if 'pull' in args:
                raise CommandError('registry unavailable')
            return self.runner(args, **kwargs)
        self.host.runner = runner
        self.assertEqual(self.engine.recover(), 'rolled_back')


class HousekeepingTest(ActivationFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.parent.mkdir(parents=True, exist_ok=True)
        self.paths.mode.write_text('activate\n')
        self.paths.policy.write_bytes(canonical(self.rules))
        self.app = Updater(self.paths, self.runner)
        self.app.phases = ('secrets', 'images')
        self.app.registry = mock.Mock()
        self.app.registry.fetch.return_value = self.new.directory
        self.app.registry.latest_rollback.return_value = None
        self.images = mock.patch('updater.deploy_run.Verifier.images')
        self.images.start()
        self.addCleanup(self.images.stop)
        secrets = mock.patch('updater.deploy_run.Secrets.run', return_value=True)
        secrets.start()
        self.addCleanup(secrets.stop)

    def test_stop_during_activation_does_not_start_recovery(self):
        with mock.patch.object(self.app.host, 'migrate', side_effect=StopRequested('stop')):
            with mock.patch('updater.deploy_run.Activator.recover', wraps=self.engine.recover) as recover:
                self.assertEqual(self.app.run(), 1)
        self.assertEqual(recover.call_count, 1)
        self.assertEqual(State(self.state.path).data['journal']['status'], 'started')
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'failed')

    def test_stop_during_recovery_keeps_journal_recoverable(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        with mock.patch.object(self.host, 'schema', side_effect=StopRequested('stop')):
            with self.assertRaises(StopRequested):
                self.engine.recover()
        self.assertEqual(State(self.state.path).data['journal']['status'], 'recovering')

    def edge_stop(self):
        self.addCleanup(stop.clear)
        runner = self.app.host.runner
        def run(args, **kwargs):
            if fake_argv(args)[-1] == 'https://trachuan.vn/':
                stop.request()
                raise StopRequested('stop')
            return runner(args, **kwargs)
        self.app.host.runner = run

    def assert_edge_cancelled(self):
        stops = [args for args, _ in self.calls if args == ['systemctl', '--user', 'stop', 'trachuan-caddy.service']]
        self.assertTrue(stops)
        self.assertTrue(self.paths.hold.exists())
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'failed')
        self.assertIn('caddy stop unproven', result['message'])

    def test_stop_on_activation_edge_probe_stops_caddy(self):
        self.edge_stop()
        self.assertEqual(self.app.run(), 1)
        self.assert_edge_cancelled()
        self.assertEqual(State(self.state.path).data['journal']['status'], 'started')

    def counting_after_a_stop_request(self):
        inner, after = self.app.host.runner, []

        def counting(args, **kwargs):
            if stop.requested() and fake_argv(args)[:3] == ['systemctl', '--user', 'stop']:
                after.append(kwargs.get('cancel'))
            return inner(args, **kwargs)
        self.app.host.runner = counting
        return after

    def test_a_stop_request_during_the_recovery_reopen_closes_once(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.edge_stop()
        after = self.counting_after_a_stop_request()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(after, [True])
        self.assertEqual(json.loads(self.paths.result.read_bytes())['message'].count('caddy stop'), 1)

    def test_a_stop_request_during_the_edge_probe_closes_once_and_words_the_result_from_that_close(self):
        self.edge_stop()
        after = self.counting_after_a_stop_request()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(after, [True])
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'failed')
        self.assertEqual(result['message'].count('caddy stop'), 1)
        self.assertIn('caddy stop unproven', result['message'])

    def test_failed_edge_cancel_is_reported(self):
        self.edge_stop()
        runner, probed = self.app.host.runner, []
        def run(args, **kwargs):
            if fake_argv(args)[-1] == 'https://trachuan.vn/':
                probed.append(fake_argv(args))
            if kwargs.get('cancel') and probed:
                raise CommandError('stop failed')
            return runner(args, **kwargs)
        self.app.host.runner = run
        self.assertEqual(self.app.run(), 1)
        self.assertTrue(self.paths.hold.exists())
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual(result['status'], 'failed')
        self.assertIn('caddy stop failed', result['message'])

    def test_stop_on_recovery_edge_probe_stops_caddy(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.edge_stop()
        self.assertEqual(self.app.run(), 1)
        self.assert_edge_cancelled()
        self.assertEqual(State(self.state.path).data['journal']['status'], 'recovering')

    def test_stop_after_verified_activation_keeps_caddy_running(self):
        self.addCleanup(stop.clear)
        self.app.phases = ('images', 'corpus')
        def later(*args):
            stop.request()
            raise StopRequested('stop')
        with mock.patch.object(self.app, 'corpus', side_effect=later):
            self.assertEqual(self.app.run(), 1)
        self.assertFalse(self.paths.hold.exists())
        self.assertNotEqual(self.calls[-1][0], ['systemctl', '--user', 'stop', 'trachuan-caddy.service'])
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'failed')

    def test_stop_during_failure_recovery_edge_stops_caddy(self):
        self.edge_stop()
        original = self.app.host.migrate
        calls = []
        def migrate():
            if not calls:
                calls.append(True)
                raise CommandError('activation failure')
            return original()
        with mock.patch.object(self.app.host, 'migrate', side_effect=migrate):
            self.assertEqual(self.app.run(), 1)
        self.assert_edge_cancelled()
        self.assertEqual(State(self.state.path).data['journal']['status'], 'recovering')

    def test_prune_failure_is_success_and_next_run_can_restart_caddy(self):
        self.paths.mode.write_text('activate\n')
        with mock.patch.object(self.app.store, 'prune', side_effect=OSError('synthetic prune failure')):
            self.assertEqual(self.app.run(), 0)
        state = State(self.state.path)
        self.assertEqual(state.data['journal']['status'], 'activated')
        self.assertEqual(state.data['active'], self.new.hash)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'ok')
        rows = [json.loads(line) for line in self.paths.log.read_bytes().splitlines()]
        self.assertTrue(any(row.get('level') == 'warning' and row.get('step') == 'prune' for row in rows))
        before = self.state.path.read_bytes()
        self.app.host.hold()
        ready = []
        def runner(args, **kwargs):
            args = fake_argv(args)
            if args[-1] == 'http://127.0.0.1:8080/readyz':
                self.assertTrue(self.paths.hold.exists())
                ready.append(True)
            if 'start' in args and 'trachuan-caddy.service' in args:
                self.assertTrue(ready)
                self.assertFalse(self.paths.hold.exists())
            return self.runner(args, **kwargs)
        self.app.host.runner = runner
        self.calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(ready)
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertTrue(any('start' in args and 'trachuan-caddy.service' in args for args, _ in self.calls))

    def test_rollback_prune_failure_preserves_terminal_journal_and_can_resume_ingress(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        with mock.patch.object(self.store, 'prune', side_effect=OSError('synthetic prune failure')):
            self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(State(self.state.path).data['journal']['status'], 'rolled_back')
        before = self.state.path.read_bytes()
        self.host.hold()
        self.calls.clear()
        self.engine.recover()
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(any('start' in args and 'trachuan-caddy.service' in args for args, _ in self.calls))

    def test_terminal_ingress_restart_failure_reasserts_hold_without_changing_journal(self):
        self.engine.activate(self.new)
        self.host.hold()
        before = self.state.path.read_bytes()
        def runner(args, **kwargs):
            args = fake_argv(args)
            if 'start' in args and 'trachuan-caddy.service' in args:
                raise CommandError('synthetic caddy failure')
            return self.runner(args, **kwargs)
        self.host.runner = runner
        self.assertIsNone(self.engine.recover())
        self.assertIsInstance(self.engine.reopen.error, CommandError)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.state.path.read_bytes(), before)


class InterruptedInstallHoldTest(ActivationFixture, unittest.TestCase):
    def test_unknown_installed_bundle_closes_edges_before_recovery(self):
        self.state.data['installed_bundle'] = None
        self.state.data['journal'] = {'status': 'recovering'}
        events = []
        with mock.patch.object(self.host, 'hold_for_interrupted_install',
                               side_effect=lambda: events.append('hold'), create=True), \
             mock.patch.object(self.host, 'stop_edges_for_interrupted_install',
                               side_effect=lambda: events.append('stop') or setattr(self.host, 'proven', True), create=True):
            self.engine.secure_ingress()
        self.assertEqual(events, ['hold', 'stop'])

    def test_failed_interrupted_install_hold_still_stops_edges(self):
        self.state.data['installed_bundle'] = None
        self.state.data['journal'] = {'status': 'started'}
        with mock.patch.object(self.host, 'hold_for_interrupted_install',
                               side_effect=OSError('unavailable'), create=True), \
             mock.patch.object(self.host, 'stop_edges_for_interrupted_install', create=True) as stop_edge:
            with self.assertRaises(ClosingBlocked) as caught:
                self.engine.secure_ingress()
        self.assertIsInstance(caught.exception.__cause__, OSError)
        stop_edge.assert_called_once()


class ConnectorRecoveryTest(ActivationFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.paths.trusted_owner = os.getuid()
        self.paths.trusted_group = self.paths.root.stat().st_gid
        self.paths.libexec.mkdir(parents=True, exist_ok=True)
        self.paths.libexec.chmod(0o755)
        shutil.copyfile(Path(__file__).parents[1] / 'ingress-hold.py', self.paths.libexec / 'ingress-hold.py')
        (self.paths.libexec / 'ingress-hold.py').chmod(0o755)
        self.markers = self.paths.holds_state / 'holds'
        self.markers.mkdir(parents=True, exist_ok=True)
        self.markers.chmod(0o755)
        self.paths.holds_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.recorded = []

        @fake_runner
        def runner(args, **kwargs):
            self.recorded.append((args, (self.markers / 'deploy-hold').exists(), self.paths.hold.exists()))
            if args[-2:] == ['--value', 'trachuan-cloudflared.service']:
                return b'active\n'
            return self.runner(args, **kwargs)
        self.host.runner = runner

    def test_recovery_marks_hold_and_closes_both_edges_before_rollback(self):
        self.paths.hold.unlink(missing_ok=True)
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertEqual(self.recorded[0][1:], (True, True))
        stops = [args for args, _, _ in self.recorded if args[:3] == ['systemctl', '--user', 'stop']]
        self.assertEqual(stops[:3], [['systemctl', '--user', 'stop', 'trachuan-caddy.service'],
                                     ['systemctl', '--user', 'stop', 'trachuan-cloudflared.service'],
                                     ['systemctl', '--user', 'stop', 'trachuan-caddy.service', 'trachuan-cloudflared.service']])
        starts = [args for args, _, _ in self.recorded if args[:3] == ['systemctl', '--user', 'start']]
        self.assertEqual(starts[-1], ['systemctl', '--user', 'start', 'trachuan-cloudflared.service'])
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse((self.markers / 'deploy-hold').exists())

    def test_restore_hold_keeps_connector_stopped_after_rollback(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        (self.markers / 'restore-hold').write_bytes(b'held\n')
        (self.markers / 'restore-hold').chmod(0o644)
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertFalse(any(args[:3] == ['systemctl', '--user', 'start'] and 'trachuan-cloudflared.service' in args
                             for args, _, _ in self.recorded))
        self.assertTrue((self.markers / 'restore-hold').exists())

    def test_stopped_recovery_keeps_marker_and_canonical_hold(self):
        self.schema = 8
        self.assertEqual(self.engine.recover(), 'stopped')
        self.assertEqual((self.markers / 'deploy-hold').read_bytes(), b'held\n')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(any(args[:3] == ['systemctl', '--user', 'start'] and 'trachuan-cloudflared.service' in args
                             for args, _, _ in self.recorded))


if __name__ == '__main__':
    unittest.main()
