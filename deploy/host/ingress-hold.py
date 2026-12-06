#!/usr/bin/env python3
import argparse
from contextlib import contextmanager
import fcntl
import os
from pathlib import Path
import stat
import tempfile


CANONICAL = {'operator': 'admin-hold', 'restore': 'restore-hold', 'deploy': 'deploy-hold'}
PRIVATE = {'portal-secret', 'connector-secret'}
MARKERS = {name + '-hold' for name in (*CANONICAL, *PRIVATE)}


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def atomic(path, content):
    fd, temporary = tempfile.mkstemp(prefix='.hold-', dir=path.parent.parent)
    try:
        with os.fdopen(fd, 'wb') as output:
            os.fchmod(output.fileno(), 0o644)
            output.write(content)
            output.flush()
            os.fsync(output.fileno())
        os.replace(temporary, path)
        sync_dir(path.parent)
        if path.parent != Path(temporary).parent:
            sync_dir(Path(temporary).parent)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def remove(path):
    try:
        path.unlink()
    except FileNotFoundError:
        return
    sync_dir(path.parent)


class Holds:
    def __init__(self, state=Path('/srv/trachuan/state'), lock=Path('/run/trachuan-holds.lock'), owner=0):
        self.state = Path(state)
        self.markers = self.state / 'holds'
        self.lock = Path(lock)
        self.owner = owner

    def directory(self):
        info = self.markers.lstat()
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o755:
            raise ValueError('invalid hold directory')

    def read(self, path, marker=False):
        try:
            fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
        except FileNotFoundError:
            return None
        try:
            info = os.fstat(fd)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o644:
                raise ValueError('invalid hold file')
            if not marker:
                return b'present'
            data = os.read(fd, 10)
            if data not in (b'held\n', b'clearing\n'):
                raise ValueError('invalid marker')
            return data
        finally:
            os.close(fd)

    @contextmanager
    def locked(self):
        fd = os.open(self.lock, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        try:
            info = os.fstat(fd)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o600:
                raise ValueError('invalid hold lock')
            fcntl.flock(fd, fcntl.LOCK_EX)
            self.directory()
            yield
        finally:
            os.close(fd)

    def paths(self, name):
        if name not in CANONICAL:
            raise ValueError('invalid hold')
        return self.markers / (name + '-hold'), self.state / CANONICAL[name]

    def set_hold(self, name):
        marker, canonical = self.paths(name)
        with self.locked():
            self.read(marker, True)
            self.read(canonical)
            atomic(marker, b'held\n')
            atomic(canonical, b'held\n')

    def clear_hold(self, name):
        marker, canonical = self.paths(name)
        with self.locked():
            self.read(marker, True)
            self.read(canonical)
            atomic(marker, b'clearing\n')
            remove(canonical)
            remove(marker)

    def set_private(self, name, record_pending):
        if name not in PRIVATE:
            raise ValueError('invalid private hold')
        marker = self.markers / (name + '-hold')
        with self.locked():
            self.read(marker, True)
            atomic(marker, b'held\n')
            record_pending()

    def clear_private(self, name, remove_pending):
        if name not in PRIVATE:
            raise ValueError('invalid private hold')
        marker = self.markers / (name + '-hold')
        with self.locked():
            self.read(marker, True)
            atomic(marker, b'clearing\n')
            remove_pending()
            remove(marker)

    def reconcile(self):
        with self.locked():
            if self.check() == 255:
                raise ValueError('invalid hold state')
            for name in CANONICAL:
                marker, canonical = self.paths(name)
                intent = self.read(marker, True)
                present = self.read(canonical)
                if intent == b'clearing\n':
                    remove(canonical)
                    remove(marker)
                elif intent == b'held\n':
                    if present is None:
                        atomic(canonical, b'held\n')
                elif present is not None:
                    atomic(marker, b'held\n')

    def check(self):
        try:
            self.directory()
            held = False
            with os.scandir(self.markers) as entries:
                for entry in entries:
                    if entry.name not in MARKERS or self.read(self.markers / entry.name, True) is None:
                        return 255
                    held = True
            return 75 if held else 0
        except (OSError, ValueError):
            return 255


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('action', choices=('set', 'clear', 'reconcile', 'check'))
    parser.add_argument('name', nargs='?', choices=tuple(CANONICAL))
    args = parser.parse_args()
    if (args.action in ('set', 'clear')) != (args.name is not None):
        parser.error('set and clear require one hold name')
    holds = Holds()
    if args.action == 'check':
        return holds.check()
    if os.geteuid() != 0:
        return 255
    try:
        if args.action == 'set':
            holds.set_hold(args.name)
        elif args.action == 'clear':
            holds.clear_hold(args.name)
        else:
            holds.reconcile()
        return 0
    except (OSError, ValueError):
        return 255


if __name__ == '__main__':
    raise SystemExit(main())
