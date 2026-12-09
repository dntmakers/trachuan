from contextlib import contextmanager
import os

from . import deploy_ingress_owed as owed
from .deploy_bootstrap_recovery import load_previous
from .deploy_host_admin import installed_release
from .deploy_ingress_attempt import AttemptStore
from .deploy_ingress_codec import build
from .deploy_ingress_edges import RESTORE_FILES, closure, ensure_edges_closed, hold_present
from .deploy_ingress_elect import boot_id
from .deploy_ingress_files import Unreadable
from .deploy_ingress_lock import Site, acquire
from .deploy_ingress_projection import Projections
from .deploy_ingress_receipt import CONTRACT
from .deploy_ingress_resume import caddy_state, running_version, start_caddy
from .deploy_ingress_support import HOLDS_WAIT, _load_attempt, selection_digest
from .deploy_ingress_tree import bundle_matches, valid
from .deploy_io import CommandError, interrupted
from .deploy_mode import read_mode
from .deploy_secret_scope import ingress_scope, public_pending
from .deploy_verify import policy


SELECTED = 'selected ingress_recovery_v1 bootstrap needs held phase one, takeover and resume, which this release lacks'
BLOCKED = 'ingress selection blocked without covering ingress_recovery_v1 history'
MISMATCH = 'enabled ingress projection without matching ingress_recovery_v1 history'
ATTEMPT = 'unreadable enablement attempt record blocks a legacy seed'
SUPPORT = 'installed updater or helper differs from the bootstrap bundle'
UNREADABLE = object()
OPEN = ('started', 'recovering')
RUN = 'trachuan-deploy run'
MODE = 'write verify to /etc/trachuan/deploy-mode, then '
TIMER = ['systemctl', 'enable', '--now', 'trachuan-deploy.timer']
OWNED = ('deploy journal open', 'public secret pending')


class StartSkipped(ValueError):
    pass


def runnable(paths, previous):
    if previous is None:
        return False
    try:
        read_mode(paths)
    except ValueError:
        return False
    return True


def next_step(cause, recorded, unready=False):
    if unready and cause in ('deploy journal open', 'deploy journal stopped'):
        return MODE + next_step(cause, True)
    if cause == 'deploy journal stopped':
        return 'when the updater stops, in the deploy runbook'
    if cause == 'restore hold':
        return 'trachuan-deploy hold clear restore once the restore is done, then ' + (RUN if recorded else 'rerun bootstrap')
    if recorded or cause == 'deploy journal open':
        return RUN
    if cause == 'deploy hold':
        return 'trachuan-deploy hold clear deploy, then rerun bootstrap'
    return 'fix it, then rerun bootstrap'


def skipped(cause, recorded, unready=False):
    return 'caddy start skipped: %s; next: %s' % (cause, next_step(cause, recorded, unready))


def enable_timer(host, message):
    try:
        host.runner(TIMER)
    except (CommandError, OSError) as error:
        if interrupted(error):
            raise
        return message + '; timer not enabled'
    return message


class BootstrapRefused(ValueError):
    pass


def decide(selection, current, attempt, malformed, binding, floor):
    digest, selected = selection_digest(selection), selection.enabled(CONTRACT)
    value = None if current is None or current is UNREADABLE else current.value()
    mode = None if value is None else value['mode']
    if attempt is not None or mode == 'blocked':
        bound = set() if attempt is None else {attempt.value()['selection']}
        if mode == 'blocked':
            bound.add(value['selection'])
        raise BootstrapRefused(SELECTED if selected and bound == {digest} else BLOCKED)
    if mode == 'enabled':
        raise BootstrapRefused(SELECTED if selected and value['selection'] == digest else MISMATCH)
    if selected:
        raise BootstrapRefused(SELECTED)
    if mode == 'legacy':
        return build('CapabilitySelection', dict(value, **binding))
    if malformed:
        raise BootstrapRefused(ATTEMPT)
    return build('CapabilitySelection', dict(version=1, contract=CONTRACT, mode='legacy', selection=digest,
                                             floor=str(floor), **binding))


def _current(store):
    try:
        return store.read()
    except Unreadable as error:
        if error.reason in ('io', 'denied'):
            raise
        return UNREADABLE


def _active(host):
    try:
        return caddy_state(host) == b'active'
    except (CommandError, OSError, ValueError) as error:
        if interrupted(error):
            raise
        return False


def _attempt(root_fd, owner, site):
    attempts = AttemptStore(root_fd, owner, site=site)
    try:
        return _load_attempt(attempts)
    finally:
        attempts.close()


