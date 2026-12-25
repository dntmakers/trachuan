import json_parse

from recipe_numbers import fold_key, signing_number
from signing import unique_object


class Token:
    def __init__(self, value):
        self.value = value


def parse(data):
    def invalid(value):
        raise ValueError('invalid JSON constant')
    return json_parse.loads(data, parse_int=Token, parse_float=Token,
                            object_pairs_hook=unique_object, parse_constant=invalid)


def recipe(value, kind):
    if not isinstance(value, dict):
        return False
    pending = [(value, kind, (), 0)]
    while pending:
        item, current, path, depth = pending.pop()
        if depth > 64:
            return False
        if isinstance(item, Token):
            number_kind = 'opaque'
            if (current == 'lexical' and path in (('k1',), ('b',)) or
                    current == 'retrieval' and path in (('rrf', 'dense_weight'), ('rrf', 'lexical_weight'),
                                                         ('rrf', 'routed_lexical_weight'), ('abstention', 'threshold'),
                                                         ('abstention', 'entitled_threshold'))):
                number_kind = 'float'
            if not signing_number(item.value, number_kind):
                return False
        elif isinstance(item, dict):
            if any(any(not 0x20 <= ord(char) <= 0x7e for char in key) for key in item):
                return False
            keys = [fold_key(key) for key in item]
            if len(set(keys)) != len(keys):
                return False
            for key, child in item.items():
                nested = None if current == 'chunk' else {'lexical_recipe': 'lexical', 'retrieval_recipe': 'retrieval',
                          'chunk_recipe': 'chunk', 'dense_recipe': 'dense'}.get(key)
                pending.append((child, nested or current, () if nested else path + (key,), depth + 1))
        elif isinstance(item, list):
            pending.extend((child, current, path, depth + 1) for child in item)
    return True


def recipe_json(data, kind):
    return recipe(parse(data), kind)


def named_recipes(value):
    pending = [value]
    while pending:
        item = pending.pop()
        if isinstance(item, dict):
            for key, child in item.items():
                kind = {'dense_recipe': 'dense', 'chunk_recipe': 'chunk', 'lexical_recipe': 'lexical',
                        'retrieval_recipe': 'retrieval'}.get(key)
                if kind is not None and isinstance(child, (dict, list)) and not recipe(child, kind):
                    return False
                pending.append(child)
        elif isinstance(item, list):
            pending.extend(item)
    return True


def law(row_data, report_data, manifest_data=None):
    row, report = parse(row_data), parse(report_data)
    manifest = parse(manifest_data) if manifest_data is not None else None
    names = ('dense', 'chunk', 'lexical', 'retrieval')
    if (not isinstance(row, dict) or not isinstance(report, dict) or
            {key for key in row if key.endswith('_recipe')} != {name + '_recipe' for name in names} or
            not isinstance(row.get('recipe_hash_inputs'), dict) or
            set(row['recipe_hash_inputs']) != {'query', 'document', 'chunk', 'lexical', 'retrieval'} or
            not isinstance(report.get('recipes'), dict) or
            set(report['recipes']) != {'query', 'document', 'chunk', 'lexical', 'retrieval'} or
            manifest is not None and (not isinstance(manifest, dict) or not isinstance(manifest.get('recipes'), dict) or
                                      set(manifest['recipes']) != set(names))):
        raise ValueError('invalid law recipe fields')
    for name in names:
        if not recipe(row[name + '_recipe'], name) or (manifest is not None and not recipe(manifest['recipes'][name], name)):
            raise ValueError('noncanonical law recipe number')
    if not named_recipes(report):
        raise ValueError('noncanonical law report recipe number')
    for name, raw in row['recipe_hash_inputs'].items():
        kind = name if name in ('chunk', 'lexical', 'retrieval') else 'dense'
        if not recipe_json(raw, kind):
            raise ValueError('noncanonical law recipe hash input number')


def frameworks(paths):
    from frameworks_release import check_build_record
    row, build, evaluate, report = (parse(paths[name].read_bytes()) for name in
                                     ('release.json', 'build.json', 'evaluate.json', 'report.json'))
    check_build_record(build)
    expected_hashes = {'snapshot', 'parse', 'relate', 'chunk', 'embed', 'build', 'evaluate'}
    row_names = ('snapshot', 'parse', 'relate', 'chunk', 'embed', 'dense', 'lexical', 'retrieval')
    if (not isinstance(row, dict) or not isinstance(report, dict) or
            {key for key in row if key.endswith('_recipe')} != {name + '_recipe' for name in row_names} or
            not isinstance(report.get('recipe_hashes'), dict) or set(report['recipe_hashes']) != expected_hashes):
        raise ValueError('invalid frameworks recipe keys')
    for name in row_names:
        if not recipe(row[name + '_recipe'], name):
            raise ValueError('noncanonical frameworks recipe number')
    for value, kind in ((build['recipe'], 'build'), (build['retrieval_recipe'], 'retrieval'),
                        (evaluate['recipe'], 'evaluate')):
        if not recipe(value, kind):
            raise ValueError('noncanonical frameworks artifact recipe number')
    if not named_recipes(report):
        raise ValueError('noncanonical frameworks report recipe number')
    for key in ('threshold', 'entitled_threshold'):
        if key in report and isinstance(report[key], Token) and not signing_number(report[key].value, 'float'):
            raise ValueError('noncanonical frameworks report threshold')
