import argparse
import os
from pathlib import Path
import sys
import tempfile

from embedding_module import encode_module
from embedding_pairs import FILE_LIMIT, check_files, load


ROOT = Path(__file__).resolve().parents[2]
RECIPES = 'internal/embedding/recipes'
GENERATED = 'deploy/host/updater/deploy_embedding_registry.py'


def read_files(directory):
    paths = list(directory.iterdir())
    check_files((path.name, path.is_file() and not path.is_symlink()) for path in paths)
    files = {}
    for path in paths:
        with path.open('rb') as source:
            files[path.name] = source.read(FILE_LIMIT + 1)
    return files


def read_directory(directory):
    return load(read_files(directory))


def checkout_registry(root=ROOT):
    return read_directory(root / RECIPES)


def generated_module(root):
    files = read_files(root / RECIPES)
    load(files)
    return encode_module(files)


def replace_file(path, data):
    descriptor, name = tempfile.mkstemp(prefix='.' + path.name + '.', dir=path.parent)
    try:
        with os.fdopen(descriptor, 'wb') as output:
            os.fchmod(output.fileno(), 0o644)
            output.write(data)
        os.replace(name, path)
    finally:
        Path(name).unlink(missing_ok=True)


def main(arguments=None):
    parser = argparse.ArgumentParser(description='Generate the embedding registry module of the host updater.')
    parser.add_argument('--check', action='store_true', help='fail when the committed module differs')
    parser.add_argument('--root', type=Path, default=ROOT)
    options = parser.parse_args(arguments)
    target = options.root / GENERATED
    try:
        expected = generated_module(options.root)
    except ValueError as error:
        print(error, file=sys.stderr)
        return 1
    if not options.check:
        try:
            replace_file(target, expected)
        except OSError as error:
            print('cannot write %s: %s' % (GENERATED, error.strerror), file=sys.stderr)
            return 1
        return 0
    if target.is_file() and not target.is_symlink() and target.read_bytes() == expected:
        return 0
    print(GENERATED + ' drifts; run python3 deploy/github/embedding_registry.py', file=sys.stderr)
    return 1


if __name__ == '__main__':
    sys.exit(main())
