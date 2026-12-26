import re
import tomllib
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PINNED = re.compile(r'([A-Za-z0-9._-]+)==[0-9]+(\.[0-9]+)*')
SHA256 = re.compile(r'sha256:[0-9a-f]{64}')


def violations(project):
    uv = project.get('tool', {}).get('uv', {})
    build = project.get('build-system', {})
    found = []
    if uv.get('package') is False:
        found.append('the project must be packaged')
    constraints = {}
    for entry in uv.get('build-constraint-dependencies', []):
        requirement = entry if isinstance(entry, str) else entry['requirement']
        hashes = [] if isinstance(entry, str) else entry.get('hashes', [])
        pin = PINNED.fullmatch(requirement)
        if not pin:
            found.append(f'constraint without an exact pin: {requirement}')
            continue
        constraints[pin[1]] = requirement
        if not hashes or not all(SHA256.fullmatch(value) for value in hashes):
            found.append(f'constraint without sha256 hashes: {requirement}')
    requires = build.get('requires', [])
    backend = build.get('build-backend')
    if (backend != 'uv_build' or len(requires) != 1
            or re.split(r'[^A-Za-z0-9._-]', requires[0])[0] != 'uv_build'):
        found.append('the only allowed backend is uv_build, which has no build dependencies')
    for requirement in requires:
        pin = PINNED.fullmatch(requirement)
        if not pin:
            found.append(f'build requirement without an exact pin: {requirement}')
        elif constraints.get(pin[1]) != requirement:
            found.append(f'build requirement without a matching constraint: {requirement}')
    return found


class PythonBuildPinTest(unittest.TestCase):
    def test_projects_download_only_pinned_build_backends(self):
        paths = sorted(ROOT.glob('apps/*/pyproject.toml'))
        self.assertLessEqual({'docembed', 'agenteval'}, {path.parent.name for path in paths})
        for path in paths:
            with self.subTest(project=path.parent.name):
                self.assertEqual(violations(tomllib.loads(path.read_text())), [])

    def test_violations_name_each_unpinned_shape(self):
        digest = 'sha256:' + '0' * 64
        constraint = {'requirement': 'uv_build==1.0.0', 'hashes': [digest]}
        def project(requires, constraints, backend='uv_build'):
            return {'build-system': {'requires': requires, 'build-backend': backend},
                    'tool': {'uv': {'build-constraint-dependencies': constraints}}}

        pinned = ['uv_build==1.0.0']
        cases = [
            project(['uv_build'], [constraint]),
            project(['uv_build>=1'], [constraint]),
            project(['uv_build==1.*'], [constraint]),
            project(pinned, []),
            project(['uv_build==1.0.1'], [constraint]),
            project(pinned, pinned),
            project(pinned, [constraint, 'dependency>=1']),
            project([], []),
            project(pinned + pinned, [constraint]),
            project(pinned, [constraint], backend='other.build'),
            project(['other==1.0.0'], [{'requirement': 'other==1.0.0', 'hashes': [digest]}]),
            {'tool': {'uv': {'package': False}}},
            {'tool': {'uv': {'build-constraint-dependencies': [constraint]}}},
            {**project(pinned, [constraint]),
             'tool': {'uv': {'package': False, 'build-constraint-dependencies': [constraint]}}},
        ]
        for case in cases:
            with self.subTest(project=case):
                self.assertNotEqual(violations(case), [])
        self.assertEqual(violations(project(pinned, [constraint])), [])


if __name__ == '__main__':
    unittest.main()
