import hashlib
import os
import re

from frameworks_dump import copy_text, program, run
from recipe_spelling import recipe_json
from recipe_numbers import admissible_recipe, parse_float, same_json
from frameworks_recipes import parse
from manifest import canonical, require_match


FIELDS = ('country', 'rel', 'schema_version', 'recipes')
NAMES = ('dense', 'chunk', 'lexical', 'retrieval')


def projection(obj):
    return {field: obj[field] for field in FIELDS}


def check_row(script, expected):
    copies = re.findall(r'^COPY public\.release \(([a-z_, ]+)\) FROM stdin;\n(.*?)\n\\\.$', script, re.M | re.S)
    if len(copies) != 1:
        raise ValueError('invalid law dump release row')
    columns, rows = copies[0][0].split(', '), copies[0][1].split('\n')
    required = ('singleton', 'country', 'rel', 'schema_version') + tuple(name + '_recipe' for name in NAMES)
    if len(rows) != 1 or any(columns.count(field) != 1 for field in required):
        raise ValueError('invalid law dump release row')
    values = rows[0].split('\t')
    if len(values) != len(columns) or values[columns.index('singleton')] != 't':
        raise ValueError('invalid law dump release row')
    def field(name):
        return copy_text(values[columns.index(name)])
    version = field('schema_version')
    if re.fullmatch(r'[0-9]{1,9}', version) is None:
        raise ValueError('invalid law dump release row')
    exact, raw_recipes, plain = {}, {}, True
    for name in NAMES:
        raw = field(name + '_recipe')
        raw_recipes[name] = raw
        plain = recipe_json(raw, name) and plain
        exact[name] = parse(raw.encode(), parse_float=parse_float)
        if not admissible_recipe(exact[name]):
            raise ValueError('invalid law dump recipe')
    obj = dict(country=field('country'), rel=field('rel'), schema_version=int(version), recipes=exact)
    if expected is not None and not same_json(obj, projection(expected)):
        raise ValueError('law dump release row differs from export')
    if not plain:
        return None, False
    obj['recipes'] = {name: parse(raw.encode()) for name, raw in raw_recipes.items()}
    return hashlib.sha256(canonical(obj)).hexdigest(), True


def require_verified_projection(manifest, environ=None):
    environ = os.environ if environ is None else environ
    digest = environ.get('VERIFIED_ROW_SHA256', '')
    require_match(r'[0-9a-f]{64}', digest, 'verified row SHA-256')
    if environ.get('VERIFIED_RECIPES_PLAIN') != '1':
        raise ValueError('law dump recipe numbers are not plain')
    if hashlib.sha256(canonical(projection(manifest))).hexdigest() != digest:
        raise ValueError('law manifest differs from verified dump row')


def check_dump(path, expected):
    restore = program()
    return check_row(run([restore, '--data-only', '--table=release', '--file=-'], path), expected)
