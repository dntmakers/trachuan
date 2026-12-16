import argparse
import hashlib
import os
from pathlib import Path

from corpus_manifest import decode, read_manifest
from corpus_dump import require_verified_projection
from corpus_verified import require_verified
from corpus_production import signable_release
from corpus_registry import channel
from corpus_sealed import (
    FINDINGS_LIMIT,
    MANIFEST_LIMIT,
    RELEASE_LIMIT,
    REPORT_LIMIT,
    publish_and_promote,
    read_bounded,
    read_optional_bounded,
)
from manifest import require_match
from repositories import require_listed, write_repository
from recipe_spelling import law as require_recipe_spelling


def publish(report_sha256, release_sha256, directory, ref, commit, repository):
    require_listed(repository)
    require_match(r'[0-9a-f]{64}', report_sha256, 'report SHA-256')
    require_match(r'[0-9a-f]{64}', release_sha256, 'release SHA-256')
    if ref != 'refs/heads/main':
        raise ValueError('dispatch corpus release from main')
    directory = Path(directory)
    path = directory / 'manifest.json'
    manifest_bytes = read_bounded(path, MANIFEST_LIMIT, 'manifest')
    obj = read_manifest(manifest_bytes)
    if obj['commit'] != commit or obj['repository'] != repository:
        raise ValueError('manifest source differs from workflow source')
    require_verified(obj)
    require_verified_projection(obj)
    report = read_bounded(directory / 'report.json', REPORT_LIMIT, 'report')
    digest = hashlib.sha256(report).hexdigest()
    if digest != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    if digest != obj['report']['sha256']:
        raise ValueError('report differs from corpus manifest')
    release = read_bounded(directory / 'release.json', RELEASE_LIMIT, 'release')
    if hashlib.sha256(release).hexdigest() != release_sha256:
        raise ValueError('release.json differs from the dispatched SHA-256')
    require_recipe_spelling(release, report, manifest_bytes)
    release_obj = decode(release)
    if not isinstance(release_obj, dict) or not isinstance(release_obj.get('run'), dict):
        raise ValueError('invalid release row')
    run = release_obj['run']
    findings = read_optional_bounded(directory / 'findings.json', FINDINGS_LIMIT, 'findings')
    current = signable_release(obj, decode(report), run, directory / 'production', repository, findings_bytes=findings)
    return publish_and_promote(manifest_bytes, channel(repository), obj['country'], obj['rel'], repository, ref, commit,
                               obj['sequence'], current['sequence'])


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
