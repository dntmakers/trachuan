import os
from pathlib import Path

from . import deploy_ingress_owed as owed
from .deploy_ingress_deploy_lock import ENV
from .deploy_ingress_edges import closure, edge_started, hold_present
from .deploy_ingress_elect import boot_id, elect
from .deploy_ingress_gate_rules import election_current
from .deploy_ingress_lock import acquire
from .deploy_ingress_projection import Projections
from .deploy_ingress_support import HOLDS_WAIT, read_state
from .deploy_ingress_tree import SupportError, version_of
from .deploy_io import CommandError, interrupted


CADDY = 'trachuan-caddy.service'
CADDY_START_SECONDS = 210


def resume_election(paths, version, contracts, boot, deploy_lock_fd):
    owner, group = paths.trusted_owner, paths.trusted_group
    root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        if read_state(root_fd, owner) is None:
            return None
        store = Projections(root_fd, owner, group)
        try:
            try:
                record = store.read()
            except (OSError, ValueError):
                return None
            if record is None or record.value()['mode'] not in ('legacy', 'enabled') or election_current(store, record, boot):
                return None
        finally:
            store.close()
        environ = {} if deploy_lock_fd is None else {ENV: str(deploy_lock_fd)}
        return elect(root_fd, paths.root, version, owner=owner, group=group, environ=environ, contracts=contracts, boot=boot,
                     owe=True)
    finally:
        os.close(root_fd)


def running_version():
    try:
        return version_of(str(Path(__file__).resolve().parent))
    except SupportError:
        return None


def caddy_state(host):
    return host.user('systemctl', '--user', 'show', '--property=ActiveState', '--value', CADDY, timeout=30).strip()


def start_caddy(host, result):
    try:
        edge_started(host, unverified=False)
        host.user('systemctl', '--user', 'start', CADDY, timeout=CADDY_START_SECONDS)
        state = caddy_state(host)
    except (CommandError, OSError, ValueError) as error:
        if interrupted(error):
            raise
        reason = 'timeout' if isinstance(error, CommandError) and error.reason == 'timeout' else 'command error'
    else:
        if state == b'active':
            return True
        reason = state[:32].decode('ascii', 'replace')
    _warn(result, 'caddy start failed: ' + reason)
    return False


def _warn(result, message):
    result.append(dict(level='warning', step='election', message=message))


def publish_election(paths, contracts, host, result):
    version = running_version()
    if version is None:
        return
    try:
        outcome = resume_election(paths, version, contracts, lambda: boot_id(paths.root), host.deploy_lock_fd)
    except (OSError, ValueError) as error:
        outcome = ('closed', 'undecided: ' + type(error).__name__)
    if outcome is not None and outcome[0] == 'closed':
        _warn(result, 'ingress election closed: ' + outcome[1])


def _decide(paths, host, result, reconciled, closed, outcome, record):
    unsettled = outcome is not None and outcome.kind in ('failed', 'pending', 'closed')
    if not reconciled:
        _warn(result, 'caddy start skipped: holds not reconciled')
    elif closed or unsettled or 'caddy' in closure(paths)[1]:
        _warn(result, 'caddy start skipped: ingress closed')
    elif record:
        return start_caddy(host, result)
    else:
        return True
    return hold_present(paths)


def start_election(paths, host, result, *, reconciled, closed, outcome=None):
    owner = paths.trusted_owner
    root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        store = Projections(root_fd, owner, paths.trusted_group)
        try:
            with acquire(root_fd, owner, timeout=HOLDS_WAIT):
                record = store.owed_record()
            intent = owed.intent_state(paths)
            if intent == 'verified' and not owed.same_boot(paths, 'verified'):
                owed.settle_intent(paths)
                intent = None
            if record is None and intent is None:
                return
            if intent != 'verified' and record and not _decide(paths, host, result, reconciled, closed, outcome, record):
                return
            if record is not None:
                with acquire(root_fd, owner, timeout=HOLDS_WAIT) as lock:
                    store.discharge(lock, record)
            owed.settle_intent(paths)
        finally:
            store.close()
    finally:
        os.close(root_fd)
