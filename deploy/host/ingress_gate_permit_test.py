import ast
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

from ingress_gate_test import CONTROLLER_PID, GATE_PID, GateHost, SCRIPT, load
from updater.ingress_gate_parity_test import stdlib_names


class GatePermitTest(unittest.TestCase):
    def setUp(self):
        self.host = GateHost(self)
        self.host.ready('enabled')

    def test_bound_permit_allows_start(self):
        self.host.permit()
        self.assertEqual(self.host.caddy(), 0)
        self.assertEqual(self.host.sleeps, [])

    def test_missing_permit_waits_at_most_five_seconds_then_denies(self):
        self.assertEqual(self.host.caddy(), 75)
        self.assertTrue(self.host.sleeps)
        self.assertLessEqual(round(sum(self.host.sleeps), 6), 5.0)
        self.assertGreaterEqual(self.host.clock[0] - 1000, 5000)

    def test_permit_published_while_waiting_is_used(self):
        def publish(seconds):
            GateHost.sleep(self.host, seconds)
            if len(self.host.sleeps) == 3:
                self.host.permit(issued_ms=str(self.host.clock[0]), expires_ms=str(self.host.clock[0] + 5000))
        self.assertEqual(self.host.caddy(sleep=publish), 0)
        self.assertEqual(len(self.host.sleeps), 3)

    def test_unsafe_or_malformed_permit_is_invalid(self):
        permit = self.host.runtime / 'caddy-permit.json'
        good = self.host.permit()
        for data in (b'{', b'{}', good.rstrip(b'\n') + b' ' * 4096):
            with self.subTest(data=data[:20]):
                self.host.write(permit, data)
                self.assertEqual(self.host.caddy(), 255)
        self.host.write(permit, good, 0o666)
        self.assertEqual(self.host.caddy(), 255)
        self.host.write(permit, good)
        with self.host.foreign(permit):
            self.assertEqual(self.host.caddy(), 255)
        permit.rename(self.host.root / 'permit.json')
        permit.symlink_to(self.host.root / 'permit.json')
        self.assertEqual(self.host.caddy(), 255)

    def test_binding_mismatches_deny(self):
        cases = {
            'boot': dict(boot='1' * 32),
            'invocation': dict(invocation='1' * 32),
            'gate pid': dict(gate={'pid': GATE_PID + 1, 'start_ticks': '700'}),
            'gate start': dict(gate={'pid': GATE_PID, 'start_ticks': '701'}),
            'controller start': dict(controller={'pid': CONTROLLER_PID, 'start_ticks': '601'}),
            'controller gone': dict(controller={'pid': 99, 'start_ticks': '600'}),
            'expired': dict(issued_ms='100', expires_ms='999'),
            'not yet issued': dict(issued_ms='1001', expires_ms='1002'),
        }
        for name, change in cases.items():
            with self.subTest(name=name):
                self.host.permit(**change)
                self.assertEqual(self.host.caddy(), 75)

    def test_exiting_controller_denies(self):
        self.host.permit()
        real = Path.read_bytes
        def exiting(path):
            if path == self.host.root / f'proc/{CONTROLLER_PID}/stat':
                raise ProcessLookupError('exited')
            return real(path)
        with mock.patch.object(Path, 'read_bytes', exiting):
            self.assertEqual(self.host.caddy(), 75)

    def test_invocation_identity_comes_from_systemd(self):
        self.host.permit()
        self.assertEqual(self.host.caddy(environ={}), 75)
        self.assertEqual(self.host.caddy(environ={'INVOCATION_ID': 'bad'}), 75)
        self.assertEqual(self.host.caddy(environ={'INVOCATION_ID': '1' * 32}), 75)

    def test_expiry_boundaries_allow(self):
        for issued, expires in (('1000', '1000'), ('500', '1000'), ('1000', '6000')):
            with self.subTest(issued=issued, expires=expires):
                self.host.permit(issued_ms=issued, expires_ms=expires)
                self.assertEqual(self.host.caddy(), 0)


class GateCommandTest(unittest.TestCase):
    def run_helper(self, script, *args, env=None):
        environment = {key: value for key, value in os.environ.items() if not key.startswith('PYTHON')}
        environment.update(env or {})
        return subprocess.run([sys.executable, '-I', str(script), *args], capture_output=True, env=environment,
                              cwd='/').returncode

    def test_only_exact_gate_argv_is_accepted(self):
        for args in ((), ('bogus',), ('check', 'extra'), ('caddy', 'extra'), ('caddy', '--help'), ('-h',),
                     ('set', 'deploy'), ('clear', 'deploy'), ('set-private', 'portal-secret'), ('reconcile', 'x')):
            with self.subTest(args=args):
                self.assertEqual(self.run_helper(SCRIPT, *args), 255)

    def test_caddy_runs_isolated_and_denies_without_runtime_directory(self):
        if Path('/run/trachuan-ingress').exists():
            self.skipTest('host carries a live ingress runtime directory')
        with tempfile.TemporaryDirectory() as temp:
            planted = Path(temp)
            for name in ('json', 'hashlib', 'os', 'stat'):
                (planted / f'{name}.py').write_text('raise SystemExit(3)\n')
            script = planted / 'ingress-hold.py'
            shutil.copyfile(SCRIPT, script)
            self.assertEqual(self.run_helper(script, 'caddy', env={'PYTHONPATH': temp}), 75)

    def test_every_exception_maps_to_invalid(self):
        module = load()
        with mock.patch.object(module.Gate, 'evaluate', side_effect=RuntimeError('boom')):
            self.assertEqual(module.main(['caddy']), 255)
        with mock.patch.object(module.Holds, 'check', side_effect=KeyError('boom')):
            self.assertEqual(module.main(['check']), 255)

    def test_helper_imports_only_the_standard_library(self):
        tree = ast.parse(SCRIPT.read_bytes())
        names = set()
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                names.update(alias.name.split('.')[0] for alias in node.names)
            elif isinstance(node, ast.ImportFrom):
                self.assertEqual(node.level, 0)
                names.add(node.module.split('.')[0])
            elif isinstance(node, ast.Call) and isinstance(node.func, ast.Name):
                self.assertNotIn(node.func.id, ('__import__', 'exec', 'eval', 'compile'))
        self.assertTrue(names)
        self.assertEqual(names - stdlib_names(), set())

    def test_helper_stays_within_the_code_limit(self):
        self.assertLessEqual(len(SCRIPT.read_bytes().splitlines()), 400)


if __name__ == '__main__':
    unittest.main()
