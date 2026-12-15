from datetime import date
from decimal import Decimal
import hashlib
from typing import NamedTuple

from corpus_manifest import sha256
from frameworks_downstream import validate_identity
from frameworks_downstream_changes import validate_changes
from frameworks_recipe_shapes import check, exact, families, hash64, text
from frameworks_recipes import decode, decode_floats, parse, recipe_sha256
from manifest import require_match

BUCKET = 'trachuan-frameworks-releases'
RELEASE = r'[0-9]{8}(?:_[1-9][0-9]?)?'
HASH = r'[0-9a-f]{64}'
LIMITS = {'frameworks.dump': 16 * 1024**3, 'build.json': 16 * 1024**2, 'evaluate.json': 16 * 1024**2,
          'report.json': 16 * 1024**2, 'identity.jsonl': 64 * 1024**2, 'changes.jsonl': 64 * 1024**2,
          'release.json': 16 * 1024**2}
SIGNABLE_PAIRS = frozenset({(2, 2)})
ROW_STEPS = ('snapshot', 'parse', 'relate', 'chunk', 'embed')
SCHEMA_SHA256 = {2: 'b23a9a9635b510c24a9ec23bcc28249d069d3e6b0d3b864e6f0a3712ad8ea351'}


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


def read_json(paths, name):
    object_size(paths[name], name)
    data = paths[name].read_bytes()
    value, numbers = decode(data), decode_floats(data)
    if not isinstance(value, dict):
        raise ValueError('invalid JSON object: ' + name)
    return data, value, numbers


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


def check_recipes(report, row_numbers, build_numbers, evaluate_numbers):
    hashes = report.get('recipe_hashes')
    if not isinstance(hashes, dict):
        raise ValueError('missing recipe hashes')
    sources = {name: row_numbers.get(name + '_recipe') for name in ROW_STEPS}
    sources['build'] = build_numbers.get('recipe')
    sources['evaluate'] = evaluate_numbers.get('recipe')
    for name, recipe in sources.items():
        require_match(HASH, hashes.get(name), name + ' recipe hash')
        if recipe_sha256(recipe) != hashes[name]:
            raise ValueError(name + ' recipe differs from report')


def same_json(left, right):
    if isinstance(left, dict) and isinstance(right, dict):
        return left.keys() == right.keys() and all(same_json(left[key], right[key]) for key in left)
    if isinstance(left, list) and isinstance(right, list):
        return len(left) == len(right) and all(same_json(a, b) for a, b in zip(left, right))
    if type(left) in (int, Decimal) and type(right) in (int, Decimal):
        return left == right
    return type(left) is type(right) and left == right


def check_retrieval(value, version, measured):
    def weight(expected):
        return lambda actual: type(actual) in (int, Decimal) and actual == expected

    def valid_threshold(n):
        return type(n) in (int, Decimal) and -1 <= n <= 2 and Decimal(repr(float(n))) == n
    abstention = dict(statistic=exact('first-hit-best-permitted-cosine'),
                      threshold=exact(Decimal('0.5297041131124263')), status=exact('bootstrap-from-law'))
    if measured:
        abstention.update(status=exact('measured'), calibration_sha256=hash64, threshold=valid_threshold)
    shape = dict(version=exact(version), status=exact('measured' if measured else 'placeholder'),
                 dense_depth=exact(50), lexical_depth=exact(50),
                 rrf=dict(k=exact(60), dense_weight=weight(1), lexical_weight=weight(Decimal('0.5')),
                          routed_lexical_weight=weight(1)),
                 abstention=abstention, source=dict(release=text, recipe_version=exact(3), calibration_sha256=hash64))
    if version == 4:
        abstention['entitled_threshold'] = valid_threshold
        abstention['threshold'] = abstention['entitled_threshold']
        shape['families'] = families
    check(value, shape, 'retrieval')


def require_signable_retrieval(retrieval):
    if (not isinstance(retrieval, dict) or type(retrieval.get('version')) is not int
            or (retrieval['version'], retrieval['version']) not in SIGNABLE_PAIRS):
        raise ValueError('frameworks recipe pair is not signable')


def check_signable_pair(recipe, draft, measured, row):
    if (not isinstance(recipe, dict) or not isinstance(measured, dict)
            or (recipe.get('version'), measured.get('version')) not in SIGNABLE_PAIRS):
        raise ValueError('frameworks recipe pair is not signable')
    check_readable_pair(recipe, draft, measured, row)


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


def validate_release(rel, paths):
    release_id(rel)
    if set(paths) != set(LIMITS):
        raise ValueError('invalid frameworks object set')
    report_bytes, report, _ = read_json(paths, 'report.json')
    build_bytes, build, build_numbers = read_json(paths, 'build.json')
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
    comparison_row = parse(row_bytes, parse_float=Decimal)
    comparison_build = parse(build_bytes, parse_float=Decimal)
    recipe = comparison_build.get('recipe')
    parameters = recipe.get('parameters') if isinstance(recipe, dict) else None
    for field in ('schema_version', 'dense_recipe', 'lexical_recipe', 'retrieval_recipe'):
        source = comparison_build if field == 'retrieval_recipe' else parameters
        if (not isinstance(source, dict) or field not in source or field not in comparison_row
                or not same_json(comparison_row[field], source[field])):
            raise ValueError(field)
    check_readable_pair(recipe, parameters.get('retrieval_recipe'), comparison_build['retrieval_recipe'],
                        comparison_row['retrieval_recipe'])
    abstention = comparison_build['retrieval_recipe']['abstention']
    if (build.get('calibration_sha256') != abstention['calibration_sha256'] or
            report.get('calibration_sha256') != abstention['calibration_sha256'] or
            not same_json(parse(report_bytes, parse_float=Decimal).get('threshold'), abstention['threshold'])):
        raise ValueError('frameworks calibration differs from measured retrieval recipe')
    version = schema_version(comparison_row['schema_version'])
    if schema_version(parameters['schema_version']) != version:
        raise ValueError('schema_version')
    if parameters.get('schema_sha256') != SCHEMA_SHA256[version]:
        raise ValueError('schema_sha256')
    check_recipes(report, row_numbers, build_numbers, evaluate_numbers)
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
