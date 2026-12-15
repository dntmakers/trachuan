from decimal import Decimal
import math
import re

if __package__:
    from .deploy_frameworks_numbers import floating, integer as go_integer
    from .deploy_frameworks_step_recipes import CHUNK_1, check_step
else:
    from frameworks_numbers import floating, integer as go_integer
    from frameworks_steps import CHUNK_1, check_step


def text(value):
    return isinstance(value, str) and re.fullmatch(r'[ -~]{1,200}', value) is not None


def hash64(value):
    return isinstance(value, str) and re.fullmatch(r'[0-9a-f]{64}', value) is not None


def commit40(value):
    return isinstance(value, str) and re.fullmatch(r'[0-9a-f]{40}', value) is not None


def integer(value):
    return go_integer(value) and value >= 0


def number(value):
    if type(value) is int:
        try:
            converted = float(value)
        except OverflowError:
            return False
        return math.isfinite(converted) and int(converted) == value
    return type(value) is float and math.isfinite(value)


def exact_number(value):
    return floating(value)


def boolean(value):
    return type(value) is bool


def exact(expected):
    if isinstance(expected, Decimal):
        return lambda value: floating(value) and value == expected
    return lambda value: type(value) is type(expected) and value == expected


EMBEDDING = {'model': text, 'revision': text, 'resolved_revision': commit40, 'tokenizer_revision': commit40,
             'tokenizer_sha256': hash64, 'weights_sha256': hash64, 'dimensions': integer, 'pooling': text,
             'normalization': text, 'input': text, 'runtime': text, 'backend': text, 'precision': text,
             'token_cap': integer, 'special_tokens': boolean, 'truncation': boolean, 'language': text,
             'tokenizer_library': text, 'runtime_library': text}
DENSE_1 = {'version': exact(1), 'model': text, 'dimensions': integer, 'document': EMBEDDING, 'document_hash': hash64,
           'query': EMBEDDING, 'query_hash': hash64}
LEXICAL_1 = {'version': exact(1), 'algorithm': text, 'input': text, 'normalization': text, 'tokenizer': text, 'hash': text,
             'dimensions': integer, 'k1': exact_number, 'b': exact_number, 'query': text, 'collision': text}


MODEL = 'AITeamVN/Vietnamese_Embedding_v2'
REVISION = '18b44161e041bf1d3a333ab5144b5b7b93f914d2'
TOKENIZER_HASH = 'c558bdf1dbb6376d11c7a7cee129cc12792a204e8ce62d0f6dc43dd41f53c386'
DOCUMENT_HASH = '13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec'
QUERY_HASH = '63ac35af615196ceda67fda05fb5abdbfd30128ef7275899f4cf621fcaed333c'
EMBEDDING_VALUES = dict(model=MODEL, revision='18b44161e041', resolved_revision=REVISION,
                        tokenizer_revision=REVISION, tokenizer_sha256=TOKENIZER_HASH, dimensions=1024,
                        pooling='cls', normalization='l2-float32', input='raw', special_tokens=True, truncation=False)
DOCUMENT_VALUES = dict(EMBEDDING_VALUES, weights_sha256='e883eceded394613be5d7f86e4a735fb2d46f8eaa6b8bc350730f96f22ff12ec',
                       runtime='document', backend='torch-mps', precision='fp16', token_cap=2048,
                       language='python 3.14.10', tokenizer_library='transformers 5.22.2', runtime_library='torch 2.15.0')
QUERY_VALUES = dict(EMBEDDING_VALUES, weights_sha256='dfd5136959a5ce87cd2874782dd4bca05e1cb3287efc2037d5460ac16ec4cfd8',
                    runtime='query', backend='onnxruntime-cpu', precision='int8', token_cap=256, language='go 1.27.3',
                    tokenizer_library='daulet/tokenizers 1.27.0', runtime_library='onnxruntime 1.31.1')
DENSE_VALUES = dict(version=1, model=MODEL, dimensions=1024, document=DOCUMENT_VALUES, document_hash=DOCUMENT_HASH,
                    query=QUERY_VALUES, query_hash=QUERY_HASH)
LEXICAL_VALUES = dict(version=1, algorithm='bm25-vn-fold/1', input='content-space-prefix',
                      normalization='lower-nfd-mn-dd/1', tokenizer='unicode-letter-digit/1', hash='fnv1a32',
                      dimensions=1048576, k1=Decimal('1.2'), b=Decimal('0.75'), query='hashed-presence',
                      collision='sum-document')


