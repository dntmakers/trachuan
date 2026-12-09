import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from updater.deploy_host import Host
from updater.deploy_store import Paths
from updater.deploy_user import UserCommand, check_cancel


class ProvisionTransportTest(unittest.TestCase):
    def test_cancellation_accepts_only_exact_stage_cleanup(self):
        prefix = ('exec', 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh', 'rm', '-f', '--')
        path = '/var/run/postgresql/.admin-portal-hba.' + 'a' * 32
        check_cancel(UserCommand('podman', (*prefix, path)), 10)
        for bad in (path + 'x', path[:-1], path.upper(), '/tmp/' + 'a' * 32):
            with self.assertRaises(ValueError):
                check_cancel(UserCommand('podman', (*prefix, bad)), 10)
        with self.assertRaises(ValueError):
            check_cancel(UserCommand('podman', (*prefix, path)), 11)
        with self.assertRaises(ValueError):
            check_cancel(UserCommand('podman', (*prefix, path)), 10, input=b'x')

    def test_hba_and_password_use_separate_streams(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.libexec.mkdir(parents=True)
            paths.trusted_owner = os.getuid()
            paths.trusted_group = paths.root.stat().st_gid
            for name, data in (('provision-admin-portal.sh', b'script'),
                               ('provision-admin-portal.sql', b'select 1;'),
                               ('admin-portal-pg_hba.conf', b'hba\n')):
                (paths.libexec / name).write_bytes(data)
            host = Host(paths)
            calls = []

            def user(*args, **kwargs):
                calls.append((args, kwargs))
                if len(calls) == 1:
                    return b'/var/run/postgresql/.admin-portal-hba.0123456789abcdef0123456789abcdef\n'
                if len(calls) == 2:
                    return b'provision-admin-portal: ok\n'
                return b''

            with patch.object(host, 'user', side_effect=user), patch.object(host, 'secret_value', return_value=b'fake'), \
                    patch('updater.deploy_host_admin.secrets.token_hex', return_value='0123456789abcdef0123456789abcdef'):
                host.provision_admin_portal(True)
            self.assertEqual(calls[0][1]['input'], b'hba\n')
            self.assertEqual(calls[1][1]['input'], b'ZmFrZQ==\nselect 1;')
            self.assertIn('/var/run/postgresql/.admin-portal-hba.0123456789abcdef0123456789abcdef', calls[1][0])
            self.assertEqual(len(calls), 3)

    def test_stage_is_removed_after_stage_failure(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.libexec.mkdir(parents=True)
            paths.trusted_owner = os.getuid()
            paths.trusted_group = paths.root.stat().st_gid
            for name in ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf'):
                (paths.libexec / name).write_bytes(b'data')
            host = Host(paths)
            with patch.object(host, 'user', side_effect=[RuntimeError('failed'), b'']) as user:
                with self.assertRaises(RuntimeError):
                    host.provision_admin_portal(True)
                self.assertEqual(user.call_count, 2)
                self.assertTrue(user.call_args.kwargs['cancel'])

    def test_stage_is_removed_after_wrapper_error(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.libexec.mkdir(parents=True)
            paths.trusted_owner = os.getuid()
            paths.trusted_group = paths.root.stat().st_gid
            for name in ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf'):
                (paths.libexec / name).write_bytes(b'data')
            host = Host(paths)
            with patch.object(host, 'user', side_effect=[b'', RuntimeError('failed'), b'']) as user, \
                    patch.object(host, 'secret_value', return_value=b'fake'):
                with self.assertRaises(RuntimeError):
                    host.provision_admin_portal(True)
                self.assertEqual(user.call_count, 3)
                self.assertEqual(user.call_args.args[-4:-2], ('rm', '-f'))
