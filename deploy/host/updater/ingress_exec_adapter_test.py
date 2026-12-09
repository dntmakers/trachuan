import hashlib
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest import mock

from . import deploy_ingress_edges, deploy_secrets
from .deploy_host import Host
from .deploy_ingress_exec_adapter import HostServices
from .deploy_ingress_codec import Invalid
from .deploy_ingress_exec_services import Foreign, Superseded
from .deploy_io import CommandError
from .deploy_secrets import Secrets, derived
from .deploy_store import Candidate, Paths
from .deploy_user import UserCommand
from .ingress_vectors import canonical, deployment, journal


MANIFEST, BUNDLE = 'a' * 64, 'b' * 64
CONTRACTS = b'{"baselines":{},"enable":[],"version":1}\n'
UNIT = '/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice'
CONNECTOR = '/org/freedesktop/systemd1/unit/trachuan_2dcloudflared_2eservice'
MANAGER = '/org/freedesktop/systemd1'
UNIT_IFACE, SERVICE_IFACE = 'org.freedesktop.systemd1.Unit', 'org.freedesktop.systemd1.Service'
MANAGER_IFACE = 'org.freedesktop.systemd1.Manager'
BOOT = 'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee'
INVOCATION = bytes(range(16))
JOB_PATH = '/org/freedesktop/systemd1/job/4242'
START = ('busctl', '--user', '--json=short', 'call', 'org.freedesktop.systemd1', MANAGER, MANAGER_IFACE, 'StartUnit', 'ss',
         'trachuan-caddy.service', 'fail')
JOBS = ('busctl', '--user', '--json=short', 'call', 'org.freedesktop.systemd1', MANAGER, MANAGER_IFACE, 'ListJobs')
RESET = ('systemctl', '--user', 'reset-failed', 'trachuan-caddy.service')
RELOAD = ('systemctl', '--user', 'daemon-reload')
PROBE = ('curl', '--silent', '--show-error', '--fail', '--output', '/dev/null', '--write-out', '%{http_code}', '--retry', '30',
         '--retry-all-errors', '--retry-delay', '1', '--retry-max-time', '90', '--max-time', '3', 'http://127.0.0.1:8080/readyz')


def prop(path, interface, name):
    return ('busctl', '--user', '--json=short', 'get-property', 'org.freedesktop.systemd1', path, interface, name)


def typed(kind, data):
    return json.dumps(dict(type=kind, data=data)).encode()


def show(name, unit):
    return ('systemctl', '--user', 'show', '--property=' + name, '--value', unit)


def absent():
    return CommandError('command failed', returncode=1)


class Runner:
    def __init__(self):
        self.calls, self.kwargs, self.answers = [], [], {}

    def __call__(self, args, **kwargs):
        argv = tuple(args.argv) if isinstance(args, UserCommand) else tuple(args)
        self.calls.append(argv)
        self.kwargs.append(kwargs)
        answer = self.answers.get(argv)
        if isinstance(answer, list):
            answer = answer.pop(0) if answer else None
        if answer is None:
            raise AssertionError('unexpected command %r' % (argv,))
        if isinstance(answer, BaseException):
            raise answer
        return answer


class Store:
    def __init__(self, candidate, directory):
        self.candidate, self.directory, self.calls = candidate, directory, []

    def load(self, hash_value):
        self.calls.append(('load', hash_value))
        return self.candidate

    def unpack(self, candidate):
        self.calls.append(('unpack', candidate.hash))
        return self.directory


class Holds:
    def __init__(self, status=75, operator=False):
        self.status, self.operator = status, operator

    def check(self):
        return self.status

    def operator_held(self):
        return self.operator


class AdapterFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.paths = Paths(self.root)
        self.paths.trusted_owner = self.root.stat().st_uid
        self.paths.state.mkdir(parents=True)
        (self.paths.state / 'contracts.json').write_bytes(CONTRACTS)
        (self.paths.state / 'contracts.json').chmod(0o600)
        self.deployed(deployment(MANIFEST, bundle=BUNDLE))
        self.spent = []
        boot = self.root / 'proc/sys/kernel/random/boot_id'
        boot.parent.mkdir(parents=True)
        boot.write_text(BOOT + '\n')
        self.runner = Runner()
        self.host = Host(self.paths, runner=self.runner)
        self.candidate = Candidate(MANIFEST, dict(sequence=120, host_bundle=dict(sha256=BUNDLE, size=1)), self.root, {})
        self.host.installed_candidate = lambda: self.candidate
        self.store = Store(self.candidate, self.root / 'srv/trachuan/bundles' / BUNDLE)
        self.rules = dict(region='ap-singapore-1', vault_id='ocid1.vault.oc1..test', secrets=list(deploy_secrets.PORTAL) + [
            'google_client_secret', 'backup_s3_key', 'corpus_reader_password', 'cloudflared_tunnel_token'])
        self.secrets = Secrets(SimpleNamespace(data=dict(journal=None)), self.host, self.rules)
        self.services = HostServices(self.host, self.store, self.secrets)

    def gate(self, **change):
        return dict(dict(manifest=MANIFEST, bundle=BUNDLE, contracts=dict(sha256=hashlib.sha256(CONTRACTS).hexdigest(),
                                                                          bytes=len(CONTRACTS)), floor='101'), **change)

    def deployed(self, value, mode=0o600):
        path = self.paths.state / 'state.json'
        path.write_bytes(value if isinstance(value, bytes) else canonical(value) + b'\n')
        path.chmod(mode)

    def unit(self, action, gate=None, after_install=False):
        return self.services.unit(action, gate or self.gate(), after_install, lambda: self.spent.append(len(self.runner.calls)))

    def answer(self, argv, value):
        self.runner.answers[argv] = value


