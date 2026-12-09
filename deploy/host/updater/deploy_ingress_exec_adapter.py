import hashlib
import os
import re

from .deploy_floor import check_floor
from .deploy_host_caddy import MANAGER, MANAGER_INTERFACE, SERVICE, UNIT, UNIT_INTERFACE, property_value, unit_property
from .deploy_ingress_deployment import snapshot_state
from .deploy_ingress_edges import EDGES, edge_started, ensure_edges_closed
from .deploy_ingress_elect import boot_id
from .deploy_ingress_exec_adapter_secrets import SecretAdapter
from .deploy_ingress_exec_files import Effects
from .deploy_ingress_exec_services import PRODUCTION_ALIASES, Foreign, Superseded
from .deploy_io import CommandError, decode


CADDY = 'trachuan-caddy.service'
CLOSED_INSTALLER = ('install-closed.sh', 'install-steps.sh')
INSTALLER_REFUSAL = 65
SYSTEMD = 'org.freedesktop.systemd1'
UNIT_ACTIONS = ('reset-caddy', 'reload-manager')
SETTLING = ('activating', 'deactivating', 'reloading', 'maintenance')
JOB = re.compile(r'/org/freedesktop/systemd1/job/([1-9][0-9]{0,9})\Z')
JOB_MAX = 4294967295


def _job(path):
    found = JOB.fullmatch(path) if type(path) is str else None
    if found is None or int(found[1]) > JOB_MAX:
        raise ValueError('invalid manager job path')
    return int(found[1])


def _reply(raw, kind, what):
    value = decode(raw, what)
    if (not isinstance(value, dict) or set(value) != {'type', 'data'} or value['type'] != kind
            or type(value['data']) is not list or len(value['data']) != 1):
        raise ValueError('invalid ' + what)
    return value['data'][0]


def _jobs(entries):
    if type(entries) is not list:
        raise ValueError('invalid manager jobs')
    jobs = {}
    for entry in entries:
        if (type(entry) is not list or len(entry) != 6 or type(entry[0]) is not int
                or not all(type(field) is str for field in entry[1:])):
            raise ValueError('invalid manager job')
        if not 1 <= entry[0] <= JOB_MAX or entry[0] in jobs or _job(entry[4]) != entry[0]:
            raise ValueError('invalid manager job')
        jobs[entry[0]] = tuple(entry[1:4])
    return jobs


