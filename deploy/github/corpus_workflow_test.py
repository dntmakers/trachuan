import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / '.github/workflows/corpus-release.yml'
HASH = 'a' * 64


class CorpusWorkflowTest(unittest.TestCase):
    def test_main_environment_permissions_and_queue(self):
        text = (ROOT / '.github/workflows/corpus-release.yml').read_text()
        for required in ('workflow_dispatch:', "if: github.ref == 'refs/heads/main'",
                         'environment: corpus-release', 'group: corpus-release-production',
                         'cancel-in-progress: false', 'queue: max', 'contents: read',
                         'packages: write', 'id-token: write',
                         'persist-credentials: false', '[[ $GITHUB_REF == refs/heads/main ]]',
                         '^[a-z]{2}$', '^[0-9]{8}_[0-9]+$',
                         'bash deploy/github/install-tools.sh',
                         'python3 deploy/github/corpus_storage.py',
                         'python3 deploy/github/corpus_manifest.py create',
                         'python3 deploy/github/corpus_publish.py',
                         'python3 deploy/github/corpus_resign.py'):
            self.assertIn(required, text)
        self.assertIn('.github/workflows/corpus-release.yml:', (ROOT / '.github/actionlint.yaml').read_text())

    def test_checkout_holds_the_full_main_history_for_fixture_lookup(self):
        workflow = yaml.safe_load(WORKFLOW.read_text())
        checkout = next(step for step in workflow['jobs']['release']['steps'] if step.get('uses', '').startswith('actions/checkout@'))
        self.assertEqual(checkout['with']['fetch-depth'], 0)
        self.assertFalse(checkout['with']['persist-credentials'])

    def test_installs_verified_aws_before_credentials(self):
        text = (ROOT / '.github/workflows/corpus-release.yml').read_text()
        workflow = yaml.safe_load(text)
        for job in workflow['jobs'].values():
            names = [step.get('name') for step in job['steps']]
            self.assertLess(names.index('Install AWS CLI'), next(i for i, name in enumerate(names) if name and name.startswith('Download corpus objects')))
        step = next(step['run'] for step in workflow['jobs']['verify-dump']['steps'] if step.get('name') == 'Install AWS CLI')
        for value in ('awscli-exe-linux-aarch64-2.40.0.zip',
                      'd293743e9e79dc69dc79dcbc23e26d1258193f0dd1253ba0c09ccf56b6123c6e',
                      'sha256sum --check --strict', '$RUNNER_TEMP', '$GITHUB_PATH', 'aws-cli/2.40.0'):
            self.assertIn(value, step)
        self.assertNotIn('sudo', step)
        self.assertNotIn('--update', step)

    def test_secrets_are_environment_only_and_verification_has_no_skip_flags(self):
        text = (ROOT / '.github/workflows/corpus-release.yml').read_text()
        self.assertIn('AWS_ACCESS_KEY_ID: ${{ secrets.RELEASES_READ_KEY_ID }}', text)
        self.assertIn('AWS_SECRET_ACCESS_KEY: ${{ secrets.RELEASES_READ_KEY_SECRET }}', text)
        self.assertIn('OCI_S3_ENDPOINT: ${{ vars.OCI_S3_ENDPOINT }}', text)
        for run in re.findall(r'run: \|\n((?:          .*\n|\n)+)', text):
            self.assertNotIn('secrets.', run)
            self.assertNotRegex(run, r'(echo|printenv|set -x|env\s*$).*AWS_')
        for path in (ROOT / 'deploy/github').glob('*.py'):
            if path.name.endswith('_test.py'):
                continue
            for flag in ('--insecure-ignore-tlog', '--insecure-ignore-sct', '--allow-insecure-registry'):
                self.assertNotIn(flag, path.read_text())


