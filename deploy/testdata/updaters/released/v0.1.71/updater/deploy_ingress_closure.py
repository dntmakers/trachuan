from dataclasses import dataclass
import hashlib

from . import deploy_ingress_mode as mode
from .deploy_ingress_alias_groups import alias_groups
from .deploy_ingress_codec import Invalid, Record, decode, validate
from .deploy_ingress_deployment import artifacts


METADATA = {'verification': 'Verification', 'refusal': 'Refusal', 'provisioning': 'Provisioning', 'inventory': 'Inventory'}
LEAVES = ('payload', 'deployment')
ROOT_LIMIT = 16384


@dataclass(frozen=True)
class Live:
    roots: frozenset
    objects: frozenset
    object_hashes: frozenset
    pins: tuple
    pin_ids: frozenset
    quarantined_objects: frozenset
    quarantined_pins: frozenset
    manifests: frozenset
    bundles: frozenset
    saved: tuple
    release_prune_blocked: bool
    groups: tuple


class _Walk:
    def __init__(self, resolver):
        self.resolver = resolver
        self.sizes, self.kinds, self.records, self.saved = {}, {}, {}, {}
        self.queue, self.seen, self.objects, self.roots, self.pins = [], set(), set(), set(), {}
        self.qobjects, self.qpins, self.manifests, self.bundles = set(), set(), set(), set()

    def ref(self, role, value, saved=None):
        if value is None:
            return
        validate('Ref', value)
        if self.sizes.setdefault(value['sha256'], value['bytes']) != value['bytes']:
            raise Invalid('inconsistent byte binding')
        kind = 'leaf' if role in LEAVES else role
        if self.kinds.setdefault(value['sha256'], kind) != kind:
            raise Invalid('inconsistent object role')
        if saved is not None:
            self.saved[(saved, value['sha256'])] = dict(kind=saved, value=dict(value))
        self.objects.add((role, value['sha256']))
        self.queue.append(('object', role, value['sha256']))

    def root(self, key):
        validate('H', key)
        if self.kinds.setdefault(key, 'root') != 'root':
            raise Invalid('inconsistent object role')
        self.roots.add(key)
        self.objects.add(('root', key))
        self.queue.append(('root', 'root', key))

    def pin(self, value):
        if value is None:
            return
        validate('Pin', value)
        if self.pins.setdefault(value['id'], value) != value:
            raise Invalid('pin identity changed')

    def read(self, role, key):
        size = self.sizes.get(key)
        data = self.resolver.object(role, dict(sha256=key, bytes=size))
        if type(data) is not bytes or hashlib.sha256(data).hexdigest() != key:
            raise Invalid('object digest')
        if (size is None and not 0 < len(data) <= ROOT_LIMIT) or (size is not None and len(data) != size):
            raise Invalid('object size')
        return data

    def gate(self, value):
        self.ref('payload', value['contracts'])
        self.manifests.add(value['manifest'])
        self.bundles.add(value['bundle'])

    def files(self, value):
        for partition in ('public', 'portal', 'connector'):
            self.ref('payload', value[partition])

    def visit(self, namespace, role, key):
        if namespace == 'root':
            body = self.records.setdefault(key, decode('WorkRoot', self.read('root', key))).value()
            if body['kind'] == 'quarantine':
                self.ref('inventory', body['inventory'])
                return
            for effect in body['effects']:
                if effect['kind'] == 'file':
                    self.ref('payload', effect['before'])
                    self.ref('payload', effect['after'])
                elif effect['kind'] == 'secrets':
                    for name in ('before', 'pending', 'after'):
                        self.ref('payload', effect[name])
                else:
                    self.gate(effect['gate'])
            return
        data = self.read(role, key)
        if role == 'deployment':
            manifests, bundles = artifacts(data)
            self.manifests.update(manifests)
            self.bundles.update(bundles)
            return
        if role == 'payload':
            return
        record = self.records.setdefault(key, decode(METADATA[role], data))
        body = record.value()
        if role == 'verification':
            self.ref('deployment', body['state'])
            self.gate(body['gate'])
            self.files(body['secrets'])
            self.ref('provisioning', body['provisioning'])
            self.ref('refusal', body['refusal'])
            self.ref('payload', body['journal'])
        elif role == 'refusal':
            for name in ('state', 'contracts'):
                if body[name]['kind'] == 'bytes':
                    self.ref('payload', body[name]['value'])
            self.files(body['secrets'])
        elif role == 'provisioning':
            self.ref('payload', body['secrets'])
            self.manifests.add(body['candidate'])
        else:
            self.inventory(body)

    def inventory(self, body):
        nonce = body['nonce']
        for raw in (body['ledger'], *body['objects']):
            data = self.resolver.quarantined_object(nonce, dict(raw))
            if type(data) is not bytes or len(data) != raw['bytes'] or hashlib.sha256(data).hexdigest() != raw['sha256']:
                raise Invalid('quarantined object')
            self.qobjects.add((nonce, raw['sha256']))
        for value in body['pins']:
            self.resolver.quarantined_pin(nonce, dict(value))
            self.qpins.add((nonce, value['id']))

    def run(self):
        while self.queue:
            self.queue.sort()
            item = self.queue.pop(0)
            if item not in self.seen:
                self.seen.add(item)
                self.visit(*item)

    def proof(self, ref):
        return self.records[ref['sha256']].value()


