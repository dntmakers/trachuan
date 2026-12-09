from dataclasses import dataclass, fields

from .deploy_ingress_schema import Refused


@dataclass(frozen=True)
class TakeoverChecks:
    root_request: bool
    phase_one: bool
    observation: bool
    pins: bool
    state_receipt_floor: bool


@dataclass(frozen=True)
class ActivateChecks:
    root_request: bool
    current_boot_invocation: bool
    fresh_checks: bool
    all_clear: bool
    mode_verify: bool


@dataclass(frozen=True)
class InitializationChecks:
    ledger_absent: bool
    independent_authority: bool


@dataclass(frozen=True)
class RepairLedgerChecks:
    observation: bool
    edges_stopped: bool


@dataclass(frozen=True)
class DischargeChecks:
    observed: dict
    committed: object


@dataclass(frozen=True)
class PhaseOneChecks:
    root_request: bool
    locks_held: bool


@dataclass(frozen=True)
class EvidenceExitChecks:
    root_request: bool
    locks_held: bool
    local_files_valid: bool


@dataclass(frozen=True)
class RetryChecks:
    expect_generation: str
    fresh_checks: bool


@dataclass(frozen=True)
class JournalTransferChecks:
    route: str
    state_matches_source: bool
    route_accepted: bool


@dataclass(frozen=True)
class EvidenceEntryChecks:
    local_deterministic_cause: bool


def find(checks, kind):
    supplied = checks if type(checks) is tuple else (checks,)
    found = [item for item in supplied if type(item) is kind]
    if len(found) != 1:
        raise Refused('live proof checks did not all pass')
    return found[0]


def checked(checks, kind):
    found = find(checks, kind)
    if not all(getattr(found, item.name) is True for item in fields(kind) if item.type is bool or item.type == 'bool'):
        raise Refused('live proof checks did not all pass')
    return found
