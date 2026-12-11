from pathlib import Path
import re

from .deploy_ingress_codec import build
from .deploy_ingress_deploy_lock import held
from .deploy_ingress_lock import acquire
from .deploy_ingress_projection import Projections, RuntimeUnsafe
from .deploy_ingress_support import CONTRACT, HOLDS_WAIT, read_state, selection_digest
from .deploy_ingress_tree import SupportError, valid


BOOT_ID = 'proc/sys/kernel/random/boot_id'
_BOOT = re.compile(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\Z')


def boot_id(root):
    with (Path(root) / BOOT_ID).open('rb') as source:
        text = source.read(128).decode('ascii').strip()
    if not _BOOT.fullmatch(text):
        raise ValueError('invalid boot identity')
    return text.replace('-', '')


def _history(state, contracts, value):
    try:
        selection = contracts.for_run(state)
    except (ValueError, OSError):
        return 'history invalid'
    enabled = selection.enabled(CONTRACT)
    if value['mode'] == 'legacy' and not enabled:
        return None
    if value['mode'] == 'enabled' and enabled and selection_digest(selection) == value['selection']:
        return None
    return 'history mismatch'


def _support(root_fd, version, owner, group, value):
    try:
        support = valid(root_fd, version, owner, group)
    except (SupportError, OSError):
        return 'support invalid'
    if support.updater != value['updater'] or support.helper != value['helper']:
        return 'support mismatch'
    return None


def _decide(store, root_fd, version, owner, group, contracts):
    try:
        state = read_state(root_fd, owner)
    except (ValueError, OSError):
        return 'state invalid', None
    if state is None:
        return 'state absent', None
    try:
        record = store.read()
    except (ValueError, OSError):
        return 'projection invalid', None
    if record is None:
        return 'projection absent', None
    value = record.value()
    if value['mode'] == 'blocked':
        return 'projection blocked', None
    reason = _history(state, contracts, value) or _support(root_fd, version, owner, group, value)
    return reason, record


def _election(store, root_fd, version, owner, group, contracts, boot):
    store.require_safe_runtime()
    reason, record = _decide(store, root_fd, version, owner, group, contracts)
    if reason is not None:
        return reason, None
    value = record.value()
    return None, build('BootElection', dict(version=1, boot=boot(), projection=record.source_sha256, mode=value['mode']))


def _settle(store, root_fd, owner, reason, election, owe):
    with acquire(root_fd, owner, timeout=HOLDS_WAIT) as lock:
        if election is None:
            store.withdraw(lock)
            return 'closed', reason
        mode = election.value()['mode']
        store.elect(election, lock, owe=owe and mode == 'legacy')
    return 'elected', mode


def elect(root_fd, root, version, *, owner=0, group=0, environ, contracts, boot, owe=False):
    store = Projections(root_fd, owner, group)
    try:
        with held(root_fd, owner, environ=environ):
            try:
                reason, election = _election(store, root_fd, version, owner, group, contracts, boot)
            except RuntimeUnsafe:
                raise
            except Exception as error:
                reason, election = 'undecided: ' + type(error).__name__, None
            return _settle(store, root_fd, owner, reason, election, owe)
    finally:
        store.close()
