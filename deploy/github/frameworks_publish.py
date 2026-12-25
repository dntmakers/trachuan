import argparse
import os
from pathlib import Path
import subprocess

from artifact_snapshot import SnapshotDirectory
from corpus_registry import channel
from corpus_sealed import MANIFEST_LIMIT, publish_sealed, read_bounded, require_tag_digest
from frameworks_cli import guarded
from frameworks_manifest import document, read_manifest
from recipe_numbers import parse_float
from frameworks_previous import require_signed
from frameworks_recipes import parse
from frameworks_registry import PRODUCTION, WORKFLOW, production, tagged_release
from frameworks_release import LIMITS, report_id, require_signable_retrieval, same_json, validate_release
from frameworks_verified import require_verified, require_verified_projection
from manifest import canonical
from repositories import require_listed, write_repository
from recipe_spelling import frameworks as require_recipe_spelling, parse as parse_tokens, recipe as recipe_spelling

MAIN = 'refs/heads/main'
RESIGN_MAY_CHANGE = {'commit', 'sequence'}


def changed_fields(signed, rebuilt):
    def differs(left, right):
        left_bytes, right_bytes = canonical(left), canonical(right)
        return not same_json(parse(left_bytes, parse_float=parse_float), parse(right_bytes, parse_float=parse_float))

    return sorted(field for field in signed.keys() | rebuilt.keys() if field not in RESIGN_MAY_CHANGE
                  and (field not in signed or field not in rebuilt or differs(rebuilt[field], signed[field])))


def require_recipe_row(obj, row):
    counts = {'versions': row['version_count'], 'controls': row['control_count']}
    if canonical(obj['counts']) != canonical(counts):
        raise ValueError('frameworks manifest counts differ from release row')
    for name in ('dense', 'chunk', 'lexical', 'retrieval'):
        if canonical(obj['recipes'][name]) != canonical(row[name + '_recipe']):
            raise ValueError('frameworks recipe differs from release row')


def require_resign_binding(tagged, obj, tag):
    if tagged is None:
        return
    if tagged['sequence'] >= obj['sequence']:
        raise ValueError(f"signed {tag} sequence {tagged['sequence']} is not below release sequence {obj['sequence']}")
    changed = changed_fields(tagged, obj)
    if changed:
        raise ValueError('signing again would change signed fields: ' + ', '.join(changed))


def prepare(rel, report_sha256, directory, ref, commit, sequence, repository):
    with SnapshotDirectory(directory / 'objects', LIMITS, digest_only=('frameworks.dump',)) as snapshot:
        paths = {name: snapshot / name for name in LIMITS}
        return prepare_captured(rel, report_sha256, directory, ref, commit, sequence, repository, paths)


def validate_captured(rel, report_sha256, directory, ref, commit, sequence, repository, paths):
    require_listed(repository)
    if ref != MAIN:
        raise ValueError('dispatch frameworks release from main')
    report_id(report_sha256)
    facts = validate_release(rel, paths)
    require_signable_retrieval(facts.retrieval_recipe)
    if facts.report_sha256 != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    require_verified(facts)
    require_verified_projection(facts)
    require_recipe_spelling(paths)
    data = document(repository, commit, sequence, rel, facts)
    if len(data) > MANIFEST_LIMIT:
        raise ValueError('frameworks manifest exceeds size limit')
    obj = read_manifest(data)
    require_recipe_row(obj, facts.row)
    if not all(recipe_spelling(value, name) for name, value in parse_tokens(data)['recipes'].items()):
        raise ValueError('noncanonical frameworks manifest recipe number')
    tagged = tagged_release(repository, rel, directory / 'existing')
    require_resign_binding(tagged, obj, 'frameworks-' + rel)
    require_signed(facts.report, facts.downstream_previous, directory / 'previous', repository,
                   check_manifest_sha256=tagged is None)
    return facts, data, obj


def prepare_captured(rel, report_sha256, directory, ref, commit, sequence, repository, paths):
    _, data, _ = validate_captured(rel, report_sha256, directory, ref, commit, sequence, repository, paths)
    output = directory / 'sign'
    output.mkdir(mode=0o700)
    (output / 'manifest.json').write_bytes(data)
    return output


def publish(directory, current_directory, ref, commit, repository, rel, report_sha256, sequence=None):
    require_listed(repository)
    if sequence is None:
        try:
            sequence = int(os.environ['GITHUB_RUN_NUMBER'])
        except (KeyError, ValueError):
            raise ValueError('missing workflow run number') from None
    with SnapshotDirectory(directory.parent / 'objects', LIMITS, digest_only=('frameworks.dump',)) as snapshot:
        paths = {name: snapshot / name for name in LIMITS}
        return publish_captured(directory, current_directory, ref, commit, repository, rel, report_sha256, sequence, paths)


def publish_captured(directory, current_directory, ref, commit, repository, rel, report_sha256, sequence, paths):
    data = read_bounded(directory / 'manifest.json', MANIFEST_LIMIT, 'frameworks manifest')
    candidate = read_manifest(data)
    require_signable_retrieval(candidate['recipes']['retrieval'])
    if candidate['commit'] != commit or candidate['repository'] != repository:
        raise ValueError('manifest source differs from workflow source')
    facts, rebuilt, obj = validate_captured(rel, report_sha256, directory.parent, ref, commit, sequence, repository, paths)
    if candidate['dump']['sha256'] != facts.dump_sha256 or candidate['dump']['size'] != facts.dump_size:
        raise ValueError('frameworks manifest differs from verified dump')
    require_recipe_row(candidate, facts.row)
    if data != rebuilt:
        raise ValueError('frameworks manifest differs from validated release')
    tag = 'frameworks-' + rel
    published = publish_sealed(data, channel(repository), tag, repository, ref, commit, workflow=WORKFLOW)
    require_tag_digest(channel(repository), tag, published.artifact_digest)
    current = production(repository, current_directory)
    if current is None or obj['sequence'] > current['sequence']:
        subprocess.run(['oras', 'tag', channel(repository) + '@' + published.artifact_digest, PRODUCTION], check=True)
    else:
        print(f"Production sequence {current['sequence']} is not below release sequence {obj['sequence']}; leaving production unchanged")


def release(rel, report_sha256, directory, ref, commit, sequence, repository):
    with SnapshotDirectory(directory / 'objects', LIMITS, digest_only=('frameworks.dump',)) as snapshot:
        paths = {name: snapshot / name for name in LIMITS}
        output = prepare_captured(rel, report_sha256, directory, ref, commit, sequence, repository, paths)
        publish_captured(output, directory / 'production', ref, commit, repository, rel, report_sha256, sequence, paths)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('rel')
    parser.add_argument('report_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    guarded(lambda: release(args.rel, args.report_sha256, args.directory, os.environ['GITHUB_REF'],
                            os.environ['GITHUB_SHA'], int(os.environ['GITHUB_RUN_NUMBER']), write_repository()))


if __name__ == '__main__':
    main()
