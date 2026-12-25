from . import deploy_corpus_recipe_shapes as shapes
from . import deploy_corpus_sql as sql
from .deploy_corpus_verify import decode_strict
from .deploy_recipe_numbers import same_json


def validate(on_target, row):
    raw = on_target(row, sql.RELEASE_ROW)
    expected = {key: row['manifest'][key] for key in ('country', 'rel', 'schema_version', 'recipes')}
    actual = decode_strict(raw, 'release row') if raw else None
    if (not isinstance(actual, dict) or type(actual.get('schema_version')) is not int
            or not shapes.release_recipes(actual.get('recipes')) or not shapes.release_recipes(expected.get('recipes'))
            or not same_json(actual, expected)):
        raise ValueError('restored release row differs from manifest')
