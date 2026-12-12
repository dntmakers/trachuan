from .deploy_ingress_exec_holds import revoke_permit
from .deploy_ingress_failures import fold_note
from .deploy_ingress_legacy import ledger_exists
from .deploy_ingress_writes import replace


__all__ = ('close_clearing', 'finishes_clear', 'ledger_exists', 'set_hold')
HELD = b'held\n'
HOLD = 'deploy-hold'


def set_hold(holds, name, lock, *, root_fd, owner, group):
    failure = None
    if ledger_exists(root_fd, owner):
        try:
            revoke_permit(root_fd, owner, group, holds.site, lock)
        except (OSError, ValueError) as error:
            failure = error
    try:
        covered = holds.set(name, lock)
    except BaseException as error:
        if failure is not None:
            fold_note(error, 'permit revocation failed: %r' % failure)
        raise
    if failure is not None:
        raise failure
    return covered


def finishes_clear(name, root_fd, owner):
    return name != 'deploy' or not ledger_exists(root_fd, owner)


def close_clearing(state_fd, markers_fd):
    replace(markers_fd, HOLD, HELD, state_fd)
    replace(state_fd, HOLD, HELD, state_fd)
