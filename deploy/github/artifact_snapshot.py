import errno
import hashlib
import os
from pathlib import Path
import stat
import tempfile
from types import SimpleNamespace


class SnapshotFile:
    def __init__(self, path, limit, spool_directory, digest_only=False):
        self.path, self.name, self.limit, self.digest_only = Path(path), Path(path).name, limit, digest_only
        self.spool_directory = Path(spool_directory)
        self.loaded = False
        self.present = False
        self.storage = None
        self.digest = None
        self.size = None

    def capture(self):
        if self.loaded:
            return
        self.loaded = True
        flags = os.O_RDONLY | getattr(os, 'O_NOFOLLOW', 0) | getattr(os, 'O_NONBLOCK', 0)
        try:
            fd = os.open(self.path, flags)
        except FileNotFoundError:
            return
        except OSError as error:
            if error.errno in (errno.ELOOP, errno.EISDIR, errno.ENXIO):
                raise ValueError('artifact must be a regular file') from error
            raise
        try:
            before = os.fstat(fd)
            if not stat.S_ISREG(before.st_mode) or before.st_size > self.limit:
                raise ValueError('invalid artifact size or type')
            self.storage = None if self.digest_only else tempfile.TemporaryFile(mode='w+b', dir=self.spool_directory)
            digest = hashlib.sha256()
            size = 0
            while True:
                block = os.read(fd, min(65536, self.limit + 1 - size))
                if not block:
                    break
                size += len(block)
                if size > self.limit:
                    raise ValueError('artifact exceeds its size limit')
                digest.update(block)
                if self.storage is not None:
                    self.storage.write(block)
            after = os.fstat(fd)
            fields = ('st_size', 'st_mtime_ns', 'st_ctime_ns')
            if size != before.st_size or any(getattr(before, key) != getattr(after, key) for key in fields):
                raise ValueError('artifact changed while being captured')
            if self.storage is not None:
                self.storage.flush()
            self.size, self.digest, self.present = size, digest.hexdigest(), True
        except BaseException:
            self.close()
            raise
        finally:
            os.close(fd)

    def exists(self):
        self.capture()
        return self.present

    def is_file(self):
        return self.exists()

    def stat(self):
        if not self.exists():
            raise FileNotFoundError(self.path)
        return SimpleNamespace(st_size=self.size)

    def open(self, mode, buffering=-1):
        if mode != 'rb' or not self.exists() or self.storage is None:
            raise ValueError('artifact snapshot is not readable')
        os.lseek(self.storage.fileno(), 0, os.SEEK_SET)
        return os.fdopen(os.dup(self.storage.fileno()), mode, buffering=buffering)

    def read_bytes(self):
        with self.open('rb') as source:
            return source.read()

    def close(self):
        if self.storage is not None:
            self.storage.close()
            self.storage = None


class SnapshotDirectory:
    def __init__(self, directory, limits, digest_only=()):
        self.directory = Path(directory)
        self.limits = limits
        self.digest_only = set(digest_only)
        self.files = {}

    def __truediv__(self, name):
        if name not in self.limits:
            raise ValueError('unknown artifact: ' + name)
        if name not in self.files:
            self.files[name] = SnapshotFile(self.directory / name, self.limits[name], self.directory, name in self.digest_only)
        return self.files[name]

    def __enter__(self):
        return self

    def __exit__(self, *args):
        for value in self.files.values():
            value.close()