class EdgesAndUnitsTest(AdapterFixture):
    def edge_answers(self, active='inactive', pid=0, connector='not-found'):
        caddy = 'trachuan-caddy.service'
        self.answer(prop(UNIT, UNIT_IFACE, 'LoadState'), typed('s', 'loaded'))
        self.answer(('systemctl', '--user', 'stop', caddy), b'')
        self.answer(prop(UNIT, UNIT_IFACE, 'ActiveState'), typed('s', active))
        self.answer(prop(UNIT, SERVICE_IFACE, 'MainPID'), typed('u', pid))
        self.answer(prop(UNIT, SERVICE_IFACE, 'ControlPID'), typed('u', 0))
        self.answer(('podman', 'container', 'exists', 'trachuan-caddy'), absent())
        self.answer(prop(CONNECTOR, UNIT_IFACE, 'ActiveState'), typed('s', 'inactive'))
        self.answer(prop(CONNECTOR, UNIT_IFACE, 'LoadState'), typed('s', connector))
        self.answer(('systemctl', '--user', 'stop', 'trachuan-cloudflared.service'),
                    b'' if connector == 'loaded' else CommandError('command failed', returncode=5))
        self.answer(('podman', 'container', 'exists', 'trachuan-cloudflared'), absent())

    def test_stop_edges_runs_the_enforcement_point_with_both_edges_forced(self):
        self.edge_answers()
        self.assertIsNone(self.services.stop_edges())
        caddy = 'trachuan-caddy.service'
        self.assertEqual(self.runner.calls, [
            prop(UNIT, UNIT_IFACE, 'ActiveState'), ('systemctl', '--user', 'stop', caddy), prop(UNIT, UNIT_IFACE, 'LoadState'),
            prop(UNIT, UNIT_IFACE, 'ActiveState'), prop(UNIT, SERVICE_IFACE, 'MainPID'), prop(UNIT, SERVICE_IFACE, 'ControlPID'),
            ('podman', 'container', 'exists', 'trachuan-caddy'), prop(CONNECTOR, UNIT_IFACE, 'ActiveState'),
            ('systemctl', '--user', 'stop', 'trachuan-cloudflared.service'), prop(CONNECTOR, UNIT_IFACE, 'LoadState'),
            ('podman', 'container', 'exists', 'trachuan-cloudflared')])
        self.assertTrue(self.runner.kwargs[1]['cancel'] and self.runner.kwargs[8]['cancel'])

    def test_stop_edges_forces_both_edges_on_an_open_host(self):
        with mock.patch.object(deploy_ingress_edges, 'closure', return_value=(None, ())):
            self.edge_answers()
            self.services.stop_edges()
        self.assertIn(('systemctl', '--user', 'stop', 'trachuan-caddy.service'), self.runner.calls)
        self.assertIn(prop(CONNECTOR, UNIT_IFACE, 'LoadState'), self.runner.calls)

    def test_stop_edges_stops_a_loaded_connector_through_its_unit_object(self):
        self.edge_answers(connector='loaded')
        self.answer(('systemctl', '--user', 'stop', 'trachuan-cloudflared.service'), b'')
        self.answer(prop(CONNECTOR, UNIT_IFACE, 'ActiveState'), typed('s', 'inactive'))
        self.answer(prop(CONNECTOR, SERVICE_IFACE, 'MainPID'), typed('u', 0))
        self.answer(prop(CONNECTOR, SERVICE_IFACE, 'ControlPID'), typed('u', 0))
        self.assertIsNone(self.services.stop_edges())
        self.assertEqual(self.runner.calls[7:], [
            prop(CONNECTOR, UNIT_IFACE, 'ActiveState'), ('systemctl', '--user', 'stop', 'trachuan-cloudflared.service'),
            prop(CONNECTOR, UNIT_IFACE, 'LoadState'),
            prop(CONNECTOR, UNIT_IFACE, 'ActiveState'), prop(CONNECTOR, SERVICE_IFACE, 'MainPID'),
            prop(CONNECTOR, SERVICE_IFACE, 'ControlPID'), ('podman', 'container', 'exists', 'trachuan-cloudflared')])

    def test_stop_edges_raises_when_the_stop_is_not_proved(self):
        for active, pid in (('deactivating', 0), ('inactive', 31)):
            self.edge_answers(active=active, pid=pid)
            with self.assertRaisesRegex(ValueError, 'edge did not stop'):
                self.services.stop_edges()

    def test_stop_edges_refuses_unknown_or_malformed_unit_state(self):
        for reply, message in ((typed('s', 'error'), 'edge unit state unknown'), (typed('u', 1), 'invalid'), (b'{', 'invalid')):
            self.edge_answers()
            self.answer(prop(CONNECTOR, UNIT_IFACE, 'LoadState'), reply)
            with self.assertRaisesRegex(ValueError, message):
                self.services.stop_edges()

    def test_unit_refuses_unknown_actions_before_any_command(self):
        for action in ('restart-caddy', 'start', ''):
            with self.assertRaises(ValueError) as caught:
                self.unit(action)
            self.assertNotIsInstance(caught.exception, Foreign)
        self.assertEqual(self.runner.calls, [])

    def reset_answers(self, state='inactive', pid=0, load='loaded'):
        self.answer(prop(UNIT, UNIT_IFACE, 'LoadState'), typed('s', load))
        self.answer(RESET, b'')
        self.answer(prop(UNIT, UNIT_IFACE, 'ActiveState'), typed('s', state))
        self.answer(prop(UNIT, SERVICE_IFACE, 'MainPID'), typed('u', pid))

    def test_reset_caddy_resets_failed_state_and_proves_inactive(self):
        self.reset_answers()
        self.assertIsNone(self.unit('reset-caddy'))
        self.assertEqual(self.runner.calls, [prop(UNIT, UNIT_IFACE, 'LoadState'), RESET, prop(UNIT, UNIT_IFACE, 'ActiveState'),
                                             prop(UNIT, SERVICE_IFACE, 'MainPID')])

    def test_reset_caddy_with_a_live_failed_or_unknown_unit_is_superseded(self):
        for state, pid in (('active', 31), ('active', 0), ('failed', 0), ('inactive', 31), ('refreshing', 0), ('unknown', 0)):
            self.runner.calls.clear()
            self.reset_answers(state, pid)
            with self.assertRaises(Superseded) as caught:
                self.unit('reset-caddy')
            self.assertNotIsInstance(caught.exception, Foreign)
            self.assertIn(RESET, self.runner.calls)

    def test_reset_caddy_while_the_unit_settles_is_transient(self):
        for state in ('activating', 'deactivating', 'reloading', 'maintenance'):
            self.reset_answers(state, 31)
            with self.assertRaises(ValueError) as caught:
                self.unit('reset-caddy')
            self.assertNotIsInstance(caught.exception, (Foreign, Superseded))

    def test_reset_caddy_refuses_a_unit_still_unloaded_after_one_reload(self):
        for load in ('not-found', 'error', 'masked'):
            with self.subTest(load=load):
                self.runner.calls.clear()
                self.spent.clear()
                self.reset_answers(load=load)
                self.answer(RELOAD, b'')
                with self.assertRaises(Foreign):
                    self.unit('reset-caddy')
                self.assertEqual(self.runner.calls, [prop(UNIT, UNIT_IFACE, 'LoadState'), RELOAD, prop(UNIT, UNIT_IFACE, 'LoadState')])
                self.assertEqual(self.spent, [1])

    def test_reset_caddy_resets_a_unit_the_reload_loaded(self):
        self.reset_answers()
        self.answer(prop(UNIT, UNIT_IFACE, 'LoadState'), [typed('s', 'not-found'), typed('s', 'loaded')])
        self.answer(RELOAD, b'')
        self.assertIsNone(self.unit('reset-caddy'))
        self.assertEqual(self.runner.calls, [prop(UNIT, UNIT_IFACE, 'LoadState'), RELOAD, prop(UNIT, UNIT_IFACE, 'LoadState'), RESET,
                                             prop(UNIT, UNIT_IFACE, 'ActiveState'), prop(UNIT, SERVICE_IFACE, 'MainPID')])
        self.assertEqual(self.spent, [1])

    def test_unit_spends_after_its_reads_and_before_its_first_command(self):
        self.reset_answers()
        self.unit('reset-caddy')
        self.assertEqual(self.spent, [1])
        self.answer(RELOAD, b'')
        self.answer(prop(UNIT, UNIT_IFACE, 'NeedDaemonReload'), typed('b', False))
        self.runner.calls.clear()
        self.spent.clear()
        self.unit('reload-manager')
        self.assertEqual(self.spent, [0])
        self.runner.calls.clear()
        self.spent.clear()
        self.answer(prop(UNIT, UNIT_IFACE, 'LoadState'), CommandError('command timed out', reason='timeout'))
        with self.assertRaises(CommandError):
            self.unit('reset-caddy')
        self.assertEqual(self.spent, [])

    def test_reset_caddy_command_failure_is_transient(self):
        self.reset_answers()
        self.answer(RESET, CommandError('command timed out', reason='timeout'))
        with self.assertRaises(CommandError):
            self.unit('reset-caddy')

    def test_reload_manager_reloads_and_proves_no_reload_is_pending(self):
        self.answer(RELOAD, b'')
        self.answer(prop(UNIT, UNIT_IFACE, 'NeedDaemonReload'), typed('b', False))
        self.assertIsNone(self.unit('reload-manager'))
        self.assertEqual(self.runner.calls, [RELOAD, prop(UNIT, UNIT_IFACE, 'NeedDaemonReload')])
        self.answer(prop(UNIT, UNIT_IFACE, 'NeedDaemonReload'), typed('b', True))
        with self.assertRaises(ValueError) as caught:
            self.unit('reload-manager')
        self.assertNotIsInstance(caught.exception, Foreign)

    def test_unit_gate_mismatch_is_deterministic_and_issues_no_command(self):
        wrong = dict(sha256=hashlib.sha256(b'other').hexdigest(), bytes=len(CONTRACTS))
        for gate in (self.gate(manifest='c' * 64), self.gate(bundle='c' * 64), self.gate(floor='121'), self.gate(contracts=wrong),
                     self.gate(contracts=dict(self.gate()['contracts'], bytes=len(CONTRACTS) + 1))):
            with self.assertRaises(Foreign):
                self.unit('reload-manager', gate)
        (self.paths.state / 'contracts.json').unlink()
        with self.assertRaises(Foreign):
            self.unit('reload-manager')
        self.assertEqual(self.runner.calls, [])

    def test_unsafe_contract_receipt_is_a_deterministic_mismatch(self):
        receipt = self.paths.state / 'contracts.json'
        copy = self.root / 'contracts-copy.json'
        copy.write_bytes(CONTRACTS)
        copy.chmod(0o600)
        receipt.unlink()
        receipt.symlink_to(copy)
        with self.assertRaises(Foreign):
            self.unit('reload-manager')
        receipt.unlink()
        receipt.mkdir()
        with self.assertRaises(Foreign):
            self.services.install(self.gate(), lambda: None)
        receipt.rmdir()
        receipt.write_bytes(CONTRACTS)
        receipt.chmod(0o644)
        with self.assertRaises(Foreign):
            self.unit('reload-manager')
        receipt.chmod(0o600)
        self.paths.trusted_owner += 1
        with self.assertRaises(Foreign):
            self.unit('reload-manager')
        self.assertEqual(self.runner.calls, [])

    def reload_answers(self):
        self.answer(RELOAD, b'')
        self.answer(prop(UNIT, UNIT_IFACE, 'NeedDaemonReload'), typed('b', False))

    def test_unit_gate_names_the_active_journal_target_or_journal_previous_release(self):
        self.host.installed_candidate = None
        self.reload_answers()
        other = 'c' * 64
        for value in (deployment(MANIFEST, bundle=BUNDLE), deployment(other, bundle=BUNDLE, journal=journal(MANIFEST, other, 'started')),
                      deployment(other, bundle=BUNDLE, journal=journal(other, MANIFEST, 'recovering')),
                      deployment(other, bundle=BUNDLE, journal=journal(other, MANIFEST, 'stopped'))):
            with self.subTest(state=value['journal']):
                self.deployed(value)
                self.assertIsNone(self.unit('reload-manager'))
        self.runner.calls.clear()
        self.store.calls.clear()
        self.spent.clear()
        for value in (deployment(other, bundle=BUNDLE), deployment(other, retained=[MANIFEST], bundle=BUNDLE, failed=[MANIFEST]),
                      deployment(other, bundle=BUNDLE, journal=journal(other, 'd' * 64, 'started'))):
            with self.subTest(state=value), self.assertRaisesRegex(Foreign, 'names no deployed release'):
                self.deployed(value)
                self.unit('reload-manager')
        self.assertEqual((self.runner.calls, self.store.calls, self.spent), ([], [], []))

    def test_unit_bundle_equals_the_installed_bundle_unless_an_earlier_install_carries_the_gate(self):
        self.reload_answers()
        for bundle in ('c' * 64, None):
            self.deployed(deployment(MANIFEST, bundle=bundle))
            with self.subTest(bundle=bundle), self.assertRaisesRegex(Foreign, 'installed bundle'):
                self.unit('reload-manager')
            self.assertEqual((self.runner.calls, self.spent), ([], []))
            self.assertIsNone(self.unit('reload-manager', after_install=True))
            self.assertEqual(self.runner.calls, [RELOAD, prop(UNIT, UNIT_IFACE, 'NeedDaemonReload')])
            self.runner.calls.clear()
            self.spent.clear()

    def test_unit_without_a_valid_safe_state_file_is_evidence(self):
        state = self.paths.state / 'state.json'
        for label, change in (('missing', state.unlink), ('invalid', lambda: self.deployed(b'{"version":1}\n')),
                              ('not json', lambda: self.deployed(b'\xff')), ('mode', lambda: self.deployed(deployment(MANIFEST, bundle=BUNDLE), 0o644)),
                              ('directory', lambda: (state.unlink(), state.mkdir()))):
            with self.subTest(label=label):
                change()
                with self.assertRaises(Foreign):
                    self.unit('reload-manager', after_install=True)
                if state.is_dir():
                    state.rmdir()
                self.deployed(deployment(MANIFEST, bundle=BUNDLE))
        self.assertEqual((self.runner.calls, self.store.calls, self.spent), ([], [], []))