def check_index(dense, lexical):
    check(dense, DENSE_1, 'dense')
    check(lexical, LEXICAL_1, 'lexical')
    if dense != DENSE_VALUES or lexical != LEXICAL_VALUES:
        raise ValueError('frameworks index recipe differs from supported recipe')


def families(value):
    if not isinstance(value, list) or not value:
        return False
    previous = ''
    for pair in value:
        if not isinstance(pair, list) or len(pair) != 2:
            return False
        code, group = pair
        if not isinstance(code, str) or re.fullmatch(r'[a-z][a-z0-9]*(-[a-z0-9]+)*', code) is None or code <= previous:
            return False
        family = code
        if code.startswith(tuple('cisbench' + stem for stem in ('debian', 'rhel', 'ubuntu'))):
            family = 'cis:linux'
        elif code.startswith(tuple('cisbench' + stem for stem in ('kubernetes', 'gke', 'eks', 'aks', 'oke', 'openshift'))):
            family = 'cis:kubernetes'
        if group != code and group != family:
            return False
        previous = code
    return True


def threshold(value):
    return exact_number(value) and -1 <= value <= 2


def weight(expected):
    return lambda value: exact_number(value) and value == expected


RETRIEVAL_2 = {'version': exact(2), 'status': exact('measured'), 'dense_depth': exact(50), 'lexical_depth': exact(50),
               'rrf': {'k': exact(60), 'dense_weight': weight(1), 'lexical_weight': weight(0.5),
                       'routed_lexical_weight': weight(1)},
               'abstention': {'statistic': exact('first-hit-best-permitted-cosine'), 'threshold': threshold,
                              'status': exact('measured'), 'calibration_sha256': hash64},
               'source': {'release': text, 'recipe_version': exact(3), 'calibration_sha256': hash64}}
RETRIEVAL_4 = {'version': exact(4), 'status': exact('measured'), 'dense_depth': exact(50), 'lexical_depth': exact(50),
               'rrf': {'k': exact(60), 'dense_weight': weight(1), 'lexical_weight': weight(0.5),
                       'routed_lexical_weight': weight(1)},
               'abstention': {'statistic': exact('first-hit-best-permitted-cosine'), 'threshold': threshold,
                              'entitled_threshold': threshold, 'status': exact('measured'), 'calibration_sha256': hash64},
               'source': {'release': text, 'recipe_version': exact(3), 'calibration_sha256': hash64}, 'families': families}
VERSIONS = {'dense': {1: DENSE_1}, 'chunk': {1: CHUNK_1}, 'lexical': {1: LEXICAL_1},
            'retrieval': {2: RETRIEVAL_2, 4: RETRIEVAL_4}}


def check(value, shape, path):
    if isinstance(shape, dict):
        if not isinstance(value, dict) or set(value) != set(shape):
            raise ValueError('invalid frameworks recipe fields: ' + path)
        for key, item in shape.items():
            check(value[key], item, path + '.' + key)
    elif not shape(value):
        raise ValueError('invalid frameworks recipe value: ' + path)


def check_retrieval(value, version, measured):
    if version not in (2, 4):
        raise ValueError('unknown frameworks retrieval recipe version')
    shape = dict(RETRIEVAL_2 if version == 2 else RETRIEVAL_4)
    if not measured:
        shape['status'] = exact('placeholder')
        shape['source'] = {'release': exact('vn/20261115_3'), 'recipe_version': exact(3),
                           'calibration_sha256': exact('9264612fa2d933e3f0b1ee451e7707598192f9c66ed52224d48a9a327ca65113')}
        abstention = dict(shape['abstention'])
        abstention.pop('calibration_sha256')
        abstention['status'] = exact('bootstrap-from-law')
        abstention['threshold'] = exact(Decimal('0.5297041131124263'))
        if version == 4:
            abstention['entitled_threshold'] = abstention['threshold']
        shape['abstention'] = abstention
    check(value, shape, 'retrieval')


def check_recipe_shapes(recipes):
    if not isinstance(recipes, dict) or set(recipes) != set(VERSIONS):
        raise ValueError('invalid frameworks recipe set')
    for name, shapes in VERSIONS.items():
        recipe = recipes[name]
        version = recipe.get('version') if isinstance(recipe, dict) else None
        if type(version) is not int or version not in shapes:
            raise ValueError('unknown frameworks recipe version: ' + name)
        if name == 'retrieval':
            check_retrieval(recipe, version, True)
        elif name == 'chunk':
            check_step(name, recipe)
        else:
            check(recipe, shapes[version], name)
    check_index(recipes['dense'], recipes['lexical'])