class HostServices:
    def __init__(self, host, store, secrets):
        self.host, self.store = host, store
        self._secrets = SecretAdapter(host, secrets)

    def stop_edges(self):
        ensure_edges_closed(self.host, EDGES)

    def unit(self, action, gate, after_install, spend):
        if action not in UNIT_ACTIONS:
            raise ValueError('unsupported unit action')
        state = self._deployed()
        journal = state['journal'] or {}
        if gate['manifest'] not in (state['active'], journal.get('target'), journal.get('previous')):
            raise Foreign('unit gate names no deployed release')
        self._release(self._retained(gate['manifest']), gate)
        if not after_install and state['installed_bundle'] != gate['bundle']:
            raise Foreign('unit gate bundle is not the installed bundle')
        if action == 'reset-caddy':
            self._reset_caddy(spend)
        else:
            spend()
            self._reload_manager()

    def install(self, gate, spend):
        candidate = self._retained(gate['manifest'])
        self._release(candidate, gate)
        if not all(name in candidate.files for name in CLOSED_INSTALLER):
            raise Foreign('retained release has no closed installer')
        directory = self.store.unpack(candidate)
        spend()
        try:
            self.host.install_closed(directory)
        except CommandError as error:
            if error.returncode == INSTALLER_REFUSAL:
                raise Foreign('closed installer refused the retained release') from None
            raise

    def _retained(self, manifest):
        try:
            return self.store.load(manifest)
        except (FileNotFoundError, NotADirectoryError, IsADirectoryError):
            raise Foreign('retained release is missing') from None
        except CommandError as error:
            if error.returncode is None or error.returncode < 0:
                raise
            raise Foreign('retained release fails its signature check') from None
        except ValueError:
            raise Foreign('retained release fails its checks') from None

    def secret_policy(self):
        return self._secrets.policy()

    def secrets_approved(self, partition, before, pending, after):
        return self._secrets.approved(partition, before, pending, after)

    def reconcile_secrets(self, partition, pending):
        self._secrets.reconcile(partition, pending)

    def verify_secrets(self, partition, after):
        return self._secrets.verify(partition, after)

    def running(self, boot, invocation):
        if boot_id(self.host.paths.root) != boot:
            return False
        before = self._property(UNIT_INTERFACE, 'ActiveState', 's')
        current = self._invocation()
        after = self._property(UNIT_INTERFACE, 'ActiveState', 's')
        if current != invocation:
            return False
        if before in SETTLING or after in SETTLING:
            raise ValueError('caddy unit is still changing state')
        return before == after == 'active'

    def submit_start(self):
        edge_started(self.host)
        raw = self.host.user('busctl', '--user', '--json=short', 'call', SYSTEMD, MANAGER, MANAGER_INTERFACE, 'StartUnit', 'ss',
                             CADDY, 'fail', timeout=30, stdout_limit=4096)
        return _job(_reply(raw, 'o', 'caddy start job'))

    def manager_job(self, job):
        if type(job) is not int or not 1 <= job <= JOB_MAX:
            raise ValueError('invalid manager job')
        raw = self.host.user('busctl', '--user', '--json=short', 'call', SYSTEMD, MANAGER, MANAGER_INTERFACE, 'ListJobs',
                             timeout=30, stdout_limit=1024 * 1024)
        entry = _jobs(_reply(raw, 'a(usssoo)', 'manager jobs')).get(job)
        if entry is None:
            return dict(job=job, unit=None, type=None, state='absent', invocation=None, control_pid=None)
        unit, kind, state = entry
        if unit != CADDY:
            return dict(job=job, unit=unit, type=kind, state=state, invocation=None, control_pid=None)
        invocation = self._invocation()
        return dict(job=job, unit=unit, type=kind, state=state, invocation=invocation,
                    control_pid=self._property(SERVICE, 'ControlPID', 'u'))

    def _release(self, candidate, gate):
        if candidate.hash != gate['manifest'] or candidate.manifest['host_bundle']['sha256'] != gate['bundle']:
            raise Foreign('release differs from the effect gate')
        try:
            check_floor(candidate.manifest['sequence'], int(gate['floor']))
        except ValueError:
            raise Foreign('release is below the effect gate floor') from None
        raw = self._current('contracts')
        if raw is None:
            raise Foreign('contract receipt is missing')
        contracts = gate['contracts']
        if len(raw) != contracts['bytes'] or hashlib.sha256(raw).hexdigest() != contracts['sha256']:
            raise Foreign('contract receipt differs from the effect gate')

    def _current(self, alias):
        root_fd = os.open(self.host.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            return Effects(root_fd, PRODUCTION_ALIASES, None, None, self.host.paths.trusted_owner, None).current(alias)
        finally:
            os.close(root_fd)

    def _deployed(self):
        raw = self._current('state')
        if raw is None:
            raise Foreign('deployment state is missing')
        try:
            return snapshot_state(raw)
        except ValueError:
            raise Foreign('deployment state fails its schema') from None

    def _reset_caddy(self, spend):
        loaded = self._property(UNIT_INTERFACE, 'LoadState', 's') == 'loaded'
        spend()
        if not loaded:
            self.host.user('systemctl', '--user', 'daemon-reload', timeout=60)
            if self._property(UNIT_INTERFACE, 'LoadState', 's') != 'loaded':
                raise Foreign('caddy unit is not loaded after one daemon-reload')
        self.host.user('systemctl', '--user', 'reset-failed', CADDY, timeout=30)
        state, pid = self._property(UNIT_INTERFACE, 'ActiveState', 's'), self._property(SERVICE, 'MainPID', 'u')
        if state in SETTLING:
            raise ValueError('caddy unit is still changing state')
        if state != 'inactive' or pid != 0:
            raise Superseded('caddy is not inactive after reset-failed')

    def _reload_manager(self):
        self.host.user('systemctl', '--user', 'daemon-reload', timeout=60)
        if property_value(self.host, UNIT, UNIT_INTERFACE, 'NeedDaemonReload') != ('b', False):
            raise ValueError('caddy unit still needs a manager reload')

    def _property(self, interface, name, kind):
        return unit_property(self.host, UNIT, interface, name, kind)

    def _invocation(self):
        data = self._property(UNIT_INTERFACE, 'InvocationID', 'ay')
        if (type(data) is not list or len(data) not in (0, 16)
                or not all(type(item) is int and 0 <= item <= 255 for item in data)):
            raise ValueError('invalid caddy InvocationID')
        return bytes(data).hex()
