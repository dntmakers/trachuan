import os
import stat

from .deploy_contract import LIMIT, Selection, parse, stored
from .deploy_ingress_codec import digest
from .deploy_ingress_files import Unreadable, open_directory, open_file, read_stable


CONTRACT = 'ingress_recovery_v1'
NEVER_ENABLED = {'version': 1, 'baselines': {}, 'enable': []}
DEPLOY = ('var', 'lib', 'trachuan-deploy')
NAME = 'contracts.json'


def read_receipt(root_fd, owner=0):
    directory = open_directory(root_fd, DEPLOY, owner)
    try:
        fd = open_file(NAME, directory, 'contract receipt')
        if fd is None:
            return None

        def check(info):
            if (not stat.S_ISREG(info.st_mode) or info.st_uid != owner or info.st_nlink != 1
                    or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > LIMIT):
                raise Unreadable('unsafe', 'unsafe contract receipt', info)
        try:
            _, raw = read_stable(fd, LIMIT, 'contract receipt', check)
        finally:
            os.close(fd)
    finally:
        os.close(directory)
    return stored(parse(raw, 'contract receipt'), 'contract receipt')


def receipt_digest(value):
    if value is None:
        return digest(NEVER_ENABLED)
    return digest(Selection.of(value['baselines']).receipt())


def receipt_enables(value):
    return value is not None and CONTRACT in value['enable']
