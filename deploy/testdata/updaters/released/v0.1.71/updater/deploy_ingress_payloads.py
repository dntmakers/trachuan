from .deploy_contract import parse, stored
from .deploy_ingress_deployment import snapshot_state
from .deploy_ingress_mode import ACTIVATE, VERIFY
from .deploy_ingress_schema import Refused
from .deploy_ingress_secret_rules import legacy


def _mode(data):
    if data not in (VERIFY, ACTIVATE):
        raise ValueError('invalid deploy mode')


def _receipt(data):
    stored(parse(data, 'contract receipt'), 'contract receipt')


SCHEMAS = {
    'state': snapshot_state,
    'contracts': _receipt,
    'public-secrets': lambda data: legacy('public', data),
    'portal-secrets': lambda data: legacy('portal', data),
    'connector-secrets': lambda data: legacy('connector', data),
    'deploy-mode': _mode,
}


def check_payload(alias, data):
    if alias not in SCHEMAS or type(data) is not bytes:
        raise Refused('file payload names no alias schema')
    try:
        SCHEMAS[alias](data)
    except (ValueError, TypeError, UnicodeError, RecursionError):
        raise Refused('%s payload fails its owning schema' % alias) from None
