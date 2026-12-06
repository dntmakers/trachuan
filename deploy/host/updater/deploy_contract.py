from dataclasses import dataclass
import json
import os
from pathlib import Path
import stat
from types import MappingProxyType

from .deploy_io import atomic, canonical, decode


DESCRIPTOR = 'release-contracts.json'
LIMIT = 16 * 1024
FIELDS = {'version', 'baselines', 'enable'}
FLOORS = {'reader_floor', 'producer_floor'}
ORDINARY = ('serving_state_v1', 'sigstore_root_v1', 'updater_boundary_v1', 'serving_bundle_v1', 'image_v2',
            'activation_record_v2')
POLICY_INPUTS = (('sigstore_root', 'sigstore_root_v1'), ('activation_record_version', 'activation_record_v2'))
REGISTRY = MappingProxyType({
    'serving_state_v1': (),
    'sigstore_root_v1': ('serving_state_v1',),
    'updater_boundary_v1': (),
    'serving_bundle_v1': ('serving_state_v1', 'sigstore_root_v1'),
    'image_v2': ('updater_boundary_v1', 'sigstore_root_v1', 'serving_bundle_v1'),
    'activation_record_v2': (),
    'pair_v1': ORDINARY,
})


class ContractError(ValueError):
    pass


def contract_failure(error):
    seen = set()
    while error is not None and id(error) not in seen:
        if isinstance(error, ContractError):
            return True
        seen.add(id(error))
        error = error.__cause__ or error.__context__
    return False


def unique(pairs):
    value = {}
    for key, item in pairs:
        if key in value:
            raise ValueError('duplicate contract key')
        value[key] = item
    return value


def positive(value):
    return type(value) is int and value > 0


def shape(value, what):
    if not isinstance(value, dict) or set(value) != FIELDS or (type(value['version']), value['version']) != (int, 1):
        raise ValueError(what + ' fields')
    baselines, enable = value['baselines'], value['enable']
    if not isinstance(baselines, dict) or not set(baselines) <= REGISTRY.keys():
        raise ValueError(what + ' baselines')
    for entry in baselines.values():
        if not isinstance(entry, dict) or set(entry) != FLOORS or not all(positive(n) for n in entry.values()):
            raise ValueError(what + ' baseline')
    if (not isinstance(enable, list) or not all(isinstance(n, str) for n in enable)
            or enable != sorted(set(enable)) or not set(enable) <= baselines.keys()):
        raise ValueError(what + ' enable')
    return value


def parse(raw, what):
    if len(raw) > LIMIT:
        raise ValueError(what + ' too large')
    try:
        value = json.loads(raw, object_pairs_hook=unique)
    except (ValueError, RecursionError) as error:
        raise ValueError('invalid ' + what + ' JSON') from error
    return shape(value, what)


def descriptor(raw):
    return parse(raw, 'contract descriptor')


def stored(value, what):
    try:
        shape(value, what)
    except ValueError as error:
        raise ContractError(str(error)) from error
    if not value['enable'] or set(value['baselines']) != set(value['enable']) or len(canonical(value)) > LIMIT:
        raise ContractError(what + ' must name exactly its enabled contracts')
    return value


def snapshot(container, what):
    return stored(container['contracts'], what) if 'contracts' in container else None


def covers(larger, smaller):
    if smaller is None:
        return True
    return larger is not None and all(larger['baselines'].get(n) == smaller['baselines'][n] for n in smaller['enable'])


def merge(baselines, entries):
    for name, entry in entries.items():
        if name in baselines and baselines[name] != entry:
            raise ValueError('contract ' + name + ' baseline changed')
        baselines[name] = entry


def regular(path, what):
    try:
        number = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        raise
    except OSError as error:
        raise ValueError('unsafe ' + what + ' file') from error
    info = os.fstat(number)
    if not stat.S_ISREG(info.st_mode):
        os.close(number)
        raise ValueError('unsafe ' + what + ' file')
    with os.fdopen(number, 'rb') as source:
        return info, source.read(LIMIT + 1)


def bootstrap_input(path):
    try:
        raw = regular(path, 'contract input')[1]
    except FileNotFoundError:
        raise ValueError('contract input missing') from None
    value = parse(raw, 'contract input')
    if set(value['baselines']) != set(value['enable']):
        raise ValueError('contract input must name exactly its enabled contracts')
    return value


def active_sequence(data):
    return next((int(n) for n, row in data['accepted']['image'].items() if row['hash'] == data['active']), None)


@dataclass(frozen=True)
class Selection:
    baselines: MappingProxyType

    @classmethod
    def of(cls, baselines):
        return cls(MappingProxyType({n: (e['reader_floor'], e['producer_floor']) for n, e in baselines.items()}))

    @property
    def names(self):
        return tuple(sorted(self.baselines))

    @property
    def floor(self):
        return max((max(pair) for pair in self.baselines.values()), default=0)

    def enabled(self, name):
        return name in self.baselines

    def require(self, name):
        if name not in self.baselines:
            raise ValueError('contract ' + name + ' is not selected')

    def check_image(self, sequence):
        if self.floor and (type(sequence) is not int or sequence < self.floor):
            raise ValueError('image sequence ' + str(sequence) + ' is below contract baseline ' + str(self.floor))

    def receipt(self):
        if not self.baselines:
            return None
        return dict(version=1, enable=list(self.names), baselines={
            n: dict(reader_floor=r, producer_floor=p) for n, (r, p) in self.baselines.items()})

    def emit(self, record, gated):
        if not set(gated) <= REGISTRY.keys():
            raise ValueError('unknown contract')
        hidden = {key for name, keys in gated.items() if name not in self.baselines for key in keys}
        if not self.baselines:
            hidden.add('contracts')
        return {key: value for key, value in record.items() if key not in hidden}


