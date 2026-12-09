from contextlib import ExitStack
import copy
import hashlib
import json
import os
from pathlib import Path
import stat

from .deploy_contract import covers, snapshot, unique
from .deploy_io import canonical
from .deploy_state import STATE_LIMIT, State, digest


def reject_constant(value):
    raise ValueError('invalid bootstrap state number')


def load_previous(paths, owner):
    root = Path(paths.root)
    try:
        parts = Path(paths.state).relative_to(root).parts
    except ValueError as error:
        raise ValueError('bootstrap state outside root') from error
    if not parts or '..' in parts:
        raise ValueError('invalid bootstrap state directory')
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    try:
        with ExitStack() as stack:
            current = os.open(root, flags)
            stack.callback(os.close, current)
            for name in (None, *parts):
                if name is not None:
                    current = os.open(name, flags, dir_fd=current)
                    stack.callback(os.close, current)
                info = os.fstat(current)
                if not stat.S_ISDIR(info.st_mode) or info.st_uid != owner or info.st_mode & 0o022:
                    raise ValueError('unsafe bootstrap state directory')
            try:
                fd = os.open('state.json', os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=current)
            except FileNotFoundError:
                return None
            with os.fdopen(fd, 'rb') as source:
                before = os.fstat(source.fileno())
                if (not stat.S_ISREG(before.st_mode) or before.st_uid != owner or before.st_nlink != 1
                        or stat.S_IMODE(before.st_mode) != 0o600):
                    raise ValueError('unsafe bootstrap state file')
                raw = source.read(STATE_LIMIT + 1)
                after = os.fstat(source.fileno())
            if (len(raw) > STATE_LIMIT or before.st_size != len(raw) or
                    (before.st_dev, before.st_ino, before.st_uid, before.st_mode, before.st_nlink,
                     before.st_size, before.st_mtime_ns) !=
                    (after.st_dev, after.st_ino, after.st_uid, after.st_mode, after.st_nlink,
                     after.st_size, after.st_mtime_ns)):
                raise ValueError('bootstrap state changed or too large')
            value = json.loads(raw, object_pairs_hook=unique, parse_constant=reject_constant)
            if not isinstance(value, dict):
                raise ValueError('invalid bootstrap state')
            return State(paths.state / 'state.json', value)
    except (OSError, RecursionError) as error:
        raise ValueError('unsafe bootstrap state') from error


def plan_state(path, previous, candidate, selection, floor, schema):
    sequence = candidate.manifest['sequence']
    bundle = candidate.manifest['host_bundle']['sha256']
    receipt = selection.receipt()
    if (not digest(candidate.hash) or not digest(bundle) or type(sequence) is not int or sequence < 1
            or type(schema) is not int or schema < 0 or type(floor) is not int or floor < 0
            or floor < selection.floor or sequence < floor):
        raise ValueError('invalid bootstrap planning inputs')
    if previous is None:
        data = dict(version=1, active=candidate.hash,
                    accepted={'image': {str(sequence): {'hash': candidate.hash, 'status': 'active'}},
                              'rollback': {}, 'corpus': {}}, retained=[], failed=[], consumed=[],
                    schemas={candidate.hash: schema}, installed_bundle=bundle, journal=None)
        history = 'new-baseline'
    else:
        data = copy.deepcopy(previous.data)
        if (data['active'] != candidate.hash or data['installed_bundle'] != bundle
                or data['schemas'][candidate.hash] != schema
                or data['accepted']['image'].get(str(sequence)) != {'hash': candidate.hash, 'status': 'active'}
                or floor < data.get('release_floor', 0)):
            raise ValueError('bootstrap target differs from recorded state')
        if not covers(receipt, snapshot(data, 'state contracts')):
            raise ValueError('bootstrap receipt does not preserve state history')
        journal = data['journal']
        if journal is not None and snapshot(journal, 'journal contracts') != receipt:
            raise ValueError('bootstrap journal requires bound transfer')
        history = 'preserved'
    if floor:
        data['release_floor'] = floor
    if receipt is not None:
        data['contracts'] = receipt
    State(Path(path), data)
    raw = canonical(data) + b'\n'
    if len(raw) > STATE_LIMIT:
        raise ValueError('bootstrap state too large')
    return {'state': data, 'bytes': raw, 'sha256': hashlib.sha256(raw).hexdigest(), 'history': history}
