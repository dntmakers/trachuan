from datetime import date
import re

from manifest import canonical, positive, require_match
from repositories import require_listed
from signing import strict_json
from recipe_numbers import admissible_recipe, parse_law_float, preserve_recipes
from corpus_heading_review import validate_heading_review
from corpus_projection import VERSION as PROJECTION_VERSION

SUPPORTED_SCHEMA_VERSIONS = frozenset((4, 5, 6, 7, 8, 9))
EVIDENCE_FIELDS = ('findings_sha256', 'identity_sha256', 'changes_sha256')


def decode(data, max_depth=None):
    return preserve_recipes(strict_json(data, max_depth=max_depth, parse_float=parse_law_float))


def decode_object(decoder, data, name, required=()):
    value = decoder(data)
    if not isinstance(value, dict):
        raise ValueError(name + ' must be a JSON object')
    for field in required:
        if field not in value:
            raise ValueError(f'{name} is missing {field}')
    return value


def decode_report(data, max_depth=None):
    report = decode(data, max_depth=max_depth)
    if isinstance(report, dict) and any(re.fullmatch(r'[a-z][a-z0-9_]*', key) is None for key in report):
        raise ValueError('invalid report field name')
    if (isinstance(report, dict) and type(report.get('version')) is int and report['version'] == 1
            and 'retrieval_recipe' in report):
        raise ValueError('version 1 report must omit retrieval_recipe')
    return report


def identity(country, rel):
    require_match(r'[a-z]{2}', country, 'country')
    require_match(r'[0-9]{8}_[0-9]+', rel, 'rel')


def extensions(value):
    if not isinstance(value, dict) or set(value) != {'vector', 'ltree'}:
        raise ValueError('expected exactly vector and ltree extensions')
    if any(not isinstance(version, str) or not version for version in value.values()):
        raise ValueError('invalid extension version')


def validate_evidence_field(value):
    if not isinstance(value, dict) or set(value) != set(EVIDENCE_FIELDS):
        raise ValueError('invalid evidence fields')
    for field, digest in value.items():
        require_match(r'[0-9a-f]{64}', digest, 'evidence ' + field)


def validate_heading_evidence(value):
    if not isinstance(value, dict) or set(value) != {'projection', 'scan_sha256', 'exclusions_sha256'}:
        raise ValueError('invalid heading evidence fields')
    if type(value['projection']) is not int or value['projection'] != 1:
        raise ValueError('invalid heading evidence projection')
    for field in ('scan_sha256', 'exclusions_sha256'):
        require_match(r'[0-9a-f]{64}', value[field], 'heading evidence ' + field)


def release_name(value):
    require_match(r'[0-9]{8}(?:_[1-9][0-9]*)?', value, 'release name')
    date(int(value[:4]), int(value[4:6]), int(value[6:8]))


def validate_manifest(obj):
    keys = {'kind', 'version', 'repository', 'commit', 'country', 'rel', 'database',
            'sequence', 'previous', 'dump', 'report', 'build_artifact_sha256',
            'schema_version', 'extensions', 'recipes'}
    if not isinstance(obj, dict) or set(obj) - {'heading_review', 'heading_evidence', 'evidence', 'changes_projection'} != keys:
        raise ValueError('invalid corpus manifest fields')
    if 'heading_review' in obj:
        validate_heading_review(obj['heading_review'])
    if 'evidence' in obj:
        validate_evidence_field(obj['evidence'])
    require_listed(obj['repository'])
    for key, value in dict(kind='trachuan.corpus-release', version=1).items():
        if type(obj[key]) is not type(value) or obj[key] != value:
            raise ValueError(f'invalid {key}')
    if obj['country'] != 'vn':
        raise ValueError('invalid corpus country')
    release_name(obj['rel'])
    require_match(r'[0-9a-f]{40}', obj['commit'], 'commit')
    release_name(obj['previous'])
    positive(obj['sequence'], 'sequence')
    if type(obj['schema_version']) is not int or obj['schema_version'] not in SUPPORTED_SCHEMA_VERSIONS:
        raise ValueError('unsupported schema version')
    if obj['schema_version'] == 9:
        if 'evidence' not in obj:
            raise ValueError('missing corpus evidence')
        projection = obj.get('changes_projection')
        if (not isinstance(projection, dict) or set(projection) != {'version', 'sha256'} or
                type(projection['version']) is not int or projection['version'] != PROJECTION_VERSION):
            raise ValueError('invalid changes projection')
        require_match(r'[0-9a-f]{64}', projection['sha256'], 'changes projection hash')
    elif 'changes_projection' in obj:
        raise ValueError('changes projection is forbidden outside schema 9')
    if obj['schema_version'] >= 8:
        validate_heading_evidence(obj.get('heading_evidence'))
    elif 'heading_evidence' in obj:
        raise ValueError('heading evidence is forbidden below schema 8')
    if obj['database'] != f"corpus_{obj['country']}_{obj['rel']}":
        raise ValueError('database differs from release identity')
    dump, report = obj['dump'], obj['report']
    if not isinstance(dump, dict) or set(dump) != {'object', 'sha256', 'size'}:
        raise ValueError('invalid dump fields')
    if dump['object'] != f"{obj['country']}/{obj['rel']}/corpus.dump":
        raise ValueError('invalid dump object')
    require_match(r'[0-9a-f]{64}', dump['sha256'], 'dump hash')
    positive(dump['size'], 'dump size')
    if not isinstance(report, dict) or set(report) != {'sha256', 'quality_pass'} or report['quality_pass'] is not True:
        raise ValueError('invalid report fields')
    require_match(r'[0-9a-f]{64}', report['sha256'], 'report hash')
    require_match(r'[0-9a-f]{64}', obj['build_artifact_sha256'], 'build artifact hash')
    extensions(obj['extensions'])
    for version in obj['extensions'].values():
        require_match(r'[0-9]+(?:\.[0-9]+)+', version, 'extension version')
    recipes = obj['recipes']
    if (not isinstance(recipes, dict) or set(recipes) != {'dense', 'chunk', 'lexical', 'retrieval'}
            or any(not isinstance(value, dict) or not value or not admissible_recipe(value) for value in recipes.values())):
        raise ValueError('invalid recipes')
    require_match(r'[0-9a-f]{64}', recipes['dense'].get('query_hash'), 'dense query hash')
    return obj


def read_manifest(data):
    obj = validate_manifest(decode(data, max_depth=900))
    if canonical(obj) != data:
        raise ValueError('corpus manifest is not canonical JSON')
    return obj
