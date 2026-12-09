import copy
import hashlib
import json
from pathlib import Path

from .deploy_vault import names


def h(text):
    return hashlib.sha256(text.encode()).hexdigest()


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def pin(label, inode, data=b'held\n'):
    return dict(id=h(label), dev='1', ino=str(inode), uid=0, mode=420, bytes=len(data),
                sha256=hashlib.sha256(data).hexdigest())


PIN_M, PIN_C, PIN_X = pin('marker', 10), pin('canonical', 11), pin('clearing', 12, b'clearing\n')
PIN_M2, PIN_C2 = pin('marker-2', 20), pin('canonical-2', 21)
HELD = dict(kind='held', marker=PIN_M, canonical=PIN_C)
CLEARED = dict(kind='cleared', marker=PIN_M, canonical=PIN_C, clearing=PIN_X)
BOOT, INVOCATION = '1' * 32, '2' * 32
PROCESS = dict(pid=100, start_ticks='500')
AUTO = dict(kind='automatic')
RESERVED = dict(kind='reserved', boot=BOOT, attempt=1, authority=AUTO, controller=PROCESS, scope='all-clear')
ADMITTED = dict(kind='admitted', boot=BOOT, attempt=1, authority=AUTO, invocation=INVOCATION, scope='all-clear')
STEPS_CLOSE = [dict(kind='link-hold', target='marker', before=None, after=PIN_M),
               dict(kind='link-hold', target='canonical', before=None, after=PIN_C)]


def fixtures():
    path = Path(__file__).parent / 'fixtures/ingress/wire.json'
    return json.loads(path.read_bytes())['fixtures']


def fixture(name):
    return copy.deepcopy(next(v['value'] for v in fixtures() if v['name'] == name))


def state(phase='held', owner='steady'):
    value = dict(generation='a' * 64, transaction='b' * 64, owner=owner, phase=phase,
                 release='forbidden' if owner == 'unowned' else 'operator' if owner == 'bootstrap' else 'automatic',
                 episode=dict(id='c' * 64, attempts=0, known=True), stability=None, holds=copy.deepcopy(HELD),
                 verification=None, refusal=None, admission=None, roots=[], blocked=None)
    if phase == 'open':
        value.update(admission=copy.deepcopy(ADMITTED), holds=dict(kind='none'))
        value['episode']['attempts'] = 1
    if phase == 'blocked':
        value.update(blocked='manual', holds=dict(kind='none'))
    return value


def deployment(active, retained=(), journal=None, bundle=None, failed=()):
    return dict(version=1, active=active, accepted=dict(image={'101': dict(hash=active, status='active')}, rollback={}, corpus={}),
                retained=list(retained), failed=list(failed), consumed=[], schemas={active: 1},
                installed_bundle=bundle, journal=journal)


def journal(target, previous, status):
    return dict(target=target, previous=previous, baseline=1, restart_postgres=False, status=status,
                step='activating', authorization=None)


class MemoryResolver:
    def __init__(self):
        self.data, self.pins, self.qobjects, self.qpins = {}, {}, {}, {}
        self.calls, self.policy = [], frozenset(names())

    def put(self, value):
        data = value if isinstance(value, bytes) else canonical(value) + b'\n'
        key = hashlib.sha256(data).hexdigest()
        self.data[key] = data
        return dict(sha256=key, bytes=len(data))

    def root(self, value):
        return self.put(value)['sha256']

    def add_pins(self, *values):
        for value in values:
            self.pins[value['id']] = copy.deepcopy(value)

    def quarantine(self, nonce, data=None, value=None):
        if data is not None:
            self.qobjects[(nonce, hashlib.sha256(data).hexdigest())] = data
        if value is not None:
            self.qpins[(nonce, value['id'])] = copy.deepcopy(value)

    def object(self, role, ref):
        self.calls.append((role, ref['sha256']))
        return self.data[ref['sha256']]

    def pin(self, value):
        if self.pins.get(value['id']) != value:
            raise ValueError('pin mismatch')

    def quarantined_object(self, nonce, ref):
        return self.qobjects[(nonce, ref['sha256'])]

    def quarantined_pin(self, nonce, value):
        if self.qpins.get((nonce, value['id'])) != value:
            raise ValueError('quarantined pin mismatch')

    def secret_policy(self):
        return self.policy


def proof(resolver, state_ref, **changes):
    value = dict(version=1, nonce=h('verification'), generation='a' * 64, transaction='b' * 64, purpose='steady',
                 holds=digest(HELD), state=state_ref,
                 gate=dict(manifest=h('manifest'), bundle=h('bundle'), contracts=resolver.put({'contracts': 'receipt'}), floor='101'),
                 mode='activate', secrets=dict(public=None, portal=None, connector=None), provisioning=None, refusal=None,
                 caddyfile=h('Caddyfile'), quadlet=h('quadlet'), generated=h('generated'), boot=BOOT, history='preserved', journal=None)
    value.update(changes)
    return value
