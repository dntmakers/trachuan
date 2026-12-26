import copy
import hashlib
import json
from pathlib import Path
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / '.github/workflows/ci.yml'
JOB_HASHES = {
    'preflight': '17c0cf158b9cea1df29939b987cb175af581269317edf905aa6f0f97c7e6025b',
    'schema': 'b18b55d6be20b9bd7df33f78a2cec50ef09229470edde81a2242b2f065c5e222',
    'static': 'bbd03a317b317123417b24130791f857a116424891e7f0babd426b3ab97acda2',
    'deploy': 'ad6c41a44f024a5c46d29212a3eb1ef2553c4c17e6106bf184253d391b50d856',
    'activation': 'a62193d2d29a6e07cecb0c93d74b2bd2064125a571eb1ffdfb06a4b7aea988b4',
    'integration': '54ba476c5777d8d61dc58748c80ab025ab9de61180df203bb175c43eeebcee73',
    'e2e': 'e366052623cba25f92d681041be55012a2e12ca3d6a65be0a678db1e6fdd3da2',
    'web': 'c4bbe81423350014fd4995de5b3d284488a9723d500c6122efb5de3504db184c',
    'images': '21d2910da7af364ddd68eda5b4080a8f74602f54bfca0c5e16910c16d6c803a0',
    'docembed': '8a022116ecb183fe533cea4ec9a50530a92c2b5e71f90fa242eda8fe9e2cb631',
    'agenteval': 'df7bf1141a9b522c27c2d2872b8c0705db80877de9261adde00650605fda47b0',
    'queryembed': '115a18068e37189b4af486731a572753163fd6b41230bce55d0da584fadadca3',
    'opentofu': 'be7c9bbc6c742a6f0b845b8861734659498544624ede53c0bd67f833a0355974',
    'ci': 'd79dadbb9c03dd717c688fc5dfbe1911bf76f1ff341a58b6a3d1c575522b65ee',
}
SETUP_GO = 'actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e'
SETUP_NODE = 'actions/setup-node@949feb2413d6458794dcd2491c4babbbce0c15c1'
CHECKOUT = 'actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1'
LINT = 'golangci/golangci-lint-action@ba0d7d2ec06a0ea1cb5fa41b2e4a3ab91d21278a'
ON_MAIN = "${{ !(github.event_name == 'push' && github.ref == 'refs/heads/main') }}"
JOB_KEYS = {'needs', 'if', 'runs-on', 'timeout-minutes', 'strategy', 'steps'}
STEP_KEYS = {'if', 'run', 'uses', 'name', 'with', 'env', 'id'}
GO_WITH = {'go-version-file': 'go.mod', 'cache': False}


def document():
    return yaml.safe_load(WORKFLOW.read_text())


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


def fingerprints(workflow):
    common = {key: workflow[key] for key in ('defaults', 'env', 'permissions', 'concurrency') if key in workflow}
    return {name: digest({'workflow': common, 'job': job}) for name, job in workflow['jobs'].items()}


class SplitJobSettingsTest(unittest.TestCase):
    def check(self, workflow, name, job_keys, settings):
        self.assertNotIn('defaults', workflow)
        self.assertNotIn('env', workflow)
        job = workflow['jobs'][name]
        self.assertEqual(set(job), job_keys)
        for step in job['steps']:
            self.assertLessEqual(set(step), STEP_KEYS)
            uses = step.get('uses', '').split('@')[0]
            if uses in ('actions/cache', 'actions/cache/restore', 'actions/cache/save'):
                continue
            found = {key: step[key] for key in ('with', 'env') if key in step}
            self.assertEqual(found, settings.get(step.get('uses', step.get('name')), {}), step)

    def test_static(self):
        self.check(document(), 'static', JOB_KEYS, {
            CHECKOUT: {'with': {'fetch-depth': 0}},
            SETUP_GO: {'with': GO_WITH},
            SETUP_NODE: {'with': {'node-version-file': '.tool-versions', 'cache': 'npm'}},
            LINT: {'with': {'version': 'v2.16.0', 'skip-cache': True}},
            'Check source change limits': {'env': {'BASE_SHA': '${{ github.event.pull_request.base.sha }}',
                                                   'HEAD_SHA': '${{ github.event.pull_request.head.sha }}'}},
        })

    def test_integration(self):
        workflow = document()
        self.check(workflow, 'integration', JOB_KEYS | {'services', 'env'}, {SETUP_GO: {'with': GO_WITH}})
        self.assertEqual(workflow['jobs']['integration']['env'], {
            'TEMPORAL_CLI_CACHE': '/home/runner/.cache/temporal-cli',
            'CORPUS_PG_DUMP': '/usr/lib/postgresql/18/bin/pg_dump',
            'CORPUS_PG_RESTORE': '/usr/lib/postgresql/18/bin/pg_restore',
            'CORPUS_TEST_ADMIN_URL': 'postgres://postgres:ci@localhost:5432/postgres'})


class EveryJobTest(unittest.TestCase):
    def test_no_job_changes_without_review(self):
        workflow = document()
        gate = workflow['jobs']['ci']['needs']
        self.assertEqual(sorted(gate + ['ci']), sorted(workflow['jobs']))
        found = fingerprints(workflow)
        for name in workflow['jobs']:
            with self.subTest(job=name):
                self.assertEqual(found[name], JOB_HASHES.get(name),
                                 f'review the change to {name}, then set JOB_HASHES[{name!r}] = {found[name]!r}')

    def test_each_way_of_ignoring_a_failure_changes_the_fingerprint(self):
        original = document()
        before = fingerprints(original)
        for name in original['jobs']:
            for label, change in (
                    ('job continue-on-error', lambda job: job.update({'continue-on-error': True})),
                    ('step continue-on-error', lambda job: job['steps'][-1].update({'continue-on-error': True})),
                    ('shell', lambda job: job['steps'][-1].update({'shell': 'bash -c true {0}'})),
                    ('env', lambda job: job.setdefault('env', {}).update({'MAKEFLAGS': '-n'})),
                    ('command', lambda job: job['steps'][-1].update({'run': 'make pre-push || true'}))):
                with self.subTest(job=name, change=label):
                    workflow = copy.deepcopy(original)
                    change(workflow['jobs'][name])
                    self.assertNotEqual(fingerprints(workflow)[name], before[name])


if __name__ == '__main__':
    unittest.main()
