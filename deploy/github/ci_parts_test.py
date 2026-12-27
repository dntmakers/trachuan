from pathlib import Path
import subprocess
import sys
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[2]
sys.path.append(str(ROOT / 'scripts'))
SCRIPT = ROOT / 'scripts/integration_parts.py'
MODULE = 'danny.vn/trachuan/'

STATIC = {
    'lint': [
        'actions/setup-node@949feb2413d6458794dcd2491c4babbbce0c15c1',
        'npm ci',
        'golangci/golangci-lint-action@ba0d7d2ec06a0ea1cb5fa41b2e4a3ab91d21278a',
        'shellcheck',
        'make pre-push',
    ],
    'test': [
        'go run ./apps/corpus/cmd/source-change-check "$BASE_SHA" "$HEAD_SHA"',
        'go install "github.com/sqlc-dev/sqlc/cmd/sqlc@v$(awk \'$1 == "sqlc" { print $2; exit }\' .tool-versions)"',
        'make sqlc-check',
        'go mod tidy -diff',
        'make test',
    ],
}
TRIM = 'find ~/.cache/go-build -mindepth 2 -type f -mmin +150 -delete'
SHARED = [
    'actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1',
    'actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e',
    'actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9',
    TRIM,
    'actions/cache/save@55cc8345863c7cc4c66a329aec7e433d2d1c52a9',
]
SHARDS = {
    'integration-named': 'make test-integration-part PART=named',
    'integration-rest': 'make test-integration-part PART=rest',
    'proof': 'make test-proof',
    'frameworks-proof': 'make test-frameworks-proof-integration',
}
ON_MAIN = "github.event_name == 'push' && github.ref == 'refs/heads/main'"


def jobs():
    return yaml.safe_load((ROOT / '.github/workflows/ci.yml').read_text())['jobs']


def guard(key, values):
    return ' && '.join(f"matrix.{key} != '{value}'" for value in values)


def step_id(step):
    if 'uses' in step:
        return step['uses']
    if 'shellcheck' in step['run']:
        return 'shellcheck'
    return step['run']


def go_packages():
    result = subprocess.run(['go', 'list', '-tags', 'integration', './...'],
                            cwd=ROOT, capture_output=True, text=True, check=True)
    return result.stdout.split()


class IntegrationPackagesTest(unittest.TestCase):
    def part(self, name):
        return subprocess.run([sys.executable, '-I', str(SCRIPT), name],
                              cwd=ROOT, capture_output=True, text=True)

    def test_the_parts_hold_every_package_exactly_once(self):
        found = []
        for name in ('named', 'rest'):
            result = self.part(name)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertTrue(result.stdout.split(), name)
            found += result.stdout.split()
        self.assertEqual(sorted(found), sorted(go_packages()))

    def test_a_new_package_runs_in_the_rest(self):
        import integration_parts
        new = MODULE + 'internal/brandnew'
        parts = integration_parts.split(go_packages() + [new])
        self.assertIn(new, parts['rest'])
        self.assertNotIn(new, parts['named'])

    def test_a_named_package_that_no_longer_exists_is_refused(self):
        import integration_parts
        gone = MODULE + integration_parts.NAMED[0]
        with self.assertRaisesRegex(ValueError, integration_parts.NAMED[0]):
            integration_parts.split([package for package in go_packages() if package != gone])

    def test_a_package_named_twice_is_refused(self):
        import integration_parts
        named = integration_parts.NAMED + integration_parts.NAMED[:1]
        with self.assertRaisesRegex(ValueError, 'twice'):
            integration_parts.split(go_packages(), named)

    def test_an_empty_part_is_refused(self):
        import integration_parts
        only_named = [MODULE + name for name in integration_parts.NAMED]
        with self.assertRaisesRegex(ValueError, 'empty'):
            integration_parts.split(only_named)

    def test_an_unknown_part_fails_and_prints_nothing(self):
        result = self.part('other')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, '')

    def test_a_part_runs_the_tests_as_the_local_target_does(self):
        def commands(target, *variables):
            return subprocess.run(['make', '--no-print-directory', '-n', target, *variables],
                                  cwd=ROOT, capture_output=True, text=True, check=True).stdout
        flags = 'go test -tags integration -count=1 '
        self.assertIn(flags + './...', commands('test-integration'))
        part = commands('test-integration-part', 'PART=rest')
        self.assertIn('integration_parts.py "rest"', part)
        self.assertIn('&& ' + flags + '$packages', part)


