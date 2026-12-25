import hashlib

from manifest import canonical


def release_projection(kind, rel, schema_version, versions, controls, recipes):
    return dict(kind=kind, rel=rel, schema_version=schema_version,
                counts=dict(versions=versions, controls=controls), recipes=recipes)


def row_projection(row):
    recipes = {name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')}
    return release_projection(row['kind'], row['rel'], row['schema_version'], row['version_count'], row['control_count'], recipes)


def projection_sha256(value):
    return hashlib.sha256(canonical(value)).hexdigest()
