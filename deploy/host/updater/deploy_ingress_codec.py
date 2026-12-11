import functools
import hashlib
import json
import re

from .deploy_io import parse_json
from .deploy_ingress_mode import FORWARD, INVERSE
from .deploy_ingress_order import wal_steps, wal_target
from .deploy_ingress_schema import RELEASE_ORDER, Invalid, Refused, S


KINDS = ('Ledger', 'Verification', 'Refusal', 'Provisioning', 'Inventory', 'WorkRoot', 'CapabilitySelection', 'BootElection', 'Permit',
         'EnableClaim', 'EnableAttempt')
BOUNDS = dict(Inventory=65536, CapabilitySelection=4096, BootElection=4096, Permit=4096, EnableClaim=4096, EnableAttempt=4096)
_TOKEN = object()


def check(spec, value, depth=0):
    if isinstance(spec, str):
        check(S[spec], value, depth)
        semantic(spec, value)
        return
    if depth > 16:
        raise Invalid('depth')
    kind = spec[0]
    if kind == 'object':
        if type(value) is not dict or set(value) != set(spec[1]):
            raise Invalid('closed fields')
        for key, child in spec[1].items():
            check(child, value[key], depth + 1)
    elif kind == 'array':
        if type(value) is not list or not spec[2] <= len(value) <= spec[3]:
            raise Invalid('array bound')
        for child in value:
            check(spec[1], child, depth + 1)
    elif kind == 'union':
        passed = 0
        for child in spec[1:]:
            try:
                check(child, value, depth)
                passed += 1
            except Invalid:
                pass
        if passed != 1:
            raise Invalid('union ambiguity or no branch')
    elif kind == 'nullable':
        if value is not None:
            check(spec[1], value, depth)
    elif kind == 'integer':
        if type(value) is not int or not spec[1] <= value <= spec[2]:
            raise Invalid('integer')
    elif kind == 'boolean':
        if type(value) is not bool:
            raise Invalid('boolean')
    elif kind == 'enum':
        if not any(type(value) is type(v) and value == v for v in spec[1]):
            raise Invalid('enum')
    elif kind == 'pattern':
        if type(value) is not str or re.fullmatch(spec[1], value) is None:
            raise Invalid('pattern')
    elif kind == 'u64':
        if type(value) is not str or re.fullmatch('0|[1-9][0-9]{0,19}', value) is None or int(value) > 2**64 - 1:
            raise Invalid('u64')
    else:
        raise RuntimeError(kind)


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(',', ':'), ensure_ascii=False, allow_nan=False).encode()


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def unique_sorted(items, key=lambda item: item):
    keys = [key(value) for value in items]
    if keys != sorted(set(keys)):
        raise Invalid('unique sorted')


