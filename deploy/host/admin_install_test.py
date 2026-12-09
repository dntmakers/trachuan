import fcntl
import importlib.util
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest

from updater.ingress_install_fixture import LOCK_SCAN


HOST = Path(__file__).resolve().parent
ADMIN_STUB = LOCK_SCAN + '''import sys

name = os.path.basename(sys.argv[0])
line = ('deploy ' if name == 'trachuan-deploy' else sys.argv[0] + ' ') + ' '.join(sys.argv[1:])
with open(os.environ['CALL_LOG'], 'a') as log:
    log.write(line + '\\n')
if lock_descriptors(os.environ['LOCK']):
    with open(os.environ['SEEN_LOG'], 'a') as seen:
        seen.write(line + '\\n')
if name == 'semanage' and os.environ['EXISTING'] and sys.argv[1:] == ['fcontext', '-l', '-C']:
    print('/var/run/trachuan-admin(/.*)?  all files  system_u:object_r:container_file_t:s0')
'''
CLOSE = '{deploy_lock_fd}<&-'
MIDDLE_STUB = LOCK_SCAN + '''import sys

name, args = os.path.basename(sys.argv[0]), sys.argv[1:]
line = ' '.join([name, *args])
with open(os.environ['CALL_LOG'], 'a') as log:
    log.write(line + '\\n')
if lock_descriptors(os.environ['LOCK']):
    with open(os.environ['SEEN_LOG'], 'a') as seen:
        seen.write(line + '\\n')
if name in ('awk', 'sort', 'head', 'cut'):
    real = os.environ['REAL_' + name.upper()]
    os.execv(real, [real, *args])
if name == 'id' and args != ['-u', 'trachuan']:
    sys.exit(1)
output = {'uname': 'aarch64', 'stat': 'cgroup2fs', 'podman': 'podman version 4.9.4', 'getenforce': 'Enforcing',
          'getent': 'trachuan:x:1000:1000::/home/trachuan:/bin/bash', 'id': '1000',
          'python3': 'v2' if 'info' in args else ''}.get(name)
if output:
    print(output)
'''
MIDDLE_COMMANDS = ('mountpoint', 'uname', 'stat', 'bash', 'podman', 'awk', 'sort', 'head', 'cut', 'getenforce', 'id',
                   'useradd', 'getent', 'usermod', 'install', 'systemctl', 'loginctl', 'sysctl', 'firewall-cmd',
                   'setfacl', 'python3', 'chown', 'chmod', 'curl')


