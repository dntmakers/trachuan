import errno
import hashlib
import os
import stat

from .deploy_ingress_codec import digest


REASONS = ('unsafe', 'denied', 'io', 'oversize', 'corrupt')
_FIELDS = ('st_dev', 'st_ino', 'st_uid', 'st_mode', 'st_size', 'st_mtime_ns')
_UNSAFE = (errno.ELOOP, errno.ENOTDIR, errno.ENXIO, errno.EISDIR)
_DENIED = (errno.EACCES, errno.EPERM)


class Missing(ValueError):
    pass


class Unreadable(ValueError):
    def __init__(self, reason, message, info=None, data=None):
        if reason not in REASONS or (reason == 'corrupt') != isinstance(data, bytes):
            raise ValueError('invalid unreadable classification')
        super().__init__(message)
        self.reason, self.data = reason, data
        self.metadata = None if info is None else {
            'dev': str(info.st_dev), 'ino': str(info.st_ino), 'uid': info.st_uid, 'mode': info.st_mode}

    @property
    def fingerprint(self):
        if self.data is not None:
            return hashlib.sha256(self.data).hexdigest()
        return digest(self.metadata)


def owner_id(owner):
    if type(owner) is not int or not 0 <= owner <= 0xFFFFFFFF:
        raise ValueError('invalid owner')
    return owner


def lstat(name, directory_fd):
    try:
        return os.stat(name, dir_fd=directory_fd, follow_symlinks=False)
    except OSError:
        return None


def classify(error, name, directory_fd, label):
    info = lstat(name, directory_fd)
    if error.errno in _UNSAFE or (info is not None and stat.S_ISLNK(info.st_mode)):
        return Unreadable('unsafe', 'unsafe ' + label, info)
    if error.errno in _DENIED:
        return Unreadable('denied', label + ' permission denied', info)
    return Unreadable('io', label + ' unreadable', info)


def open_file(name, directory_fd, label):
    try:
        return os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory_fd)
    except FileNotFoundError:
        return None
    except OSError as error:
        raise classify(error, name, directory_fd, label) from None


def stable(before, after):
    if any(getattr(before, field) != getattr(after, field) for field in _FIELDS):
        return False
    return before.st_ctime_ns == after.st_ctime_ns or before.st_nlink != after.st_nlink


def _bounded(fd, limit):
    chunks, remaining = [], limit + 1
    while remaining:
        chunk = os.read(fd, min(remaining, 65536))
        if not chunk:
            break
        chunks.append(chunk)
        remaining -= len(chunk)
    return b''.join(chunks)


def read_stable(fd, limit, label, check):
    info = None
    try:
        for _ in range(2):
            info = os.fstat(fd)
            check(info)
            os.lseek(fd, 0, os.SEEK_SET)
            data = _bounded(fd, limit)
            after = os.fstat(fd)
            if stable(info, after) and len(data) == info.st_size:
                return info, data
            info = after
    except OSError:
        raise Unreadable('io', label + ' unreadable', info) from None
    raise Unreadable('unsafe', label + ' changed during read', info)


def _component(name):
    if not isinstance(name, str) or not name or name in ('.', '..') or '/' in name:
        raise ValueError('invalid directory component')
    return name


def _child(fd, name):
    try:
        return os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
    except FileNotFoundError:
        raise Missing('directory missing') from None
    except OSError as error:
        raise classify(error, name, fd, 'directory') from None


def open_directory(root_fd, components, owner=0, private=False, group=None):
    owner_id(owner)
    group = 0 if group is None and owner == 0 else group
    fd = os.dup(root_fd)
    try:
        for index in range(len(components) + 1):
            info = os.fstat(fd)
            if (not stat.S_ISDIR(info.st_mode) or info.st_uid != owner or info.st_mode & 0o022
                    or (group is not None and info.st_gid != group)
                    or (private and index == len(components) and stat.S_IMODE(info.st_mode) != 0o700)):
                raise Unreadable('unsafe', 'unsafe directory', info)
            if index == len(components):
                return fd
            child = _child(fd, _component(components[index]))
            os.close(fd)
            fd = child
    except BaseException:
        os.close(fd)
        raise


def open_private(root_fd, components, owner, group=None):
    fd = os.dup(root_fd)
    try:
        for name in components:
            child = open_directory(fd, (name,), owner, True, group)
            os.close(fd)
            fd = child
        return fd
    except BaseException:
        os.close(fd)
        raise
