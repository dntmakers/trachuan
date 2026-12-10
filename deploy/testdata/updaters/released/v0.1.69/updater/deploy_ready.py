from collections import namedtuple

from . import deploy_ingress_owed as owed
from . import deploy_state
from .deploy_ingress_edges import close_edges, describe_close, gate_refusal, hold_maybe, hold_present, owner_held
from .deploy_io import CommandError, interrupted
from .deploy_result import ResultTooLarge


Reopen = namedtuple('Reopen', 'kind reason error')
IDLE = Reopen('idle', '', None)
OPEN = Reopen('open', '', None)
PENDING = Reopen('pending', 'ingress closed: secret replacement pending', None)
FAILURES = ('failed', 'stopped', 'rolled_back')


class SecretPending(ValueError):
    pass


class IngressRefused(SecretPending):
    def __init__(self, reason):
        super().__init__('ingress closed: ' + reason)
        self.reason = reason


def failed(host, error):
    cause = str(error) if type(error) is ValueError else (
        'command failed' if isinstance(error, CommandError) else type(error).__name__)
    held = describe_close(host, None, 'reopen')
    return Reopen('failed', 'ingress reopen failed; ' + held + ': ' + cause, error)


def open_ingress(host, public_pending):
    if public_pending():
        raise SecretPending('secret replacement pending')
    refusal = gate_refusal(host.paths)
    if refusal is not None:
        raise IngressRefused(refusal)
    owed.intend(host.paths)
    owed.owe_start(host.paths)
    host.clear_hold()
    host.systemctl('start', 'caddy')
    host.probe(edge=True)
    owed.discharged(host.paths, lambda message: host.note('ingress', message))
    host.start_connector_if_clear()


def reopen_ingress(host, data, public_pending, before=lambda: None):
    journal = data['journal']
    if journal is not None and journal['status'] not in ('activated', 'rolled_back'):
        return IDLE
    if not hold_present(host.paths):
        return IDLE
    refusal = gate_refusal(host.paths)
    if refusal is not None:
        return Reopen('closed', refusal, None)
    try:
        before()
        host.probe()
        open_ingress(host, public_pending)
    except SecretPending as error:
        return Reopen('closed', error.reason, None) if isinstance(error, IngressRefused) else PENDING
    except BaseException as error:
        late = close_edges(host).late()
        if interrupted(error) or not isinstance(error, Exception):
            raise
        if late is not None:
            raise late
        if hold_present(host.paths):
            owed.released(host.paths)
        return failed(host, error)
    return OPEN


def closed_line(reason):
    return 'ingress stays closed: ' + reason


def merged(old, new):
    return old if new is None or new.kind == 'idle' else new


def combine(old, reopen, withheld):
    current = merged(old, reopen)
    return current if line_of(current) is not None else merged(current, withheld)


def stays_closed(outcome):
    if outcome is None or not outcome.reason:
        return None
    if outcome.kind == 'closed':
        return closed_line(outcome.reason)
    return outcome.reason if outcome.kind in ('failed', 'pending') else None


def line_of(outcome):
    if outcome is None:
        return None
    if outcome.kind in ('failed', 'pending'):
        return outcome.reason
    if outcome.kind == 'withheld' and not owner_held(outcome.reason):
        return 'rotation withheld: updater state: ' + outcome.reason
    return closed_line(outcome.reason) if outcome.kind == 'closed' and not owner_held(outcome.reason) else None


def stopped(paths):
    try:
        return (deploy_state.State(paths.state / 'state.json').data['journal'] or {}).get('status') == 'stopped'
    except Exception as error:
        if interrupted(error):
            raise
        return False


def settle(paths, outcome, reached):
    line = line_of(outcome)
    if line is not None:
        return 'failed', line
    reason = outcome.reason if outcome is not None and outcome.kind in ('closed', 'withheld') else None
    if reason is None and reached and hold_maybe(paths) and not stopped(paths):
        reason = gate_refusal(paths)
        if reason is None:
            return 'failed', 'ingress closed; deploy hold kept'
    if reason is None:
        return None, None
    return ('closed', reason) if owner_held(reason) else ('failed', closed_line(reason))


def unclean_exit(result, code):
    host = result.host
    if host is None or host.last_close is None or not describe_close(host, host.last_close):
        return code
    status, step, *rest = result.underlying or ('failed', 'ingress', '')
    if status not in FAILURES:
        try:
            result.write('failed', 'ingress', *rest)
        except ResultTooLarge:
            pass
    return 1


def report_ingress(result, paths, outcome, code, reached):
    written = result.written or {}
    claims = written.get('status') not in FAILURES
    kind, line = settle(paths, outcome, reached and claims)
    if kind == 'closed':
        result.append(dict(level='warning', step='ingress', message=closed_line(line)))
    if kind != 'failed':
        return unclean_exit(result, code)
    result.ingress = lambda: line
    if result.applied != line:
        try:
            result.write(*(result.underlying or ('failed', 'ingress', '')))
        except ResultTooLarge:
            pass
    return 1
