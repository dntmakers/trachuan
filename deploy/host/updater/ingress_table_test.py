import copy
import itertools
import json
import os
import random
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from . import deploy_ingress_rules as rules
from . import deploy_ingress_table as table
from .deploy_ingress_mode import FORWARD, INVERSE
from .ingress_table_space import (BOUND, CLEARED, EVENTS, LEVELS, LOCAL, NO_PINS, NONE, OBSERVATION, ORDER, OWNERS, PHASE_ONE, STABLE,
                                  Builders, Env, exit_allowed, intent, succ)
from .ingress_vectors import ADMITTED, BOOT, HELD, PIN_C2, PIN_M2, RESERVED, digest, h, state


ENTRY = reducer.EvidenceEntryChecks(True)
FULL = os.environ.get('INGRESS_TABLE_FULL') == '1'
SAMPLE = 12
NAMES = dict(phase_one='close', journal_moved='journal', journal_verified='journal', journal_open='journal')
SCOPE = {'steady': 'all-clear', 'activation': 'public', 'public-secret': 'public', 'contract-refusal': 'public'}
CARRIED = {'bind': ('boot', 'attempt', 'authority', 'controller', 'scope'), 'admit': ('boot', 'attempt', 'authority', 'invocation', 'scope')}


def verdict(action, *args, **kwargs):
    try:
        action(*args, **kwargs)
    except codec.Invalid:
        return False
    return True


def publish(source, value, resolver, checks):
    return reducer.validate_publish(source, codec.build('Ledger', value), resolver, checks)


def wal_links(wal):
    found = {step['target']: step['after'] for step in wal['steps'] if step['kind'] == 'link-hold'}
    return dict(kind='held', marker=found.get('marker'), canonical=found.get('canonical'))


def step_roots(wal):
    return {step['root'] for step in wal['steps'] if step['kind'] in ('work', 'quarantine')}


