import json
from pathlib import Path


HOST = Path(__file__).resolve().parents[1]
PINNED = HOST.parent / 'testdata/updaters/released'
SEQUENCES = {'v0.1.69': 86, 'v0.1.70': 88}
LAST_WITHOUT_LOCK_FD = 81


def release_floor(policy=HOST / 'deploy-policy.json'):
    return json.loads(Path(policy).read_text())['release_floor']


def pinned(directory=PINNED, sequences=None, floor=None):
    sequences = SEQUENCES if sequences is None else sequences
    floor = release_floor() if floor is None else floor
    found = sorted(path.name for path in Path(directory).iterdir() if path.is_dir())
    if found != sorted(sequences):
        raise ValueError('pinned releases %s do not match the recorded sequences %s' % (found, sorted(sequences)))
    stale = [tag for tag in found if sequences[tag] < floor]
    if stale:
        raise ValueError('release floor %d passed pinned %s; delete those pins' % (floor, ', '.join(stale)))
    if not found:
        raise ValueError('no pinned release')
    return [Path(directory) / tag for tag in sorted(found, key=sequences.get)]


def passes_lock_fd(release, sequences=None):
    return (SEQUENCES if sequences is None else sequences)[Path(release).name] > LAST_WITHOUT_LOCK_FD


if __name__ == '__main__':
    print('\n'.join(path.name for path in pinned()))
