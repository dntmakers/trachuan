from .deploy_ingress_mode import FORWARD, INVERSE
from .deploy_ingress_schema import Refused
from .deploy_ingress_table import ADMISSION_KEPT, CLOSE_OWNERS, derived_scope


ROUTE_OWNERS = {'takeover': ('bootstrap', 'activation'), 'activate': ('steady',)}


def _close_owner(name, old, new, wal, ctx):
    if new['release'] == 'forbidden':
        return new['owner'] == 'unowned'
    return new['owner'] == old['owner'] or (new['owner'] in CLOSE_OWNERS and (
        new['owner'] != 'steady' or (wal['detail']['cause'] == 'steady' and old['phase'] == 'open' and ctx.kind == 'committed')))


def _links(wal):
    found = {step['target']: step['after'] for step in wal['steps'] if step['kind'] == 'link-hold'}
    return dict(kind='held', marker=found.get('marker'), canonical=found.get('canonical'))


def _step_roots(wal):
    return {step['root'] for step in wal['steps'] if step['kind'] in ('work', 'quarantine')}


OWNER = {
    'kept': lambda name, old, new, wal, ctx: new['owner'] == old['owner'],
    'unowned': lambda name, old, new, wal, ctx: new['owner'] == 'unowned',
    'activation': lambda name, old, new, wal, ctx: new['owner'] == 'activation',
    'route': lambda name, old, new, wal, ctx: new['owner'] in ROUTE_OWNERS[name],
    'close-owner': _close_owner,
    'journal-owner': lambda name, old, new, wal, ctx: new['owner'] == old['owner'] or (
        (old['owner'], new['owner']) == ('steady', 'activation') and ctx.opens_journal),
}
HOLDS = {
    'kept': lambda name, old, new, wal, ctx: new['holds'] == old['holds'],
    'none': lambda name, old, new, wal, ctx: new['holds'] == dict(kind='none'),
    'links': lambda name, old, new, wal, ctx: new['holds'] == _links(wal),
    'clearing': lambda name, old, new, wal, ctx: old['holds']['kind'] == 'held' and new['holds'] == dict(
        kind='cleared', marker=old['holds']['marker'], canonical=old['holds']['canonical'], clearing=wal['steps'][0]['after']),
    'kept-or-none': lambda name, old, new, wal, ctx: new['holds'] in (old['holds'], dict(kind='none')),
}
VERIFICATION = {
    'kept': lambda name, old, new, wal, ctx: new['verification'] == old['verification'],
    'null': lambda name, old, new, wal, ctx: new['verification'] is None,
    'fresh': lambda name, old, new, wal, ctx: new['verification'] is not None and new['verification'] != old['verification'],
    'journal': lambda name, old, new, wal, ctx: (new['verification'] is None if new['phase'] == 'held'
                                                 else new['verification'] not in (None, old['verification'])),
    'rebound': lambda name, old, new, wal, ctx: new['verification'] is not None and new['verification'] != old['verification'],
}
REFUSAL = {
    'kept': lambda name, old, new, wal, ctx: new['refusal'] == old['refusal'],
    'null': lambda name, old, new, wal, ctx: new['refusal'] is None,
    'close-refusal': lambda name, old, new, wal, ctx: new['refusal'] in (None, old['refusal']) or new['owner'] == 'contract-refusal',
}


def _reserve(name, old, new, wal, ctx):
    after = new['admission']
    if new['release'] == 'forbidden' or after is None or (after['authority']['kind'] == 'automatic' and new['release'] != 'automatic'):
        return False
    return (after['kind'] == 'reserved' and after['attempt'] == new['episode']['attempts']
            and after['authority'] == wal['detail']['authority'] and after['scope'] == derived_scope(new['owner'], after['authority']))


def _carried(kind):
    def relation(name, old, new, wal, ctx):
        before, after = old['admission'], new['admission']
        return after is not None and after['kind'] == kind and all(after[key] == before[key] for key in ADMISSION_KEPT[name])
    return relation


ADMISSION = {
    'kept': lambda name, old, new, wal, ctx: new['admission'] == old['admission'],
    'null': lambda name, old, new, wal, ctx: new['admission'] is None,
    'reserve': _reserve,
    'bind': _carried('bound'),
    'admit': _carried('admitted'),
}


def _closure(name, old, new, wal, ctx):
    roots = set(ctx.live_roots) | ({INVERSE} if FORWARD in ctx.live_roots else set())
    return set(new['roots']) == roots


ROOTS = {
    'kept': lambda name, old, new, wal, ctx: new['roots'] == old['roots'],
    'empty': lambda name, old, new, wal, ctx: new['roots'] == [],
    'steps': lambda name, old, new, wal, ctx: set(new['roots']) == _step_roots(wal),
    'closure': _closure,
    'staged': lambda name, old, new, wal, ctx: set(new['roots']) == set(old['roots']) | _step_roots(wal),
    'discharge': lambda name, old, new, wal, ctx: set(new['roots']) == set(old['roots']) - set(wal['detail']['roots']),
}
RELATIONS = dict(owner=OWNER, holds=HOLDS, verification=VERIFICATION, refusal=REFUSAL, admission=ADMISSION, roots=ROOTS)


def relation(field):
    table = RELATIONS[field]

    def check(rule, name, old, new, wal, ctx):
        if not table[rule](name, old, new, wal, ctx):
            raise Refused('%s does not follow the transition table' % field)
    return check