class AdmissionTest(AdapterFixture):
    def running_answers(self, before='active', after='active', invocation=tuple(INVOCATION)):
        self.answer(prop(UNIT, UNIT_IFACE, 'ActiveState'), [typed('s', before), typed('s', after)])
        self.answer(prop(UNIT, UNIT_IFACE, 'InvocationID'), typed('ay', invocation))

    def test_running_compares_boot_and_invocation(self):
        self.running_answers()
        self.assertIs(self.services.running(BOOT.replace('-', ''), INVOCATION.hex()), True)
        self.assertEqual(self.runner.calls, [prop(UNIT, UNIT_IFACE, 'ActiveState'), prop(UNIT, UNIT_IFACE, 'InvocationID'),
                                             prop(UNIT, UNIT_IFACE, 'ActiveState')])

    def test_running_is_false_for_another_boot_without_asking_the_manager(self):
        self.assertIs(self.services.running('f' * 32, INVOCATION.hex()), False)
        self.assertEqual(self.runner.calls, [])

    def test_running_is_false_for_another_or_stopped_invocation(self):
        for before, after, invocation in (('active', 'active', [1] * 16), ('inactive', 'inactive', list(INVOCATION)),
                                          ('active', 'failed', list(INVOCATION)), ('inactive', 'active', list(INVOCATION)),
                                          ('activating', 'deactivating', [1] * 16), ('active', 'active', [])):
            self.runner.calls.clear()
            self.running_answers(before, after, invocation)
            self.assertIs(self.services.running(BOOT.replace('-', ''), INVOCATION.hex()), False)

    def test_running_while_the_same_invocation_settles_is_transient(self):
        for before, after in (('activating', 'activating'), ('active', 'reloading'), ('maintenance', 'active'),
                              ('active', 'deactivating')):
            self.running_answers(before, after)
            with self.assertRaises(ValueError) as caught:
                self.services.running(BOOT.replace('-', ''), INVOCATION.hex())
            self.assertNotIsInstance(caught.exception, (Foreign, Superseded))

    def test_running_outside_the_systemd_252_states_is_not_running(self):
        for before, after in (('refreshing', 'active'), ('active', 'refreshing')):
            self.running_answers(before, after)
            self.assertIs(self.services.running(BOOT.replace('-', ''), INVOCATION.hex()), False)

    def test_running_read_failures_raise(self):
        self.answer(prop(UNIT, UNIT_IFACE, 'ActiveState'), typed('u', 1))
        with self.assertRaises(ValueError):
            self.services.running(BOOT.replace('-', ''), INVOCATION.hex())
        self.answer(prop(UNIT, UNIT_IFACE, 'ActiveState'), CommandError('command timed out', reason='timeout'))
        with self.assertRaises(CommandError):
            self.services.running(BOOT.replace('-', ''), INVOCATION.hex())
        for invocation in ([256] + [0] * 15, [0] * 15, 'abc'):
            self.running_answers(invocation=invocation)
            with self.assertRaises(ValueError):
                self.services.running(BOOT.replace('-', ''), INVOCATION.hex())
        (self.root / 'proc/sys/kernel/random/boot_id').write_text('not a boot id\n')
        with self.assertRaises(ValueError):
            self.services.running(BOOT.replace('-', ''), INVOCATION.hex())
        (self.root / 'proc/sys/kernel/random/boot_id').unlink()
        with self.assertRaises(OSError):
            self.services.running(BOOT.replace('-', ''), INVOCATION.hex())

    def test_submit_start_queues_one_start_job_without_replacing_a_stop(self):
        self.answer(START, typed('o', [JOB_PATH]))
        self.host.proven = True
        self.assertEqual(self.services.submit_start(), 4242)
        self.assertEqual(self.runner.calls, [START])
        self.assertTrue(self.host.unverified_ingress)
        self.assertFalse(self.host.proven)

    def test_submit_start_refuses_malformed_replies_and_raises_failures(self):
        for reply in (typed('o', ['/org/freedesktop/systemd1/job/0']), typed('o', ['/org/freedesktop/systemd1/job/4294967296']),
                      typed('s', [JOB_PATH]), typed('o', JOB_PATH), b'{'):
            self.answer(START, reply)
            self.host.unverified_ingress, self.host.edge_cancelled = False, True
            with self.assertRaises(ValueError):
                self.services.submit_start()
            self.assertEqual((self.host.unverified_ingress, self.host.edge_cancelled), (True, False))
        self.answer(START, CommandError('failed', returncode=1))
        with self.assertRaises(CommandError):
            self.services.submit_start()

    def jobs(self, *entries):
        return typed('a(usssoo)', [[list(entry) for entry in entries]])

    def test_manager_job_reports_the_caddy_job_invocation_and_control_pid(self):
        self.answer(JOBS, self.jobs((4242, 'trachuan-caddy.service', 'start', 'running', JOB_PATH, UNIT)))
        self.answer(prop(UNIT, UNIT_IFACE, 'InvocationID'), typed('ay', list(INVOCATION)))
        self.answer(prop(UNIT, SERVICE_IFACE, 'ControlPID'), typed('u', 812))
        self.assertEqual(self.services.manager_job(4242), dict(job=4242, unit='trachuan-caddy.service', type='start', state='running',
                                                               invocation=INVOCATION.hex(), control_pid=812))
        self.assertEqual(self.runner.calls, [JOBS, prop(UNIT, UNIT_IFACE, 'InvocationID'), prop(UNIT, SERVICE_IFACE, 'ControlPID')])

    def test_manager_job_reports_absent_and_foreign_jobs_without_unit_reads(self):
        other = '/org/freedesktop/systemd1/unit/other_2eservice'
        self.answer(JOBS, self.jobs((7, 'other.service', 'start', 'waiting', '/org/freedesktop/systemd1/job/7', other)))
        self.assertEqual(self.services.manager_job(4242), dict(job=4242, unit=None, type=None, state='absent', invocation=None,
                                                               control_pid=None))
        self.assertEqual(self.services.manager_job(7), dict(job=7, unit='other.service', type='start', state='waiting',
                                                            invocation=None, control_pid=None))
        self.assertEqual(self.runner.calls, [JOBS, JOBS])

    def test_manager_job_refuses_bad_input_and_malformed_replies(self):
        for job in (0, 4294967296, True, '7'):
            with self.assertRaises(ValueError):
                self.services.manager_job(job)
        self.assertEqual(self.runner.calls, [])
        duplicate = (4242, 'trachuan-caddy.service', 'start', 'running', JOB_PATH, UNIT)
        for reply in (self.jobs(duplicate, duplicate), self.jobs((4242, 'trachuan-caddy.service', 'start')),
                      typed('a(usssoo)', []), typed('as', [[]]), self.jobs(('4242', 'u', 's', 'r', JOB_PATH, UNIT))):
            self.answer(JOBS, reply)
            with self.assertRaises(ValueError):
                self.services.manager_job(4242)
        self.answer(JOBS, CommandError('failed', returncode=1))
        with self.assertRaises(CommandError):
            self.services.manager_job(4242)


