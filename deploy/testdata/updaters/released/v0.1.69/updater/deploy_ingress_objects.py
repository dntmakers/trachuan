from contextlib import contextmanager
import hashlib
import os
import re
import secrets
import stat

from .deploy_ingress_files import Missing, Unreadable, open_directory, open_file, open_private, owner_id, read_stable
from .deploy_ingress_lock import NotHeld, Site


__all__ = ('Missing', 'Unreadable', 'open_directory', 'ObjectStore', 'PinStore', 'ProtectedStores')
_LIMIT = 16 * 1024 * 1024
_PIN_LIMIT = 16384
_HASH = re.compile(r'[0-9a-f]{64}\Z')
_U64 = re.compile(r'(0|[1-9][0-9]{0,19})\Z')
_TEMPORARY = re.compile(r'\.[0-9a-f]{64}\Z')
_EMPTY = hashlib.sha256(b'').hexdigest()
_OBJECTS = ('var', 'lib', 'trachuan-deploy', 'ingress-objects')
_STATE = ('srv', 'trachuan', 'state')


def _unlink(name, directory_fd):
    try:
        os.unlink(name, dir_fd=directory_fd)
    except FileNotFoundError:
        pass


def _nonce(value):
    if not isinstance(value, str) or not _HASH.fullmatch(value):
        raise ValueError('invalid quarantine nonce')
    return value


class _Store:
    KIND = None

    def __init__(self, directory_fd, owner=0, site=None):
        owner_id(owner)
        if site is not None and (type(site) is not Site or site.owner != owner):
            raise ValueError('invalid holds lock site')
        info = os.fstat(directory_fd)
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != owner or stat.S_IMODE(info.st_mode) != 0o700:
            raise ValueError('unsafe ' + self.KIND + ' directory')
        self._fd, self.owner, self._site = directory_fd, owner, site

    def require_lock(self, lock):
        if self._site is None:
            raise NotHeld(self.KIND + ' store is not bound to the holds lock')
        self._site.require(lock)

    @property
    def directory_fd(self):
        if self._fd is None:
            raise ValueError(self.KIND + ' store closed')
        return self._fd

    def invalidate(self):
        self._fd = None

    @contextmanager
    def quarantine(self, nonce):
        fd = open_private(self.directory_fd, ('quarantine', _nonce(nonce), self.KIND), self.owner)
        try:
            store = type(self)(fd, self.owner, self._site)
            try:
                yield store
            finally:
                store.invalidate()
        finally:
            os.close(fd)