class BootstrapIngress:
    def __init__(self, paths):
        self.paths, self.version = paths, running_version()
        self.owner, self.group = paths.trusted_owner, paths.trusted_group
        self.elected = self.started = False
        self.held = None
        self.failures = ()

    @contextmanager
    def _stores(self):
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        site = store = None
        try:
            site = Site(root_fd, self.owner)
            store = Projections(root_fd, self.owner, self.group)
            yield root_fd, site, store
        finally:
            for item in (store, site):
                if item is not None:
                    item.close()
            os.close(root_fd)

    def withdraw(self):
        with self._stores() as (root_fd, _, store), acquire(root_fd, self.owner, timeout=HOLDS_WAIT) as lock:
            store.withdraw(lock)
        self.elected = False

    def _decide(self, root_fd, site, store, selection, candidate, floor):
        support = valid(root_fd, self.version, self.owner, self.group)
        if not bundle_matches(candidate.files, support):
            raise BootstrapRefused(SUPPORT)
        binding = dict(manifest=candidate.hash, helper=support.helper, updater=support.updater)
        current = _current(store)
        return current, decide(selection, current, *_attempt(root_fd, self.owner, site), binding, floor)

    def check(self, host, selection, candidate, floor):
        if self.version is None:
            return
        with self._stores() as (root_fd, site, store):
            self._decide(root_fd, site, store, selection, candidate, floor)
            boot_id(self.paths.root)
            store.require_safe_runtime()
        installed_release(host, candidate)

    def elect(self, selection, candidate, floor):
        if self.version is None:
            return
        with self._stores() as (root_fd, site, store):
            boot = boot_id(self.paths.root)
            with acquire(root_fd, self.owner, timeout=HOLDS_WAIT) as lock:
                current, record = self._decide(root_fd, site, store, selection, candidate, floor)
                store.withdraw(lock)
                if current is None or current is UNREADABLE or current.source_sha256 != record.sha256:
                    store.write(record, lock)
                written = store.read()
                if written is None or written.source_sha256 != record.sha256:
                    raise ValueError('ingress projection changed during bootstrap')
                self.elected = True
                store.elect(build('BootElection', dict(version=1, boot=boot, projection=written.source_sha256,
                                                       mode='legacy')), lock)

    def start(self, host, result, candidate):
        if not self.elected:
            return
        installed_release(host, candidate)
        previous = load_previous(self.paths, self.owner)
        cause = self._cause(host, candidate, previous)
        if cause is not None:
            result.append(dict(level='warning', step='election', message='caddy start skipped: ingress closed'))
            recorded = runnable(self.paths, previous)
            if cause == 'public secret pending' and not recorded:
                self.held = skipped(cause, True)
                return
            unready = previous is not None and not recorded
            message = skipped(cause, recorded, unready)
            if cause in OWNED and next_step(cause, recorded, unready) == RUN:
                message = enable_timer(host, message)
            raise StartSkipped(message)
        self.started = not _active(host)
        start_caddy(host, result)

    def _cause(self, host, candidate, previous):
        journal = (previous.data['journal'] or {}).get('status') if previous is not None else None
        if journal == 'stopped':
            return 'deploy journal stopped'
        if journal in OPEN:
            return 'deploy journal open'
        reason, required = closure(self.paths)
        held = 'caddy' in required
        if held and reason != 'hold':
            return 'ingress closed: ' + reason
        if held and any(os.path.lexists(self.paths.holds_state / name) for name in RESTORE_FILES):
            return 'restore hold'
        bound, host.installed_candidate = host.installed_candidate, lambda: candidate
        try:
            if public_pending(self.paths, host, policy(self.paths.policy)):
                return 'public secret pending'
        finally:
            host.installed_candidate = bound
        if held:
            return 'deploy hold'
        try:
            ingress_scope(self.paths.quadlet, set(), candidate)
        except (OSError, ValueError):
            return 'rendered units differ from the bootstrap candidate'
        return None

    def outcome(self):
        if self.held is not None:
            return 'failed', 'verify', self.held
        return 'bootstrapped', 'complete', 'bootstrap verified; mode verify'

    def settle(self):
        if self.held is not None and not hold_present(self.paths):
            return
        try:
            owed.abandon_intent(self.paths)
        except (OSError, ValueError) as error:
            raise ValueError('reopen record unremovable') from error

    @contextmanager
    def closing(self, host):
        try:
            yield
        except BaseException:
            self.failures = self.close(host)
            raise

    def close(self, host):
        failures = []
        if self.elected:
            try:
                self.withdraw()
            except Exception:
                failures.append('election withdraw failed')
        if self.started:
            try:
                ensure_edges_closed(host, ('caddy',))
                self.started = False
            except Exception:
                failures.append('edge stop unproven')
        return tuple(failures)
