from datetime import datetime, timezone
from pathlib import Path

from .deploy_io import atomic, canonical, decode, JSON_LIMIT, read_json_bytes
from .deploy_vault import names, retired


PARTITIONS = {
    'portal-secrets-state.json': {'auth_admin_portal_db_password', 'server_admin_owner_email'},
    'connector-secrets-state.json': {'cloudflared_tunnel_token'},
}


def _prune(data):
    if not isinstance(data, dict) or not all(isinstance(data.get(key), dict) for key in ('versions', 'pending')):
        return
    for name in retired():
        if name in data['pending']:
            raise ValueError('invalid secret state: retired secret ' + name + ' is pending')
        if name in data['versions']:
            version = data['versions'][name]
            if type(version) is not int or version < 1:
                raise ValueError('invalid secret state')
            del data['versions'][name]


def _check(filename, value):
    try:
        if not isinstance(value, dict) or set(value) != {'versions', 'pending', 'last_success_at', 'held'}:
            raise ValueError('secret state fields')
        allowed = PARTITIONS.get(filename, set(names()) - set().union(*PARTITIONS.values()) - {'auth_runtime_db_password'})
        for key in ('versions', 'pending'):
            if not isinstance(value[key], dict) or not set(value[key]).issubset(allowed):
                raise ValueError('secret state names')
            if any(type(version) is not int or version < 1 for version in value[key].values()):
                raise ValueError('secret state version')
        if type(value['held']) is not bool:
            raise ValueError('secret state hold')
        if value['last_success_at'] is not None:
            timestamp = datetime.fromisoformat(value['last_success_at'].replace('Z', '+00:00'))
            if timestamp.utcoffset() != timezone.utc.utcoffset(timestamp):
                raise ValueError('secret state timestamp')
    except (ValueError, KeyError, TypeError, AttributeError) as error:
        raise ValueError('invalid secret state') from error


def loaded(filename, raw):
    data = dict(versions={}, pending={}, last_success_at=None, held=False) if raw is None else decode(raw, 'secrets state')
    _prune(data)
    _check(filename, data)
    return data


class SecretsState:
    def __init__(self, path):
        self.path = Path(path)
        try:
            raw = read_json_bytes(self.path, 'secrets state')
        except FileNotFoundError:
            raw = None
        self.data = loaded(self.path.name, raw)

    def validate(self):
        _check(self.path.name, self.data)

    def save(self):
        self.validate()
        raw = canonical(self.data) + b'\n'
        if len(raw) > JSON_LIMIT:
            raise ValueError('secrets state too large')
        atomic(self.path, raw, 0o600)


def raw_pending(path):
    try:
        return bool(SecretsState(path).data['pending'])
    except (OSError, ValueError):
        return True
