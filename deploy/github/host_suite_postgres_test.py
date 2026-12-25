import pathlib
import re
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / '.github/workflows'
SUITE = "unittest discover -s deploy/host -p '*_test.py'"
INSTALL = re.compile(r"      - name: Install PostgreSQL server programs\n(?:        if: .*\n)?"
                     r"(        run: \|\n(?:          .*\n)+)")
KEY = 'https://www.postgresql.org/media/keys/ACCC4CF8.asc'
CHECK = ('test "$(gpg --show-keys --with-colons /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc'
         " | awk -F: '$1 == \"fpr\" { print $10 }')\" = B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8")


def jobs(name):
    body = (WORKFLOWS / name).read_text().split('\njobs:\n', 1)[1]
    parts = [part for part in re.split(r'(?m)^  (?=[a-z0-9_-]+:\n)', body) if part.strip()]
    return {part.split(':', 1)[0]: part for part in parts}


def permissions(job):
    block = re.search(r'(?m)^    permissions:\n((?:      .*\n)+)', job)
    return sorted(line.strip() for line in block.group(1).splitlines()) if block else None


class HostSuitePostgresTest(unittest.TestCase):
    def test_every_job_that_runs_the_host_suite_on_the_runner_installs_production_postgres_first(self):
        steps = set()
        found = []
        for name in ('ci.yml', 'images.yml'):
            for title, job in jobs(name).items():
                runner_lines = [line for line in job.splitlines() if SUITE in line and 'docker run' not in line]
                if not runner_lines:
                    continue
                found.append((name, title))
                with self.subTest(workflow=name, job=title):
                    install = INSTALL.search(job)
                    self.assertIsNotNone(install)
                    self.assertIn('install -y --no-install-recommends postgresql-18\n', install.group(0))
                    self.assertLess(install.start(), job.index(runner_lines[0]))
                    steps.add(install.group(1))
                    if name == 'images.yml':
                        self.assertIsNone(re.search(r'(?m)^(?: {6}- | {8})if:', job))
                    else:
                        self.assertIn("server programs\n        if: matrix.leg == 'host'\n", install.group(0))
                        self.assertIn("      - if: matrix.leg == 'host'\n        run: PYTHONDONTWRITEBYTECODE=1 "
                                      "python3 -m " + SUITE + '\n', job)
        self.assertEqual(found, [('ci.yml', 'deploy'), ('images.yml', 'host-suite')])
        self.assertEqual(len(steps), 1)

    def test_every_fetch_of_the_package_signing_key_checks_its_fingerprint_before_use(self):
        fetches = 0
        for path in sorted(WORKFLOWS.glob('*.yml')):
            lines = path.read_text().splitlines()
            for number, line in enumerate(lines):
                if KEY not in line:
                    continue
                fetches += 1
                with self.subTest(workflow=path.name, line=number + 1):
                    self.assertEqual(lines[number + 1].strip(), CHECK)
        self.assertEqual(fetches, 3)

    def test_the_release_workflow_runs_the_suite_in_a_job_that_can_only_read(self):
        images = jobs('images.yml')
        self.assertEqual(permissions(images['host-suite']), ['contents: read'])
        self.assertNotIn('secrets.', images['host-suite'])
        self.assertIn('          persist-credentials: false\n', images['host-suite'])
        self.assertIn('\n    needs: host-suite\n', images['images'])
        self.assertNotIn('continue-on-error', images['host-suite'])
        self.assertIsNone(re.search(r'(?m)^    if:', images['host-suite']))
        self.assertIsNone(re.search(r'(?m)^    if:', images['images']))
        for title, job in images.items():
            if title != 'host-suite':
                with self.subTest(job=title):
                    self.assertNotIn('apt-get', job)
                    self.assertNotIn(SUITE, job)

    def test_the_previous_updater_activation_runs_in_its_own_arm64_job_that_ci_requires(self):
        workflow = jobs('ci.yml')
        deploy, job, aggregate = workflow['deploy'], workflow['activation'], workflow['ci']
        suite = [line for line in deploy.splitlines() if 'docker run' in line and SUITE in line]
        self.assertEqual(len(suite), 1)
        self.assertNotIn('--cap-add', suite[0])
        self.assertNotIn('TRACHUAN_DISPOSABLE_HOST', suite[0])
        self.assertNotIn('released_activation_test', deploy)
        image = re.search(r'docker\.io/library/oraclelinux:9@sha256:[0-9a-f]{64}', suite[0]).group(0)
        self.assertEqual(permissions(job), ['contents: read'])
        for line in ('    needs: [preflight]', "    if: needs.preflight.outputs.go == 'true'", '    runs-on: ubuntu-24.04-arm',
                     '    timeout-minutes: 15', '          persist-credentials: false'):
            self.assertIn('\n' + line + '\n', job)
        step = ('      - run: |\n'
                '          releases=$(python3 -I deploy/host/updater/released_pins.py)\n'
                '          test -n "$releases"\n'
                '          for release in $releases; do\n'
                '            docker run --rm -v "$PWD":/src:ro -w /src/deploy/host '
                '-e PYTHONDONTWRITEBYTECODE=1 -e TRACHUAN_DISPOSABLE_HOST=1 -e TRACHUAN_PREVIOUS_RELEASE="$release" ' +
                image + ' python3 -m unittest updater.released_activation_test\n'
                '          done\n'
                '        timeout-minutes: 10\n')
        self.assertEqual(re.findall(r'(?m)^      - run: ', job), ['      - run: '])
        self.assertIn(step, job)
        needs = re.search(r'    needs: \[([^\]]+)\]', aggregate).group(1)
        self.assertIn('activation', [name.strip() for name in needs.split(',')])
        self.assertIn('ACTIVATION: ${{ needs.activation.result }}', aggregate)
        self.assertIn('test "$DEPLOY" = success && test "$ACTIVATION" = success', aggregate)
        self.assertIn('test "$DEPLOY" = skipped && test "$ACTIVATION" = skipped', aggregate)

if __name__ == '__main__':
    unittest.main()
