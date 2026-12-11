#!/usr/bin/env python3
import hashlib
import json
import os
import re
from pathlib import Path
import stat
import sys
import time


def bounded_json(data, **options):
    def integer(value):
        if len(value.lstrip('-')) > 4300:
            raise ValueError('JSON integer too long')
        return int(value)
    return json.loads(data, parse_int=integer, **options)


CANONICAL = {'operator': 'admin-hold', 'restore': 'restore-hold', 'deploy': 'deploy-hold'}
PRIVATE = {'portal-secret', 'connector-secret'}
MARKERS = {name + '-hold' for name in (*CANONICAL, *PRIVATE)}
STATE = 'srv/trachuan/state'
RUNTIME = 'run/trachuan-ingress'
HELPER = ('usr', 'local', 'libexec', 'trachuan', 'ingress-hold.py')
PUBLIC = ('deploy-hold', 'restore-hold')
LEGACY = (*PUBLIC, 'holds/restore-hold')
FILE = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
DIRECTORY = getattr(os, 'O_PATH', getattr(os, 'O_SEARCH', os.O_RDONLY)) | os.O_NOFOLLOW | os.O_DIRECTORY


def decode_gate_record(kind, raw):
    if type(raw) is not bytes or len(raw) > 4096:
        raise ValueError('invalid projection size')
    def pairs(items):
        if len({key for key, _ in items}) != len(items):
            raise ValueError('duplicate projection field')
        return dict(items)
    def bad_constant(value):
        raise ValueError('invalid projection number')
    def fields(value, names):
        if type(value) is not dict or set(value) != set(names.split()):
            raise ValueError('invalid projection fields')
    def pattern(value, expression):
        if type(value) is not str or re.fullmatch(expression, value) is None:
            raise ValueError('invalid projection value')
    def u64(value):
        pattern(value, r'0|[1-9][0-9]{0,19}')
        if int(value) > 2**64 - 1:
            raise ValueError('invalid projection number')
    def number(value, maximum):
        if type(value) is not int or not 1 <= value <= maximum:
            raise ValueError('invalid projection number')
    def process(value):
        fields(value, 'pid start_ticks')
        number(value['pid'], 2147483647)
        u64(value['start_ticks'])

    try:
        value = bounded_json(raw.decode('utf-8'), object_pairs_hook=pairs, parse_constant=bad_constant)
        if kind == 'CapabilitySelection':
            fields(value, 'version contract mode selection manifest helper updater floor')
            if value['contract'] != 'ingress_recovery_v1' or value['mode'] not in ('legacy', 'blocked', 'enabled'):
                raise ValueError('invalid capability')
            for name in ('selection', 'manifest', 'helper', 'updater'):
                pattern(value[name], r'[0-9a-f]{64}')
            u64(value['floor'])
            if value['mode'] != 'legacy' and value['floor'] == '0':
                raise ValueError('invalid floor')
        elif kind == 'BootElection':
            fields(value, 'version boot projection mode')
            pattern(value['boot'], r'[0-9a-f]{32}')
            pattern(value['projection'], r'[0-9a-f]{64}')
            if value['mode'] not in ('legacy', 'enabled'):
                raise ValueError('invalid election')
        elif kind == 'Permit':
            fields(value, 'version generation transaction binding')
            for name in ('generation', 'transaction'):
                pattern(value[name], r'[0-9a-f]{64}')
            binding = value['binding']
            fields(binding, 'kind boot attempt authority job invocation gate controller issued_ms expires_ms scope')
            if binding['kind'] != 'bound' or binding['scope'] not in ('public', 'all-clear'):
                raise ValueError('invalid permit binding')
            for name in ('boot', 'invocation'):
                pattern(binding[name], r'[0-9a-f]{32}')
            if binding['invocation'] == '0' * 32:
                raise ValueError('invalid invocation')
            number(binding['attempt'], 3)
            number(binding['job'], 4294967295)
            process(binding['gate'])
            process(binding['controller'])
            authority = binding['authority']
            resume = type(authority) is dict and authority.get('kind') == 'resume'
            fields(authority, 'kind verification' if resume else 'kind')
            if resume:
                pattern(authority['verification'], r'[0-9a-f]{64}')
                if binding['scope'] != 'all-clear':
                    raise ValueError('invalid resume scope')
            elif authority['kind'] != 'automatic':
                raise ValueError('invalid authority')
            for name in ('issued_ms', 'expires_ms'):
                u64(binding[name])
            issued, expires = int(binding['issued_ms']), int(binding['expires_ms'])
            if not issued <= expires <= issued + 5000 < 2**64:
                raise ValueError('invalid permit lifetime')
        else:
            raise ValueError('invalid projection kind')
        if type(value['version']) is not int or value['version'] != 1:
            raise ValueError('invalid projection version')
        return value
    except (ValueError, TypeError, UnicodeError, RecursionError) as error:
        raise ValueError('invalid projection') from error


