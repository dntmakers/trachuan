import os
import re
import secrets
import stat

from .deploy_ingress_files import Unreadable, open_file, read_stable


class Unsafe(ValueError):
    pass


class Corrupt(Unreadable):
    def __init__(self, data, info=None, label='ledger'):
        super().__init__('corrupt', 'empty ' + label, info, data)
        self.sha256 = self.fingerprint


class PrivateFile:
    def __init__(self, directory_fd, name, limit, owner, label):
        info = os.fstat(directory_fd)
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != owner or info.st_mode & 0o022:
            raise Unsafe('unsafe ' + label + ' directory')
        self.directory_fd, self.name, self.limit, self.owner, self.label = directory_fd, name, limit, owner, label
        self._temporary = re.compile(r'\.' + re.escape(name) + r'\.[0-9a-f]{64}\Z')

    def _check(self, info):
        if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o600:
            raise Unreadable('unsafe', 'unsafe ' + self.label, info)
        if info.st_size > self.limit:
            raise Unreadable('oversize', 'oversize ' + self.label, info)

    def current(self):
        fd = open_file(self.name, self.directory_fd, self.label)
        if fd is None:
            return None
        try:
            info, data = read_stable(fd, self.limit, self.label, self._check)
        finally:
            os.close(fd)
        if data == b'':
            raise Corrupt(data, info, self.label)
        return data

    def _remove_temporaries(self):
        removed = False
        for name in sorted(os.listdir(self.directory_fd)):
            if not self._temporary.fullmatch(name):
                continue
            info = os.stat(name, dir_fd=self.directory_fd, follow_symlinks=False)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner:
                raise Unsafe('unsafe ' + self.label + ' temporary')
            os.unlink(name, dir_fd=self.directory_fd)
            removed = True
        if removed:
            os.fsync(self.directory_fd)

    def _staged(self, data, install):
        if not isinstance(data, bytes) or not 1 <= len(data) <= self.limit:
            raise ValueError('invalid ' + self.label + ' bytes')
        self._remove_temporaries()
        name = '.' + self.name + '.' + secrets.token_hex(32)
        fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=self.directory_fd)
        try:
            try:
                os.fchmod(fd, 0o600)
                view = memoryview(data)
                while view:
                    count = os.write(fd, view)
                    if count <= 0:
                        raise OSError('short ' + self.label + ' write')
                    view = view[count:]
                os.fsync(fd)
            finally:
                os.close(fd)
            install(name)
            os.fsync(self.directory_fd)
        finally:
            try:
                os.unlink(name, dir_fd=self.directory_fd)
            except FileNotFoundError:
                pass

    def write(self, data):
        self._staged(data, lambda name: os.rename(name, self.name, src_dir_fd=self.directory_fd, dst_dir_fd=self.directory_fd))

    def create(self, data):
        self._staged(data, lambda name: os.link(name, self.name, src_dir_fd=self.directory_fd, dst_dir_fd=self.directory_fd,
                                                follow_symlinks=False))

    def remove(self):
        try:
            os.unlink(self.name, dir_fd=self.directory_fd)
        except FileNotFoundError:
            return False
        os.fsync(self.directory_fd)
        return True
