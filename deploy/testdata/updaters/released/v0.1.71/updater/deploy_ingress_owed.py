from contextlib import ExitStack, contextmanager
import os
from pathlib import Path
import re
import stat
from types import SimpleNamespace

from .deploy_ingress_elect import boot_id
from .deploy_ingress_files import Missing, open_directory
from .deploy_ingress_lock import acquire
from .deploy_ingress_projection import Projections
from .deploy_ingress_support import HOLDS_WAIT
from .deploy_ingress_writes import remove, replace
from .deploy_io import interrupted


INTENT = 'reopen-intent'
PREFIX = 'updater reopen intent v1 '
FORM = re.compile(r'updater reopen intent v1 (opening|verified) boot=([0-9a-f]{32}|-)\n')
DEPLOY = ('var', 'lib', 'trachuan-deploy')
COPIES = ('var', 'run')
UNSAFE = ('unsafe', None)
LIMIT = 128
PURGE_DEPTH = 4


class RecordContradicted(ValueError):
    pass


@contextmanager
def _opened(paths):
    root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        store = Projections(root_fd, paths.trusted_owner, paths.trusted_group)
        try:
            yield root_fd, store
        finally:
            store.close()
    finally:
        os.close(root_fd)


def _store(paths, action):
    with _opened(paths) as (root_fd, store):
        with acquire(root_fd, paths.trusted_owner, timeout=HOLDS_WAIT) as lock:
            return action(store, lock)


def current_boot(paths):
    try:
        return boot_id(paths.root)
    except (OSError, ValueError):
        return '-'


def content(paths, state, boot=None):
    return ('%s%s boot=%s\n' % (PREFIX, state, boot or current_boot(paths))).encode()


def _directory(stack, where, root_fd, store, paths, lock=None):
    try:
        if where == 'run':
            return stack.enter_context(store.runtime(lock, create=lock is not None))
        fd = open_directory(root_fd, DEPLOY, paths.trusted_owner)
    except Missing:
        return None
    stack.callback(os.close, fd)
    return fd


def _safe(info, owner):
    return stat.S_ISREG(info.st_mode) and info.st_uid == owner and stat.S_IMODE(info.st_mode) == 0o600


def _record(directory, owner):
    try:
        info = os.stat(INTENT, dir_fd=directory, follow_symlinks=False)
    except FileNotFoundError:
        return None
    if not _safe(info, owner):
        return UNSAFE
    fd = os.open(INTENT, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
    try:
        opened = os.fstat(fd)
        if not _safe(opened, owner) or (opened.st_dev, opened.st_ino) != (info.st_dev, info.st_ino):
            return UNSAFE
        found = FORM.fullmatch(os.read(fd, LIMIT + 1).decode('ascii'))
    finally:
        os.close(fd)
    return UNSAFE if found is None else found.groups()


def _copy(where, root_fd, store, paths):
    try:
        with ExitStack() as stack:
            directory = _directory(stack, where, root_fd, store, paths)
            return None if directory is None else _record(directory, paths.trusted_owner)
    except (OSError, ValueError):
        return UNSAFE


def _merge(copies):
    found = [copy for copy in copies if copy is not None]
    for state in ('unsafe', 'opening', 'verified'):
        boots = {boot for name, boot in found if name == state}
        if boots:
            return state, boots.pop() if len(boots) == 1 else '-'
    return None, None


def _read(paths):
    try:
        with _opened(paths) as (root_fd, store):
            return _merge([_copy(where, root_fd, store, paths) for where in COPIES])
    except (OSError, ValueError):
        return UNSAFE


def _walk(directory, name, remove, depth=1):
    if depth > PURGE_DEPTH:
        raise ValueError('reopen record directory too deep')
    fd = os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=directory)
    try:
        for entry in os.listdir(fd):
            if stat.S_ISDIR(os.stat(entry, dir_fd=fd, follow_symlinks=False).st_mode):
                _walk(fd, entry, remove, depth + 1)
            elif remove:
                os.unlink(entry, dir_fd=fd)
    finally:
        os.close(fd)
    if remove:
        os.rmdir(name, dir_fd=directory)


def _unblock(directory, remove=True):
    try:
        info = os.stat(INTENT, dir_fd=directory, follow_symlinks=False)
    except FileNotFoundError:
        return
    if stat.S_ISDIR(info.st_mode):
        _walk(directory, INTENT, remove)
        if remove:
            os.fsync(directory)


