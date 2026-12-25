from repositories_test_support import enable_dual_policy as setUpModule

import copy
import hashlib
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

    def test_signability_check_precedes_registry_login(self):
        sign = self.step('Validate, sign')
        commands = sign['run']
        self.assertLess(commands.index('frameworks_verified.py signable'), commands.index('oras login'))

    def test_package_installation_precedes_secret_exposure(self):
        download = 'python3 deploy/github/frameworks_storage.py "$REL" "$REPORT_SHA256" "$RELEASE_DIR/objects"'
        cleanup = 'rm -rf -- "$RUNNER_TEMP/trachuan-frameworks-release"'
        permitted = {
            'verify-dump': {
                'Download frameworks objects with size checks': download,
                'Verify frameworks dump schema': 'python3 deploy/github/frameworks_verified.py verify "$REL" '
                                                  '"$REPORT_SHA256" "$RELEASE_DIR/objects" >> "$GITHUB_OUTPUT"',
                'Delete downloaded frameworks objects': cleanup,
            },
            'release': {
                'Download frameworks objects with size checks': download,
                'Compare downloaded objects with the verified dump': 'python3 deploy/github/frameworks_verified.py compare '
                                                                     '"$REL" "$REPORT_SHA256" "$RELEASE_DIR/objects"',
                'Validate, sign, verify and publish frameworks release':
                    'python3 deploy/github/frameworks_verified.py signable "$REL" "$REPORT_SHA256" "$RELEASE_DIR/objects"\n'
                    'printf \'%s\' "$GITHUB_TOKEN" | oras login ghcr.io --username "$ACTOR" --password-stdin\n'
                    "trap 'oras logout ghcr.io' EXIT\n"
                    'python3 deploy/github/frameworks_publish.py "$REL" "$REPORT_SHA256" "$RELEASE_DIR"\n',
                'Delete downloaded frameworks objects': cleanup,
            },
        }
        step_hashes = {
            'Download frameworks objects with size checks': 'ffb684260fdf4f2ca8e6e62dd9040663e407125c8ca3eb3741860a509504e461',
            'Verify frameworks dump schema': '87c73034abb6e4bf966e5dd6fbb7c1d510e76692b763332bd8f1b53259fa5461',
            'Compare downloaded objects with the verified dump': '5b78e8b7ecc0ef309d00531015547dc42b113cbd7efa621f99bc9d8a5f22e13b',
            'Validate, sign, verify and publish frameworks release': '0485961d7a2ba24b03722e48e89fa26e34c88d83242b5e355df2fbd642252042',
            'Delete downloaded frameworks objects': 'b6b20eb9d02548f88da79e5f22281a04dc8ec674ea640ed4c512fd5345326b39',
        }
        job_fingerprints = {
            'verify-dump': '0a5debcc19f21c2a790f10d2ba8a49b26b6d4008bd2d347bf07d391d4c19b27a',
            'release': '7575b4f4fec853828001060b560dc919c4a0cf0f9e737d2bb80ec2cad3c1e9f6',
        }
        credential = re.compile(r'\b(?:secrets\b|github\s*(?:\.\s*token\b|\[\s*[\'\"]token[\'\"]\s*\])|GITHUB_TOKEN\b)', re.I)
        def has_credential(value):
            if isinstance(value, dict):
                return any(has_credential(key) or has_credential(item) for key, item in value.items())
            if isinstance(value, list):
                return any(has_credential(item) for item in value)
            return isinstance(value, str) and bool(credential.search(value))

        common = {key: self.workflow[key] for key in ('defaults', 'env', 'permissions', 'concurrency') if key in self.workflow}
        for job_name, job in self.jobs.items():
            config = {'workflow': common, 'job': job}
            job_hash = hashlib.sha256(json.dumps(config, sort_keys=True, separators=(',', ':')).encode()).hexdigest()
            job_settings = {key: value for key, value in job.items() if key != 'steps'}
            exposed = has_credential(self.workflow.get('env', {})) or has_credential(job_settings)
            first_exposed = None
            seen = set()
            for step in job.get('steps', []):
                name = step.get('name', step.get('uses', '<unnamed>'))
                exposed = exposed or has_credential(step)
                if exposed:
                    first_exposed = first_exposed or name
                    expected = permitted.get(job_name, {}).get(name)
                    actual_hash = hashlib.sha256(json.dumps(step, sort_keys=True, separators=(',', ':')).encode()).hexdigest()
                    message = (f"{job_name}: {name}: review and update permitted[{job_name!r}][{name!r}] and "
                               f"step_hashes[{name!r}] = {actual_hash}; "
                               f"job_fingerprints[{job_name!r}] = {job_hash}")
                    self.assertTrue(expected is not None and name not in seen and step.get('run') == expected and
                                    actual_hash == step_hashes.get(name), message)
                    seen.add(name)
            if exposed or job_name in job_fingerprints:
                anchor = first_exposed or next(iter(permitted.get(job_name, {})), '<job configuration>')
                self.assertEqual(job_hash, job_fingerprints.get(job_name),
                                 f"{job_name}: {anchor}: review and update permitted[{job_name!r}][{anchor!r}] and "
                                 f"job_fingerprints[{job_name!r}] = {job_hash}")

    def test_credential_order_rejects_unsafe_mutations(self):
        original = self.jobs
        cases = []
        for job_name, installer in (('verify-dump', 'Install PostgreSQL client'),
                                    ('release', 'Install signing and registry tools')):
            jobs = copy.deepcopy(original)
            steps = jobs[job_name]['steps']
            step = next(step for step in steps if step.get('name') == installer)
            steps.remove(step)
            preceding = 'Download frameworks objects' if job_name == 'verify-dump' else 'Compare downloaded objects'
            index = next(i for i, item in enumerate(steps) if item.get('name', '').startswith(preceding))
            steps.insert(index + 1, step)
            cases.append((installer, jobs, job_name, installer))
        for command in ('apt install example', 'pnpm install', 'uv sync'):
            jobs = copy.deepcopy(original)
            jobs['verify-dump']['steps'].append({'name': 'Unexpected installer', 'run': command})
            cases.append((command, jobs, 'verify-dump', 'Unexpected installer'))
        jobs = copy.deepcopy(original)
        jobs['verify-dump']['steps'].append({'name': 'Unexpected action', 'uses': 'example/setup@123'})
        cases.append(('action', jobs, 'verify-dump', 'Unexpected action'))
        jobs = copy.deepcopy(original)
        jobs['verify-dump']['steps'].append(copy.deepcopy(jobs['verify-dump']['steps'][-1]))
        cases.append(('duplicate permitted step', jobs, 'verify-dump', 'Delete downloaded frameworks objects'))
        jobs = copy.deepcopy(original)
        jobs['verify-dump']['steps'][-1]['run'] += '\nuv sync'
        cases.append(('changed permitted step', jobs, 'verify-dump', 'Delete downloaded frameworks objects'))
        jobs = copy.deepcopy(original)
        jobs['verify-dump']['steps'][-1]['shell'] = 'bash -c "uv sync; {0}"'
        cases.append(('changed permitted step shell', jobs, 'verify-dump', 'Delete downloaded frameworks objects'))
        jobs = copy.deepcopy(original)
        jobs['verify-dump']['steps'][2]['env'] = {'KEY': '${{ secrets.KEY }}'}
        cases.append(('same step', jobs, 'verify-dump', 'Install AWS CLI'))
        for expression in ("${{ secrets['KEY'] }}", '${{ secrets["KEY"] }}', '${{ toJSON(secrets) }}', '${{ github.token }}',
                           '${{ github["token"] }}', '$GITHUB_TOKEN'):
            jobs = copy.deepcopy(original)
            jobs['verify-dump']['steps'][2]['with'] = {'key': expression}
            cases.append((expression, jobs, 'verify-dump', 'Install AWS CLI'))
        for scope in ('workflow', 'job'):
            jobs = copy.deepcopy(original)
            workflow_env = {'KEY': '${{ secrets.KEY }}'} if scope == 'workflow' else {}
            if scope == 'job':
                jobs['verify-dump']['env']['KEY'] = '${{ secrets.KEY }}'
            cases.append((scope, jobs, 'verify-dump', 'Require main and valid release identity', workflow_env))
        try:
            for label, jobs, job_name, name, *env in cases:
                with self.subTest(case=label):
                    self.jobs = jobs
                    if env and env[0]:
                        self.workflow['env'] = env[0]
                    else:
                        self.workflow.pop('env', None)
                    with self.assertRaisesRegex(AssertionError, re.escape(job_name + ': ' + name)):
                        self.test_package_installation_precedes_secret_exposure()
        finally:
            self.jobs = original
            self.workflow.pop('env', None)

    def test_effective_execution_configuration_rejects_mutations(self):
        original_jobs = self.jobs
        original_defaults = self.workflow.get('defaults')
        try:
            for scope in ('workflow defaults', 'job defaults', 'container'):
                with self.subTest(scope=scope):
                    self.jobs = copy.deepcopy(original_jobs)
                    self.workflow.pop('defaults', None)
                    shell = {'run': {'shell': 'bash -c "apt install example; {0}"'}}
                    if scope == 'workflow defaults':
                        self.workflow['defaults'] = shell
                    elif scope == 'job defaults':
                        self.jobs['verify-dump']['defaults'] = shell
                    else:
                        self.jobs['verify-dump']['container'] = 'example/image:latest'
                    common = {key: self.workflow[key] for key in ('defaults', 'env', 'permissions', 'concurrency')
                              if key in self.workflow}
                    config = {'workflow': common, 'job': self.jobs['verify-dump']}
                    fingerprint = hashlib.sha256(json.dumps(config, sort_keys=True, separators=(',', ':')).encode()).hexdigest()
                    with self.assertRaises(AssertionError) as failure:
                        self.test_package_installation_precedes_secret_exposure()
                    for text in ('verify-dump: Download frameworks objects', 'review and update', 'permitted',
                                 'job_fingerprints', fingerprint):
                        self.assertIn(text, str(failure.exception))
        finally:
            self.jobs = original_jobs
            if original_defaults is None:
                self.workflow.pop('defaults', None)
            else:
                self.workflow['defaults'] = original_defaults

    def test_job_fingerprint_cannot_be_bypassed_by_removing_credential_markers(self):
        original_jobs = self.jobs
        self.jobs = copy.deepcopy(original_jobs)
        job = self.jobs['release']
        download = self.step('Download frameworks objects', job['steps'])
        download['env'].pop('AWS_ACCESS_KEY_ID')
        download['env'].pop('AWS_SECRET_ACCESS_KEY')
        sign = self.step('Validate, sign', job['steps'])
        sign['env'].pop('GITHUB_TOKEN')
        sign['run'] = sign['run'].replace('$GITHUB_TOKEN', '$TOKEN')
        job['container'] = 'example/image:latest'
        try:
            with self.assertRaisesRegex(AssertionError, r'release: .*job_fingerprints'):
                self.test_package_installation_precedes_secret_exposure()
        finally:
            self.jobs = original_jobs

    def test_reusable_job_with_inherited_secrets_is_rejected(self):
        original_jobs = self.jobs
        self.jobs = copy.deepcopy(original_jobs)
        self.jobs['reusable'] = {'uses': 'example/repo/.github/workflows/job.yml@main', 'secrets': 'inherit'}
        try:
            with self.assertRaisesRegex(AssertionError, r'reusable: .*job_fingerprints'):
                self.test_package_installation_precedes_secret_exposure()
        finally:
            self.jobs = original_jobs

    def test_changed_step_reports_review_entries_and_fingerprint(self):
        original_jobs = self.jobs
        self.jobs = copy.deepcopy(original_jobs)
        step = self.jobs['verify-dump']['steps'][-1]
        step['run'] += '\nuv sync'
        fingerprint = hashlib.sha256(json.dumps(step, sort_keys=True, separators=(',', ':')).encode()).hexdigest()
        common = {key: self.workflow[key] for key in ('defaults', 'env', 'permissions', 'concurrency') if key in self.workflow}
        config = {'workflow': common, 'job': self.jobs['verify-dump']}
        job_hash = hashlib.sha256(json.dumps(config, sort_keys=True, separators=(',', ':')).encode()).hexdigest()
        try:
            with self.assertRaises(AssertionError) as failure:
                self.test_package_installation_precedes_secret_exposure()
            for text in ('verify-dump', 'Delete downloaded frameworks objects', 'review and update',
                         'permitted', 'step_hashes', fingerprint, 'job_fingerprints', job_hash):
                self.assertIn(text, str(failure.exception))
        finally:
            self.jobs = original_jobs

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
        install = self.step('Install PostgreSQL client', self.verify_steps)
        law = yaml.safe_load(LAW.read_text())['jobs']['verify-dump']['steps']
        law_install = next(step for step in law if step.get('name') == 'Install PostgreSQL client')
        self.assertEqual(install['run'], law_install['run'])
        self.assertIn('docker run --rm -i --network none --pull=never', install['run'])
        verify = self.step('Verify frameworks dump schema', self.verify_steps)
        self.assertEqual(verify['id'], 'verify')
        self.assertEqual(verify['env'], {'CORPUS_PG_RESTORE': '${{ runner.temp }}/pg_restore'})
        self.assertEqual(verify['run'], 'python3 deploy/github/frameworks_verified.py verify "$REL" "$REPORT_SHA256" '
                                        '"$RELEASE_DIR/objects" >> "$GITHUB_OUTPUT"')
        order = [self.verify_steps.index(step) for step in
                 (install, self.step('Download frameworks objects', self.verify_steps), verify)]
        self.assertEqual(order, sorted(order))
        self.assertEqual(self.verify['outputs'], {'dump_sha256': '${{ steps.verify.outputs.dump_sha256 }}',
                                                  'schema_version': '${{ steps.verify.outputs.schema_version }}',
                                                  'row_sha256': '${{ steps.verify.outputs.row_sha256 }}',
                                                  'recipes_plain': '${{ steps.verify.outputs.recipes_plain }}'})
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
        self.assertEqual(sign['env']['VERIFIED_ROW_SHA256'], '${{ needs.verify-dump.outputs.row_sha256 }}')
        self.assertEqual(sign['env']['VERIFIED_RECIPES_PLAIN'], '${{ needs.verify-dump.outputs.recipes_plain }}')
        self.assertIn('oras login', sign['run'])
        index = self.steps.index
        self.assertLess(index(self.step('Download frameworks objects')), index(compare))
        self.assertLess(index(self.step('Install signing')), index(self.step('Download frameworks objects')))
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

    def test_steps_verify_compare_sign_and_clean_up_through_the_real_commands(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            value = state()
            install_fakes(path / 'bin')
            runner, remote, registry, log = path / 'runner', path / 'remote', path / 'registry', path / 'calls.jsonl'
            runner.mkdir()
            registry.mkdir()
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
                result = subprocess.run(['bash', '-e', '-c', step['run']], env=env | (extra or {}), cwd=ROOT,
                                        capture_output=True, text=True)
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

            def registry_calls():
                return [call for call in calls(log) if call['name'] in ('oras', 'cosign')]

            exported = start(self.verify_steps)
            self.assertEqual(run(self.step('Download frameworks objects', self.verify_steps)).returncode, 0)
            verified = run(self.step('Verify frameworks dump schema', self.verify_steps))
            self.assertEqual(verified.returncode, 0, verified.stderr)
            outputs = dict(line.split('=', 1) for line in github_output.read_text().splitlines())
            from frameworks_verified import row_sha256
            self.assertEqual(outputs, {'dump_sha256': digest(value['dump']), 'schema_version': '2',
                                       'row_sha256': row_sha256(value['row']), 'recipes_plain': '1'})
            self.assertEqual(run(self.verify_steps[-1]).returncode, 0)
            self.assertFalse(Path(exported['RELEASE_DIR']).exists())
            self.assertEqual([call['name'] for call in calls(log) if call['name'] != 'aws'], [])

            exported = start(self.steps)
            forged = run(self.step('Download frameworks objects'), dict(REPORT_SHA256='0' * 64, RELEASE_DIR=str(path / 'forged')))
            self.assertNotEqual(forged.returncode, 0)
            self.assertFalse((path / 'forged/objects/frameworks.dump').exists())
            self.assertEqual(run(self.step('Download frameworks objects')).returncode, 0)
            verified_env = dict(VERIFIED_DUMP_SHA256=outputs['dump_sha256'], VERIFIED_SCHEMA_VERSION=outputs['schema_version'],
                                VERIFIED_ROW_SHA256=outputs['row_sha256'], VERIFIED_RECIPES_PLAIN=outputs['recipes_plain'])
            compare, sign = self.step('Compare downloaded objects'), self.step('Validate, sign')
            self.assertNotEqual(run(compare, verified_env | dict(VERIFIED_DUMP_SHA256='0' * 64)).returncode, 0)
            self.assertEqual(registry_calls(), [])
            self.assertNotIn('if', sign)
            self.assertNotEqual(run(sign, verified_env | dict(VERIFIED_SCHEMA_VERSION='1')).returncode, 0)
            self.assertEqual(registry_calls(), [])
            self.assertEqual(list(registry.iterdir()), [])

            compared = run(compare, verified_env)
            self.assertEqual(compared.returncode, 0, compared.stderr)
            signed_result = run(sign, verified_env)
            if sys.platform != 'linux':
                self.assertNotEqual(signed_result.returncode, 0)
                self.assertIn('Linux sealed descriptors are required', signed_result.stderr)
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in registry_calls()))
                self.assertEqual(run(self.steps[-1]).returncode, 0)
                self.assertFalse(Path(exported['RELEASE_DIR']).exists())
                return
            self.assertEqual(signed_result.returncode, 0, signed_result.stderr)
            data = (registry / f'frameworks-{REL}/manifest.json').read_bytes()
            self.assertEqual((registry / 'frameworks-production/manifest.json').read_bytes(), data)
            from updater import deploy_frameworks_verify
            from frameworks_manifest_test import RULES
            signed = deploy_frameworks_verify.manifest(data, RULES)
            self.assertEqual(signed['sequence'], 5)
            self.assertEqual(signed['downstream'], dict(version=1, identity_sha256=digest(value['identity']),
                                                        changes_sha256=digest(value['changes'])))
            self.assertEqual({call['tmpdir'] for call in calls(log)}, {exported['TMPDIR']})
            self.assertEqual(run(self.steps[-1]).returncode, 0)
            self.assertFalse(Path(exported['RELEASE_DIR']).exists())
            self.assertEqual(list(runner.iterdir()), [])


if __name__ == '__main__':
    unittest.main()