VAULT = str(Path(deploy_secrets.__file__).with_name('deploy_vault.py'))
IMAGES = dict(postgres='p@sha256:1', migrate='m@sha256:2', queryembed='q@sha256:3', server='s@sha256:4', web='w@sha256:5')
TEMPLATES = dict(postgres=b'[Container]\nImage=@POSTGRES_IMAGE@\nSecret=postgres_password\n', migrate=b'[Container]\nImage=@MIGRATE_IMAGE@\n',
                 queryembed=b'[Container]\nImage=@QUERYEMBED_IMAGE@\n', web=b'[Container]\nImage=@WEB_IMAGE@\n',
                 server=b'[Container]\nImage=@SERVER_IMAGE@\nSecret=google_client_secret\nSecret=server_auth_database_url\n',
                 caddy=b'[Container]\nImage=@CADDY_IMAGE@\n')
PORTAL_FILES = {'provision-admin-portal.sh': b'echo provision\n', 'provision-admin-portal.sql': b'SELECT 1;\n',
                'admin-portal-pg_hba.conf': b'local auth auth_admin_portal scram-sha-256\n'}
RUNTIME_FILES = {'provision-auth-runtime.sh': b'echo runtime\n', 'provision-auth-runtime.sql': b'SELECT 3;\n',
                 'auth-runtime-grants.sql': b'SELECT 4;\n'}


