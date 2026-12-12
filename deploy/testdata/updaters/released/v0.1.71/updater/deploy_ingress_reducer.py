from dataclasses import dataclass

from .deploy_ingress_closure import live_refs
from .deploy_ingress_codec import Invalid, Record, build, decode_ledger, digest
from .deploy_ingress_enablement import EnablementChecks
from .deploy_ingress_mode import FORWARD, INVERSE, objects
from .deploy_ingress_checks import EvidenceEntryChecks, EvidenceExitChecks, JournalTransferChecks, PhaseOneChecks, RetryChecks
from .deploy_ingress_issued import _checkpoint, _committed
from .deploy_ingress_rules import (ActivateChecks, Checkpoint, Committed, CorruptSource, DischargeChecks, InitializationChecks,
                                   PublishedIntent, RepairLedgerChecks, Step, TakeoverChecks, accounting, authorize, check_rules,
                                   commit_record, committed_release, effective_release, fresh_proof, intent_rules, issued,
                                   ledger_record, validate_publish)
from .deploy_ingress_schema import RELEASE_ORDER, Refused


__all__ = ['RELEASE_ORDER', 'EvidenceEntryChecks', 'EvidenceExitChecks', 'ActivateChecks', 'Checkpoint', 'Committed',
           'CorruptSource', 'DischargeChecks', 'EnablementChecks', 'Fence', 'InitializationChecks', 'JournalTransferChecks', 'PhaseOneChecks',
           'PublishedIntent', 'RepairLedgerChecks', 'RetryChecks', 'Step', 'TakeoverChecks', 'check_checkpoint', 'classify_failure',
           'committed_release', 'effective_release', 'fresh_proof', 'issued', 'validate_publish', 'supersede', 'phase_one_close',
           'initial_close', 'enablement_close', 'advance', 'commit', 'authorized_step', 'check_increase', 'compensation_intent',
           'discharge']


def _links(holds, observed):
    if type(observed) is not dict or set(observed) != {'marker', 'canonical'} or type(holds) is not dict:
        raise Invalid('observed hold pins')
    return [dict(kind='link-hold', target=name, before=observed[name], after=holds.get(name)) for name in ('marker', 'canonical')]


@dataclass(frozen=True)
class Fence:
    reason: str


def _close_value(current, resolver, change, wal_id, cause, holds, observed, episode_id=None):
    value = current.value()
    stability = value['state']['stability']
    if episode_id is not None and stability is not None and stability['kind'] == 'stable':
        change = dict(change, episode=dict(id=episode_id, attempts=0, known=True))
    if change['blocked'] == 'budget' and value['state']['blocked'] != 'budget':
        change = dict(change, episode=dict(value['state']['episode'], attempts=3))
    live = live_refs(current, resolver)
    roots, stage = set(live.roots), ()
    if FORWARD in roots:
        if INVERSE not in roots:
            stage = tuple(objects()[name] for name in ('verify', 'activate', 'inverse'))
        roots.add(INVERSE)
    successor = dict(value['state'], phase='blocked' if change['blocked'] else 'held', admission=None, stability=None,
                     verification=None, roots=sorted(roots), holds=holds, **change)
    wal = dict(id=wal_id, kind='close', before=current.source_sha256, after=digest(successor), prior_release=committed_release(current),
               detail=dict(cause=cause), steps=_links(holds, observed), next=0,
               retain=dict(roots=[], objects=list(live.saved), pins=list(live.pins)))
    return build('Ledger', dict(version=1, state=successor, wal=wal)), stage


def supersede(current_raw, resolver, *, generation, transaction, wal_id, cause, owner, holds, observed, refusal=None,
              release=None, blocked=None, episode_id=None, checks=None):
    if release is not None and release not in RELEASE_ORDER:
        raise Invalid('unknown release policy')
    current = decode_ledger(current_raw)
    state = current.value()['state']
    policy = min(effective_release(current), release or 'automatic', key=RELEASE_ORDER.__getitem__)
    owner = 'unowned' if policy == 'forbidden' else owner
    record, stage = _close_value(current, resolver, dict(generation=generation, transaction=transaction, owner=owner, release=policy,
                                                         blocked=state['blocked'] or blocked, refusal=refusal),
                                 wal_id, cause, holds, observed, episode_id)
    return validate_publish(current, record, resolver, checks, stage)


def phase_one_close(current_raw, resolver, *, generation, transaction, wal_id, holds, observed, checks, episode_id=None):
    current = decode_ledger(current_raw)
    record, stage = _close_value(current, resolver, dict(generation=generation, transaction=transaction, owner='unowned',
                                                         release='forbidden', blocked=None, refusal=None),
                                 wal_id, 'assertion', holds, observed, episode_id)
    return validate_publish(current, record, resolver, checks, stage)


