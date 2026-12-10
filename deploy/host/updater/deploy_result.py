from datetime import datetime, timezone
import os
import re
from pathlib import Path

from .deploy_ingress_closing import reasons
from .deploy_ingress_edges import closing_lead
from .deploy_io import NotSynced, atomic, canonical, decode, now, read_json_bytes


RESULT_LIMIT = 65536
SUCCESS = ('ok', 'verified', 'bootstrapped', 'current')
FINISHED = object()
KEEPS = ('stopped', 'rolled_back')


def with_ingress(status, step, message, line):
    if not line:
        return status, step, message
    if status in SUCCESS:
        return 'failed', 'ingress', line
    text = message if not message or line in message else reasons(message, line)
    return (status, step, text or line) if status in KEEPS else ('failed', 'ingress', text or line)


def timestamp(value):
    if not isinstance(value, str) or len(value) > 64:
        return None
    try:
        parsed = datetime.fromisoformat(value.replace('Z', '+00:00'))
        if parsed.utcoffset() != timezone.utc.utcoffset(parsed):
            return None
        return parsed.isoformat().replace('+00:00', 'Z')
    except (ValueError, OverflowError):
        return None


def previous_fields(value):
    if not isinstance(value, dict):
        return {}, True
    fields = {}
    invalid = False
    for key in ('last_success_at', 'waiting_since', 'waiting_manifest_hash', 'manifest_hash', 'mode', 'release_floor'):
        if key not in value or value[key] is None:
            continue
        item = value[key]
        if key in ('last_success_at', 'waiting_since'):
            item = timestamp(item)
            valid = item is not None
        elif key == 'mode':
            valid = isinstance(item, str) and item in ('new', 'retained')
        elif key == 'release_floor':
            valid = type(item) is int and 0 < item <= 2**63 - 1
        else:
            valid = isinstance(item, str) and re.fullmatch('[0-9a-f]{64}', item) is not None
        if valid:
            fields[key] = item
        else:
            invalid = True
    bad_waiting_hash = ('waiting_manifest_hash' in value and value['waiting_manifest_hash'] is not None
                        and 'waiting_manifest_hash' not in fields)
    bad_legacy_hash = ('manifest_hash' in value and value['manifest_hash'] is not None
                       and 'manifest_hash' not in fields and 'waiting_manifest_hash' not in fields)
    if bad_waiting_hash or bad_legacy_hash:
        fields.pop('waiting_since', None)
    return fields, invalid


def overflow_receipt(started, finished, previous, floor, integrity=None):
    if type(floor) is not int or not 0 < floor <= 2**63 - 1:
        floor = None
    value = dict(status='failed', step='result', message='result too large',
                 started_at=started, finished_at=finished,
                 last_success_at=previous.get('last_success_at'), release_floor=floor)
    if integrity is not None:
        value['integrity'] = integrity
        value['waiting_since'] = previous.get('waiting_since')
    return value


class ResultTooLarge(ValueError):
    pass


class ResultUnwritable(OSError):
    def __init__(self, what, path, error, value):
        super().__init__(error.errno, error.strerror or str(error), str(path))
        self.what, self.path, self.value = what, Path(path), value
        self.unsynced = isinstance(error, NotSynced)

    def __str__(self):
        state = 'written but not synced' if self.unsynced else 'not written'
        return '%s %s: %s: %s' % (self.what, state, self.strerror, self.path)

    def intended(self):
        value = self.value or {}
        step = value.get('step')
        words = (value['status'] + ' at step ' + step) if value.get('status') and step else (step or 'result')
        return words + (': ' + str(value['message']) if value.get('message') else '')

    def lost(self):
        value = self.value or {}
        head = value.get('status') or value.get('step') or 'result'
        return '%s; intended %s%s' % (self, head, (': ' + str(value['message'])) if value.get('message') else '')

    def step(self, default):
        return (self.value or {}).get('step') or default


class Result:
    def __init__(self, path, log, clock=now, state=None, host=None):
        self.path, self.log, self.clock = Path(path), Path(log), clock
        self.state, self.host = state, host
        self.ingress = None
        self.applied = None
        self.underlying = None
        self.written = None
        self.started = clock()
        self.previous = {}
        self.unreadable_previous = False
        try:
            value = decode(read_json_bytes(self.path, 'previous result', RESULT_LIMIT), 'previous result')
            self.previous, self.unreadable_previous = previous_fields(value)
        except FileNotFoundError:
            pass
        except (OSError, ValueError):
            self.unreadable_previous = True

    def led(self, message):
        return closing_lead(self.host, message or '') if self.host is not None else message

    def floor(self):
        return self.state.data.get('release_floor') if self.state else self.previous.get('release_floor')

    def write(self, status, step, message, digest=None, manifest=None, kind=None, unconfigured=None, success_at=FINISHED):
        manifest = manifest or {}
        self.underlying = (status, step, message, digest, manifest, kind, unconfigured, success_at)
        self.applied = self.ingress() if self.ingress else None
        status, step, message = with_ingress(status, step, message, self.applied)
        message = self.led(message)
        finished = self.clock()
        if status not in SUCCESS:
            success = self.previous.get('last_success_at')
        else:
            success = finished if success_at is FINISHED else success_at
        value = dict(status=status, manifest_hash=digest, release=manifest.get('release'),
                     sequence=manifest.get('sequence'), step=step, message=message,
                     release_floor=self.floor(),
                     started_at=self.started, finished_at=finished, last_success_at=success)
        if kind is not None:
            value['kind'] = kind
        if unconfigured is not None:
            value['unconfigured'] = list(unconfigured)
        self.publish(value)

    def refresh(self):
        line = self.ingress() if self.ingress else None
        if self.underlying is not None and line != self.applied:
            self.write(*self.underlying)

    def publish(self, value):
        raw = canonical(value) + b'\n'
        release, sequence = value.get('release'), value.get('sequence')
        too_large = (len(raw) > RESULT_LIMIT
                     or (release is not None and (not isinstance(release, str) or not 0 < len(release) <= 256))
                     or (sequence is not None and (type(sequence) is not int or sequence < 1)))
        if too_large:
            value = self.overflow(value)
            raw = canonical(value) + b'\n'
        self.persist('result', self.path, value, lambda: atomic(self.path, raw, 0o640))
        self.written = value
        self.append(value)
        self.warn_previous()
        if too_large:
            raise ResultTooLarge('result too large')

    def overflow(self, value=None):
        return overflow_receipt(self.started, self.clock(), self.previous, self.floor())

    def warn_previous(self):
        if self.unreadable_previous:
            try:
                self.append(dict(level='warning', step='result', message='previous result unreadable'))
            except ResultUnwritable:
                return
            self.unreadable_previous = False

    def append(self, value):
        self.persist('log', self.log, value, lambda: self.write_line(value))

    def write_line(self, value):
        descriptor = os.open(self.log, os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW, 0o640)
        with os.fdopen(descriptor, 'ab') as output:
            output.write(canonical(dict(timestamp=self.clock(), **value)) + b'\n')
            output.flush()
            try:
                os.fsync(output.fileno())
            except OSError as error:
                raise NotSynced(error.errno, error.strerror, str(self.log)) from error

    def persist(self, what, path, value, action):
        try:
            action()
        except OSError as error:
            raise ResultUnwritable(what, path, error, value) from error
