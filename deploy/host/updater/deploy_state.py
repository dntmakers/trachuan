from pathlib import Path
import re

from .deploy_contract import ContractError, covers, snapshot
from .deploy_io import atomic, canonical, decode, read_json_bytes
from .deploy_floor import check_floor, release_floor


FRAMEWORKS = 'frameworks'
STATE_LIMIT = 16 * 1024 * 1024


def digest(value):
    return isinstance(value, str) and re.fullmatch('[0-9a-f]{64}', value) is not None


def check_records(records, statuses):
    if not isinstance(records, dict):
        raise ValueError('state records')
    for sequence, record in records.items():
        if not sequence.isdigit() or int(sequence) < 1 or str(int(sequence)) != sequence:
            raise ValueError('state sequence')
        if not isinstance(record, dict) or set(record) != {'hash', 'status'} or not digest(record['hash']):
            raise ValueError('state binding')
        if record['status'] not in statuses:
            raise ValueError('state status')


def check_frameworks(section):
    if not isinstance(section, dict) or set(section) != {'accepted', 'retained', 'failed'}:
        raise ValueError('state frameworks')
    check_records(section['accepted'], ('pending', 'active', 'retained', 'failed'))
    for key in ('retained', 'failed'):
        if not isinstance(section[key], list) or not all(digest(h) for h in section[key]):
            raise ValueError('state frameworks hashes')


