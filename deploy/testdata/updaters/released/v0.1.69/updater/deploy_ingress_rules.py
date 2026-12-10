from dataclasses import dataclass
import hashlib

from .deploy_ingress_accounting import Accounting
from .deploy_ingress_checks import (ActivateChecks, DischargeChecks, InitializationChecks, RepairLedgerChecks, TakeoverChecks,
                                    checked, find)
from .deploy_ingress_alias_groups import alias_of
from .deploy_ingress_closure import live_refs
from .deploy_ingress_deployment import opens_journal, serving_target
from .deploy_ingress_codec import Invalid, Record, Refused, build, decode, decode_ledger, digest
from .deploy_ingress_issued import Checkpoint, Committed, PublishedIntent, _published, issued
from .deploy_ingress_mode import FORWARD, INVERSE, VERIFY
from .deploy_ingress_order import event, exempt_roots, mints_generation, rule_event
from .deploy_ingress_payloads import check_payload
from .deploy_ingress_schema import RELEASE_ORDER
from .deploy_ingress_secret_rules import snapshots
from .deploy_ingress_table import EVENTS, derived_scope
from .deploy_ingress_transition import Context, check_transition


__all__ = ['ActivateChecks', 'Checkpoint', 'Committed', 'CorruptSource', 'DischargeChecks', 'InitializationChecks',
           'PublishedIntent', 'RELEASE_ORDER', 'RepairLedgerChecks', 'Step', 'TakeoverChecks', 'accounting', 'authorize', 'check_rules',
           'checked', 'commit_record', 'committed_release', 'effective_release', 'fresh_proof', 'intent_rules', 'issued',
           'ledger_record', 'source_rules', 'validate_publish']
NOT_COMMITTED = 'committed bytes do not commit to the discharge source'
ROUTES = ('takeover', 'activate')


@dataclass(frozen=True)
class Step:
    index: int
    step: dict
    root: dict
    effect: dict


@dataclass(frozen=True)
class CorruptSource:
    raw: bytes


class _Overlay:
    def __init__(self, resolver, staged):
        self.resolver = resolver
        self.staged = {hashlib.sha256(data).hexdigest(): data for data in staged}

    def object(self, role, ref):
        if ref['sha256'] in self.staged:
            return self.staged[ref['sha256']]
        return self.resolver.object(role, ref)

    def __getattr__(self, name):
        return getattr(self.resolver, name)


def ledger_record(value):
    if type(value) is Record and value.kind == 'Ledger':
        return value
    return decode_ledger(value)


def committed_release(ledger):
    value = ledger_record(ledger).value()
    return value['state']['release'] if value['wal'] is None else value['wal']['prior_release']


def effective_release(ledger):
    ledger = ledger_record(ledger)
    return min(committed_release(ledger), ledger.value()['state']['release'], key=RELEASE_ORDER.__getitem__)


def read(resolver, role, ref, kind=None):
    data = resolver.object(role, dict(ref))
    if type(data) is not bytes or hashlib.sha256(data).hexdigest() != ref['sha256'] or (ref['bytes'] is not None and len(data) != ref['bytes']):
        raise Refused('object digest')
    return data if kind is None else decode(kind, data).value()


def fresh_proof(state, resolver, resume):
    if state['verification'] is None:
        raise Refused('transition relies on a missing proof')
    proof = read(resolver, 'verification', state['verification'], 'Verification')
    if (proof['generation'], proof['transaction']) != (state['generation'], state['transaction']):
        raise Refused('proof generation is stale')
    holds = state['holds']
    if holds['kind'] == 'cleared':
        holds = dict(kind='held', marker=holds['marker'], canonical=holds['canonical'])
    if holds['kind'] == 'held' and proof['holds'] != digest(holds):
        raise Refused('proof holds are stale')
    admission = state['admission']
    if admission is not None and admission['boot'] != proof['boot']:
        raise Refused('admission boot is not the proof boot')
    authority = None if admission is None else admission['authority']
    if resume and authority is not None and authority['kind'] == 'resume' and authority['verification'] != proof['nonce']:
        raise Refused('resume authority names another proof')
    return proof


def authorize(value, resolver, index, live):
    wal, state = value['wal'], value['state']
    step = wal['steps'][index]
    root = effect = None
    if step['kind'] in ('work', 'quarantine'):
        root = read(resolver, 'root', dict(sha256=step['root'], bytes=None), 'WorkRoot')
    if step['kind'] == 'work':
        effect = root['effects'][step['effect']]
        activate = event(wal) == 'activate' and wal['prior_release'] == 'operator'
        reconcile = wal['kind'] == 'repair' and wal['detail']['action'] == 'reconcile' and FORWARD in state['roots']
        if step['root'] == FORWARD and not activate:
            raise Refused('retained forward activate is not executable')
        if step['root'] == INVERSE and not reconcile:
            raise Refused('inverse mode work runs only under closed reconcile of a live forward root')
        if effect['kind'] == 'file':
            check_payload(effect['target'], read(resolver, 'payload', effect['after']))
        if effect['kind'] == 'file' and effect['target'] == 'deploy-mode' and step['root'] != FORWARD:
            if read(resolver, 'payload', effect['after']) != VERIFY:
                raise Refused('only the activate route writes a mode other than verify')
        if effect['kind'] == 'secrets':
            if any(group.shape == 'chain' and group.alias == alias_of(effect) and group.head != effect for group in live.groups):
                raise Refused('only the newest secrets effect of a partition runs')
            snapshots(effect['partition'], *(None if effect[name] is None else read(resolver, 'payload', effect[name])
                                             for name in ('before', 'pending', 'after')), resolver.secret_policy())
    return Step(index, step, root, effect)


