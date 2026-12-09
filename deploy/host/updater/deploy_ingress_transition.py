from dataclasses import dataclass
from typing import Callable

from .deploy_ingress_checks import (ActivateChecks, EvidenceEntryChecks, EvidenceExitChecks, InitializationChecks, JournalTransferChecks,
                                    PhaseOneChecks, RepairLedgerChecks, RetryChecks, TakeoverChecks, checked, find)
from .deploy_ingress_enablement import EnablementChecks, check_enablement
from .deploy_ingress_relations import relation
from .deploy_ingress_schema import RELEASE_ORDER, Refused
from .deploy_ingress_table import BLOCKER_ENTRIES, BLOCKER_EXITS, EVENTS, FIELDS, rule_event


CHECKS = {'InitializationChecks': InitializationChecks, 'RetryChecks': RetryChecks, 'TakeoverChecks': TakeoverChecks,
          'ActivateChecks': ActivateChecks, 'RepairLedgerChecks': RepairLedgerChecks, 'EnablementChecks': EnablementChecks,
          'JournalTransferChecks': JournalTransferChecks}
ROUTE_RELEASE = {'takeover': 'operator', 'activate': 'automatic'}


@dataclass(frozen=True)
class Context:
    kind: str
    checks: object
    effective: str = None
    quarantined: bool = False
    intent_fails: Callable = None
    live_roots: frozenset = frozenset()
    target_changed: bool = False
    opens_journal: bool = False


def _refuse(field):
    raise Refused('%s does not follow the transition table' % field)


def _owner_class(owner):
    return 'unowned' if owner == 'unowned' else 'owned'


def _source(name, row, old, new, ctx):
    if ctx.kind not in row['source']:
        raise Refused('%s cannot publish from a %s source' % (name, ctx.kind))
    key = None if old is None else old['phase']
    if key not in row['phase'] or new['phase'] not in row['phase'][key]:
        _refuse('phase')
    if old is None:
        return
    if row['owner_class'] != 'any' and _owner_class(old['owner']) != row['owner_class']:
        _refuse('source owner')
    if old['blocked'] not in row['from_blocked']:
        _refuse('source blocker')
    admission = None if old['admission'] is None else old['admission']['kind']
    if row['from_admission'] is not None and admission not in row['from_admission']:
        _refuse('source admission')
    if row['attempts'] is not None and old['episode']['attempts'] != row['attempts']:
        _refuse('source budget')


def _generation(rule, name, old, new, wal, ctx):
    if old is None:
        return
    same = (new['generation'], new['transaction']) == (old['generation'], old['transaction'])
    fresh = new['generation'] != old['generation'] and new['transaction'] != old['transaction']
    if not (fresh if rule == 'mint' else same):
        raise Refused('generation does not follow the generation rule')


def _release(rule, name, old, new, wal, ctx):
    if rule == 'journal-release':
        limit = ctx.effective if ctx.target_changed else min(ctx.effective, 'operator', key=RELEASE_ORDER.__getitem__)
        if new['release'] != limit if ctx.target_changed else RELEASE_ORDER[new['release']] > RELEASE_ORDER[limit]:
            raise Refused('journal transfer release does not follow the serving-target rule')
        return
    if rule == 'grant':
        check_enablement(new, wal, find(ctx.checks, EnablementChecks))
        return
    ok = dict(cap=lambda: RELEASE_ORDER[new['release']] <= RELEASE_ORDER[ctx.effective], kept=lambda: new['release'] == old['release'],
              forbidden=lambda: new['release'] == 'forbidden', route=lambda: new['release'] == ROUTE_RELEASE[name])[rule]()
    if not ok:
        raise Refused('policy may only keep or tighten the effective release')


def _landing(name, new):
    if name == 'close' and new['phase'] == 'held' and new['owner'] == 'unowned':
        return 'phase-one'
    if name == 'retry' and new['phase'] == 'held':
        return 'retry'
    if name == 'journal' and new['phase'] in ('held', 'verified'):
        return 'journal'
    return None


def _exit(name, old, new, ctx):
    if ctx.kind != 'committed':
        raise Refused('a blocker leaves only from a committed ledger')
    rows = BLOCKER_EXITS.get((old['blocked'], _owner_class(old['owner']))) or BLOCKER_EXITS.get((old['blocked'], 'any')) or ()
    row = next((item for item in rows if item[0] == _landing(name, new)), None)
    if row is None or new['blocked'] is not None:
        raise Refused('a blocker leaves only through its named exit')
    if row[1] == 'target-changing' and not (old['episode']['known'] and ctx.target_changed):
        raise Refused('budget leaves by transfer only for known history and a new serving target')
    if row[1] in ('phase-one', 'no-quarantine'):
        checked(ctx.checks, PhaseOneChecks)
    if row[1] == 'no-quarantine' and ctx.quarantined:
        raise Refused('every quarantined root must be discharged first')
    if row[1] == 'local-files':
        checked(ctx.checks, EvidenceExitChecks)
        if old['roots']:
            raise Refused('discharge every root before leaving this blocker')


