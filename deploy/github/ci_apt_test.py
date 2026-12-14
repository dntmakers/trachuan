import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[2]
UBUNTU = '/etc/apt/sources.list.d/ubuntu.sources'
KEYRING = '/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc'
FINGERPRINT = 'B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8'


class CIAptTest(unittest.TestCase):
    def setUp(self):
        self.workflows = {name: yaml.safe_load((ROOT / f'.github/workflows/{name}.yml').read_text())['jobs']
                          for name in ('ci', 'images', 'frameworks-release')}
        self.jobs = self.workflows['ci']
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        self.log = self.root / 'calls.jsonl'
        self.command('sudo', '''
import json, os, pathlib, sys
args = sys.argv[1:]
if args[0] == 'apt-get':
    options = [args[i + 1] for i, arg in enumerate(args[:-1]) if arg == '-o']
    parts = next((x.split('=', 1)[1] for x in options if x.startswith('Dir::Etc::sourceparts=')), '')
    sources = {}
    mode = None
    source_dir = pathlib.Path(parts)
    if (parts and source_dir.parent == pathlib.Path(os.environ['APT_TEST_ROOT'])
            and source_dir.name.startswith('trachuan-ci-apt.') and not source_dir.is_symlink() and source_dir.is_dir()):
        mode = source_dir.stat().st_mode & 0o777
        for item in source_dir.iterdir():
            sources[item.name] = {'link': os.readlink(item)} if item.is_symlink() else {
                'text': item.read_text(), 'mode': item.stat().st_mode & 0o777}
    with open(os.environ['APT_TEST_LOG'], 'a') as out:
        out.write(json.dumps({'args': args, 'sources': sources, 'mode': mode}) + '\\n')
    sys.exit(1 if os.environ.get('APT_TEST_FAIL_UPDATE') == '1' and 'update' in args else 0)
if args[0] == 'tee':
    sys.stdin.read()
    sys.exit(0)
if args[0] == 'install':
    sys.exit(0)
sys.exit(2)
''')
        self.command('mktemp', '''
import os, sys, tempfile
if sys.argv[1:] != ['-d', '/tmp/trachuan-ci-apt.XXXXXXXXXX']:
    sys.exit(2)
print(tempfile.mkdtemp(prefix='trachuan-ci-apt.', dir=os.environ['APT_TEST_ROOT']))
''')
        self.command('curl', "import sys\nsys.stdout.write('invented key')\n")
        self.command('gpg', "import os\nprint('fpr:::::::::' + os.environ.get('APT_TEST_FINGERPRINT', '') + ':')\n")

    def command(self, name, body):
        path = self.bin / name
        path.write_text('#!' + sys.executable + '\n' + body)
        path.chmod(0o700)

    def run_step(self, script, **extra):
        env = dict(PATH=str(self.bin) + os.pathsep + os.defpath, HOME=str(self.root),
                   APT_TEST_LOG=str(self.log), APT_TEST_ROOT=str(self.root), APT_TEST_FINGERPRINT=FINGERPRINT,
                   TMPDIR=str(self.root), PYTHONDONTWRITEBYTECODE='1')
        env.update(extra)
        prelude = '''test() {
  if [[ "$1" == -f && "$2" == /etc/apt/sources.list.d/ubuntu.sources ]]; then
    [[ "${APT_TEST_MISSING_UBUNTU:-0}" != 1 ]]
  elif [[ "$1" == ! && "$2" == -e && "$3" == /etc/postgresql/18 ]]; then
    return 0
  else
    builtin test "$@"
  fi
}
'''
        result = subprocess.run(['bash', '-e', '-o', 'pipefail', '-c', prelude + script], cwd=ROOT,
                                env=env, capture_output=True, text=True)
        calls = [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []
        return result, calls

    def step(self, job, name, workflow='ci'):
        return next(step['run'] for step in self.workflows[workflow][job]['steps'] if step.get('name') == name)

    def assert_sources(self, call, postgres):
        args = call['args']
        options = [args[i + 1] for i, arg in enumerate(args[:-1]) if arg == '-o']
        self.assertEqual([option for option in options if option.startswith('Dir::Etc::sourcelist=')],
                         ['Dir::Etc::sourcelist=/dev/null'])
        part_options = [option for option in options if option.startswith('Dir::Etc::sourceparts=')]
        self.assertEqual(len(part_options), 1)
        parts = part_options[0].split('=', 1)[1]
        expected_options = {'Dir::Etc::sourcelist=/dev/null', part_options[0]}
        if postgres:
            expected_options.add('Acquire::Retries=3')
        if 'update' in args:
            expected_options.add('APT::Update::Error-Mode=any')
        self.assertEqual(set(options), expected_options)
        self.assertEqual(len(options), len(expected_options))
        self.assertEqual(Path(parts).parent, self.root)
        self.assertFalse(Path(parts).exists(), 'temporary sources were not removed')
        self.assertEqual(call['mode'], 0o755)
        sources = call['sources']
        self.assertEqual(sources.get('ubuntu.sources'), {'link': UBUNTU})
        self.assertEqual(set(sources), {'ubuntu.sources', 'pgdg.list'} if postgres else {'ubuntu.sources'})
        if postgres:
            self.assertEqual(sources['pgdg.list']['text'],
                             f'deb [signed-by={KEYRING}] https://apt.postgresql.org/pub/repos/apt noble-pgdg main\n')
            self.assertEqual(sources['pgdg.list']['mode'], 0o644)

    def test_each_apt_operation_uses_only_its_explicit_sources(self):
        static = next(step['run'] for step in self.jobs['static']['steps']
                      if 'apt-get' in step.get('run', ''))
        cases = [('static', static, 'shellcheck', False),
                 ('deploy', self.step('deploy', 'Install PostgreSQL server programs'), 'postgresql-18', True),
                 ('images', self.step('host-suite', 'Install PostgreSQL server programs', 'images'), 'postgresql-18', True),
                 ('integration', self.step('integration', 'Install PostgreSQL client'), 'postgresql-client-18', True),
                 ('release', self.step('verify-dump', 'Install PostgreSQL client', 'frameworks-release'), 'postgresql-client-18', True)]
        for name, script, package, postgres in cases:
            with self.subTest(job=name):
                self.log.unlink(missing_ok=True)
                result, calls = self.run_step(script)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(len(calls), 2)
                for call in calls:
                    self.assert_sources(call, postgres)
                self.assertEqual(calls[0]['args'][-1:], ['update'])
                expected_install = ['install', '-y']
                if name in ('deploy', 'images'):
                    expected_install.append('--no-install-recommends')
                expected_install.append(package)
                self.assertEqual(calls[1]['args'][calls[1]['args'].index('install'):], expected_install)
                if postgres:
                    self.assertIn('curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 '
                                  'https://www.postgresql.org/media/keys/ACCC4CF8.asc', script)
                    self.assertNotIn('/etc/apt/sources.list.d/pgdg.list', script)

    def test_all_apt_steps_are_covered(self):
        found = [(workflow, name, step.get('name', '')) for workflow, jobs in self.workflows.items()
                 for name, job in jobs.items() for step in job.get('steps', []) if 'apt-get' in step.get('run', '')]
        self.assertEqual(found, [('ci', 'static', ''), ('ci', 'deploy', 'Install PostgreSQL server programs'),
                                 ('ci', 'integration', 'Install PostgreSQL client'),
                                 ('images', 'host-suite', 'Install PostgreSQL server programs'),
                                 ('frameworks-release', 'verify-dump', 'Install PostgreSQL client')])

    def test_corresponding_installers_match(self):
        self.assertEqual(self.step('deploy', 'Install PostgreSQL server programs'),
                         self.step('host-suite', 'Install PostgreSQL server programs', 'images'))
        self.assertEqual(self.step('integration', 'Install PostgreSQL client'),
                         self.step('verify-dump', 'Install PostgreSQL client', 'frameworks-release'))

    def test_missing_ubuntu_sources_stops_all_installers(self):
        static = next(step['run'] for step in self.jobs['static']['steps'] if 'apt-get' in step.get('run', ''))
        scripts = [static, self.step('deploy', 'Install PostgreSQL server programs'),
                   self.step('host-suite', 'Install PostgreSQL server programs', 'images'),
                   self.step('integration', 'Install PostgreSQL client'),
                   self.step('verify-dump', 'Install PostgreSQL client', 'frameworks-release')]
        for script in scripts:
            with self.subTest(script=script[:60]):
                self.log.unlink(missing_ok=True)
                result, calls = self.run_step(script, APT_TEST_MISSING_UBUNTU='1')
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(calls, [])
                self.assertEqual(list(self.root.glob('trachuan-ci-apt.*')), [])

    def test_static_update_failure_stops_install(self):
        script = next(step['run'] for step in self.jobs['static']['steps'] if 'apt-get' in step.get('run', ''))
        result, calls = self.run_step(script, APT_TEST_FAIL_UPDATE='1')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(len(calls), 1)
        self.assert_sources(calls[0], False)

    def test_bad_key_and_failed_update_stop_before_install(self):
        for workflow, job, name in [('ci', 'deploy', 'Install PostgreSQL server programs'),
                                    ('images', 'host-suite', 'Install PostgreSQL server programs'),
                                    ('ci', 'integration', 'Install PostgreSQL client'),
                                    ('frameworks-release', 'verify-dump', 'Install PostgreSQL client')]:
            script = self.step(job, name, workflow)
            with self.subTest(job=job, failure='key'):
                self.log.unlink(missing_ok=True)
                result, calls = self.run_step(script, APT_TEST_FINGERPRINT='wrong')
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(calls, [])
            with self.subTest(job=job, failure='update'):
                self.log.unlink(missing_ok=True)
                result, calls = self.run_step(script, APT_TEST_FAIL_UPDATE='1')
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(len(calls), 1)
                self.assertIn('update', calls[0]['args'])
                self.assert_sources(calls[0], True)


if __name__ == '__main__':
    unittest.main()