def intent_rules(intent, resolver):
    value = intent.value()
    wal, new = value['wal'], value['state']
    if wal is None:
        raise Refused('no pending WAL')
    live = live_refs(intent, resolver)
    for index in range(len(wal['steps'])):
        authorize(value, resolver, index, live)
    name = rule_event(wal)
    row = EVENTS[name]
    admission = new['admission']
    if admission is not None and admission['scope'] != derived_scope(new['owner'], admission['authority']):
        raise Refused('admission scope is derived from owner and authority')
    if name == 'journal':
        _state_effect(wal, resolver)
    if row['proof'] == 'always' or new['phase'] == 'verified' or (row['proof'] == 'present' and new['verification'] is not None):
        proof = fresh_proof(new, resolver, resume=row['resume'])
        if name in ROUTES:
            _route_target(value, resolver, proof, name)
        if name == 'journal' and proof['state'] != wal['detail']['target']:
            raise Refused('journal proof is not bound to the transfer target')
    return live


def _state_effect(wal, resolver):
    found = []
    for step in wal['steps']:
        if step['kind'] == 'work':
            effect = read(resolver, 'root', dict(sha256=step['root'], bytes=None), 'WorkRoot')['effects'][step['effect']]
            if effect['kind'] == 'file' and effect['target'] == 'state':
                found.append((effect['before'], effect['after']))
    if found != [(wal['detail']['source'], wal['detail']['target'])]:
        raise Refused('journal transfer writes exactly its source to target state through one state effect')


def _route_target(value, resolver, successor, route):
    wal, new = value['wal'], value['state']
    source = read(resolver, 'verification', wal['detail']['verification'], 'Verification')
    changed = {'nonce', 'holds'} | ({'generation', 'transaction'} if mints_generation(wal) else set())
    if route == 'takeover':
        shape = wal['prior_release'] == 'forbidden' and new['owner'] in ('bootstrap', 'activation') and (
            new['phase'], new['release']) == ('verified', 'operator')
    else:
        changed |= {'purpose', 'mode', 'history'}
        shape = (wal['prior_release'], new['owner'], new['release'], new['phase']) == ('operator', 'steady', 'automatic', 'open') and (
            source['mode'], successor['purpose'], successor['mode'], successor['history']) == ('verify', 'steady', 'activate', 'preserved')
    if not shape:
        raise Refused(route + ' target shape')
    unchanged = {key: item for key, item in source.items() if key not in changed}
    if {key: successor[key] for key in unchanged} != unchanged or successor['nonce'] == source['nonce']:
        raise Refused('successor proof does not preserve verified inputs')
    if successor['holds'] != digest(new['holds']):
        raise Refused('successor proof is not bound to the successor holds')


def _fails(intent, resolver):
    try:
        intent_rules(intent, resolver)
    except Invalid:
        return True
    return False


def _serving(wal, resolver):
    if event(wal) != 'journal':
        return False, False
    source, target = (read(resolver, 'deployment', wal['detail'][key]) for key in ('source', 'target'))
    return serving_target(source) != serving_target(target), opens_journal(source, target)


def source_rules(source, intent, resolver, checks, live=None):
    value = intent.value()
    wal, new = value['wal'], value['state']
    if type(source) is CorruptSource:
        _corrupt_source(source, wal, resolver)
        check_transition(None, new, wal, Context('corrupt', checks))
        return
    if wal['before'] is None:
        if source is not None:
            raise Refused('initialization has no source ledger')
        check_transition(None, new, wal, Context('absent', checks))
        return
    if source is None:
        raise Refused('transition needs its exact source ledger')
    source = ledger_record(source)
    s = source.value()
    if wal['before'] != source.source_sha256 or wal['prior_release'] != committed_release(source):
        raise Refused('transition is not bound to its source')
    if s['wal'] is not None and wal['id'] == s['wal']['id']:
        raise Refused('only a fresh close replaces a pending WAL')
    before = live_refs(source, resolver)
    if event(wal) == 'journal' and any(group.alias == 'state' for group in before.groups):
        raise Refused('a journal transfer waits for the discharge of the older state root')
    context = Context('committed' if s['wal'] is None else 'pending', checks, effective_release(source),
                      bool(before.quarantined_objects or before.quarantined_pins), lambda: _fails(source, resolver), before.roots,
                      *_serving(wal, resolver))
    check_transition(s['state'], new, wal, context)
    if event(wal) == 'journal' and s['state']['verification'] is not None:
        if read(resolver, 'verification', s['state']['verification'], 'Verification')['state'] != wal['detail']['source']:
            raise Refused('journal transfer source is not the source proof state')
    _retention(source, before, live or live_refs(intent, resolver), wal, checks, resolver)
    if event(wal) in ROUTES:
        _route_source(source, intent, resolver, checks)


