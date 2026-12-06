import argparse
import hashlib
import os
from pathlib import Path
import subprocess

from corpus_manifest import decode, read_manifest
from corpus_production import require_signable, signable_release
from corpus_registry import channel
from corpus_sealed import (
    CORPUS_ARTIFACT_TYPE,
    FINDINGS_LIMIT,
    MANIFEST_LIMIT,
    RELEASE_LIMIT,
    REPORT_LIMIT,
    advance_production_tag,
    publish_sealed,
    read_bounded,
    read_optional_bounded,
)
from manifest import require_match
from publish import push
from repositories import require_listed, write_repository
from signing import sign


def publish(report_sha256, release_sha256, directory, ref, commit, repository):
    require_listed(repository)
    require_match(r'[0-9a-f]{64}', report_sha256, 'report SHA-256')
    if release_sha256 != '':
        require_match(r'[0-9a-f]{64}', release_sha256, 'release SHA-256')
    if ref != 'refs/heads/main':
        raise ValueError('dispatch corpus release from main')
    directory = Path(directory)
    path = directory / 'manifest.json'
    manifest_bytes = read_bounded(path, MANIFEST_LIMIT, 'manifest')
    obj = read_manifest(manifest_bytes)
    if obj['commit'] != commit or obj['repository'] != repository:
        raise ValueError('manifest source differs from workflow source')
    report = read_bounded(directory / 'report.json', REPORT_LIMIT, 'report')
    digest = hashlib.sha256(report).hexdigest()
    if digest != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    if digest != obj['report']['sha256']:
        raise ValueError('report differs from corpus manifest')
    release = read_bounded(directory / 'release.json', RELEASE_LIMIT, 'release')
    if release_sha256 and hashlib.sha256(release).hexdigest() != release_sha256:
        raise ValueError('release.json differs from the dispatched SHA-256')
    release_obj = decode(release)
    if not isinstance(release_obj, dict) or not isinstance(release_obj.get('run'), dict):
        raise ValueError('invalid release row')
    run = release_obj['run']
    findings = read_optional_bounded(directory / 'findings.json', FINDINGS_LIMIT, 'findings')
    state = signable_release(obj, decode(report), run, directory / 'production', repository,
                             resign=not release_sha256, findings_bytes=findings)
    current = state.current
    target_channel = channel(repository)
    tag = obj['country'] + '-' + obj['rel']
    if state.first_sign:
        published = publish_sealed(manifest_bytes, target_channel, tag, repository, ref, commit)
        if obj['sequence'] > current['sequence']:
            advance_production_tag(target_channel, published.artifact_digest, obj['country'])
        else:
            print(f"Production sequence {current['sequence']} is not below release sequence {obj['sequence']}; leaving production unchanged")
        return published
    sign(path, directory / 'manifest.sigstore.json', repository, 'corpus-release.yml', ref, commit)
    push(directory, target_channel, tag, CORPUS_ARTIFACT_TYPE, repository)
    if obj['sequence'] > current['sequence']:
        subprocess.run(['oras', 'tag', target_channel + ':' + tag, obj['country'] + '-production'], check=True)
    else:
        print(f"Production sequence {current['sequence']} is not below release sequence {obj['sequence']}; leaving production unchanged")
    return None


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('report_sha256')
    parser.add_argument('release_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    publish(args.report_sha256, args.release_sha256, args.directory, os.environ['GITHUB_REF'], os.environ['GITHUB_SHA'],
            write_repository())


if __name__ == '__main__':
    main()
