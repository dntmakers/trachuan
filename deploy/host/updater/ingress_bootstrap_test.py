from contextlib import ExitStack, contextmanager
import hashlib
import json
import os
from pathlib import Path
import unittest
from unittest import mock

from updater import activation_test as fixture
from updater import deploy_ingress_bootstrap as bootstrap
from updater import deploy_run as run_module
from updater.activation_test import RECEIPT
from updater.deploy_contract import REGISTRY, Contracts, Selection
from updater.deploy_host import pins
from updater.deploy_ingress_attempt import build_attempt
from updater.deploy_ingress_codec import build, decode, digest
from updater.deploy_ingress_edges import LEGACY_FILES, EdgeStopUnproven
from updater.deploy_ingress_projection import RuntimeUnsafe
from updater.deploy_io import CommandError, StopRequested, canonical, stop
from updater.deploy_run import Updater
from updater.deploy_state import State
from updater.deploy_user import UserCommand
from updater.ingress_host_fixture import TINY, tree_identity
from updater.ingress_projection_test import selection
from updater.test_user_support import fake_argv


QUADLET = Path(__file__).resolve().parents[1] / 'quadlet'
START = ['systemctl', '--user', 'start', 'trachuan-caddy.service']
STOP = ['systemctl', '--user', 'stop', 'trachuan-caddy.service']
RUNNING = ['podman', 'container', 'inspect', '--format', '{{.State.Running}}', 'trachuan-caddy']
SHOW = ['systemctl', '--user', 'show', '--property=ActiveState', '--value', 'trachuan-caddy.service']
TIMER = ['systemctl', 'enable', '--now', 'trachuan-deploy.timer']
NEVER = dict(version=1, baselines={}, enable=[])
BOOT = '0123456789abcdef0123456789abcdef'
V1 = Selection.of({'ingress_recovery_v1': {'reader_floor': 15, 'producer_floor': 15}})


def projection(mode, value, **fields):
    return build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode=mode, selection=value,
                                             manifest='a' * 64, helper='c' * 64, updater='d' * 64, floor='15', **fields))


