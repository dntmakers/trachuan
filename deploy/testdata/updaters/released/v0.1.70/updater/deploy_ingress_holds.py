from contextlib import contextmanager
import os
import stat

from .deploy_ingress_claim import ClaimStore
from .deploy_ingress_files import Missing, Unreadable, open_directory, open_file, open_private, owner_id, read_stable
from .deploy_ingress_lock import Site
from .deploy_ingress_codec import decode_ledger
from .deploy_ingress_failures import fold_note
from .deploy_ingress_journal import LIMIT as LEDGER_LIMIT, NAME as LEDGER
from .deploy_ingress_legacy import DEPLOY, ledger_exists, ledger_present, read_plain_legacy
from .deploy_ingress_private import PrivateFile
from .deploy_ingress_projection import Projections
from .deploy_ingress_writes import create, remove, replace


STATE = ('srv', 'trachuan', 'state')
MARKERS = 'holds'
CANONICAL = {'operator': 'admin-hold', 'restore': 'restore-hold', 'deploy': 'deploy-hold'}
PRIVATE = ('portal-secret', 'connector-secret')
NAMES = tuple(name + '-hold' for name in (*CANONICAL, *PRIVATE))
HELD, CLEARING, LEGACY = b'held\n', b'clearing\n', b'deployment held\n'
PINS = '.deploy-hold-ownership'
CANONICAL_LIMIT = 4096
BOTH, CANONICAL_ONLY = ('marker', 'canonical'), ('canonical',)


class ProjectionUnreadable(ValueError):
    pass


def _marker_name(name, kinds):
    if name not in kinds:
        raise ValueError('invalid hold name')
    return name + '-hold'


