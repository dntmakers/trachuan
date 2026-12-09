import copy
import itertools
import json

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from . import deploy_ingress_table as table
from .deploy_ingress_mode import FORWARD
from .ingress_reducer_test import Routes
from .ingress_vectors import (ADMITTED, BOOT, CLEARED, HELD, INVOCATION, PIN_C2, PIN_M2, PIN_X, RESERVED, deployment, digest, fixture, h,
                             proof, state)


ORDER = reducer.RELEASE_ORDER
LEVELS = ('forbidden', 'operator', 'automatic')
OWNERS = ('steady', 'unowned', 'bootstrap', 'activation', 'public-secret', 'contract-refusal')
PHASE_ONE = reducer.PhaseOneChecks(True, True)
LOCAL = reducer.EvidenceExitChecks(True, True, True)
OBSERVATION = dict(kind='observed', boot=BOOT, invocation=INVOCATION, first_ms='0')
STABLE = dict(OBSERVATION, kind='stable', last_ms='300000')
BOUND = fixture('ledger-wal-bind')['state']['admission']
CLEAR_OWNED = fixture('ledger-wal-clear-owned')['wal']['steps']
CLEAR_MANUAL = fixture('ledger-wal-clear-manual')['wal']['steps']
NO_PINS = dict(marker=None, canonical=None)
NONE = dict(kind='none')
ADMISSIONS = {'held': (None,), 'verified': (None, 'reserved'), 'open-pending': ('reserved',), 'opening': ('reserved', 'bound'),
              'open': ('admitted',), 'blocked': (None,)}
HOLDS = {'held': (HELD,), 'verified': (HELD,), 'blocked': (HELD, NONE), 'open-pending': (CLEARED,), 'opening': (CLEARED,),
         'open': (NONE, CLEARED)}
PENDING = {'held': ('close', 'repair', 'journal', 'discharge'), 'blocked': ('close', 'manual', 'repair', 'discharge'),
           'verified': ('verify', 'reserve', 'takeover', 'journal'), 'open-pending': ('owned',), 'opening': ('launch', 'bind'),
           'open': ('health', 'admit', 'activate')}
RESUME = dict(kind='resume', verification=h('verification'))


def links(holds, observed):
    return [dict(kind='link-hold', target=name, before=observed[name], after=holds[name]) for name in ('marker', 'canonical')]


def releases(owner):
    return {'unowned': ('forbidden',), 'bootstrap': ('operator',)}.get(owner, ('operator', 'automatic'))


def admission(kind, attempts, owner, authority, base=None):
    if kind is None:
        return None
    value = dict(copy.deepcopy(dict(reserved=RESERVED, bound=BOUND, admitted=ADMITTED)[kind]), attempt=attempts, authority=authority)
    for key in ('boot', 'attempt', 'authority', 'controller', 'invocation', 'scope'):
        if base is not None and key in base and key in value:
            value[key] = copy.deepcopy(base[key])
    if base is None:
        value['scope'] = table.derived_scope(owner, value['authority']) or 'all-clear'
    return value


def succ(old, **changes):
    value = copy.deepcopy(old)
    value.update(copy.deepcopy(changes))
    return value


def exit_allowed(old, quarantined):
    if old['blocked'] is None:
        return True
    key = (old['blocked'], 'unowned' if old['owner'] == 'unowned' else 'owned')
    rows = table.BLOCKER_EXITS.get(key) or table.BLOCKER_EXITS.get((old['blocked'], 'any'))
    found = dict(rows).get('phase-one')
    return found is not None and (found != 'local-files' or not old['roots']) and (found != 'no-quarantine' or not quarantined)