class ObjectStore(_Store):
    KIND = 'objects'

    def read(self, ref, raw=False):
        if type(raw) is not bool:
            raise ValueError('invalid raw selector')
        return self._read(ref, raw)

    def read_raw(self, ref):
        return self._read(ref, True)

    def read_named(self, sha256, limit):
        if not isinstance(sha256, str) or not _HASH.fullmatch(sha256):
            raise ValueError('invalid object name')
        if type(limit) is not int or not 1 <= limit <= _LIMIT:
            raise ValueError('invalid object limit')
        return self._load(sha256, None, limit)

    def _read(self, ref, raw):
        if (not isinstance(ref, dict) or set(ref) != {'sha256', 'bytes'}
                or not isinstance(ref['sha256'], str) or not _HASH.fullmatch(ref['sha256'])
                or type(ref['bytes']) is not int or not (0 if raw else 1) <= ref['bytes'] <= _LIMIT
                or (ref['bytes'] == 0 and ref['sha256'] != _EMPTY)):
            raise ValueError('invalid object reference')
        return self._load(ref['sha256'], ref['bytes'], _LIMIT)

    def _load(self, name, size, limit):
        fd = open_file(name, self.directory_fd, 'object')
        if fd is None:
            raise Missing('referenced object missing')

        def check(info):
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o600:
                raise Unreadable('unsafe', 'unsafe object', info)
            if info.st_size > limit:
                raise Unreadable('oversize', 'oversize object', info)

        try:
            info, data = read_stable(fd, limit, 'object', check)
        finally:
            os.close(fd)
        if size is None and not data:
            raise Unreadable('corrupt', 'empty named object', info, data)
        if (size is not None and len(data) != size) or hashlib.sha256(data).hexdigest() != name:
            raise Unreadable('corrupt', 'corrupt object', info, data)
        return data

    def put(self, data, lock):
        return self._put(data, False, lock)

    def put_raw(self, data, lock):
        return self._put(data, True, lock)

    def _put(self, data, raw, lock):
        if not isinstance(data, bytes) or not (0 if raw else 1) <= len(data) <= _LIMIT:
            raise ValueError('invalid object bytes')
        self.require_lock(lock)
        directory = self.directory_fd
        ref = {'sha256': hashlib.sha256(data).hexdigest(), 'bytes': len(data)}
        name = '.' + secrets.token_hex(32)
        fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=directory)
        try:
            try:
                os.fchmod(fd, 0o600)
                view = memoryview(data)
                while view:
                    count = os.write(fd, view)
                    if count <= 0:
                        raise OSError('short object write')
                    view = view[count:]
                os.fsync(fd)
            finally:
                os.close(fd)
            try:
                os.link(name, ref['sha256'], src_dir_fd=directory, dst_dir_fd=directory, follow_symlinks=False)
            except FileExistsError:
                self._read(ref, raw)
            os.fsync(directory)
            return ref
        finally:
            _unlink(name, directory)
            os.fsync(directory)

    def remove_temporaries(self, lock):
        self.require_lock(lock)
        directory = self.directory_fd
        removed = 0
        for name in sorted(os.listdir(directory)):
            if not _TEMPORARY.fullmatch(name):
                continue
            try:
                info = os.stat(name, dir_fd=directory, follow_symlinks=False)
            except FileNotFoundError:
                continue
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner:
                raise ValueError('unsafe temporary object')
            _unlink(name, directory)
            removed += 1
        if removed:
            os.fsync(directory)
        return removed


