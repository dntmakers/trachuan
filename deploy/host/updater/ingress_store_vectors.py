import hashlib
import os
from types import SimpleNamespace
from unittest import mock

from . import deploy_ingress_claim, deploy_ingress_files, deploy_ingress_journal, deploy_ingress_lock
from . import deploy_ingress_objects, deploy_ingress_private, deploy_ingress_witness
from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_closure_test import World
from .ingress_sources_test import quarantine_intent
from .ingress_objects_test import restat
from .ingress_vectors import HELD, PIN_C, PIN_M, digest, h, state


REPAIR = reducer.RepairLedgerChecks(observation=True, edges_stopped=True)
FRESH = reducer.InitializationChecks(ledger_absent=True, independent_authority=True)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def world():
    base = World()
    resolver = base.resolver
    init = reducer.initial_close(state('held', 'unowned'), resolver, wal_id=h('w1'), cause='failure',
                                 observed=dict(marker=None, canonical=None), checks=FRESH)
    first = reducer.advance(init.ledger.raw, resolver)
    second = reducer.advance(first.raw, resolver)
    committed = reducer.commit(second.raw, resolver)

    def close(raw, label):
        return reducer.supersede(raw, resolver, generation=h('g' + label), transaction=h('t' + label), wal_id=h('w' + label),
                                 cause='failure', owner='unowned', holds=HELD, observed=dict(marker=PIN_M, canonical=PIN_C))

    def repair(raw):
        return reducer.validate_publish(reducer.CorruptSource(raw), quarantine_intent(base, raw=raw), resolver, REPAIR)

    def staged(stage):
        return reducer.validate_publish(None, init.ledger, resolver, FRESH, tuple(stage))

    def advance(raw):
        return reducer.advance(raw, resolver)
    return SimpleNamespace(resolver=resolver, init=init, first=first, second=second, committed=committed, close=close,
                           repair=repair, staged=staged, advance=advance)


def forged(item):
    copy = object.__new__(type(item))
    for kind in type(item).__mro__:
        for name in getattr(kind, '__slots__', ()):
            if name != '__weakref__':
                object.__setattr__(copy, name, getattr(item, name))
    return copy


def held_ledger(resolver, marker, canonical):
    value = state('held', 'unowned')
    value['holds'] = dict(kind='held', marker=marker, canonical=canonical)
    return reducer.initial_close(value, resolver, wal_id=h('enable'), cause='failure', observed=dict(marker=None, canonical=None),
                                 checks=FRESH)


def enablement_ledger(marker, canonical, nonce='e' * 64):
    value = state('held', 'activation')
    value['holds'] = dict(kind='held', marker=marker, canonical=canonical)
    steps = [dict(kind='link-hold', target=name, before=None, after=pin) for name, pin in (('marker', marker), ('canonical', canonical))]
    wal = dict(id=h('enablement'), kind='close', before=None, after=digest(value), prior_release='forbidden',
               detail=dict(cause='enablement', claim=nonce), steps=steps, next=0, retain=dict(roots=[], objects=[], pins=[]))
    return codec.build('Ledger', dict(version=1, state=value, wal=wal))


def claim_record(marker, canonical, nonce='e' * 64, manifest='f' * 64):
    return codec.build('EnableClaim', dict(version=1, nonce=nonce, manifest=manifest, marker=dict(marker), canonical=dict(canonical)))


def pins_of(record):
    value = record.value()
    return value['marker'], value['canonical']


STORE_MODULES = (deploy_ingress_claim, deploy_ingress_files, deploy_ingress_journal, deploy_ingress_lock, deploy_ingress_objects,
                 deploy_ingress_private, deploy_ingress_witness)


class _RootView:
    def __init__(self, uid):
        self._uid = uid

    def __getattr__(self, name):
        return getattr(os, name)

    def _mapped(self, real):
        return restat(real, st_uid=0, st_gid=0) if real.st_uid == self._uid else real

    def fstat(self, descriptor):
        return self._mapped(os.fstat(descriptor))

    def stat(self, *args, **kwargs):
        return self._mapped(os.stat(*args, **kwargs))


def root_owned(uid):
    view = _RootView(uid)
    return [mock.patch.object(module, 'os', view) for module in STORE_MODULES]
