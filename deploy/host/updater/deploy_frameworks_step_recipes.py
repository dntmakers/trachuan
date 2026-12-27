import re

if __package__:
    from .deploy_recipe_numbers import integer, same_json
else:
    from recipe_numbers import integer, same_json


HASH = re.compile(r'[0-9a-f]{64}')
GAPS = {
    'knowledge_stale': {'class': 'public', 'blocking': 'never'},
    'mapping_unresolved': {'class': 'public', 'blocking': 'never'},
    'mapping_dropped': {'class': 'public', 'blocking': 'never'},
    'title_missing': {'class': 'public', 'blocking': 'licensed'},
    'ocr_blocked': {'class': 'text', 'blocking': 'always'},
    'ocr_flagged': {'class': 'text', 'blocking': 'never'},
    'text_incomplete': {'class': 'text', 'blocking': 'never'},
    'chunk_omission': {'class': 'text', 'blocking': 'never'},
    'embedding_input_too_long': {'class': 'text', 'blocking': 'never'},
    'embedding_input_bytes_exceeded': {'class': 'text', 'blocking': 'never'},
}
FORMS = {'citation': '^[!-~]+( [!-~]+)*$', 'citation_max_bytes': 64, 'citation_min_bytes': 1,
         'code': '^[a-z][a-z0-9]*(-[a-z0-9]+)*$', 'version': '^[0-9a-z]+([.+-][0-9a-z]+)*$'}
LAYOUT_FLAGS = ['-layout', '-enc', 'UTF-8', '-eol', 'unix', '-', '-']
BBOX_FLAGS = ['-bbox-layout', '-enc', 'UTF-8', '-eol', 'unix', '-', '-']
BINDING_FIELDS = {'id', 'revision', 'layout', 'bbox', 'source_sha256', 'replacement', 'replacement_count'}
BINDING_OPTIONAL = {'edition_code', 'edition_version', 'amends_code', 'amends_version'}
COMBINATIONS = {(2, 2, 5, 'controls/1'), (2, 3, 6, 'controls/1'), (2, 4, 7, 'controls/1'), (3, 4, 8, 'controls/2')}
OCR_GATES = {6: 1, 7: 2, 8: 2}
CHUNK_1 = {'name': 'chunk', 'version': 1, 'parameters': {'limit': 512, 'prefix_format_version': 1, 'schema': 'chunks/1'}}


def unicode_valid(value):
    pending = [(value, 0)]
    while pending:
        item, depth = pending.pop()
        if depth > 64:
            return False
        if isinstance(item, str):
            try:
                item.encode('utf-8')
            except UnicodeEncodeError:
                return False
        elif isinstance(item, list):
            pending.extend((child, depth + 1) for child in item)
        elif isinstance(item, dict):
            if any(not isinstance(key, str) for key in item):
                return False
            pending.extend((key, depth) for key in item)
            pending.extend((child, depth + 1) for child in item.values())
    return True


def snapshot(params, version):
    expected = {'gap_kinds': GAPS, 'public_floors': 'sources/frameworks-floors.yaml',
                'previous_report': 'trachuan/previous-report.json'}
    if version > 2:
        expected['ocr_selection'] = version - 2
    return same_json(params, expected) and (version == 2 or type(params.get('ocr_selection')) is int)


def binding(value, version):
    required = BINDING_FIELDS | ({'ocr_pages'} if version > 5 else set())
    if not isinstance(value, dict) or not required <= set(value) or set(value) - required - BINDING_OPTIONAL:
        return False
    if any(not isinstance(value[key], str) or not value[key] for key in ('id', 'revision')):
        return False
    if any(not isinstance(value[key], str) or not value[key] for key in BINDING_OPTIONAL if key in value):
        return False
    if type(value['layout']) is not bool or type(value['bbox']) is not bool:
        return False
    if version > 5 and (type(value['ocr_pages']) is not bool or value['ocr_pages'] and (value['layout'] or value['bbox'])):
        return False
    source = value['source_sha256']
    if not isinstance(source, str) or source and HASH.fullmatch(source) is None:
        return False
    replacement, count = value['replacement'], value['replacement_count']
    if not integer(replacement) or not integer(count):
        return False
    return count == 0 if replacement == 0 else replacement == 7 and value['bbox'] and count > 0