def runtime(*arguments):
    return ('podman', 'exec', '-i', '--env', 'PGREQUIREAUTH=scram-sha-256', 'trachuan-postgres',
            '/usr/local/bin/postgres-admin.sh', 'bash', '-c', 'echo runtime\n', 'provision-auth-runtime', *arguments)


HBA_CHECK, DISABLE = runtime('hba', 'check'), runtime('disable')
STOP_STACK = ('systemctl', '--user', 'stop', 'trachuan-caddy.service', 'trachuan-web.service', 'trachuan-server.service',
              'trachuan-migrate.service', 'trachuan-queryembed.service')
RESTART = (STOP_STACK, HBA_CHECK, ('systemctl', '--user', 'start', 'trachuan-queryembed.service'),
           ('systemctl', '--user', 'start', 'trachuan-migrate.service'), show('Result', 'trachuan-migrate.service'), DISABLE,
           ('systemctl', '--user', 'start', 'trachuan-server.service', 'trachuan-web.service'))
STOP_CONNECTOR = ('systemctl', '--user', 'stop', 'trachuan-cloudflared.service')
CONNECTOR_UNIT = b'[Container]\nImage=cf@sha256:7\nSecret=cloudflared_tunnel_token,type=mount\n'
PASSWORD = 'auth_admin_portal_db_password'


def snapshot(versions, pending=None, last=None, held=False, **extra):
    value = dict(versions=versions, pending=pending or {}, last_success_at=last, held=held, **extra)
    return (json.dumps(value, sort_keys=True, separators=(',', ':')) + '\n').encode()


def fetch(name):
    return ('python3', '-I', VAULT, 'ap-singapore-1', 'ocid1.vault.oc1..test', name)


def record(name, version, value):
    import base64
    return name.encode() + b'\0' + str(version).encode() + b'\0' + base64.b64encode(value) + b'\0'


def create(name):
    return ('podman', 'secret', 'create', '--replace', name, '-')


class SecretFixture(AdapterFixture):
    def setUp(self):
        super().setUp()
        self.paths.quadlet.mkdir(parents=True)
        files = {}
        images = dict(IMAGES, caddy='c@sha256:6')
        for name, template in TEMPLATES.items():
            files['quadlet/trachuan-%s.container' % name] = template
            rendered = template
            for image, value in images.items():
                rendered = rendered.replace(('@' + image.upper() + '_IMAGE@').encode(), value.encode())
            (self.paths.quadlet / ('trachuan-%s.container' % name)).write_bytes(rendered)
        self.paths.libexec.mkdir(parents=True)
        for name, data in dict(PORTAL_FILES, **RUNTIME_FILES).items():
            (self.paths.libexec / name).write_bytes(data)
            (self.paths.libexec / name).chmod(0o644)
            files[name] = data
        (self.paths.libexec / 'admin-portal-pg_hba.conf').write_bytes(b'local auth auth_admin_portal scram-sha-256\n')
        self.answer(HBA_CHECK, b'provision-auth-runtime: hba reloaded\n')
        self.answer(DISABLE, b'provision-auth-runtime: disable ok\n')
        self.paths.libexec.chmod(0o755)
        self.candidate.files.update(files)
        self.candidate.manifest.update(images=IMAGES, upstream=dict(caddy='c@sha256:6'))
        self.holds = Holds()
        self.host.holds = lambda: self.holds
        self.answer(PROBE, b'200')
        self.answer(('systemctl', '--user', 'stop', 'trachuan-caddy.service'), b'')
        self.answer(('podman', 'container', 'exists', 'trachuan-cloudflared'), absent())
        for name in ('backup_s3_key', 'google_client_secret', 'corpus_reader_password', 'server_corpus_database_url',
                     'cloudflared_tunnel_token', 'server_admin_owner_email'):
            self.answer(create(name), b'')

    def vault(self, name, version, value=None):
        self.answer(fetch(name), record(name, version, value or name.encode() + b'-v%d' % version))

    def podman(self, name, value=None):
        self.answer(('podman', 'secret', 'exists', name), b'' if value is not None else absent())
        if value is not None:
            self.answer(('podman', 'secret', 'inspect', '--showsecret', name), json.dumps([dict(SecretData=value.decode())]).encode())

    def public(self, name='google_client_secret'):
        return (snapshot({name: 1}), snapshot({name: 1}, {name: 2}, held=True), snapshot({name: 2}, last='2026-12-07T00:00:00Z'))

    def consume(self, name):
        template = TEMPLATES['server'] + b'Secret=' + name.encode() + b'\n'
        self.candidate.files['quadlet/trachuan-server.container'] = template
        (self.paths.quadlet / 'trachuan-server.container').write_bytes(template.replace(b'@SERVER_IMAGE@', IMAGES['server'].encode()))

    def render_connector(self):
        self.candidate.files['quadlet/trachuan-cloudflared.container'] = CONNECTOR_UNIT
        (self.paths.quadlet / 'trachuan-cloudflared.container').write_bytes(CONNECTOR_UNIT)
        self.answer(('systemctl', '--user', 'stop', 'trachuan-cloudflared.service'), b'')
        verified = []
        self.host.verify_connector = lambda candidate, held: verified.append((len(self.runner.calls), held))
        return verified


