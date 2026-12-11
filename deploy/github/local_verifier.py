import hashlib
import json_parse
import os
from pathlib import Path
import stat
import subprocess
import tempfile


def executable_bytes(path):
    if not path.is_absolute() or '..' in path.parts:
        raise ValueError('CORPUS_BIN must be an absolute executable path')
    directory = None
    try:
        directory = os.open('/', os.O_RDONLY | os.O_DIRECTORY)
        for name in path.parts[1:-1]:
            try:
                os.stat('.git', dir_fd=directory, follow_symlinks=False)
            except FileNotFoundError:
                pass
            else:
                raise ValueError('CORPUS_BIN must be outside a checkout')
            child = os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=directory)
            os.close(directory)
            directory = child
        try:
            os.stat('.git', dir_fd=directory, follow_symlinks=False)
        except FileNotFoundError:
            pass
        else:
            raise ValueError('CORPUS_BIN must be outside a checkout')
        fd = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
        with os.fdopen(fd, 'rb') as source:
            before = os.fstat(source.fileno())
            if not stat.S_ISREG(before.st_mode):
                raise ValueError('CORPUS_BIN must be an executable regular file')
            if os.geteuid() == 0:
                allowed = before.st_mode & 0o111
            elif os.geteuid() == before.st_uid:
                allowed = before.st_mode & 0o100
            elif before.st_gid in {os.getegid(), *os.getgroups()}:
                allowed = before.st_mode & 0o010
            else:
                allowed = before.st_mode & 0o001
            if not allowed:
                raise ValueError('CORPUS_BIN must be an executable regular file')
            data = source.read()
            after = os.fstat(source.fileno())
            identity = (before.st_dev, before.st_ino, before.st_mode, before.st_uid, before.st_gid,
                        before.st_size, before.st_mtime_ns, before.st_ctime_ns)
            if identity != (after.st_dev, after.st_ino, after.st_mode, after.st_uid, after.st_gid,
                            after.st_size, after.st_mtime_ns, after.st_ctime_ns):
                raise ValueError('CORPUS_BIN changed while reading')
            return identity, hashlib.sha256(data).digest(), data
    except OSError as error:
        raise ValueError('unsafe or unavailable CORPUS_BIN') from error
    finally:
        if directory is not None:
            os.close(directory)


def local_verifier(binary, kind):
    if kind not in ('law', 'frameworks'):
        raise ValueError('invalid local verifier kind')
    path = Path(binary)
    identity, digest, _ = executable_bytes(path)

    def verify(manifest, bundle, repository, workflow, ref, commit):
        current_identity, current_digest, executable = executable_bytes(path)
        if current_identity != identity or current_digest != digest:
            raise ValueError('CORPUS_BIN changed after selection')
        data = manifest.read_bytes()
        obj = json_parse.loads(data)
        with tempfile.TemporaryDirectory() as temporary, tempfile.TemporaryFile() as output:
            snapshot = Path(temporary) / 'corpus'
            snapshot.write_bytes(executable)
            snapshot.chmod(0o700)
            release_kind = obj['country'] if kind == 'law' else 'frameworks'
            result = subprocess.run([str(snapshot), 'release-input', 'verify', release_kind, obj['rel'],
                                     '--manifest', str(manifest), '--bundle', str(bundle)],
                                    stdout=output, stderr=subprocess.DEVNULL, check=False)
            if result.returncode != 0:
                raise ValueError('local corpus verification failed')
            output.seek(0)
            verified = output.read(len(data) + 1)
        if verified != data or hashlib.sha256(verified).digest() != hashlib.sha256(data).digest():
            raise ValueError('local corpus verifier returned different manifest bytes')

    return verify