class Env:
    def __init__(self):
        self.routes = Routes()
        r = self.r = self.routes.r
        r.add_pins(PIN_X, PIN_C2, PIN_M2)
        world = self.routes.world
        self.root, self.other_root, self.quarantine = world.roots[1], world.roots[2], world.quarantine
        self.snapshot = self.routes.snapshot
        self.proof = r.put(proof(r, self.snapshot))
        self.other_proof = r.put(proof(r, self.snapshot, nonce=h('other-proof')))
        self.stale_proof = r.put(proof(r, self.snapshot, generation=h('stale')))
        self.refusal = world.refusal
        self.moved = r.put(deployment(h('moved-image'), bundle=h('bundle')))
        self.opening = r.put(deployment(h('admitted-image'), bundle=h('bundle'), journal=dict(
            target=h('moved-image'), previous=h('admitted-image'), baseline=1, restart_postgres=False, status='started',
            step='activating', authorization=None)))
        self.verify_proof = r.put(proof(r, self.snapshot, nonce=h('bootstrap'), purpose='bootstrap', mode='verify', history='new-baseline'))
        self.landing_proof = r.put(proof(r, self.moved, generation=h('jg'), transaction=h('jt')))
        self.state_roots = {target['sha256']: r.root(dict(version=1, kind='work', effects=[
            dict(kind='file', target='state', before=self.snapshot, after=target)])) for target in (self.snapshot, self.moved, self.opening)}

    def states(self):
        for phase, owner, (attempts, known) in itertools.product(table.PHASES, OWNERS, ((0, True), (3, True), (3, False))):
            for release, blocked, holds, kind, authority, stability, roots in itertools.product(
                    releases(owner), table.BLOCKERS if phase == 'blocked' else (None,), HOLDS[phase], ADMISSIONS[phase],
                    (dict(kind='automatic'), RESUME), (None, OBSERVATION, STABLE) if phase == 'open' else (None,),
                    ([],) if phase == 'open' else ([], [self.root], [self.quarantine])):
                if phase == 'blocked' and owner not in ('steady', 'unowned', 'activation'):
                    continue
                if (kind is None and authority != RESUME) or kind is not None:
                    yield succ(state('held', owner), phase=phase, release=release, blocked=blocked, holds=holds, stability=stability,
                               roots=roots, episode=dict(id='c' * 64, attempts=attempts, known=known),
                               admission=admission(kind, attempts, owner, authority),
                               verification=None if phase in ('held', 'blocked') else self.proof)

    def sources(self):
        for value in self.states():
            record = self.build(value, None)
            if record is None:
                continue
            yield record
            for kind, prior in itertools.product(PENDING[value['phase']], LEVELS):
                target = value
                if kind == 'journal':
                    target = succ(value, roots=sorted(set(value['roots']) | {self.state_roots[self.snapshot['sha256']]}))
                pending = self.build(target, self.pending(target, kind, prior))
                if pending is not None and self.closed(pending):
                    yield pending

    def closed(self, record):
        try:
            closure.live_refs(record, self.r)
        except codec.Invalid:
            return False
        return True

    def pending(self, value, kind, prior):
        shapes = dict(close=('close', dict(cause='failure'), links(HELD, NO_PINS)), verify=('verify', dict(purpose='steady'), []),
                      reserve=('reserve', dict(authority=(value['admission'] or {}).get('authority')), []),
                      owned=('clear', dict(kind='owned'), CLEAR_OWNED), launch=('launch', {}, []), bind=('bind', {}, []),
                      health=('health', {}, []), admit=('admit', {}, []), manual=('clear', dict(kind='manual'), CLEAR_MANUAL),
                      repair=('repair', dict(action='reconcile'), [dict(kind='work', root=self.root, effect=0)]),
                      discharge=('discharge', dict(roots=[self.root]), []),
                      takeover=('transfer', dict(route='takeover', source=self.snapshot, target=self.snapshot, verification=self.verify_proof),
                                [dict(kind='link-hold', target=name, before=HELD[name], after=HELD[name]) for name in ('marker', 'canonical')]),
                      activate=('transfer', dict(route='activate', source=self.snapshot, target=self.snapshot, verification=self.verify_proof),
                                [dict(kind='work', root=FORWARD, effect=0)]),
                      journal=('transfer', dict(route='recovery', source=self.snapshot, target=self.snapshot,
                                                verification=None if value['verification'] is None else self.proof),
                               [dict(kind='work', root=self.state_roots[self.snapshot['sha256']], effect=0)] + links(HELD, NO_PINS)))
        wal_kind, detail, steps = shapes[kind]
        retain = dict(roots=[self.root] if kind == 'discharge' else [], objects=[], pins=[])
        return dict(id=h('older-wal'), kind=wal_kind, before=h('older'), after=digest(value), prior_release=prior, detail=detail,
                    steps=copy.deepcopy(steps), next=0, retain=retain)

    def build(self, value, wal):
        try:
            return codec.build('Ledger', dict(version=1, state=value, wal=wal))
        except codec.Invalid:
            return None


def intent(source, new, kind, detail, steps=(), retain=None):
    wal = dict(id=h('candidate-' + kind), kind=kind, before=source.source_sha256, after=digest(new),
               prior_release=reducer.committed_release(source), detail=detail, steps=copy.deepcopy(list(steps)), next=0,
               retain=retain or dict(roots=[], objects=[], pins=[]))
    return codec.build('Ledger', dict(version=1, state=new, wal=wal))