class SecretApprovalTest(SecretFixture):
    def test_matching_snapshots_and_vault_version_are_approved(self):
        self.vault('google_client_secret', 2)
        self.assertIs(self.services.secrets_approved('public', *self.public()), True)
        self.assertEqual(self.runner.calls, [fetch('google_client_secret')])
        self.assertEqual(self.runner.kwargs[0]['error_prefix'], 'OCI_ERROR:')

    def test_absent_before_means_no_reconciled_entries(self):
        self.vault('google_client_secret', 2)
        pending = snapshot({}, {'google_client_secret': 2}, held=True)
        after = snapshot({'google_client_secret': 2}, last='2026-12-07T00:00:00Z')
        self.assertIs(self.services.secrets_approved('public', None, pending, after), True)
        with self.assertRaises(Invalid):
            self.services.secrets_approved('public', None, self.public()[1], after)

    def test_snapshot_schema_or_relation_failures_fail_the_intent_locally(self):
        before, pending, after = self.public()
        name = 'google_client_secret'
        cases = (
            (snapshot({name: 3}), pending, after), (before, snapshot({name: 1}, held=True), after),
            (before, pending, snapshot({name: 3}, last='2026-12-07T00:00:00Z')),
            (before, pending, snapshot({name: 2}, {name: 2}, last='2026-12-07T00:00:00Z')),
            (before, pending, snapshot({name: 2}, last='2026-12-07T00:00:00Z', held=True)), (before, pending, snapshot({name: 2})),
            (snapshot({name: 1}, {'backup_s3_key': 4}), pending, after),
            (before, b'{"version":2,"reconciled":{},"pending":{},"last_success_at":null,"held":false}\n', after),
            (before, snapshot({name: 1}, {PASSWORD: 2}), after), (b'{', pending, after), (before, pending, b'\xff'),
            (before, pending, snapshot({name: 2}, last=7)), (before, snapshot({name: 1}, {name: 0}), after),
        )
        for case in cases:
            with self.assertRaises(Invalid) as caught:
                self.services.secrets_approved('public', *case)
            self.assertNotIsInstance(caught.exception, (Foreign, Superseded))
        self.assertEqual(self.runner.calls, [])

    def test_changed_desired_reference_is_not_approved(self):
        self.rules['secrets'].remove('google_client_secret')
        self.assertIs(self.services.secrets_approved('public', *self.public()), False)
        self.assertEqual(self.runner.calls, [])
        self.rules['secrets'].append('google_client_secret')
        self.vault('google_client_secret', 3)
        self.assertIs(self.services.secrets_approved('public', *self.public()), False)

    def test_changed_signed_consumer_inputs_are_not_approved(self):
        (self.paths.quadlet / 'trachuan-server.container').write_bytes(b'[Container]\nImage=other\n')
        self.assertIs(self.services.secrets_approved('public', *self.public()), False)
        (self.paths.quadlet / 'trachuan-server.container').unlink()
        self.assertIs(self.services.secrets_approved('public', *self.public()), False)
        self.assertEqual(self.runner.calls, [])

    def test_changed_signed_provisioning_inputs_are_not_approved(self):
        name = 'server_admin_owner_email'
        portal = (snapshot({name: 1}), snapshot({name: 1}, {name: 2}, held=True), snapshot({name: 2}, last='2026-12-07T00:00:00Z'))
        self.vault(name, 2)
        self.assertIs(self.services.secrets_approved('portal', *portal), True)
        (self.paths.libexec / 'provision-admin-portal.sql').write_bytes(b'SELECT 2;\n')
        self.assertIs(self.services.secrets_approved('portal', *portal), False)

    def test_retired_names_in_snapshots_are_pruned_like_live_state(self):
        name, retired = 'google_client_secret', 'server_signup_emails'
        before, pending = snapshot({name: 1, retired: 3}), snapshot({name: 1}, {name: 2}, held=True)
        after = snapshot({name: 2, retired: 3}, last='2026-12-07T00:00:00Z')
        self.vault(name, 2, b'client-two')
        self.assertIs(self.services.secrets_approved('public', before, pending, after), True)
        self.podman(name, b'client-two')
        self.assertEqual(self.services.verify_secrets('public', after), 'complete')
        with self.assertRaises(Invalid):
            self.services.secrets_approved('public', before, snapshot({name: 1}, {name: 2, retired: 4}), after)

    def test_a_value_that_cannot_be_derived_is_changed_approval(self):
        name = 'corpus_reader_password'
        self.vault(name, 5, b'\xffreader')
        cases = ((snapshot({}), snapshot({}, {name: 5}, held=True), snapshot({name: 5}, last='2026-12-07T00:00:00Z')),
                 (None, snapshot({}, {name: 5}, held=True), snapshot({name: 5}, last='2026-12-07T00:00:00Z')))
        for case in cases:
            self.assertIs(self.services.secrets_approved('public', *case), False)
        self.assertEqual(self.runner.calls, [fetch(name)] * 2)

    def test_a_password_that_fails_the_form_check_is_never_an_approved_effect(self):
        name = 'corpus_reader_password'
        cases = ((snapshot({}), snapshot({}, {name: 5}, held=True), snapshot({name: 5}, last='2026-12-07T00:00:00Z')),
                 (None, snapshot({}, {name: 5}, held=True), snapshot({name: 5}, last='2026-12-07T00:00:00Z')))
        for value in (b'line\nbreak', b'carriage\rreturn', b'nul\0byte', b'a' * 1025, b'trailing\n'):
            with self.subTest(value=value[:10]):
                self.runner.calls.clear()
                self.vault(name, 5, value)
                for case in cases:
                    self.assertIs(self.services.secrets_approved('public', *case), False)
                self.assertEqual(self.runner.calls, [fetch(name)] * 2)

    def test_a_pending_name_that_left_the_policy_is_dropped_from_pending(self):
        name, gone = 'google_client_secret', 'backup_s3_key'
        before, pending, after = snapshot({name: 1}, {gone: 4}), self.public()[1], self.public()[2]
        self.vault(name, 2)
        with self.assertRaises(Invalid):
            self.services.secrets_approved('public', before, pending, after)
        self.rules['secrets'].remove(gone)
        self.assertEqual(self.services.secret_policy(), frozenset(self.rules['secrets']))
        self.assertIs(self.services.secrets_approved('public', before, pending, after), True)

    def test_changed_vault_version_wins_over_an_underivable_value(self):
        self.vault('corpus_reader_password', 5, b'\xffreader')
        self.vault('google_client_secret', 3)
        pending = snapshot({}, {'corpus_reader_password': 5, 'google_client_secret': 2}, held=True)
        after = snapshot({'corpus_reader_password': 5, 'google_client_secret': 2}, last='2026-12-07T00:00:00Z')
        self.assertIs(self.services.secrets_approved('public', None, pending, after), False)

    def test_vault_failure_is_transient(self):
        self.answer(fetch('google_client_secret'), CommandError('command failed', returncode=1, code='ServiceError'))
        with self.assertRaises(CommandError):
            self.services.secrets_approved('public', *self.public())

    def test_unknown_partition_is_refused(self):
        with self.assertRaises(ValueError):
            self.services.secrets_approved('private', *self.public())