def _entry(name, new, ctx):
    guard = BLOCKER_ENTRIES.get((name, new['blocked']))
    if guard is None:
        raise Refused('this event cannot enter that blocker')
    if guard == 'exhausted' and new['episode']['attempts'] != 3:
        raise Refused('budget blocks only an exhausted episode')
    if guard == 'deterministic-cause':
        checked(ctx.checks, EvidenceEntryChecks)
    if guard == 'commit-failure' and not (ctx.kind == 'pending' and (new['owner'], new['release']) == ('unowned', 'forbidden')
                                          and ctx.intent_fails()):
        raise Refused('manual entry needs an unowned forbidden close over a failing pending intent')
    if guard == 'corrupt-source' and ctx.kind != 'corrupt':
        raise Refused('quarantine entry needs raw corrupt bytes')


def _blocked(rule, name, old, new, wal, ctx):
    before = None if old is None else old['blocked']
    after = new['blocked']
    if rule == 'kept':
        if after != before:
            _refuse('blocked')
    elif rule == 'none':
        if after is not None:
            _refuse('blocked')
        if before is not None:
            _exit(name, old, new, ctx)
    elif rule == 'close':
        if before is None:
            if after is not None:
                _entry(name, new, ctx)
        elif after is None:
            _exit(name, old, new, ctx)
        elif after != before:
            raise Refused('a close keeps an existing blocker')
    elif rule in ('manual', 'quarantine'):
        if after != rule:
            _refuse('blocked')
        if before is None:
            _entry(name, new, ctx)
    elif rule == 'initial' and after is not None:
        _entry(name, new, ctx)


def _episode(rule, name, old, new, wal, ctx):
    after = new['episode']
    if rule == 'initial':
        if after['known'] and after['attempts'] != 0:
            raise Refused('first initialization starts a new episode')
        return
    if rule == 'close':
        stable = ctx.kind == 'committed' and old['stability'] is not None and old['stability']['kind'] == 'stable'
        rule = 'spent' if new['blocked'] == 'budget' and old['blocked'] != 'budget' else 'new' if stable else 'kept'
    if rule == 'journal':
        rule = 'new' if old['episode']['known'] and ctx.target_changed else 'kept'
    before = None if old is None else old['episode']
    expected = {'kept': lambda: before, 'plus-one': lambda: dict(before, attempts=before['attempts'] + 1),
                'spent': lambda: dict(before, attempts=3),
                'new': lambda: dict(after, attempts=0, known=True), 'new-unknown': lambda: dict(after, attempts=3, known=False)}[rule]()
    if after != expected or (rule.startswith('new') and before is not None and after['id'] == before['id']):
        raise Refused('episode does not follow the episode table')


def _forward(before, after):
    if after is None:
        return False
    if before is None:
        return after['kind'] == 'observed'
    return (before['kind'], after['kind']) == ('observed', 'stable') and all(
        after[key] == before[key] for key in ('boot', 'invocation', 'first_ms'))


def _stability(rule, name, old, new, wal, ctx):
    after = new['stability']
    ok = dict(null=lambda: after is None, kept=lambda: after == old['stability'],
              forward=lambda: _forward(old['stability'], after))[rule]()
    if not ok:
        _refuse('stability')


RULES = dict(generation=_generation, owner=relation('owner'), release=_release, phase=lambda *args: None, blocked=_blocked,
             episode=_episode, stability=_stability, holds=relation('holds'), verification=relation('verification'),
             refusal=relation('refusal'), admission=relation('admission'), roots=relation('roots'))


def check_transition(old, new, wal, ctx):
    name = rule_event(wal)
    row = EVENTS.get(name)
    if row is None:
        raise Refused('no transition table row for this event')
    _source(name, row, old, new, ctx)
    for field in FIELDS:
        RULES[field](row[field], name, old, new, wal, ctx)
    if row['checks'] not in (None, 'EnablementChecks'):
        checked(ctx.checks, CHECKS[row['checks']])
    if name == 'journal' and find(ctx.checks, JournalTransferChecks).route != wal['detail']['route']:
        raise Refused('journal transfer checks name another route')
    if name == 'retry' and find(ctx.checks, RetryChecks).expect_generation != old['generation']:
        raise Refused('retry needs the current generation')
