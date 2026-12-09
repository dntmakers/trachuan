import fcntl
import hashlib
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_lock, deploy_ingress_objects
from .deploy_ingress_exec_services import AliasPath
from .deploy_vault import names
from .ingress_store_vectors import STORE_MODULES, _RootView


HELD, CLEARING = b'held\n', b'clearing\n'
DEPLOY = ('var', 'lib', 'trachuan-deploy')
ALIAS_TABLE = {
    'state': AliasPath(DEPLOY, 'state.json', 0o600, 16 * 1024 * 1024),
    'contracts': AliasPath(DEPLOY, 'contracts.json', 0o600, 65536),
    'public-secrets': AliasPath(DEPLOY, 'secrets-state.json', 0o600, 65536),
    'portal-secrets': AliasPath(DEPLOY, 'portal-secrets-state.json', 0o600, 65536),
    'connector-secrets': AliasPath(DEPLOY, 'connector-secrets-state.json', 0o600, 65536),
    'deploy-mode': AliasPath(('etc', 'trachuan'), 'deploy-mode', 0o644, 64),
}


def sha(data):
    return hashlib.sha256(data).hexdigest()


def ref(data):
    return dict(sha256=sha(data), bytes=len(data))


def exec_modules():
    from . import deploy_ingress_exec_files, deploy_ingress_exec_holds, deploy_ingress_executor
    from . import deploy_ingress_attempt, deploy_ingress_holds, deploy_ingress_legacy, deploy_ingress_projection
    from . import deploy_ingress_receipt, deploy_ingress_replay_bound, deploy_ingress_writes
    return STORE_MODULES + (deploy_ingress_exec_files, deploy_ingress_exec_holds, deploy_ingress_executor,
                            deploy_ingress_attempt, deploy_ingress_holds, deploy_ingress_legacy, deploy_ingress_projection,
                            deploy_ingress_receipt, deploy_ingress_replay_bound, deploy_ingress_writes)


def lock_held(root):
    fd = os.open(Path(root) / 'run/trachuan-holds.lock', os.O_RDONLY)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        return True
    finally:
        os.close(fd)
    return False


class FakeServices:
    def __init__(self, root):
        self.root, self.calls, self.held_during, self.effects_run, self.after_install = root, [], [], [], []
        self.verify_status, self.approved, self.is_running, self.fail, self.late = 'complete', True, True, None, None
        self.policy = frozenset(names())

    def _call(self, *call):
        self.calls.append(call)
        if lock_held(self.root):
            self.held_during.append(call)
        if self.fail is not None and self.fail[0] == call[0]:
            raise self.fail[1]

    def _effect(self, name):
        self.effects_run.append(name)
        if self.late is not None and self.late[0] == name:
            raise self.late[1]

    def stop_edges(self):
        self._call('stop_edges')

    def unit(self, action, gate, after_install, spend):
        self._call('unit', action, gate['manifest'])
        self.after_install.append(after_install)
        spend()
        self._effect('unit')

    def install(self, gate, spend):
        self._call('install', gate['manifest'])
        spend()
        self._effect('install')

    def secret_policy(self):
        return self.policy

    def secrets_approved(self, partition, before, pending, after):
        self._call('secrets_approved', partition)
        return self.approved

    def reconcile_secrets(self, partition, pending):
        self._call('reconcile_secrets', partition, pending)
        self._effect('reconcile_secrets')

    def verify_secrets(self, partition, after):
        self._call('verify_secrets', partition, after)
        return self.verify_status

    def running(self, boot, invocation):
        self._call('running', boot, invocation)
        return self.is_running

    def submit_start(self):
        self._call('submit_start')
        return 7

    def manager_job(self, job):
        self._call('manager_job', job)
        return {}


class ExecFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        for path, mode in (('var/lib/trachuan-deploy/ingress-objects', 0o700), ('srv/trachuan/state/holds', 0o755),
                           ('srv/trachuan/state/.deploy-hold-ownership', 0o700), ('run/trachuan-ingress', 0o755),
                           ('etc/trachuan', 0o755)):
            (self.root / path).mkdir(parents=True, exist_ok=True)
            os.chmod(self.root / path, mode)
        self.group = 0
        view = _RootView(os.getuid())
        for module in exec_modules():
            patcher = mock.patch.object(module, 'os', view)
            patcher.start()
            self.addCleanup(patcher.stop)
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.stores = deploy_ingress_objects.ProtectedStores(self.root_fd, 0)
        self.addCleanup(self.stores.close)
        self.state = self.root / 'srv/trachuan/state'
        self.marker = self.state / 'holds/deploy-hold'
        self.canonical = self.state / 'deploy-hold'
        self.pins_dir = self.state / '.deploy-hold-ownership'
        self.ledger_path = self.root / 'var/lib/trachuan-deploy/deploy-hold-ownership.json'
        self.replay_path = self.root / 'var/lib/trachuan-deploy/ingress-replay.json'
        self.permit = self.root / 'run/trachuan-ingress/caddy-permit.json'
        self.services = FakeServices(self.root)

    def acquire(self):
        return deploy_ingress_lock.acquire(self.root_fd, 0, timeout=5)

    def locked(self):
        lock = self.acquire()
        self.addCleanup(lock.release)
        return lock

    def put(self, data):
        with self.acquire() as lock:
            return self.stores.objects.put(data, lock)

    def same(self, path, pin):
        info = os.stat(path, follow_symlinks=False)
        return (str(info.st_dev), str(info.st_ino)) == (pin['dev'], pin['ino'])
