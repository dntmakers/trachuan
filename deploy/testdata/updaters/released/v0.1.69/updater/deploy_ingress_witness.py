import hashlib
import os
import re
import secrets
import stat

from .deploy_ingress_attempt import AttemptStore
from .deploy_ingress_claim import ClaimStore
from .deploy_ingress_closure import live_refs
from .deploy_ingress_codec import Record, decode_ledger
from .deploy_ingress_failures import fold_note
from .deploy_ingress_files import Unreadable, open_file, read_stable
from .deploy_ingress_hold_links import HOLD, PINS, STATE, TARGETS, WitnessError, ensure_pin_directory, remove_hold, sweep
from .deploy_ingress_journal import Journal
from .deploy_ingress_legacy import attempt_valid, plain_legacy
from .deploy_ingress_objects import ProtectedStores
from .deploy_ingress_resolver import Resolver


__all__ = ('HELD', 'HOLD', 'PINS', 'STATE', 'TARGETS', 'WitnessError', 'ensure_pin_directory', 'Witnesses')
HELD = b'held\n'
_HELD_SHA = hashlib.sha256(HELD).hexdigest()
_HASH = re.compile(r'[0-9a-f]{64}\Z')
_PERMANENT = ('corrupt', 'oversize', 'unsafe')
_OPEN = ('started', 'recovering', 'stopped')


def _names(*pins):
    return tuple(pin['id'] for pin in pins if isinstance(pin, dict) and isinstance(pin.get('id'), str) and _HASH.fullmatch(pin['id']))


def _identity(info):
    return info.st_dev, info.st_ino


def _pins(record):
    value = record.value()
    return value['marker'], value['canonical']


def _phase(projection, journal, attempt, receipt_enables, ledger):
    if projection is not None and (type(projection) is not Record or projection.kind != 'CapabilitySelection'):
        raise WitnessError('projection must be a decoded CapabilitySelection or absent')
    if journal is not None and (type(journal) is not dict or not isinstance(journal.get('status'), str)):
        raise WitnessError('journal must be the state journal or absent')
    if type(receipt_enables) is not bool:
        raise WitnessError('receipt fact must be a boolean')
    opened = journal is not None and journal['status'] in _OPEN
    selection = None if projection is None else projection.value()
    targets = set() if selection is None else {selection['manifest']}
    if opened:
        targets.add(journal.get('target'))
    mode = None if selection is None else selection['mode']
    return plain_legacy(mode, attempt_valid(attempt), receipt_enables, ledger) and not opened, targets


