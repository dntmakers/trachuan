from contextlib import contextmanager
import os

from .deploy_ingress_exec_rules import set_hold
from .deploy_ingress_holds import HELD, Holds, ProjectionUnreadable
from .deploy_ingress_lock import Busy, acquire
from .deploy_ingress_writes import create, remove
from .deploy_io import interrupted


HOLDS_WAIT = 30


class HostHolds:
    def __init__(self, paths):
        self.paths = paths
        self.root, self.owner, self.group = paths.root, paths.trusted_owner, paths.trusted_group

    @contextmanager
    def _store(self):
        root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            with Holds(root_fd, self.owner, self.group) as holds:
                yield root_fd, holds
        finally:
            os.close(root_fd)

    @contextmanager
    def _locked(self):
        with self._store() as (root_fd, holds), acquire(root_fd, self.owner, timeout=HOLDS_WAIT) as lock:
            yield holds, lock

    def set_hold(self, name):
        with self._store() as (root_fd, holds), acquire(root_fd, self.owner, timeout=HOLDS_WAIT) as lock:
            if name != 'deploy':
                return holds.set(name, lock)
            return set_hold(holds, name, lock, root_fd=root_fd, owner=self.owner, group=self.group)

    def clear_hold(self, name):
        with self._locked() as (holds, lock):
            holds.clear(name, lock)

    def set_private(self, name, record_pending):
        with self._locked() as (holds, lock):
            holds.set_private(name, record_pending, lock)

    def clear_private(self, name, remove_pending):
        with self._locked() as (holds, lock):
            holds.clear_private(name, remove_pending, lock)

    def observe(self, name):
        with self._locked() as (holds, lock):
            return holds.observe(name, lock)

    def operator_held(self):
        seen = self.observe('operator')
        return seen['marker'] == HELD and seen['canonical'] is not None

    def marker(self, name):
        with self._store() as (_, holds):
            return holds.marker(name)

    def check(self):
        try:
            with self._store() as (_, holds):
                return holds.check()
        except (OSError, ValueError):
            return 255

    def clear_canonical(self):
        root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            with acquire(root_fd, self.owner, timeout=HOLDS_WAIT):
                directory = os.open(self.paths.hold.parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
                try:
                    remove(directory, self.paths.hold.name)
                finally:
                    os.close(directory)
        finally:
            os.close(root_fd)

    def reconcile(self, replay=None):
        with self._locked() as (holds, lock):
            holds.reconcile(lock, replay)


def hold_canonical_absent(paths):
    directory = os.open(paths.hold.parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        return create(directory, paths.hold.name, HELD)
    finally:
        os.close(directory)


def refusal_reason(error):
    if isinstance(error, ProjectionUnreadable):
        return 'hold reconcile refused: projection unreadable'
    if isinstance(error, Busy):
        return 'hold reconcile refused: holds lock busy'
    return 'hold reconcile refused: holds directory unsafe or unreadable'


def reconciled(host, activator, result, replay):
    try:
        host.reconcile_holds(replay=replay)
        return True
    except (OSError, ValueError) as error:
        late = activator.secured(error)
        if late is not None:
            raise late
        result.write('failed', 'holds', refusal_reason(error))
        return False