class State:
    def __init__(self, path, data=None):
        self.path = Path(path)
        try:
            self.data = data if data is not None else decode(read_json_bytes(self.path, 'state', STATE_LIMIT), 'state')
            self.validate()
        except (OSError, ValueError, KeyError, TypeError, AttributeError) as error:
            raise ValueError('state missing or invalid; bootstrap required') from error

    def validate(self):
        data = self.data
        if set(data) - {'release_floor', FRAMEWORKS, 'contracts'} != {'version', 'active', 'accepted', 'retained', 'failed', 'consumed',
                         'schemas', 'installed_bundle', 'journal'} or data['version'] != 1:
            raise ValueError('state fields')
        release_floor(data)
        committed = snapshot(data, 'state contracts')
        if not digest(data['active']) or set(data['accepted']) != {'image', 'rollback', 'corpus'}:
            raise ValueError('state active')
        for records in data['accepted'].values():
            check_records(records, ('pending', 'active', 'retained', 'failed', 'consumed'))
        if FRAMEWORKS in data:
            check_frameworks(data[FRAMEWORKS])
        for key in ('retained', 'failed', 'consumed'):
            if not isinstance(data[key], list) or not all(digest(h) for h in data[key]):
                raise ValueError('state hashes')
        if not isinstance(data['schemas'], dict) or data['active'] not in data['schemas']:
            raise ValueError('state schema')
        for key, version in data['schemas'].items():
            if not digest(key) or type(version) is not int or version < 0:
                raise ValueError('state schema')
        if data['installed_bundle'] is not None and not digest(data['installed_bundle']):
            raise ValueError('state bundle')
        active = [r for r in data['accepted']['image'].values() if r['hash'] == data['active']]
        if len(active) != 1 or active[0]['status'] != 'active':
            raise ValueError('state active binding')
        journal = data['journal']
        if journal is not None:
            if set(journal) - {'contracts'} != {'target', 'previous', 'baseline', 'restart_postgres', 'status', 'step',
                                                 'authorization'}:
                raise ValueError('journal fields')
            opened = snapshot(journal, 'journal contracts')
            if not covers(opened, committed) or (journal['step'] == 'preparing' and opened is None):
                raise ContractError('journal contracts')
            if not digest(journal['target']) or not digest(journal['previous']):
                raise ValueError('journal hashes')
            if type(journal['baseline']) is not int or journal['baseline'] < 0:
                raise ValueError('journal baseline')
            if type(journal['restart_postgres']) is not bool or journal['status'] not in (
                    'started', 'recovering', 'activated', 'rolled_back', 'stopped'):
                raise ValueError('journal status')
            if journal['authorization'] is not None and not digest(journal['authorization']):
                raise ValueError('journal authorization')

    @classmethod
    def bootstrap(cls, path, active, sequence, schema, bundle, release_floor=0, contracts=None):
        data = dict(version=1, active=active,
                    accepted={'image': {str(sequence): {'hash': active, 'status': 'active'}},
                              'rollback': {}, 'corpus': {}},
                    retained=[], failed=[], consumed=[], schemas={active: schema},
                    installed_bundle=bundle, journal=None)
        if release_floor:
            data['release_floor'] = release_floor
        if contracts:
            data['contracts'] = contracts
        state = cls(path, data)
        state.save()
        return state

    def save(self):
        self.validate()
        raw = canonical(self.data) + b'\n'
        if len(raw) > STATE_LIMIT:
            raise ValueError('state too large')
        atomic(self.path, raw)

    def records(self, kind):
        if kind == FRAMEWORKS:
            return self.data[FRAMEWORKS]['accepted'] if FRAMEWORKS in self.data else {}
        return self.data['accepted'][kind]

    def failed(self, kind):
        if kind == FRAMEWORKS:
            return self.data[FRAMEWORKS]['failed'] if FRAMEWORKS in self.data else []
        return self.data['failed']

    def seen(self, kind):
        if kind == FRAMEWORKS:
            section = self.data.get(FRAMEWORKS, {})
            return [*section.get('retained', []), *section.get('failed', [])]
        return [self.data['active'], *self.data['retained'], *self.data['failed']]

    def section(self):
        return self.data.setdefault(FRAMEWORKS, dict(accepted={}, retained=[], failed=[]))

    def decision(self, kind, hash_value, sequence):
        if type(sequence) is not int or sequence < 1:
            raise ValueError('older or invalid sequence')
        if kind == 'image':
            self.check_floor(sequence)
        records = self.records(kind)
        bound = records.get(str(sequence))
        if bound and bound['hash'] != hash_value:
            raise ValueError('sequence reuse')
        if hash_value in self.seen(kind):
            return 'noop'
        if hash_value in self.data['consumed']:
            raise ValueError('rollback consumed')
        if bound:
            return 'pending' if bound['status'] == 'pending' else 'noop'
        if sequence <= max((int(n) for n in records), default=0):
            raise ValueError('older sequence')
        if not digest(hash_value):
            raise ValueError('invalid manifest hash')
        return 'new'

    def accept(self, kind, hash_value, sequence):
        decision = self.decision(kind, hash_value, sequence)
        if decision == 'new':
            records = self.section()['accepted'] if kind == FRAMEWORKS else self.data['accepted'][kind]
            records[str(sequence)] = {'hash': hash_value, 'status': 'pending'}
            self.save()
        return decision

    def fail(self, hash_value, kind=None):
        self.mark_failed(hash_value, kind)
        self.save()

    def mark_failed(self, hash_value, kind=None):
        if kind == FRAMEWORKS:
            section = self.section()
            if hash_value not in section['failed']:
                section['failed'].append(hash_value)
            section['retained'] = [h for h in section['retained'] if h != hash_value]
            for record in section['accepted'].values():
                if record['hash'] == hash_value:
                    record['status'] = 'failed'
            return
        if hash_value not in self.data['failed']:
            self.data['failed'].append(hash_value)
        self.data['retained'] = [h for h in self.data['retained'] if h != hash_value]
        for records in self.data['accepted'].values():
            for record in records.values():
                if record['hash'] == hash_value:
                    record['status'] = 'failed'

    def settle(self, kind, hash_value, sequence, active):
        records = self.records(kind)
        for number, record in records.items():
            if record['hash'] == hash_value:
                record['status'] = 'active' if active else 'retained'
            elif active and record['status'] == 'active':
                record['status'] = 'retained'
            elif active and record['status'] == 'pending' and int(number) < sequence:
                self.mark_failed(record['hash'], kind)
        if kind == FRAMEWORKS:
            self.section()['retained'] = [r['hash'] for _, r in sorted(records.items(), key=lambda item: int(item[0]))
                                          if r['status'] == 'retained']
        self.save()

    def check_floor(self, sequence):
        check_floor(sequence, self.data.get('release_floor', 0))

    def image_sequence(self, hash_value):
        return next(int(n) for n, row in self.data['accepted']['image'].items() if row['hash'] == hash_value)

    def activate(self, hash_value, schema, authorization=None, release_floor=0):
        previous = self.data['active']
        if previous != hash_value:
            self.data['retained'] = [previous] + [h for h in self.data['retained'] if h not in (previous, hash_value)]
        else:
            self.data['retained'] = [h for h in self.data['retained'] if h != hash_value]
        self.data['retained'] = self.data['retained'][:4]
        self.data['active'] = hash_value
        self.data['schemas'][hash_value] = schema
        records = self.data['accepted']['image']
        sequence = next(int(n) for n, row in records.items() if row['hash'] == hash_value)
        for n, row in records.items():
            if row['hash'] == hash_value:
                row['status'] = 'active'
            elif row['status'] == 'active':
                row['status'] = 'retained'
            elif row['status'] == 'pending' and int(n) < sequence:
                self.mark_failed(row['hash'])
        if authorization:
            records = self.data['accepted']['rollback']
            sequence = next(int(n) for n, row in records.items() if row['hash'] == authorization)
            for n, row in records.items():
                if row['status'] == 'pending' and int(n) < sequence:
                    self.mark_failed(row['hash'])
        floor = max(self.data.get('release_floor', 0), release_floor)
        if floor:
            self.data['release_floor'] = floor
        if 'contracts' in (self.data['journal'] or {}):
            self.data['contracts'] = self.data['journal']['contracts']
        self.save()

    def check_rollback(self, hash_value, auth, schema):
        if hash_value in self.data['consumed']:
            raise ValueError('rollback consumed')
        decision = self.decision('rollback', hash_value, auth['sequence'])
        if decision == 'noop' or auth['current'] != self.data['active']:
            raise ValueError('rollback current mismatch or replay')
        if auth['target'] not in self.data['retained']:
            raise ValueError('rollback target not retained')
        self.check_floor(self.image_sequence(auth['target']))
        if self.data['schemas'].get(auth['target']) != schema:
            raise ValueError('rollback schema changed')
        return decision

    def authorize(self, hash_value, auth, schema):
        self.check_rollback(hash_value, auth, schema)
        journal = self.data['journal']
        if not journal or journal['authorization'] != hash_value or journal['target'] != auth['target'] or journal['previous'] != auth['current'] or journal['baseline'] != schema or journal['status'] != 'started':
            raise ValueError('rollback activation journal required')
        self.data['consumed'].append(hash_value)
        self.data['accepted']['rollback'][str(auth['sequence'])] = {'hash': hash_value, 'status': 'consumed'}
        self.save()