def semantic(name, value):
    if name == 'RawRef' and value['bytes'] == 0 and value['sha256'] != hashlib.sha256(b'').hexdigest():
        raise Invalid('empty raw hash')
    if name == 'CapabilitySelection' and value['mode'] != 'legacy' and int(value['floor']) == 0:
        raise Invalid('selected floor')
    if name == 'Gate' and int(value['floor']) == 0:
        raise Invalid('missing gate floor')
    if name == 'Verification' and value['history'] == 'new-baseline' and value['purpose'] != 'bootstrap':
        raise Invalid('new baseline is bootstrap source evidence')
    if name == 'Pin' and int(value['ino']) == 0:
        raise Invalid('zero inode')
    if name == 'Holds' and value['kind'] != 'none':
        for field, content in (('marker', b'held\n'), ('canonical', b'held\n'), ('clearing', b'clearing\n')):
            if field in value:
                pin = value[field]
                if pin['bytes'] != len(content) or pin['sha256'] != hashlib.sha256(content).hexdigest():
                    raise Invalid('marker pin content')
    if name == 'Admission':
        if value['authority']['kind'] == 'resume' and value['scope'] != 'all-clear':
            raise Invalid('resume scope')
        if value['kind'] != 'reserved' and value['invocation'] == '0' * 32:
            raise Invalid('zero invocation')
        if value['kind'] == 'bound' and not int(value['issued_ms']) <= int(value['expires_ms']) <= int(value['issued_ms']) + 5000 < 2**64:
            raise Invalid('expiry')
    if name == 'Stability' and value['kind'] == 'stable' and int(value['last_ms']) - int(value['first_ms']) < 300000:
        raise Invalid('stability')
    if name == 'Stability' and value['invocation'] == '0' * 32:
        raise Invalid('zero stability invocation')
    if name == 'State':
        unique_sorted(value['roots'])
        if (value['blocked'] is not None) != (value['phase'] == 'blocked'):
            raise Invalid('blocked phase')
        if (value['owner'] == 'unowned') != (value['release'] == 'forbidden'):
            raise Invalid('only unowned is forbidden')
        stability, admission = value['stability'], value['admission']
        if FORWARD in value['roots'] and INVERSE not in value['roots']:
            raise Invalid('a retained forward activate root carries its inverse')
        if stability is not None and (value['phase'] != 'open' or admission is None or admission['kind'] != 'admitted'
                                      or (stability['boot'], stability['invocation']) != (admission['boot'], admission['invocation'])):
            raise Invalid('stability observes only the admitted invocation')
        if value['owner'] == 'bootstrap' and value['release'] != 'operator':
            raise Invalid('bootstrap permission')
        if not value['episode']['known'] and value['episode']['attempts'] != 3:
            raise Invalid('unknown budget')
        if value['phase'] in ('held', 'verified') and value['holds']['kind'] != 'held':
            raise Invalid('held pins')
        admission = value['admission']
        allowed = dict(held=(None,), blocked=(None,), verified=(None, 'reserved'))
        if value['phase'] in allowed and (None if admission is None else admission['kind']) not in allowed[value['phase']]:
            raise Invalid('phase admission')
        if admission is not None:
            semantic('Admission', admission)
            if not value['episode']['known']:
                raise Invalid('unknown admission budget')
            if value['release'] == 'forbidden' or (value['release'] == 'operator' and admission['authority']['kind'] != 'resume'):
                raise Invalid('release authority')
            if admission['attempt'] != value['episode']['attempts']:
                raise Invalid('attempt binding')
        if value['stability'] is not None:
            semantic('Stability', value['stability'])
        if value['phase'] == 'verified' and value['verification'] is None:
            raise Invalid('missing verification')
        if value['phase'] == 'open-pending' and (value['holds']['kind'] != 'cleared' or admission is None or admission['kind'] != 'reserved'):
            raise Invalid('tombstone')
        if value['phase'] == 'opening' and (admission is None or admission['kind'] not in ('reserved', 'bound') or value['holds']['kind'] != 'cleared'):
            raise Invalid('opening')
        if value['phase'] == 'open' and (admission is None or admission['kind'] != 'admitted' or value['verification'] is None or value['roots'] or value['holds']['kind'] not in ('none', 'cleared')):
            raise Invalid('open')
    if name == 'WAL':
        if value['next'] > len(value['steps']):
            raise Invalid('cursor')
        unique_sorted(value['retain']['roots'])
        unique_sorted(value['retain']['objects'], lambda item: (item['kind'], item['value']['sha256']))
        unique_sorted(value['retain']['pins'], lambda item: item['id'])
        wal_steps(value)
    if name == 'Ledger':
        semantic('State', value['state'])
        pin_values = []
        def collect(item):
            if type(item) is dict:
                if set(item) == set(S['Pin'][1]):
                    pin_values.append(item)
                else:
                    for child in item.values():
                        collect(child)
            elif type(item) is list:
                for child in item:
                    collect(child)
        collect(value)
        pin_by_id = {}
        for item in pin_values:
            if item['id'] in pin_by_id and pin_by_id[item['id']] != item:
                raise Invalid('inconsistent pin id')
            pin_by_id[item['id']] = item
        if len(pin_by_id) > 8:
            raise Invalid('active pin bound')
        if value['wal'] is not None:
            semantic('WAL', value['wal'])
            if value['wal']['after'] != digest(value['state']):
                raise Invalid('successor hash')
            wal = value['wal']
            wal_target(wal, value['state'])
            if RELEASE_ORDER[value['state']['release']] > RELEASE_ORDER[wal['prior_release']]:
                permitted = wal['kind'] == 'transfer' and ((wal['detail']['route'] == 'takeover' and wal['prior_release'] == 'forbidden' and value['state']['release'] == 'operator') or
                    (wal['detail']['route'] == 'activate' and wal['prior_release'] == 'operator' and value['state']['release'] == 'automatic'))
                permitted = permitted or wal['before'] is None
                if not permitted:
                    raise Invalid('uncommitted policy increase')
            if wal['kind'] == 'transfer' and wal['detail']['route'] in ('takeover', 'activate'):
                if wal['detail']['source'] != wal['detail']['target']:
                    raise Invalid('unchanged deployment snapshot')
    if name == 'EnableClaim':
        held = (5, hashlib.sha256(b'held\n').hexdigest())
        if any((value[field]['bytes'], value[field]['sha256']) != held for field in ('marker', 'canonical')):
            raise Invalid('claim pins are held witnesses')
        if value['marker']['id'] == value['canonical']['id']:
            raise Invalid('claim pins are distinct')
    if name == 'Inventory':
        unique_sorted(value['objects'], lambda item: item['sha256'])
        unique_sorted(value['pins'], lambda item: item['id'])
    if name == 'Permit':
        semantic('Admission', value['binding'])


