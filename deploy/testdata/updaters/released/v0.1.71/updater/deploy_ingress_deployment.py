from pathlib import Path

from .deploy_io import parse_json
from .deploy_ingress_schema import Invalid
from .deploy_state import STATE_LIMIT, State


OPEN_JOURNAL = ('started', 'recovering')


def _pairs(items):
    result = {}
    for key, value in items:
        if key in result:
            raise Invalid('duplicate deployment field')
        result[key] = value
    return result


def _reject(value):
    raise Invalid('invalid deployment number')


def snapshot_state(raw):
    if type(raw) is not bytes or not raw or len(raw) > STATE_LIMIT:
        raise Invalid('deployment snapshot bound')
    try:
        data = parse_json(raw.decode('utf-8'), object_pairs_hook=_pairs, parse_constant=_reject, parse_float=_reject)
        if type(data) is not dict or type(data.get('version')) is not int:
            raise Invalid('deployment snapshot shape')
        state = State(Path('/nonexistent/deployment-snapshot'), data).data
    except (ValueError, UnicodeError, RecursionError) as error:
        raise Invalid('invalid deployment snapshot') from error
    return state


def serving_target(raw):
    state = snapshot_state(raw)
    journal = state['journal']
    if journal is not None and journal['status'] == 'started':
        return journal['target']
    if journal is not None and journal['status'] in ('recovering', 'stopped'):
        return journal['previous']
    return state['active']


def opens_journal(source_raw, target_raw):
    before, after = snapshot_state(source_raw)['journal'], snapshot_state(target_raw)['journal']
    return (after is not None and after['status'] == 'started'
            and (before is None or before['status'] not in ('started', 'recovering', 'stopped')))


def artifacts(raw):
    state = snapshot_state(raw)
    manifests = {state['active'], *state['retained']}
    journal = state['journal']
    if journal is not None and journal['status'] in OPEN_JOURNAL:
        manifests.update((journal['target'], journal['previous']))
    bundles = set() if state['installed_bundle'] is None else {state['installed_bundle']}
    return frozenset(manifests), frozenset(bundles)