class StaticPartsTest(unittest.TestCase):
    def setUp(self):
        self.job = jobs()['static']

    def test_every_step_runs_in_exactly_one_part(self):
        found = {part: [] for part in STATIC}
        shared = []
        for step in self.job['steps']:
            condition = step.get('if')
            if condition == guard('part', STATIC):
                continue
            owners = [part for part in STATIC
                      if condition is not None and condition.split(' && ')[0] == f"matrix.part == '{part}'"]
            if not owners:
                self.assertIn(condition, (None, ON_MAIN), step_id(step))
                shared.append(step_id(step))
                continue
            rest = condition.split(' && ')[1:]
            source_change = 'source-change-check' in step_id(step)
            self.assertEqual(rest, ["github.event_name == 'pull_request'"] if source_change else [])
            found[owners[0]].append(step_id(step))
        self.assertEqual(shared, SHARED)
        self.assertEqual(found, STATIC)

    def test_each_part_has_its_own_time_limit_and_cache(self):
        self.assertEqual(self.job['strategy'], {'fail-fast': False, 'matrix': {'include': [
            {'part': 'lint', 'timeout': 52}, {'part': 'test', 'timeout': 36}]}})
        self.assertEqual(self.job['timeout-minutes'], '${{ matrix.timeout }}')
        prefix = 'go-${{ runner.os }}-${{ runner.arch }}-static-${{ matrix.part }}-'
        keys = [key for step in self.job['steps'] if step.get('uses', '').startswith('actions/cache/')
                for key in [step['with']['key'], *step['with'].get('restore-keys', '').splitlines()]]
        self.assertEqual(len(keys), 4)
        for key in keys:
            self.assertTrue(key.startswith(prefix), key)

    def test_an_unknown_part_fails(self):
        first = self.job['steps'][0]
        self.assertEqual(first['if'], guard('part', STATIC))
        self.assertNotEqual(subprocess.run(['bash', '-e', '-c', first['run']]).returncode, 0)


class IntegrationShardsTest(unittest.TestCase):
    def setUp(self):
        self.job = jobs()['integration']

    def test_every_shard_runs_its_own_tests_once(self):
        include = self.job['strategy']['matrix']['include']
        self.assertEqual({item['shard']: item['timeout'] for item in include},
                         {'integration-named': 18, 'integration-rest': 18, 'proof': 8, 'frameworks-proof': 15})
        self.assertEqual(len(include), len(SHARDS))
        self.assertIs(self.job['strategy']['fail-fast'], False)
        self.assertEqual(self.job['timeout-minutes'], '${{ matrix.timeout }}')
        found = [(step['if'], step['run']) for step in self.job['steps']
                 if step.get('run', '').startswith('make ')]
        self.assertEqual(sorted(found), sorted((f"matrix.shard == '{shard}'", command)
                                               for shard, command in SHARDS.items()))

    def test_an_unknown_shard_fails(self):
        first = self.job['steps'][0]
        self.assertEqual(first['if'], guard('shard', SHARDS))
        self.assertNotEqual(subprocess.run(['bash', '-e', '-c', first['run']]).returncode, 0)

    def test_each_shard_has_its_own_go_cache(self):
        for step in self.job['steps']:
            if step.get('uses', '').startswith(('actions/cache/restore@', 'actions/cache/save@')):
                for key in [step['with']['key'], *step['with'].get('restore-keys', '').splitlines()]:
                    self.assertIn('-integration-${{ matrix.shard }}-', key)


class GoCacheTest(unittest.TestCase):
    def saving_jobs(self):
        found = {name: job for name, job in jobs().items()
                 if any(step.get('uses', '').startswith('actions/cache/save@') for step in job['steps'])}
        self.assertEqual(set(found), {'static', 'integration', 'e2e', 'queryembed'})
        return found

    def test_unused_build_entries_are_removed_before_every_save(self):
        for name, job in self.saving_jobs().items():
            with self.subTest(job=name):
                steps = job['steps']
                [save] = [index for index, step in enumerate(steps)
                          if step.get('uses', '').startswith('actions/cache/save@')]
                self.assertEqual(steps[save - 1], {'if': ON_MAIN, 'run': TRIM})
                self.assertEqual(steps[save]['if'], ON_MAIN)
                self.assertLess(job['timeout-minutes'] if isinstance(job['timeout-minutes'], int) else
                                max(leg['timeout'] for leg in job['strategy']['matrix']['include']), 90)

    def test_the_lint_cache_travels_with_the_per_commit_go_cache(self):
        for name, job in self.saving_jobs().items():
            actions = [step for step in job['steps'] if step.get('uses', '').startswith('golangci/')]
            paths = [step['with']['path'].split() for step in job['steps']
                     if step.get('uses', '').startswith(('actions/cache/restore@', 'actions/cache/save@'))]
            with self.subTest(job=name):
                self.assertEqual(len(paths), 2)
                self.assertEqual(paths[0], paths[1])
                self.assertEqual('~/.cache/golangci-lint' in paths[0], bool(actions))
                for action in actions:
                    self.assertIs(action['with'].get('skip-cache'), True)
                    self.assertNotIn('skip-save-cache', action['with'])


class RequiredCheckTest(unittest.TestCase):
    def test_the_required_check_fails_unless_every_part_succeeds(self):
        ci = jobs()['ci']
        script = ci['steps'][0]['run']
        self.assertEqual(ci['if'], 'always()')
        base = {name: 'false' if '.outputs.' in value else 'skipped' for name, value in ci['env'].items()}
        base.update(PREFLIGHT='success', GO='true', E2E='success', STATIC='success', DEPLOY='success',
                    ACTIVATION='success', INTEGRATION='success')

        def run(env):
            return subprocess.run(['bash', '-e', '-c', script], env=env).returncode

        self.assertEqual(run(base), 0)
        for job, variable in (('static', 'STATIC'), ('integration', 'INTEGRATION')):
            self.assertIn(job, ci['needs'])
            self.assertEqual(ci['env'][variable], '${{ needs.' + job + '.result }}')
            for result in ('failure', 'cancelled', 'skipped'):
                with self.subTest(job=job, result=result):
                    self.assertNotEqual(run(dict(base, **{variable: result})), 0)


if __name__ == '__main__':
    unittest.main()
