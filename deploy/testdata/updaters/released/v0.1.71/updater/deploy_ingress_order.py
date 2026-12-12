import hashlib

from .deploy_ingress_mode import FORWARD, INVERSE
from .deploy_ingress_schema import Invalid
from .deploy_ingress_table import ADMISSION, EVENTS, event, rule_event, target_phases


MODE_PAIR = (FORWARD, INVERSE)


CLEARING = dict(bytes=9, sha256=hashlib.sha256(b'clearing\n').hexdigest())


NO_STEPS = ('reserve', 'launch', 'bind', 'admit', 'health', 'retry', 'discharge')
MINTING = tuple(name for name, item in EVENTS.items() if item['generation'] == 'mint')
EPISODE = {name: item['episode'] for name, item in EVENTS.items()}


def mints_generation(wal):
    return rule_event(wal) in MINTING


def episode_effect(wal):
    return EPISODE[rule_event(wal)]


def exempt_roots(wal):
    if wal['kind'] == 'discharge':
        return set(wal['detail']['roots'])
    if event(wal) == 'activate':
        return {wal['steps'][0]['root']}
    return set()


def unresolved_roots(wal, state):
    referenced = {step['root'] for step in wal['steps'] if step['kind'] in ('work', 'quarantine')} | set(wal['retain']['roots'])
    if not referenced - exempt_roots(wal) <= set(state['roots']):
        raise Invalid('WAL root is not an unresolved state root')


def shape(steps):
    return [(step['kind'], step.get('target')) for step in steps]


LINKS = [('link-hold', 'marker'), ('link-hold', 'canonical')]
CLEAR = [('link-hold', 'marker'), ('unlink-hold', 'canonical'), ('unlink-hold', 'marker')]


def wal_steps(wal):
    kind, steps, kinds = wal['kind'], wal['steps'], [step['kind'] for step in wal['steps']]
    if kind in NO_STEPS and steps:
        raise Invalid('unexpected steps')
    if kind == 'close' and shape(steps) != LINKS:
        raise Invalid('close order')
    if kind == 'clear' and shape(steps) != CLEAR:
        raise Invalid('clear order')
    if kind == 'verify' and any(item != 'work' for item in kinds):
        raise Invalid('verify steps')
    if kind == 'repair':
        expected = 'quarantine' if wal['detail']['action'] == 'quarantine' else 'work'
        if not steps or any(item != expected for item in kinds):
            raise Invalid('repair steps')
    if kind == 'transfer':
        route = wal['detail']['route']
        if route == 'takeover' and shape(steps) != LINKS:
            raise Invalid('takeover order')
        if route == 'activate' and (kinds != ['work'] or steps[0]['effect'] != 0):
            raise Invalid('activate order')
        if route not in ('takeover', 'activate'):
            work = len(steps) - 2
            if work < 1 or kinds[:work] != ['work'] * work or shape(steps[work:]) != LINKS:
                raise Invalid('journal transfer order')
    if kind == 'discharge':
        roots = wal['detail']['roots']
        if not roots or roots != sorted(set(roots)) or not set(roots) <= set(wal['retain']['roots']):
            raise Invalid('discharge roots')
        if len(set(roots) & set(MODE_PAIR)) == 1:
            raise Invalid('discharge never splits the activate mode pair')
    if wal['before'] is None and (kind != 'close' or wal['prior_release'] != 'forbidden'):
        raise Invalid('initialization frontier')
    if kind == 'close' and wal['detail']['cause'] == 'enablement' and wal['before'] is not None:
        raise Invalid('enablement cause only on first initialization')


def wal_target(wal, state):
    kind, steps, name = wal['kind'], wal['steps'], rule_event(wal)
    admission, holds = state['admission'], state['holds']
    if state['phase'] not in target_phases(name):
        raise Invalid('wal target phase')
    if (None if admission is None else admission['kind']) != ADMISSION.get(name):
        raise Invalid('admission changes only through its own transition')
    if kind == 'reserve' and admission['authority'] != wal['detail']['authority']:
        raise Invalid('reserved authority')
    unresolved_roots(wal, state)
    if kind == 'transfer' and wal['detail']['verification'] is None and (
            name != 'journal' or state['phase'] != 'held' or state['verification'] is not None):
        raise Invalid('transfer verification is null only for a journal landing held without a proof')
    if name == 'journal' and state['phase'] == 'held' and state['verification'] is not None:
        raise Invalid('a journal transfer landing held carries no proof')
    if wal['before'] is None:
        enablement = wal['detail']['cause'] == 'enablement'
        if enablement != (state['owner'] != 'unowned') or (enablement and state['owner'] != 'activation'):
            raise Invalid('only enablement initializes an owner, and only activation')
        if enablement and state['phase'] != 'held':
            raise Invalid('enablement creates held only')
        if enablement and any(step['before'] not in (None, step['after']) for step in steps):
            raise Invalid('enablement links only the claimed holds')
    if kind == 'close' and state['verification'] is not None:
        raise Invalid('close keeps proposed verification')
    links = [step for step in steps if step['kind'] == 'link-hold']
    if kind == 'close' or (kind == 'transfer' and wal['detail']['route'] != 'activate'):
        if holds['kind'] != 'held' or [step['after'] for step in links] != [holds['marker'], holds['canonical']]:
            raise Invalid('held target pins')
    if kind == 'transfer' and wal['detail']['route'] == 'activate' and (state['phase'] != 'open' or state['roots']):
        raise Invalid('activate target')
    if kind == 'clear':
        if {key: steps[0]['after'][key] for key in CLEARING} != CLEARING or steps[2]['before'] != steps[0]['after']:
            raise Invalid('clear links and removes one clearing marker')
        if wal['detail']['kind'] == 'owned':
            if state['phase'] != 'open-pending':
                raise Invalid('owned clear target')
            if [steps[0]['before'], steps[0]['after'], steps[1]['before'], steps[2]['before']] != [
                    holds['marker'], holds['clearing'], holds['canonical'], holds['clearing']]:
                raise Invalid('clear pins')
        elif ((state['phase'], state['owner'], state['release'], state['blocked'], holds['kind'], state['verification'])
              != ('blocked', 'unowned', 'forbidden', 'manual', 'none', None)):
            raise Invalid('manual clear target')
    if kind == 'discharge' and set(wal['detail']['roots']) & set(state['roots']):
        raise Invalid('discharged root still unresolved')