class SecretReconcileTest(SecretFixture):
    def test_unconsumed_public_secret_is_replaced_without_closing_ingress(self):
        self.vault('backup_s3_key', 2, b'key-two')
        self.services.reconcile_secrets('public', snapshot({}, {'backup_s3_key': 2}, held=True))
        self.assertEqual(self.runner.calls, [fetch('backup_s3_key'), create('backup_s3_key')])
        self.assertEqual(self.runner.kwargs[1]['input'], b'key-two')
        self.assertFalse(self.paths.hold.exists())

    def test_public_secret_recreates_its_consumers_and_never_starts_caddy(self):
        self.vault('google_client_secret', 2, b'client-two')
        for argv in (STOP_STACK, ('systemctl', '--user', 'start', 'trachuan-queryembed.service'),
                     ('systemctl', '--user', 'start', 'trachuan-migrate.service'),
                     ('systemctl', '--user', 'start', 'trachuan-server.service', 'trachuan-web.service')):
            self.answer(argv, b'')
        self.answer(('systemctl', '--user', 'stop', 'trachuan-caddy.service'), b'')
        self.answer(show('Result', 'trachuan-migrate.service'), b'success\n')
        self.services.reconcile_secrets('public', self.public()[1])
        self.assertEqual(self.runner.calls, [
            fetch('google_client_secret'), ('systemctl', '--user', 'stop', 'trachuan-caddy.service'), create('google_client_secret'),
            STOP_STACK, HBA_CHECK, ('systemctl', '--user', 'start', 'trachuan-queryembed.service'),
            ('systemctl', '--user', 'start', 'trachuan-migrate.service'), show('Result', 'trachuan-migrate.service'), DISABLE,
            ('systemctl', '--user', 'start', 'trachuan-server.service', 'trachuan-web.service'), PROBE])
        self.assertFalse(any(call[:3] == ('systemctl', '--user', 'start') and 'trachuan-caddy.service' in call
                             for call in self.runner.calls))

    def test_derived_secret_is_replaced_with_its_source(self):
        self.vault('corpus_reader_password', 5, b'p w')
        self.answer(('systemctl', '--user', 'stop', 'trachuan-caddy.service'), b'')
        self.services.reconcile_secrets('public', snapshot({}, {'corpus_reader_password': 5}, held=True))
        self.assertEqual(self.runner.calls[1:], [create('corpus_reader_password'), create('server_corpus_database_url')])
        self.assertEqual(self.runner.kwargs[2]['input'],
                         b'postgres://corpus_reader:p%20w@127.0.0.1:5432/{database}?sslmode=disable')

    def test_underivable_secret_supersedes_before_any_write_without_carrying_the_value(self):
        self.vault('corpus_reader_password', 5, b'\xffreader')
        with self.assertRaises(Superseded) as caught:
            self.services.reconcile_secrets('public', snapshot({}, {'corpus_reader_password': 5}, held=True))
        self.assertEqual((caught.exception.__cause__, caught.exception.__context__), (None, None))
        self.assertNotIn('reader', repr(caught.exception.args))
        self.assertEqual(self.runner.calls, [fetch('corpus_reader_password')])
        with self.assertRaises(ValueError) as caught:
            derived('corpus_reader_password', b'\xffreader')
        self.assertNotIsInstance(caught.exception, UnicodeError)
        self.assertEqual((caught.exception.__cause__, caught.exception.__context__), (None, None))
        self.assertNotIn('reader', repr(caught.exception.args))

    def test_a_password_that_fails_the_form_check_supersedes_before_any_write(self):
        name = 'corpus_reader_password'
        self.vault(name, 5, b'line\nbreak')
        with self.assertRaises(Superseded) as caught:
            self.services.reconcile_secrets('public', snapshot({}, {name: 5}, held=True))
        self.assertEqual((caught.exception.__cause__, caught.exception.__context__), (None, None))
        self.assertNotIn('break', repr(caught.exception.args))
        self.assertEqual(self.runner.calls, [fetch(name)])

    def test_changed_approval_during_reconciliation_supersedes_before_any_write(self):
        self.vault('backup_s3_key', 3)
        with self.assertRaises(Superseded):
            self.services.reconcile_secrets('public', snapshot({}, {'backup_s3_key': 2}, held=True))
        self.assertEqual(self.runner.calls, [fetch('backup_s3_key')])
        self.rules['secrets'].remove('backup_s3_key')
        with self.assertRaises(Superseded):
            self.services.reconcile_secrets('public', snapshot({}, {'backup_s3_key': 2}))
        self.assertEqual(self.runner.calls, [fetch('backup_s3_key')])

    def test_unreconcilable_pending_snapshot_fails_the_intent_without_commands(self):
        for pending in (snapshot({'backup_s3_key': 1}), b'{', snapshot({}, {PASSWORD: 2})):
            with self.assertRaises(Invalid) as caught:
                self.services.reconcile_secrets('public', pending)
            self.assertNotIsInstance(caught.exception, (Foreign, Superseded))
        self.assertEqual(self.runner.calls, [])

    def test_connector_secret_is_replaced_and_the_held_connector_verified(self):
        self.vault('cloudflared_tunnel_token', 2, b'token')
        self.answer(create('cloudflared_tunnel_token'), b'')
        self.answer(('podman', 'container', 'exists', 'trachuan-cloudflared'), absent())
        self.services.reconcile_secrets('connector', snapshot({}, {'cloudflared_tunnel_token': 2}, held=True))
        self.assertEqual(self.runner.calls, [fetch('cloudflared_tunnel_token'), create('cloudflared_tunnel_token'),
                                             ('podman', 'container', 'exists', 'trachuan-cloudflared')])

    def test_portal_secret_provisions_with_the_operator_hold_state(self):
        name = 'server_admin_owner_email'
        self.vault(name, 2, b'owner@example.test')
        self.answer(create(name), b'')
        self.podman(PASSWORD, b'portal-password')
        self.holds.operator = True
        provisioned = []

        def portal(allowed):
            provisioned.append(allowed)
        self.host.provision_admin_portal = portal
        self.services.reconcile_secrets('portal', snapshot({}, {name: 2}, held=True))
        self.assertEqual(provisioned, [True])
        self.assertEqual(self.runner.calls, [fetch(name), create(name), ('podman', 'secret', 'exists', PASSWORD)])
        self.holds.operator, provisioned[:] = False, []
        self.services.reconcile_secrets('portal', snapshot({}, {name: 2}, held=True))
        self.assertEqual(provisioned, [False])

    def test_consumed_portal_secret_follows_the_public_sequence_without_touching_the_connector(self):
        name = 'server_admin_owner_email'
        self.consume(name)
        verified = self.render_connector()
        self.vault(name, 2, b'owner@example.test')
        self.podman(PASSWORD, b'portal-password')
        self.answer(show('Result', 'trachuan-migrate.service'), b'success\n')
        for argv in RESTART:
            self.answer(argv, self.runner.answers.get(argv, b''))
        provisioned = []
        self.host.provision_admin_portal = lambda allowed: provisioned.append((len(self.runner.calls), allowed))
        self.services.reconcile_secrets('portal', snapshot({}, {name: 2}, held=True))
        expected = [fetch(name), ('systemctl', '--user', 'stop', 'trachuan-caddy.service'), create(name),
                    ('podman', 'secret', 'exists', PASSWORD), *RESTART, PROBE]
        self.assertEqual(self.runner.calls, expected)
        self.assertEqual(provisioned, [(4, False)])
        self.assertEqual(verified, [])
        self.assertFalse(self.paths.hold.exists())

    def test_rendered_connector_is_stopped_before_its_token_is_replaced(self):
        verified = self.render_connector()
        self.vault('cloudflared_tunnel_token', 2, b'token')
        self.services.reconcile_secrets('connector', snapshot({}, {'cloudflared_tunnel_token': 2}, held=True))
        self.assertEqual(self.runner.calls, [fetch('cloudflared_tunnel_token'), STOP_CONNECTOR, create('cloudflared_tunnel_token')])
        self.assertEqual(verified, [(3, True)])
        self.assertFalse(any(call[:3] == ('systemctl', '--user', 'start') for call in self.runner.calls))


