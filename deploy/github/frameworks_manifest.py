from frameworks_numbers import parse_float
from frameworks_recipe_shapes import check_recipe_shapes
from frameworks_recipes import parse
from frameworks_release import HASH, object_key, release_id, schema_version
from manifest import canonical, positive, require_match
from repositories import require_listed
from signing import strict_json

LIMIT = 1024 * 1024
FIELDS = {'kind', 'version', 'corpus_kind', 'repository', 'commit', 'rel', 'database', 'sequence', 'previous',
          'dump', 'report', 'build_artifact_sha256', 'schema_version', 'extensions', 'recipes', 'counts', 'downstream'}


def validate_manifest(obj, exact_recipes=None):
    if not isinstance(obj, dict) or set(obj) != FIELDS:
        raise ValueError('invalid frameworks manifest fields')
    require_listed(obj['repository'])
    for key, value in dict(kind='trachuan.corpus-release', version=1, corpus_kind='frameworks').items():
        if type(obj[key]) is not type(value) or obj[key] != value:
            raise ValueError('invalid frameworks ' + key)
    require_match(r'[0-9a-f]{40}', obj['commit'], 'frameworks commit')
    release_id(obj['rel'])
    if obj['previous'] is not None:
        release_id(obj['previous'])
    if obj['database'] != 'frameworks_' + obj['rel']:
        raise ValueError('frameworks database differs from release')
    positive(obj['sequence'], 'frameworks sequence')
    schema_version(obj['schema_version'])
    dump, report = obj['dump'], obj['report']
    if not isinstance(dump, dict) or set(dump) != {'object', 'sha256', 'size'}:
        raise ValueError('invalid frameworks dump fields')
    if dump['object'] != object_key(obj['rel'], 'frameworks.dump'):
        raise ValueError('invalid frameworks dump object')
    require_match(HASH, dump['sha256'], 'dump hash')
    positive(dump['size'], 'dump size')
    if not isinstance(report, dict) or set(report) != {'sha256', 'quality_pass'} or report['quality_pass'] is not True:
        raise ValueError('invalid frameworks report fields')
    require_match(HASH, report['sha256'], 'report hash')
    require_match(HASH, obj['build_artifact_sha256'], 'build artifact hash')
    extensions = obj['extensions']
    if not isinstance(extensions, dict) or set(extensions) != {'vector', 'ltree'}:
        raise ValueError('expected exactly vector and ltree extensions')
    for version in extensions.values():
        require_match(r'[0-9]+(?:\.[0-9]+)+', version, 'extension version')
    counts = obj['counts']
    if not isinstance(counts, dict) or set(counts) != {'versions', 'controls'}:
        raise ValueError('invalid frameworks counts')
    positive(counts['versions'], 'frameworks version count')
    positive(counts['controls'], 'frameworks control count')
    downstream = obj['downstream']
    if not isinstance(downstream, dict) or set(downstream) != {'version', 'identity_sha256', 'changes_sha256'}:
        raise ValueError('invalid frameworks downstream fields')
    if type(downstream['version']) is not int or downstream['version'] != 1:
        raise ValueError('invalid frameworks downstream version')
    require_match(HASH, downstream['identity_sha256'], 'downstream identity hash')
    require_match(HASH, downstream['changes_sha256'], 'downstream changes hash')
    if exact_recipes is None:
        exact_recipes = parse(canonical(obj['recipes']), parse_float=parse_float)
    check_recipe_shapes(exact_recipes)
    return obj


def read_manifest(data):
    if not isinstance(data, (bytes, bytearray)) or not data or len(data) > LIMIT:
        raise ValueError('invalid frameworks manifest size')
    obj = strict_json(data, max_depth=900)
    exact = parse(data, parse_float=parse_float)
    obj = validate_manifest(obj, exact.get('recipes') if isinstance(exact, dict) else None)
    if canonical(obj) != data:
        raise ValueError('frameworks manifest is not canonical JSON')
    return obj


def document(repository, commit, sequence, rel, facts):
    row, report = facts.row, facts.report
    previous = report['previous']['rel'] if report['previous'] is not None else None
    obj = dict(kind='trachuan.corpus-release', version=1, corpus_kind='frameworks', repository=repository,
               commit=commit, rel=rel, database='frameworks_' + rel, sequence=sequence, previous=previous,
               dump=dict(object=object_key(rel, 'frameworks.dump'), sha256=facts.dump_sha256, size=facts.dump_size),
               report=dict(sha256=facts.report_sha256, quality_pass=True),
               build_artifact_sha256=facts.build_sha256, schema_version=row.get('schema_version'),
               extensions=row.get('extensions'),
               recipes={name: row.get(name + '_recipe') for name in ('dense', 'chunk', 'lexical', 'retrieval')},
               counts=dict(versions=row.get('version_count'), controls=row.get('control_count')),
               downstream=facts.downstream)
    validate_manifest(obj)
    return canonical(obj)
