from contextlib import contextmanager
import hashlib
import os
import stat

from .deploy_ingress_codec import Invalid, Record, decode
from .deploy_ingress_files import Unreadable, open_directory, open_file, owner_id, read_stable
from .deploy_ingress_lock import Site
from .deploy_ingress_writes import remove, replace


STATE = ('srv', 'trachuan', 'state')
PROJECTION = 'ingress-capability.json'
RUN = ('run',)
RUNTIME = 'trachuan-ingress'
ELECTION = 'election.json'
PERMIT = 'caddy-permit.json'
OWED = 'caddy-start-owed'
LIMIT = 4096
OWED_SIZE = 65
TRANSIENT = ('io', 'denied')


class RuntimeUnsafe(ValueError):
    pass


def _owed(election):
    return hashlib.sha256(election).hexdigest().encode() + b'\n'


class Projections:
    def __init__(self, root_fd, owner=0, group=0):
        self.owner, self.group = owner_id(owner), owner_id(group)
        self._site = None
        self._root = os.dup(root_fd)

    def close(self):
        root, self._root = self._root, None
        site, self._site = self._site, None
        if site is not None:
            site.close()
        if root is not None:
            os.close(root)

    def _require(self, lock):
        if self._site is None:
            self._site = Site(self._opened(), self.owner)
        self._site.require(lock)

    def _opened(self):
        if self._root is None:
            raise ValueError('projection store closed')
        return self._root

    def read(self):
        state = open_directory(self._opened(), STATE, self.owner, group=self.group)
        try:
            fd = open_file(PROJECTION, state, 'projection')
            if fd is None:
                return None

            def check(info):
                if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o644:
                    raise Unreadable('unsafe', 'unsafe projection', info)
                if info.st_size > LIMIT:
                    raise Unreadable('oversize', 'oversize projection', info)
            try:
                info, raw = read_stable(fd, LIMIT, 'projection', check)
            finally:
                os.close(fd)
        finally:
            os.close(state)
        try:
            return decode('CapabilitySelection', raw)
        except Invalid:
            raise Unreadable('corrupt', 'malformed projection', info, raw) from None

    def write(self, record, lock):
        if type(record) is not Record or record.kind != 'CapabilitySelection':
            raise ValueError('projection writes only CapabilitySelection records')
        self._require(lock)
        state = open_directory(self._opened(), STATE, self.owner, group=self.group)
        try:
            replace(state, PROJECTION, record.raw)
        finally:
            os.close(state)

    def _check_runtime(self, info, mode=0o755):
        if (not stat.S_ISDIR(info.st_mode) or info.st_uid != self.owner or info.st_gid != self.group
                or stat.S_IMODE(info.st_mode) != mode):
            raise RuntimeUnsafe('unsafe ingress runtime directory')

    def _unfinished(self, fd):
        try:
            self._check_runtime(os.fstat(fd), 0o700)
        except RuntimeUnsafe:
            return False
        return not os.listdir(fd)

    @contextmanager
    def _runtime(self, lock=None, create=False):
        if lock is not None:
            self._require(lock)
        run = open_directory(self._opened(), RUN, self.owner)
        try:
            if create:
                try:
                    os.mkdir(RUNTIME, 0o700, dir_fd=run)
                except FileExistsError:
                    pass
            try:
                fd = os.open(RUNTIME, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=run)
            except FileNotFoundError:
                if create:
                    raise RuntimeUnsafe('unsafe ingress runtime directory') from None
                yield None
                return
            except OSError:
                raise RuntimeUnsafe('unsafe ingress runtime directory') from None
            try:
                unfinished = self._unfinished(fd)
                if unfinished and lock is not None:
                    os.fchmod(fd, 0o755)
                    os.fsync(run)
                if lock is not None or not unfinished:
                    self._check_runtime(os.fstat(fd))
                yield fd
            finally:
                os.close(fd)
        finally:
            os.close(run)

    def runtime(self, lock=None, create=False):
        return self._runtime(lock, create)

    def require_safe_runtime(self):
        with self._runtime():
            pass

    def withdraw(self, lock):
        self._require(lock)
        with self._runtime(lock) as fd:
            if fd is not None:
                remove(fd, OWED)
                remove(fd, ELECTION)
                remove(fd, PERMIT)

    def discharge(self, lock, acted):
        self._require(lock)
        with self._runtime(lock) as fd:
            if fd is not None:
                current = self._owing(fd)
                if current is False or (current is not None and current == acted):
                    remove(fd, OWED)

    def elect(self, record, lock, owe=False):
        if type(record) is not Record or record.kind != 'BootElection':
            raise ValueError('election writes only BootElection records')
        self._require(lock)
        with self._runtime(lock, create=True) as fd:
            if self._elected(fd) != record.value()['projection']:
                remove(fd, PERMIT)
            if owe:
                replace(fd, OWED, _owed(record.raw), mode=0o600)
            replace(fd, ELECTION, record.raw)

    def owed_record(self):
        with self._runtime() as fd:
            return None if fd is None else self._owing(fd)

    def _owing(self, fd):
        try:
            owed = self._read_runtime(fd, OWED, 0o600, OWED_SIZE)
            if owed is None:
                return None
            election = self._read_runtime(fd, ELECTION, 0o644, LIMIT)
        except Unreadable as error:
            if error.reason in TRANSIENT:
                raise
            return False
        return owed if election is not None and owed == _owed(election) else False

    def _read_runtime(self, runtime_fd, name, mode, limit):
        fd = open_file(name, runtime_fd, name)
        if fd is None:
            return None

        def check(info):
            if (not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != mode
                    or info.st_size > limit):
                raise Unreadable('unsafe', 'unsafe ' + name, info)
        try:
            return read_stable(fd, limit, name, check)[1]
        finally:
            os.close(fd)

    def election(self):
        with self._runtime() as fd:
            return None if fd is None else self._election(fd)

    def _election(self, runtime_fd):
        try:
            raw = self._read_runtime(runtime_fd, ELECTION, 0o644, LIMIT)
            return None if raw is None else decode('BootElection', raw)
        except (ValueError, OSError):
            return None

    def _elected(self, runtime_fd):
        record = self._election(runtime_fd)
        return None if record is None else record.value()['projection']
