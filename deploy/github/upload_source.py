from contextlib import contextmanager
from functools import cached_property
import hashlib
import os
import stat

from manifest import positive


PART_SIZE = 64 * 1024**2


def changed(key):
    return ValueError('local file changed after validation: ' + key.rsplit('/', 1)[-1])


class HeldDirectory:
    def __init__(self, directory, stack):
        self.directory = directory
        self.stack = stack
        self.files = {}

    def __truediv__(self, name):
        if name not in self.files:
            self.files[name] = self.stack.enter_context(held_file(self.directory / name, missing_ok=True))
        return self.files[name]


class HeldFile:
    def __init__(self, fd, name, part_size):
        positive(part_size, 'upload part size')
        self.fd = fd
        self.name = name
        self.part_size = part_size
        if fd is not None:
            info = os.fstat(fd)
            if not stat.S_ISREG(info.st_mode):
                raise ValueError('invalid upload file')
            self.identity = (info.st_size, info.st_mtime_ns, info.st_ctime_ns)

    def exists(self):
        return self.fd is not None

    def is_file(self):
        return self.exists()

    def read_bytes(self):
        with self.open('rb') as stream:
            data = stream.read(self.identity[0] + 1)
        if len(data) != self.stat().st_size:
            raise changed(self.name)
        return data

    def stat(self):
        if self.fd is None:
            raise FileNotFoundError(self.name)
        info = os.fstat(self.fd)
        if (info.st_size, info.st_mtime_ns, info.st_ctime_ns) != self.identity:
            raise changed(self.name)
        return info

    def open(self, mode, buffering=-1):
        if mode != 'rb':
            raise ValueError('upload file requires read-only access')
        self.stat()
        os.lseek(self.fd, 0, os.SEEK_SET)
        return os.fdopen(os.dup(self.fd), mode, buffering=buffering)

    @cached_property
    def preflight(self):
        parts = []
        whole = hashlib.sha256()
        remaining = self.stat().st_size
        with self.open('rb', buffering=0) as stream:
            while remaining:
                size = min(remaining, self.part_size)
                chunk = stream.read(size)
                if len(chunk) != size:
                    raise changed(self.name)
                whole.update(chunk)
                parts.append((hashlib.sha256(chunk).digest(), size))
                remaining -= size
        self.stat()
        return whole.hexdigest(), tuple(parts)


def verify_digest(source, expected):
    with source.open('rb', buffering=0) as stream:
        actual = hashlib.file_digest(stream, 'sha256').hexdigest()
    source.stat()
    if actual != expected:
        raise changed(source.name)


def checked_parts(stream, key, digest, parts):
    whole = hashlib.sha256()
    for number, (expected, size) in enumerate(parts, 1):
        chunk = stream.read(size + 1 if number == len(parts) else size)
        if len(chunk) != size or hashlib.sha256(chunk).digest() != expected:
            raise changed(key)
        whole.update(chunk)
        yield chunk
    if stream.read(1) or whole.hexdigest() != digest:
        raise changed(key)


@contextmanager
def held_file(path, part_size=PART_SIZE, *, missing_ok=False):
    if isinstance(path, HeldFile):
        if part_size != path.part_size:
            raise ValueError('upload part size differs from preflight')
        yield path
        return
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        if not missing_ok:
            raise
        fd = None
    try:
        yield HeldFile(fd, path.name, part_size)
    finally:
        if fd is not None:
            os.close(fd)
