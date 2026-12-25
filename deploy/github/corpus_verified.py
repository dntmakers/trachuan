import argparse
import os
from pathlib import Path

from corpus_dump import check_dump
from corpus_manifest_schema import decode, decode_report
from corpus_previous import decode_object
from manifest import require_match
from upload_source import held_file, verify_digest


def require_verified(manifest, environ=None):
    environ = os.environ if environ is None else environ
    digest = environ.get('VERIFIED_DUMP_SHA256', '')
    require_match(r'[0-9a-f]{64}', digest, 'verified dump SHA-256')
    if manifest['dump']['sha256'] != digest:
        raise ValueError('law manifest differs from verified dump')


def verify(directory):
    names = ('dense', 'chunk', 'lexical', 'retrieval')
    row = decode_object(decode, (directory / 'release.json').read_bytes(), 'release row',
                        ('country', 'rel', 'schema_version', *(name + '_recipe' for name in names)))
    report = decode_object(decode_report, (directory / 'report.json').read_bytes(), 'report', ('dump_sha256',))
    expected = dict(country=row['country'], rel=row['rel'], schema_version=row['schema_version'],
                    recipes={name: row[name + '_recipe'] for name in names})
    with held_file(directory / 'corpus.dump') as dump:
        digest = dump.preflight[0]
        if digest != report['dump_sha256']:
            raise ValueError('law dump differs from report')
        row_hash, plain = check_dump(dump, expected)
        verify_digest(dump, digest)
    return digest, row_hash, plain


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    digest, row_hash, plain = verify(args.directory)
    print(f'dump_sha256={digest}\nrow_sha256={row_hash}\nrecipes_plain={int(plain)}')


if __name__ == '__main__':
    main()