class Witnesses:
    def __init__(self, stores, claims, journal, attempts):
        if (type(stores) is not ProtectedStores or type(claims) is not ClaimStore or type(journal) is not Journal
                or type(attempts) is not AttemptStore):
            raise TypeError('witnesses need the protected stores, the claim, journal and attempt stores')
        self.stores, self.claims, self.journal, self.pins = stores, claims, journal, stores.pins
        self.attempts = attempts
        self._resolver = Resolver(stores)
        self.anomalies = ()

    def _lock(self, lock):
        self.pins.require_lock(lock)

    def _target(self, target):
        if target not in TARGETS:
            raise ValueError('invalid hold target')
        return self.stores.target(target)

    def _entry(self, target):
        try:
            return os.stat(HOLD, dir_fd=self._target(target), follow_symlinks=False)
        except FileNotFoundError:
            return None

    def _ledger(self):
        present, live, _ = self._ledger_state()
        return present, live

    def _ledger_state(self):
        try:
            raw = self.journal.read()
        except Unreadable as error:
            if error.reason not in _PERMANENT:
                raise
            return True, None, None
        if raw is None:
            return False, frozenset(), None
        try:
            ledger = decode_ledger(raw)
            live = live_refs(ledger, self._resolver).pin_ids
        except (ValueError, OSError):
            return True, None, None
        value = ledger.value()
        wal, holds = value['wal'], value['state']['holds']
        if wal is None or wal['kind'] != 'close' or wal['detail'].get('cause') != 'enablement' or holds['kind'] != 'held':
            return True, live, None
        return True, live, (holds['marker'], holds['canonical'], wal['detail']['claim'])

    def _record(self):
        try:
            return self.claims.load(), False
        except Unreadable as error:
            if error.reason not in _PERMANENT:
                raise
            return None, True

    def _permit(self, projection, journal, receipt_enables):
        if not _phase(projection, journal, self.attempts, receipt_enables, False)[0]:
            raise WitnessError('rollback runs only in the legacy state')

    def _settle(self, projection, journal, record, malformed, lock, inert, receipt_enables):
        if record is None and not malformed:
            _phase(projection, journal, self.attempts, receipt_enables, False)
            return 'absent'
        present, live, enabling = self._ledger_state()
        legacy, targets = _phase(projection, journal, self.attempts, receipt_enables, present)
        if malformed:
            self._sweep()
            self.claims.delete(lock)
            if present and live is not None:
                self._drop([name for name in self.pins.ids() if name not in live])
            return 'malformed'
        if present:
            if not legacy and enabling == (*_pins(record), record.value()['nonce']):
                return inert()
            return self._void(lock)
        if legacy:
            return None
        return self._void(lock) if record.value()['manifest'] not in targets else inert()

    def _begin(self, lock):
        self._lock(lock)
        self.anomalies = ()

    def _sweep(self):
        self.anomalies = tuple(sorted(set(self.anomalies) | set(sweep(self.stores))))

    def holds_absent(self):
        return all(self._entry(target) is None for target in TARGETS)

    def create_pin(self, lock):
        self._lock(lock)
        directory = self.pins.directory_fd
        name = secrets.token_hex(32)
        fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o644, dir_fd=directory)
        try:
            try:
                os.fchmod(fd, 0o644)
                view = memoryview(HELD)
                while view:
                    count = os.write(fd, view)
                    if count <= 0:
                        raise OSError('short pin write')
                    view = view[count:]
                os.fsync(fd)
                info = os.fstat(fd)
            finally:
                os.close(fd)
            pin = dict(id=name, dev=str(info.st_dev), ino=str(info.st_ino), uid=self.pins.owner, mode=0o644, bytes=len(HELD),
                       sha256=_HELD_SHA)
            self.pins.verify(pin)
            return pin
        except BaseException:
            try:
                os.unlink(name, dir_fd=directory)
            except FileNotFoundError:
                pass
            raise

    def create_pins(self, lock):
        marker = self.create_pin(lock)
        canonical = self.create_pin(lock)
        os.fsync(self.pins.directory_fd)
        return marker, canonical

    def publish(self, pin, target, lock):
        self._lock(lock)
        directory = self._target(target)
        self.pins.verify(pin)
        if pin['bytes'] != len(HELD) or pin['sha256'] != _HELD_SHA:
            raise WitnessError('pin does not hold the held marker')
        try:
            os.link(pin['id'], HOLD, src_dir_fd=self.pins.directory_fd, dst_dir_fd=directory, follow_symlinks=False)
        except FileExistsError:
            return False
        os.fsync(directory)
        return True

    def _linked(self, pin_fd, live_fd):
        def check(info):
            pin = os.fstat(pin_fd)
            if (not stat.S_ISREG(info.st_mode) or info.st_uid != self.pins.owner or stat.S_IMODE(info.st_mode) != 0o644
                    or info.st_size != len(HELD) or info.st_nlink != 2 or _identity(info) != _identity(pin) or pin.st_nlink != 2):
                raise WitnessError('live hold is not the claimed pin')
        _, data = read_stable(live_fd, len(HELD), 'hold', check)
        check(os.fstat(live_fd))
        return data == HELD

    def witnessed(self, pin, target):
        try:
            if not isinstance(pin, dict) or pin.get('bytes') != len(HELD) or pin.get('sha256') != _HELD_SHA:
                return False
            directory = self._target(target)
            pin_fd, _ = self.pins.open_pin(pin)
            try:
                live_fd = open_file(HOLD, directory, 'hold')
                if live_fd is None:
                    return False
                try:
                    return self._linked(pin_fd, live_fd)
                finally:
                    os.close(live_fd)
            finally:
                os.close(pin_fd)
        except (ValueError, OSError):
            return False

    def valid(self, marker, canonical):
        try:
            record, _ = self._record()
            if record is None or self._ledger()[0] or not isinstance(marker, dict) or not isinstance(canonical, dict):
                return False
        except (ValueError, OSError):
            return False
        return _pins(record) == (marker, canonical) and self.witnessed(marker, 'marker') and self.witnessed(canonical, 'canonical')

    def _any_linked(self, marker, canonical):
        try:
            return 'pin' in (self._state(marker, 'marker'), self._state(canonical, 'canonical'))
        except (ValueError, OSError):
            return True

    def _abandon(self, record, written, marker, canonical, lock):
        if self._any_linked(marker, canonical):
            return
        if not written:
            written = type(record) is Record and self.claims.read() == record.raw
        if written:
            self.claims.delete(lock)
        self._drop(_names(marker, canonical))

    def claim(self, make_claim, lock):
        self._lock(lock)
        if self.claims.read() is not None:
            raise WitnessError('a claim already exists')
        if self._ledger()[0]:
            raise WitnessError('step 1 runs only before the ledger exists')
        if not self.holds_absent():
            return None
        marker, canonical = self.create_pins(lock)
        record, written = None, False
        try:
            record = make_claim(marker, canonical)
            if type(record) is not Record or record.kind != 'EnableClaim' or _pins(record) != (marker, canonical):
                raise WitnessError('claim must name the pins just created')
            self.claims.write(record, lock)
            written = True
            for pin, target in ((canonical, 'canonical'), (marker, 'marker')):
                if not self.publish(pin, target, lock):
                    self._void(lock)
                    return None
        except BaseException as error:
            try:
                self._abandon(record, written, marker, canonical, lock)
            except BaseException as cleanup:
                fold_note(error, 'claim cleanup failed: %r' % cleanup)
            raise
        return marker, canonical

    def _decision(self, record):
        pins = _pins(record)
        if len(pins) != len(TARGETS):
            raise ValueError('claim must name one pin per target')
        pins = dict(zip(TARGETS, pins))
        present = [target for target in TARGETS if self._entry(target) is not None]
        if not present or not all(self.witnessed(pins[target], target) for target in present):
            return 'void'
        return 'rollback'

    def resume(self, projection, journal, lock, *, receipt_enables):
        self._begin(lock)
        record, malformed = self._record()
        status = self._settle(projection, journal, record, malformed, lock, lambda: 'kept', receipt_enables)
        if status is not None:
            return status
        self._sweep()
        return self._rollback(record, lock) if self._decision(record) == 'rollback' else self._void(lock)

    def _drop(self, names):
        directory = self.pins.directory_fd
        removed = False
        for name in names:
            try:
                info = os.stat(name, dir_fd=directory, follow_symlinks=False)
            except FileNotFoundError:
                continue
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.pins.owner:
                raise WitnessError('unsafe pin entry')
            os.unlink(name, dir_fd=directory)
            removed = True
        if removed:
            os.fsync(directory)

    def _void(self, lock):
        _, live = self._ledger()
        record, _ = self._record()
        if record is not None:
            self._sweep()
        self.claims.delete(lock)
        if live is not None and record is not None:
            self._drop([name for name in _names(*_pins(record)) if name not in live])
        return 'void'

    def void(self, projection, journal, lock, *, receipt_enables):
        self._begin(lock)
        record, malformed = self._record()
        status = self._settle(projection, journal, record, malformed, lock, self._inert, receipt_enables)
        if status is not None:
            return status
        if self._decision(record) == 'rollback':
            raise WitnessError('a witnessed claim takes the claimed-hold rollback, not void')
        return self._void(lock)

    def _inert(self):
        raise WitnessError('this claim is inert here until consumption or replay deletes it')

    def _state(self, pin, target):
        try:
            fd = open_file(HOLD, self._target(target), 'hold')
        except Unreadable:
            return 'other'
        if fd is None:
            return 'absent'
        try:
            info = os.fstat(fd)
        finally:
            os.close(fd)
        return 'pin' if stat.S_ISREG(info.st_mode) and (str(info.st_dev), str(info.st_ino)) == (pin['dev'], pin['ino']) else 'other'

    def _rollback(self, record, lock):
        marker, canonical = _pins(record)
        for pin in (marker, canonical):
            self.pins.verify(pin)
        if 'other' in (self._state(marker, 'marker'), self._state(canonical, 'canonical')):
            raise WitnessError('a live hold is not the claimed pin')
        for pin, target in ((marker, 'marker'), (canonical, 'canonical')):
            pin_fd, _ = self.pins.open_pin(pin)
            try:
                ours = remove_hold(self.stores, target, pin_fd)
            finally:
                os.close(pin_fd)
            if not ours:
                return self._void(lock)
        self.claims.delete(lock)
        self._drop(_names(marker, canonical))
        return 'cleared'

    def rollback(self, projection, journal, lock, *, receipt_enables):
        self._begin(lock)
        record, malformed = self._record()
        if record is None and not malformed:
            return 'absent'
        self._permit(projection, journal, receipt_enables)
        if self._ledger()[0]:
            return self._void(lock)
        if record is None:
            raise WitnessError('rollback needs a readable claim')
        self._sweep()
        return self._rollback(record, lock)

    def collect(self, lock):
        self._begin(lock)
        present, keep = self._ledger()
        if keep is None:
            raise WitnessError('ledger closure unknown; no pin is collected')
        record = self._record()[0]
        self._sweep()
        keep = set(keep)
        if not present and record is not None and self.valid(*_pins(record)):
            keep.update(_names(*_pins(record)))
        doomed = [name for name in self.pins.ids() if name not in keep]
        self._drop(doomed)
        return doomed