def _seed(walk, state, wal):
    for key in state['roots']:
        walk.root(key)
    for name in ('marker', 'canonical', 'clearing'):
        walk.pin(state['holds'].get(name))
    walk.ref('verification', state['verification'], 'verification')
    walk.ref('refusal', state['refusal'], 'refusal')
    if wal is None:
        return
    for key in wal['retain']['roots']:
        walk.root(key)
    for saved in wal['retain']['objects']:
        walk.ref(saved['kind'], saved['value'], saved['kind'])
    for value in wal['retain']['pins']:
        walk.pin(value)
    for step in wal['steps']:
        if step['kind'] in ('work', 'quarantine'):
            walk.root(step['root'])
        else:
            walk.pin(step.get('before'))
            walk.pin(step['after'] if step['kind'] == 'link-hold' else None)
    detail = wal['detail']
    if wal['kind'] == 'transfer':
        walk.ref('deployment', detail['source'], 'payload')
        walk.ref('deployment', detail['target'], 'payload')
        walk.ref('verification', detail['verification'], 'verification')
    if wal['kind'] == 'discharge':
        for key in detail['roots']:
            walk.root(key)


def _cross(walk, state, wal):
    if wal is None:
        return
    for step in wal['steps']:
        if step['kind'] in ('work', 'quarantine'):
            body = walk.records[step['root']].value()
            if body['kind'] != step['kind'] or (step['kind'] == 'work' and step['effect'] >= len(body['effects'])):
                raise Invalid('step does not match its root')
    if wal['kind'] != 'transfer' or wal['detail']['route'] not in ('takeover', 'activate'):
        return
    source = walk.proof(wal['detail']['verification'])
    if source['state'] != wal['detail']['source']:
        raise Invalid('verification deployment snapshot mismatch')
    successor = None if state['verification'] is None else walk.proof(state['verification'])
    if successor is not None and (successor['state'] != source['state'] or successor['nonce'] == source['nonce']):
        raise Invalid('successor proof must be fresh for the same state')
    if wal['detail']['route'] == 'activate':
        if wal['steps'][0]['root'] != mode.FORWARD or source['mode'] != 'verify':
            raise Invalid('activate is only the fixed mode replacement')
        if successor is None or (successor['purpose'], successor['mode'], successor['history']) != ('steady', 'activate', 'preserved'):
            raise Invalid('activate needs fresh steady evidence')


def live_refs(ledger, resolver):
    if type(ledger) is not Record or ledger.kind != 'Ledger':
        raise Invalid('live_refs needs a validated ledger')
    value = ledger.value()
    state, wal = value['state'], value['wal']
    walk = _Walk(resolver)
    try:
        _seed(walk, state, wal)
        walk.run()
        _cross(walk, state, wal)
        for key in sorted(walk.pins):
            resolver.pin(dict(walk.pins[key]))
    except Invalid:
        raise
    except Exception as error:
        raise Invalid('invalid complete closure') from error
    if len(walk.roots) > 8 or len(walk.pins) > 8:
        raise Invalid('closure capacity')
    groups = alias_groups({key: walk.records[key].value() for key in walk.roots})
    pins = tuple(walk.pins[key] for key in sorted(walk.pins))
    return Live(roots=frozenset(walk.roots), objects=frozenset(walk.objects), object_hashes=frozenset(key for _, key in walk.objects),
                pins=pins, pin_ids=frozenset(walk.pins), quarantined_objects=frozenset(walk.qobjects),
                quarantined_pins=frozenset(walk.qpins), manifests=frozenset(walk.manifests), bundles=frozenset(walk.bundles),
                saved=tuple(walk.saved[key] for key in sorted(walk.saved)), release_prune_blocked=wal is not None or bool(walk.roots),
                groups=groups)
