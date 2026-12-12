from pathlib import Path

from .deploy_io import parse_json
from .deploy_ingress_edges import gate_refusal, owner_held
from .deploy_ready import line_of
from .deploy_result import Result, timestamp
from .deploy_secret_scope import IngressClosed, InstalledUnknown, consumers


PORTAL_URL = 'auth_admin_portal_database_url'
PASSWORD = 'auth_admin_portal_db_password'


def sealed(message, action, *args):
    try:
        return action(*args)
    except ValueError:
        pass
    raise ValueError(message)


KINDS = ('vault', 'private', 'withheld')


def composite_reason(kind):
    if isinstance(kind, str) and kind.startswith('private_withheld_'):
        reason = kind[17:]
        if owner_held(reason):
            return reason
    return None


class SecretsResult(Result):
    checked_at = None

    def publish(self, value):
        if value.get('status') == 'failed' and composite_reason(value.get('kind')) and self.checked_at:
            value['withheld_checked_at'] = self.checked_at
        return super().publish(value)


def stored_failure(path):
    try:
        value = parse_json(Path(path).read_bytes())
        kind = value.get('kind')
        if composite_reason(kind):
            return 'private' if value['status'] == 'failed' else None
        if kind in KINDS and value['status'] in ('failed', 'skipped'):
            return kind
        if 'kind' in value or value['status'] not in ('failed', 'skipped'):
            return None
        message = value['message']
        if 'rotation withheld' in message:
            return 'withheld'
        if value['status'] != 'failed':
            return None
        return 'private' if message.startswith(('portal: ', 'connector: ', 'release: ')) else 'vault'
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        return None


def stored_withheld(path):
    try:
        value = parse_json(Path(path).read_bytes())
        if value.get('status') == 'failed':
            return composite_reason(value.get('kind'))
    except (OSError, ValueError, TypeError, AttributeError):
        pass
    return None


def stored_checked(path):
    try:
        value = parse_json(Path(path).read_bytes())
        if value.get('status') == 'failed' and composite_reason(value.get('kind')):
            return timestamp(value.get('withheld_checked_at'))
    except (OSError, ValueError, TypeError, AttributeError):
        pass
    return None


def stored_scopes(path):
    try:
        scopes = parse_json(Path(path).read_bytes()).get('unconfigured')
    except (OSError, ValueError, AttributeError):
        return None
    return scopes if isinstance(scopes, list) and all(isinstance(scope, str) for scope in scopes) else None


def joined(*parts):
    return '; '.join(part for part in parts if part)


def settled(secrets, failures, changed=False, private_failure=False):
    withheld = secrets.withheld
    owner = withheld is not None and owner_held(withheld.reason)
    line = ('rotation withheld: ingress closed (' + withheld.reason + ')') if owner else line_of(withheld)
    kind = 'withheld' if withheld is not None else 'private'
    if owner and private_failure:
        kind = 'private_withheld_' + withheld.reason
    notes = joined(*(scope + ': not configured' for scope in secrets.unconfigured))
    if failures or (line and not owner):
        return 'failed', joined(failures, line, notes), kind
    if withheld is not None:
        return 'skipped', joined(line, notes), kind
    return ('ok' if changed else 'current'), joined('Vault secrets reconciled', notes), None


def targets(work):
    return {target for values in work.values() for target in values}


def _begin(secrets, public, intent):
    refusal = gate_refusal(secrets.host.paths) if public and intent else None
    if refusal is not None:
        raise IngressClosed(refusal)
    if intent:
        intent()
    if public:
        if intent:
            secrets.host.hold()
        secrets.host.systemctl('stop', 'caddy')


def public_work(secrets, work, intent=None):
    affected = consumers(secrets.host.paths.quadlet, targets(work))
    public = bool(work) and secrets.scope(work) == 'public'
    if work:
        _begin(secrets, public, intent)
        secrets.replace(work)
        if public:
            secrets.recreate(affected, intent is not None)
    return public


def portal_work(secrets, work, holds, intent=None, connector=True):
    affected = consumers(secrets.host.paths.quadlet, targets(work))
    public = bool(work) and secrets.scope(set(work)) == 'public'
    if work:
        _begin(secrets, public, intent)
        secrets.replace(work, lambda target: target != PORTAL_URL)
    if PASSWORD in secrets.rules['secrets'] and secrets.exists(PASSWORD):
        secrets.name, secrets.provisioning = 'provisioning', True
        sealed('portal provisioning failed', secrets.host.provision_admin_portal, secrets.host.operator_held())
        secrets.name, secrets.provisioning = 'state', False
    secrets.replace(work, lambda target: target == PORTAL_URL)
    if public:
        secrets.recreate(affected, intent is not None)
    if not connector:
        return public, None, False
    clearing = bool(work) or holds.marker('portal-secret') is not None
    if clearing and secrets.host.connector_rendered():
        secrets.host.stop_connector()
    if not clearing:
        return public, None, False
    try:
        return (public,) + secrets.verify_connector(holds)
    except InstalledUnknown:
        return public, None, False


def connector_work(secrets, work, holds, rendered, intent=None):
    if work:
        if intent:
            intent()
        if rendered:
            secrets.host.stop_connector()
        secrets.replace(work)
    return secrets.verify_connector(holds)