class PinStore(_Store):
    KIND = 'pins'

    def _read(self, fd):
        def check(info):
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o644:
                raise Unreadable('unsafe', 'unsafe pin', info)
            if info.st_size > _PIN_LIMIT:
                raise Unreadable('oversize', 'oversize pin', info)
            if info.st_size < 1:
                raise Unreadable('unsafe', 'empty pin', info)

        info, data = read_stable(fd, _PIN_LIMIT, 'pin', check)
        return info, hashlib.sha256(data).hexdigest()

    def _expected(self, identifier, info, digest):
        return {'id': identifier, 'dev': str(info.st_dev), 'ino': str(info.st_ino), 'uid': self.owner,
                'mode': 0o644, 'bytes': info.st_size, 'sha256': digest}

    def _validate(self, pin):
        if (not isinstance(pin, dict) or set(pin) != {'id', 'dev', 'ino', 'uid', 'mode', 'bytes', 'sha256'}
                or any(not isinstance(pin[key], str) or not _HASH.fullmatch(pin[key]) for key in ('id', 'sha256'))
                or any(not isinstance(pin[key], str) or not _U64.fullmatch(pin[key])
                       or int(pin[key]) >= 1 << 64 for key in ('dev', 'ino'))
                or pin['ino'] == '0' or any(type(pin[key]) is not int for key in ('uid', 'mode', 'bytes'))
                or not 1 <= pin['bytes'] <= _PIN_LIMIT):
            raise ValueError('invalid pin')

    def open_pin(self, pin):
        self._validate(pin)
        fd = open_file(pin['id'], self.directory_fd, 'pin')
        if fd is None:
            raise Missing('referenced pin missing')
        try:
            info, digest = self._read(fd)
            if pin != self._expected(pin['id'], info, digest):
                raise ValueError('pin mismatch')
            return fd, info
        except BaseException:
            os.close(fd)
            raise

    def verify(self, pin):
        fd, info = self.open_pin(pin)
        os.close(fd)
        return info

    def create(self, source_dir_fd, name, lock):
        if name != 'deploy-hold':
            raise ValueError('invalid hold target')
        self.require_lock(lock)
        directory = self.directory_fd
        fd = open_file(name, source_dir_fd, 'hold')
        if fd is None:
            raise Missing('hold missing')
        try:
            info, digest = self._read(fd)
            pin = self._expected(secrets.token_hex(32), info, digest)
            os.link(name, pin['id'], src_dir_fd=source_dir_fd, dst_dir_fd=directory, follow_symlinks=False)
            try:
                self.verify(pin)
                current = os.fstat(fd)
                named = os.stat(name, dir_fd=source_dir_fd, follow_symlinks=False)
                if (current.st_nlink < 2 or (current.st_dev, current.st_ino) != (info.st_dev, info.st_ino)
                        or (named.st_dev, named.st_ino) != (info.st_dev, info.st_ino)):
                    raise ValueError('hold identity changed')
                os.fsync(fd)
                os.fsync(directory)
                return pin
            except BaseException:
                _unlink(pin['id'], directory)
                os.fsync(directory)
                raise
        finally:
            os.close(fd)

    def ids(self):
        return sorted(name for name in os.listdir(self.directory_fd) if _HASH.fullmatch(name))

    def remove(self, identifier, lock):
        if not isinstance(identifier, str) or not _HASH.fullmatch(identifier):
            raise ValueError('invalid pin id')
        self.require_lock(lock)
        directory = self.directory_fd
        info = os.stat(identifier, dir_fd=directory, follow_symlinks=False)
        if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner:
            raise ValueError('unsafe pin')
        os.unlink(identifier, dir_fd=directory)
        os.fsync(directory)


class ProtectedStores:
    def __init__(self, root_fd, owner=0):
        self._fds, self._sources, self.objects, self.pins, self.site = [], None, None, None, None
        try:
            self.site = Site(root_fd, owner)
            self._fds.append(open_directory(root_fd, _OBJECTS, owner, True))
            self._fds.append(open_directory(root_fd, _STATE, owner))
            state_fd = self._fds[-1]
            self._fds.append(open_directory(state_fd, ('.deploy-hold-ownership',), owner, True))
            self._fds.append(open_directory(state_fd, ('holds',), owner))
            objects_fd, _, pins_fd, markers_fd = self._fds
            if not os.fstat(pins_fd).st_dev == os.fstat(state_fd).st_dev == os.fstat(markers_fd).st_dev:
                raise ValueError('pin directory on another filesystem')
            self.objects = ObjectStore(objects_fd, owner, self.site)
            self.pins = PinStore(pins_fd, owner, self.site)
            self._sources = {'marker': markers_fd, 'canonical': state_fd}
        except BaseException:
            self.close()
            raise

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    def close(self):
        for store in (self.objects, self.pins):
            if store is not None:
                store.invalidate()
        self._sources = None
        while self._fds:
            os.close(self._fds.pop())
        if self.site is not None:
            self.site.close()

    def target(self, target):
        if self._sources is None:
            raise ValueError('protected stores closed')
        if target not in ('marker', 'canonical'):
            raise ValueError('invalid hold target')
        return self._sources[target]

    def pin_hold(self, target, lock):
        return self.pins.create(self.target(target), 'deploy-hold', lock)

    def verify_hold(self, target, pin):
        source = self.target(target)
        info = self.pins.verify(pin)
        fd = open_file('deploy-hold', source, 'hold')
        if fd is None:
            raise ValueError('hold name missing')
        try:
            named = os.fstat(fd)
            if (named.st_dev, named.st_ino) != (info.st_dev, info.st_ino) or named.st_nlink < 2:
                raise ValueError('hold identity mismatch')
        finally:
            os.close(fd)
