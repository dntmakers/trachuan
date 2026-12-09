from .deploy_io import CommandError
from .deploy_ingress_closing import ClosingBlocked, reasons
from .deploy_ingress_failures import describe
from .deploy_result import ResultUnwritable


def noop(result, state, digest, manifest):
    journal = state.data['journal'] or {}
    status = 'current' if digest == state.data['active'] else 'skipped'
    if digest in state.data['failed'] or journal.get('status') == 'stopped':
        status = journal.get('status') if journal.get('status') in ('rolled_back', 'stopped') else 'failed'
    message = 'manifest already seen'
    if journal.get('status') == 'stopped' and state.data.get('release_floor'):
        message += '; ingress stopped with release floor ' + str(state.data['release_floor'])
    result.write(status, 'noop', message, digest, manifest)


def reason_of(error, notes):
    if isinstance(error, ClosingBlocked):
        return reasons(str(error), *notes)
    if isinstance(error, ResultUnwritable):
        reason = error.lost()
    elif isinstance(error, ValueError):
        reason = describe(error)
    elif isinstance(error, CommandError) and error.detail:
        reason = describe(error, str(error) + ': ' + error.detail)
    else:
        reason = 'command failed or run interrupted'
    return reasons(reason, *notes)
