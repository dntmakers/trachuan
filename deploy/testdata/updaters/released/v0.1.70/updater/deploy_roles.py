from collections import namedtuple

from . import deploy_corpus_sql, deploy_frameworks_sql


Role = namedtuple('Role', ('name', 'secret'))
ACTIVATOR = Role('activator', 'activator_db_password')
FRAMEWORKS_ACTIVATOR = Role('frameworks_activator', 'frameworks_activator_db_password')
AUTH_OWNER = Role('auth_owner', 'auth_db_password')
READER = 'corpus_reader'
SUPERUSER = 'postgres'
LEGACY, SPLIT = 'legacy', 'split'
NAMES = dict(law=deploy_corpus_sql.database, frameworks=deploy_frameworks_sql.database)


def restore_role(mode, kind):
    if not isinstance(kind, str) or kind not in NAMES:
        raise ValueError('unknown release kind')
    if mode == LEGACY:
        return ACTIVATOR
    if mode == SPLIT:
        return FRAMEWORKS_ACTIVATOR if kind == 'frameworks' else ACTIVATOR
    raise ValueError('unknown role map')


class Roles:
    def __init__(self, mode=LEGACY):
        restore_role(mode, 'law')
        self.mode = mode

    @property
    def split(self):
        return self.mode == SPLIT

    def restore(self, kind):
        return restore_role(self.mode, kind)

    def lock(self):
        return AUTH_OWNER if self.split else ACTIVATOR

    def restorers(self):
        return tuple(dict.fromkeys(self.restore(kind) for kind in NAMES))

    def database(self, kind, name):
        self.restore(kind)
        if name != SUPERUSER:
            NAMES[kind](name)
        return name

    def entrants(self, kind):
        return (self.restore(kind).name, READER, SUPERUSER) if self.split else None

    def preparer(self, kind):
        return SUPERUSER if self.split else self.restore(kind).name
