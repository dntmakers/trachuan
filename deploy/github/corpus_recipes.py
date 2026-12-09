import hashlib

from manifest import canonical, positive
from signing import strict_json

LEXICAL_RECIPE_1 = {'version': 1, 'algorithm': 'bm25-vn-fold/1', 'input': 'content-space-prefix',
                    'normalization': 'lower-nfd-mn-dd/1', 'tokenizer': 'unicode-letter-digit/1', 'hash': 'fnv1a32',
                    'dimensions': 1048576, 'k1': 1.2, 'b': 0.75, 'query': 'hashed-presence', 'collision': 'sum-document'}
LEXICAL_RECIPES = (LEXICAL_RECIPE_1,
                   LEXICAL_RECIPE_1 | {'version': 2, 'input': 'non-table-neutral-content-space-prefix/1'})


def supported_lexical(recipe):
    if canonical(recipe) not in {canonical(supported) for supported in LEXICAL_RECIPES}:
        raise ValueError('unsupported lexical recipe')
    return recipe


def validate_recipes(row, report):
    dense = row.get('dense_recipe')
    if not isinstance(dense, dict):
        raise ValueError('invalid dense recipe')
    positive(dense.get('dimensions'), 'dense dimensions')
    if type(dense.get('version')) is not int or dense['version'] != 1 or not isinstance(dense.get('model'), str) or not dense['model']:
        raise ValueError('invalid dense recipe version or model')
    objects = dict(query=dense.get('query'), document=dense.get('document'),
                   chunk=row.get('chunk_recipe'), lexical=row.get('lexical_recipe'),
                   retrieval=row.get('retrieval_recipe'))
    supported_lexical(objects['lexical'])
    if report['version'] >= 2 and canonical(report.get('retrieval_recipe')) != canonical(objects['retrieval']):
        raise ValueError('report retrieval recipe object differs from release row')
    inputs, hashes = row.get('recipe_hash_inputs'), report.get('recipes')
    if not isinstance(inputs, dict) or set(inputs) != set(objects) or not isinstance(hashes, dict) or set(hashes) != set(objects):
        raise ValueError('missing recipe hash inputs')
    for name, obj in objects.items():
        raw = inputs[name]
        if not isinstance(obj, dict) or not isinstance(raw, str) or canonical(strict_json(raw)) != canonical(obj):
            raise ValueError(f'{name} recipe differs from hash input')
        digest = hashlib.sha256(raw.encode()).hexdigest()
        if digest != hashes.get(name):
            raise ValueError(f'{name} recipe differs from report')
        if name in {'query', 'document'} and dense.get(name + '_hash') != digest:
            raise ValueError(f'{name} recipe hash differs from release row')
        if name in {'query', 'document'} and (obj.get('model') != dense['model'] or obj.get('dimensions') != dense['dimensions']):
            raise ValueError(f'{name} recipe model or dimensions differ from dense recipe')
