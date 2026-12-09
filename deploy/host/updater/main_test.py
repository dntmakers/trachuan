from contextlib import redirect_stderr, redirect_stdout
import io
import json
import os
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
        for name, data, held, host, message in (
                ('valid', valid, False, dict(return_value=self.host), invalid),
                ('corrupt', b'{invalid', False, dict(return_value=self.host), invalid),
                ('null receipt', broken, True, dict(return_value=self.host), invalid + '; caddy stopped'),
                ('host unavailable', broken, False, dict(side_effect=OSError('host')),
                 'ingress close failed: ingress hold failed; ' + invalid)):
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
                self.assertEqual(json.loads(self.paths.result.read_bytes())['message'], message)

    def test_status_never_changes_host_and_fails_without_json_on_contract_failure(self):
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        self.paths.mode.parent.mkdir(parents=True, exist_ok=True)
        self.paths.mode.write_text('verify\n')
        app = main.Updater(self.paths, self.runner)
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

    def test_an_unsafe_deploy_lock_fails_main_without_a_result(self):
        for path in (self.paths.lock, self.paths.backup_lock, self.paths.policy):
            path.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.lock.touch()
        self.paths.lock.chmod(0o644)
        self.paths.policy.write_bytes(canonical(self.rules))
        for argv in (['run'], ['bootstrap', 'a' * 64]):
            errors = io.StringIO()
            with self.subTest(argv=argv), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main, 'trusted'), \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', *argv]), \
                 redirect_stderr(errors):
                self.assertEqual(main.main(), 1)
            self.assertEqual(errors.getvalue(), 'deploy: unsafe deploy lock\n')
            self.assertFalse(self.paths.result.exists())

    def test_trusted_needs_a_regular_file_with_the_owner_and_mode(self):
        path = self.paths.policy
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(canonical(self.rules))
        path.chmod(0o644)
        owner = self.paths.trusted_owner
        self.assertIsNone(main.trusted(path, 0o644, owner))
        link, directory = path.with_name('link.json'), path.with_name('directory.json')
        cases = (('owner', lambda: None, path, owner + 1), ('mode', lambda: path.chmod(0o664), path, owner),
                 ('symlink', lambda: link.symlink_to(path), link, owner),
                 ('directory', lambda: directory.mkdir(), directory, owner))
        for label, prepare, target, expected in cases:
            with self.subTest(label):
                path.chmod(0o644)
                prepare()
                with self.assertRaisesRegex(ValueError, 'unsafe updater configuration permissions'):
                    main.trusted(target, 0o644, expected)
        with self.assertRaises(FileNotFoundError):
            main.trusted(path.with_name('absent.json'), 0o644, owner)

    def test_an_untrusted_policy_file_fails_main_without_a_mocked_check(self):
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(canonical(self.rules))
        app = mock.Mock(**{'run.return_value': 0})
        for label, owner, mode, code in (('trusted', 0, 0o644, 0), ('owner', 1, 0o644, 1), ('mode', 0, 0o664, 1)):
            errors = io.StringIO()
            with self.subTest(label), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main, 'Updater', return_value=app), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'run']), \
                 redirect_stderr(errors):
                self.paths.trusted_owner = os.getuid() + owner
                self.paths.policy.chmod(mode)
                app.run.reset_mock()
                self.assertEqual(main.main(), code)
                self.assertEqual(app.run.call_count, 1 - code)
                self.assertEqual(errors.getvalue(), '' if code == 0 else
                                 'deploy: configuration or state invalid; bootstrap may be required\n')

    def test_main_checks_the_policy_file_and_the_updater_checks_the_mode_file(self):
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        app = mock.Mock(**{'run.return_value': 0, 'bootstrap.return_value': 0, 'status.return_value': {}})
        for extra in (['run'], ['status'], ['bootstrap', 'a' * 64]):
            with self.subTest(command=extra[0]), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main, 'Updater', return_value=app), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main, 'trusted') as trusted, \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', *extra]), \
                 redirect_stdout(io.StringIO()):
                self.assertEqual(main.main(), 0)
                trusted.assert_called_once_with(self.paths.policy, 0o644, self.paths.trusted_owner)
        self.paths.policy.write_bytes(canonical(self.rules))
        self.paths.mode.parent.mkdir(parents=True, exist_ok=True)
        self.paths.mode.write_text('verify\n')
        self.paths.mode.chmod(0o644)
        app = main.Updater(self.paths, self.runner)
        self.assertEqual(app.mode(), 'verify')
        for label, change in (('group writable', lambda: self.paths.mode.chmod(0o664)),
                              ('other owner', lambda: setattr(self.paths, 'trusted_owner', self.paths.trusted_owner + 1))):
            output, errors = io.StringIO(), io.StringIO()
            with self.subTest(label), \
                 mock.patch.object(main, 'Paths', return_value=self.paths), \
                 mock.patch.object(main, 'Updater', return_value=app), \
                 mock.patch.object(main.os, 'geteuid', return_value=0), \
                 mock.patch.object(main.os, 'umask'), \
                 mock.patch.object(main, 'trusted'), \
                 mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'status']), \
                 redirect_stdout(output), redirect_stderr(errors):
                change()
                with self.assertRaisesRegex(ValueError, 'configuration or state invalid; bootstrap may be required'):
                    app.mode()
                self.assertEqual(main.main(), 1)
                self.assertEqual(output.getvalue(), '')
                self.assertEqual(errors.getvalue(), 'deploy: configuration or state invalid; bootstrap may be required\n')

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
