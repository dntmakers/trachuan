from datetime import date
import hashlib
from typing import NamedTuple

from corpus_manifest import sha256
from frameworks_downstream import validate_identity
from frameworks_downstream_changes import validate_changes
from recipe_numbers import admissible_recipe, integer, parse_float, same_json
from frameworks_recipe_shapes import check_index, check_retrieval
from frameworks_recipes import decode, decode_floats, parse, recipe_sha256
from frameworks_steps import check_steps
from manifest import require_match

BUCKET = 'trachuan-frameworks-releases'
RELEASE = r'[0-9]{8}(?:_[1-9][0-9]?)?'
HASH = r'[0-9a-f]{64}'
LIMITS = {'frameworks.dump': 16 * 1024**3, 'build.json': 16 * 1024**2, 'evaluate.json': 16 * 1024**2,
          'report.json': 16 * 1024**2, 'identity.jsonl': 64 * 1024**2, 'changes.jsonl': 64 * 1024**2,
          'release.json': 16 * 1024**2}
SIGNABLE_PAIRS = frozenset({(2, 2)})
ROW_STEPS = ('snapshot', 'parse', 'relate', 'chunk', 'embed')
CASE_TEXT = ('code', 'version')
CASE_NUMBERS = ('accepted', 'rejected', 'unverified', 'out_of_release')
SCHEMA_SHA256 = {2: 'b23a9a9635b510c24a9ec23bcc28249d069d3e6b0d3b864e6f0a3712ad8ea351',
                 3: '766c367768bbca7716dc385000b5ed219234d0c1e541e47c2e1a44ea13827fd0'}


class Facts(NamedTuple):
    row: dict
    report: dict
    dump_sha256: str
    dump_size: int
    report_sha256: str
    build_sha256: str
    files: dict
    downstream: dict
    retrieval_recipe: dict
    downstream_previous: dict | None = None
    dump_projection_sha256: str | None = None
    dump_recipes_plain: bool | None = None


def release_id(rel):
    require_match(RELEASE, rel, 'frameworks release')
    date(int(rel[:4]), int(rel[4:6]), int(rel[6:8]))


def report_id(value):
    require_match(HASH, value, 'report SHA-256')


def schema_version(value):
    if type(value) is not int or value not in SCHEMA_SHA256:
        raise ValueError('unsupported frameworks schema version')
    return value


def object_key(rel, name):
    return f'frameworks/{rel}/{name}'


def object_size(path, name):
    size = path.stat().st_size
    if size <= 0 or size > LIMITS[name]:
        raise ValueError('invalid object size: ' + name)
    return size


def fold_char(char):
    folded = char.casefold()
    if len(folded) == 1:
        return folded
    lowered = char.lower()
    return lowered if len(lowered) == 1 else char


def fold_name(key):
    return ''.join(map(fold_char, key))


def check_key_aliases(value, name):
    pending = [value]
    while pending:
        item = pending.pop()
        if isinstance(item, dict):
            if len({fold_name(key) for key in item}) != len(item):
                raise ValueError(name + ' keys differ only by letter case')
            pending.extend(item.values())
        elif isinstance(item, list):
            pending.extend(item)


def read_json(paths, name):
    object_size(paths[name], name)
    data = paths[name].read_bytes()
    parse(data, parse_float=parse_float)
    value, numbers = decode(data), decode_floats(data)
    if not isinstance(value, dict):
        raise ValueError('invalid JSON object: ' + name)
    if name in ('report.json', 'build.json'):
        check_key_aliases(value, name)
    return data, value, numbers


def check_case_counts(record, name):
    error = f'invalid {name} case_counts'
    counts = record.get('case_counts')
    if not isinstance(counts, list):
        raise ValueError(error)
    previous = None
    for entry in counts:
        if not isinstance(entry, dict) or set(entry) != {*CASE_TEXT, *CASE_NUMBERS}:
            raise ValueError(error)
        if any(not isinstance(entry[field], str) for field in CASE_TEXT):
            raise ValueError(error)
        if any(not integer(entry[field]) or entry[field] < 0 for field in CASE_NUMBERS):
            raise ValueError(error)
        if not any(entry[field] for field in CASE_NUMBERS):
            raise ValueError(error)
        key = tuple(entry[field] for field in CASE_TEXT)
        try:
            ''.join(key).encode('utf-8')
        except UnicodeEncodeError as exc:
            raise ValueError(error) from exc
        if previous is not None and key <= previous:
            raise ValueError(error)
        previous = key
    return counts


def check_previous(previous):
    if previous is None:
        return
    if not isinstance(previous, dict) or set(previous) != {'rel', 'report_sha256'}:
        raise ValueError('invalid previous reference')
    release_id(previous['rel'])
    require_match(HASH, previous['report_sha256'], 'previous report hash')


