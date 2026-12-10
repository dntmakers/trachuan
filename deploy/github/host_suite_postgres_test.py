import pathlib
import re
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / '.github/workflows'
SUITE = "unittest discover -s deploy/host -p '*_test.py'"
INSTALL = re.compile(r"      - name: Install PostgreSQL server programs\n        run: \|\n(?:          .*\n)+")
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
                    steps.add(install.group(0))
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
        self.assertEqual(fetches, 4)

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


if __name__ == '__main__':
    unittest.main()
