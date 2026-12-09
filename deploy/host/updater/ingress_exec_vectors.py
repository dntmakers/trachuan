import copy
import hashlib

from . import deploy_ingress_codec as codec
from . import deploy_ingress_mode as mode
from . import deploy_ingress_reducer as reducer
from .deploy_ingress_exec_holds import create_pin
from .deploy_ingress_executor import Executor
from .deploy_ingress_resolver import Resolver
from .ingress_exec_fixture import ALIAS_TABLE, CLEARING, HELD, ExecFixture, ref
from .ingress_vectors import canonical, deployment, digest, h, proof, state


FRESH = reducer.InitializationChecks(ledger_absent=True, independent_authority=True)
ACTIVATE = reducer.ActivateChecks(root_request=True, current_boot_invocation=True, fresh_checks=True, all_clear=True, mode_verify=True)
OLD = b'{"held":false,"last_success_at":null,"pending":{},"versions":{"google_client_secret":1}}\n'
PENDING = b'{"held":true,"last_success_at":null,"pending":{"google_client_secret":2},"versions":{"google_client_secret":1}}\n'
NEW = b'{"held":false,"last_success_at":"2026-12-07T00:00:00Z","pending":{},"versions":{"google_client_secret":2}}\n'
CONTRACTS = b'{"contracts":"receipt"}\n'
STATE_OLD = canonical(deployment(h('old-image'))) + b'\n'
STATE_NEW = canonical(deployment(h('new-image'))) + b'\n'


def held(marker, canonical_pin):
    return dict(kind='held', marker=marker, canonical=canonical_pin)


def nonces(label):
    counter = iter(range(1000))
    return lambda: h('%s-%d' % (label, next(counter)))


class Puts:
    def __init__(self, fixture):
        self.fixture = fixture

    def put(self, value):
        return self.fixture.put(value if isinstance(value, bytes) else canonical(value) + b'\n')


