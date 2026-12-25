import argparse
import os
from pathlib import Path

from artifact_snapshot import SnapshotDirectory
from corpus_manifest import LAW_LIMITS, read_manifest, signing_inputs
from corpus_production import signable_release
from corpus_registry import channel
from corpus_sealed import MANIFEST_LIMIT, publish_and_promote
from manifest import require_match
from repositories import require_listed, write_repository


def publish(report_sha256, release_sha256, directory, ref, commit, repository, sequence=None):
    require_listed(repository)
    if sequence is None:
        try:
            sequence = int(os.environ['GITHUB_RUN_NUMBER'])
        except (KeyError, ValueError):
            raise ValueError('missing workflow run number') from None
    limits = dict(LAW_LIMITS, **{'manifest.json': MANIFEST_LIMIT})
    with SnapshotDirectory(directory, limits, digest_only=('corpus.dump',)) as snapshot:
        return publish_captured(report_sha256, release_sha256, directory, ref, commit, repository, sequence, snapshot)


def publish_captured(report_sha256, release_sha256, directory, ref, commit, repository, sequence, snapshot):
    require_listed(repository)
    require_match(r'[0-9a-f]{64}', report_sha256, 'report SHA-256')
    require_match(r'[0-9a-f]{64}', release_sha256, 'release SHA-256')
    if ref != 'refs/heads/main':
        raise ValueError('dispatch corpus release from main')
    directory = Path(directory)
    manifest_bytes = (snapshot / 'manifest.json').read_bytes()
    obj = read_manifest(manifest_bytes)
    if obj['commit'] != commit or obj['repository'] != repository:
        raise ValueError('manifest source differs from workflow source')
    inputs, rebuilt, _ = signing_inputs(repository, commit, sequence, obj['country'], obj['rel'], snapshot,
                                         snapshot / 'report.json', report_sha256, release_sha256)
    if manifest_bytes != rebuilt:
        raise ValueError('law manifest differs from validated release')
    findings_path = snapshot / 'findings.json'
    findings = findings_path.read_bytes() if findings_path.exists() else None
    current = signable_release(obj, inputs.report, inputs.row['run'], directory / 'production', repository, findings_bytes=findings)
    return publish_and_promote(manifest_bytes, channel(repository), obj['country'], obj['rel'], repository, ref, commit,
                               obj['sequence'], current['sequence'])


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('report_sha256')
    parser.add_argument('release_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    publish(args.report_sha256, args.release_sha256, args.directory, os.environ['GITHUB_REF'], os.environ['GITHUB_SHA'],
            write_repository(), int(os.environ['GITHUB_RUN_NUMBER']))


if __name__ == '__main__':
    main()