def parse(params, version):
    required = {'schema', 'csa_normalization', 'pdf_extractor_version', 'pdf_layout_flags', 'pdf_bbox_flags', 'parsers'}
    if version > 5:
        required |= {'ocr_gate', 'ocr_waivers'}
    if not isinstance(params, dict) or not required <= set(params) or set(params) - required - {'pdf_runtime_sha256'}:
        return False
    if (params['schema'] != ('controls/1' if version < 8 else 'controls/2') or params['csa_normalization'] != 'trim-replace-linebreaks/1'
            or params['pdf_extractor_version'] not in ('26.11.0', '26.12.0')
            or params['pdf_layout_flags'] != LAYOUT_FLAGS or params['pdf_bbox_flags'] != BBOX_FLAGS):
        return False
    if version > 5 and (type(params['ocr_gate']) is not int or params['ocr_gate'] != OCR_GATES[version]
                        or type(params['ocr_waivers']) is not int or params['ocr_waivers'] != 1):
        return False
    parsers = params['parsers']
    if not isinstance(parsers, list) or not parsers or any(not binding(item, version) for item in parsers):
        return False
    ids = [item['id'] for item in parsers]
    hashes = [item['source_sha256'] for item in parsers if item['source_sha256']]
    if ids != sorted(set(ids)) or len(hashes) != len(set(hashes)):
        return False
    runtime = params.get('pdf_runtime_sha256')
    if any(item['layout'] or item['bbox'] for item in parsers):
        return isinstance(runtime, str) and HASH.fullmatch(runtime) is not None
    return 'pdf_runtime_sha256' not in params


def relate(params, version):
    expected = {'business_key_forms': FORMS, 'mapping_scope': 'cross-version/2',
                'gap_counts': 'kind-version-subject/1', 'schema': 'edges/' + str(version - 3)}
    if version == 6:
        expected.update(mapping_scope='typed/1', gap_counts='kind-version-subject-detail/1', knowledge_rules_version='knowledge/1')
    return same_json(params, expected)


def check_steps(steps, schema_version):
    names = ('snapshot', 'parse', 'relate', 'chunk', 'embed')
    if not isinstance(steps, dict) or set(steps) != set(names):
        raise ValueError('invalid frameworks step recipe set')
    for name in names:
        check_step(name, steps[name])
    row = (schema_version, steps['snapshot']['version'], steps['parse']['version'], steps['parse']['parameters']['schema'])
    if type(schema_version) is not int or row not in COMBINATIONS:
        raise ValueError('invalid frameworks release combination')


def check_step(name, value):
    versions = {'snapshot': (2, 3, 4), 'parse': (5, 6, 7, 8), 'relate': (4, 5, 6), 'chunk': (1,), 'embed': (1,)}
    if (name not in versions or not isinstance(value, dict) or not unicode_valid(value) or set(value) != {'name', 'version', 'parameters'}
            or value['name'] != name or type(value['version']) is not int or value['version'] not in versions[name]):
        raise ValueError('invalid frameworks ' + name + ' recipe')
    params, version = value['parameters'], value['version']
    if name == 'snapshot':
        valid = snapshot(params, version) if isinstance(params, dict) else False
    elif name == 'parse':
        valid = parse(params, version)
    elif name == 'relate':
        valid = relate(params, version)
    elif name == 'chunk':
        valid = isinstance(params, dict) and set(params) == {'schema', 'limit', 'prefix_format_version'}
        valid = valid and params['schema'] == CHUNK_1['parameters']['schema'] and type(params['limit']) is int
        valid = valid and params['limit'] == CHUNK_1['parameters']['limit'] and type(params['prefix_format_version']) is int
        valid = valid and params['prefix_format_version'] == CHUNK_1['parameters']['prefix_format_version']
    else:
        valid = same_json(params, {'embedding_recipe_hash': '13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec',
                                   'law_stage_recipe_hash': '11496930ffabf11a1ffd3b3f31cf155f616d15ef6272a5ff35373ba917a2338d'})
    if not valid:
        raise ValueError('invalid frameworks ' + name + ' recipe')