class Oracle:
    def __init__(self, name, row, old, wal, source, env):
        self.name, self.row, self.old, self.wal, self.env = name, row, old, wal, env
        self.committed = source.value()['wal'] is None
        self.effective = reducer.effective_release(source)
        live = closure.live_refs(source, env.r)
        self.live_roots = set(live.roots)
        self.quarantined = bool(live.quarantined_objects or live.quarantined_pins)
        self.moved = wal['kind'] == 'transfer' and wal['detail']['target'] in (env.moved, env.opening)
        self.opens = wal['kind'] == 'transfer' and wal['detail']['target'] == env.opening
        self.forward = FORWARD in self.live_roots
        self.pending_fails = not self.committed and not verdict(rules.intent_rules, source, env.r)

    def allows(self, field, new):
        return getattr(self, field)(self.row[field], self.old, new)

    def phase(self, rule, old, new):
        return new['phase'] in rule.get(old['phase'], ())

    def generation(self, rule, old, new):
        if rule == 'mint':
            return new['generation'] != old['generation'] and new['transaction'] != old['transaction']
        return (new['generation'], new['transaction']) == (old['generation'], old['transaction'])

    def owner(self, rule, old, new):
        free_close = new['owner'] == old['owner'] or new['owner'] in ('unowned', 'public-secret', 'contract-refusal') or (
            new['owner'] == 'steady' and self.committed and old['phase'] == 'open' and self.wal['detail'].get('cause') == 'steady')
        return {'kept': new['owner'] == old['owner'], 'unowned': new['owner'] == 'unowned',
                'route': new['owner'] in {'takeover': ('bootstrap', 'activation'), 'activate': ('steady',)}.get(self.name, ()),
                'close-owner': new['owner'] == 'unowned' if new['release'] == 'forbidden' else free_close,
                'journal-owner': new['owner'] == old['owner'] or (self.opens and (old['owner'], new['owner']) == ('steady', 'activation'))}[rule]

    def release(self, rule, old, new):
        if rule == 'journal-release':
            if self.moved:
                return new['release'] == self.effective
            return ORDER[new['release']] <= min(ORDER[self.effective], ORDER['operator'])
        return {'cap': ORDER[new['release']] <= ORDER[self.effective], 'kept': new['release'] == old['release'],
                'forbidden': new['release'] == 'forbidden'}[rule]

    def blocked(self, rule, old, new):
        if rule == 'kept':
            return new['blocked'] == old['blocked']
        if rule == 'none':
            return new['blocked'] is None
        if rule == 'manual':
            return new['blocked'] == 'manual'
        if old['blocked'] is not None:
            return new['blocked'] == old['blocked'] or (new['blocked'] is None and self.committed and exit_allowed(old, self.quarantined))
        failing = not self.committed and (new['owner'], new['release']) == ('unowned', 'forbidden') and self.pending_fails
        return (new['blocked'] in (None, 'capacity') or (new['blocked'] == 'budget' and new['episode']['attempts'] == 3)
                or (new['blocked'] == 'manual' and failing))

    def episode(self, rule, old, new):
        before, after = old['episode'], new['episode']
        if rule == 'close':
            stable = self.committed and (old['stability'] or {}).get('kind') == 'stable'
            rule = 'spent' if new['blocked'] == 'budget' and old['blocked'] != 'budget' else 'new' if stable else 'kept'
        if rule == 'journal':
            rule = 'new' if before['known'] and self.moved else 'kept'
        return {'kept': after == before, 'plus-one': after == dict(before, attempts=before['attempts'] + 1),
                'spent': after == dict(before, attempts=3),
                'new': after['id'] != before['id'] and (after['attempts'], after['known']) == (0, True)}[rule]

    def stability(self, rule, old, new):
        before, after = old['stability'], new['stability']
        if rule == 'forward':
            if before is None:
                return (after or {}).get('kind') == 'observed'
            return before['kind'] == 'observed' and (after or {}).get('kind') == 'stable' and all(
                after[key] == before[key] for key in ('boot', 'invocation', 'first_ms'))
        return {'null': after is None, 'kept': after == before}[rule]

    def holds(self, rule, old, new):
        clearing = dict(kind='cleared', marker=old['holds'].get('marker'), canonical=old['holds'].get('canonical'),
                        clearing=self.wal['steps'][0].get('after') if self.wal['steps'] else None)
        return {'kept': new['holds'] == old['holds'], 'none': new['holds'] == NONE, 'links': new['holds'] == wal_links(self.wal),
                'clearing': new['holds'] == clearing, 'kept-or-none': new['holds'] in (old['holds'], NONE)}[rule]

    def fresh(self, new):
        ref = new['verification']
        if ref is None or ref['sha256'] not in self.env.r.data:
            return False
        found = json.loads(self.env.r.data[ref['sha256']])
        holds = new['holds']
        if holds['kind'] == 'cleared':
            holds = dict(kind='held', marker=holds['marker'], canonical=holds['canonical'])
        admission = new['admission']
        return ((found['generation'], found['transaction']) == (new['generation'], new['transaction'])
                and (holds['kind'] != 'held' or found['holds'] == digest(holds))
                and (admission is None or admission['boot'] == found['boot'])
                and (self.name != 'journal' or found['state'] == self.wal['detail']['target']))

    def verification(self, rule, old, new):
        after = new['verification']
        base = {'kept': after == old['verification'], 'null': after is None,
                'fresh': after is not None and after != old['verification'],
                'journal': after is None if new['phase'] == 'held' else after not in (None, old['verification'])}[rule]
        proof = self.row['proof']
        required = proof == 'always' or new['phase'] == 'verified' or (proof == 'present' and after is not None)
        return base and (not required or self.fresh(new))

    def refusal(self, rule, old, new):
        return {'kept': new['refusal'] == old['refusal'], 'null': new['refusal'] is None,
                'close-refusal': new['refusal'] in (None, old['refusal']) or new['owner'] == 'contract-refusal'}[rule]

    def admission(self, rule, old, new):
        after, before = new['admission'], old['admission']
        if rule in ('kept', 'null'):
            return after == (before if rule == 'kept' else None)
        if after is None:
            return False
        if rule == 'reserve':
            scope = 'all-clear' if after['authority']['kind'] == 'resume' else SCOPE.get(new['owner'])
            carried = ORDER[new['release']] >= ORDER['operator'] and (
                after['authority']['kind'] == 'resume' or ORDER[new['release']] == ORDER['automatic'])
            return carried and (after['kind'], after['attempt'], after['authority'], after['scope'], after['boot']) == (
                'reserved', new['episode']['attempts'], self.wal['detail']['authority'], scope, BOOT)
        kind = dict(bind='bound', admit='admitted')[rule]
        return after['kind'] == kind and all(after[key] == before[key] for key in CARRIED[rule])

    def roots(self, rule, old, new):
        after = set(new['roots'])
        closure = self.live_roots | ({INVERSE} if self.forward else set())
        return {'kept': new['roots'] == old['roots'], 'closure': after == closure, 'staged': after == set(old['roots']) | step_roots(self.wal),
                'discharge': after == set(old['roots']) - set(self.wal['detail'].get('roots', ()))}[rule]


