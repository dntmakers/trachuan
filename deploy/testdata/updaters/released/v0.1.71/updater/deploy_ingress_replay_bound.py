import json
import os
import re
import stat

from .deploy_io import parse_json
from .deploy_ingress_files import Unreadable, open_file, read_stable
from .deploy_ingress_writes import remove, replace


NAME = 'ingress-replay.json'
LIMIT = 4096
ATTEMPTS = 3
FIELDS = {'version', 'wal', 'next', 'attempts'}
HEX = re.compile('[0-9a-f]{64}')


class Exhausted(ValueError):
    pass


def encode(wal, cursor, attempts):
    value = dict(version=1, wal=wal, next=cursor, attempts=attempts)
    return json.dumps(value, sort_keys=True, separators=(',', ':')).encode() + b'\n'


def _parse(data):
    try:
        value = parse_json(data.decode('utf-8'))
    except (ValueError, UnicodeError, RecursionError):
        return None
    if (type(value) is not dict or set(value) != FIELDS or type(value['wal']) is not str or HEX.fullmatch(value['wal']) is None
            or any(type(value[key]) is not int for key in ('version', 'next', 'attempts'))
            or not 0 <= value['next'] <= 16 or not 1 <= value['attempts'] <= ATTEMPTS
            or encode(value['wal'], value['next'], value['attempts']) != data):
        return None
    return value


def _count(data, wal, cursor):
    value = _parse(data)
    if value is None:
        return ATTEMPTS
    return value['attempts'] if (value['wal'], value['next']) == (wal, cursor) else 0


def _read(directory_fd, owner):
    fd = open_file(NAME, directory_fd, 'replay record')
    if fd is None:
        return None

    def check(info):
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != owner or info.st_nlink != 1
                or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > LIMIT):
            raise Unreadable('unsafe', 'unsafe replay record', info)
    try:
        return read_stable(fd, LIMIT, 'replay record', check)[1]
    finally:
        os.close(fd)


def spend(directory_fd, owner, wal, cursor):
    try:
        data = _read(directory_fd, owner)
    except Unreadable:
        raise Exhausted('replay record is unreadable or unsafe') from None
    attempts = 0 if data is None else _count(data, wal, cursor)
    if attempts >= ATTEMPTS:
        raise Exhausted('replay budget is spent at this cursor')
    replace(directory_fd, NAME, encode(wal, cursor, attempts + 1), mode=0o600)
    return attempts + 1


def forget(directory_fd):
    try:
        info = os.stat(NAME, dir_fd=directory_fd, follow_symlinks=False)
    except FileNotFoundError:
        return
    if stat.S_ISDIR(info.st_mode):
        os.rmdir(NAME, dir_fd=directory_fd)
        os.fsync(directory_fd)
        return
    remove(directory_fd, NAME)


def discard_stale(directory_fd, owner, wal):
    try:
        data = _read(directory_fd, owner)
        value = None if data is None else _parse(data)
        if value is not None and value['wal'] != wal:
            remove(directory_fd, NAME)
    except (Unreadable, OSError):
        pass
