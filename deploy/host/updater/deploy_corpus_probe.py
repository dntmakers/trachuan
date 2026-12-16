import re

from . import deploy_corpus_recipe_shapes as shapes
from . import deploy_corpus_verify as verify
from .deploy_recipe_numbers import json_key, same_json

VERSION = 2
RETRIEVAL_LIMIT = 8
REQUIRED = frozenset(('version', 'schema_versions', 'dense_query_hash', 'running_query', 'lexical_recipes',
                      'retrieval_recipes'))
MODES = {'describe': (frozenset(), frozenset()),
         'database': (frozenset(), frozenset(('changes_projection',))),
         'stdin': (frozenset(('auth_schema_version',)), frozenset())}
OPTIONAL = frozenset(key for required, optional in MODES.values() for key in required | optional)
RUNNING = frozenset(('protocol_version', 'recipe_hash', 'recipe'))
ABSTENTION = frozenset(('statistic', 'status'))
HASH = re.compile('[0-9a-f]{64}')


def invalid():
    return ValueError('invalid corpus release-check version-2 output')


def counted(value):
    return type(value) is int and value > 0


def digest(value):
    return isinstance(value, str) and HASH.fullmatch(value) is not None


def members(values, entry, limit=None):
    if (not isinstance(values, list) or not values or (limit is not None and len(values) > limit)
            or not all(entry(value) for value in values)):
        raise invalid()
    found = {json_key(value) for value in values}
    if len(found) != len(values):
        raise invalid()
    return found


def policy(value):
    if not shapes.retrieval_recipe(value):
        return False
    shape = value['abstention']
    return set(shape) == ABSTENTION and shape['status'] in verify.ABSTENTION_STATUSES


def uncalibrated(recipe):
    if not shapes.retrieval_recipe(recipe):
        raise ValueError('invalid retrieval recipe')
    return verify.uncalibrated(recipe)


def fields(report):
    if (not isinstance(report, dict) or not REQUIRED <= set(report) or not set(report) - REQUIRED <= OPTIONAL
            or type(report['version']) is not int or report['version'] != VERSION
            or not isinstance(report['schema_versions'], list) or not report['schema_versions']
            or not all(counted(value) for value in report['schema_versions'])
            or len(set(report['schema_versions'])) != len(report['schema_versions'])
            or not digest(report['dense_query_hash'])):
        raise invalid()
    running = report['running_query']
    if (not isinstance(running, dict) or set(running) != RUNNING
            or type(running['protocol_version']) is not int or running['protocol_version'] != 1
            or not digest(running['recipe_hash']) or not shapes.embedding_recipe(running['recipe'])):
        raise invalid()
    return (members(report['lexical_recipes'], shapes.lexical_recipe),
            members(report['retrieval_recipes'], policy, RETRIEVAL_LIMIT))


def parse(data, mode):
    required, optional = MODES[mode]
    report = verify.decode_strict(data, 'release check')
    fields(report)
    extra = set(report) - REQUIRED
    if not required <= extra or extra - required - optional:
        raise invalid()
    if 'auth_schema_version' in report and not counted(report['auth_schema_version']):
        raise invalid()
    return report


def compatible(obj, report):
    lexical, retrieval = fields(report)
    if obj['schema_version'] not in report['schema_versions']:
        raise ValueError('unsupported corpus schema version')
    recipes, running = obj['recipes'], report['running_query']
    current = uncalibrated(recipes['retrieval'])
    return (shapes.embedding_recipe(recipes['dense']['query']) and shapes.lexical_recipe(recipes['lexical'])
            and recipes['dense']['query_hash'] == report['dense_query_hash'] == running['recipe_hash']
            and same_json(recipes['dense']['query'], running['recipe'])
            and json_key(recipes['lexical']) in lexical
            and json_key(current) in retrieval)