def check_downstream(value):
    if not isinstance(value, dict) or set(value) != {'version', 'identity_sha256', 'changes_sha256', 'previous'}:
        raise ValueError('invalid build downstream')
    if type(value['version']) is not int or value['version'] != 1:
        raise ValueError('invalid build downstream version')
    require_match(HASH, value['identity_sha256'], 'downstream identity hash')
    require_match(HASH, value['changes_sha256'], 'downstream changes hash')
    previous = value['previous']
    if previous is not None:
        if not isinstance(previous, dict) or set(previous) != {'rel', 'manifest_sha256', 'identity_sha256'}:
            raise ValueError('invalid build downstream previous')
        release_id(previous['rel'])
        require_match(HASH, previous['manifest_sha256'], 'downstream previous manifest hash')
        require_match(HASH, previous['identity_sha256'], 'downstream previous identity hash')
    return dict(version=1, identity_sha256=value['identity_sha256'], changes_sha256=value['changes_sha256']), previous


def check_predecessor_bindings(rel, report_previous, downstream_previous, changes_header):
    if report_previous is None:
        if downstream_previous is not None:
            raise ValueError('unexpected downstream previous reference')
        if not changes_header['baseline'] or changes_header['previous'] is not None:
            raise ValueError('changes.jsonl bootstrap binding differs from report')
        return
    if report_previous['rel'] == rel:
        raise ValueError('report previous release equals release')
    if downstream_previous is None:
        raise ValueError('missing downstream previous reference')
    if downstream_previous['rel'] != report_previous['rel']:
        raise ValueError('downstream previous release differs from report')
    if changes_header['baseline'] or changes_header['previous'] is None:
        raise ValueError('changes.jsonl previous binding missing')
    if changes_header['previous']['rel'] != downstream_previous['rel']:
        raise ValueError('changes.jsonl previous release differs from build.json')
    if changes_header['previous']['identity_sha256'] != downstream_previous['identity_sha256']:
        raise ValueError('changes.jsonl previous identity hash differs from build.json')


def check_recipes(report, row_numbers, build_numbers, evaluate_numbers, exact_row, exact_build, exact_evaluate):
    hashes = report.get('recipe_hashes')
    if not isinstance(hashes, dict):
        raise ValueError('missing recipe hashes')
    sources = {name: row_numbers.get(name + '_recipe') for name in ROW_STEPS}
    sources['build'] = build_numbers.get('recipe')
    sources['evaluate'] = evaluate_numbers.get('recipe')
    exact_sources = {name: exact_row.get(name + '_recipe') for name in ROW_STEPS}
    exact_sources.update(build=exact_build.get('recipe'), evaluate=exact_evaluate.get('recipe'))
    for name, recipe in sources.items():
        exact = exact_sources[name]
        if name in ('build', 'evaluate') and (not isinstance(exact, dict) or
                set(exact) != {'name', 'version', 'parameters'} or exact['name'] != name or
                not integer(exact['version']) or not isinstance(exact['parameters'], dict)):
            raise ValueError('invalid frameworks ' + name + ' recipe')
        if not admissible_recipe(exact) or not same_json(exact, recipe):
            raise ValueError(name + ' recipe numbers do not survive float64')
        require_match(HASH, hashes.get(name), name + ' recipe hash')
        if recipe_sha256(recipe) != hashes[name]:
            raise ValueError(name + ' recipe differs from report')


def require_signable_retrieval(retrieval):
    if (not isinstance(retrieval, dict) or type(retrieval.get('version')) is not int
            or (retrieval['version'], retrieval['version']) not in SIGNABLE_PAIRS):
        raise ValueError('frameworks recipe pair is not signable')


def check_readable_pair(recipe, draft, measured, row):
    sources = (recipe, draft, measured, row)
    if any(not isinstance(source, dict) or type(source.get('version')) is not int for source in sources):
        raise ValueError('missing or invalid signable recipe version')
    pair = (recipe['version'], measured['version'])
    if pair not in {(2, 2), (4, 4)} or draft['version'] != pair[1] or row['version'] != pair[1]:
        raise ValueError('frameworks recipe pair is not signable')
    check_retrieval(draft, pair[1], False)
    check_retrieval(measured, pair[1], True)
    check_retrieval(row, pair[1], True)
    if not same_json(draft['source'], measured['source']):
        raise ValueError('frameworks retrieval source differs from draft')
    if pair == (4, 4) and not same_json(draft['families'], measured['families']):
        raise ValueError('frameworks retrieval families differ from draft')


def check_build_record(value):
    if not isinstance(value, dict):
        raise ValueError('frameworks build record must be an object')
    if any(fold_name(key) == 'proof_mode' for key in value):
        raise ValueError('frameworks proof mode is not signable')


