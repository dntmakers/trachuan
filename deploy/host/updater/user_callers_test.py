import json
import os
from pathlib import Path
import shlex
import sys
import subprocess
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

from updater.deploy_host import Host
from updater.deploy_user import Unavailable, UserCommand
from updater.deploy_verify import pull_image
from updater.deploy_io import canonical, command, CommandError
from updater.deploy_corpus_lock import AdvisoryLock
from updater.user_command_test import installed, PREFIX


class UserCallersTest(unittest.TestCase):
    def test_host_passes_typed_command_to_runner(self):
        calls = []
        host = Host(None, lambda args, **kwargs: calls.append(args))
        host.user('podman', 'secret', 'inspect', 'example')
        self.assertEqual(calls, [UserCommand('podman', ('secret', 'inspect', 'example'))])

    def test_image_inspection_uses_typed_command(self):
        calls = []
        def runner(args, **kwargs):
            calls.append(args)
            return canonical([{'RepoDigests': ['image']}])
        pull_image('image', runner)
        self.assertEqual(calls, [UserCommand('podman', ('image', 'inspect', 'image'))])

    def test_cancel_rejects_raw_and_runuser_lists(self):
        cleanup = ['podman', 'rm', '--force', '--time', '0', 'a' * 64]
        prefix = ['runuser', '-u', 'trachuan', '--', 'env', 'XDG_RUNTIME_DIR=/run/user/2001',
                  'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/2001/bus']
        with mock.patch('updater.deploy_io.subprocess.Popen') as popen:
            for args in (cleanup, prefix + cleanup):
                with self.subTest(args=args), self.assertRaisesRegex(ValueError, 'invalid cancellation command'):
                    command(args, timeout=10, cancel=True)
            popen.assert_not_called()

    def test_installer_user_command_uses_shared_wrapper(self):
        host = Path(__file__).parents[1]
        source = (host / 'install.sh').read_text()
        function = source[source.index('as_user() {'):source.index('\nuser_file_program=')]
        with tempfile.TemporaryDirectory() as directory:
            shim = Path(directory) / 'python3'
            shim.write_text('#!' + sys.executable + '\n'
                            'import json, os, sys\n'
                            'program = sys.argv[3]\n'
                            'sys.argv = ["-c", *sys.argv[4:]]\n'
                            'sys.path.insert(0, sys.argv[1])\n'
                            'import updater.deploy_user as user\n'
                            'user.executable = lambda path: path in ("/usr/bin/setpriv", "/usr/bin/env", "/usr/bin/podman")\n'
                            'user.account = lambda: user.Account(2001, 2002, "/home/trachuan")\n'
                            'os.execv = lambda path, args: print(json.dumps(args))\n'
                            'exec(program)\n')
            shim.chmod(0o755)
            env = dict(os.environ, PATH=directory + os.pathsep + os.environ['PATH'], HTTP_PROXY='synthetic')
            script = 'bundle=' + shlex.quote(str(host)) + '\n' + function + '\nas_user podman info\n'
            result = subprocess.run(['bash', '-c', script], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout), PREFIX + ['/usr/bin/podman', 'info'])

    def test_installer_rejects_missing_setpriv_options(self):
        source = Path(__file__).with_name('install-packages.sh').read_text()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            setpriv = root / 'setpriv'
            rpm = root / 'rpm'
            rpm.write_text('#!/bin/sh\nexit 0\n')
            rpm.chmod(0o755)
            script = root / 'install-packages.sh'
            script.write_text(source.replace('/usr/bin/setpriv', str(setpriv)))
            env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ['PATH'])
            for options, expected in (('--reuid --regid --init-groups --inh-caps --ambient-caps', 0),
                                      ('--reuid --regid --init-groups --inh-caps', 1),
                                      ('--reuid-other --regid --init-groups --inh-caps --ambient-caps', 1)):
                setpriv.write_text('#!/bin/sh\nprintf "%s\\n" "' + options + '"\n')
                setpriv.chmod(0o755)
                result = subprocess.run(['bash', str(script)], env=env, capture_output=True)
                self.assertEqual(result.returncode, expected, result.stderr)

    def test_advisory_lock_reports_unavailable_wrapper_without_launch(self):
        db = SimpleNamespace(arguments=lambda *args: ['podman', 'exec', 'postgres'],
                             session=lambda *args: ())
        with mock.patch('updater.deploy_corpus_lock.wrap', side_effect=Unavailable('setpriv: unavailable')), \
                mock.patch('updater.deploy_corpus_lock.subprocess.Popen') as popen:
            with self.assertRaises(CommandError) as raised:
                AdvisoryLock(db).__enter__()
        self.assertEqual(raised.exception.detail, 'setpriv: unavailable')
        popen.assert_not_called()

    def test_advisory_lock_launch_uses_real_wrapper(self):
        db = SimpleNamespace(arguments=lambda *args: ['podman', 'exec', 'postgres'],
                             session=lambda *args: (), holder=None, backend=None)
        process = mock.Mock()
        with installed(), mock.patch('updater.deploy_corpus_lock.subprocess.Popen', return_value=process) as popen, \
                mock.patch.object(AdvisoryLock, 'ask', return_value=b't|9'):
            with AdvisoryLock(db):
                self.assertEqual(db.backend, 9)
        self.assertEqual(popen.call_args.args[0], PREFIX + ['/usr/bin/podman', 'exec', 'postgres'])