class Contracts:
    def __init__(self, paths, supported, owner=None):
        supported = frozenset(supported)
        if not supported <= REGISTRY.keys():
            raise ValueError('unknown contract in supported registry')
        self.root, self.path, self.supported = Path(paths.root), Path(paths.state) / 'contracts.json', supported
        self.owner = os.geteuid() if owner is None else owner

    def check_tree(self):
        current = self.path.parent
        while True:
            info = current.lstat()
            if not stat.S_ISDIR(info.st_mode) or info.st_uid != self.owner or info.st_mode & 0o022:
                raise ValueError('unsafe contract receipt directory')
            if current == self.root:
                return
            if current.parent == current:
                raise ValueError('contract receipt outside root')
            current = current.parent

    def read(self):
        try:
            return self.load()
        except ContractError:
            raise
        except (OSError, ValueError) as error:
            raise ContractError(str(error)) from error

    def load(self):
        try:
            self.check_tree()
            info, raw = regular(self.path, 'contract receipt')
        except FileNotFoundError:
            if self.path.parent.is_dir():
                return None
            raise ValueError('contract receipt directory missing') from None
        except OSError as error:
            raise ValueError('unsafe contract receipt file') from error
        if info.st_uid != self.owner or info.st_nlink != 1 or stat.S_IMODE(info.st_mode) != 0o600:
            raise ValueError('unsafe contract receipt file')
        return stored(parse(raw, 'contract receipt'), 'contract receipt')

    def sync(self, selection):
        value, current = selection.receipt(), self.read()
        if current is not None and (value is None or not covers(value, current)):
            raise ContractError('contract receipt cannot be reduced')
        if value is not None and value != current:
            atomic(self.path, canonical(value) + b'\n', 0o600)

    def for_run(self, state):
        data = state.data
        committed = snapshot(data, 'state contracts')
        journal = data['journal']
        opened = snapshot(journal, 'journal contracts') if journal is not None else None
        if journal is not None and not covers(opened, committed):
            raise ContractError('journal contracts do not cover state contracts')
        durable = self.read()
        if durable != (opened or committed):
            raise ContractError('contract receipt disagrees with state; bootstrap required')
        try:
            return self.check(dict(durable['baselines']) if durable else {}, data.get('release_floor', 0),
                              [active_sequence(data)])
        except ValueError as error:
            raise ContractError(str(error)) from error

    def select(self, candidate, state):
        prior = self.for_run(state).receipt()
        baselines = prior['baselines'] if prior else {}
        self.advertise(baselines, candidate)
        return self.gate(self.check(baselines, state.data.get('release_floor', 0),
                                    [active_sequence(state.data), candidate.manifest['sequence']]), candidate)

    def history(self, previous, proven):
        if previous is None and proven is None:
            raise ValueError('contract history unknown; bootstrap requires --contracts')
        history, durable, recorded = {}, self.read(), []
        if previous is not None:
            journal = previous.data['journal']
            recorded = [snapshot(previous.data, 'state contracts'),
                        snapshot(journal, 'journal contracts') if journal is not None else None]
        if proven is None and not all(covers(durable, value) for value in recorded):
            raise ContractError('contract receipt file misses recorded history; bootstrap requires --contracts')
        try:
            for value in filter(None, [durable, *recorded]):
                merge(history, value['baselines'])
            if previous is None:
                self.admit(history)
            else:
                self.check(history, previous.data.get('release_floor', 0), [])
        except ValueError as error:
            raise ContractError(str(error)) from error
        if proven is not None:
            if any(proven['baselines'].get(n) != entry for n, entry in history.items()):
                raise ValueError('contract input does not cover recorded history')
            merge(history, proven['baselines'])
        return history

    def bootstrap(self, candidate, history, floor):
        history = dict(history)
        self.advertise(history, candidate)
        return self.gate(self.check(history, floor, [candidate.manifest['sequence']]), candidate)

    def gate(self, selection, candidate):
        rules = decode(candidate.files['deploy-policy.json'], 'bundle policy')
        if not isinstance(rules, dict):
            raise ValueError('invalid bundle policy')
        for key, name in POLICY_INPUTS:
            if key in rules:
                selection.require(name)
        if candidate.manifest.get('version', 1) != 1:
            selection.require('image_v2')
        if candidate.manifest.get('corpus_release') is not None:
            selection.require('pair_v1')
        return selection

    def advertise(self, baselines, candidate):
        raw = candidate.files.get(DESCRIPTOR)
        if raw is None:
            return
        advertised = descriptor(raw)
        for name, entry in advertised['baselines'].items():
            if name in baselines and baselines[name] != entry:
                raise ValueError('contract ' + name + ' baseline changed')
        merge(baselines, {n: advertised['baselines'][n] for n in advertised['enable']})

    def admit(self, baselines):
        unsupported = sorted(set(baselines) - self.supported)
        if unsupported:
            raise ValueError('unsupported contract ' + unsupported[0])
        for name in sorted(baselines):
            missing = [n for n in REGISTRY[name] if n not in baselines]
            if missing:
                raise ValueError('contract ' + name + ' requires ' + missing[0])
        return Selection.of(baselines)

    def check(self, baselines, floor, sequences):
        selection = self.admit(baselines)
        if selection.floor:
            if not floor:
                raise ValueError('missing release floor disables contract selection')
            if floor < selection.floor:
                raise ValueError(f'stored release floor {floor} is below contract baseline {selection.floor}')
        for sequence in sequences:
            selection.check_image(sequence)
        return selection
