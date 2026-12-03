from frameworks_downstream import (ACCESS_VALUES, FORMAT_VERSION, check_keys, edge_key_tuple, scan_jsonl,
                                   valid_control_key, valid_frameworks_rel, valid_hash, valid_version_key,
                                   validate_edge_key)

VERSION_FIELDS = frozenset(('access', 'language', 'licence_kind', 'licence_url', 'name', 'ordinal', 'publisher', 'released'))
CONTROL_FIELDS = frozenset(('control_kind', 'ordinal', 'parent', 'status', 'text', 'title'))
EDGE_FIELDS = frozenset(('evidence', 'resolved'))
LINEAGE_CHANGES = ('added', 'removed')


def check_field_set(fields, allowed):
    if not isinstance(fields, list) or not fields:
        raise ValueError('invalid changes.jsonl fields set')
    previous = None
    for item in fields:
        if not isinstance(item, str) or item not in allowed:
            raise ValueError('unknown changes.jsonl changed field')
        if previous is not None and item <= previous:
            raise ValueError('changes.jsonl fields must be strictly sorted and unique')
        previous = item


def check_changes_header(obj, expected_rel):
    if not check_keys(obj, {'kind', 'version', 'rel', 'previous', 'baseline'}):
        raise ValueError('invalid changes.jsonl header fields')
    if type(obj['version']) is not int or obj['version'] != FORMAT_VERSION:
        raise ValueError('unsupported changes.jsonl version')
    if not valid_frameworks_rel(obj['rel']) or obj['rel'] != expected_rel:
        raise ValueError('changes.jsonl release differs from request')
    if type(obj['baseline']) is not bool:
        raise ValueError('invalid changes.jsonl baseline')
    previous = obj['previous']
    if obj['baseline']:
        if previous is not None:
            raise ValueError('baseline changes.jsonl must have null previous')
        return obj
    if not check_keys(previous, {'rel', 'identity_sha256'}):
        raise ValueError('invalid changes.jsonl previous reference')
    if not valid_frameworks_rel(previous['rel']) or previous['rel'] == obj['rel']:
        raise ValueError('invalid changes.jsonl previous release')
    if not valid_hash(previous['identity_sha256']):
        raise ValueError('invalid changes.jsonl previous identity hash')
    return obj


def version_tuple(key):
    return (key['code'], key['version'])


def control_tuple(key):
    return (key['code'], key['version'], key['citation'])