def validate(name, value):
    try:
        check(name, value)
        semantic(name, value)
    except Invalid:
        raise
    except (ValueError, TypeError, KeyError, RecursionError, OverflowError) as error:
        raise Invalid('invalid ' + str(name)) from error
    if name in KINDS and len(canonical(value)) + 1 > BOUNDS.get(name, 16384):
        raise Invalid('record byte bound')


class Record:
    __slots__ = ('kind', 'raw', 'sha256', 'source_sha256')

    def __init__(self, token, kind, raw, source):
        if token is not _TOKEN:
            raise TypeError('records come only from decode or build')
        for name, item in (('kind', kind), ('raw', raw), ('sha256', hashlib.sha256(raw).hexdigest()),
                           ('source_sha256', source or hashlib.sha256(raw).hexdigest())):
            object.__setattr__(self, name, item)

    def __setattr__(self, name, value):
        raise AttributeError('immutable record')

    def __delattr__(self, name):
        raise AttributeError('immutable record')

    def value(self):
        return parse_json(self.raw)


def _reject(value):
    raise Invalid('nonfinite or fractional number')


def _pairs(items):
    result = {}
    for key, value in items:
        if key in result:
            raise Invalid('duplicate field')
        result[key] = value
    return result


@functools.lru_cache(maxsize=1024)
def _validated(kind, raw):
    validate(kind, parse_json(raw))


def build(kind, value):
    return _build(kind, value, None)


def _build(kind, value, source):
    if kind not in KINDS:
        raise Invalid('unknown record kind')
    try:
        raw = canonical(value)
        if parse_json(raw) == value:
            _validated(kind, raw)
        else:
            validate(kind, value)
        return Record(_TOKEN, kind, raw + b'\n', source)
    except Invalid:
        raise
    except (ValueError, TypeError, KeyError, UnicodeError, RecursionError, OverflowError) as error:
        raise Invalid('invalid ' + kind) from error


def decode(kind, raw):
    if kind not in KINDS:
        raise Invalid('unknown record kind')
    if type(raw) is not bytes or not raw or len(raw) > BOUNDS.get(kind, 16384):
        raise Invalid('record byte bound')
    try:
        value = parse_json(raw.decode('utf-8'), object_pairs_hook=_pairs, parse_constant=_reject, parse_float=_reject)
    except (ValueError, UnicodeError, RecursionError) as error:
        raise Invalid('invalid ' + kind + ' bytes') from error
    return _build(kind, value, hashlib.sha256(raw).hexdigest())


def encode(record):
    if type(record) is not Record:
        raise Invalid('encode needs a validated record')
    return record.raw


def decode_ledger(raw):
    return decode('Ledger', raw)


def encode_ledger(record):
    if type(record) is not Record or record.kind != 'Ledger':
        raise Invalid('encode needs a validated ledger')
    return record.raw


__all__ = ['Invalid', 'Refused', 'Record', 'KINDS', 'build', 'decode', 'encode', 'decode_ledger', 'encode_ledger',
           'canonical', 'digest', 'validate']
