import os

from .deploy_ingress_attempt import AttemptStore
from .deploy_ingress_files import Unreadable, open_directory
from .deploy_ingress_projection import Projections
from .deploy_ingress_receipt import read_receipt, receipt_enables


LEDGER = 'deploy-hold-ownership.json'
DEPLOY = ('var', 'lib', 'trachuan-deploy')
PERMANENT = ('corrupt', 'oversize', 'unsafe')


def plain_legacy(mode, attempt_valid, receipt_enabled, ledger_present):
    return mode in (None, 'legacy') and not attempt_valid and not receipt_enabled and not ledger_present


def attempt_valid(attempts):
    try:
        return attempts.load() is not None
    except Unreadable as error:
        if error.reason not in PERMANENT:
            raise
        return False


def ledger_present(root_fd, owner=0):
    directory = open_directory(root_fd, DEPLOY, owner)
    try:
        os.stat(LEDGER, dir_fd=directory, follow_symlinks=False)
    except FileNotFoundError:
        return False
    finally:
        os.close(directory)
    return True


def ledger_exists(root_fd, owner=0):
    try:
        return ledger_present(root_fd, owner)
    except (OSError, ValueError):
        return True


def read_plain_legacy(root_fd, owner, site, group=0):
    try:
        store = Projections(root_fd, owner, group)
        try:
            record = store.read()
        finally:
            store.close()
        attempts = AttemptStore(root_fd, owner, site=site)
        try:
            valid = attempt_valid(attempts)
        finally:
            attempts.close()
        mode = None if record is None else record.value()['mode']
        return plain_legacy(mode, valid, receipt_enables(read_receipt(root_fd, owner)), ledger_present(root_fd, owner))
    except (OSError, ValueError):
        return False
