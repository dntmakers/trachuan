from contextlib import redirect_stderr, redirect_stdout
import io
import json
import unittest
from unittest import mock

from updater import activation_test as fixture
from updater import main
from updater.deploy_io import canonical


class MainTest(fixture.ActivationFixture, unittest.TestCase):
    def test_invalid_policy_records_failure_without_resetting_state(self):
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(b'{invalid')
        before = self.state.path.read_bytes()
        with mock.patch.object(main, 'Paths', return_value=self.paths), \
             mock.patch.object(main.os, 'geteuid', return_value=0), \
             mock.patch.object(main.os, 'umask'), \
             mock.patch.object(main, 'trusted'), \
             mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'run']), \
             redirect_stderr(io.StringIO()):
            self.assertEqual(main.main(), 1)
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'failed')

    def test_configuration_failure_holds_ingress_only_for_malformed_receipts(self):
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(b'{invalid')
        valid = self.state.path.read_bytes()
        stop = ['systemctl', '--user', 'stop', 'trachuan-caddy.service']
        invalid = 'configuration or state invalid; bootstrap may be required'
        broken = canonical(dict(json.loads(valid), contracts=None))
        for name, data, held, host, suffix in (
                ('valid', valid, False, dict(return_value=self.host), ''),
                ('corrupt', b'{invalid', False, dict(return_value=self.host), ''),
                ('null receipt', broken, True, dict(return_value=self.host), '; caddy stopped'),
                ('host unavailable', broken, False, dict(side_effect=OSError('host')), '; ingress hold failed')):
            with self.subTest(state=name), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main, 'Host', **host), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main, 'trusted'), \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'run']), \
                 redirect_stderr(io.StringIO()):
                self.paths.hold.unlink(missing_ok=True)
                self.state.path.write_bytes(data)
                self.calls.clear()
                self.assertEqual(main.main(), 1)
                self.assertEqual(self.paths.hold.exists(), held)
                self.assertEqual(stop in [args for args, _ in self.calls], held)
                self.assertEqual(self.state.path.read_bytes(), data)
                self.assertEqual(json.loads(self.paths.result.read_bytes())['message'], invalid + suffix)

    def test_status_never_changes_host_and_fails_without_json_on_contract_failure(self):
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        self.paths.mode.parent.mkdir(parents=True, exist_ok=True)
        self.paths.mode.write_text('verify\n')
        app = main.Updater(self.paths, self.runner, user_prefix=[])
        valid = self.state.path.read_bytes()
        for name, data, code in (('valid', valid, 0),
                                 ('null receipt', canonical(dict(json.loads(valid), contracts=None)), 1)):
            output, errors = io.StringIO(), io.StringIO()
            with self.subTest(state=name), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main, 'Updater', return_value=app), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main, 'trusted'), \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'status']), \
                 redirect_stdout(output), redirect_stderr(errors):
                self.state.path.write_bytes(data)
                self.calls.clear()
                self.assertEqual(main.main(), code)
                self.assertEqual(self.state.path.read_bytes(), data)
                self.assertFalse(self.paths.hold.exists())
                self.assertEqual(self.calls, [])
                self.assertFalse(self.paths.result.exists())
                if code:
                    self.assertEqual(output.getvalue(), '')
                    self.assertEqual(errors.getvalue(),
                                     'deploy: contract receipt invalid; the next locked deploy run holds ingress\n')
                else:
                    self.assertEqual(json.loads(output.getvalue())['active'], self.old.hash)

    def test_bootstrap_passes_contract_input_path(self):
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        app = mock.Mock(**{'bootstrap.return_value': 0})
        for extra, expected in (([], None), (['--contracts', '/root/contracts.json'], '/root/contracts.json')):
            with self.subTest(contracts=expected), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main, 'Updater', return_value=app), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main, 'trusted'), \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'bootstrap', 'a' * 64, *extra]):
                self.assertEqual(main.main(), 0)
                app.bootstrap.assert_called_with('a' * 64, release_floor=None, contracts=expected)


if __name__ == '__main__':
    unittest.main()