def validate_release(rel, paths):
    release_id(rel)
    if set(paths) != set(LIMITS):
        raise ValueError('invalid frameworks object set')
    report_bytes, report, _ = read_json(paths, 'report.json')
    build_bytes, build, build_numbers = read_json(paths, 'build.json')
    check_build_record(build)
    evaluate_bytes, _, evaluate_numbers = read_json(paths, 'evaluate.json')
    row_bytes, row, row_numbers = read_json(paths, 'release.json')
    if report.get('quality_pass') is not True:
        raise ValueError('report quality_pass must be true')
    dump_size = object_size(paths['frameworks.dump'], 'frameworks.dump')
    dump_sha256 = sha256(paths['frameworks.dump'])
    if report.get('dump_sha256') != dump_sha256:
        raise ValueError('report dump hash differs from dump')
    dump = build.get('dump')
    if not isinstance(dump, dict) or dump.get('sha256') != dump_sha256:
        raise ValueError('build manifest dump hash differs from dump')
    build_sha256 = hashlib.sha256(build_bytes).hexdigest()
    if report.get('build_manifest_sha256') != build_sha256:
        raise ValueError('report build manifest hash differs from build.json')
    if report.get('rel') != rel or row.get('rel') != rel:
        raise ValueError('release identity differs from request')
    if row.get('kind') != 'frameworks':
        raise ValueError('release row is not a frameworks release')
    comparison_row = parse(row_bytes, parse_float=parse_float)
    comparison_build = parse(build_bytes, parse_float=parse_float)
    recipe = comparison_build.get('recipe')
    parameters = recipe.get('parameters') if isinstance(recipe, dict) else None
    for field in ('dense_recipe', 'lexical_recipe'):
        if not isinstance(parameters, dict) or field not in parameters or field not in comparison_row:
            raise ValueError(field)
    check_index(comparison_row['dense_recipe'], comparison_row['lexical_recipe'])
    check_index(parameters['dense_recipe'], parameters['lexical_recipe'])
    for field in ('schema_version', 'dense_recipe', 'lexical_recipe', 'retrieval_recipe'):
        source = comparison_build if field == 'retrieval_recipe' else parameters
        if (not isinstance(source, dict) or field not in source or field not in comparison_row
                or not same_json(comparison_row[field], source[field])):
            raise ValueError(field)
    check_readable_pair(recipe, parameters.get('retrieval_recipe'), comparison_build['retrieval_recipe'],
                        comparison_row['retrieval_recipe'])
    abstention = comparison_build['retrieval_recipe']['abstention']
    comparison_report = parse(report_bytes, parse_float=parse_float)
    if check_case_counts(comparison_report, 'report.json') != check_case_counts(comparison_build, 'build.json'):
        raise ValueError('report case counts differ from build.json')
    if (build.get('calibration_sha256') != abstention['calibration_sha256'] or
            report.get('calibration_sha256') != abstention['calibration_sha256'] or
            not same_json(comparison_report.get('threshold'), abstention['threshold'])):
        raise ValueError('frameworks calibration differs from measured retrieval recipe')
    version = schema_version(comparison_row['schema_version'])
    if schema_version(parameters['schema_version']) != version:
        raise ValueError('schema_version')
    if parameters.get('schema_sha256') != SCHEMA_SHA256[version]:
        raise ValueError('schema_sha256')
    check_steps({name: comparison_row.get(name + '_recipe') for name in ROW_STEPS}, version)
    check_recipes(report, row_numbers, build_numbers, evaluate_numbers, comparison_row, comparison_build,
                  parse(evaluate_bytes, parse_float=parse_float))
    downstream, downstream_previous = check_downstream(build.get('downstream'))
    if 'previous' not in report:
        raise ValueError('report previous reference missing')
    check_previous(report['previous'])
    object_size(paths['identity.jsonl'], 'identity.jsonl')
    object_size(paths['changes.jsonl'], 'changes.jsonl')
    identity_sha256, identity_size, _ = validate_identity(paths['identity.jsonl'], rel)
    if identity_sha256 != downstream['identity_sha256']:
        raise ValueError('identity.jsonl differs from build.json downstream')
    changes_sha256, changes_size, changes_header = validate_changes(paths['changes.jsonl'], rel)
    if changes_sha256 != downstream['changes_sha256']:
        raise ValueError('changes.jsonl differs from build.json downstream')
    check_predecessor_bindings(rel, report['previous'], downstream_previous, changes_header)
    files = {name: (hashlib.sha256(data).hexdigest(), len(data))
             for name, data in (('build.json', build_bytes), ('evaluate.json', evaluate_bytes),
                                ('report.json', report_bytes), ('release.json', row_bytes))}
    files['frameworks.dump'] = (dump_sha256, dump_size)
    files['identity.jsonl'] = (identity_sha256, identity_size)
    files['changes.jsonl'] = (changes_sha256, changes_size)
    return Facts(row, report, dump_sha256, dump_size, files['report.json'][0], build_sha256, files, downstream,
                 comparison_row['retrieval_recipe'], downstream_previous)