def _put(where, root_fd, store, paths, data, lock=None):
    with ExitStack() as stack:
        directory = _directory(stack, where, root_fd, store, paths, lock)
        if directory is None:
            raise FileNotFoundError('reopen record directory missing')
        _unblock(directory)
        replace(directory, INTENT, data, mode=0o600)


def _place(where, root_fd, store, paths, data):
    if where != 'run':
        return _put(where, root_fd, store, paths, data)
    with acquire(root_fd, paths.trusted_owner, timeout=HOLDS_WAIT) as lock:
        return _put(where, root_fd, store, paths, data, lock)


def _drop(where, root_fd, store, paths):
    with ExitStack() as stack:
        directory = _directory(stack, where, root_fd, store, paths)
        if directory is not None:
            _unblock(directory)
            remove(directory, INTENT)


def _attempt(action):
    try:
        action()
    except Exception as error:
        if interrupted(error):
            raise
        return error
    return None


def _write(paths, state):
    boot = current_boot(paths)
    if state == 'verified' and boot == '-':
        raise ValueError('boot identity unreadable; verified not recorded')
    data = content(paths, state, boot)
    failure = written = None
    with _opened(paths) as (root_fd, store):
        for where in COPIES:
            error = _attempt(lambda: _place(where, root_fd, store, paths, data))
            if error is None:
                written = where
                break
            failure = failure or error
        if written is None:
            raise failure
        for other in COPIES:
            if other != written:
                error = _attempt(lambda: _drop(other, root_fd, store, paths))
                failure = error or failure
    found, recorded = _read(paths)
    if found != state or (state == 'verified' and recorded != boot):
        raise failure or RecordContradicted('reopen record contradicted by another copy')


def intend(paths):
    _write(paths, 'opening')


def verify_intent(paths):
    _write(paths, 'verified')


def at_root(root, owner, group):
    root = Path(root)
    return SimpleNamespace(root=root, state=root / 'var/lib/trachuan-deploy', trusted_owner=owner, trusted_group=group,
                           hold=root / 'srv/trachuan/state/deploy-hold')


def intent_state(paths):
    return _read(paths)[0]


def _this_boot(paths, recorded):
    return recorded not in (None, '-') and recorded == current_boot(paths)


def same_boot(paths, state):
    found, recorded = _read(paths)
    return found == state and _this_boot(paths, recorded)


def abandon_intent(paths):
    failure = None
    with _opened(paths) as (root_fd, store):
        for where in COPIES:
            error = _attempt(lambda: _drop(where, root_fd, store, paths))
            failure = failure or error
    if failure is not None:
        raise failure


def require_removable(paths):
    with _opened(paths) as (root_fd, store):
        for where in COPIES:
            with ExitStack() as stack:
                directory = _directory(stack, where, root_fd, store, paths)
                if directory is not None:
                    _unblock(directory, remove=False)


def settle_intent(paths):
    if intent_state(paths) == 'verified':
        abandon_intent(paths)


def owe_start(paths):
    def record(store, lock):
        election = store.election()
        if election is None:
            raise ValueError('no election to owe a Caddy start')
        if election.value()['mode'] == 'legacy':
            store.elect(election, lock, owe=True)
    _store(paths, record)


def discharge_start(paths):
    def discharge(store, lock):
        store.discharge(lock, store.owed_record())
    _store(paths, discharge)


def released_by_operator(paths, root_fd, lock):
    found, recorded = _read(paths)
    if found is not None and _this_boot(paths, recorded):
        store = Projections(root_fd, paths.trusted_owner, paths.trusted_group)
        try:
            store.discharge(lock, store.owed_record())
        finally:
            store.close()
    abandon_intent(paths)


def released(paths):
    try:
        discharge_start(paths)
        abandon_intent(paths)
    except Exception as error:
        if interrupted(error):
            raise


def discharged(paths, note=lambda message: None):
    unwritten = None
    try:
        verify_intent(paths)
    except Exception as error:
        if interrupted(error):
            raise
        unwritten = error
    kept = False
    for _ in range(2 if unwritten is not None else 1):
        try:
            discharge_start(paths)
            kept = False
            break
        except Exception as error:
            if interrupted(error):
                raise
            kept = True
    if unwritten is not None:
        if kept:
            raise unwritten
        abandon_intent(paths)
        note('verified reopen could not record verified and removed its record: ' + type(unwritten).__name__)
        return
    try:
        if not kept:
            settle_intent(paths)
    except Exception as error:
        if interrupted(error):
            raise
        kept = True
    if kept:
        note('verified reopen left its owed start and intent record')