class AdminInstallTest(unittest.TestCase):
    def steps_function(self, name):
        text = (HOST / 'install-steps.sh').read_text()
        self.assertIn(name + '() {', text)
        return name + '() {' + text.split(name + '() {', 1)[1].split('\n}\n', 1)[0] + '\n}\n'

    def lock_script(self, lock, after=''):
        function = self.steps_function('acquire_deploy_lock').replace('/run/trachuan-deploy.lock', str(lock))
        return ('set -euo pipefail\nfail() { echo "install: $*" >&2; exit 1; }\n' + function +
                'acquire_deploy_lock || fail "cannot acquire deploy lock"\nprintf "acquired\\n"\n' + after)

    def standalone(self, script, **options):
        env = dict(os.environ)
        env.pop('TRACHUAN_DEPLOY_LOCK_FD', None)
        return subprocess.run(['bash', '-c', script], env=env, capture_output=True, text=True, timeout=10, **options)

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

    def test_an_inherited_deploy_lock_on_a_standard_stream_is_refused(self):
        with tempfile.TemporaryDirectory() as directory:
            lock = Path(directory) / 'deploy.lock'
            lock.touch(mode=0o600)
            script = self.lock_script(lock)
            for fd in (0, 1, 2):
                with self.subTest(fd=fd), lock.open('r+') as descriptor:
                    fcntl.flock(descriptor, fcntl.LOCK_EX)
                    env = dict(os.environ, TRACHUAN_DEPLOY_LOCK_FD=str(fd))
                    streams = dict.fromkeys(('stdin', 'stdout', 'stderr'), subprocess.DEVNULL)
                    streams[('stdin', 'stdout', 'stderr')[fd]] = descriptor
                    result = subprocess.run(['bash', '-c', script], env=env, timeout=10, **streams)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertNotIn(b'acquired', lock.read_bytes())

    def test_standalone_caller_refuses_a_held_deploy_lock(self):
        with tempfile.TemporaryDirectory() as directory:
            lock = Path(directory) / 'deploy.lock'
            lock.touch(mode=0o600)
            with lock.open('r+') as descriptor:
                fcntl.flock(descriptor, fcntl.LOCK_EX)
                result = self.standalone(self.lock_script(lock))
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, '')
            self.assertEqual(result.stderr, 'install: deploy lock busy\n')

    def test_standalone_caller_creates_a_private_lock_and_children_inherit_it(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'run').mkdir(mode=0o755)
            lock = root / 'run/trachuan-deploy.lock'
            child = ('import fcntl, os, sys\n'
                     'sys.path.insert(0, sys.argv[1])\n'
                     'from updater.deploy_ingress_deploy_lock import held\n'
                     'with open(sys.argv[2] + "/run/trachuan-deploy.lock") as other:\n'
                     '    try:\n'
                     '        fcntl.flock(other, fcntl.LOCK_EX | fcntl.LOCK_NB)\n'
                     '        print("free")\n'
                     '    except BlockingIOError:\n'
                     '        print("held")\n'
                     'root = os.open(sys.argv[2], os.O_RDONLY | os.O_DIRECTORY)\n'
                     'with held(root, os.getuid(), environ=os.environ):\n'
                     '    print("child")\n')
            after = 'python3 -I -c \'' + child + '\' ' + str(HOST) + ' ' + str(root) + '\n'
            result = self.standalone(self.lock_script(lock, after))
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout, 'acquired\nheld\nchild\n')
            info = lock.lstat()
            self.assertTrue(stat.S_ISREG(info.st_mode))
            self.assertEqual(stat.S_IMODE(info.st_mode), 0o600)

    def test_standalone_caller_refuses_an_unsafe_lock_path(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'target'
            target.touch(mode=0o600)
            link = Path(directory) / 'link.lock'
            link.symlink_to(target)
            wide = Path(directory) / 'wide.lock'
            wide.touch(mode=0o644)
            wide.chmod(0o644)
            for lock in (link, wide):
                with self.subTest(lock=lock.name):
                    result = self.standalone(self.lock_script(lock))
                    self.assertNotEqual(result.returncode, 0)
                    self.assertEqual(result.stdout, '')
                    self.assertEqual(result.stderr, 'install: cannot acquire deploy lock\n')
            self.assertEqual(stat.S_IMODE(wide.stat().st_mode), 0o644)

    def test_user_commands_never_receive_the_deploy_lock(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            lock = root / 'deploy.lock'
            stub = root / 'bin'
            stub.mkdir()
            (stub / 'python3').write_text('#!' + sys.executable + ' -I\n' + LOCK_SCAN +
                                          "print('leaked' if lock_descriptors(os.environ['LOCK']) else 'closed')\n")
            (stub / 'python3').chmod(0o755)
            call = 'PATH=' + str(stub) + ':$PATH as_user true\n'
            after = (self.steps_function('as_user') + 'bundle=' + str(HOST) + '\nexport LOCK=' + str(lock) + '\n' + call +
                     'exec {spare}<&"$deploy_lock_fd"\n' + call)
            result = self.standalone(self.lock_script(lock, after))
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout, 'acquired\nclosed\nleaked\n')

    def run_middle_block(self, closed):
        script = (HOST / 'install.sh').read_text()
        opening = 'python3 -I "$bundle/updater/publish.py" support-check\n{\n'
        closing = '\n} ' + CLOSE + '\nbash "$bundle/updater/install-updater.sh"'
        self.assertEqual((script.count(opening), script.count(closing)), (1, 1))
        block = script.split(opening, 1)[1].split(closing, 1)[0]
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            block = re.sub(r'(?<![\w$.}])/(srv|etc|usr/local|var|sys)/', str(root) + r'/\1/', block)
            files = {'etc/os-release': 'ID=ol\nVERSION_ID=9.8\n', 'etc/subuid': 'trachuan:100000:65536\n', 'etc/subgid': '',
                     'sys/fs/cgroup/user.slice/user-1000.slice/user@1000.service/cgroup.controllers': 'cpu cpuset io memory pids\n',
                     'var/log/trachuan/backup.log': ''}
            for name, content in files.items():
                (root / name).parent.mkdir(parents=True, exist_ok=True)
                (root / name).write_text(content)
            for name in ('etc/systemd/system/user@.service.d', 'etc/sysctl.d'):
                (root / name).mkdir(parents=True)
            commands = root / 'commands'
            commands.mkdir()
            for name in MIDDLE_COMMANDS:
                (commands / name).write_text('#!' + sys.executable + ' -I\n' + MIDDLE_STUB)
                (commands / name).chmod(0o755)
            log, seen, lock = root / 'calls', root / 'seen', root / 'deploy.lock'
            for path in (log, seen):
                path.write_text('')
            lock.touch(mode=0o600)
            command = ('set -euo pipefail\nfail() { echo "install: $*" >&2; exit 1; }\nrefuse() { fail "$@"; }\n'
                       'source ' + str(HOST / 'install-steps.sh') + '\nbundle=' + str(HOST) + '\n'
                       'exec {deploy_lock_fd}<"$LOCK"\nexport TRACHUAN_DEPLOY_LOCK_FD=$deploy_lock_fd\n'
                       '{\n' + block + '\n}' + (' ' + CLOSE if closed else '') + '\n')
            environ = dict(PATH=str(commands), LC_ALL='C', CALL_LOG=str(log), SEEN_LOG=str(seen), LOCK=str(lock),
                           **{'REAL_' + name.upper(): shutil.which(name) for name in ('awk', 'sort', 'head', 'cut')})
            result = subprocess.run([shutil.which('bash'), '-c', command], env=environ, capture_output=True, text=True,
                                    timeout=120)
            self.assertEqual(result.returncode, 0, result.stderr)
            calls = log.read_text().splitlines()
            self.assertEqual(calls[-1], 'bash %s/updater/install-tools.sh %s/usr/local/libexec/trachuan/bin' % (HOST, root))
            self.assertLessEqual(set(MIDDLE_COMMANDS) - {'curl'}, {line.split()[0] for line in calls})
            return calls, seen.read_text().splitlines()

    def test_no_command_in_the_middle_block_receives_the_deploy_lock(self):
        calls, seen = self.run_middle_block(closed=True)
        self.assertEqual(seen, [])
        self.assertIn('usermod --add-subgids 100000-165535 trachuan', calls)
        calls, seen = self.run_middle_block(closed=False)
        self.assertEqual(sorted(seen), sorted(line for line in calls if 'from updater.deploy_user import' not in line))
        self.assertGreater(len(seen), 50)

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
            function = script.split('prune_connector() {', 1)[1].split('\n }\n', 1)[0]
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
            script = (HOST / 'install.sh').read_text()
            self.assertIn('install_admin_runtime() {', script)
            self.assertNotIn('ingress-hold.py', script)
            function = script.split('install_admin_runtime() {', 1)[1].split('\n}\n', 1)[0]
            function = function.replace('/srv/trachuan/state', str(state))
            function = function.replace('/etc/tmpfiles.d/trachuan-admin.conf', str(root / 'trachuan-admin.conf'))
            function = function.replace('/usr/local/libexec/trachuan/trachuan-deploy', str(root / 'trachuan-deploy'))
            commands = root / 'commands'
            commands.mkdir()
            log, seen, lock = root / 'calls', root / 'seen', root / 'deploy.lock'
            lock.touch(mode=0o600)
            for command in (root / 'trachuan-deploy', *(commands / name for name in ('systemd-tmpfiles', 'semanage', 'restorecon'))):
                command.write_text('#!' + sys.executable + ' -I\n' + ADMIN_STUB)
                command.chmod(0o755)
            command = ('set -euo pipefail\n'
                       'bundle=' + str(HOST) + '\n'
                       'exec {deploy_lock_fd}<"$LOCK"\nexport TRACHUAN_DEPLOY_LOCK_FD=$deploy_lock_fd\n'
                       'as_user() { if [[ "$*" == *uid_map* ]]; then printf "0 1000 1\\n1 200000 65536\\n"; '
                       'else printf "0 1000 1\\n1 300000 65536\\n"; fi; }\n'
                       'install_admin_runtime() {' + function + '\n}\ninstall_admin_runtime\n')
            all_calls = []
            for attempt in range(2):
                with self.subTest(attempt=attempt):
                    log.write_text('')
                    seen.write_text('')
                    environ = dict(os.environ, PATH=str(commands) + os.pathsep + os.environ['PATH'], CALL_LOG=str(log),
                                   SEEN_LOG=str(seen), LOCK=str(lock), EXISTING='1' if existing else '')
                    result = subprocess.run(['bash', '-c', command], env=environ, capture_output=True, text=True)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(seen.read_text().splitlines(), ['deploy hold reconcile'])
                    content = (root / 'trachuan-admin.conf').read_text()
                    self.assertIn('0770 265531 365531', content)
                    self.assertIn('trachuan-watch', content)
                    calls = log.read_text().splitlines()
                    self.assertIn('deploy hold reconcile', calls)
                    self.assertTrue((state / 'holds').is_dir())
                    self.assertLess(calls.index('deploy hold reconcile'),
                                    [index for index, line in enumerate(calls) if 'systemd-tmpfiles' in line][0])
                    all_calls.append(calls)
            return all_calls[0]

    def semanage_calls(self, calls):
        return [line for line in calls if '/semanage ' in line and ' -l' not in line]

    def test_installs_mapped_tmpfiles_and_reconciles_through_the_updater(self):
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

    def test_installs_election_units_before_the_updater_and_reconcile_takes_no_start_facts(self):
        script = (HOST / 'install.sh').read_text()
        self.assertNotIn('projection_at_start', script)
        dropin = script.index('"$election_dropin/trachuan-ingress-election.conf"')
        unit = script.index('/etc/systemd/system/trachuan-ingress-election.service\n')
        updater = script.index('bash "$bundle/updater/install-updater.sh"')
        self.assertLess(unit, dropin)
        self.assertLess(dropin, script.index('systemctl daemon-reload', dropin))
        self.assertLess(script.index('systemctl daemon-reload', dropin), updater)
        self.assertLess(updater, script.index('trachuan-deploy hold reconcile\n'))
        self.assertIn('election_dropin=/etc/systemd/system/user@$uid.service.d', script)
        self.assertIn('install -d -o root -g root -m 0755 "$election_dropin"', script)
        self.assertIn('trachuan-watch.*|trachuan-ingress-election.*) continue', (HOST / 'install-steps.sh').read_text())


if __name__ == '__main__':
    unittest.main()
