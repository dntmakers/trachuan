import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import textwrap
import unittest

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT/'.github/workflows/ci.yml'


class DeployCITest(unittest.TestCase):
    def preflight(self, paths, event='pull_request'):
        script = re.search(r'      - id: paths\n.*?        run: \|\n((?:          [^\n]*\n|\n)+)',
                           WORKFLOW.read_text(), re.S).group(1)
        with tempfile.TemporaryDirectory() as work:
            work = Path(work)
            git = work/'git'
            git.write_text('''#!/usr/bin/env python3
import json, os, sys
assert sys.argv[1:7] == ['diff', '--no-ext-diff', '--no-textconv', '--no-renames', '--name-only', '-z']
for path in json.loads(os.environ['CHANGED_PATHS']): sys.stdout.buffer.write(path.encode()+b'\\0')
''')
            git.chmod(0o755)
            output = work/'output'
            env = dict(os.environ, PATH=str(work)+os.pathsep+os.environ['PATH'], TMPDIR=str(work),
                       EVENT_NAME=event, BASE_SHA='a'*40, HEAD_SHA='b'*40,
                       CHANGED_PATHS=json.dumps(paths), GITHUB_OUTPUT=str(output))
            result = subprocess.run(['bash', '-e', '-o', 'pipefail', '-c', textwrap.dedent(script)], env=env, capture_output=True, text=True, timeout=5)
            self.assertEqual(result.returncode, 0, result.stderr)
            return dict(line.split('=', 1) for line in output.read_text().splitlines())

    def test_deploy_changes_select_static_gate_on_pull_requests(self):
        for path in ['deploy/host/backup.py', 'deploy/images/check-image.py',
                     'deploy/github/manifest.py', 'deploy/github/settings.json',
                     'deploy/host/render-units-test.sh', '.github/workflows/images.yml',
                     '.github/workflows/rollback.yml', '.github/workflows/ci.yml']:
            with self.subTest(path=path):
                self.assertEqual(self.preflight([path])['go'], 'true')

    def test_docs_select_static_when_tests_read_them(self):
        for path in ['docs/design/backups.md', 'docs/design/nested/example.md',
                     'docs/runbooks/release-restore.md', 'docs/runbooks/nested/example.md']:
            with self.subTest(path=path):
                self.assertEqual(self.preflight([path])['go'], 'true')
        self.assertEqual(self.preflight(['docs/standards/engineering.md'])['go'], 'false')
        self.assertEqual(self.preflight(['README.md'])['go'], 'false')
        self.assertEqual(self.preflight([], event='push')['go'], 'true')

    def test_agenteval_paths_select_the_harness_job(self):
        for path in ['apps/agenteval/src/trachuan_agenteval/agent.py',
                     'apps/agenteval/tests/fixtures/matcher_ranges.json',
                     'apps/agenteval/uv.lock', '.github/workflows/ci.yml']:
            with self.subTest(path=path):
                self.assertEqual(self.preflight([path])['agenteval'], 'true')
        for path in ['docs/runbooks/agent-eval.md', 'apps/docembed/pyproject.toml',
                     'apps/web/app/app.vue']:
            with self.subTest(path=path):
                self.assertEqual(self.preflight([path])['agenteval'], 'false')
        self.assertEqual(self.preflight([], event='push')['agenteval'], 'true')

    def test_image_inputs_select_the_affected_image_on_pull_requests(self):
        both = ('true', 'true')
        server, queryembed, neither = ('true', 'false'), ('false', 'true'), ('false', 'false')
        for path, wanted in {
                'deploy/images/server.Containerfile': server,
                'deploy/images/queryembed.Containerfile': queryembed,
                'internal/embedding/recipes/compatibility.json': queryembed,
                'internal/embedding/recipes/vi-v2-query.json': queryembed,
                'deploy/github/embedding_registry.py': queryembed, 'deploy/github/embedding_pairs.py': queryembed,
                'deploy/github/embedding_module.py': queryembed, 'deploy/github/manifest.py': neither,
                'go.mod': both, 'deploy/images/check-image.py': both, 'deploy/images/toolchain_check.py': both,
                'deploy/images/web.Containerfile': neither, 'internal/embedding/recipe.go': neither,
                'docs/design/embedding-runtime-builds.md': neither}.items():
            with self.subTest(path=path):
                outputs = self.preflight([path])
                self.assertEqual((outputs['image_server'], outputs['image_queryembed']), wanted)
        outputs = self.preflight([], event='push')
        self.assertEqual((outputs['image_server'], outputs['image_queryembed']), both)

    def test_images_job_builds_checks_and_is_required(self):
        workflow = WORKFLOW.read_text()
        for name in ('image_server', 'image_queryembed'):
            self.assertIn(f'      {name}: ${{{{ steps.paths.outputs.{name} }}}}\n', workflow)
        job = workflow.split('\n  images:\n', 1)[1].split('\n  docembed:\n', 1)[0]
        for line in ['needs: [preflight]', 'runs-on: ubuntu-24.04-arm', 'timeout-minutes: 15',
                     "if: needs.preflight.outputs.image_server == 'true' || needs.preflight.outputs.image_queryembed == 'true'",
                     'SERVER: ${{ needs.preflight.outputs.image_server }}',
                     'QUERYEMBED: ${{ needs.preflight.outputs.image_queryembed }}', 'go-version-file: go.mod',
                     'python3 deploy/images/check-image.py trachuan-server:check server',
                     'python3 deploy/images/check-image.py trachuan-queryembed:check queryembed']:
            self.assertIn(line, job)
        self.assertNotIn('continue-on-error', job)
        aggregate = workflow.split('\n  ci:\n', 1)[1]
        needs = re.search(r'    needs:\s*\[([^\]]+)\]', aggregate).group(1)
        self.assertIn('images', [name.strip() for name in needs.split(',')])
        script = textwrap.dedent(aggregate.split('      - run: |\n', 1)[1])
        gate = script[script.index('if [ "$IMAGE_SERVER"'):]
        gate = gate[:gate.index('\nfi\n') + 4]
        for server, queryembed, result, passes in [
                ('true', 'false', 'success', True), ('false', 'true', 'success', True),
                ('false', 'false', 'skipped', True), ('true', 'true', 'skipped', False),
                ('false', 'true', 'failure', False), ('false', 'false', 'success', False), ('', '', 'skipped', False)]:
            with self.subTest(server=server, queryembed=queryembed, result=result):
                env = dict(os.environ, IMAGE_SERVER=server, IMAGE_QUERYEMBED=queryembed, IMAGES=result)
                code = subprocess.run(['bash', '-e', '-c', gate], env=env, timeout=5).returncode
                self.assertEqual(code == 0, passes)
        for line in ['IMAGE_SERVER: ${{ needs.preflight.outputs.image_server }}',
                     'IMAGE_QUERYEMBED: ${{ needs.preflight.outputs.image_queryembed }}',
                     'IMAGES: ${{ needs.images.result }}']:
            self.assertIn(line, aggregate)

    def test_agenteval_job_uses_python_pins_and_the_required_gate(self):
        workflow = WORKFLOW.read_text()
        job = workflow.split('\n  agenteval:\n', 1)[1].split('\n  queryembed:\n', 1)[0]
        self.assertIn("if: needs.preflight.outputs.agenteval == 'true'", job)
        self.assertIn('working-directory: apps/agenteval', job)
        for command in ['uv sync --frozen', 'uv run --frozen pytest',
                        'uv run --frozen ruff check', 'uv run --frozen ruff format --check']:
            self.assertIn('      - run: ' + command + '\n', job)
        docembed = workflow.split('\n  docembed:\n', 1)[1].split('\n  agenteval:\n', 1)[0]
        self.assertEqual(re.findall(r'      - uses: (\S+)', job),
                         re.findall(r'      - uses: (\S+)', docembed))
        aggregate = workflow.split('\n  ci:\n', 1)[1]
        needs = re.search(r'    needs:\s*\[([^\]]+)\]', aggregate).group(1)
        self.assertIn('agenteval', [name.strip() for name in needs.split(',')])
        self.assertIn('AGENTEVAL_NEEDED: ${{ needs.preflight.outputs.agenteval }}', aggregate)
        self.assertIn('AGENTEVAL: ${{ needs.agenteval.result }}', aggregate)
        self.assertIn('test "$AGENTEVAL" = success', aggregate)
        self.assertIn('test "$AGENTEVAL" = skipped', aggregate)

    def test_required_deploy_job_runs_all_deploy_checks(self):
        workflow = WORKFLOW.read_text()
        static = workflow.split('\n  static:\n', 1)[1].split('\n  deploy:\n', 1)[0]
        deploy = workflow.split('\n  deploy:\n', 1)[1].split('\n  integration:\n', 1)[0]
        self.assertNotIn('python3 -m unittest', static)
        commands = re.findall(r'(?m)^(?:      - |        )run: (.+)', deploy)
        for command in ["PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/host -p '*_test.py'",
                        "PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/images -p '*_test.py'",
                        "PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/github -p '*_test.py'",
                        'bash deploy/github/actionlint.sh',
                        'bash deploy/host/render-units-test.sh',
                        'python3 deploy/host/check-mounts.py deploy/host/deploy-policy.json']:
            self.assertEqual(commands.count(command), 1, command)
        self.assertIn("if: needs.preflight.outputs.go == 'true'", deploy)
        aggregate = workflow.split('\n  ci:\n', 1)[1]
        self.assertIn('DEPLOY: ${{ needs.deploy.result }}', aggregate)
        self.assertIn('test "$STATIC" = success && test "$DEPLOY" = success', aggregate)
        self.assertIn('test "$STATIC" = skipped && test "$DEPLOY" = skipped', aggregate)


if __name__ == '__main__':
    unittest.main()
