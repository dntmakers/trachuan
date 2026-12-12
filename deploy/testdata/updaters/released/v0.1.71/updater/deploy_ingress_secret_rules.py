from .deploy_ingress_schema import Refused
from .deploy_secrets_state import loaded


FILES = {'public': 'secrets-state.json', 'portal': 'portal-secrets-state.json', 'connector': 'connector-secrets-state.json'}


def legacy(partition, raw):
    if partition not in FILES:
        raise Refused('unknown secret partition')
    try:
        return loaded(FILES[partition], raw)
    except ValueError:
        pass
    raise Refused('%s secret snapshot is not the legacy schema' % partition)


def staged(partition, raw):
    value = legacy(partition, raw)
    if not value['pending']:
        raise Refused('%s pending secret snapshot names no target' % partition)
    return value


def settled(partition, raw):
    value = legacy(partition, raw)
    if value['pending'] or value['held'] is not False or value['last_success_at'] is None:
        raise Refused('%s after secret snapshot is not a completed commit' % partition)
    return value


def snapshots(partition, before, pending, after, policy_names):
    old, work, final = legacy(partition, before), staged(partition, pending), settled(partition, after)
    if (work['versions'] != old['versions'] or not set(old['pending']) & set(policy_names) <= set(work['pending'])
            or final['versions'] != dict(work['versions'], **work['pending'])):
        raise Refused('%s secret snapshots break the before, pending and after relation' % partition)
    return old, work, final
