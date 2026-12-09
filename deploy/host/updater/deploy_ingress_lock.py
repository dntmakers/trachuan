import fcntl
import math
import os
import stat
import time
import weakref

from .deploy_ingress_files import classify, open_directory, owner_id


DIRECTORY = ('run',)
NAME = 'trachuan-holds.lock'
_TOKEN = object()
_LIVE = weakref.WeakValueDictionary()


class LockError(ValueError):
    pass


class Busy(LockError):
    pass


class NotHeld(LockError):
    pass


def _safe(info, owner):
    return (stat.S_ISREG(info.st_mode) and info.st_uid == owner and stat.S_IMODE(info.st_mode) == 0o600
            and info.st_nlink == 1)


class HoldsLock:
    def __init__(self, token, directory_fd, fd, owner):
        if token is not _TOKEN:
            raise TypeError('holds lock capability comes only from acquire')
        info = os.fstat(fd)
        self._directory, self._fd, self.owner = directory_fd, fd, owner
        self.dev, self.ino = info.st_dev, info.st_ino
        _LIVE[fd] = self

    def __copy__(self):
        raise TypeError('holds lock capability cannot be copied')

    def __deepcopy__(self, memo):
        raise TypeError('holds lock capability cannot be copied')

    def __reduce__(self):
        raise TypeError('holds lock capability cannot be pickled')

    def __reduce_ex__(self, protocol):
        raise TypeError('holds lock capability cannot be pickled')

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.release()

    def verify(self, owner):
        if self._fd is None:
            raise NotHeld('holds lock released')
        if _LIVE.get(self._fd) is not self:
            raise NotHeld('holds lock capability is not live')
        if type(owner) is not int or owner != self.owner:
            raise NotHeld('holds lock owner mismatch')
        try:
            info = os.fstat(self._fd)
        except OSError:
            raise NotHeld('holds lock unavailable') from None
        if not _safe(info, owner) or (info.st_dev, info.st_ino) != (self.dev, self.ino):
            raise NotHeld('holds lock identity changed')
        self._probe(owner)

    def _probe(self, owner):
        try:
            probe = os.open(NAME, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=self._directory)
        except OSError:
            raise NotHeld('holds lock unavailable') from None
        try:
            info = os.fstat(probe)
            if not _safe(info, owner) or (info.st_dev, info.st_ino) != (self.dev, self.ino):
                raise NotHeld('holds lock identity changed')
            try:
                fcntl.flock(probe, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                return
            fcntl.flock(probe, fcntl.LOCK_UN)
            raise NotHeld('holds lock is not held')
        except OSError:
            raise NotHeld('holds lock unavailable') from None
        finally:
            os.close(probe)

    def release(self):
        fd, directory = self._fd, self._directory
        self._fd = self._directory = None
        if fd is not None and _LIVE.get(fd) is self:
            del _LIVE[fd]
        try:
            if fd is not None:
                os.close(fd)
        finally:
            if directory is not None:
                os.close(directory)


def require(lock, owner):
    if type(lock) is not HoldsLock:
        raise NotHeld('holds lock capability required')
    lock.verify(owner)


class Site:
    def __init__(self, root_fd, owner=0):
        self.owner = owner_id(owner)
        self._fd = open_directory(root_fd, DIRECTORY, owner)

    def require(self, lock):
        if self._fd is None:
            raise NotHeld('holds lock site closed')
        if type(lock) is not HoldsLock or lock._directory is None:
            raise NotHeld('holds lock capability required')
        try:
            mine, theirs = os.fstat(self._fd), os.fstat(lock._directory)
        except OSError:
            raise NotHeld('holds lock unavailable') from None
        if (mine.st_dev, mine.st_ino) != (theirs.st_dev, theirs.st_ino):
            raise NotHeld('capability for another holds lock')
        require(lock, self.owner)

    def close(self):
        fd, self._fd = self._fd, None
        if fd is not None:
            os.close(fd)


def _open(directory):
    flags = os.O_RDWR | os.O_NOFOLLOW | os.O_NONBLOCK
    for _ in range(2):
        try:
            return os.open(NAME, flags, dir_fd=directory)
        except FileNotFoundError:
            pass
        except OSError as error:
            raise classify(error, NAME, directory, 'holds lock') from None
        try:
            return os.open(NAME, flags | os.O_CREAT | os.O_EXCL, 0o600, dir_fd=directory)
        except FileExistsError:
            continue
        except OSError as error:
            raise classify(error, NAME, directory, 'holds lock') from None
    raise LockError('holds lock changed during open')


def _deadline(timeout):
    if type(timeout) not in (int, float) or not math.isfinite(timeout) or timeout < 0:
        raise ValueError('invalid lock timeout')
    return time.monotonic() + timeout


def _wait(fd, deadline):
    while True:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return
        except BlockingIOError:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise Busy('holds lock busy') from None
            time.sleep(min(remaining, 0.01))


def acquire(root_fd, owner=0, *, timeout):
    owner_id(owner)
    deadline = _deadline(timeout)
    directory = open_directory(root_fd, DIRECTORY, owner)
    fd = lock = None
    try:
        fd = _open(directory)
        if not _safe(os.fstat(fd), owner):
            raise LockError('unsafe holds lock')
        _wait(fd, deadline)
        lock = HoldsLock(_TOKEN, directory, fd, owner)
        lock.verify(owner)
        return lock
    except BaseException:
        if lock is not None:
            lock.release()
        else:
            if fd is not None:
                os.close(fd)
            os.close(directory)
        raise