def pools(new, env, old):
    admission = new['admission']
    yield 'phase', [dict(phase=phase) for phase in table.PHASES]
    yield 'generation', [dict(generation=h('mut-g')), dict(transaction=h('mut-t')), dict(generation=old['generation']),
                         dict(transaction=old['transaction'])]
    yield 'owner', [dict(owner=owner) for owner in OWNERS]
    yield 'release', [dict(release=level) for level in LEVELS]
    yield 'blocked', [dict(blocked=reason, phase='blocked') for reason in table.BLOCKERS] + [dict(blocked=None, phase='held')]
    episode = new['episode']
    yield 'episode', [dict(episode=dict(episode, id=h('mut-e'))), dict(episode=dict(episode, known=not episode['known']))] + [
        dict(episode=dict(episode, attempts=count)) for count in range(4)]
    yield 'stability', [dict(stability=value) for value in (None, OBSERVATION, STABLE, dict(OBSERVATION, first_ms='5'),
                                                            dict(STABLE, last_ms='400000'))]
    yield 'holds', [dict(holds=value) for value in (NONE, HELD, dict(HELD, canonical=PIN_C2), dict(HELD, marker=PIN_M2), CLEARED,
                                                    dict(CLEARED, marker=PIN_M2), dict(CLEARED, canonical=PIN_C2))]
    yield 'verification', [dict(verification=value) for value in (None, env.proof, env.other_proof, env.stale_proof)]
    yield 'refusal', [dict(refusal=value) for value in (None, env.refusal)]
    changes = [dict(admission=None)] + [dict(admission=dict(base, attempt=new['episode']['attempts'] or 1))
                                        for base in (RESERVED, BOUND, ADMITTED)]
    if admission is not None:
        variants = dict(boot='9' * 32, attempt=(admission['attempt'] % 3) + 1, scope='public' if admission['scope'] == 'all-clear' else 'all-clear',
                        authority=dict(kind='resume', verification=h('verification')) if admission['authority']['kind'] == 'automatic'
                        else dict(kind='automatic'), controller=dict(pid=999, start_ticks='9'), invocation='8' * 32, job=7,
                        gate=dict(pid=998, start_ticks='8'), issued_ms='2000', expires_ms='6500')
        changes += [dict(admission=dict(admission, **{key: value})) for key, value in variants.items() if key in admission]
    yield 'admission', changes
    yield 'roots', [dict(roots=value) for value in ([], [env.root], [env.other_root], sorted({env.root, env.quarantine}),
                                                    sorted(set(new['roots']) | {env.other_root}), new['roots'][1:])]


def shared_sources(env):
    if getattr(env, 'cached_sources', None) is None:
        env.cached_sources = list(env.sources())
    return env.cached_sources


class TableShapeTest(unittest.TestCase):
    def test_unknown_proof_or_checks_value_fails_at_import(self):
        with open(table.__file__) as source:
            text = source.read()
        self.assertTrue(all(row['proof'] in table.PROOFS for row in table.EVENTS.values()))
        for old, new in (("proof='present', checks='JournalTransferChecks'", "proof='verified', checks='JournalTransferChecks'"),
                         ("checks='JournalTransferChecks'", "checks='JournalChecks'")):
            with self.subTest(change=new):
                self.assertIn(old, text)
                with self.assertRaises(ValueError):
                    exec(compile(text.replace(old, new), table.__file__, 'exec'), {})

    def test_every_row_states_every_field_with_a_named_relation(self):
        for name, row in table.EVENTS.items():
            with self.subTest(event=name):
                self.assertTrue(set(table.FIELDS) <= set(row))
                self.assertFalse({'free', 'wal', 'retain'} & {row[field] for field in table.FIELDS if field != 'phase'})
                self.assertTrue(set(row['source']) <= {'absent', 'corrupt', 'committed', 'pending'})
                self.assertTrue(all(target in table.PHASES for targets in row['phase'].values() for target in targets))
        self.assertEqual({row['source'] for row in table.EVENTS.values() if 'pending' in row['source']}, {('committed', 'pending')})


class ExhaustiveTableTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.env = Env()
        cls.builders = Builders(cls.env)
        cls.sources = shared_sources(cls.env)
        cls.cases = []
        for source in cls.sources:
            old, committed = source.value()['state'], source.value()['wal'] is None
            for name in EVENTS:
                new, kind, detail, steps, retain, checks, allowed = getattr(cls.builders, name)(source, old, committed)
                try:
                    candidate = intent(source, new, kind, detail, steps, retain)
                except codec.Invalid:
                    continue
                cls.cases.append((name, source, old, candidate, checks, allowed))

    def test_space_covers_every_dimension(self):
        states = [source.value() for source in self.sources]
        self.assertEqual({value['state']['owner'] for value in states}, set(OWNERS))
        self.assertEqual({value['state']['release'] for value in states}, set(LEVELS))
        self.assertTrue({(value['state']['phase'], value['state']['holds']['kind']) for value in states} >= {('blocked', 'none'),
                                                                                                          ('open', 'cleared')})
        self.assertTrue({(value['state']['admission'] or {}).get('authority', {}).get('kind') for value in states} >= {'automatic', 'resume'})
        pending = {(value['wal']['kind'], value['wal']['detail'].get('route') or value['wal']['detail'].get('kind'))
                   for value in states if value['wal']}
        self.assertTrue(pending >= {('close', None), ('verify', None), ('reserve', None), ('clear', 'owned'), ('clear', 'manual'),
                                    ('launch', None), ('bind', None), ('health', None), ('admit', None), ('discharge', None),
                                    ('repair', None), ('transfer', 'takeover'), ('transfer', 'activate'), ('transfer', 'recovery')},
                        pending)
        self.assertTrue(any(value['wal'] and value['wal']['prior_release'] != value['state']['release'] for value in states))
        self.assertTrue(any(self.env.quarantine in value['state']['roots'] for value in states))

    def test_verdict_equals_table_for_every_event_and_source_class(self):
        accepted = {}
        for name, source, old, candidate, checks, allowed in self.cases:
            got = verdict(reducer.validate_publish, source, candidate, self.env.r, checks)
            if got != allowed:
                self.fail((name, old, source.value()['wal'] and source.value()['wal']['kind']))
            accepted[name] = accepted.get(name, 0) + got
        self.assertEqual({name for name, count in accepted.items() if count}, set(EVENTS))

    def test_every_disallowed_field_value_is_refused(self):
        refused, judged, seen, spent = {}, set(), set(), {}
        cases = [case for case in self.cases if case[5]]
        random.Random(7).shuffle(cases)
        for name, source, old, candidate, checks, _allowed in cases:
            value = candidate.value()
            event = NAMES.get(name, table.rule_event(value['wal']))
            row = table.EVENTS[event]
            oracle = Oracle(event, row, old, value['wal'], source, self.env)
            key = (name, json.dumps(old, sort_keys=True), oracle.committed, oracle.effective, oracle.pending_fails,
                   frozenset(oracle.live_roots), oracle.quarantined)
            if key in seen:
                continue
            seen.add(key)
            for field, changes in pools(value['state'], self.env, old):
                for change in changes:
                    budget = (name, field, json.dumps(change, sort_keys=True), old['phase'], old['owner'] == 'unowned',
                              old['blocked'], oracle.committed)
                    if not FULL and spent.get(budget, 0) >= SAMPLE:
                        continue
                    mutated = succ(value['state'], **change)
                    failing = [item for item in table.FIELDS + ('phase',) if not oracle.allows(item, mutated)]
                    if mutated == value['state'] or not failing:
                        continue
                    judged.update((item, str(row[item])) for item in failing)
                    try:
                        changed = codec.build('Ledger', dict(version=1, state=mutated, wal=dict(value['wal'], after=digest(mutated))))
                    except codec.Invalid:
                        continue
                    refused[field] = refused.get(field, 0) + 1
                    spent[budget] = spent.get(budget, 0) + 1
                    if verdict(reducer.validate_publish, source, changed, self.env.r, checks):
                        self.fail((name, field, change, failing, old['phase'], old['owner'], source.value()['wal'] is not None))
            if event == 'journal':
                self.detail_mutations(source, value, checks)
        self.assertEqual(set(refused), set(table.FIELDS) | {'phase'})
        used = {(field, str(table.EVENTS[NAMES.get(name, table.rule_event(candidate.value()['wal']))][field]))
                for name, source, old, candidate, checks, allowed in self.cases if allowed for field in table.FIELDS}
        self.assertEqual(used - judged, set(), sorted(used - judged))

    def detail_mutations(self, source, value, checks):
        env = self.env
        for key in ('source', 'target'):
            for other in (env.snapshot, env.moved, env.opening):
                if other == value['wal']['detail'][key]:
                    continue
                wal = copy.deepcopy(value['wal'])
                wal['detail'][key] = other
                with self.subTest(detail=key):
                    try:
                        changed = codec.build('Ledger', dict(version=1, state=value['state'], wal=wal))
                    except codec.Invalid:
                        continue
                    self.assertFalse(verdict(reducer.validate_publish, source, changed, env.r, checks))

    def test_builders_agree_with_the_table(self):
        env = self.env
        for source in self.sources:
            old, committed = source.value()['state'], source.value()['wal'] is None
            episode_id = h('next-episode') if committed and (old['stability'] or {}).get('kind') == 'stable' else None
            kwargs = dict(generation=h('cg'), transaction=h('ct'), wal_id=h('cw'), holds=copy.deepcopy(HELD), observed=dict(NO_PINS))
            owner = 'unowned' if reducer.effective_release(source) == 'forbidden' else old['owner']
            live = closure.live_refs(source, env.r)
            quarantined = bool(live.quarantined_objects or live.quarantined_pins)
            with self.subTest(phase=old['phase'], blocked=old['blocked'], committed=committed, owner=old['owner']):
                self.assertTrue(verdict(reducer.supersede, source.raw, env.r, cause='failure', owner=owner, episode_id=episode_id, **kwargs))
                if owner == 'unowned' and old['owner'] != 'unowned':
                    landed = reducer.supersede(source.raw, env.r, cause='failure', owner=old['owner'], episode_id=episode_id, **kwargs)
                    self.assertEqual((landed.ledger.value()['state']['owner'], landed.ledger.value()['state']['release']),
                                     ('unowned', 'forbidden'))
                expected = old['blocked'] is None or (committed and exit_allowed(old, quarantined))
                self.assertEqual(verdict(reducer.phase_one_close, source.raw, env.r, checks=(PHASE_ONE, LOCAL), episode_id=episode_id,
                                         **kwargs), expected)


