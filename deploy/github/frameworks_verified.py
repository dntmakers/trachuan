import argparse
from contextlib import ExitStack, contextmanager
import os
from pathlib import Path

from artifact_snapshot import SnapshotDirectory
from frameworks_cli import guarded
from frameworks_dump import check_dump
from frameworks_release import HASH, LIMITS, report_id, require_signable_retrieval, validate_release
from frameworks_release_projection import projection_sha256, row_projection
from manifest import require_match
from upload_source import held_file, verify_digest
from recipe_spelling import frameworks as require_recipe_spelling


def objects(directory):
    return {name: Path(directory) / name for name in LIMITS}


@contextmanager
def verified_release(rel, paths):
    with ExitStack() as stack:
        held = {name: stack.enter_context(held_file(path)) for name, path in paths.items()}
        dump = held['frameworks.dump']
        facts = validate_release(rel, held)
        row_sha256, recipes_plain = check_dump(dump, facts.row['schema_version'], facts.retrieval_recipe, facts.row)
        facts = facts._replace(dump_projection_sha256=row_sha256, dump_recipes_plain=recipes_plain)
        verify_digest(dump, facts.dump_sha256)
        yield facts, held


def dispatched(facts, report_sha256):
    if facts.report_sha256 != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    return facts


def verify(rel, report_sha256, directory):
    report_id(report_sha256)
    with verified_release(rel, objects(directory)) as (facts, _):
        dispatched(facts, report_sha256)
        return (f"dump_sha256={facts.dump_sha256}\nschema_version={facts.row['schema_version']}\n"
                f"row_sha256={facts.dump_projection_sha256}\nrecipes_plain={int(facts.dump_recipes_plain)}\n")


def require_verified(facts, environ=None):
    environ = os.environ if environ is None else environ
    dump, version = environ.get('VERIFIED_DUMP_SHA256'), environ.get('VERIFIED_SCHEMA_VERSION')
    require_match(HASH, dump, 'verified dump SHA-256')
    require_match('[1-9][0-9]{0,8}', version, 'verified schema version')
    if facts.dump_sha256 != dump or facts.row['schema_version'] != int(version):
        raise ValueError('frameworks dump differs from the verified dump')


def row_sha256(row):
    return projection_sha256(row_projection(row))


def require_verified_projection(facts, environ=None):
    environ = os.environ if environ is None else environ
    value = environ.get('VERIFIED_ROW_SHA256')
    if environ.get('VERIFIED_RECIPES_PLAIN') != '1':
        raise ValueError('frameworks dump recipe numbers are not plain')
    require_match(HASH, value, 'verified row SHA-256')
    if value != row_sha256(facts.row):
        raise ValueError('frameworks release row differs from verified dump')


def compare(rel, report_sha256, directory, environ=None):
    report_id(report_sha256)
    require_verified(dispatched(validate_release(rel, objects(directory)), report_sha256), environ)


def signable(rel, report_sha256, directory, environ=None):
    report_id(report_sha256)
    with SnapshotDirectory(directory, LIMITS, digest_only=('frameworks.dump',)) as snapshot:
        paths = {name: snapshot / name for name in LIMITS}
        facts = dispatched(validate_release(rel, paths), report_sha256)
        require_verified(facts, environ)
        require_signable_retrieval(facts.retrieval_recipe)
        require_verified_projection(facts, environ)
        require_recipe_spelling(paths)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('command', choices=('verify', 'compare', 'signable'))
    parser.add_argument('rel')
    parser.add_argument('report_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    if args.command == 'verify':
        guarded(lambda: print(verify(args.rel, args.report_sha256, args.directory), end='', flush=True))
    elif args.command == 'compare':
        guarded(lambda: compare(args.rel, args.report_sha256, args.directory))
    else:
        guarded(lambda: signable(args.rel, args.report_sha256, args.directory))


if __name__ == '__main__':
    main()
