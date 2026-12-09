import hashlib
import os
import secrets
import stat

from .deploy_ingress_exec_services import Foreign
from .deploy_ingress_failures import FenceIncomplete
from .deploy_ingress_files import Missing, Unreadable, open_directory, open_file
from .deploy_ingress_hold_links import HOLD, remove_hold
from .deploy_ingress_writes import create, remove


HELD, CLEARING = b'held\n', b'clearing\n'
HELD_SHA = hashlib.sha256(HELD).hexdigest()
RUNTIME = ('run', 'trachuan-ingress')
PERMIT = 'caddy-permit.json'
TARGETS = ('marker', 'canonical')


def _same(info, pin):
    return stat.S_ISREG(info.st_mode) and (str(info.st_dev), str(info.st_ino)) == (pin['dev'], pin['ino'])


def _held(pin):
    return isinstance(pin, dict) and pin.get('bytes') == len(HELD) and pin.get('sha256') == HELD_SHA


def _live(stores, target):
    try:
        fd = open_file(HOLD, stores.target(target), 'hold')
    except Unreadable as error:
        if error.reason != 'unsafe':
            raise
        raise Foreign('live %s hold is not a regular file' % target) from None
    if fd is None:
        return None
    try:
        return os.fstat(fd)
    finally:
        os.close(fd)


def _write(fd, data):
    view = memoryview(data)
    while view:
        count = os.write(fd, view)
        if count <= 0:
            raise OSError('short write')
        view = view[count:]


def create_pin(stores, data, lock):
    if data not in (HELD, CLEARING):
        raise ValueError('pins hold only the held or clearing marker')
    stores.pins.require_lock(lock)
    directory = stores.pins.directory_fd
    name = secrets.token_hex(32)
    fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o644, dir_fd=directory)
    try:
        try:
            os.fchmod(fd, 0o644)
            _write(fd, data)
            os.fsync(fd)
            info = os.fstat(fd)
        finally:
            os.close(fd)
        pin = dict(id=name, dev=str(info.st_dev), ino=str(info.st_ino), uid=stores.pins.owner, mode=0o644, bytes=len(data),
                   sha256=hashlib.sha256(data).hexdigest())
        stores.pins.verify(pin)
        os.fsync(directory)
        return pin
    except BaseException:
        try:
            os.unlink(name, dir_fd=directory)
        except FileNotFoundError:
            pass
        raise


def _replace(stores, target, after):
    pins, directory = stores.pins.directory_fd, stores.target(target)
    aside = '.%s.%s' % (target, secrets.token_hex(32))
    os.link(after['id'], aside, src_dir_fd=pins, dst_dir_fd=pins, follow_symlinks=False)
    try:
        if not _same(os.stat(aside, dir_fd=pins, follow_symlinks=False), after):
            raise Foreign('pin changed while staging its link')
        os.rename(aside, HOLD, src_dir_fd=pins, dst_dir_fd=directory)
    finally:
        try:
            os.unlink(aside, dir_fd=pins)
        except FileNotFoundError:
            pass
        os.fsync(pins)


def link_hold(stores, step, lock):
    stores.pins.require_lock(lock)
    target, before, after = step['target'], step['before'], step['after']
    pin_fd, _ = stores.pins.open_pin(after)
    try:
        live = _live(stores, target)
        if live is not None and _same(live, after):
            if live.st_nlink < 2:
                raise Foreign('live %s hold lost its pin link' % target)
            os.fsync(stores.target(target))
            return 'present'
        directory = stores.target(target)
        if live is None:
            if before is not None:
                raise Foreign('live %s hold is absent, not the step before pin' % target)
            try:
                os.link(after['id'], HOLD, src_dir_fd=stores.pins.directory_fd, dst_dir_fd=directory, follow_symlinks=False)
            except FileExistsError:
                raise Foreign('live %s hold appeared during the link' % target) from None
        else:
            if before is None or not _same(live, before):
                raise Foreign('live %s hold is neither the step before nor after pin' % target)
            stores.pins.verify(before)
            _replace(stores, target, after)
        os.fsync(directory)
        now = _live(stores, target)
        if now is None or not _same(now, after):
            raise Foreign('live %s hold changed during the link' % target)
        return 'applied'
    finally:
        os.close(pin_fd)


def unlink_hold(stores, step, lock):
    stores.pins.require_lock(lock)
    target, before = step['target'], step['before']
    pin_fd, _ = stores.pins.open_pin(before)
    try:
        live = _live(stores, target)
        if live is None:
            os.fsync(stores.target(target))
            return 'present'
        if not _same(live, before) or not remove_hold(stores, target, pin_fd) or _live(stores, target) is not None:
            raise Foreign('live %s hold is neither the step before pin nor absent' % target)
        return 'applied'
    finally:
        os.close(pin_fd)


def revoke_permit(root_fd, owner, group, site, lock):
    site.require(lock)
    try:
        directory = open_directory(root_fd, RUNTIME, owner, group=group)
    except Missing:
        return False
    try:
        return remove(directory, PERMIT)
    finally:
        os.close(directory)


def _create_absent(stores, target):
    directory = stores.target(target)
    try:
        os.stat(HOLD, dir_fd=directory, follow_symlinks=False)
        os.fsync(directory)
        return False
    except FileNotFoundError:
        pass
    return create(directory, HOLD, HELD, stores.target('canonical'))


def hold_fence(stores, lock):
    stores.pins.require_lock(lock)
    written, failures = [], []
    for target in TARGETS:
        try:
            if _create_absent(stores, target):
                written.append(target)
        except Exception as error:
            failures.append(error)
    if failures:
        raise FenceIncomplete('hold fence incomplete', failures)
    return tuple(written)


def _known(value):
    state, wal = value['state'], value['wal']
    pins = [state['holds'].get(name) for name in ('marker', 'canonical', 'clearing')]
    if wal is not None:
        pins += list(wal['retain']['pins'])
        for step in wal['steps']:
            pins += [step.get('before'), step.get('after')]
    return [pin for pin in pins if isinstance(pin, dict)]


def observe_pins(stores, value, lock):
    stores.pins.require_lock(lock)
    known, observed, created = _known(value), {}, []
    try:
        for name in TARGETS:
            live = _live(stores, name)
            match = [] if live is None else [pin for pin in known if _same(live, pin)]
            if live is None:
                observed[name] = None
            elif match:
                stores.pins.verify(match[0])
                observed[name] = match[0]
            else:
                observed[name] = stores.pin_hold(name, lock)
                created.append(observed[name]['id'])
    except BaseException:
        drop_pins(stores, created, lock)
        raise
    return observed, created


def rehold_pins(stores, value, lock):
    observed, created = observe_pins(stores, value, lock)
    target = dict(kind='held')
    try:
        for name in TARGETS:
            if _held(observed[name]):
                target[name] = observed[name]
            else:
                target[name] = create_pin(stores, HELD, lock)
                created.append(target[name]['id'])
    except BaseException:
        drop_pins(stores, created, lock)
        raise
    return target, observed, created


def drop_pins(stores, names, lock):
    for name in names:
        try:
            stores.pins.remove(name, lock)
        except FileNotFoundError:
            pass