def _initial(state, wal_id, detail, observed):
    if type(state) is not dict:
        raise Invalid('initial close needs a state')
    wal = dict(id=wal_id, kind='close', before=None, after=digest(state), prior_release='forbidden', detail=detail,
               steps=_links(state.get('holds'), observed), next=0, retain=dict(roots=[], objects=[], pins=[]))
    return build('Ledger', dict(version=1, state=state, wal=wal))


def initial_close(state, resolver, *, wal_id, cause, observed, checks):
    return validate_publish(None, _initial(state, wal_id, dict(cause=cause), observed), resolver, checks)


def enablement_close(state, resolver, *, wal_id, observed, checks):
    claim = getattr(checks, 'claim', None)
    nonce = claim.value()['nonce'] if type(claim) is Record and claim.kind == 'EnableClaim' else '0' * 64
    return validate_publish(None, _initial(state, wal_id, dict(cause='enablement', claim=nonce), observed), resolver, checks)


def authorized_step(current, resolver):
    current = ledger_record(current)
    live = intent_rules(current, resolver)
    value = current.value()
    if value['wal']['next'] >= len(value['wal']['steps']):
        raise Refused('cursor already complete')
    return authorize(value, resolver, value['wal']['next'], live)


def advance(current_raw, resolver):
    current = decode_ledger(current_raw)
    if current.raw != current_raw:
        raise Refused('advance needs canonical pending bytes')
    authorized_step(current, resolver)
    value = current.value()
    value['wal']['next'] += 1
    return _checkpoint(build('Ledger', value), current_raw)


def commit(pending_raw, resolver):
    return _committed(commit_record(pending_raw, resolver), pending_raw)


def check_checkpoint(disk_raw, proposed_raw):
    disk = decode_ledger(disk_raw)
    value = disk.value()
    if disk.raw != disk_raw or value['wal'] is None or value['wal']['next'] >= len(value['wal']['steps']):
        raise Refused('checkpoint needs canonical pending bytes with steps left')
    value['wal']['next'] += 1
    expected = build('Ledger', value)
    if proposed_raw != expected.raw:
        raise Refused('checkpoint changes only wal.next by one')
    return expected


def classify_failure(pending_raw, resolver, *, generation, transaction, wal_id, holds, observed, episode_id=None):
    pending = decode_ledger(pending_raw)
    if pending.value()['wal'] is None:
        raise Refused('only a pending intent can fail its commit')
    try:
        live_refs(pending, resolver)
    except Invalid as error:
        return Fence(str(error) or 'invalid closure')
    try:
        return supersede(pending_raw, resolver, generation=generation, transaction=transaction, wal_id=wal_id, cause='assertion',
                         owner='unowned', holds=holds, observed=observed, release='forbidden', blocked='manual',
                         episode_id=episode_id)
    except Refused:
        raise
    except Invalid as error:
        return Fence(str(error) or 'superseding ledger out of bounds')


def check_increase(source, intent, resolver, checks):
    intent = ledger_record(intent)
    wal = intent.value()['wal']
    if wal is None or wal['kind'] != 'transfer' or wal['detail']['route'] not in ('takeover', 'activate'):
        raise Refused('not an increase route')
    check_rules(source, intent, resolver, checks)


def compensation_intent(current_raw, resolver, *, wal_id):
    current = decode_ledger(current_raw)
    state = current.value()['state']
    wal = dict(id=wal_id, kind='repair', before=current.source_sha256, after=digest(state), prior_release=committed_release(current),
               detail=dict(action='reconcile'), steps=[dict(kind='work', root=INVERSE, effect=0)], next=0,
               retain=dict(roots=[], objects=[], pins=[]))
    return validate_publish(current, build('Ledger', dict(version=1, state=state, wal=wal)), resolver)


def discharge(current_raw, resolver, *, wal_id, observed, committed=None):
    current = decode_ledger(current_raw)
    value = current.value()
    if value['wal'] is not None:
        raise Refused('discharge needs a committed ledger')
    checks = DischargeChecks(observed=observed, committed=committed)
    roots = sorted(accounting(current, resolver, checks).greatest())
    if not roots:
        return None
    state = dict(value['state'], roots=sorted(set(value['state']['roots']) - set(roots)))
    wal = dict(id=wal_id, kind='discharge', before=current.source_sha256, after=digest(state), prior_release=committed_release(current),
               detail=dict(roots=roots), steps=[], next=0, retain=dict(roots=roots, objects=[], pins=[]))
    return validate_publish(current, build('Ledger', dict(version=1, state=state, wal=wal)), resolver, checks)
