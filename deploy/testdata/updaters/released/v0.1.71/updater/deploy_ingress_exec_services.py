from dataclasses import dataclass
from typing import Callable, FrozenSet, Optional, Protocol

from .deploy_contract import LIMIT as CONTRACTS_LIMIT
from .deploy_io import JSON_LIMIT
from .deploy_state import STATE_LIMIT


SECRET_STATUSES = ('complete', 'incomplete', 'blocked')
ALIASES = ('state', 'contracts', 'public-secrets', 'portal-secrets', 'connector-secrets', 'deploy-mode')


class Foreign(ValueError):
    pass


class Superseded(ValueError):
    pass


class Stale(ValueError):
    pass


class ExecutorStop(Exception):
    reason = 'ingress executor stopped'


class ReplayPending(ExecutorStop):
    reason = 'ledger work pending outside the holds lock'


class NotRunning(Superseded):
    pass


class Blocked(ExecutorStop):
    reason = 'ledger intent blocked'


class ProbeHeld(ExecutorStop):
    reason = 'secret live checks stay incomplete after reconciliation'


@dataclass(frozen=True)
class AliasPath:
    directory: tuple
    name: str
    mode: int
    limit: int


DEPLOY = ('var', 'lib', 'trachuan-deploy')
PRODUCTION_ALIASES = {
    'state': AliasPath(DEPLOY, 'state.json', 0o600, STATE_LIMIT),
    'contracts': AliasPath(DEPLOY, 'contracts.json', 0o600, CONTRACTS_LIMIT),
    'public-secrets': AliasPath(DEPLOY, 'secrets-state.json', 0o600, JSON_LIMIT),
    'portal-secrets': AliasPath(DEPLOY, 'portal-secrets-state.json', 0o600, JSON_LIMIT),
    'connector-secrets': AliasPath(DEPLOY, 'connector-secrets-state.json', 0o600, JSON_LIMIT),
    'deploy-mode': AliasPath(('etc', 'trachuan'), 'deploy-mode', 0o644, 4096),
}


@dataclass(frozen=True)
class Result:
    status: str
    ledger: bytes
    reason: str = ''


class Services(Protocol):
    def stop_edges(self) -> None: ...

    def unit(self, action: str, gate: dict, after_install: bool, spend: Callable[[], None]) -> None: ...

    def install(self, gate: dict, spend: Callable[[], None]) -> None: ...

    def secret_policy(self) -> FrozenSet[str]: ...

    def secrets_approved(self, partition: str, before: Optional[bytes], pending: bytes, after: bytes) -> bool: ...

    def reconcile_secrets(self, partition: str, pending: bytes) -> None: ...

    def verify_secrets(self, partition: str, after: bytes) -> str: ...

    def running(self, boot: str, invocation: str) -> bool: ...

    def submit_start(self) -> int: ...

    def manager_job(self, job: int) -> dict: ...


def aliases(table):
    if type(table) is not dict or set(table) != set(ALIASES):
        raise ValueError('alias table must name every wire alias')
    for path in table.values():
        if (type(path) is not AliasPath or type(path.directory) is not tuple or not path.name or '/' in path.name
                or path.mode not in (0o600, 0o644) or type(path.limit) is not int or path.limit < 1):
            raise ValueError('invalid alias path')
    return dict(table)