class BootstrapIngressTest(fixture.ActivationFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        for path in (self.paths.lock, self.paths.backup_lock, self.paths.mode):
            path.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.policy.write_bytes(canonical(self.rules))
        self.state.path.unlink()
        self.version = self.install_support()
        self.helper = (self.paths.libexec / 'ingress-hold.py').read_bytes()
        units = {'quadlet/' + path.name: path.read_bytes() for path in QUADLET.glob('*.container')}
        self.units = units
        extra = {'ingress-hold.py': self.helper, **{'updater/' + name: data for name, data in TINY.items()}, **units}
        self.target = self.advertised(20, b'target', extra)
        self.render(units)
        self.paths.host.joinpath('images.env').write_bytes(pins(self.target.manifest))
        for name in ('server.env', 'web.env'):
            self.paths.host.joinpath(name).write_bytes(self.target.files[name])
        boot = self.paths.root / 'proc/sys/kernel/random/boot_id'
        boot.parent.mkdir(parents=True)
        boot.write_text('01234567-89ab-cdef-0123-456789abcdef\n')
        self.app = Updater(self.paths, self.runner)
        self.app.registry = mock.Mock()
        self.app.registry.find.return_value = self.target.directory
        self.app.host.runner = self.gated
        for target, value in (('updater.deploy_run.Verifier.images', None),
                              ('updater.deploy_ingress_bootstrap.running_version', self.version)):
            patch = mock.patch(target, return_value=value)
            patch.start()
            self.addCleanup(patch.stop)
        self.runtime = self.paths.root / 'run/trachuan-ingress'
        self.election = self.runtime / 'election.json'
        self.permit = self.runtime / 'caddy-permit.json'
        self.owed = self.runtime / 'caddy-start-owed'
        self.projection = self.paths.holds_state / 'ingress-capability.json'
        self.app.host.systemctl('stop', 'caddy')
        self.calls.clear()

    def render(self, units):
        images = dict(self.target.manifest['images'], **self.target.manifest['upstream'])
        for name, template in units.items():
            for image, value in images.items():
                template = template.replace(('@' + image.upper() + '_IMAGE@').encode(), value.encode())
            (self.paths.quadlet / name[len('quadlet/'):]).write_bytes(template.rstrip(b'\n') + b'\n')

    def install_support(self):
        libexec = self.paths.libexec
        for path in (libexec.parents[2], libexec.parents[1], libexec.parents[0], libexec):
            path.chmod(0o755)
        version = tree_identity(TINY)
        base = libexec / 'updaters' / version / 'updater'
        (base / 'fixtures').mkdir(parents=True)
        for path in (libexec / 'updaters', base.parent, base, base / 'fixtures'):
            path.chmod(0o755)
        for name, data in TINY.items():
            (base / name).write_bytes(data)
            (base / name).chmod(0o644)
        (libexec / 'updater').symlink_to('/usr/local/libexec/trachuan/updaters/%s/updater' % version)
        return version

    def gated(self, args, **kwargs):
        if fake_argv(args) == START and not self.gate_open():
            self.calls.append((START, None))
            return b''
        return self.runner(args, **kwargs)

    def gate_open(self):
        return (self.election.exists() and json.loads(self.election.read_bytes())['mode'] == 'legacy'
                and not any(os.path.lexists(self.paths.holds_state / name) for name in LEGACY_FILES))

    def stale_election(self):
        self.runtime.mkdir()
        self.runtime.chmod(0o755)
        for path in (self.election, self.permit, self.owed):
            path.write_bytes(b'stale\n')
            path.chmod(0o644)

    def run_bootstrap(self, **kwargs):
        return self.app.bootstrap(self.target.hash, **dict(dict(contracts=self.empty_contracts()), **kwargs))

    def commands(self):
        return [args for args, _ in self.calls]

    def message(self):
        return json.loads(self.paths.result.read_bytes())['message']

    def step(self):
        return json.loads(self.paths.result.read_bytes())['step']

    def warnings(self, step):
        lines = [json.loads(line) for line in self.paths.log.read_text().splitlines()] if self.paths.log.exists() else []
        return [line['message'] for line in lines if line.get('level') == 'warning' and line.get('step') == step]

    def bound(self, value):
        return dict(value, manifest=self.target.hash, helper=hashlib.sha256(self.helper).hexdigest(), updater=self.version)

    def assert_elected(self):
        value = decode('BootElection', self.election.read_bytes()).value()
        self.assertEqual(value, dict(version=1, boot=BOOT, projection=hashlib.sha256(self.projection.read_bytes()).hexdigest(),
                                     mode='legacy'))

    def assert_closed(self):
        self.assertFalse(self.election.exists())
        self.assertFalse(self.permit.exists())
        self.assertFalse(self.owed.exists())
        self.assertFalse((self.paths.state / 'state.json').exists())
        self.assertFalse(self.paths.mode.exists())

    def test_a_fresh_host_seeds_legacy_elects_and_starts_caddy_once_before_verification(self):
        self.projection.unlink()
        self.assertEqual(self.run_bootstrap(), 0)
        self.assertEqual(json.loads(self.projection.read_bytes()), self.bound(dict(
            version=1, contract='ingress_recovery_v1', mode='legacy', selection=digest(NEVER), floor='0')))
        self.assertEqual(self.projection.stat().st_mode & 0o777, 0o644)
        self.assert_elected()
        commands = self.commands()
        self.assertEqual(commands.count(START), 1)
        self.assertLess(commands.index(START), commands.index(RUNNING))
        self.assertNotIn(STOP, commands)
        self.assertEqual(self.paths.mode.read_text(), 'verify\n')
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'bootstrapped')
        self.assertEqual(State(self.paths.state / 'state.json').data['active'], self.target.hash)

    def test_the_gate_double_denies_every_legacy_hold_file_by_presence(self):
        self.projection.unlink()
        self.assertEqual(self.run_bootstrap(), 0)
        self.assertTrue(self.gate_open())
        for name in ('deploy-hold', 'restore-hold', 'holds/restore-hold'):
            with self.subTest(name):
                path = self.paths.holds_state / name
                path.symlink_to(self.paths.root / 'missing')
                self.assertFalse(self.gate_open())
                path.unlink()

    def test_a_surviving_projection_is_rebound_after_the_prior_election_and_permit_are_withdrawn(self):
        self.stale_election()
        self.assertEqual(self.run_bootstrap(), 0)
        self.assertEqual(json.loads(self.projection.read_bytes()), self.bound(json.loads(selection().raw)))
        self.assert_elected()
        self.assertFalse(self.permit.exists() or self.owed.exists())
        self.assertEqual(self.commands().count(START), 1)

    def test_the_election_is_withdrawn_before_any_input_is_validated(self):
        self.stale_election()
        before = self.projection.read_bytes()
        self.assertEqual(self.app.bootstrap(self.target.hash), 1)
        self.assertIn('contract history unknown', self.message())
        self.assertEqual(self.step(), 'bootstrap')
        self.assert_closed()
        self.assertEqual(self.projection.read_bytes(), before)
        self.app.registry.find.assert_not_called()

    def test_a_held_host_never_requests_the_start_and_stays_held(self):
        self.app.host.hold()
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('verify', bootstrap.skipped('deploy hold', False)))
        self.assertEqual(self.warnings('election'), ['caddy start skipped: ingress closed'])
        self.assertNotIn(START, self.commands())
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue((self.paths.holds_state / 'holds/deploy-hold').exists())
        self.assert_closed()

    def test_a_failure_after_the_start_withdraws_the_election_and_stops_caddy(self):
        with mock.patch.object(self.app.host, 'confirm', side_effect=ValueError('synthetic proof failure')):
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('verify', 'synthetic proof failure'))
        commands = self.commands()
        self.assertEqual(commands.count(START), 1)
        self.assertGreater(commands.index(STOP), commands.index(START))
        self.assertFalse(self._edge_running['caddy'])
        self.assertFalse(self.paths.hold.exists())
        self.assert_closed()

    def test_an_interrupted_bootstrap_still_stops_the_caddy_it_started(self):
        runner = self.app.host.runner

        def interruptible(args, **kwargs):
            if not kwargs.get('cancel') and stop.requested():
                raise StopRequested('updater interrupted')
            return runner(args, **kwargs)

        def interrupt(*args, **kwargs):
            stop.request()
            raise StopRequested('updater interrupted')
        self.addCleanup(stop.clear)
        self.app.host.runner = interruptible
        with mock.patch.object(self.app.host, 'confirm', side_effect=interrupt):
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.step(), 'verify')
        self.assertTrue(self.message().endswith('; edge stop unproven'), self.message())
        commands = self.commands()
        self.assertGreater(commands.index(STOP), commands.index(START))
        self.assertFalse(self._edge_running['caddy'])
        self.assert_closed()

    def test_a_caddy_active_before_the_start_keeps_serving_after_a_failure(self):
        self.runner(UserCommand('systemctl', ('--user', 'start', 'trachuan-caddy.service')))
        self.calls.clear()
        with mock.patch.object(self.app.host, 'confirm', side_effect=ValueError('synthetic proof failure')):
            self.assertEqual(self.run_bootstrap(), 1)
        commands = self.commands()
        self.assertLess(commands.index(SHOW), commands.index(START))
        self.assertEqual(commands.count(START), 1)
        self.assertNotIn(STOP, commands)
        self.assertTrue(self._edge_running['caddy'])
        self.assert_closed()

    def test_an_unreadable_state_before_the_start_counts_as_opened(self):
        runner = self.app.host.runner

        def unreadable(args, **kwargs):
            if fake_argv(args) == SHOW and START not in self.commands():
                self.calls.append((SHOW, None))
                raise CommandError('command failed', returncode=1)
            return runner(args, **kwargs)
        self.app.host.runner = unreadable
        with mock.patch.object(self.app.host, 'confirm', side_effect=ValueError('synthetic proof failure')):
            self.assertEqual(self.run_bootstrap(), 1)
        commands = self.commands()
        self.assertLess(commands.index(SHOW), commands.index(START))
        self.assertGreater(commands.index(STOP), commands.index(START))
        self.assertFalse(self._edge_running['caddy'])
        self.assert_closed()

    def test_a_failure_after_verification_keeps_the_election_and_caddy(self):
        def timer(args, **kwargs):
            if fake_argv(args) == TIMER:
                raise CommandError('timer enable failed', returncode=1)
            return self.runner(args, **kwargs)
        cases = (('timer', lambda: mock.patch.object(self.app, 'runner', side_effect=timer)),
                 ('prune', lambda: mock.patch.object(self.app.store, 'prune', side_effect=OSError('prune failed'))),
                 ('retain', lambda: mock.patch.object(self.app.store, 'retain', side_effect=OSError('retain failed'))),
                 ('mode write', lambda: mock.patch.object(run_module, 'atomic', side_effect=OSError('mode write failed'))),
                 ('state write', lambda: mock.patch.object(run_module, 'atomic', side_effect=[None, OSError('state write failed')])))
        for label, patch in cases:
            with self.subTest(label):
                self.setUp()
                with patch():
                    self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual(self.step(), 'finalize')
                self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'failed')
                commands = self.commands()
                self.assertEqual(commands.count(START), 1)
                self.assertNotIn(STOP, commands)
                self.assertTrue(self._edge_running['caddy'])
                self.assert_elected()
                self.assertFalse(self.owed.exists())
                self.assertEqual(self.warnings('election'), [])

    def surviving_state(self, candidate, sequence, schema):
        path = self.paths.state / 'state.json'
        State.bootstrap(path, candidate.hash, sequence, schema, candidate.manifest['host_bundle']['sha256'])
        return path.read_bytes()

    def test_a_surviving_state_for_another_release_refuses_before_the_election(self):
        before = self.surviving_state(self.old, 14, self.schema)
        with mock.patch.object(self.app.contracts, 'sync', wraps=self.app.contracts.sync) as sync:
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.step(), 'bootstrap')
        self.assertIn('bootstrap target differs from recorded state', self.message())
        sync.assert_not_called()
        self.assertNotIn(START, self.commands())
        self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists() or self.paths.mode.exists())
        self.assertEqual((self.paths.state / 'state.json').read_bytes(), before)

    def test_a_recorded_schema_unlike_the_live_one_withdraws_the_election_and_stops_caddy(self):
        before = self.surviving_state(self.target, 20, self.schema + 1)
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.step(), 'verify')
        self.assertIn('bootstrap target differs from recorded state', self.message())
        commands = self.commands()
        self.assertEqual(commands.count(START), 1)
        self.assertGreater(commands.index(STOP), commands.index(START))
        self.assertFalse(self._edge_running['caddy'])
        self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists() or self.paths.mode.exists())
        self.assertEqual((self.paths.state / 'state.json').read_bytes(), before)

    def receipt(self):
        path = self.paths.state / 'contracts.json'
        return path.read_bytes() if path.exists() else None

    def advertising(self, extra):
        self.app.contracts = Contracts(self.paths, frozenset(REGISTRY))
        candidate = self.advertised(21, b'advertising', dict(extra, **{'release-contracts.json': canonical(RECEIPT)}))
        self.app.registry.find.return_value = candidate.directory
        return candidate

    def test_a_support_mismatch_refuses_before_the_receipt_sync_and_a_matching_rerun_succeeds(self):
        other = self.advertising({})
        before = self.projection.read_bytes()
        self.assertEqual(self.app.bootstrap(other.hash, release_floor=14, contracts=self.empty_contracts()), 1)
        self.assertEqual((self.step(), self.message()), ('election', bootstrap.SUPPORT))
        self.assertIsNone(self.receipt())
        self.assertEqual(self.projection.read_bytes(), before)
        self.assertNotIn(START, self.commands())
        self.app.registry.find.return_value = self.target.directory
        self.assertEqual(self.run_bootstrap(release_floor=14), 0)
        self.assert_elected()
        self.assertFalse(self.paths.hold.exists())

    def test_a_decide_refusal_refuses_before_the_receipt_sync(self):
        other = self.advertising({'ingress-hold.py': self.helper, **{'updater/' + name: data for name, data in TINY.items()}, **self.units})
        self.projection.write_bytes(projection('blocked', 'e' * 64).raw)
        before = self.projection.read_bytes()
        self.assertEqual(self.app.bootstrap(other.hash, release_floor=14, contracts=self.empty_contracts()), 1)
        self.assertEqual((self.step(), self.message()), ('election', bootstrap.BLOCKED))
        self.assertIsNone(self.receipt())
        self.assertEqual(self.projection.read_bytes(), before)
        self.assertNotIn(START, self.commands())

    def attempt_record(self, data):
        attempt = self.paths.state / 'ingress-enable-attempt.json'
        attempt.write_bytes(data)
        attempt.chmod(0o600)

    def test_elect_repeats_every_check_after_a_passing_pre_check(self):
        cases = (('support', lambda: (self.paths.libexec / 'ingress-hold.py').write_bytes(b'other\n'), bootstrap.SUPPORT),
                 ('projection', lambda: self.projection.write_bytes(projection('blocked', 'e' * 64).raw), bootstrap.BLOCKED),
                 ('attempt', lambda: self.attempt_record(build_attempt(self.target.hash, 'e' * 64).raw), bootstrap.BLOCKED))
        for label, change, reason in cases:
            with self.subTest(label):
                self.setUp()
                ingress = bootstrap.BootstrapIngress(self.paths)
                ingress.check(self.app.host, Selection.of({}), self.target, 0)
                change()
                before = self.projection.read_bytes()
                with self.assertRaisesRegex(bootstrap.BootstrapRefused, reason):
                    ingress.elect(Selection.of({}), self.target, 0)
                self.assertEqual(self.projection.read_bytes(), before)
                self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists() or ingress.elected)

    def test_elect_decides_while_it_holds_the_holds_lock(self):
        held, seen = [], []
        real_acquire = bootstrap.acquire

        @contextmanager
        def acquire(*args, **kwargs):
            with real_acquire(*args, **kwargs) as lock:
                held.append(lock)
                try:
                    yield lock
                finally:
                    held.pop()

        def recording(name):
            real = getattr(bootstrap, name)

            def call(*args, **kwargs):
                seen.append((name, bool(held)))
                return real(*args, **kwargs)
            return mock.patch.object(bootstrap, name, side_effect=call)
        ingress = bootstrap.BootstrapIngress(self.paths)
        with ExitStack() as stack:
            stack.enter_context(mock.patch.object(bootstrap, 'acquire', side_effect=acquire))
            for name in ('valid', 'bundle_matches', '_current', '_attempt', 'decide'):
                stack.enter_context(recording(name))
            ingress.elect(Selection.of({}), self.target, 0)
        self.assertEqual(seen, [(name, True) for name in ('valid', 'bundle_matches', '_current', '_attempt', 'decide')])
        self.assert_elected()

    def test_a_projection_change_between_the_receipt_sync_and_the_election_refuses_at_election(self):
        sync = self.app.contracts.sync

        def blocking(selection):
            sync(selection)
            self.projection.write_bytes(projection('blocked', 'e' * 64).raw)
        with mock.patch.object(self.app.contracts, 'sync', side_effect=blocking):
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('election', bootstrap.BLOCKED))
        self.assertNotIn(START, self.commands())
        self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists())

    def test_a_receipt_sync_failure_reports_step_bootstrap(self):
        with mock.patch.object(self.app.contracts, 'sync', side_effect=OSError('sync failed')):
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.step(), 'bootstrap')
        self.assertNotIn(START, self.commands())
        self.assertFalse(self.election.exists())

    def test_the_pre_check_reads_without_the_holds_lock_or_a_withdrawal(self):
        self.stale_election()
        runtime = {path: path.read_bytes() for path in (self.election, self.permit, self.owed)}
        ingress = bootstrap.BootstrapIngress(self.paths)
        with mock.patch.object(bootstrap, 'acquire', side_effect=AssertionError('holds lock taken')):
            ingress.check(self.app.host, Selection.of({}), self.target, 0)
            self.projection.write_bytes(projection('blocked', 'e' * 64).raw)
            before = self.projection.read_bytes()
            with self.assertRaisesRegex(bootstrap.BootstrapRefused, bootstrap.BLOCKED):
                ingress.check(self.app.host, Selection.of({}), self.target, 0)
        self.assertEqual({path: path.read_bytes() for path in runtime}, runtime)
        self.assertEqual(self.projection.read_bytes(), before)
        self.assertFalse(ingress.elected)

    def test_the_pre_check_refuses_what_elect_and_start_would_refuse(self):
        cases = (('boot id', lambda: (self.paths.root / 'proc/sys/kernel/random/boot_id').write_text('bad\n'), ValueError,
                  'invalid boot identity'),
                 ('runtime', lambda: (self.runtime.mkdir(), self.runtime.chmod(0o775)), RuntimeUnsafe, ''),
                 ('installed release', lambda: self.paths.host.joinpath('server.env').write_bytes(b'other\n'), ValueError,
                  'bootstrap env does not match bundle'))
        for label, change, error, message in cases:
            with self.subTest(label):
                self.setUp()
                ingress = bootstrap.BootstrapIngress(self.paths)
                ingress.check(self.app.host, Selection.of({}), self.target, 0)
                change()
                before = self.projection.read_bytes()
                with self.assertRaisesRegex(error, message):
                    ingress.check(self.app.host, Selection.of({}), self.target, 0)
                self.assertEqual(self.projection.read_bytes(), before)
                self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists() or ingress.elected)

    def test_the_pre_check_leaves_an_unfinished_runtime_directory_for_the_election_to_repair(self):
        self.runtime.mkdir(mode=0o700)
        self.runtime.chmod(0o700)
        ingress = bootstrap.BootstrapIngress(self.paths)
        with mock.patch.object(bootstrap, 'acquire', side_effect=AssertionError('holds lock taken')):
            ingress.check(self.app.host, Selection.of({}), self.target, 0)
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o700)
        self.assertEqual(self.run_bootstrap(), 0)
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)
        self.assert_elected()

    def test_the_start_repeats_the_installed_release_check(self):
        real = bootstrap.BootstrapIngress.elect

        def elect(ingress, *args):
            real(ingress, *args)
            self.paths.host.joinpath('server.env').write_bytes(b'other\n')
        with mock.patch.object(bootstrap.BootstrapIngress, 'elect', autospec=True, side_effect=elect):
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('verify', 'bootstrap env does not match bundle'))
        self.assertNotIn(START, self.commands())
        self.assert_closed()

    def test_an_installed_file_the_bundle_check_misses_refuses_before_the_receipt_sync(self):
        other = self.advertising({'ingress-hold.py': self.helper, **{'updater/' + name: data for name, data in TINY.items()}, **self.units})
        before = self.projection.read_bytes()
        self.assertEqual(self.app.bootstrap(other.hash, release_floor=14, contracts=self.empty_contracts()), 1)
        self.assertEqual((self.step(), self.message()), ('election', 'bootstrap env does not match bundle'))
        self.assertIsNone(self.receipt())
        self.assertEqual(self.projection.read_bytes(), before)
        self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists())
        self.assertNotIn(START, self.commands())
        self.app.registry.find.return_value = self.target.directory
        self.assertEqual(self.run_bootstrap(release_floor=14), 0)
        self.assert_elected()
        self.assertFalse(self.paths.hold.exists())

    def test_a_failed_cleanup_is_appended_to_the_failure_reason(self):
        def withdraw():
            return mock.patch.object(bootstrap.BootstrapIngress, 'withdraw', autospec=True,
                                     side_effect=[None, OSError('withdraw failed')])

        def stop():
            return mock.patch.object(bootstrap, 'ensure_edges_closed', side_effect=EdgeStopUnproven('edge stop unproven: x'))
        cases = ((ValueError('synthetic proof failure'), (withdraw,), 'synthetic proof failure; election withdraw failed'),
                 (ValueError('synthetic proof failure'), (stop,), 'synthetic proof failure; edge stop unproven'),
                 (OSError('io'), (withdraw, stop), 'command failed or run interrupted; election withdraw failed; edge stop unproven'))
        for error, patches, message in cases:
            with self.subTest(message):
                self.setUp()
                with ExitStack() as stack:
                    stack.enter_context(mock.patch.object(self.app.host, 'confirm', side_effect=error))
                    for patch in patches:
                        stack.enter_context(patch())
                    self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual((self.step(), self.message()), ('verify', message))
                self.assertEqual(self.warnings('election'), [])
                self.assertEqual(STOP in self.commands(), stop not in patches)

    def test_a_corrupt_projection_with_never_enabled_history_seeds_legacy(self):
        for label, data, mode in (('corrupt', b'{', 0o644), ('unsafe', selection().raw, 0o600)):
            with self.subTest(label):
                self.setUp()
                self.projection.write_bytes(data)
                self.projection.chmod(mode)
                self.assertEqual(self.run_bootstrap(), 0)
                self.assertEqual(json.loads(self.projection.read_bytes()), self.bound(dict(
                    version=1, contract='ingress_recovery_v1', mode='legacy', selection=digest(NEVER), floor='0')))
                self.assertEqual(self.projection.stat().st_mode & 0o777, 0o644)
                self.assert_elected()
                self.assertEqual(self.commands().count(START), 1)

    def test_a_corrupt_projection_with_a_malformed_attempt_record_refuses(self):
        self.projection.write_bytes(b'{')
        attempt = self.paths.state / 'ingress-enable-attempt.json'
        attempt.write_bytes(b'{')
        attempt.chmod(0o600)
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('election', bootstrap.ATTEMPT))
        self.assertEqual(self.projection.read_bytes(), b'{')
        self.assertNotIn(START, self.commands())
        self.assert_closed()

    def test_an_installed_release_mismatch_refuses_before_the_start(self):
        self.paths.host.joinpath('images.env').write_bytes(b'SERVER_IMAGE=wrong\n')
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertIn('bootstrap images', self.message())
        self.assertNotIn(START, self.commands())
        self.assertNotIn(STOP, self.commands())
        self.assert_closed()

    def test_blocked_history_enabled_projection_and_unbound_support_refuse_with_fixed_reasons(self):
        def record(data):
            attempt = self.paths.state / 'ingress-enable-attempt.json'
            attempt.write_bytes(data)
            attempt.chmod(0o600)

        def store(record):
            self.projection.write_bytes(record.raw)
        cases = (('blocked projection', lambda: store(projection('blocked', 'e' * 64)), bootstrap.BLOCKED),
                 ('enabled projection', lambda: store(projection('enabled', digest(NEVER))), bootstrap.MISMATCH),
                 ('attempt record', lambda: record(build_attempt(self.target.hash, 'e' * 64).raw), bootstrap.BLOCKED),
                 ('malformed attempt', lambda: (self.projection.unlink(), record(b'{')), bootstrap.ATTEMPT),
                 ('unbound support', lambda: (self.paths.libexec / 'ingress-hold.py').write_bytes(b'other\n'),
                  bootstrap.SUPPORT))
        for label, prepare, reason in cases:
            with self.subTest(label):
                self.setUp()
                self.stale_election()
                prepare()
                before = self.projection.read_bytes() if self.projection.exists() else None
                self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual((self.step(), self.message()), ('election', reason))
                self.assertEqual(self.projection.read_bytes() if self.projection.exists() else None, before)
                self.assertNotIn(START, self.commands())
                self.assert_closed()

    def test_selected_history_takes_the_unimplemented_selected_path(self):
        covering = digest(V1.receipt())
        binding = dict(manifest='a' * 64, helper='c' * 64, updater='d' * 64)
        attempt = build_attempt('a' * 64, covering)
        cases = ((V1, None, None, bootstrap.SELECTED),
                 (V1, projection('legacy', digest(NEVER)), None, bootstrap.SELECTED),
                 (V1, projection('enabled', covering), None, bootstrap.SELECTED),
                 (V1, projection('blocked', covering), attempt, bootstrap.SELECTED),
                 (V1, projection('enabled', 'e' * 64), None, bootstrap.MISMATCH),
                 (V1, projection('blocked', 'e' * 64), None, bootstrap.BLOCKED),
                 (V1, None, build_attempt('a' * 64, 'e' * 64), bootstrap.BLOCKED),
                 (Selection.of({}), projection('enabled', digest(NEVER)), None, bootstrap.MISMATCH))
        for chosen, current, record, reason in cases:
            with self.subTest(current=current and current.value()['mode'], reason=reason):
                with self.assertRaises(bootstrap.BootstrapRefused) as caught:
                    bootstrap.decide(chosen, current, record, False, binding, 15)
                self.assertEqual(str(caught.exception), reason)
        seeded = bootstrap.decide(Selection.of({}), bootstrap.UNREADABLE, None, False, binding, 15).value()
        self.assertEqual((seeded['mode'], seeded['selection'], seeded['floor']), ('legacy', digest(NEVER), '15'))

    def test_without_an_installed_updater_bootstrap_only_withdraws(self):
        self.runner(UserCommand('systemctl', ('--user', 'start', 'trachuan-caddy.service')))
        self.stale_election()
        before = self.projection.read_bytes()
        self.calls.clear()
        with mock.patch('updater.deploy_ingress_bootstrap.running_version', return_value=None):
            self.assertEqual(self.run_bootstrap(), 0)
        self.assertEqual(self.projection.read_bytes(), before)
        self.assertFalse(self.election.exists() or self.permit.exists() or self.owed.exists())
        self.assertNotIn(START, self.commands())


if __name__ == '__main__':
    unittest.main()
