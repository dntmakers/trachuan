from datetime import date
import hashlib
import json_parse
import re
import unicodedata

from corpus_projection import canonical_payload

FORMAT_VERSION = 1
LINE_LIMIT = 1 << 20
FILE_LIMIT = 64 << 20
MAX_INT64 = (1 << 63) - 1
ACCESS_VALUES = ('free', 'licensed')
EDGE_KINDS = ('within_version', 'cross_version', 'control_law')
WITHIN_RELATIONS = ('related', 'moved-to', 'incorporated-into')
CROSS_RELATIONS = ('equivalent', 'subset', 'superset', 'intersects', 'related')
SOURCE_REVIEWED_KNOWLEDGE = 'reviewed-knowledge'
CODE = re.compile(r'^[a-z][a-z0-9]*(-[a-z0-9]+)*$')
VERSION = re.compile(r'^[0-9a-z]+([.+-][0-9a-z]+)*$')
CITATION = re.compile(r'^[!-~]+( [!-~]+)*$')
RELEASE = re.compile(r'^[0-9]{8}(?:_[1-9][0-9]?)?$')
LAW_REL = re.compile(r'^[0-9]{8}(?:_[1-9][0-9]*)?$')
DATE = re.compile(r'^[0-9]{4}-[0-9]{2}-[0-9]{2}$')
HASH = re.compile(r'^[0-9a-f]{64}$')


def valid_calendar_date(year, month, day):
    try:
        date(year, month, day)
    except ValueError:
        return False
    return True


def valid_frameworks_rel(value):
    return (isinstance(value, str) and RELEASE.fullmatch(value) is not None
            and valid_calendar_date(int(value[:4]), int(value[4:6]), int(value[6:8])))


def valid_law_rel(value):
    return (isinstance(value, str) and LAW_REL.fullmatch(value) is not None
            and valid_calendar_date(int(value[:4]), int(value[4:6]), int(value[6:8])))


def valid_date(value):
    return (isinstance(value, str) and DATE.fullmatch(value) is not None
            and valid_calendar_date(int(value[:4]), int(value[5:7]), int(value[8:10])))


def valid_hash(value):
    return isinstance(value, str) and HASH.fullmatch(value) is not None


def has_space_or_control(value):
    return any(char.isspace() or unicodedata.category(char) == 'Cc' for char in value)


def valid_law_country(value):
    return isinstance(value, str) and value == 'vn'


def valid_version_key(value):
    return (isinstance(value, dict) and set(value) == {'code', 'version'}
            and isinstance(value['code'], str) and CODE.fullmatch(value['code']) is not None
            and isinstance(value['version'], str) and VERSION.fullmatch(value['version']) is not None)


def valid_control_key(value):
    return (isinstance(value, dict) and set(value) == {'code', 'version', 'citation'}
            and isinstance(value['code'], str) and CODE.fullmatch(value['code']) is not None
            and isinstance(value['version'], str) and VERSION.fullmatch(value['version']) is not None
            and isinstance(value['citation'], str) and 1 <= len(value['citation']) <= 64
            and CITATION.fullmatch(value['citation']) is not None)


def valid_law_key(value):
    if not isinstance(value, dict) or set(value) != {'country', 'key', 'anchor'}:
        return False
    country, key, anchor = value['country'], value['key'], value['anchor']
    if not valid_law_country(country) or not isinstance(key, str) or not isinstance(anchor, str):
        return False
    if not key.startswith(country + ':') or len(key) <= 3 or any(char in '#/?\\' for char in key):
        return False
    if has_space_or_control(key) or not anchor or '~' in anchor or has_space_or_control(anchor):
        return False
    for component in anchor.split('/'):
        if '-' not in component:
            return False
        kind, token = component.split('-', 1)
        if not kind or not token or component.lower() != component or not all('a' <= char <= 'z' for char in kind):
            return False
    return True


def check_keys(obj, required, optional=frozenset()):
    return isinstance(obj, dict) and required <= set(obj) <= (required | optional)


def norm_citation(value):
    return value.replace(' ', '').upper()


def validate_edge_key(edge_kind, from_key, to_key, relation, source):
    if not valid_control_key(from_key):
        raise ValueError('invalid edge from key')
    if not isinstance(source, str) or not source:
        raise ValueError('invalid edge source')
    if edge_kind == 'within_version':
        if not valid_control_key(to_key):
            raise ValueError('invalid within_version target')
        if from_key['code'] != to_key['code'] or from_key['version'] != to_key['version']:
            raise ValueError('within_version target version mismatch')
        if from_key == to_key or norm_citation(from_key['citation']) == norm_citation(to_key['citation']):
            raise ValueError('within_version self-link')
        if relation not in WITHIN_RELATIONS:
            raise ValueError('invalid within_version relation')
    elif edge_kind == 'cross_version':
        if not valid_control_key(to_key):
            raise ValueError('invalid cross_version target')
        if from_key['code'] == to_key['code'] and from_key['version'] == to_key['version']:
            raise ValueError('cross_version target must differ in edition')
        if relation not in CROSS_RELATIONS:
            raise ValueError('invalid cross_version relation')
    elif edge_kind == 'control_law':
        if not valid_law_key(to_key):
            raise ValueError('invalid control_law target')
        if relation != 'related':
            raise ValueError('invalid control_law relation')
        if source != SOURCE_REVIEWED_KNOWLEDGE:
            raise ValueError('invalid control_law source')
    else:
        raise ValueError('unknown edge_kind')