class CorpusDispatchInputTest(unittest.TestCase):
    def setUp(self):
        self.workflow = yaml.safe_load(WORKFLOW.read_text())
        self.job = self.workflow['jobs']['release']
        self.steps = self.job['steps']

    def step(self, prefix):
        return next(step for step in self.steps if step.get('name', '').startswith(prefix))

    def test_dispatch_takes_three_required_inputs_and_an_optional_release_pin(self):
        inputs = self.workflow[True]['workflow_dispatch']['inputs']
        self.assertEqual(list(inputs), ['country', 'rel', 'report_sha256', 'release_sha256'])
        self.assertTrue(all(item['type'] == 'string' for item in inputs.values()))
        self.assertEqual([name for name, item in inputs.items() if item['required'] is True], ['country', 'rel', 'report_sha256'])
        self.assertEqual((inputs['release_sha256']['required'], inputs['release_sha256']['default']), (False, ''))

    def test_hashes_reach_commands_only_through_the_environment(self):
        self.assertEqual(self.job['env']['REPORT_SHA256'], '${{ inputs.report_sha256 }}')
        self.assertEqual(self.job['env']['RELEASE_SHA256'], '${{ inputs.release_sha256 }}')
        self.assertIn('[[ $REPORT_SHA256 =~ ^[0-9a-f]{64}$ ]]', self.steps[0]['run'])
        self.assertIn('[[ -z $RELEASE_SHA256 || $RELEASE_SHA256 =~ ^[0-9a-f]{64}$ ]]', self.steps[0]['run'])
        self.assertNotIn('${{ inputs', ''.join(step.get('run', '') for step in self.steps))
        self.assertEqual(self.step('Require a signed release')['run'],
                         'python3 deploy/github/corpus_pin.py "$COUNTRY" "$REL" "$RELEASE_SHA256" "$RELEASE_DIR"')
        self.assertEqual(self.step('Download corpus objects')['run'],
                         'python3 deploy/github/corpus_storage.py "$COUNTRY" "$REL" "$REPORT_SHA256" "$RELEASE_SHA256" "$RELEASE_DIR"')
        self.assertIn('python3 deploy/github/corpus_publish.py "$REPORT_SHA256" "$RELEASE_SHA256" "$RELEASE_DIR"',
                      self.step('Validate, sign')['run'])
        self.assertIn('python3 deploy/github/corpus_resign.py "$COUNTRY" "$REL" "$REPORT_SHA256" "$RELEASE_DIR"',
                      self.step('Sign the verified corpus manifest again')['run'])

    def test_signed_release_check_runs_without_credentials_between_the_tools_and_the_download(self):
        order = [self.steps.index(self.step(name)) for name in ('Install signing', 'Require a signed release', 'Download corpus objects')]
        self.assertEqual(order, sorted(order))
        self.assertNotIn('env', self.step('Require a signed release'))
        self.assertFalse([step for step in self.steps if 'continue-on-error' in step])

    def test_an_empty_release_pin_runs_only_the_manifest_only_re_sign_without_the_read_key(self):
        conditions = {step['name']: step['if'] for step in self.steps if 'if' in step}
        first_sign = "inputs.release_sha256 != ''"
        self.assertEqual(conditions, {'Install AWS CLI': first_sign,
                                      'Download corpus objects and build record with size checks': first_sign,
                                      'Validate, sign, verify and publish corpus release': first_sign,
                                      'Sign the verified corpus manifest again': "inputs.release_sha256 == ''"})
        resign = self.step('Sign the verified corpus manifest again')
        self.assertEqual(self.steps[-1], resign)
        self.assertEqual(resign['env'], {'GITHUB_TOKEN': '${{ secrets.GITHUB_TOKEN }}', 'ACTOR': '${{ github.actor }}'})
        self.assertNotRegex(resign['run'], r'AWS_|OCI_|aws |corpus_(manifest|publish|storage|previous)')

    def test_dump_verification_is_isolated_and_skipped_for_resigning(self):
        verify = self.workflow['jobs']['verify-dump']
        self.assertEqual(self.job['needs'], 'verify-dump')
        self.assertNotIn('id-token', verify['permissions'])
        self.assertNotIn('packages', verify['permissions'])
        for name in ('Download corpus objects for verification', 'Verify corpus dump row'):
            step = next(step for step in verify['steps'] if step.get('name') == name)
            self.assertEqual(step['if'], "inputs.release_sha256 != ''")
        self.assertEqual(set(verify['outputs']), {'dump_sha256', 'row_sha256', 'recipes_plain'})
        env = self.step('Validate, sign')['env']
        for key, output in (('VERIFIED_DUMP_SHA256', 'dump_sha256'), ('VERIFIED_ROW_SHA256', 'row_sha256'),
                            ('VERIFIED_RECIPES_PLAIN', 'recipes_plain')):
            self.assertEqual(env[key], '${{ needs.verify-dump.outputs.' + output + ' }}')

    def test_no_step_before_publish_runs_registry_tools_with_the_read_key(self):
        publish = self.steps.index(self.step('Validate, sign'))
        for step in self.steps[:publish]:
            holds_key = re.search(r'secrets\.|AWS_|OCI_', yaml.safe_dump(step.get('env', {})))
            runs_tools = re.search(r'\b(oras|cosign)\b|corpus_pin\.py|install-tools', step.get('run', ''))
            with self.subTest(step=step.get('name')):
                self.assertFalse(holds_key and runs_tools)
        self.assertIn('secrets.', yaml.safe_dump(self.step('Download corpus objects')['env']))

    def first_step(self, **values):
        with tempfile.TemporaryDirectory() as temporary:
            github_env = Path(temporary) / 'github-env'
            env = dict(PATH=os.environ['PATH'], GITHUB_REF='refs/heads/main', GITHUB_ENV=str(github_env),
                       RUNNER_TEMP=temporary, COUNTRY='vn', REL='20990102_1', REPORT_SHA256=HASH,
                       RELEASE_SHA256='b' * 64) | values
            env = {key: value for key, value in env.items() if value is not None}
            result = subprocess.run(['bash', '-e', '-c', self.steps[0]['run']], env=env, capture_output=True, text=True)
            return result.returncode, github_env.exists()

    def test_first_step_refuses_a_missing_or_malformed_report_hash(self):
        self.assertEqual(self.first_step(), (0, True))
        for value in (None, '', 'a' * 63, 'a' * 65, 'A' * 64, 'a' * 63 + 'F', 'g' * 64, HASH + '\n',
                      ' ' + 'a' * 63, 'sha256:' + HASH, 'a' * 32 + ' ' + 'a' * 31):
            with self.subTest(value=value):
                self.assertEqual(self.first_step(REPORT_SHA256=value), (1, False))
        for values in (dict(COUNTRY='VN'), dict(REL='20990102')):
            with self.subTest(values=values):
                self.assertEqual(self.first_step(**values), (1, False))

    def test_first_step_accepts_an_empty_release_pin_and_refuses_a_malformed_one(self):
        for value in (None, ''):
            with self.subTest(value=value):
                self.assertEqual(self.first_step(RELEASE_SHA256=value), (0, True))
        for value in ('b' * 63, 'b' * 65, 'B' * 64, 'g' * 64, 'b' * 64 + '\n', ' ', 'sha256:' + 'b' * 64):
            with self.subTest(value=value):
                self.assertEqual(self.first_step(RELEASE_SHA256=value), (1, False))


if __name__ == '__main__':
    unittest.main()