class Holds:
    def __init__(self, state=Path('/') / STATE, lock=Path('/run/trachuan-holds.lock'), owner=0, group=0):
        self.state = Path(state)
        self.markers = self.state / 'holds'
        self.lock = Path(lock)
        self.owner, self.group = owner, group

    def opened(self):
        names = STATE.split('/')
        root = self.state.parents[len(names) - 1]
        if root / STATE != self.state:
            raise ValueError('invalid hold state path')
        fd = os.open(root, DIRECTORY)
        try:
            for name in (*names, 'holds', None):
                info = os.fstat(fd)
                if (not stat.S_ISDIR(info.st_mode) or info.st_mode & 0o022
                        or (info.st_uid, info.st_gid) != (self.owner, self.group)):
                    raise ValueError('invalid hold directory')
                if name is None:
                    if stat.S_IMODE(info.st_mode) != 0o755:
                        raise ValueError('invalid hold directory')
                    return fd
                flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_DIRECTORY if name == 'holds' else DIRECTORY
                fd, parent = os.open(name, flags, dir_fd=fd), fd
                os.close(parent)
        except BaseException:
            os.close(fd)
            raise

    def read(self, name, directory, marker=False):
        try:
            fd = os.open(name, FILE, dir_fd=directory)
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

    def public(self):
        fd = self.opened()
        try:
            return any(self.read(name, fd, True) for name in PUBLIC)
        finally:
            os.close(fd)

    def check(self):
        try:
            fd = self.opened()
            try:
                held = False
                for name in os.listdir(fd):
                    if name not in MARKERS or self.read(name, fd, True) is None:
                        return 255
                    held = True
                return 75 if held else 0
            finally:
                os.close(fd)
        except (OSError, ValueError):
            return 255


def bounded(fd, limit):
    data = b''
    while len(data) <= limit:
        chunk = os.read(fd, limit + 1 - len(data))
        if not chunk:
            return data
        data += chunk
    raise ValueError('oversized input')


