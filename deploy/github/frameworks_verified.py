import argparse
import os
from pathlib import Path

from frameworks_cli import guarded
from frameworks_dump import check_dump
from frameworks_release import HASH, LIMITS, report_id, validate_release
from manifest import require_match


def objects(directory):
    return {name: Path(directory) / name for name in LIMITS}


def verified_release(rel, paths):
    facts = validate_release(rel, paths)
    check_dump(paths['frameworks.dump'], facts.row['schema_version'])
    return facts


def dispatched(facts, report_sha256):
    if facts.report_sha256 != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    return facts


def verify(rel, report_sha256, directory):
    report_id(report_sha256)
    facts = dispatched(verified_release(rel, objects(directory)), report_sha256)
    return f"dump_sha256={facts.dump_sha256}\nschema_version={facts.row['schema_version']}\n"


def require_verified(facts, environ=None):
    environ = os.environ if environ is None else environ
    dump, version = environ.get('VERIFIED_DUMP_SHA256'), environ.get('VERIFIED_SCHEMA_VERSION')
    require_match(HASH, dump, 'verified dump SHA-256')
    require_match('[1-9][0-9]{0,8}', version, 'verified schema version')
    if facts.dump_sha256 != dump or facts.row['schema_version'] != int(version):
        raise ValueError('frameworks dump differs from the verified dump')


def compare(rel, report_sha256, directory, environ=None):
    report_id(report_sha256)
    require_verified(dispatched(validate_release(rel, objects(directory)), report_sha256), environ)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('command', choices=('verify', 'compare'))
    parser.add_argument('rel')
    parser.add_argument('report_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    if args.command == 'verify':
        guarded(lambda: print(verify(args.rel, args.report_sha256, args.directory), end='', flush=True))
    else:
        guarded(lambda: compare(args.rel, args.report_sha256, args.directory))


if __name__ == '__main__':
    main()
