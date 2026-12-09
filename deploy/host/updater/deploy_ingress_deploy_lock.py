from contextlib import contextmanager
import fcntl
import os
import re
import stat

from .deploy_ingress_files import open_directory, owner_id


ENV = 'TRACHUAN_DEPLOY_LOCK_FD'
NAME = 'trachuan-deploy.lock'


class DeployLockError(ValueError):
    pass


class Busy(DeployLockError):
    pass


def _safe(info, owner):
    return stat.S_ISREG(info.st_mode) and info.st_uid == owner and stat.S_IMODE(info.st_mode) == 0o600


def _flock(fd):
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        raise Busy('deploy lock busy') from None


def _inherited(directory, value, owner):
    if not re.fullmatch(r'[1-9][0-9]*', value) or int(value) <= 2:
        raise DeployLockError('invalid inherited deploy lock descriptor')
    fd = int(value)
    try:
        inherited = os.fstat(fd)
        named = os.stat(NAME, dir_fd=directory, follow_symlinks=False)
    except (OSError, OverflowError):
        raise DeployLockError('inherited deploy lock unavailable') from None
    if not _safe(inherited, owner) or not _safe(named, owner) or \
            (inherited.st_dev, inherited.st_ino) != (named.st_dev, named.st_ino):
        raise DeployLockError('inherited descriptor is not the deploy lock')
    _flock(fd)
    return fd


def _opened(directory, owner):
    try:
        fd = os.open(NAME, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600, dir_fd=directory)
    except OSError:
        raise DeployLockError('deploy lock unavailable') from None
    try:
        if not _safe(os.fstat(fd), owner):
            raise DeployLockError('unsafe deploy lock')
        _flock(fd)
        return fd
    except BaseException:
        os.close(fd)
        raise


@contextmanager
def held(root_fd, owner=0, *, environ):
    owner_id(owner)
    directory = open_directory(root_fd, ('run',), owner)
    try:
        value = environ.get(ENV)
        if value is not None:
            yield _inherited(directory, value, owner)
            return
        fd = _opened(directory, owner)
        try:
            yield fd
        finally:
            os.close(fd)
    finally:
        os.close(directory)


@contextmanager
def deploy_lock(paths):
    root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        with held(root_fd, paths.trusted_owner, environ={}) as fd:
            yield fd
    finally:
        os.close(root_fd)