def edge_key_tuple(edge_kind, from_key, to_key, relation, source):
    if edge_kind == 'control_law':
        return (from_key['code'], from_key['version'], from_key['citation'], 'law_provision',
                to_key['country'], to_key['key'], to_key['anchor'], relation, source)
    return (from_key['code'], from_key['version'], from_key['citation'], 'control',
            to_key['code'], to_key['version'], to_key['citation'], relation, source)


def scan_jsonl(path, label, visit):
    digest = hashlib.sha256()
    total = 0
    line_num = 0
    with path.open('rb') as stream:
        while True:
            raw = stream.readline(LINE_LIMIT + 1)
            if not raw:
                break
            if len(raw) > LINE_LIMIT:
                raise ValueError(f'{label} line exceeds 1 MiB')
            total += len(raw)
            if total > FILE_LIMIT:
                raise ValueError(f'{label} file exceeds 64 MiB')
            digest.update(raw)
            if not raw.endswith(b'\n'):
                raise ValueError(f'{label} missing trailing LF')
            body = raw[:-1]
            try:
                canonical = canonical_payload(body)
            except ValueError:
                raise ValueError(f'invalid {label} JSON') from None
            if canonical.encode('utf-8') != body:
                raise ValueError(f'{label} line is not canonical JSON')
            try:
                obj = json_parse.loads(canonical)
            except (ValueError, RecursionError):
                raise ValueError(f'invalid {label} JSON') from None
            kind = obj.get('kind')
            if not isinstance(kind, str):
                raise ValueError(f'invalid {label} kind')
            line_num += 1
            visit(line_num, obj, kind)
    if line_num == 0:
        raise ValueError(f'{label} missing header')
    return digest.hexdigest(), total


def check_identity_header(obj, expected_rel):
    if not check_keys(obj, {'kind', 'version', 'rel', 'law_basis'}):
        raise ValueError('invalid identity.jsonl header fields')
    if type(obj['version']) is not int or obj['version'] != FORMAT_VERSION:
        raise ValueError('unsupported identity.jsonl version')
    if not valid_frameworks_rel(obj['rel']) or obj['rel'] != expected_rel:
        raise ValueError('identity.jsonl release differs from request')
    basis = obj['law_basis']
    if not isinstance(basis, dict):
        raise ValueError('invalid identity.jsonl law_basis')
    for country, rel in basis.items():
        if not valid_law_country(country) or not valid_law_rel(rel):
            raise ValueError('invalid identity.jsonl law_basis entry')
    return obj


def check_version_record(obj):
    required = {'kind', 'id', 'name', 'publisher', 'language', 'released', 'ordinal',
                'access', 'licence_kind', 'licence_url', 'supersedes', 'amends'}
    if not check_keys(obj, required):
        raise ValueError('invalid identity.jsonl version fields')
    if not valid_version_key(obj['id']):
        raise ValueError('invalid identity.jsonl version id')
    for field in ('name', 'publisher', 'language'):
        if not isinstance(obj[field], str) or not obj[field]:
            raise ValueError('invalid identity.jsonl version metadata')
    if obj['released'] is not None and not valid_date(obj['released']):
        raise ValueError('invalid identity.jsonl version released date')
    if type(obj['ordinal']) is not int or not 1 <= obj['ordinal'] <= MAX_INT64:
        raise ValueError('invalid identity.jsonl version ordinal')
    if obj['access'] not in ACCESS_VALUES:
        raise ValueError('invalid identity.jsonl version access')
    if not isinstance(obj['licence_kind'], str) or (obj['access'] == 'free' and not obj['licence_kind']):
        raise ValueError('invalid identity.jsonl version licence_kind')
    if obj['licence_url'] is not None and (not isinstance(obj['licence_url'], str) or not obj['licence_url']):
        raise ValueError('invalid identity.jsonl version licence_url')
    for field in ('supersedes', 'amends'):
        ref = obj[field]
        if ref is not None and (not valid_version_key(ref) or ref == obj['id']):
            raise ValueError('invalid identity.jsonl version lineage')
    return (obj['id']['code'], obj['id']['version']), obj['access']


