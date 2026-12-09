from updater.test_user_support import fake_runner
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import unittest

from updater import activation_test as fixture
from updater.deploy_io import CommandError
from updater.deploy_state import State
from updater.deploy_user import check_cancel, UserCommand


class HoldTest(fixture.ActivationFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.hold = self.paths.root / 'srv/trachuan/state/deploy-hold'

    def stopped(self):
        self.crash_step = 'migrate'
        with self.assertRaises(fixture.Crash):
            self.engine.activate(self.new)
        self.schema = 8
        self.assertEqual(self.engine.recover(), 'stopped')

    def test_stopped_journal_retains_hold_and_repeatedly_stops_caddy(self):
        self.stopped()
        self.assertTrue(self.hold.is_file())
        self.assertEqual(self.hold.stat().st_mode & 0o777, 0o644)
        self.hold.unlink()
        self.calls.clear()
        self.assertIsNone(self.engine.recover())
        self.assertTrue(self.hold.is_file())
        self.assertEqual(next(args for args, _ in self.calls if args[0] != 'busctl'),
                         ['systemctl', '--user', 'stop', 'trachuan-caddy.service'])
        self.assertEqual(State(self.state.path).data['journal']['status'], 'stopped')

    def test_caddy_startup_gate_rejects_hold_until_it_is_removed(self):
        unit = Path(__file__).parents[1] / 'quadlet/trachuan-caddy.container'
        guards = [shlex.split(line.split('=', 1)[1]) for line in unit.read_text().splitlines()
                  if line.startswith('ExecStartPre=/usr/bin/test ')]
        self.assertEqual(len(guards), 1)
        self.assertEqual(guards[0], ['/usr/bin/test', '!', '-e', '/srv/trachuan/state/deploy-hold'])
        args = guards[0][:-1] + [str(self.hold)]
        command = ['bash', '-c', 'test "$@"', '--', *args[1:]]
        self.assertEqual(subprocess.run(command).returncode, 0)
        self.hold.write_bytes(b'held\n')
        self.assertNotEqual(subprocess.run(command).returncode, 0)
        self.hold.unlink()
        self.assertEqual(subprocess.run(command).returncode, 0)

    def test_activation_clears_hold_only_between_readiness_and_caddy_start(self):
        self.hold.write_bytes(b'held\n')
        ready = []
        @fake_runner
        def runner(args, **kwargs):
            if args[-1] == 'http://127.0.0.1:8080/readyz':
                self.assertTrue(self.hold.exists())
                ready.append(True)
            if 'start' in args and 'trachuan-caddy.service' in args:
                self.assertTrue(ready)
                self.assertFalse(self.hold.exists())
            return self.runner(args, **kwargs)
        self.host.runner = runner
        self.engine.activate(self.new)
        self.assertFalse(self.hold.exists())

    def test_caddy_start_edge_and_later_schema_failures_restore_hold(self):
        for stage in ('caddy', 'edge', 'schema'):
            with self.subTest(stage=stage):
                self.setUp()
                self.hold.write_bytes(b'held\n')
                probes = []
                @fake_runner
                def runner(args, input=None, **kwargs):
                    if args[-1] == 'http://127.0.0.1:8080/readyz':
                        probes.append(True)
                    fail = (stage == 'caddy' and 'start' in args and 'trachuan-caddy.service' in args
                            or stage == 'edge' and args[-1] == 'https://trachuan.vn/'
                            or stage == 'schema' and probes and b'max(version_id)' in fixture.sql_text(args, input))
                    if fail:
                        self.assertFalse(self.hold.exists())
                        raise CommandError('injected later failure')
                    return self.runner(args, input=input, **kwargs)
                self.host.runner = runner
                with self.assertRaises(CommandError):
                    self.engine.activate(self.new)
                self.assertTrue(self.hold.is_file())

    def test_recovery_holds_before_first_stop_and_successful_rollback_clears_it(self):
        self.crash_step = 'migrate'
        with self.assertRaises(fixture.Crash):
            self.engine.activate(self.new)
        self.hold.unlink(missing_ok=True)
        @fake_runner
        def runner(args, **kwargs):
            if 'stop' in args and 'trachuan-caddy.service' in args:
                self.assertTrue(self.hold.is_file())
            return self.runner(args, **kwargs)
        self.host.runner = runner
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertFalse(self.hold.exists())


class HoldMarkerTest(fixture.ActivationFixture, unittest.TestCase):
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
        self.connector_starts = []

    def connector(self):
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')

    def set_operator(self):
        (self.paths.holds_state / 'admin-hold').write_bytes(b'held\n')
        (self.markers / 'operator-hold').write_bytes(b'held\n')
        (self.markers / 'operator-hold').chmod(0o644)

    def runner_with_checks(self, checks):
        @fake_runner
        def runner(args, **kwargs):
            checks(args)
            if args[:3] == ['systemctl', '--user', 'start'] and 'trachuan-cloudflared.service' in args:
                self.connector_starts.append(args)
            if args[-2:] == ['--value', 'trachuan-cloudflared.service']:
                return b'active\n'
            return self.runner(args, **kwargs)
        return runner

    def test_activation_marks_deploy_hold_before_changes_and_clears_marker_before_caddy(self):
        seen = []
        def checks(args):
            if args[:2] == ['bash'] or 'render-units.sh' in ' '.join(args):
                seen.append(('change', (self.markers / 'deploy-hold').read_bytes(), self.hold.exists()))
            if 'start' in args and 'trachuan-caddy.service' in args:
                seen.append(('caddy', (self.markers / 'deploy-hold').exists(), self.hold.exists()))
        self.host.runner = self.runner_with_checks(checks)
        self.engine.activate(self.new)
        self.assertEqual(seen[0], ('change', b'held\n', True))
        self.assertEqual(seen[-1], ('caddy', False, False))

    def test_operator_hold_survives_activation_and_keeps_connector_stopped(self):
        self.connector()
        self.set_operator()
        stops = []
        self.host.runner = self.runner_with_checks(
            lambda args: stops.append(args) if args[:3] == ['systemctl', '--user', 'stop'] else None)
        self.engine.activate(self.new)
        self.assertEqual(stops[:3], [['systemctl', '--user', 'stop', 'trachuan-caddy.service'],
                                     ['systemctl', '--user', 'stop', 'trachuan-cloudflared.service'],
                                     ['systemctl', '--user', 'stop', 'trachuan-caddy.service', 'trachuan-cloudflared.service']])
        self.assertEqual(self.connector_starts, [])
        self.assertTrue((self.markers / 'operator-hold').exists())
        self.assertTrue((self.paths.holds_state / 'admin-hold').exists())
        self.assertFalse(self.hold.exists())

    def test_connector_starts_after_edge_only_when_every_marker_is_clear(self):
        self.connector()
        self.host.runner = self.runner_with_checks(lambda args: None)
        self.engine.activate(self.new)
        self.assertEqual(len(self.connector_starts), 1)

    def test_connector_start_failure_keeps_public_activation(self):
        self.connector()
        def checks(args):
            if args[:3] == ['systemctl', '--user', 'start'] and 'trachuan-cloudflared.service' in args:
                raise CommandError('synthetic connector failure')
        self.host.runner = self.runner_with_checks(checks)
        self.engine.activate(self.new)
        self.assertEqual(State(self.state.path).data['active'], self.new.hash)
        self.assertIn('connector start skipped or failed', self.paths.log.read_text())

    def test_invalid_marker_still_writes_canonical_hold_and_clear_fails_closed(self):
        (self.markers / 'deploy-hold').write_bytes(b'unknown\n')
        (self.markers / 'deploy-hold').chmod(0o644)
        with self.assertRaises(ValueError):
            self.host.hold()
        self.assertTrue(self.hold.is_file())
        with self.assertRaises(ValueError):
            self.host.clear_hold()
        self.assertTrue(self.hold.is_file())

    def test_reconcile_mirrors_a_canonical_hold_into_its_marker(self):
        self.hold.write_bytes(b'held\n')
        self.hold.chmod(0o644)
        self.host.reconcile_holds()
        self.assertEqual((self.markers / 'deploy-hold').read_bytes(), b'held\n')
        self.host.clear_hold()
        self.assertFalse(self.hold.exists())
        self.assertFalse((self.markers / 'deploy-hold').exists())

    def test_cancel_closes_both_edges_with_an_allowed_bounded_command(self):
        self.connector()
        calls = []
        self.host.runner = lambda args, **kwargs: calls.append((args, kwargs)) or b''
        self.host.proven = True
        self.host.cancel_edge()
        args, kwargs = calls[0]
        self.assertEqual(args.argv, ('systemctl', '--user', 'stop', 'trachuan-caddy.service', 'trachuan-cloudflared.service'))
        check_cancel(args, kwargs['timeout'])
        with self.assertRaises(ValueError):
            check_cancel(UserCommand('systemctl', ('--user', 'stop', 'trachuan-web.service')), kwargs['timeout'])

    @property
    def hold(self):
        return self.paths.hold


if __name__ == '__main__':
    unittest.main()
