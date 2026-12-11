from .deploy_ingress_alias_groups import alias_of
from .deploy_ingress_mode import FORWARD, INVERSE, objects_refs
from .deploy_ingress_schema import Refused


NOT_ACCOUNTED = 'discharge names a root that is not accounted for'
SIGNED_INSTALL = [('install', None), ('unit', 'reload-manager'), ('unit', 'reset-caddy')]
VERIFY = objects_refs()['verify']
PAIR = frozenset((FORWARD, INVERSE))


def _signed_install(effects):
    return [(item['kind'], item.get('action')) for item in effects] == SIGNED_INSTALL and all(
        item['gate'] == effects[0]['gate'] for item in effects)


def _completion(wal, bodies):
    if wal is None:
        return frozenset(), frozenset()
    indexes = {}
    for step in wal['steps']:
        if step['kind'] == 'work':
            indexes.setdefault(step['root'], set()).add(step['effect'])
    completed = frozenset(key for key, found in indexes.items()
                          if key in bodies and bodies[key]['kind'] == 'work' and found == set(range(len(bodies[key]['effects']))))
    signed = wal['kind'] == 'repair' and wal['detail']['action'] == 'signed-install'
    return completed, frozenset(key for key in completed if signed and _signed_install(bodies[key]['effects']))


class Accounting:
    def __init__(self, roots, groups, bodies, observed, committed_wal):
        self.roots, self.bodies, self.observed = frozenset(roots), bodies, observed
        self.groups = {group.alias: group for group in groups}
        self.completed, self.installs = _completion(committed_wal, bodies)

    def root(self, key, named):
        body = self.bodies.get(key)
        if key not in self.roots or body is None or body['kind'] != 'work' or (key in PAIR and not PAIR <= named):
            return False
        return all(self._effect(key, effect, named) for effect in body['effects'])

    def _effect(self, key, effect, named):
        alias = alias_of(effect)
        if alias is None:
            return key in self.completed or bool(self.installs & named)
        group = self.groups[alias]
        if not group.roots <= named or alias not in self.observed:
            return False
        current = self.observed[alias]
        if group.shape == 'mode':
            return current == VERIFY
        if group.shape == 'chain':
            return current == group.head['after']
        return current in (effect['before'], effect['after'])

    def check(self, named):
        named = frozenset(named)
        if not all(self.root(key, named) for key in named):
            raise Refused(NOT_ACCOUNTED)

    def greatest(self):
        named = self.roots
        while True:
            kept = frozenset(key for key in named if self.root(key, named))
            if kept == named:
                return kept
            named = kept
