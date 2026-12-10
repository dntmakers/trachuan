from dataclasses import dataclass
import re

from .deploy_ingress_codec import Record, Refused
from .deploy_ingress_mode import ACTIVATE
from .deploy_ingress_schema import RELEASE_ORDER


@dataclass(frozen=True)
class EnablementChecks:
    ledger_absent: bool
    projection: Record
    claim: Record
    witnesses_linked: bool
    deploy_mode: bytes
    candidate: str = None
    journal: dict = None


def _hash(value):
    return type(value) is str and re.fullmatch('[0-9a-f]{64}', value) is not None


def _case(claim, checks):
    if checks.journal is None:
        return checks.candidate == claim['manifest']
    journal = checks.journal
    return (checks.candidate is None and type(journal) is dict and journal.get('target') == claim['manifest']
            and (journal.get('status'), journal.get('step')) == ('started', 'preparing') and _hash(journal.get('previous')))


def check_enablement(state, wal, checks):
    if (type(checks) is not EnablementChecks or checks.ledger_absent is not True or checks.witnesses_linked is not True
            or type(checks.claim) is not Record or checks.claim.kind != 'EnableClaim'
            or type(checks.projection) is not Record or checks.projection.kind != 'CapabilitySelection'):
        raise Refused('enablement needs an absent ledger, linked claim witnesses, a decoded claim and the projection')
    claim, selection = checks.claim.value(), checks.projection.value()
    if (selection['mode'], selection['manifest']) != ('enabled', claim['manifest']) or wal['detail']['claim'] != claim['nonce']:
        raise Refused('claim does not match the enabled projection')
    if not _case(claim, checks):
        raise Refused('neither the forward nor the recovery enablement case holds')
    if [state['holds']['marker'], state['holds']['canonical']] != [claim['marker'], claim['canonical']]:
        raise Refused('held witnesses are not the claimed pins')
    grant = 'automatic' if checks.deploy_mode == ACTIVATE else 'operator'
    if RELEASE_ORDER[state['release']] > RELEASE_ORDER[grant]:
        raise Refused('release exceeds the deploy-mode grant')
