import importlib
from pathlib import Path
import subprocess
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[2]
UNITTEST = 'PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/{} -p \'*_test.py\''
CHECKOUT = 'actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1'
SETUP_GO = 'actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e'
OL9 = ('docker run --rm -v "$PWD":/src:ro -w /src -e PYTHONDONTWRITEBYTECODE=1 '
       'docker.io/library/oraclelinux:9@sha256:7a825962bb3cd979816008f4fc21629bac78f489ac92786a2aa40d571b411383 '
       'python3 -m unittest discover -s deploy/host -p \'*_test.py\'')
LEGS = {
    'host': ['Install PostgreSQL server programs', UNITTEST.format('host'),
             'bash deploy/host/render-units-test.sh',
             'python3 deploy/host/check-mounts.py deploy/host/deploy-policy.json'],
    'ol9': [OL9],
    'github': [SETUP_GO, UNITTEST.format('images'), UNITTEST.format('github'), 'bash deploy/github/actionlint.sh'],
}


STEP_KEYS = {'if', 'run', 'uses', 'name', 'with', 'timeout-minutes'}
STEP_SETTINGS = {
    SETUP_GO: {'with': {'go-version-file': 'go.mod', 'cache': False}},
    'python3 deploy/host/check-mounts.py deploy/host/deploy-policy.json': {'timeout-minutes': 3},
}


def workflow():
    return yaml.safe_load((ROOT / '.github/workflows/ci.yml').read_text())


def workflow_jobs():
    return workflow()['jobs']


def step_id(step):
    if 'uses' in step:
        return step['uses']
    if step.get('name') == 'Install PostgreSQL server programs':
        return step['name']
    return step['run']


class DeployLegsTest(unittest.TestCase):
    def setUp(self):
        self.job = workflow_jobs()['deploy']
        self.guard = 'matrix.leg != \'host\' && matrix.leg != \'ol9\' && matrix.leg != \'github\''

    def test_every_check_runs_in_exactly_one_leg(self):
        found = {leg: [] for leg in LEGS}
        shared = []
        for step in self.job['steps']:
            condition = step.get('if')
            if condition == self.guard:
                continue
            if condition is None:
                shared.append(step_id(step))
                continue
            owners = [leg for leg in LEGS if condition == f"matrix.leg == '{leg}'"]
            self.assertEqual(len(owners), 1, condition)
            found[owners[0]].append(step_id(step))
        self.assertEqual(shared, [CHECKOUT])
        self.assertEqual(found, LEGS)

    def test_no_setting_changes_how_the_steps_run(self):
        self.assertNotIn('defaults', workflow())
        self.assertNotIn('env', workflow())
        self.assertEqual(set(self.job), {'needs', 'if', 'runs-on', 'timeout-minutes', 'strategy', 'steps'})
        self.assertEqual(self.job['needs'], ['preflight'])
        self.assertEqual(self.job['if'], "needs.preflight.outputs.go == 'true'")
        self.assertEqual(self.job['runs-on'], 'ubuntu-24.04')
        for step in self.job['steps']:
            self.assertLessEqual(set(step), STEP_KEYS)
            settings = {key: step[key] for key in ('with', 'timeout-minutes') if key in step}
            self.assertEqual(settings, STEP_SETTINGS.get(step_id(step), {}), step_id(step))

    def test_the_matrix_names_each_leg_once_with_its_own_time_limit(self):
        self.assertEqual(self.job['strategy'], {'fail-fast': False, 'matrix': {'include': [
            {'leg': 'host', 'timeout': 20}, {'leg': 'ol9', 'timeout': 18}, {'leg': 'github', 'timeout': 12}]}})
        self.assertEqual(self.job['timeout-minutes'], '${{ matrix.timeout }}')

    def test_an_unknown_leg_fails(self):
        first = self.job['steps'][0]
        self.assertEqual(first['if'], self.guard)
        self.assertNotEqual(subprocess.run(['bash', '-e', '-c', first['run']], capture_output=True).returncode, 0)

    def test_the_required_check_waits_for_every_leg(self):
        ci = workflow_jobs()['ci']
        self.assertIn('deploy', ci['needs'])
        self.assertEqual(ci['env']['DEPLOY'], '${{ needs.deploy.result }}')
        self.assertIn('test "$DEPLOY" = success', ci['steps'][0]['run'])


class CITest(unittest.TestCase):
    def setUp(self):
        self.assertTrue(Path(__file__).with_name('wait_ci.py').exists(), 'CI waiter missing')
        self.ci = importlib.import_module('wait_ci')
        self.now = 0
        self.run = dict(id=4, head_sha='a' * 40, head_branch='main', event='push',
                        status='completed', conclusion='success')

    def sleep(self, seconds):
        self.now += seconds

    def wait(self, fetch):
        return self.ci.wait('a' * 40, fetch, lambda: self.now, self.sleep, timeout=30)

    def test_source_change_check_uses_pr_history(self):
        workflow = (Path(__file__).resolve().parents[2] / '.github/workflows/ci.yml').read_text()
        static = workflow.split('  static:\n', 1)[1].split('  deploy:\n', 1)[0]
        self.assertIn('fetch-depth: 0', static)
        self.assertIn("if: matrix.part == 'test' && github.event_name == 'pull_request'", static)
        self.assertIn('github.event.pull_request.base.sha', static)
        self.assertIn('github.event.pull_request.head.sha', static)
        self.assertIn('go run ./apps/corpus/cmd/source-change-check "$BASE_SHA" "$HEAD_SHA"', static)

    def test_waits_for_exact_main_push_commit(self):
        responses = iter([[self.run | {'head_sha': 'b' * 40},
                           self.run | {'head_branch': 'other'}, self.run | {'event': 'pull_request'}],
                          [self.run | {'status': 'in_progress', 'conclusion': None}], [self.run]])
        self.wait(lambda commit: next(responses))
        self.assertEqual(self.now, 30)

    def test_latest_run_controls_gate(self):
        with self.assertRaisesRegex(ValueError, 'failure'):
            self.wait(lambda commit: [self.run, self.run | {'id': 5, 'conclusion': 'failure'}])

    def test_rejects_every_non_success_conclusion(self):
        for conclusion in ('failure', 'cancelled', 'neutral', 'skipped', 'timed_out', 'action_required', None):
            with self.subTest(conclusion=conclusion), self.assertRaises(ValueError):
                self.wait(lambda commit: [self.run | {'conclusion': conclusion}])

    def test_times_out_without_matching_ci(self):
        with self.assertRaises(TimeoutError):
            self.wait(lambda commit: [])
        self.assertEqual(self.now, 30)

    def test_success_after_deadline_is_rejected(self):
        def fetch(commit):
            self.now = 31
            return [self.run]

        with self.assertRaises(TimeoutError):
            self.wait(fetch)


if __name__ == '__main__':
    unittest.main()
