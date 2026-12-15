from datetime import date
import hashlib
from pathlib import Path

from .deploy_corpus_verify import bundle_shape, decode_strict
from .deploy_frameworks_numbers import parse_float
from .deploy_frameworks_recipe_shapes import check_recipe_shapes
from .deploy_io import canonical, JSON_LIMIT, parse_json, read_json_bytes
from .deploy_verify import accepted, flags, match, positive


RELEASE = r'[0-9]{8}(?:_[1-9][0-9]?)?'
FIELDS = {'kind', 'version', 'corpus_kind', 'repository', 'commit', 'rel', 'database', 'sequence', 'previous',
          'dump', 'report', 'build_artifact_sha256', 'schema_version', 'extensions', 'recipes', 'counts', 'downstream'}
REPORT = ('schema_versions', 'retrieval_recipe_versions', 'lexical_recipe_versions', 'query_recipe_hash')
SCHEMA_VERSIONS = (2,)


def release_name(value, field='frameworks release'):
    match(RELEASE, value, field)
    date(int(value[:4]), int(value[4:6]), int(value[6:8]))


def exact_json(data):
    return parse_json(data, parse_float=parse_float)


def manifest(data, rules):
    if not isinstance(data, (bytes, bytearray)) or len(data) > JSON_LIMIT:
        raise ValueError('frameworks manifest too large')
    obj = decode_strict(data, 'frameworks manifest', max_depth=900)
    exact_obj = exact_json(data)
    if not isinstance(obj, dict) or set(obj) != FIELDS:
        raise ValueError('invalid frameworks manifest fields')
    repository = accepted(obj['repository'], rules, 'frameworks repository')
    block = rules.get('frameworks') if isinstance(rules, dict) else None
    identities = block.get('identity') if isinstance(block, dict) else None
    if not isinstance(identities, dict) or not isinstance(identities.get(repository), str) or not identities[repository]:
        raise ValueError('frameworks policy identity missing')
    for key, value in dict(kind='trachuan.corpus-release', version=1, corpus_kind='frameworks').items():
        if type(obj[key]) is not type(value) or obj[key] != value:
            raise ValueError('invalid frameworks ' + key)
    match('[0-9a-f]{40}', obj['commit'], 'frameworks commit')
    release_name(obj['rel'], 'frameworks release')
    if obj['previous'] is not None:
        release_name(obj['previous'], 'frameworks previous release')
    if obj['database'] != 'frameworks_' + obj['rel']:
        raise ValueError('frameworks database mismatch')
    positive(obj['sequence'], 'frameworks sequence')
    if type(obj['schema_version']) is not int or obj['schema_version'] not in SCHEMA_VERSIONS:
        raise ValueError('unsupported frameworks schema version')
    dump = obj['dump']
    if not isinstance(dump, dict) or set(dump) != {'object', 'sha256', 'size'}:
        raise ValueError('invalid frameworks dump fields')
    if dump['object'] != 'frameworks/' + obj['rel'] + '/frameworks.dump':
        raise ValueError('frameworks dump object mismatch')
    match('[0-9a-f]{64}', dump['sha256'], 'dump hash')
    positive(dump['size'], 'dump size')
    report = obj['report']
    if not isinstance(report, dict) or set(report) != {'sha256', 'quality_pass'} or report['quality_pass'] is not True:
        raise ValueError('frameworks report quality_pass required')
    match('[0-9a-f]{64}', report['sha256'], 'report hash')
    match('[0-9a-f]{64}', obj['build_artifact_sha256'], 'build artifact hash')
    if not isinstance(obj['extensions'], dict) or set(obj['extensions']) != set(rules['extensions']):
        raise ValueError('unlisted or missing frameworks extension')
    for version in obj['extensions'].values():
        match(r'[0-9]+(?:\.[0-9]+)+', version, 'extension version')
    counts = obj['counts']
    if not isinstance(counts, dict) or set(counts) != {'versions', 'controls'}:
        raise ValueError('invalid frameworks counts')
    for field in ('versions', 'controls'):
        positive(counts[field], 'frameworks ' + field + ' count')
    downstream = obj['downstream']
    if not isinstance(downstream, dict) or set(downstream) != {'version', 'identity_sha256', 'changes_sha256'}:
        raise ValueError('invalid frameworks downstream fields')
    if type(downstream['version']) is not int or downstream['version'] != 1:
        raise ValueError('invalid frameworks downstream version')
    match('[0-9a-f]{64}', downstream['identity_sha256'], 'downstream identity hash')
    match('[0-9a-f]{64}', downstream['changes_sha256'], 'downstream changes hash')
    check_recipe_shapes(exact_obj['recipes'])
    if canonical(obj) != data:
        raise ValueError('frameworks manifest is not canonical JSON')
    return obj


def verify(directory, rules, runner):
    path = Path(directory) / 'manifest.json'
    data = read_json_bytes(path, 'frameworks manifest')
    obj = manifest(data, rules)
    bundle = Path(directory) / 'manifest.sigstore.json'
    raw = read_json_bytes(bundle, 'frameworks bundle', limit=2 * 1024 * 1024)
    value = decode_strict(raw.decode('utf-8'), 'frameworks bundle', max_depth=900)
    if not bundle_shape(value):
        raise ValueError('unsupported frameworks bundle format')
    identity = dict(rules, frameworks_identity=rules['frameworks']['identity'])
    runner(['/usr/local/libexec/trachuan/bin/cosign', 'verify-blob', '--bundle',
            str(bundle),
            *flags(identity, 'frameworks', obj['repository'], 'refs/heads/main', obj['commit']), str(path)])
    return hashlib.sha256(data).hexdigest(), obj


def compatible(obj, report):
    if not isinstance(report, dict) or set(report) != set(REPORT):
        raise ValueError('invalid frameworks release-check output')
    for field in REPORT[:3]:
        if not isinstance(report[field], list) or any(type(item) is not int for item in report[field]):
            raise ValueError('invalid frameworks release-check output')
    match('[0-9a-f]{64}', report['query_recipe_hash'], 'frameworks release-check output')
    recipes = obj['recipes']
    return (obj['schema_version'] in report['schema_versions']
            and recipes['retrieval']['version'] in report['retrieval_recipe_versions']
            and recipes['lexical']['version'] in report['lexical_recipe_versions']
            and recipes['dense']['query_hash'] == report['query_recipe_hash'])
