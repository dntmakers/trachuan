import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

HOST = Path(__file__).resolve().parent
BASH = shutil.which('bash')
DIGEST = 'sha256:' + '1' * 64
REPOSITORY = 'ghcr.io/dntmakers/trachuan'
PINS = {'SERVER_IMAGE': REPOSITORY + '-server', 'WEB_IMAGE': REPOSITORY + '-web',
        'QUERYEMBED_IMAGE': REPOSITORY + '-queryembed', 'CADDY_IMAGE': 'docker.io/library/caddy',
        'POSTGRES_IMAGE': REPOSITORY + '-postgres'}
CONNECTOR = 'trachuan-cloudflared.container'


class RenderUnitsStatusTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = Path(temporary.name).resolve()
        self.pins = self.work / 'images.env'
        self.write_pins(dict(PINS))
        self.policy = self.work / 'policy.json'
        self.policy.write_bytes((HOST / 'deploy-policy.json').read_bytes())
        self.templates = self.work / 'templates'
        shutil.copytree(HOST / 'quadlet', self.templates)
        self.units = self.work / 'units'
        self.bin = self.work / 'bin'
        self.bin.mkdir()

    def write_pins(self, pins, extra=''):
        self.pins.write_text(''.join('%s=%s@%s\n' % (key, value, DIGEST) for key, value in pins.items()) + extra)

    def render(self, pins=None, units=None, templates=None, policy=None):
        env = dict(os.environ, QUADLET_TEMPLATES=str(templates or self.templates), DEPLOY_POLICY=str(policy or self.policy),
                   PATH=str(self.bin) + os.pathsep + os.environ['PATH'])
        return subprocess.run([BASH, str(HOST / 'render-units.sh'), str(pins or self.pins), str(units or self.units)],
                              env=env, capture_output=True, text=True)

    def assertStatus(self, result, status, needle):
        self.assertEqual(result.returncode, status, result.stderr)
        self.assertIn(needle, result.stderr)

    def refused(self, needle, **options):
        self.assertStatus(self.render(**options), 65, needle)

    def test_a_valid_release_renders_with_status_0(self):
        result = self.render()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((self.units / 'trachuan-server.container').is_file())

    def test_overlong_policy_integer_is_refused_without_runtime_limit(self):
        python = self.bin / 'python3'
        python.write_text('#!/bin/sh\nexec ' + repr(sys.executable) + ' -X int_max_str_digits=0 "$@"\n')
        python.chmod(0o755)
        raw = (HOST / 'deploy-policy.json').read_bytes().strip()
        self.policy.write_bytes(raw[:-1] + b',"extra":' + b'9' * 4301 + b'}')
        self.refused('unreadable deploy policy')
        marker = self.work / 'first-call'
        python.write_text('#!/bin/sh\nif [ ! -e ' + repr(str(marker)) + ' ]; then\n'
                          '  touch ' + repr(str(marker)) + '\n  exit 0\nfi\n'
                          'exec ' + repr(sys.executable) + ' -X int_max_str_digits=0 "$@"\n')
        self.refused('unreadable deploy policy')

    def test_usage_error_keeps_status_1(self):
        result = subprocess.run([BASH, str(HOST / 'render-units.sh')], capture_output=True, text=True)
        self.assertStatus(result, 1, 'usage')

    def test_bad_image_pins_are_refused_with_65(self):
        self.pins.unlink()
        self.refused('expected a regular images.env')
        self.pins.symlink_to(self.work / 'elsewhere')
        self.refused('expected a regular images.env')
        self.pins.unlink()
        cases = (('invalid image assignment', lambda: self.write_pins(PINS, 'junk\n')),
                 ('unknown image key', lambda: self.write_pins(PINS, 'OTHER_IMAGE=x@%s\n' % DIGEST)),
                 ('duplicate SERVER_IMAGE', lambda: self.write_pins(PINS, 'SERVER_IMAGE=%s@%s\n' % (PINS['SERVER_IMAGE'], DIGEST))),
                 ('invalid digest reference', lambda: self.write_pins(dict(PINS, SERVER_IMAGE=PINS['SERVER_IMAGE'] + '@x'))),
                 ('missing WEB_IMAGE', lambda: self.write_pins({key: value for key, value in PINS.items() if key != 'WEB_IMAGE'})),
                 ('images do not belong to one policy repository', lambda: self.write_pins(dict(PINS, CADDY_IMAGE='docker.io/library/other'))))
        for needle, write in cases:
            with self.subTest(needle=needle):
                write()
                self.refused(needle)

    def test_a_policy_that_does_not_admit_the_release_is_refused_with_65(self):
        self.policy.unlink()
        self.refused('expected a regular deploy policy')
        self.policy.symlink_to(self.work / 'elsewhere')
        self.refused('expected a regular deploy policy')
        self.policy.unlink()
        broken = {'not json': b'{', 'not a mapping': b'[]', 'missing images': b'{"repositories": ["x"]}',
                  'empty bytes': b'', 'invalid utf-8': b'\xff\xfe'}
        for name, data in broken.items():
            with self.subTest(name=name):
                self.policy.write_bytes(data)
                self.refused('unreadable deploy policy')
        policy = json.loads((HOST / 'deploy-policy.json').read_text())
        policy['upstream'] = []
        self.policy.write_text(json.dumps(policy))
        self.refused('unreadable deploy policy')
        policy = json.loads((HOST / 'deploy-policy.json').read_text())
        policy['repositories'] = ['dannyota/trachuan']
        policy['images'] = {'dannyota/trachuan': {key: value.replace('dntmakers', 'dannyota') for key, value in policy['images']['dntmakers/trachuan'].items()}}
        self.policy.write_text(json.dumps(policy))
        self.refused('images do not belong to one policy repository')

    def test_connector_input_that_does_not_fit_the_policy_is_refused_with_65(self):
        (self.work / 'target').write_text('x')
        (self.templates / CONNECTOR).symlink_to(self.work / 'target')
        self.refused('unsafe cloudflared template')
        (self.templates / CONNECTOR).unlink()
        (self.templates / CONNECTOR).mkdir()
        self.refused('unsafe cloudflared template')
        (self.templates / CONNECTOR).rmdir()
        (self.templates / CONNECTOR).write_text('[Container]\nImage=@CLOUDFLARED_IMAGE@\n')
        self.refused('missing or invalid cloudflared image')
        self.write_pins(PINS, 'CLOUDFLARED_IMAGE=docker.io/other/cloudflared@%s\n' % DIGEST)
        self.refused('missing or invalid cloudflared image')
        (self.templates / CONNECTOR).unlink()
        self.refused('cloudflared image without unit')

    def test_unsafe_templates_are_refused_with_65(self):
        (self.work / 'target').write_text('x')
        (self.templates / 'trachuan-extra.container').symlink_to(self.work / 'target')
        self.refused('unsafe template')
        (self.templates / 'trachuan-extra.container').unlink()
        (self.templates / 'trachuan-extra.container').mkdir()
        self.refused('unsafe template')
        (self.templates / 'trachuan-extra.container').rmdir()
        (self.templates / 'trachuan-extra.container').write_text('[Container]\nImage=@UNKNOWN_IMAGE@\n')
        self.refused('unknown template placeholder')

    def test_unsafe_targets_are_refused_with_65_and_leave_the_directory_alone(self):
        self.units.mkdir()
        (self.units / 'trachuan-server.container').mkdir()
        self.refused('unsafe destination file')
        (self.units / 'trachuan-server.container').rmdir()
        (self.work / 'target').write_text('x')
        (self.units / 'trachuan-server.container').symlink_to(self.work / 'target')
        self.refused('unsafe destination file')
        (self.units / 'trachuan-server.container').unlink()
        (self.units / 'trachuan.network').mkdir()
        self.refused('unsafe obsolete network unit')
        (self.units / 'trachuan.network').rmdir()
        link = self.work / 'linked'
        link.symlink_to(self.units)
        self.refused('destination must not be a symlink', units=link)
        self.assertEqual(sorted(path.name for path in self.units.iterdir()), [])
        (self.units / CONNECTOR).symlink_to(self.work / 'target')
        self.refused('unsafe cloudflared unit')

    def test_failures_that_are_not_refusals_keep_status_1(self):
        self.units.mkdir()
        (self.units / CONNECTOR).write_text('x')
        for script, needle in (('exit 1', 'cannot inspect cloudflared unit'), ('printf "weird\\n"', 'invalid cloudflared unit state')):
            with self.subTest(needle=needle):
                tool = self.bin / 'systemctl'
                tool.write_text('#!/bin/sh\n' + script + '\n')
                tool.chmod(0o755)
                self.assertStatus(self.render(), 1, needle)


if __name__ == '__main__':
    unittest.main()