class SourcelessTableTest(unittest.TestCase):
    def setUp(self):
        self.env = ExhaustiveTableTest.env if hasattr(ExhaustiveTableTest, 'env') else Env()

    def test_first_initialization_targets_equal_the_table(self):
        init = reducer.InitializationChecks(True, True)
        for phase, owner, blocked, (attempts, known), checks, roots in itertools.product(
                ('held', 'verified', 'blocked'), ('unowned', 'steady', 'activation'), (None,) + table.BLOCKERS,
                ((0, True), (3, True), (3, False)), (init, (init, ENTRY), ENTRY), ([], [self.env.root])):
            value = succ(state('held', owner), phase=phase, blocked=blocked, roots=roots,
                         episode=dict(id=h('e'), attempts=attempts, known=known))
            if phase == 'verified':
                value['verification'] = self.env.proof
            expected = (owner == 'unowned' and phase == ('blocked' if blocked else 'held') and (attempts == 0) == known and not roots
                        and blocked in (None, 'evidence') and type(checks) is not reducer.EvidenceEntryChecks
                        and (blocked is None or type(checks) is tuple))
            got = verdict(reducer.initial_close, value, self.env.r, wal_id=h('i'), cause='assertion', observed=NO_PINS, checks=checks)
            with self.subTest(phase=phase, owner=owner, blocked=blocked, attempts=attempts, known=known, checks=type(checks).__name__):
                self.assertEqual(got, expected)

    def test_sourceless_rows_refuse_every_source_ledger(self):
        published = reducer.initial_close(state('held', 'unowned'), self.env.r, wal_id=h('i'), cause='assertion', observed=NO_PINS,
                                          checks=reducer.InitializationChecks(True, True))
        for source in shared_sources(self.env):
            with self.subTest(phase=source.value()['state']['phase']):
                self.assertFalse(verdict(reducer.validate_publish, source, published.ledger, self.env.r,
                                         reducer.InitializationChecks(True, True)))
                self.assertFalse(verdict(reducer.validate_publish, reducer.CorruptSource(source.raw), published.ledger, self.env.r,
                                         reducer.RepairLedgerChecks(True, True)))

    def test_route_rows_refuse_every_other_source(self):
        for route in ('takeover', 'activate'):
            _, route_intent = getattr(self.env.routes, route)()
            value = route_intent.value()
            checks = reducer.TakeoverChecks(*[True] * 5) if route == 'takeover' else reducer.ActivateChecks(*[True] * 5)
            for source in shared_sources(self.env):
                wal = dict(value['wal'], before=source.source_sha256, prior_release=reducer.committed_release(source))
                with self.subTest(route=route, phase=source.value()['state']['phase'], owner=source.value()['state']['owner']):
                    self.assertFalse(verdict(publish, source, dict(version=1, state=value['state'], wal=wal), self.env.r, checks))


if __name__ == '__main__':
    unittest.main()
