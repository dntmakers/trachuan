from .deploy_frameworks_recipe_shapes import boolean
from .deploy_recipe_numbers import admissible_recipe, floating as number, integer


def string(value):
    return isinstance(value, str)


def filled(value):
    return isinstance(value, str) and value != ''


LEXICAL = ({'version': integer, 'algorithm': string, 'input': string, 'normalization': string, 'tokenizer': string,
            'hash': string, 'dimensions': integer, 'k1': number, 'b': number, 'query': string, 'collision': string}, {})
ANN = ({'pool_min': integer, 'pool_multiplier': integer, 'ef_max': integer, 'iterative_scan': string,
        'plan_cache_mode': string, 'max_scan_tuples': integer, 'scan_mem_multiplier': integer, 'fallback': string}, {})
RRF = ({'k': integer, 'dense_weight': number, 'lexical_weight': number, 'routed_lexical_weight': number}, {})
ABSTENTION = ({'statistic': string, 'status': string}, {'threshold': number, 'calibration_sha256': filled})
RETRIEVAL = ({'version': integer, 'dense_depth': integer, 'lexical_depth': integer, 'ann': ANN, 'rrf': RRF,
              'ties': string, 'routing': string, 'group': string, 'reducer': string, 'hydrate_multiplier': integer,
              'document_cap': integer, 'non_current_tail': integer, 'backfill': string, 'family_collapse': string,
              'context_scope': string, 'validity': string, 'default_in_force_only': boolean, 'query_gate': string,
              'evidence': string, 'evidence_rune_cap': integer, 'relation_cap': integer,
              'relation_evidence_rune_cap': integer, 'abstention': ABSTENTION}, {'sibling_merge': filled})
EMBEDDING = ({'model': string, 'revision': string, 'resolved_revision': string, 'tokenizer_revision': string,
              'tokenizer_sha256': string, 'weights_sha256': string, 'dimensions': integer, 'pooling': string,
              'normalization': string, 'input': string, 'runtime': string, 'backend': string, 'precision': string,
              'token_cap': integer, 'special_tokens': boolean, 'truncation': boolean, 'language': string,
              'tokenizer_library': string, 'runtime_library': string}, {})


DENSE = ({'version': integer, 'model': string, 'dimensions': integer, 'document': EMBEDDING,
          'document_hash': string, 'query': EMBEDDING, 'query_hash': string}, {})


def closed(value, shape):
    required, optional = shape
    if not isinstance(value, dict) or not set(required) <= set(value) or set(value) - set(required) - set(optional):
        return False
    for key, item in value.items():
        check = required.get(key, optional.get(key))
        if not (closed(item, check) if isinstance(check, tuple) else check(item)):
            return False
    return True


def lexical_recipe(value):
    return closed(value, LEXICAL)


def retrieval_recipe(value):
    return closed(value, RETRIEVAL)


def embedding_recipe(value):
    return closed(value, EMBEDDING)


def dense_recipe(value):
    return closed(value, DENSE)


def release_recipes(value):
    if not isinstance(value, dict):
        return False
    return (dense_recipe(value.get('dense')) and lexical_recipe(value.get('lexical'))
            and retrieval_recipe(value.get('retrieval')) and 'chunk' in value and admissible_recipe(value['chunk']))
