import fcntl
import importlib.util
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


HOST = Path(__file__).parent


class AdminInstallTest(unittest.TestCase):
    def lock_script(self, lock):
        text = (HOST / 'install.sh').read_text()
        self.assertIn('acquire_deploy_lock() {', text)
        function = text.split('acquire_deploy_lock() {', 1)[1].split('\n}\n', 1)[0]
        function = function.replace('/run/trachuan-deploy.lock', str(lock))
        return 'set -euo pipefail\nacquire_deploy_lock() {' + function + '\n}\nacquire_deploy_lock\nprintf "acquired\\n"\n'

    def test_standalone_and_inherited_deploy_lock(self):
        with tempfile.TemporaryDirectory() as directory:
            lock = Path(directory) / 'deploy.lock'
            lock.touch(mode=0o600)
            script = self.lock_script(lock)
            clean = dict(os.environ)
            clean.pop('TRACHUAN_DEPLOY_LOCK_FD', None)
            self.assertEqual(subprocess.run(['bash', '-c', script], env=clean, capture_output=True, text=True).stdout, 'acquired\n')
            with lock.open('r+') as descriptor:
                fcntl.flock(descriptor, fcntl.LOCK_EX)
                env = dict(clean, TRACHUAN_DEPLOY_LOCK_FD=str(descriptor.fileno()))
                result = subprocess.run(['bash', '-c', script], env=env, pass_fds=(descriptor.fileno(),), capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout, 'acquired\n')
                other = Path(directory) / 'other'
                other.touch(mode=0o600)
                with other.open('r+') as wrong:
                    env['TRACHUAN_DEPLOY_LOCK_FD'] = str(wrong.fileno())
                    result = subprocess.run(['bash', '-c', script], env=env, pass_fds=(wrong.fileno(),), capture_output=True)
                    self.assertNotEqual(result.returncode, 0)

    def test_old_caller_does_not_wait_for_deploy_lock(self):
        with tempfile.TemporaryDirectory() as directory:
            lock = Path(directory) / 'deploy.lock'
            lock.touch(mode=0o600)
            env = dict(os.environ)
            env.pop('TRACHUAN_DEPLOY_LOCK_FD', None)
            with lock.open('r+') as descriptor:
                fcntl.flock(descriptor, fcntl.LOCK_EX)
                result = subprocess.run(['bash', '-c', self.lock_script(lock)], env=env,
                                        capture_output=True, text=True, timeout=2)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout, 'acquired\n')

    def test_rollback_prunes_both_connector_copies_before_rendering(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            bundle = root / 'bundle/quadlet'
            bundle.mkdir(parents=True)
            host = root / 'host/quadlet'
            unit = root / 'user/systemd'
            host.mkdir(parents=True)
            unit.mkdir(parents=True)
            for path in (host, unit):
                (path / 'trachuan-cloudflared.container').write_text('stale')
            script = (HOST / 'install.sh').read_text()
            self.assertIn('prune_connector() {', script)
            function = script.split('prune_connector() {', 1)[1].split('\n}\n', 1)[0]
            function = function.replace('/srv/trachuan/host/quadlet', str(host))
            function = function.replace('/home/trachuan/.config/containers/systemd', str(unit))
            log = root / 'calls'
            prelude = ('set -euo pipefail\n'
                       f'bundle={str(bundle.parent)}\n'
                       f'as_user() {{ printf "%s\\n" "$*" >>{str(log)}; '
                       'if [[ "$*" == *show* ]]; then printf "loaded\\n"; fi; }\n'
                       'fail() { exit 1; }\n')
            subprocess.run(['bash', '-c', prelude + 'prune_connector() {' + function + '\n}\nprune_connector\n'], check=True)
            self.assertFalse((host / 'trachuan-cloudflared.container').exists())
            self.assertFalse((unit / 'trachuan-cloudflared.container').exists())
            self.assertIn('stop trachuan-cloudflared.service', log.read_text())
            self.assertIn('daemon-reload', log.read_text())

    def test_mount_probe_covers_socket_volume_and_container_identity(self):
        spec = importlib.util.spec_from_file_location('mount_checks', HOST / 'check-mounts.py')
        checks = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(checks)
        with tempfile.TemporaryDirectory() as directory:
            units = Path(directory)
            (units / 'trachuan-server.container').write_text(
                '[Container]\nUser=65532:65532\nVolume=/run/trachuan-admin:/run/trachuan-admin:z\n')
            mounts = checks.quadlet_mounts(units)
            checks.required(mounts, 'trachuan-server.container', {'/run/trachuan-admin'})
            script = checks.probe_script(mounts)
            self.assertIn('--user 65532:65532', script)
            self.assertIn('--volume /run/trachuan-admin:/run/trachuan-admin:z', script)

    def run_admin_runtime(self, existing):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state = root / 'state'
            state.mkdir()
            (state / 'admin-hold').write_bytes(b'held\n')
            script = (HOST / 'install.sh').read_text()
            self.assertIn('install_admin_runtime() {', script)
            function = script.split('install_admin_runtime() {', 1)[1].split('\n}\n', 1)[0]
            function = function.replace('/srv/trachuan/state', str(state))
            function = function.replace('/etc/tmpfiles.d/trachuan-admin.conf', str(root / 'trachuan-admin.conf'))
            function = function.replace('/usr/local/libexec/trachuan/ingress-hold.py', str(root / 'ingress-hold.py'))
            (root / 'ingress-hold.py').write_text(
                'import importlib.util, os\nfrom pathlib import Path\n'
                f'spec = importlib.util.spec_from_file_location("holds", {str(HOST / "ingress-hold.py")!r})\n'
                'module = importlib.util.module_from_spec(spec)\nspec.loader.exec_module(module)\n'
                f'module.Holds(Path({str(state)!r}), Path({str(root / "lock")!r}), os.getuid()).reconcile()\n')
            commands = root / 'commands'
            commands.mkdir()
            log = root / 'calls'
            for name in ('systemd-tmpfiles', 'semanage', 'restorecon'):
                command = commands / name
                body = '#!/bin/sh\nprintf "%s\\n" "$0 $*" >>"$CALL_LOG"\n'
                if name == 'semanage' and existing:
                    body += 'case "$*" in "fcontext -l -C") printf "%s\\n" "/var/run/trachuan-admin(/.*)?  all files  system_u:object_r:container_file_t:s0";; esac\n'
                command.write_text(body)
                command.chmod(0o755)
            command = ('set -euo pipefail\n'
                       'bundle=' + str(HOST) + '\n'
                       'as_user() { if [[ "$*" == *uid_map* ]]; then printf "0 1000 1\\n1 200000 65536\\n"; '
                       'else printf "0 1000 1\\n1 300000 65536\\n"; fi; }\n'
                       'install_admin_runtime() {' + function + '\n}\ninstall_admin_runtime\n')
            result = subprocess.run(['bash', '-c', command], env=dict(os.environ, PATH=str(commands) + os.pathsep + os.environ['PATH'], CALL_LOG=str(log)), capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            content = (root / 'trachuan-admin.conf').read_text()
            self.assertIn('0770 265531 365531', content)
            self.assertIn('trachuan-watch', content)
            self.assertEqual((state / 'holds/operator-hold').read_bytes(), b'held\n')
            return log.read_text().splitlines()

    def semanage_calls(self, calls):
        return [line for line in calls if '/semanage ' in line and ' -l' not in line]

    def test_installs_mapped_tmpfiles_and_mirrors_operator_hold(self):
        calls = self.run_admin_runtime(False)
        self.assertTrue(any('systemd-tmpfiles' in line for line in calls))
        self.assertTrue(any('restorecon -RF /run/trachuan-admin' in line for line in calls))

    def test_admin_fcontext_uses_var_run_spec_to_register(self):
        calls = self.run_admin_runtime(False)
        added = self.semanage_calls(calls)
        self.assertEqual(len(added), 1)
        self.assertTrue(added[0].endswith("semanage fcontext -a -t container_file_t -r s0 /var/run/trachuan-admin(/.*)?"), added)
        for line in calls:
            if '/semanage ' in line:
                self.assertNotIn(' /run/', line)

    def test_admin_fcontext_modifies_existing_var_run_rule(self):
        calls = self.run_admin_runtime(True)
        changed = self.semanage_calls(calls)
        self.assertEqual(len(changed), 1)
        self.assertTrue(changed[0].endswith("semanage fcontext -m -t container_file_t -r s0 /var/run/trachuan-admin(/.*)?"), changed)


if __name__ == '__main__':
    unittest.main()
