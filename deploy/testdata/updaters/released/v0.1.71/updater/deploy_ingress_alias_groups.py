from dataclasses import dataclass
import json

from . import deploy_ingress_mode as mode
from .deploy_ingress_codec import Invalid, canonical


MODE_EFFECTS = tuple(json.loads(mode.objects()[name])['effects'][0] for name in ('forward', 'inverse'))


@dataclass(frozen=True)
class Group:
    alias: str
    shape: str
    members: tuple
    roots: frozenset

    @property
    def head(self):
        return self.members[-1]


def alias_of(effect):
    if effect['kind'] == 'file':
        return effect['target']
    if effect['kind'] == 'secrets':
        return effect['partition'] + '-secrets'
    return None


def alias_groups(bodies):
    found = {}
    for key in sorted(bodies):
        body = bodies[key]
        if body['kind'] != 'work':
            continue
        for effect in body['effects']:
            alias = alias_of(effect)
            if alias is not None:
                members, roots = found.setdefault(alias, ({}, set()))
                members.setdefault(canonical(effect), effect)
                roots.add(key)
    return tuple(_group(alias, [members[item] for item in sorted(members)], frozenset(roots))
                 for alias, (members, roots) in sorted(found.items()))


def _group(alias, members, roots):
    if len(members) == 1:
        return Group(alias, 'single', tuple(members), roots)
    if alias == 'deploy-mode' and sorted(map(canonical, members)) == sorted(map(canonical, MODE_EFFECTS)):
        return Group(alias, 'mode', MODE_EFFECTS, roots)
    order = _chain(members)
    if order is None:
        raise Invalid('%s has more than one unresolved mutation' % alias)
    return Group(alias, 'chain', order, roots)


def _chain(members):
    if any(item['kind'] != 'secrets' for item in members):
        return None
    count = range(len(members))
    successors = [[j for j in count if members[j]['before'] == members[i]['pending']] for i in count]
    predecessors = [[i for i in count if j in successors[i]] for j in count]
    if any(len(item) > 1 for item in successors + predecessors):
        return None
    first = [index for index in count if not predecessors[index]]
    if len(first) != 1 or sum(1 for item in successors if not item) != 1:
        return None
    order, index = [first[0]], first[0]
    while successors[index] and successors[index][0] not in order:
        index = successors[index][0]
        order.append(index)
    if len(order) != len(members):
        return None
    return tuple(members[index] for index in order)
