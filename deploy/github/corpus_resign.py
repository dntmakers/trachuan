import argparse
import os
from pathlib import Path
import tempfile

from corpus_heading_review import heading_review
from corpus_manifest_schema import identity, read_manifest, validate_manifest
from corpus_pin import PAIR, SOURCE
from corpus_registry import channel, production
from corpus_sealed import BUNDLE_LIMIT, MANIFEST_LIMIT, publish_and_promote, read_bounded
from manifest import canonical, positive, require_match
from repositories import require_listed, write_repository
from signing import verify

WORKFLOW = 'corpus-release.yml'
MAIN = 'refs/heads/main'
MAY_CHANGE = frozenset({'commit', 'sequence', 'heading_review'})


def verified_source(directory, country, rel, report_sha256):
    identity(country, rel)
    require_match(r'[0-9a-f]{64}', report_sha256, 'report SHA-256')
    source = Path(directory) / SOURCE
    data = read_bounded(source / 'manifest.json', MANIFEST_LIMIT, 'signed manifest')
    bundle = read_bounded(source / 'manifest.sigstore.json', BUNDLE_LIMIT, 'signed bundle')
    signed = read_manifest(data)
    with tempfile.TemporaryDirectory() as temporary:
        paths = [Path(temporary) / name for name in PAIR]
        for path, value in zip(paths, (data, bundle)):
            path.write_bytes(value)
        verify(*paths, signed['repository'], WORKFLOW, MAIN, signed['commit'])
    if signed['country'] != country or signed['rel'] != rel:
        raise ValueError('signed manifest identity differs from the request')
    if signed['report']['sha256'] != report_sha256:
        raise ValueError('report SHA-256 differs from the signed manifest')
    return signed


def resigned(signed, commit, sequence, heading_reviews_path=None):
    require_match(r'[0-9a-f]{40}', commit, 'commit')
    positive(sequence, 'sequence')
    obj = {key: value for key, value in signed.items() if key not in MAY_CHANGE}
    obj.update(commit=commit, sequence=sequence)
    review = heading_review(signed['rel'], heading_reviews_path)
    if review is not None:
        obj['heading_review'] = review
    return canonical(validate_manifest(obj))


def publish_resign(signed, commit, sequence, directory, ref, repository, heading_reviews_path=None):
    require_listed(repository)
    if ref != MAIN:
        raise ValueError('dispatch corpus release from main')
    if signed['repository'] != repository:
        raise ValueError('signed manifest repository differs from workflow repository')
    country, rel = signed['country'], signed['rel']
    current = production(repository, country, Path(directory) / 'production')
    if current is None:
        raise ValueError('no verified production manifest')
    if signed['sequence'] > current['sequence'] and signed['previous'] != current['rel']:
        raise ValueError('signed release is ahead of production and its previous is not production')
    return publish_and_promote(resigned(signed, commit, sequence, heading_reviews_path), channel(repository), country, rel,
                               repository, ref, commit, sequence, current['sequence'])


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('country')
    parser.add_argument('rel')
    parser.add_argument('report_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    ref = os.environ['GITHUB_REF']
    if ref != MAIN:
        raise ValueError('dispatch corpus release from main')
    repository = write_repository()
    signed = verified_source(args.directory, args.country, args.rel, args.report_sha256)
    publish_resign(signed, os.environ['GITHUB_SHA'], int(os.environ['GITHUB_RUN_NUMBER']), args.directory, ref,
                   repository)


if __name__ == '__main__':
    main()
