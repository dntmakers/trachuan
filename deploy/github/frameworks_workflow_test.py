from repositories_test_support import enable_dual_policy as setUpModule

import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest

import yaml

from frameworks_test_support import COMMIT, REL, SENTINEL, calls, digest, install_fakes, object_bytes, report_hash, state

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / '.github/workflows/frameworks-release.yml'
LAW = ROOT / '.github/workflows/corpus-release.yml'
CI = ROOT / '.github/workflows/ci.yml'
sys.path.append(str(ROOT / 'deploy/host'))


class FrameworksWorkflowTest(unittest.TestCase):
    def setUp(self):
        self.text = WORKFLOW.read_text()
        self.workflow = yaml.safe_load(self.text)
        self.jobs = self.workflow['jobs']
        self.job, self.verify = self.jobs['release'], self.jobs['verify-dump']
        self.steps, self.verify_steps = self.job['steps'], self.verify['steps']

    def step(self, prefix, steps=None):
        return next(step for step in (steps or self.steps) if step.get('name', '').startswith(prefix))

    def test_dispatch_environment_permissions_and_queue(self):
        triggers = self.workflow[True]
        self.assertEqual(list(triggers), ['workflow_dispatch'])
        inputs = triggers['workflow_dispatch']['inputs']
        self.assertEqual(list(inputs), ['rel', 'report_sha256'])
        self.assertTrue(all(item['required'] is True and item['type'] == 'string' for item in inputs.values()))
        self.assertEqual(self.workflow['permissions'], {'contents': 'read'})
        self.assertEqual(list(self.jobs), ['verify-dump', 'release'])
        for job in (self.verify, self.job):
            self.assertEqual(job['if'], "github.ref == 'refs/heads/main'")
            self.assertEqual(job['environment'], 'frameworks-release')
            self.assertEqual(job['runs-on'], 'ubuntu-24.04-arm')
        self.assertEqual(self.verify['permissions'], {'contents': 'read'})
        self.assertEqual(self.job['needs'], 'verify-dump')
        self.assertEqual(self.job['permissions'], {'contents': 'read', 'packages': 'write', 'id-token': 'write'})
        self.assertEqual(self.job['concurrency'], {'group': 'frameworks-release-production',
                                                   'cancel-in-progress': False, 'queue': 'max'})

    def test_identity_is_validated_before_anything_else(self):
        for job in (self.verify, self.job):
            first = job['steps'][0]
            self.assertIn('[[ $GITHUB_REF == refs/heads/main ]]', first['run'])
            self.assertIn('[[ $REL =~ ^[0-9]{8}(_[0-9]{1,2})?$ ]]', first['run'])
            self.assertIn('[[ $REPORT_SHA256 =~ ^[0-9a-f]{64}$ ]]', first['run'])
            self.assertEqual(job['env']['REL'], '${{ inputs.rel }}')
            self.assertEqual(job['env']['REPORT_SHA256'], '${{ inputs.report_sha256 }}')
            self.assertNotIn('${{ inputs', ''.join(step.get('run', '') for step in job['steps']))
            self.assertNotIn('${{', ''.join(step.get('run', '') for step in job['steps']))

    def test_download_and_signing_receive_the_dispatched_report_hash(self):
        for steps in (self.verify_steps, self.steps):
            self.assertEqual(self.step('Download frameworks objects', steps)['run'],
                             'python3 deploy/github/frameworks_storage.py "$REL" "$REPORT_SHA256" "$RELEASE_DIR/objects"')
        self.assertIn('python3 deploy/github/frameworks_publish.py "$REL" "$REPORT_SHA256" "$RELEASE_DIR"',
                      self.step('Validate, sign')['run'])

    def test_law_workflow_keeps_its_inputs(self):
        inputs = yaml.safe_load(LAW.read_text())[True]['workflow_dispatch']['inputs']
        self.assertEqual(list(inputs), ['country', 'rel', 'report_sha256', 'release_sha256'])

    def test_tools_and_checkout_are_pinned_like_the_law_job(self):
        law = yaml.safe_load(LAW.read_text())['jobs']['release']['steps']
        law_checkout = next(step for step in law if 'uses' in step)
        self.assertEqual(law_checkout['with'].pop('fetch-depth'), 0)
        for steps in (self.verify_steps, self.steps):
            checkout = next(step for step in steps if 'uses' in step)
            self.assertEqual(checkout, law_checkout)
            self.assertEqual(self.step('Install AWS CLI', steps)['run'],
                             next(s for s in law if s.get('name') == 'Install AWS CLI')['run'])
            self.assertEqual([step['uses'] for step in steps if 'uses' in step], [checkout['uses']])
        self.assertEqual(self.step('Install signing')['run'], 'bash deploy/github/install-tools.sh')
        self.assertNotIn('install-tools.sh', json.dumps(self.verify_steps))

    def test_dump_reader_runs_only_in_the_verify_job(self):
        ci = yaml.safe_load(CI.read_text())['jobs']
        client = next(step for job in ci.values() for step in job.get('steps', [])
                      if step.get('name') == 'Install PostgreSQL client')
        install = self.step('Install PostgreSQL client', self.verify_steps)
        self.assertEqual(install, client)
        self.assertIn('install -y postgresql-client-18\n', install['run'])
        verify = self.step('Verify frameworks dump schema', self.verify_steps)
        self.assertEqual(verify['id'], 'verify')
        self.assertEqual(verify['env'], {'CORPUS_PG_RESTORE': '/usr/lib/postgresql/18/bin/pg_restore'})
        self.assertEqual(verify['run'], 'python3 deploy/github/frameworks_verified.py verify "$REL" "$REPORT_SHA256" '
                                        '"$RELEASE_DIR/objects" >> "$GITHUB_OUTPUT"')
        order = [self.verify_steps.index(step) for step in
                 (self.step('Download frameworks objects', self.verify_steps), install, verify)]
        self.assertEqual(order, sorted(order))
        self.assertEqual(self.verify['outputs'], {'dump_sha256': '${{ steps.verify.outputs.dump_sha256 }}',
                                                  'schema_version': '${{ steps.verify.outputs.schema_version }}'})
        release = json.dumps(self.job)
        for word in ('pg_restore', 'CORPUS_PG_RESTORE', 'postgresql', 'frameworks_verified.py verify'):
            self.assertNotIn(word, release)

    def test_verify_job_holds_no_signing_credential(self):
        verify = json.dumps(self.verify)
        for word in ('GITHUB_TOKEN', 'secrets.GITHUB_TOKEN', 'id-token', 'packages', 'oras', 'cosign', 'ACTIONS_ID_TOKEN'):
            self.assertNotIn(word, verify)
        self.assertEqual(sorted(set(re.findall(r'secrets\.([A-Z_]+)', verify))),
                         ['FRAMEWORKS_READ_KEY_ID', 'FRAMEWORKS_READ_KEY_SECRET'])

    def test_signing_compares_the_verify_outputs_before_any_login(self):
        compare = self.step('Compare downloaded objects with the verified dump')
        expected = {'VERIFIED_DUMP_SHA256': '${{ needs.verify-dump.outputs.dump_sha256 }}',
                    'VERIFIED_SCHEMA_VERSION': '${{ needs.verify-dump.outputs.schema_version }}'}
        self.assertEqual(compare['env'], expected)
        self.assertEqual(compare['run'], 'python3 deploy/github/frameworks_verified.py compare "$REL" "$REPORT_SHA256" '
                                         '"$RELEASE_DIR/objects"')
        sign = self.step('Validate, sign')
        self.assertEqual({key: sign['env'][key] for key in expected}, expected)
        self.assertIn('oras login', sign['run'])
        index = self.steps.index
        self.assertLess(index(self.step('Download frameworks objects')), index(compare))
        self.assertLess(index(compare), index(self.step('Install signing')))
        self.assertLess(index(compare), index(sign))
        for step in self.steps[:index(compare)]:
            self.assertNotRegex(json.dumps(step), r'oras|cosign|GITHUB_TOKEN')

    def test_only_the_download_steps_hold_the_read_key(self):
        for steps in (self.verify_steps, self.steps):
            secrets = [step for step in steps if 'FRAMEWORKS_READ_KEY' in json.dumps(step)]
            self.assertEqual(secrets, [self.step('Download frameworks objects', steps)])
            env = secrets[0]['env']
            self.assertEqual(env['AWS_ACCESS_KEY_ID'], '${{ secrets.FRAMEWORKS_READ_KEY_ID }}')
            self.assertEqual(env['AWS_SECRET_ACCESS_KEY'], '${{ secrets.FRAMEWORKS_READ_KEY_SECRET }}')
            self.assertEqual(env['OCI_S3_ENDPOINT'], '${{ vars.OCI_S3_ENDPOINT }}')
            for step in steps:
                self.assertNotIn('secrets.', step.get('run', ''))
        self.assertNotIn('RELEASES_READ_KEY', self.text)

    def test_temporary_files_stay_in_the_release_directory_and_are_always_deleted(self):
        for steps in (self.verify_steps, self.steps):
            first = steps[0]['run']
            self.assertIn('mkdir -m 700 "$RUNNER_TEMP/trachuan-frameworks-release"', first)
            self.assertIn('TMPDIR=$RUNNER_TEMP/trachuan-frameworks-release/tmp', first)
            last = steps[-1]
            self.assertEqual(last['if'], 'always()')
            self.assertEqual(last['run'], 'rm -rf -- "$RUNNER_TEMP/trachuan-frameworks-release"')
            self.assertEqual([step for step in steps if 'if' in step], [last])

    def test_no_artifact_cache_or_content_output(self):
        verify = self.step('Verify frameworks dump schema', self.verify_steps)['run']
        self.assertEqual(self.text.count('GITHUB_OUTPUT'), 1)
        self.assertIn('GITHUB_OUTPUT', verify)
        self.assertNotRegex(self.text, r'upload-artifact|download-artifact|actions/cache|setup-python|cache:|GITHUB_STEP_SUMMARY')
        self.assertNotIn('set -x', self.text)
        self.assertNotIn('continue-on-error', self.text)
        for step in self.verify_steps + self.steps:
            run = step.get('run', '')
            self.assertNotRegex(run, r'\b(cat|jq|head|tail)\b')
            self.assertNotRegex(run, r'(echo|printenv|env\s*$).*AWS_')

    def test_verification_is_never_bypassed(self):
        for flag in ('--insecure-ignore-tlog', '--insecure-ignore-sct', '--allow-insecure-registry'):
            self.assertNotIn(flag, self.text)

    def run_steps(self, path, value, forge=None):
        install_fakes(path / 'bin')
        runner = path / 'runner'
        runner.mkdir()
        remote = path / 'remote'
        registry = path / 'registry'
        registry.mkdir()
        log = path / 'calls.jsonl'
        stored = remote / 'trachuan-frameworks-releases/frameworks' / REL
        stored.mkdir(parents=True)
        for name, data in object_bytes(value).items():
            (stored / name).write_bytes(data)
        github_env, github_output = path / 'github-env', path / 'github-output'
        env = dict(PATH=str(path / 'bin') + os.pathsep + os.environ['PATH'], HOME=str(path), RUNNER_TEMP=str(runner),
                   GITHUB_REF='refs/heads/main', GITHUB_SHA=COMMIT, GITHUB_RUN_NUMBER='5', GITHUB_ENV=str(github_env),
                   GITHUB_OUTPUT=str(github_output), GITHUB_REPOSITORY='dntmakers/trachuan',
                   REL=REL, REPORT_SHA256=report_hash(value), PYTHONDONTWRITEBYTECODE='1', FAKE_LOG=str(log),
                   FAKE_REMOTE=str(remote), FAKE_REGISTRY=str(registry), OCI_S3_ENDPOINT='https://synthetic.example',
                   GITHUB_TOKEN='synthetic', ACTOR='synthetic')

        def run(step, extra=None):
            result = subprocess.run(['bash', '-e', '-c', step['run']], env=env | (extra or {}), cwd=ROOT, capture_output=True,
                                    text=True)
            self.assertNotIn(SENTINEL, result.stdout + result.stderr)
            self.assertNotIn('SIGNATURE-ON-STDOUT', result.stdout + result.stderr)
            return result

        def start(steps):
            github_env.write_text('')
            self.assertEqual(run(steps[0]).returncode, 0)
            exported = dict(line.split('=', 1) for line in github_env.read_text().splitlines())
            self.assertEqual(set(exported), {'RELEASE_DIR', 'TMPDIR'})
            env.update(exported)
            return exported

        exported = start(self.verify_steps)
        self.assertEqual(run(self.step('Download frameworks objects', self.verify_steps)).returncode, 0)
        verified = run(self.step('Verify frameworks dump schema', self.verify_steps))
        self.assertEqual(verified.returncode, 0, verified.stderr)
        outputs = dict(line.split('=', 1) for line in github_output.read_text().splitlines())
        self.assertEqual(outputs, {'dump_sha256': digest(value['dump']), 'schema_version': str(value['row']['schema_version'])})
        self.assertEqual(run(self.verify_steps[-1]).returncode, 0)
        self.assertFalse(Path(exported['RELEASE_DIR']).exists())
        self.assertEqual(calls(log) and [call['name'] for call in calls(log) if call['name'] != 'aws'], [])
        verified_env = dict(VERIFIED_DUMP_SHA256=outputs['dump_sha256'], VERIFIED_SCHEMA_VERSION=outputs['schema_version'])
        verified_env.update(forge or {})
        exported = start(self.steps)
        forged = run(self.step('Download frameworks objects'), dict(REPORT_SHA256='0' * 64, RELEASE_DIR=str(path / 'forged')))
        self.assertNotEqual(forged.returncode, 0)
        self.assertFalse((path / 'forged/objects/frameworks.dump').exists())
        self.assertEqual(run(self.step('Download frameworks objects')).returncode, 0)
        compared = run(self.step('Compare downloaded objects'), verified_env)
        return compared, lambda: run(self.step('Validate, sign'), verified_env), lambda: run(self.steps[-1]), registry, log, exported

    def test_steps_verify_download_sign_and_clean_up_through_the_real_commands(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            compared, sign, clean, registry, log, exported = self.run_steps(path, state())
            self.assertEqual(compared.returncode, 0, compared.stderr)
            self.assertEqual(sign().returncode, 0)
            data = (registry / f'frameworks-{REL}/manifest.json').read_bytes()
            self.assertEqual((registry / 'frameworks-production/manifest.json').read_bytes(), data)
            from updater import deploy_frameworks_verify
            from frameworks_manifest_test import RULES
            self.assertEqual(deploy_frameworks_verify.manifest(data, RULES)['sequence'], 5)
            self.assertEqual({call['tmpdir'] for call in calls(log)}, {exported['TMPDIR']})
            self.assertEqual(clean().returncode, 0)
            self.assertFalse(Path(exported['RELEASE_DIR']).exists())
            self.assertEqual(list((path / 'runner').iterdir()), [])

    def test_signing_stops_before_login_when_objects_differ_from_the_verify_outputs(self):
        for name, forge in (('dump', dict(VERIFIED_DUMP_SHA256='0' * 64)), ('schema', dict(VERIFIED_SCHEMA_VERSION='2')),
                            ('missing', dict(VERIFIED_DUMP_SHA256=''))):
            with self.subTest(name=name), tempfile.TemporaryDirectory() as temporary:
                compared, sign, clean, registry, log, _ = self.run_steps(Path(temporary), state(), forge)
                self.assertNotEqual(compared.returncode, 0)
                self.assertEqual([call for call in calls(log) if call['name'] in ('oras', 'cosign')], [])
                self.assertNotIn('if', self.step('Validate, sign'))
                self.assertNotEqual(sign().returncode, 0)
                self.assertEqual([call for call in calls(log) if call['name'] == 'cosign'], [])
                self.assertEqual([call['args'][0] for call in calls(log) if call['name'] == 'oras'], ['login', 'logout'])
                self.assertEqual(list(registry.iterdir()), [])
                self.assertEqual(clean().returncode, 0)


if __name__ == '__main__':
    unittest.main()