class Vectors(ExecFixture):
    def setUp(self):
        super().setUp()
        self.r = Resolver(self.stores, self.services.secret_policy)
        self.puts = Puts(self)

    def executor(self, label='fail'):
        executor = Executor(self.root_fd, self.stores, self.services, ALIAS_TABLE, acquire=self.acquire, owner=0, group=self.group,
                            nonce=nonces(label))
        self.addCleanup(executor.close)
        return executor

    def pins(self, data=HELD):
        with self.acquire() as lock:
            return create_pin(self.stores, data, lock)

    def seed_ledger(self, raw):
        self.ledger_path.write_bytes(raw)
        self.ledger_path.chmod(0o600)

    def initial(self, marker, canonical_pin, label='init'):
        value = state('held', 'unowned')
        value['holds'] = held(marker, canonical_pin)
        return reducer.initial_close(value, self.r, wal_id=h(label), cause='failure', observed=dict(marker=None, canonical=None),
                                     checks=FRESH)

    def committed_held(self):
        marker, canonical_pin = self.pins(), self.pins()
        result = self.executor('setup').run(self.initial(marker, canonical_pin))
        self.services.calls.clear()
        return result.ledger, marker, canonical_pin

    def supersede(self, raw, holds, observed, label='close'):
        return reducer.supersede(raw, self.r, generation=h('g' + label), transaction=h('t' + label), wal_id=h('w' + label),
                                 cause='failure', owner='unowned', holds=holds, observed=observed)

    def manual_clear(self, raw, marker, canonical_pin, clearing):
        source = codec.decode_ledger(raw)
        target = dict(source.value()['state'], generation=h('clear-gen'), transaction=h('clear-tx'), phase='blocked', blocked='manual',
                      owner='unowned', release='forbidden', holds=dict(kind='none'), verification=None, admission=None, stability=None)
        steps = [dict(kind='link-hold', target='marker', before=marker, after=clearing),
                 dict(kind='unlink-hold', target='canonical', before=canonical_pin),
                 dict(kind='unlink-hold', target='marker', before=clearing)]
        wal = dict(id=h('clear'), kind='clear', before=source.sha256, after=digest(target), prior_release='forbidden',
                   detail=dict(kind='manual'), steps=steps, next=0, retain=dict(roots=[], objects=[], pins=[]))
        return reducer.validate_publish(source, codec.build('Ledger', dict(version=1, state=target, wal=wal)), self.r)

    def gate(self):
        return dict(manifest=h('unit-manifest'), bundle=h('unit-bundle'), contracts=self.put(CONTRACTS), floor='101')

    def repair(self, raw, effects, action='reconcile', label='repair', extra=()):
        for data in (OLD, NEW, PENDING, STATE_OLD, STATE_NEW, *extra):
            self.put(data)
        root = self.puts.put(dict(version=1, kind='work', effects=effects))['sha256']
        source = codec.decode_ledger(raw)
        target = dict(source.value()['state'], roots=sorted(set(source.value()['state']['roots']) | {root}))
        wal = dict(id=h(label), kind='repair', before=source.sha256, after=digest(target), prior_release=reducer.committed_release(source),
                   detail=dict(action=action), steps=[dict(kind='work', root=root, effect=index) for index in range(len(effects))],
                   next=0, retain=dict(roots=[], objects=[], pins=[]))
        return reducer.validate_publish(source, codec.build('Ledger', dict(version=1, state=target, wal=wal)), self.r)

    def work_effects(self):
        gate = self.gate()
        return [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(STATE_NEW)),
                dict(kind='secrets', partition='public', before=ref(OLD), pending=ref(PENDING), after=ref(NEW)),
                dict(kind='unit', action='reset-caddy', gate=gate), dict(kind='install', gate=copy.deepcopy(gate))]

    def seed_alias(self, relative, data, mode=0o600):
        path = self.root / relative
        path.write_bytes(data)
        path.chmod(mode)
        return path

    def activate(self, stability=None):
        for data in mode.objects().values():
            self.put(data)
        snapshot = self.puts.put(deployment(h('admitted-image'), bundle=h('bundle')))
        source_proof = proof(self.puts, snapshot, nonce=h('bootstrap-proof'), purpose='bootstrap', mode='verify', history='new-baseline')
        source_state = state('open', 'bootstrap')
        source_state['admission']['authority'] = dict(kind='resume', verification=h('bootstrap-proof'))
        source_state['verification'] = self.puts.put(source_proof)
        source_state['stability'] = stability
        source = codec.build('Ledger', dict(version=1, state=source_state, wal=None))
        target_state = copy.deepcopy(source_state)
        target_state.update(owner='steady', release='automatic')
        target_state['verification'] = self.puts.put(dict(source_proof, nonce=h('fresh-steady'), purpose='steady', mode='activate',
                                                          history='preserved', holds=digest(target_state['holds'])))
        wal = dict(id=h('activate'), kind='transfer', before=source.sha256, after=digest(target_state), prior_release='operator',
                   detail=dict(route='activate', source=snapshot, target=snapshot, verification=source_state['verification']),
                   steps=[dict(kind='work', root=mode.FORWARD, effect=0)], next=0,
                   retain=dict(roots=[], objects=[dict(kind='verification', value=source_state['verification'])], pins=[]))
        self.seed_ledger(source.raw)
        self.seed_alias('etc/trachuan/deploy-mode', mode.VERIFY, 0o644)
        return reducer.validate_publish(source, codec.build('Ledger', dict(version=1, state=target_state, wal=wal)), self.r, ACTIVATE)


def expected_commit(intent, resolver):
    raw = intent.ledger.raw
    while codec.decode_ledger(raw).value()['wal']['next'] < len(codec.decode_ledger(raw).value()['wal']['steps']):
        raw = reducer.advance(raw, resolver).raw
    return reducer.commit(raw, resolver).raw


def sha(data):
    return hashlib.sha256(data).hexdigest()


__all__ = ('CLEARING', 'HELD', 'NEW', 'OLD', 'PENDING', 'STATE_NEW', 'STATE_OLD', 'Vectors', 'expected_commit', 'held', 'nonces', 'sha')