class Holds:
    def __init__(self, root_fd, owner=0, group=0):
        self.owner, self.group = owner_id(owner), owner_id(group)
        self.site = Site(root_fd, owner)
        try:
            self._root = os.dup(root_fd)
        except BaseException:
            self.site.close()
            raise

    def close(self):
        root, self._root = self._root, None
        self.site.close()
        if root is not None:
            os.close(root)

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    @contextmanager
    def _directories(self, optional=False):
        if self._root is None:
            raise ValueError('holds store closed')
        state = open_directory(self._root, STATE, self.owner, group=self.group)
        try:
            try:
                markers = open_directory(state, (MARKERS,), self.owner, group=self.group)
            except Missing:
                if not optional:
                    raise
                markers = None
            if markers is None:
                yield state, None
                return
            try:
                if stat.S_IMODE(os.fstat(markers).st_mode) != 0o755:
                    raise Unreadable('unsafe', 'unsafe hold directory')
                yield state, markers
            finally:
                os.close(markers)
        finally:
            os.close(state)

    def _read(self, directory, name, limit):
        fd = open_file(name, directory, 'hold')
        if fd is None:
            return None, None

        def check(info):
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != 0o644:
                raise Unreadable('unsafe', 'unsafe hold file', info)
        try:
            info, data = read_stable(fd, limit, 'hold', check)
        finally:
            os.close(fd)
        return data, info

    def _marker(self, markers, name):
        data, info = self._read(markers, name, len(CLEARING))
        if data is not None and data not in (HELD, CLEARING):
            raise Unreadable('corrupt', 'invalid hold marker', info, data)
        return data, info

    def _canonical(self, state, name):
        return self._read(state, CANONICAL[name], CANONICAL_LIMIT)

    def _validate(self, markers):
        for name in sorted(os.listdir(markers)):
            if name not in NAMES:
                raise Unreadable('unsafe', 'unknown hold marker')
            self._marker(markers, name)

    def _require(self, lock):
        self.site.require(lock)

    def set(self, name, lock):
        marker = _marker_name(name, CANONICAL)
        self._require(lock)
        if name == 'deploy':
            return self._set_deploy()
        with self._directories() as (state, markers):
            self._marker(markers, marker)
            self._canonical(state, name)
            for directory, entry in ((markers, marker), (state, CANONICAL[name])):
                replace(directory, entry, HELD, state)
        return BOTH

    def _set_deploy(self):
        fence = ledger_exists(self._root, self.owner)
        with self._directories(optional=True) as (state, markers):
            if markers is None:
                create(state, CANONICAL['deploy'], HELD)
                return CANONICAL_ONLY
            entries = ((markers, 'deploy-hold'), (state, CANONICAL['deploy']))
            if fence:
                _fence(entries, state)
                return BOTH
            intent = self._marker(markers, 'deploy-hold')[0]
            writes = [(*entries[0], intent), (*entries[1], self._canonical(state, 'deploy')[0])]
            if intent != CLEARING and read_plain_legacy(self._root, self.owner, self.site, self.group):
                writes.reverse()
            for directory, entry, data in writes:
                if data is None:
                    create(directory, entry, HELD, state)
                elif data != HELD:
                    replace(directory, entry, HELD, state)
        return BOTH

    def clear(self, name, lock):
        marker = _marker_name(name, CANONICAL)
        self._require(lock)
        with self._directories() as (state, markers):
            self._marker(markers, marker)
            self._canonical(state, name)
            replace(markers, marker, CLEARING, state)
            remove(state, CANONICAL[name])
            remove(markers, marker)

    def set_private(self, name, record_pending, lock):
        marker = _marker_name(name, PRIVATE)
        self._require(lock)
        with self._directories() as (state, markers):
            self._marker(markers, marker)
            replace(markers, marker, HELD, state)
            record_pending()

    def clear_private(self, name, remove_pending, lock):
        marker = _marker_name(name, PRIVATE)
        self._require(lock)
        with self._directories() as (state, markers):
            self._marker(markers, marker)
            replace(markers, marker, CLEARING, state)
            remove_pending()
            remove(markers, marker)

    def _projection_unreadable(self):
        store = Projections(self._root, self.owner, self.group)
        try:
            store.read()
        except (OSError, ValueError):
            return True
        finally:
            store.close()
        return False

    def _ledger_protects(self, state, markers):
        try:
            if not ledger_present(self._root, self.owner):
                return False
            directory = open_directory(self._root, DEPLOY, self.owner)
            try:
                raw = PrivateFile(directory, LEDGER, LEDGER_LIMIT, self.owner, 'ledger').current()
            finally:
                os.close(directory)
            holds = decode_ledger(raw).value()['state']['holds']
        except (OSError, ValueError):
            return True
        pins = {(int(pin['dev']), int(pin['ino'])) for key, pin in holds.items() if key != 'kind' and isinstance(pin, dict)}
        live = {_stat(markers, 'deploy-hold'), _stat(state, CANONICAL['deploy'])}
        return bool(pins & live)

    def _claimed(self, state, markers):
        try:
            claims = ClaimStore(self._root, self.owner, site=self.site)
            try:
                claim = claims.load()
            finally:
                claims.close()
            if claim is None:
                return False
            pins = open_private(state, (PINS,), self.owner)
        except Missing:
            return False
        except (OSError, ValueError):
            return True
        try:
            value = claim.value()
            for directory, entry, pin in ((markers, 'deploy-hold', value['marker']), (state, CANONICAL['deploy'], value['canonical'])):
                identity = (int(pin['dev']), int(pin['ino']))
                live, stored = _stat(directory, entry), _stat(pins, pin['id'])
                if live is not None and stored is not None and live == stored == identity:
                    return True
            return False
        finally:
            os.close(pins)

    def reconcile(self, lock, replay=None):
        self._require(lock)
        if replay is not None:
            replay(lock)
        plain = read_plain_legacy(self._root, self.owner, self.site, self.group)
        unreadable = self._projection_unreadable()
        with self._directories() as (state, markers):
            self._validate(markers)
            observed = {name: (self._marker(markers, name + '-hold')[0], self._canonical(state, name)[0]) for name in CANONICAL}
            protected = self._claimed(state, markers) or self._ledger_protects(state, markers)
            for name, (intent, present) in observed.items():
                if name == 'deploy' and protected:
                    continue
                marker, canonical = name + '-hold', CANONICAL[name]
                residue = name == 'deploy' and plain
                if intent == CLEARING and name == 'deploy':
                    if residue and present == LEGACY:
                        remove(markers, marker)
                    else:
                        replace(markers, marker, HELD, state)
                        if present is None:
                            replace(state, canonical, HELD, state)
                elif intent == CLEARING:
                    remove(state, canonical)
                    remove(markers, marker)
                elif intent == HELD and present is None:
                    if residue:
                        remove(markers, marker)
                    else:
                        replace(state, canonical, HELD, state)
                elif intent == HELD and residue and present == LEGACY:
                    remove(markers, marker)
                elif intent is None and present is not None and not (residue and present == LEGACY):
                    replace(markers, marker, HELD, state)
        if unreadable:
            raise ProjectionUnreadable('projection unreadable; holds reconciled closed')

    def observe(self, name, lock):
        marker = _marker_name(name, CANONICAL)
        self._require(lock)
        with self._directories() as (state, markers):
            intent, marker_info = self._marker(markers, marker)
            present, canonical_info = self._canonical(state, name)
        return dict(marker=intent, canonical=present, marker_id=_identity(marker_info), canonical_id=_identity(canonical_info))

    def marker(self, name):
        marker = _marker_name(name, (*CANONICAL, *PRIVATE))
        with self._directories() as (_, markers):
            return self._marker(markers, marker)[0]

    def check(self):
        try:
            with self._directories() as (_, markers):
                self._validate(markers)
                return 75 if os.listdir(markers) else 0
        except (OSError, ValueError):
            return 255


def _fence(entries, state):
    failure = None
    for directory, entry in entries:
        try:
            create(directory, entry, HELD, state)
        except Exception as error:
            if failure is None:
                failure = error
            else:
                fold_note(failure, 'canonical hold failed: %r' % error)
    if failure is not None:
        raise failure


def _stat(directory, name):
    try:
        info = os.stat(name, dir_fd=directory, follow_symlinks=False)
    except FileNotFoundError:
        return None
    return (info.st_dev, info.st_ino) if stat.S_ISREG(info.st_mode) else None


def _identity(info):
    return None if info is None else (info.st_dev, info.st_ino)