class Builders:
    def __init__(self, env):
        self.env = env

    def body(self, key):
        return json.loads(self.env.r.data[key])

    def accounted(self, key, observed):
        return all(effect['kind'] == 'file' and observed.get(effect['target'], 'unread') in (effect['before'], effect['after'])
                   for effect in self.body(key)['effects'])

    def mutates_state(self, key):
        return any(effect['kind'] == 'file' and effect['target'] == 'state' for effect in self.body(key).get('effects', ()))

    def episode(self, old, committed):
        stable = committed and old['stability'] is not None and old['stability']['kind'] == 'stable'
        return dict(id=h('next-episode'), attempts=0, known=True) if stable else old['episode']

    def close(self, source, old, committed, exit_=False):
        eff = reducer.effective_release(source)
        owner = 'unowned' if exit_ or eff == 'forbidden' else old['owner']
        release = 'forbidden' if owner == 'unowned' else min(old['release'], eff, key=ORDER.__getitem__)
        live = closure.live_refs(source, self.env.r)
        blocked = None if exit_ else old['blocked']
        new = succ(old, generation=h('cg'), transaction=h('ct'), owner=owner, release=release, phase='blocked' if blocked else 'held',
                   blocked=blocked, admission=None, stability=None, verification=None, holds=HELD, roots=sorted(live.roots),
                   episode=self.episode(old, committed))
        retain = dict(roots=[], objects=list(live.saved), pins=list(live.pins))
        quarantined = bool(live.quarantined_objects or live.quarantined_pins)
        allowed = not exit_ or old['blocked'] is None or (committed and exit_allowed(old, quarantined))
        return new, 'close', dict(cause='failure'), links(HELD, NO_PINS), retain, (PHASE_ONE, LOCAL), allowed

    def budget(self, source, old, committed):
        new, kind, detail, steps, retain, checks, _ = self.close(source, old, committed)
        episode = new['episode'] if old['blocked'] == 'budget' else dict(old['episode'], attempts=3)
        new = succ(new, phase='blocked', blocked='budget', episode=episode)
        return new, kind, detail, steps, retain, checks, old['blocked'] in (None, 'budget')

    def phase_one(self, source, old, committed):
        return self.close(source, old, committed, exit_=True)

    def manual(self, source, old, committed):
        new = succ(old, generation=h('mg'), transaction=h('mt'), owner='unowned', release='forbidden', phase='blocked', blocked='manual',
                   holds=NONE, verification=None, admission=None, stability=None, episode=self.episode(old, committed))
        return new, 'clear', dict(kind='manual'), CLEAR_MANUAL, None, None, committed and old['blocked'] in (None, 'manual')

    def verify(self, source, old, committed):
        new = succ(old, phase='verified', blocked=None, verification=self.env.other_proof, admission=None, stability=None)
        allowed = committed and old['phase'] in ('held', 'verified') and old['admission'] is None
        return new, 'verify', dict(purpose='steady'), (), None, None, allowed

    def reserve(self, source, old, committed):
        attempts = old['episode']['attempts'] + 1
        authority = RESUME if old['release'] == 'operator' else dict(kind='automatic')
        new = succ(old, phase='verified', blocked=None, admission=admission('reserved', attempts, old['owner'], authority),
                   episode=dict(old['episode'], attempts=attempts))
        allowed = (committed and old['phase'] == 'verified' and old['admission'] is None
                   and table.derived_scope(old['owner'], authority) is not None and old['release'] != 'forbidden'
                   and (authority['kind'] == 'resume' or old['release'] == 'automatic'))
        return new, 'reserve', dict(authority=authority), (), None, None, allowed

    def owned(self, source, old, committed):
        new = succ(old, phase='open-pending', holds=CLEARED)
        allowed = committed and old['phase'] == 'verified' and (old['admission'] or {}).get('kind') == 'reserved'
        return new, 'clear', dict(kind='owned'), CLEAR_OWNED, None, None, allowed

    def launch(self, source, old, committed):
        return succ(old, phase='opening'), 'launch', {}, (), None, None, committed and old['phase'] == 'open-pending'

    def bind(self, source, old, committed):
        before = old['admission'] or {}
        new = succ(old, phase='opening', admission=admission('bound', old['episode']['attempts'], old['owner'],
                                                             before.get('authority', RESUME), before))
        allowed = committed and old['phase'] == 'opening' and before.get('kind') == 'reserved'
        return new, 'bind', {}, (), None, None, allowed

    def admit(self, source, old, committed):
        before = old['admission'] or {}
        new = succ(old, phase='open', stability=None, admission=admission('admitted', old['episode']['attempts'], old['owner'],
                                                                          before.get('authority', RESUME), before))
        allowed = committed and old['phase'] == 'opening' and before.get('kind') == 'bound'
        return new, 'admit', {}, (), None, None, allowed

    def health(self, source, old, committed):
        stability = {None: OBSERVATION, 'observed': STABLE}.get((old['stability'] or {}).get('kind'), old['stability'])
        allowed = committed and old['phase'] == 'open' and (old['stability'] or {}).get('kind') != 'stable'
        return succ(old, stability=stability), 'health', {}, (), None, None, allowed

    def retry(self, source, old, committed):
        new = succ(old, phase='held' if old['phase'] == 'blocked' else old['phase'], blocked=None, admission=None,
                   episode=dict(id=h('retry-episode'), attempts=0, known=True))
        allowed = (committed and old['phase'] in ('held', 'verified', 'blocked') and old['owner'] != 'unowned'
                   and old['blocked'] in (None, 'budget') and old['admission'] is None and old['episode']['attempts'] == 3)
        checks = reducer.RetryChecks(expect_generation=old['generation'], fresh_checks=True)
        return new, 'retry', {}, (), None, checks, allowed

    def discharge(self, source, old, committed):
        root = self.env.root
        effect = self.body(root)['effects'][0]
        observed = {effect['target']: effect['before'] if old['episode']['known'] else self.env.snapshot}
        new = succ(old, roots=sorted(set(old['roots']) - {root}))
        retain = dict(roots=[root], objects=[], pins=[])
        allowed = committed and root in old['roots'] and self.accounted(root, observed)
        return new, 'discharge', dict(roots=[root]), (), retain, reducer.DischargeChecks(observed, None), allowed

    def repair(self, source, old, committed):
        new = succ(old, roots=sorted(set(old['roots']) | {self.env.root}))
        steps = [dict(kind='work', root=self.env.root, effect=0)]
        return new, 'repair', dict(action='reconcile'), steps, None, None, committed and old['phase'] in ('held', 'blocked')

    def journal(self, source, old, committed, target=None, phase='held'):
        env = self.env
        target = target or env.snapshot
        moved = target != env.snapshot
        eff = reducer.effective_release(source)
        release = eff if moved else min(old['release'], eff, 'operator', key=ORDER.__getitem__)
        known = old['episode']['known']
        owner = 'activation' if target == env.opening and old['owner'] == 'steady' else old['owner']
        episode = dict(id=h('journal-episode'), attempts=0, known=True) if moved and known else old['episode']
        root = env.state_roots[target['sha256']]
        new = succ(old, generation=h('jg'), transaction=h('jt'), phase=phase, blocked=None, holds=HELD, admission=None, stability=None,
                   verification=env.landing_proof if phase == 'verified' else None, release=release, episode=episode, owner=owner,
                   roots=sorted(set(old['roots']) | {root}))
        steps = [dict(kind='work', root=root, effect=0)] + links(HELD, NO_PINS)
        detail = dict(route='recovery', source=env.snapshot, target=target, verification=env.proof if phase == 'verified' else None)
        budget = old['phase'] == 'blocked' and old['blocked'] == 'budget' and old['owner'] != 'unowned' and known and moved
        allowed = committed and ((old['phase'] in ('held', 'verified') and old['blocked'] is None) or budget)
        allowed = allowed and (owner != 'unowned' or release == 'forbidden') and (owner != 'activation' or release != 'forbidden')
        allowed = allowed and not any(self.mutates_state(key) for key in old['roots'])
        return new, 'transfer', detail, steps, None, reducer.JournalTransferChecks('recovery', True, True), allowed

    def journal_moved(self, source, old, committed):
        return self.journal(source, old, committed, self.env.moved)

    def journal_verified(self, source, old, committed):
        return self.journal(source, old, committed, self.env.moved, 'verified')

    def journal_open(self, source, old, committed):
        return self.journal(source, old, committed, self.env.opening)


EVENTS = ('close', 'budget', 'phase_one', 'manual', 'verify', 'reserve', 'owned', 'launch', 'bind', 'admit', 'health', 'retry', 'discharge',
          'repair', 'journal', 'journal_moved', 'journal_verified', 'journal_open')