class SecretVerifyTest(SecretFixture):
    def after(self, name='google_client_secret', version=2, **change):
        return snapshot({name: version}, last='2026-12-07T00:00:00Z', **change)

    def test_complete_requires_identity_podman_value_and_loopback(self):
        self.vault('google_client_secret', 2, b'client-two')
        self.podman('google_client_secret', b'client-two')
        self.assertEqual(self.services.verify_secrets('public', self.after()), 'complete')
        self.assertEqual(self.runner.calls, [fetch('google_client_secret'), ('podman', 'secret', 'exists', 'google_client_secret'),
                                             ('podman', 'secret', 'inspect', '--showsecret', 'google_client_secret'), PROBE])

    def test_missing_or_different_podman_secrets_are_incomplete(self):
        self.vault('google_client_secret', 2, b'client-two')
        self.podman('google_client_secret')
        self.assertEqual(self.services.verify_secrets('public', self.after()), 'incomplete')
        self.podman('google_client_secret', b'client-one')
        self.assertEqual(self.services.verify_secrets('public', self.after()), 'incomplete')
        self.vault('corpus_reader_password', 5, b'reader')
        self.podman('corpus_reader_password', b'reader')
        self.podman('server_corpus_database_url')
        self.assertEqual(self.services.verify_secrets('public', self.after('corpus_reader_password', 5)), 'incomplete')
        self.assertNotIn(PROBE, self.runner.calls)

    def test_failed_loopback_is_incomplete_but_interruption_raises(self):
        self.vault('google_client_secret', 2, b'client-two')
        self.podman('google_client_secret', b'client-two')
        self.answer(PROBE, CommandError('command failed', returncode=22))
        self.assertEqual(self.services.verify_secrets('public', self.after()), 'incomplete')
        stopped = CommandError('command failed', returncode=22)
        stopped.__cause__ = InterruptedError()
        self.answer(PROBE, stopped)
        with self.assertRaises(CommandError):
            self.services.verify_secrets('public', self.after())

    def test_changed_approval_is_blocked(self):
        self.vault('google_client_secret', 3)
        self.assertEqual(self.services.verify_secrets('public', self.after()), 'blocked')
        calls = len(self.runner.calls)
        self.assertEqual(self.services.verify_secrets('public', self.after('smtp_password')), 'blocked')
        (self.paths.quadlet / 'trachuan-web.container').write_bytes(b'[Container]\nImage=other\n')
        self.assertEqual(self.services.verify_secrets('public', self.after()), 'blocked')
        self.assertEqual(len(self.runner.calls), calls)

    def test_after_snapshot_outside_the_legacy_rules_fails_the_intent(self):
        for after in (self.after(pending={'google_client_secret': 2}), b'{', self.after(PASSWORD), self.after(held=True),
                      snapshot({'google_client_secret': 2})):
            with self.assertRaises(Invalid) as caught:
                self.services.verify_secrets('public', after)
            self.assertNotIsInstance(caught.exception, (Foreign, Superseded))
        self.assertEqual(self.runner.calls, [])

    def test_underivable_secret_is_blocked_without_podman_reads(self):
        self.vault('corpus_reader_password', 5, b'\xffreader')
        self.assertEqual(self.services.verify_secrets('public', self.after('corpus_reader_password', 5)), 'blocked')
        self.assertEqual(self.runner.calls, [fetch('corpus_reader_password')])

    def test_a_password_that_fails_the_form_check_is_blocked_without_podman_reads(self):
        self.vault('corpus_reader_password', 5, b'line\nbreak')
        self.assertEqual(self.services.verify_secrets('public', self.after('corpus_reader_password', 5)), 'blocked')
        self.assertEqual(self.runner.calls, [fetch('corpus_reader_password')])

    def test_unreadable_podman_value_raises_without_carrying_it(self):
        self.vault('google_client_secret', 2, b'client-two')
        self.answer(('podman', 'secret', 'exists', 'google_client_secret'), b'')
        for reply in (b'[{"SecretData":"client-two"', json.dumps([dict(SecretData='client-\ud800')]).encode()):
            self.answer(('podman', 'secret', 'inspect', '--showsecret', 'google_client_secret'), reply)
            with self.assertRaises(ValueError) as caught:
                self.services.verify_secrets('public', self.after())
            self.assertNotIsInstance(caught.exception, (Foreign, UnicodeError))
            self.assertEqual((caught.exception.__cause__, caught.exception.__context__), (None, None))

    def test_read_failures_raise(self):
        self.answer(fetch('google_client_secret'), CommandError('command timed out', reason='timeout'))
        with self.assertRaises(CommandError):
            self.services.verify_secrets('public', self.after())
        self.vault('google_client_secret', 2)
        self.answer(('podman', 'secret', 'exists', 'google_client_secret'), CommandError('command failed', returncode=125))
        with self.assertRaises(CommandError):
            self.services.verify_secrets('public', self.after())

    def test_portal_provisioning_check_decides_completeness(self):
        name = 'auth_admin_portal_db_password'
        self.vault(name, 2, b'portal-two')
        self.podman(name, b'portal-two')
        self.podman('auth_admin_portal_database_url',
                    b'postgres://auth_admin_portal:portal-two@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256')
        checks = []

        def portal(allowed):
            checks.append(allowed)
        self.host.provision_admin_portal = portal
        self.assertEqual(self.services.verify_secrets('portal', self.after(name)), 'complete')
        self.assertEqual(checks, [False])
        self.assertEqual(self.runner.calls[-1], PROBE)
        self.assertNotIn(('podman', 'container', 'exists', 'trachuan-cloudflared'), self.runner.calls)
        self.holds.status = 255
        self.assertEqual(self.services.verify_secrets('portal', self.after(name)), 'complete')

        def refused(allowed):
            raise CommandError('operator hold required', returncode=75, code='OperatorHoldRequired')
        self.host.provision_admin_portal = refused
        self.assertEqual(self.services.verify_secrets('portal', self.after(name)), 'incomplete')

    def test_connector_verification_checks_the_held_connector_without_loopback(self):
        self.vault('cloudflared_tunnel_token', 2, b'token')
        self.podman('cloudflared_tunnel_token', b'token')
        self.answer(('podman', 'container', 'exists', 'trachuan-cloudflared'), absent())
        self.assertEqual(self.services.verify_secrets('connector', self.after('cloudflared_tunnel_token')), 'complete')
        self.assertNotIn(PROBE, self.runner.calls)
        self.holds.status = 255
        self.assertEqual(self.services.verify_secrets('connector', self.after('cloudflared_tunnel_token')), 'incomplete')


class HostSecretValueTest(AdapterFixture):
    def inspect(self, reply):
        self.answer(('podman', 'secret', 'inspect', '--showsecret', 'google_client_secret'), reply)
        return self.host.secret_value('google_client_secret')

    def test_returns_the_inspected_value(self):
        self.assertEqual(self.inspect(json.dumps([dict(SecretData='client-two')]).encode()), b'client-two')

    def test_unreadable_inspection_raises_a_fresh_error_without_the_value(self):
        for reply in (b'[{"SecretData":"client-two"', json.dumps([dict(SecretData='client-\ud800two')]).encode(),
                      b'[{"SecretData":"client-two"}' + b']' * 2, json.dumps(dict(SecretData='client-two')).encode(),
                      b'[' * 5000 + b']' * 5000):
            with self.assertRaises(ValueError) as caught:
                self.inspect(reply)
            self.assertEqual(type(caught.exception), ValueError)
            self.assertEqual(caught.exception.args, ('invalid Podman secret inspection',))
            self.assertEqual((caught.exception.__cause__, caught.exception.__context__), (None, None))
            self.assertNotIn('client', repr(caught.exception))


if __name__ == '__main__':
    unittest.main()
