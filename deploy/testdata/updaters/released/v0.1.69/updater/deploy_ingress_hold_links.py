import os
import re
import secrets
import stat

from .deploy_ingress_files import Unreadable, open_directory, open_file, owner_id
from .deploy_ingress_lock import NotHeld, Site


HOLD = 'deploy-hold'
PINS = '.deploy-hold-ownership'
STATE = ('srv', 'trachuan', 'state')
TARGETS = ('marker', 'canonical')
_ASIDE = re.compile(r'\.(marker|canonical)\.[0-9a-f]{64}\Z')


class WitnessError(ValueError):
    pass


def ensure_pin_directory(root_fd, site, lock, owner=0):
    owner_id(owner)
    if type(site) is not Site or site.owner != owner:
        raise NotHeld('pin directory needs the holds lock site')
    site.require(lock)
    state = open_directory(root_fd, STATE, owner)
    try:
        try:
            os.mkdir(PINS, 0o700, dir_fd=state)
            created = True
        except FileExistsError:
            created = False
        fd = open_directory(state, (PINS,), owner, True)
        try:
            holds = open_directory(state, ('holds',), owner)
            try:
                if not os.fstat(fd).st_dev == os.fstat(state).st_dev == os.fstat(holds).st_dev:
                    raise WitnessError('pin directory on another filesystem')
            finally:
                os.close(holds)
        finally:
            os.close(fd)
        os.fsync(state)
        return created
    finally:
        os.close(state)


def _identity(info):
    return info.st_dev, info.st_ino


def _restore(pins, directory, aside):
    try:
        os.link(aside, HOLD, src_dir_fd=pins, dst_dir_fd=directory, follow_symlinks=False)
    except FileExistsError:
        raise WitnessError('hold name retaken; foreign entry kept aside as ' + aside) from None
    os.fsync(directory)
    os.unlink(aside, dir_fd=pins)
    os.fsync(pins)


def remove_hold(stores, target, pin_fd):
    if target not in TARGETS:
        raise ValueError('invalid hold target')
    pins, directory = stores.pins.directory_fd, stores.target(target)
    try:
        live = open_file(HOLD, directory, 'hold')
    except Unreadable:
        return False
    if live is None:
        return True
    try:
        info = os.fstat(live)
        if not stat.S_ISREG(info.st_mode) or _identity(info) != _identity(os.fstat(pin_fd)):
            return False
        aside = '.%s.%s' % (target, secrets.token_hex(32))
        try:
            os.stat(aside, dir_fd=pins, follow_symlinks=False)
        except FileNotFoundError:
            pass
        else:
            raise WitnessError('aside name already taken: ' + aside)
        try:
            os.rename(HOLD, aside, src_dir_fd=directory, dst_dir_fd=pins)
        except FileNotFoundError:
            return True
        moved = os.stat(aside, dir_fd=pins, follow_symlinks=False)
        if not stat.S_ISREG(moved.st_mode) or _identity(moved) != _identity(os.fstat(pin_fd)):
            _restore(pins, directory, aside)
            return False
    finally:
        os.close(live)
    os.unlink(aside, dir_fd=pins)
    os.fsync(directory)
    os.fsync(pins)
    return True


def sweep(stores):
    pins = stores.pins.directory_fd
    asides, skipped = [], []
    for name in sorted(os.listdir(pins)):
        match = _ASIDE.fullmatch(name)
        if match is None:
            continue
        info = os.stat(name, dir_fd=pins, follow_symlinks=False)
        if not stat.S_ISREG(info.st_mode):
            skipped.append(name)
            continue
        asides.append((name, match.group(1), info))
    if not asides:
        return tuple(skipped)
    owned = {_identity(os.stat(name, dir_fd=pins, follow_symlinks=False)) for name in stores.pins.ids()}
    for name, target, info in asides:
        directory = stores.target(target)
        try:
            live = os.stat(HOLD, dir_fd=directory, follow_symlinks=False)
        except FileNotFoundError:
            live = None
        if _identity(info) in owned or (live is not None and _identity(live) == _identity(info)):
            os.unlink(name, dir_fd=pins)
            os.fsync(pins)
            continue
        try:
            _restore(pins, directory, name)
        except WitnessError:
            continue
    return tuple(skipped)
