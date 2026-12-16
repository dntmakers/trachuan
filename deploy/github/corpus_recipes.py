import hashlib

from manifest import positive
from signing import strict_json
from corpus_recipe_shapes import dense_recipe, lexical_recipe, retrieval_recipe
from recipe_numbers import admissible_recipe, parse_law_float, same_json

LEXICAL_RECIPE_1 = {'version': 1, 'algorithm': 'bm25-vn-fold/1', 'input': 'content-space-prefix',
                    'normalization': 'lower-nfd-mn-dd/1', 'tokenizer': 'unicode-letter-digit/1', 'hash': 'fnv1a32',
                    'dimensions': 1048576, 'k1': 1.2, 'b': 0.75, 'query': 'hashed-presence', 'collision': 'sum-document'}
LEXICAL_RECIPES = (LEXICAL_RECIPE_1,
                   LEXICAL_RECIPE_1 | {'version': 2, 'input': 'non-table-neutral-content-space-prefix/1'})


def supported_lexical(recipe):
    if not lexical_recipe(recipe) or not any(same_json(recipe, supported) for supported in LEXICAL_RECIPES):
        raise ValueError('unsupported lexical recipe')
    return recipe


def validate_dense(recipe):
    if not dense_recipe(recipe):
        raise ValueError('invalid dense recipe')
    return recipe


def supported_retrieval(recipe):
    if not retrieval_recipe(recipe):
        raise ValueError('invalid retrieval recipe')
    clean = dict(recipe, abstention={key: value for key, value in recipe['abstention'].items()
                                      if key not in ('threshold', 'calibration_sha256')})
    base = {'version': 2, 'dense_depth': 50, 'lexical_depth': 50,
            'ann': {'pool_min': 400, 'pool_multiplier': 24, 'ef_max': 1000, 'iterative_scan': 'strict_order',
                    'plan_cache_mode': 'force_custom_plan', 'max_scan_tuples': 20000,
                    'scan_mem_multiplier': 1, 'fallback': 'exact'},
            'rrf': {'k': 60, 'dense_weight': 1, 'lexical_weight': 0.5, 'routed_lexical_weight': 1},
            'ties': 'score-id', 'routing': 'vn-number/1', 'group': 'nearest-khoan', 'reducer': 'max',
            'hydrate_multiplier': 8, 'document_cap': 5, 'non_current_tail': 2, 'backfill': 'demoted-order',
            'family_collapse': 'off-unverified-alignment', 'context_scope': 'number-routed/1',
            'validity': 'document-dates/3', 'default_in_force_only': True, 'query_gate': 'vn-marks/1',
            'evidence': 'source-spans/1', 'evidence_rune_cap': 14000, 'relation_cap': 20,
            'relation_evidence_rune_cap': 1000,
            'abstention': {'statistic': 'first-group-best-member-cosine', 'status': recipe['abstention']['status']}}
    if base['abstention']['status'] not in ('provisional-old-product', 'old-product+development'):
        raise ValueError('unsupported retrieval recipe')
    version = recipe['version']
    if version in (3, 4, 5):
        base.update(version=version, sibling_merge='article-clauses/1')
    if version in (4, 5):
        base['query_gate'] = 'vn-restore/1'
    if version == 5:
        base['routing'] = 'vn-number/2'
    if not same_json(clean, base):
        raise ValueError('unsupported retrieval recipe')
    return recipe


def validate_recipes(row, report):
    dense = row.get('dense_recipe')
    validate_dense(dense)
    positive(dense.get('dimensions'), 'dense dimensions')
    if type(dense.get('version')) is not int or dense['version'] != 1 or not isinstance(dense.get('model'), str) or not dense['model']:
        raise ValueError('invalid dense recipe version or model')
    objects = dict(query=dense.get('query'), document=dense.get('document'),
                   chunk=row.get('chunk_recipe'), lexical=row.get('lexical_recipe'),
                   retrieval=row.get('retrieval_recipe'))
    supported_lexical(objects['lexical'])
    if any(not admissible_recipe(value) for value in objects.values()):
        raise ValueError('invalid recipe numbers or nesting')
    supported_retrieval(objects['retrieval'])
    if report['version'] >= 2 and (not retrieval_recipe(report.get('retrieval_recipe')) or
                                   not same_json(report['retrieval_recipe'], objects['retrieval'])):
        raise ValueError('report retrieval recipe object differs from release row')
    inputs, hashes = row.get('recipe_hash_inputs'), report.get('recipes')
    if not isinstance(inputs, dict) or set(inputs) != set(objects) or not isinstance(hashes, dict) or set(hashes) != set(objects):
        raise ValueError('missing recipe hash inputs')
    for name, obj in objects.items():
        raw = inputs[name]
        if not isinstance(obj, dict) or not isinstance(raw, str) or not same_json(strict_json(raw, parse_float=parse_law_float), obj):
            raise ValueError(f'{name} recipe differs from hash input')
        digest = hashlib.sha256(raw.encode()).hexdigest()
        if digest != hashes.get(name):
            raise ValueError(f'{name} recipe differs from report')
        if name in {'query', 'document'} and dense.get(name + '_hash') != digest:
            raise ValueError(f'{name} recipe hash differs from release row')
        if name in {'query', 'document'} and (obj.get('model') != dense['model'] or obj.get('dimensions') != dense['dimensions']):
            raise ValueError(f'{name} recipe model or dimensions differ from dense recipe')
