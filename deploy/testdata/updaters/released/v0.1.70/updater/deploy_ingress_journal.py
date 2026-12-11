import hashlib
import os
import stat

from .deploy_ingress_codec import Invalid, decode_ledger
from .deploy_ingress_files import Unreadable, owner_id
from .deploy_ingress_lock import NotHeld, Site
from .deploy_ingress_objects import ProtectedStores
from .deploy_ingress_private import Corrupt, PrivateFile, Unsafe
from .deploy_ingress_reducer import Checkpoint, Committed, PublishedIntent, check_checkpoint, issued


__all__ = ('NAME', 'LIMIT', 'JournalError', 'Conflict', 'Refused', 'Unsafe', 'Unreadable', 'Corrupt', 'Source', 'Journal',
           'PrivateFile')
NAME = 'deploy-hold-ownership.json'
LIMIT = 16384
_KINDS = ('committed', 'pending', 'absent', 'corrupt')


class JournalError(ValueError):
    pass


class Conflict(JournalError):
    pass


class Refused(JournalError):
    pass


def _sha(data):
    return hashlib.sha256(data).hexdigest()


class Source:
    __slots__ = ('kind', 'raw')

    def __init__(self, kind, raw=None):
        if kind not in _KINDS:
            raise ValueError('invalid publication source')
        if kind == 'absent':
            if raw is not None:
                raise ValueError('absent source has no bytes')
        elif not isinstance(raw, bytes) or len(raw) > LIMIT or (kind != 'corrupt' and not raw):
            raise ValueError('invalid source bytes')
        object.__setattr__(self, 'kind', kind)
        object.__setattr__(self, 'raw', raw)

    def __setattr__(self, name, value):
        raise AttributeError('immutable publication source')

    @classmethod
    def committed(cls, raw):
        return cls('committed', raw)

    @classmethod
    def pending(cls, raw):
        return cls('pending', raw)

    @classmethod
    def absent(cls):
        return cls('absent')

    @classmethod
    def corrupt(cls, raw):
        return cls('corrupt', raw)


def _decoded(raw):
    try:
        return decode_ledger(raw)
    except Invalid:
        return None


def _issued(item, kind, label):
    if type(item) is not kind or not issued(item):
        raise Refused(label + ' accepts only an object the reducer issued')
    return item


def _publication(intent, source):
    _issued(intent, PublishedIntent, 'publication')
    if type(source) is not Source:
        raise Refused('publication needs a typed source')
    expected = None if source.kind == 'absent' else _sha(source.raw)
    if intent.ledger.value()['wal']['before'] != expected:
        raise Refused('intent is not bound to its source bytes')
    previous = None if source.kind == 'absent' else _decoded(source.raw)
    if source.kind == 'corrupt' and previous is not None:
        raise Refused('a corrupt source must not decode')
    pending = source.kind == 'pending'
    if source.kind in ('committed', 'pending') and (previous is None or (previous.value()['wal'] is not None) != pending):
        raise Refused('source does not match its kind')
    return intent.ledger.raw, source.raw


class Journal:
    def __init__(self, directory_fd, lock, owner=0, *, site):
        owner_id(owner)
        if type(site) is not Site or site.owner != owner:
            raise NotHeld('journal needs the holds lock site')
        site.require(lock)
        info = os.fstat(directory_fd)
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != owner or info.st_mode & 0o022:
            raise Unsafe('unsafe ledger directory')
        self.directory_fd, self._lock, self._site, self.owner = directory_fd, lock, site, owner
        self._file = PrivateFile(directory_fd, NAME, LIMIT, owner, 'ledger')

    def read(self):
        self._site.require(self._lock)
        return self._file.current()

    def _compare(self, expected):
        try:
            current = self._file.current()
        except Corrupt as error:
            current = error.data
        if current != expected:
            raise Conflict('ledger changed')

    def _write(self, expected, data):
        self._site.require(self._lock)
        self._compare(expected)
        self._file.write(data)
        return _sha(data)

    def publish(self, intent, source, stores=None):
        data, expected = _publication(intent, source)
        stage = intent.stage
        if stores is not None and (type(stores) is not ProtectedStores or stores.objects is None or stores.objects.owner != self.owner):
            raise Refused('staging accepts only the active object store')
        if stage and stores is None:
            raise Refused('staged objects need the active object store')
        self._site.require(self._lock)
        self._compare(expected)
        for item in stage:
            stores.objects.put(item, self._lock)
        return self._write(expected, data)

    def checkpoint(self, current_raw, checkpoint):
        _issued(checkpoint, Checkpoint, 'checkpoint')
        if checkpoint.before != current_raw:
            raise Refused('checkpoint was not issued for these ledger bytes')
        try:
            check_checkpoint(current_raw, checkpoint.raw)
        except Invalid as error:
            raise Refused(str(error)) from None
        return self._write(current_raw, checkpoint.raw)

    def commit(self, pending_raw, committed):
        _issued(committed, Committed, 'commit')
        if committed.before != pending_raw:
            raise Refused('commit was not issued for these ledger bytes')
        return self._write(pending_raw, committed.raw)
