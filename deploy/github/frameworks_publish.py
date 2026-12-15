import argparse
import os
from pathlib import Path
import subprocess

from corpus_registry import channel
from frameworks_cli import guarded
from frameworks_manifest import document, read_manifest
from frameworks_previous import require_signed
from frameworks_registry import PRODUCTION, WORKFLOW, production, tagged_release
from frameworks_release import LIMITS, report_id, require_signable_retrieval, validate_release
from frameworks_verified import require_verified
from manifest import canonical
from publish import push
from repositories import require_listed, write_repository
from signing import sign

MAIN = 'refs/heads/main'
RESIGN_MAY_CHANGE = {'commit', 'sequence'}


def changed_fields(signed, rebuilt):
    return sorted(field for field in signed.keys() | rebuilt.keys() if field not in RESIGN_MAY_CHANGE
                  and (field not in signed or field not in rebuilt
                       or canonical(rebuilt[field]) != canonical(signed[field])))


def require_resign_binding(tagged, obj, tag):
    if tagged is None:
        return
    if tagged['sequence'] >= obj['sequence']:
        raise ValueError(f"signed {tag} sequence {tagged['sequence']} is not below release sequence {obj['sequence']}")
    changed = changed_fields(tagged, obj)
    if changed:
        raise ValueError('signing again would change signed fields: ' + ', '.join(changed))


def prepare(rel, report_sha256, directory, ref, commit, sequence, repository):
    require_listed(repository)
    if ref != MAIN:
        raise ValueError('dispatch frameworks release from main')
    report_id(report_sha256)
    facts = validate_release(rel, {name: directory / 'objects' / name for name in LIMITS})
    require_signable_retrieval(facts.retrieval_recipe)
    if facts.report_sha256 != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    require_verified(facts)
    data = document(repository, commit, sequence, rel, facts)
    obj = read_manifest(data)
    tagged = tagged_release(repository, rel, directory / 'existing')
    require_resign_binding(tagged, obj, 'frameworks-' + rel)
    require_signed(facts.report, facts.downstream_previous, directory / 'previous', repository,
                   check_manifest_sha256=tagged is None)
    output = directory / 'sign'
    output.mkdir(mode=0o700)
    (output / 'manifest.json').write_bytes(data)
    return output


def publish(directory, current_directory, ref, commit, repository):
    require_listed(repository)
    if ref != MAIN:
        raise ValueError('dispatch frameworks release from main')
    path = directory / 'manifest.json'
    obj = read_manifest(path.read_bytes())
    require_signable_retrieval(obj['recipes']['retrieval'])
    if obj['commit'] != commit or obj['repository'] != repository:
        raise ValueError('manifest source differs from workflow source')
    tag = 'frameworks-' + obj['rel']
    tagged = tagged_release(repository, obj['rel'], current_directory / 'release')
    require_resign_binding(tagged, obj, tag)
    sign(path, directory / 'manifest.sigstore.json', repository, WORKFLOW, ref, commit, stdout=subprocess.DEVNULL)
    push(directory, channel(repository), tag, 'application/vnd.trachuan.corpus-release.v1', repository)
    current = production(repository, current_directory)
    if current is None or obj['sequence'] > current['sequence']:
        subprocess.run(['oras', 'tag', channel(repository) + ':' + tag, PRODUCTION], check=True)
    else:
        print(f"Production sequence {current['sequence']} is not below release sequence {obj['sequence']}; leaving production unchanged")


def release(rel, report_sha256, directory, ref, commit, sequence, repository):
    output = prepare(rel, report_sha256, directory, ref, commit, sequence, repository)
    publish(output, directory / 'production', ref, commit, repository)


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
