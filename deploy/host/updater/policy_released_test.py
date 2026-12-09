from pathlib import Path
import re
import unittest

from updater.deploy_verify import policy

DIRECTORY = Path(__file__).resolve().parents[2] / 'testdata/policies/released'


def release_key(path):
    match = re.fullmatch(r'v([0-9]+)\.([0-9]+)\.([0-9]+)\.json', path.name)
    if match is None:
        raise ValueError('unexpected released policy name: ' + path.name)
    return tuple(int(part) for part in match.groups())


RELEASED = sorted(DIRECTORY.glob('v*.json'), key=release_key)


class ReleasedPolicyTest(unittest.TestCase):
    def test_every_released_policy_fixture_is_accepted(self):
        self.assertGreaterEqual(len(RELEASED), 3)
        for path in RELEASED:
            with self.subTest(release=path.stem):
                self.assertEqual(policy(path)['version'], 1)

    def test_fixtures_sort_by_version_number(self):
        names = [path.name for path in sorted((DIRECTORY / name for name in ('v0.1.100.json', 'v0.1.9.json', 'v0.2.0.json')),
                                              key=release_key)]
        self.assertEqual(names, ['v0.1.9.json', 'v0.1.100.json', 'v0.2.0.json'])


if __name__ == '__main__':
    unittest.main()
