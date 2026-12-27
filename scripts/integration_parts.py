from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
MODULE = 'danny.vn/trachuan/'
NAMED = (
    'apps/server/internal/app',
    'apps/server/internal/releasecheck',
    'apps/server/internal/store',
    'internal/corpusdb/frameworks',
    'internal/frameworks/build',
    'internal/frameworks/downstream',
    'internal/frameworks/evaluate',
    'internal/frameworks/parse',
    'internal/frameworks/serve',
    'internal/retrieval',
)


def split(packages, named=NAMED):
    wanted = [MODULE + name for name in named]
    twice = sorted({name for name in wanted if wanted.count(name) > 1})
    if twice:
        raise ValueError('named twice: ' + ' '.join(twice))
    missing = sorted(set(wanted) - set(packages))
    if missing:
        raise ValueError('named but not a package: ' + ' '.join(missing))
    parts = {'named': [package for package in packages if package in wanted],
             'rest': [package for package in packages if package not in wanted]}
    empty = sorted(name for name, part in parts.items() if not part)
    if empty:
        raise ValueError('empty part: ' + ' '.join(empty))
    return parts


def main(argv):
    if argv not in (['named'], ['rest']):
        print('usage: integration_parts.py named|rest', file=sys.stderr)
        return 2
    listed = subprocess.run(['go', 'list', '-tags', 'integration', './...'],
                            cwd=ROOT, stdout=subprocess.PIPE, text=True, check=True)
    print('\n'.join(split(listed.stdout.split())[argv[0]]))
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
