import hashlib

from .deploy_ingress_tree import helper


def election_current(store, record, boot):
    try:
        election = store.election()
        return election is not None and election.value() == dict(
            version=1, boot=boot(), projection=record.source_sha256, mode=record.value()['mode'])
    except (OSError, ValueError):
        return False


def helper_current(root_fd, owner, group, record):
    try:
        return hashlib.sha256(helper(root_fd, owner, group)).hexdigest() == record.value()['helper']
    except (OSError, ValueError):
        return False
