import argparse
import hashlib
from pathlib import Path
import tempfile

from corpus_manifest_schema import identity
from corpus_registry import existing_release
from manifest import canonical, require_match
from repositories import workflow

SOURCE = 'resign-source'
PAIR = ('manifest.json', 'manifest.sigstore.json')


def require_pinned_or_signed(country, rel, release_sha256, repository, directory):
    identity(country, rel)
    if release_sha256 != '':
        require_match(r'[0-9a-f]{64}', release_sha256, 'release SHA-256')
        return
    with tempfile.TemporaryDirectory() as temporary:
        signed = existing_release(repository, country, rel, Path(temporary))
        if signed is None:
            raise ValueError(f'an empty release SHA-256 signs only an already signed {country}-{rel}')
        data = canonical(signed)
        verified = Path(temporary) / hashlib.sha256(data).hexdigest()
        if (verified / 'manifest.json').read_bytes() != data:
            raise ValueError('verified manifest differs from its saved bytes')
        directory = Path(directory)
        directory.mkdir(mode=0o700)
        source = directory / SOURCE
        source.mkdir(mode=0o700)
        for name in PAIR:
            (source / name).write_bytes((verified / name).read_bytes())


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('country')
    parser.add_argument('rel')
    parser.add_argument('release_sha256')
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    require_pinned_or_signed(args.country, args.rel, args.release_sha256, workflow(), args.directory)


if __name__ == '__main__':
    main()
