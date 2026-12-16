import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[2]


class ReleasePostgresPinTest(unittest.TestCase):
    def test_wrapper_passes_pg_restore_arguments_and_stdin(self):
        workflow = yaml.safe_load((ROOT / '.github/workflows/frameworks-release.yml').read_text())
        step = next(step for step in workflow['jobs']['verify-dump']['steps']
                    if step.get('name') == 'Install PostgreSQL client')
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            docker = path / 'docker'
            docker.write_text('#!/bin/sh\nif [ "$1" = pull ]; then exit 0; fi\nprintf "%s\\n" "$@" > "$RUNNER_TEMP/args"\n/bin/cat\n')
            docker.chmod(0o700)
            env = dict(os.environ, RUNNER_TEMP=temporary, PATH=temporary + os.pathsep + os.environ['PATH'])
            subprocess.run(['bash', '-e', '-c', step['run']], env=env, check=True, capture_output=True)
            result = subprocess.run([str(path / 'pg_restore'), '--data-only', '--table=release', '--file=-'],
                                    input=b'synthetic archive', env=env, check=True, capture_output=True)
            self.assertEqual(result.stdout, b'synthetic archive')
            args = (path / 'args').read_text().splitlines()
            self.assertEqual(args[:6], ['run', '--rm', '-i', '--network', 'none', '--pull=never'])
            self.assertEqual(args[-4:], ['pg_restore', '--data-only', '--table=release', '--file=-'])

    def test_both_verify_jobs_use_the_same_pinned_postgres_image(self):
        image = re.search(r'^FROM (\S+)', (ROOT / 'deploy/images/postgres.Containerfile').read_text()).group(1)
        self.assertRegex(image, r'@sha256:[0-9a-f]{64}$')
        for name in ('corpus-release.yml', 'frameworks-release.yml'):
            text = (ROOT / '.github/workflows' / name).read_text()
            with self.subTest(workflow=name):
                self.assertIn(image, text)
                self.assertIn('docker run --rm -i --network none --pull=never', text)
                self.assertNotIn('install -y postgresql-client-18', text)