def check_change_record(kind, obj, seen):
    if kind in ('version_added', 'version_removed'):
        if not check_keys(obj, {'kind', 'id'}) or not valid_version_key(obj['id']):
            raise ValueError('invalid changes.jsonl version record')
        entity = version_tuple(obj['id'])
        if entity in seen['version']:
            raise ValueError('conflicting or duplicate version change')
        seen['version'].add(entity)
        return (kind, *entity)
    if kind == 'version_changed':
        if not check_keys(obj, {'kind', 'id', 'fields'}, {'access'}) or not valid_version_key(obj['id']):
            raise ValueError('invalid changes.jsonl version_changed record')
        check_field_set(obj['fields'], VERSION_FIELDS)
        if 'access' in obj['fields']:
            access = obj.get('access')
            if (not check_keys(access, {'before', 'after'})
                    or access['before'] not in ACCESS_VALUES or access['after'] not in ACCESS_VALUES
                    or access['before'] == access['after']):
                raise ValueError('invalid changes.jsonl version_changed access')
        elif 'access' in obj:
            raise ValueError('unexpected changes.jsonl access field')
        entity = version_tuple(obj['id'])
        if entity in seen['version']:
            raise ValueError('conflicting or duplicate version change')
        seen['version'].add(entity)
        return (kind, *entity)
    if kind in ('control_added', 'control_removed'):
        if not check_keys(obj, {'kind', 'id'}) or not valid_control_key(obj['id']):
            raise ValueError('invalid changes.jsonl control record')
        entity = control_tuple(obj['id'])
        if entity in seen['control']:
            raise ValueError('conflicting or duplicate control change')
        seen['control'].add(entity)
        return (kind, *entity)
    if kind == 'control_changed':
        if not check_keys(obj, {'kind', 'id', 'fields'}) or not valid_control_key(obj['id']):
            raise ValueError('invalid changes.jsonl control_changed record')
        check_field_set(obj['fields'], CONTROL_FIELDS)
        entity = control_tuple(obj['id'])
        if entity in seen['control']:
            raise ValueError('conflicting or duplicate control change')
        seen['control'].add(entity)
        return (kind, *entity)
    if kind in ('version_superseded', 'version_amended'):
        if (not check_keys(obj, {'kind', 'successor', 'predecessor', 'change'})
                or not valid_version_key(obj['successor']) or not valid_version_key(obj['predecessor'])
                or obj['successor'] == obj['predecessor'] or obj['change'] not in LINEAGE_CHANGES):
            raise ValueError('invalid changes.jsonl version lineage record')
        succ, pred = version_tuple(obj['successor']), version_tuple(obj['predecessor'])
        key = (kind, succ, pred)
        if key in seen['version_lineage']:
            raise ValueError('conflicting or duplicate version lineage change')
        seen['version_lineage'].add(key)
        return (kind, *succ, *pred, obj['change'])
    if kind in ('control_superseded', 'control_amended'):
        if (not check_keys(obj, {'kind', 'successor', 'predecessor', 'change'})
                or not valid_control_key(obj['successor']) or not valid_control_key(obj['predecessor'])
                or obj['successor'] == obj['predecessor'] or obj['change'] not in LINEAGE_CHANGES):
            raise ValueError('invalid changes.jsonl control lineage record')
        succ, pred = control_tuple(obj['successor']), control_tuple(obj['predecessor'])
        key = (kind, succ, pred)
        if key in seen['control_lineage']:
            raise ValueError('conflicting or duplicate control lineage change')
        seen['control_lineage'].add(key)
        return (kind, *succ, *pred, obj['change'])
    if kind in ('edge_added', 'edge_removed', 'edge_changed'):
        required = {'kind', 'edge_kind', 'from', 'to', 'relation', 'source'}
        if kind == 'edge_changed':
            required = required | {'fields'}
        if not check_keys(obj, required):
            raise ValueError('invalid changes.jsonl edge record')
        validate_edge_key(obj['edge_kind'], obj['from'], obj['to'], obj['relation'], obj['source'])
        if kind == 'edge_changed':
            check_field_set(obj['fields'], EDGE_FIELDS)
        edge_key = edge_key_tuple(obj['edge_kind'], obj['from'], obj['to'], obj['relation'], obj['source'])
        if edge_key in seen['edge']:
            raise ValueError('conflicting or duplicate edge change')
        seen['edge'].add(edge_key)
        return (kind, *edge_key)
    raise ValueError('unknown changes.jsonl record kind')


def validate_changes(path, expected_rel):
    header = None
    previous_tuple = None
    seen = dict(version=set(), control=set(), edge=set(), version_lineage=set(), control_lineage=set())

    def visit(line_num, obj, kind):
        nonlocal header, previous_tuple
        if line_num == 1:
            if kind != 'header':
                raise ValueError('changes.jsonl first line must be header')
            header = check_changes_header(obj, expected_rel)
            return
        if kind == 'header':
            raise ValueError('changes.jsonl repeated header')
        if header['baseline']:
            raise ValueError('baseline changes.jsonl must have zero records')
        row_tuple = check_change_record(kind, obj, seen)
        if previous_tuple is not None and row_tuple <= previous_tuple:
            raise ValueError('changes.jsonl records out of order or duplicate')
        previous_tuple = row_tuple

    digest, size = scan_jsonl(path, 'changes.jsonl', visit)
    return digest, size, header