def _retention(source, before, after, wal, checks, resolver):
    names = ('roots', 'object_hashes', 'pin_ids', 'quarantined_objects', 'quarantined_pins') if wal['kind'] == 'close' else ('roots',)
    exempt = exempt_roots(wal)
    if any(not (getattr(before, name) - (exempt if name == 'roots' else set())) <= getattr(after, name) for name in names):
        raise Refused('transition dropped live references')
    if wal['kind'] == 'discharge':
        accounting(source, resolver, checks, before).check(exempt)


def commit_record(pending_raw, resolver):
    pending = decode_ledger(pending_raw)
    value = pending.value()
    if value['wal'] is None:
        raise Refused('no pending WAL')
    if value['wal']['next'] != len(value['wal']['steps']):
        raise Refused('steps remain')
    intent_rules(pending, resolver)
    return build('Ledger', dict(version=1, state=value['state'], wal=None))


def accounting(source, resolver, checks, live=None):
    found = find(checks, DischargeChecks)
    if type(found.observed) is not dict or (found.committed is not None and type(found.committed) is not bytes):
        raise Refused('live proof checks did not all pass')
    source = ledger_record(source)
    live = live or live_refs(source, resolver)
    bodies = {key: read(resolver, 'root', dict(sha256=key, bytes=None), 'WorkRoot') for key in live.roots}
    wal = None
    if found.committed is not None:
        try:
            committed = commit_record(found.committed, resolver)
        except Invalid:
            raise Refused(NOT_COMMITTED) from None
        if committed.sha256 != source.source_sha256:
            raise Refused(NOT_COMMITTED)
        wal = decode_ledger(found.committed).value()['wal']
    return Accounting(source.value()['state']['roots'], live.groups, bodies, found.observed, wal)


def _corrupt_source(source, wal, resolver):
    raw = source.raw
    if type(raw) is not bytes or rule_event(wal) != 'repair-quarantine' or wal['before'] != hashlib.sha256(raw).hexdigest():
        raise Refused('raw corrupt bytes source only a quarantine repair bound to their digest')
    if wal['prior_release'] != 'forbidden':
        raise Refused('quarantine repair inherits the forbidden frontier')
    bound = dict(sha256=hashlib.sha256(raw).hexdigest(), bytes=len(raw))
    for step in wal['steps']:
        root = read(resolver, 'root', dict(sha256=step['root'], bytes=None), 'WorkRoot')
        if root['kind'] != 'quarantine' or read(resolver, 'inventory', root['inventory'], 'Inventory')['ledger'] != bound:
            raise Refused('quarantine inventory does not preserve the raw corrupt ledger')


def _route_source(source, intent, resolver, checks):
    old, new, wal = source.value()['state'], intent.value()['state'], intent.value()['wal']
    route = event(wal)
    checked(checks, TakeoverChecks if route == 'takeover' else ActivateChecks)
    if wal['detail']['verification'] != old['verification'] or new['roots'] != old['roots']:
        raise Refused('increase keeps the source proof and unresolved roots')
    fresh_proof(old, resolver, resume=True)
    if route == 'takeover':
        if (old['owner'], old['phase'], old['release'], old['holds']['kind']) != ('unowned', 'verified', 'forbidden', 'held'):
            raise Refused('takeover needs a verified unowned held source')
        if [step['before'] for step in wal['steps']] != [old['holds']['marker'], old['holds']['canonical']]:
            raise Refused('takeover must bind the observed source pins')
        return
    admission = old['admission']
    if (old['phase'], old['release']) != ('open', 'operator') or admission['authority']['kind'] != 'resume':
        raise Refused('activate needs a completed admitted operator source')
    if (new['admission'], new['stability'], new['holds']) != (admission, old['stability'], old['holds']):
        raise Refused('activate carries admission, stability and holds')


def check_rules(source, intent, resolver, checks=None, stage=()):
    intent = ledger_record(intent)
    resolver = _Overlay(resolver, stage) if stage else resolver
    source_rules(source, intent, resolver, checks, intent_rules(intent, resolver))
    return intent


def validate_publish(source, intent, resolver, checks=None, stage=()):
    intent = ledger_record(intent)
    if intent.value()['wal'] is None or intent.value()['wal']['next'] != 0:
        raise Refused('a published intent starts at its first step')
    return _published(check_rules(source, intent, resolver, checks, stage), stage)