def check_control_record(obj):
    required = {'kind', 'id', 'control_kind', 'parent', 'ordinal', 'status', 'title', 'supersedes', 'amends'}
    if not check_keys(obj, required, {'text'}):
        raise ValueError('invalid identity.jsonl control fields')
    if not valid_control_key(obj['id']):
        raise ValueError('invalid identity.jsonl control id')
    if not isinstance(obj['control_kind'], str) or not obj['control_kind']:
        raise ValueError('invalid identity.jsonl control_kind')
    parent = obj['parent']
    if parent is not None:
        if (not valid_control_key(parent) or parent == obj['id']
                or parent['code'] != obj['id']['code'] or parent['version'] != obj['id']['version']):
            raise ValueError('invalid identity.jsonl control parent')
    if type(obj['ordinal']) is not int or not 1 <= obj['ordinal'] <= MAX_INT64:
        raise ValueError('invalid identity.jsonl control ordinal')
    if not isinstance(obj['status'], str) or not obj['status']:
        raise ValueError('invalid identity.jsonl control status')
    title = obj['title']
    if (not check_keys(title, {'value', 'terms'}) or not isinstance(title['value'], str)
            or title['terms'] != 'pending'):
        raise ValueError('invalid identity.jsonl control title')
    for field in ('supersedes', 'amends'):
        ref = obj[field]
        if ref is not None and (not valid_control_key(ref) or ref == obj['id']):
            raise ValueError('invalid identity.jsonl control lineage')
    has_text = 'text' in obj
    if has_text:
        text = obj['text']
        if not check_keys(text, {'title_original', 'body', 'notes', 'tables'}):
            raise ValueError('invalid identity.jsonl control text fields')
        if not isinstance(text['title_original'], str) or not isinstance(text['body'], str):
            raise ValueError('invalid identity.jsonl control text')
        for field in ('notes', 'tables'):
            if not isinstance(text[field], list) or any(not isinstance(item, str) for item in text[field]):
                raise ValueError('invalid identity.jsonl control text list')
    return (obj['id']['code'], obj['id']['version']), obj['id']['citation'], has_text


def check_edge_record(obj):
    required = {'kind', 'edge_kind', 'from', 'to', 'relation', 'source', 'resolved'}
    if not check_keys(obj, required, {'evidence'}):
        raise ValueError('invalid identity.jsonl edge fields')
    edge_kind = obj['edge_kind']
    validate_edge_key(edge_kind, obj['from'], obj['to'], obj['relation'], obj['source'])
    if type(obj['resolved']) is not bool:
        raise ValueError('invalid identity.jsonl edge resolved')
    has_evidence = 'evidence' in obj
    if has_evidence:
        if not obj['resolved'] or not isinstance(obj['evidence'], str) or not obj['evidence']:
            raise ValueError('invalid identity.jsonl edge evidence')
    if edge_kind == 'control_law' and (not obj['resolved'] or not has_evidence):
        raise ValueError('control_law edge requires resolved and evidence')
    return edge_key_tuple(edge_kind, obj['from'], obj['to'], obj['relation'], obj['source']), edge_kind, has_evidence


def validate_identity(path, expected_rel):
    header = None
    versions = {}
    controls = []
    edges = []
    previous_tuple = None

    def visit(line_num, obj, kind):
        nonlocal header, previous_tuple
        if line_num == 1:
            if kind != 'header':
                raise ValueError('identity.jsonl first line must be header')
            header = check_identity_header(obj, expected_rel)
            return
        if kind == 'header':
            raise ValueError('identity.jsonl repeated header')
        if kind == 'control':
            ver_key, citation, has_text = check_control_record(obj)
            row_tuple = ('control', ver_key[0], ver_key[1], citation)
            controls.append((ver_key, has_text))
        elif kind == 'edge':
            key_tuple, edge_kind, has_evidence = check_edge_record(obj)
            row_tuple = ('edge', *key_tuple)
            edges.append((edge_kind, obj['from'], obj['to'], has_evidence))
        elif kind == 'version':
            ver_key, access = check_version_record(obj)
            row_tuple = ('version', ver_key[0], ver_key[1])
            versions[ver_key] = access
        else:
            raise ValueError('unknown identity.jsonl record kind')
        if previous_tuple is not None and row_tuple <= previous_tuple:
            raise ValueError('identity.jsonl records out of order or duplicate')
        previous_tuple = row_tuple

    digest, size = scan_jsonl(path, 'identity.jsonl', visit)
    for ver_key, has_text in controls:
        access = versions.get(ver_key)
        if access is None:
            raise ValueError('identity.jsonl control references missing version')
        if access == 'free' and not has_text:
            raise ValueError('identity.jsonl free control missing text')
        if access == 'licensed' and has_text:
            raise ValueError('identity.jsonl licensed control must omit text')
    for edge_kind, from_key, to_key, has_evidence in edges:
        if edge_kind == 'control_law':
            if to_key['country'] not in header['law_basis']:
                raise ValueError('identity.jsonl control_law country missing from law_basis')
        elif has_evidence:
            from_ver = (from_key['code'], from_key['version'])
            to_ver = (to_key['code'], to_key['version'])
            if versions.get(from_ver) != 'free' or versions.get(to_ver) != 'free':
                raise ValueError('identity.jsonl non-law edge evidence requires free endpoints')
    return digest, size, header
