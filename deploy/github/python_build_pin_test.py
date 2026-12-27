import re
import tomllib
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PINNED = re.compile(r'([A-Za-z0-9._-]+)==[0-9]+(\.[0-9]+)*')
SHA256 = re.compile(r'sha256:[0-9a-f]{64}')


def normalized(name):
    return re.sub(r'[-_.]+', '-', name).lower()


def locked_violations(project, lock, constraints):
    found = []
    expected = sorted((normalized(name), f'=={version}', sorted(hashes))
                      for name, version, hashes in constraints)
    manifest = lock.get('manifest', {})
    locked = sorted((entry.get('name'), entry.get('specifier'), sorted(entry.get('hashes', [])))
                    for entry in manifest.get('build-constraints', []))
    if set(manifest) != {'build-constraints'} or locked != expected:
        found.append('uv.lock manifest differs from the build constraints')
    own = normalized(project.get('project', {}).get('name', ''))
    built = False
    for package in lock.get('package', []):
        name, source = package['name'], package['source']
        if name == own and source == {'editable': '.'}:
            built = True
        elif set(source) != {'registry'}:
            found.append(f'locked package from outside a registry: {name}')
        elif not package.get('wheels'):
            found.append(f'locked package without a wheel: {name}')
    if not built:
        found.append('uv.lock does not build the project')
    return found


def violations(project, lock, files):
    uv = project.get('tool', {}).get('uv', {})
    build = project.get('build-system', {})
    found = [f'unchecked [{table}] key: {key}'
             for table, keys, allowed in (
                 ('build-system', build, {'requires', 'build-backend'}),
                 ('tool.uv', uv, {'build-constraint-dependencies', 'default-groups', 'no-build'}))
             for key in sorted(set(keys) - allowed)]
    if uv.get('no-build') is not True:
        found.append('tool.uv no-build must be true, or a dependency can build from source')
    if 'uv.toml' in files:
        found.append('uv.toml replaces [tool.uv] and escapes this check')
    constraints = {}
    locked = []
    for entry in uv.get('build-constraint-dependencies', []):
        requirement = entry if isinstance(entry, str) else entry['requirement']
        hashes = [] if isinstance(entry, str) else entry.get('hashes', [])
        pin = PINNED.fullmatch(requirement)
        if not pin:
            found.append(f'constraint without an exact pin: {requirement}')
            continue
        constraints[pin[1]] = requirement
        locked.append((pin[1], requirement.partition('==')[2], hashes))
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
    return found + locked_violations(project, lock, locked)


class PythonBuildPinTest(unittest.TestCase):
    def test_projects_download_only_pinned_build_backends(self):
        paths = sorted(ROOT.glob('apps/*/pyproject.toml'))
        self.assertLessEqual({'docembed', 'agenteval'}, {path.parent.name for path in paths})
        for path in paths:
            with self.subTest(project=path.parent.name):
                self.assertEqual(violations(
                    tomllib.loads(path.read_text()),
                    tomllib.loads(path.with_name('uv.lock').read_text()),
                    {entry.name for entry in path.parent.iterdir()}), [])

    def test_violations_name_each_unpinned_shape(self):
        digest = 'sha256:' + '0' * 64
        other = 'sha256:' + '1' * 64

        def project(requires=('uv_build==1.0.0',), constraints=None, backend='uv_build',
                    build=None, uv=None):
            if constraints is None:
                constraints = [{'requirement': 'uv_build==1.0.0', 'hashes': [digest]}]
            return {
                'project': {'name': 'my_app'},
                'build-system': {'requires': list(requires), 'build-backend': backend,
                                 **(build or {})},
                'tool': {'uv': {'build-constraint-dependencies': constraints, 'no-build': True,
                               **(uv or {})}},
            }

        def without(key):
            case = project()
            del case['tool']['uv'][key]
            return case

        def lock(manifest=None, packages=()):
            if manifest is None:
                manifest = {'build-constraints': [
                    {'name': 'uv-build', 'specifier': '==1.0.0', 'hashes': [digest]}]}
            return {'manifest': manifest, 'package': [
                {'name': 'my-app', 'source': {'editable': '.'}},
                {'name': 'wheeled', 'source': {'registry': 'r'}, 'wheels': [{}]},
                *packages]}

        def manifest(**changes):
            entry = lock()['manifest']['build-constraints'][0]
            return lock({'build-constraints': [{**entry, **changes}]})

        def package(source, **fields):
            return lock(packages=[{'name': 'added', 'source': source, **fields}])

        constraint = project()['tool']['uv']['build-constraint-dependencies'][0]
        cases = {
            'no version': (project(['uv_build']), lock()),
            'lower bound': (project(['uv_build>=1']), lock()),
            'wildcard': (project(['uv_build==1.*']), lock()),
            'no constraint': (project(constraints=[]), lock()),
            'other version': (project(['uv_build==1.0.1']), lock()),
            'no hashes': (project(constraints=['uv_build==1.0.0']), lock()),
            'loose constraint': (project(constraints=[constraint, 'dependency>=1']), lock()),
            'no requirement': (project([]), lock()),
            'two requirements': (project(['uv_build==1.0.0'] * 2), lock()),
            'other backend': (project(backend='other.build'), lock()),
            'other package': (project(['other==1.0.0'], [
                {'requirement': 'other==1.0.0', 'hashes': [digest]}]), lock()),
            'not packaged': (project(uv={'package': False}), lock()),
            'no build-system': ({'project': {'name': 'my_app'}}, lock()),
            'no manifest': (project(), lock({})),
            'empty manifest': (project(), lock({'build-constraints': []})),
            'locked without hashes': (project(), lock({'build-constraints': [
                {'name': 'uv-build', 'specifier': '==1.0.0'}]})),
            'locked other hashes': (project(), manifest(hashes=[other])),
            'locked extra hash': (project(), manifest(hashes=[digest, other])),
            'locked other version': (project(), manifest(specifier='==1.0.1')),
            'locked other name': (project(), manifest(name='other')),
            'workspace members': (project(), lock({**lock()['manifest'], 'members': []})),
            'extra build dependencies': (
                project(uv={'extra-build-dependencies': {'wheeled': ['added']}}), lock()),
            'backend path': (project(build={'backend-path': ['.']}), lock()),
            'path source setting': (project(uv={'sources': {'added': {'path': '..'}}}), lock()),
            'workspace setting': (project(uv={'workspace': {'members': ['nested']}}), lock()),
            'directory source': (project(), package({'directory': '../added'})),
            'nested member': (project(), package({'editable': 'nested'})),
            'git source': (project(), package({'git': 'u'}, wheels=[{}])),
            'source distribution only': (project(), package({'registry': 'r'}, sdist={})),
            'project not built': (project(), {**lock(), 'package': [
                {'name': 'my-app', 'source': {'virtual': '.'}}]}),
            'source builds unset': (without('no-build'), lock()),
            'source builds allowed': (project(uv={'no-build': False}), lock()),
            'uv.toml': (project(), lock(), {'pyproject.toml', 'uv.toml'}),
        }
        for name, (case, locked, *files) in cases.items():
            with self.subTest(name):
                self.assertNotEqual(violations(case, locked, *(files or [set()])), [])
        self.assertEqual(violations(project(), lock(), {'pyproject.toml'}), [])


if __name__ == '__main__':
    unittest.main()