class Gate:
    def __init__(self, root=Path('/'), owner=0, group=0, environ=os.environ, pid=None, now=None, sleep=time.sleep):
        self.root, self.owner, self.group, self.environ, self.sleep = Path(root), owner, group, environ, sleep
        self.pid = os.getpid() if pid is None else pid
        self.now = now or (lambda: time.clock_gettime_ns(time.CLOCK_MONOTONIC) // 1000000)
        self.holds = Holds(self.root / STATE, owner=owner, group=group)

    def safe(self, fd, kind, mode, group=True):
        info = os.fstat(fd)
        if (not kind(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != mode
                or group and info.st_gid != self.group):
            raise ValueError('unsafe gate input')

    def record(self, kind, name, dir_fd=None):
        try:
            fd = os.open(name, FILE, dir_fd=dir_fd)
        except FileNotFoundError:
            return None, None
        try:
            self.safe(fd, stat.S_ISREG, 0o644, False)
            raw = bounded(fd, 4096)
        finally:
            os.close(fd)
        return raw, decode_gate_record(kind, raw)

    def boot(self):
        text = (self.root / 'proc/sys/kernel/random/boot_id').read_bytes()[:128].decode('ascii').strip()
        if re.fullmatch(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}', text) is None:
            raise ValueError('invalid boot identity')
        return text.replace('-', '')

    def start_ticks(self, pid):
        try:
            text = (self.root / f'proc/{pid}/stat').read_bytes()[:4096].decode('ascii')
        except (FileNotFoundError, ProcessLookupError):
            return None
        return text[text.rindex(')') + 2:].split()[19]

    def helper_digest(self):
        fd, owner = os.open(self.root, DIRECTORY), (self.owner, self.group)
        try:
            for name in HELPER[:-1]:
                info = os.fstat(fd)
                if not stat.S_ISDIR(info.st_mode) or info.st_mode & 0o022 or (info.st_uid, info.st_gid) != owner:
                    raise ValueError('untrusted helper ancestor')
                fd, parent = os.open(name, DIRECTORY, dir_fd=fd), fd
                os.close(parent)
            self.safe(fd, stat.S_ISDIR, 0o755)
            helper = os.open(HELPER[-1], FILE, dir_fd=fd)
        finally:
            os.close(fd)
        try:
            self.safe(helper, stat.S_ISREG, 0o755)
            return hashlib.sha256(bounded(helper, 1024 * 1024)).hexdigest()
        finally:
            os.close(helper)

    def permit(self, runtime):
        deadline = self.now() + 5000
        while True:
            permit = self.record('Permit', 'caddy-permit.json', runtime)[1]
            remaining = deadline - self.now()
            if permit is not None or remaining <= 0:
                return permit
            self.sleep(min(0.05, remaining / 1000))

    def trusted(self, path, group):
        fd = os.open(self.root, DIRECTORY)
        try:
            for name in (*path.split('/'), None):
                info = os.fstat(fd)
                if (not stat.S_ISDIR(info.st_mode) or info.st_mode & 0o022 or info.st_uid != self.owner
                        or group is not None and info.st_gid != group):
                    raise ValueError('untrusted ancestor')
                if name is None:
                    return fd
                fd, parent = os.open(name, DIRECTORY, dir_fd=fd), fd
                os.close(parent)
        except BaseException:
            os.close(fd)
            raise

    def state(self):
        return self.trusted(STATE, self.group)

    def canonical(self, *names):
        state = self.state()
        try:
            for name in names:
                try:
                    os.stat(name, dir_fd=state, follow_symlinks=False)
                except FileNotFoundError:
                    continue
                return True
            return False
        finally:
            os.close(state)

    def held(self, scope):
        if self.canonical(*(PUBLIC if scope == 'public' else CANONICAL.values())):
            return True
        if scope == 'public':
            return self.holds.public()
        status = self.holds.check()
        if status == 255:
            raise ValueError('invalid hold state')
        return status == 75

    def bound(self, binding):
        controller, now = binding['controller'], self.now()
        return (binding['boot'] == self.boot() and binding['invocation'] == self.environ.get('INVOCATION_ID', '')
                and binding['gate'] == {'pid': self.pid, 'start_ticks': self.start_ticks(self.pid)}
                and controller['start_ticks'] == self.start_ticks(controller['pid'])
                and int(binding['issued_ms']) <= now <= int(binding['expires_ms']))

    def evaluate(self):
        try:
            runtime = self.trusted(RUNTIME, 0 if self.owner == 0 else None)
        except FileNotFoundError:
            return 75
        try:
            self.safe(runtime, stat.S_ISDIR, 0o755)
            election = self.record('BootElection', 'election.json', runtime)[1]
            if election is None:
                return 75
            state = self.state()
            try:
                raw, capability = self.record('CapabilitySelection', 'ingress-capability.json', state)
            finally:
                os.close(state)
            if capability is None:
                raise ValueError('missing capability projection')
            if (election['projection'] != hashlib.sha256(raw).hexdigest() or election['boot'] != self.boot()
                    or election['mode'] != capability['mode'] or capability['helper'] != self.helper_digest()):
                return 75
            if election['mode'] == 'legacy':
                return 75 if self.canonical(*LEGACY) else 0
            permit = self.permit(runtime)
            if permit is None or self.held(permit['binding']['scope']):
                return 75
            return 0 if self.bound(permit['binding']) else 75
        finally:
            os.close(runtime)


def main(args=None, gate=Gate, holds=Holds):
    args = sys.argv[1:] if args is None else args
    try:
        if args == ['check']:
            return holds().check()
        if args == ['caddy']:
            return gate().evaluate()
        return 255
    except BaseException:
        return 255


if __name__ == '__main__':
    raise SystemExit(main())
