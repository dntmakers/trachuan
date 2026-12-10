import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest

from updater.deploy_ingress_exec_adapter import CLOSED_INSTALLER
from updater.ingress_install_fixture import LOCK_SCAN

HOST = Path(__file__).resolve().parent
BASH = shutil.which('bash')
FAKE = LOCK_SCAN + '''import json, sys, tempfile
name, args = os.path.basename(sys.argv[0]), sys.argv[1:]


def record(*row):
    with open(os.environ['CALL_LOG'], 'a') as log:
        log.write(json.dumps(list(row)) + '\\n')
    if lock_descriptors(os.environ['LOCK_PATH']):
        with open(os.environ['SEEN_LOG'], 'a') as seen:
            seen.write(json.dumps(list(row)) + '\\n')


if name == 'python3' and args[:2] == ['-I', '-c'] and 'from updater.deploy_user import' in args[2]:
    inner = args[4:]
    record('as_user', *inner)
    if inner[:3] == ['python3', '-I', '-c']:
        os.execv(sys.executable, [sys.executable, '-I', '-c', *inner[3:]])
    sys.exit(int(os.environ.get('RENDER_STATUS', '0')) if inner[:1] == ['bash'] else 97)
record(name, *args)
if name == 'python3':
    os.execv(sys.executable, [sys.executable, *args])
elif name == 'id':
    print(0)
elif name == 'dirname':
    print(os.path.dirname(args[0]) or '.')
elif name == 'realpath':
    print(os.path.realpath(args[0]))
elif name == 'mktemp':
    directory, prefix = os.path.split(args[0][:-6])
    descriptor, path = tempfile.mkstemp(prefix=prefix, dir=directory)
    os.close(descriptor)
    print(path)
elif name == 'install':
    if os.environ.get('FAIL_INSTALL'):
        sys.exit(3)
    if len(args) != 8 or args[0:6:2] != ['-o', '-g', '-m']:
        sys.exit(96)
    with open(args[6], 'rb') as source:
        data = source.read()
    if os.path.lexists(args[7]):
        os.unlink(args[7])
    with open(args[7], 'wb') as target:
        target.write(data)
    os.chmod(args[7], int(args[5], 8))
elif name == 'mv':
    if len(args) != 3 or args[0] != '-fT':
        sys.exit(96)
    os.replace(args[1], args[2])
elif name == 'rm':
    if args[:1] != ['-f']:
        sys.exit(96)
    for path in args[1:]:
        if os.path.lexists(path):
            os.unlink(path)
elif name == 'sync':
    if len(args) != 1 or not os.path.exists(args[0]):
        sys.exit(96)
elif name != 'flock':
    sys.exit(98)
'''
ALLOWED = {'dirname', 'id', 'python3', 'flock', 'realpath', 'mktemp', 'install', 'sync', 'mv', 'rm', 'as_user'}
ROOT_UNITS = re.compile(r'trachuan-(deploy|metrics|watch|ingress-election)\.')
FORBIDDEN = ('libexec', 'systemctl', 'podman', 'useradd', 'usermod', 'loginctl', 'sysctl', 'firewall', 'semanage',
             'restorecon', 'chcon', 'setfacl', 'tmpfiles', 'logrotate', 'install-updater', 'install-packages',
             'install-tools', 'publish.py', 'hold', 'state.json', 'contracts.json', 'secret', 'deploy-policy', 'dnf',
             'enable', 'daemon-reload', 'pgbackrest.conf', '/etc/', 'mountpoint', 'chown', 'chmod')
TRACE = 'set -o functrace\ntrap \'printf "%s\\0" "$BASH_COMMAND" >>"$TRACE_LOG"\' DEBUG\n'
SHELL = {'set', 'source', 'cd', '[[', '((', 'local', 'return', 'exit', 'echo', 'continue', 'for', 'case', 'fail', 'refuse', '"$place"'}
STEPS = {'acquire_deploy_lock', 'check_host_bundle', 'install_host_files', 'replace_host_file', 'install_host_templates',
         'render_host_units'}
HELPERS = {'check_host_directory', 'check_host_file', 'inherit_parent_deploy_lock'}


def defined(text):
    return set(re.findall(r'^([a-z_]+)\(\) \{', text, re.M))


class ClosedInstallerTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.host = self.root / 'srv/trachuan/host'
        self.home = self.root / 'home/trachuan'
        self.lock = self.root / 'run/trachuan-deploy.lock'
        self.log = self.root / 'calls'
        self.trace = self.root / 'trace'
        self.seen = self.root / 'seen'
        (self.root / 'trace.sh').write_text(TRACE)
        self.bundle = self.root / 'bundle'
        shutil.copytree(HOST, self.bundle, ignore=shutil.ignore_patterns('__pycache__', '*_test.py'))
        (self.bundle / 'images.env').write_text(''.join('%s_IMAGE=registry.test/%s@sha256:%s\n' % (name.upper(), name, '1' * 64)
                                                        for name in ('caddy', 'postgres', 'queryembed', 'server', 'web')))
        for name in ('install-closed.sh', 'install-steps.sh'):
            path = self.bundle / name
            text = path.read_text()
            for old, new in (('/srv/trachuan/host', str(self.host)), ('/home/trachuan', str(self.home)),
                             ('/run/trachuan-deploy.lock', str(self.lock))):
                text = text.replace(old, new)
            path.write_text(text)
        for directory in (self.host / 'quadlet', self.host / 'systemd', self.lock.parent):
            directory.mkdir(parents=True)
        for name in ('Caddyfile', 'images.env', 'server.env', 'render-units.sh', 'quadlet/trachuan-caddy.container'):
            (self.host / name).write_text('stale\n')
        self.lock.touch(mode=0o600)
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        fake = self.bin / 'fake'
        fake.write_text('#!' + sys.executable + ' -I\n' + FAKE)
        fake.chmod(0o755)
        for name in ALLOWED - {'as_user'}:
            (self.bin / name).symlink_to(fake)

    def run_installer(self, lock=True, descriptor=None, **extra):
        self.log.write_text('')
        self.trace.write_text('')
        self.seen.write_text('')
        env = dict(PATH=str(self.bin), CALL_LOG=str(self.log), BASH_ENV=str(self.root / 'trace.sh'), TRACE_LOG=str(self.trace),
                   SEEN_LOG=str(self.seen), LOCK_PATH=str(self.lock), **extra)
        with self.lock.open('r+') as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            fd = held.fileno() if descriptor is None else descriptor
            if lock:
                env['TRACHUAN_DEPLOY_LOCK_FD'] = str(fd)
            result = subprocess.run([BASH, str(self.bundle / 'install-closed.sh'), str(self.bundle)], env=env,
                                    pass_fds=(fd,), capture_output=True, text=True)
        commands = {command.split(None, 1)[0] for command in self.trace.read_text().split('\0') if command}
        self.assertLessEqual({word for word in commands if not re.match(r'[A-Za-z_][A-Za-z0-9_]*=', word)}, SHELL | STEPS | HELPERS | ALLOWED)
        return result, [json.loads(line) for line in self.log.read_text().splitlines()]

    def writes(self, rows):
        staged, targets = {}, {}
        for index, row in enumerate(rows):
            if row[0] == 'install':
                staged[row[8]] = (row[2], row[6], row[7])
                self.assertEqual(rows[index + 1], ['sync', row[8]])
                self.assertEqual(rows[index + 2][:3], ['mv', '-fT', row[8]])
                self.assertEqual(rows[index + 3], ['sync', str(Path(rows[index + 2][3]).parent)])
            elif row[0] == 'mv':
                targets[row[3]] = staged.pop(row[2])
        self.assertEqual(staged, {})
        return targets

    def test_writes_only_signed_host_files_and_renders_units(self):
        (self.host / 'quadlet/trachuan-cloudflared.container').write_text('stale connector\n')
        result, rows = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stderr, '')
        self.assertLessEqual({row[0] for row in rows}, ALLOWED)
        targets = self.writes(rows)
        self.assertTrue(targets)
        for target, (owner, mode, source) in targets.items():
            path = Path(target)
            name = path.name
            with self.subTest(target=name):
                self.assertEqual(path.parent, self.host)
                self.assertEqual(Path(source), self.bundle / name)
                self.assertEqual(path.read_bytes(), (self.bundle / name).read_bytes())
                if name in ('images.env', 'server.env', 'web.env'):
                    self.assertEqual((owner, mode), ('root', '0644'))
                elif name.endswith('.sh'):
                    self.assertEqual((owner, mode), ('trachuan', '0755'))
                else:
                    self.assertEqual((owner, mode), ('trachuan', '0644'))
                    self.assertRegex(name, r'\A(backup[a-z_]*\.py|Caddyfile|client-address-check\.caddy)\Z')
                self.assertEqual(path.stat().st_mode & 0o777, int(mode, 8))
        names = {Path(target).name for target in targets}
        self.assertLessEqual({'render-units.sh', 'wait-healthy.sh', 'Caddyfile', 'client-address-check.caddy', 'backup.py',
                              'images.env', 'server.env', 'web.env'}, names)
        self.assertFalse(names & {'install.sh', 'install-closed.sh', 'install-steps.sh', 'ingress-hold.py',
                                  'deploy-policy.json', 'pgbackrest.conf', 'logrotate-trachuan'})
        user = [row[1:] for row in rows if row[0] == 'as_user']
        self.assertEqual(user[-1], ['bash', str(self.host / 'render-units.sh'), str(self.host / 'images.env'),
                                    str(self.home / '.config/containers/systemd'), str(self.home / '.config/systemd/user')])
        for row in user[:-1]:
            self.assertEqual(row[:3], ['python3', '-I', '-c'])
            self.assertEqual(row[5], '0644')
        for kind in ('systemd', 'quadlet'):
            shipped = {path.name for path in (self.bundle / kind).iterdir() if not ROOT_UNITS.match(path.name)}
            self.assertEqual({path.name for path in (self.host / kind).iterdir()}, shipped)
            for name in shipped:
                self.assertEqual((self.host / kind / name).read_bytes(), (self.bundle / kind / name).read_bytes())
                self.assertEqual((self.host / kind / name).stat().st_mode & 0o777, 0o644)
        self.assertEqual(sorted(path.name for path in self.host.iterdir() if path.name.startswith('.')), [])

    def test_no_command_after_the_lock_check_receives_the_deploy_lock(self):
        result, rows = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stderr)
        seen = [json.loads(line) for line in self.seen.read_text().splitlines()]
        self.assertEqual([row[0] for row in seen], ['dirname', 'id', 'python3', 'flock'])
        self.assertIn('fd = os.fstat(int(sys.argv[1]))', seen[2][3])
        self.assertEqual(seen[3][:3], ['flock', '-n', '-x'])
        self.assertEqual(rows[:4], seen)
        self.assertGreater(len(rows), len(seen))

    def test_the_recorder_sees_the_lock_on_any_descriptor(self):
        self.log.write_text('')
        self.seen.write_text('')
        env = dict(PATH=str(self.bin), CALL_LOG=str(self.log), SEEN_LOG=str(self.seen), LOCK_PATH=str(self.lock))
        with self.lock.open() as lock:
            spare = os.dup(lock.fileno())
            try:
                subprocess.run([str(self.bin / 'sync'), str(self.root)], env=env, check=True)
                subprocess.run([str(self.bin / 'sync'), str(self.host)], env=env, pass_fds=(spare,), check=True)
            finally:
                os.close(spare)
        self.assertEqual([json.loads(line) for line in self.seen.read_text().splitlines()], [['sync', str(self.host)]])

    def test_keeps_a_connector_template_the_release_ships(self):
        connector = b'[Container]\nImage=@CLOUDFLARED_IMAGE@\n'
        (self.bundle / 'quadlet/trachuan-cloudflared.container').write_bytes(connector)
        result, rows = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.host / 'quadlet/trachuan-cloudflared.container').read_bytes(), connector)
        self.assertNotIn('rm', {row[0] for row in rows})

    def test_refuses_without_the_inherited_deploy_lock(self):
        result, rows = self.run_installer(lock=False)
        self.assertEqual(result.returncode, 1)
        self.assertIn('requires the inherited deploy lock', result.stderr)
        self.assertFalse({row[0] for row in rows} & {'install', 'mv', 'rm', 'as_user', 'mktemp'})
        self.assertEqual((self.host / 'Caddyfile').read_text(), 'stale\n')

    def test_refuses_a_descriptor_that_is_not_the_deploy_lock(self):
        with (self.root / 'other').open('w') as other:
            result, rows = self.run_installer(descriptor=other.fileno())
        self.assertEqual(result.returncode, 1)
        self.assertIn('cannot acquire deploy lock', result.stderr)
        self.assertFalse({row[0] for row in rows} & {'install', 'mv', 'rm', 'as_user', 'mktemp'})

    def snapshot(self):
        return {str(path.relative_to(self.host)): (path.lstat().st_ino, None if path.is_dir() else path.read_bytes())
                for path in sorted(self.host.rglob('*'))}

    def refused(self, needle, **extra):
        before = self.snapshot()
        result, rows = self.run_installer(**extra)
        self.assertEqual(result.returncode, 65, result.stderr)
        self.assertIn(needle, result.stderr)
        self.assertFalse({row[0] for row in rows} & {'install', 'mv', 'rm', 'as_user', 'mktemp', 'sync'})
        self.assertEqual(self.snapshot(), before)
        return rows

    def test_an_incomplete_bundle_is_refused_with_65(self):
        (self.bundle / 'images.env').unlink()
        self.refused('incomplete host bundle')
        (self.bundle / 'images.env').write_text('')
        shutil.rmtree(self.bundle / 'quadlet')
        self.refused('incomplete host bundle')

    def test_a_missing_bundle_file_leaves_every_host_file_untouched(self):
        for name in ('bootstrap.sh', 'Caddyfile', 'client-address-check.caddy', 'backup_status.py', 'web.env', 'updater/deploy_transfer.py'):
            with self.subTest(name=name):
                path = self.bundle / name
                data = path.read_bytes()
                path.unlink()
                try:
                    self.refused('incomplete host bundle')
                finally:
                    path.write_bytes(data)

    def test_a_linked_bundle_file_leaves_every_host_file_untouched(self):
        path = self.bundle / 'client-address-check.caddy'
        data = path.read_bytes()
        path.unlink()
        path.symlink_to(self.bundle / 'Caddyfile')
        try:
            self.refused('incomplete host bundle')
        finally:
            path.unlink()
            path.write_bytes(data)

    def test_a_directory_at_a_host_target_is_refused_with_65(self):
        (self.host / 'client-address-check.caddy').mkdir()
        (self.host / 'client-address-check.caddy/keep').write_text('keep')
        self.refused('unsafe host file target')
        self.assertEqual((self.host / 'client-address-check.caddy/keep').read_text(), 'keep')

    def test_a_directory_at_a_template_target_is_refused_with_65(self):
        (self.host / 'quadlet/trachuan-web.container').mkdir()
        self.refused('unsafe host file target')

    def test_a_linked_host_directory_is_refused_with_65(self):
        (self.host / 'systemd').rmdir()
        (self.host / 'systemd').symlink_to(self.root)
        self.refused('unsafe host directory')

    def test_an_unsafe_connector_template_is_refused_with_65(self):
        (self.bundle / 'quadlet/trachuan-cloudflared.container').symlink_to(self.bundle / 'images.env')
        self.refused('unsafe connector template')

    def test_an_unsafe_template_is_refused_with_65(self):
        for kind, name in (('quadlet', 'zz-extra.container'), ('systemd', 'zz-extra.service')):
            with self.subTest(kind=kind):
                link = self.bundle / kind / name
                link.symlink_to(self.bundle / 'images.env')
                self.refused('unsafe template')
                link.unlink()
                link.mkdir()
                self.refused('unsafe template')
                link.rmdir()

    def test_the_render_status_passes_through_unchanged(self):
        for status in (65, 1, 2, 127):
            with self.subTest(status=status):
                result, rows = self.run_installer(RENDER_STATUS=str(status))
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(rows[-1][:2], ['as_user', 'bash'])

    def test_a_write_failure_keeps_exit_1_and_removes_the_staged_file(self):
        result, rows = self.run_installer(FAIL_INSTALL='1')
        self.assertEqual(result.returncode, 1)
        self.assertIn('cannot replace', result.stderr)
        self.assertEqual(sorted(path.name for path in self.host.iterdir() if path.name.startswith('.')), [])
        self.assertNotIn('as_user', {row[0] for row in rows})

    def test_closed_installer_and_shared_steps_name_no_forbidden_action(self):
        closed = (HOST / 'install-closed.sh').read_text()
        steps = (HOST / 'install-steps.sh').read_text()
        for name, text in (('install-closed.sh', closed), ('install-steps.sh', steps)):
            for token in FORBIDDEN:
                with self.subTest(script=name, token=token):
                    self.assertNotIn(token, text)
        self.assertEqual(defined(steps), STEPS | HELPERS | {'as_user'})
        self.assertEqual(defined(closed), {'fail', 'refuse'})
        self.assertEqual({word for word in re.findall(r'\b[a-z_]+\b', closed) if word in defined(steps)}, STEPS)
        self.assertLess(closed.index('check_host_bundle'), closed.index('install_host_files'))
        self.assertNotIn('install.sh', closed)

    def test_shared_steps_file_only_defines_functions(self):
        empty = self.root / 'empty'
        empty.mkdir()
        script = ('before= after=; before=$(compgen -v); source "$1"; after=$(compgen -v); '
                  '[[ $before == "$after" ]] || exit 3; declare -F')
        result = subprocess.run([BASH, '-c', script, 'steps', str(HOST / 'install-steps.sh')], env=dict(PATH=str(empty)),
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stderr, '')
        self.assertEqual({line.split()[-1] for line in result.stdout.splitlines()}, STEPS | HELPERS | {'as_user'})

    def test_host_bundle_ships_the_files_the_closed_install_effect_requires(self):
        self.assertEqual(CLOSED_INSTALLER, ('install-closed.sh', 'install-steps.sh'))
        for name in CLOSED_INSTALLER:
            with self.subTest(name=name):
                self.assertTrue((HOST / name).is_file())
                self.assertFalse((HOST / name).is_symlink())
        self.assertTrue(os.access(HOST / 'install-closed.sh', os.X_OK))

    def test_both_installers_source_the_shared_steps_first(self):
        source = 'source "$(dirname "${BASH_SOURCE[0]}")/install-steps.sh"\n'
        for name in ('install.sh', 'install-closed.sh'):
            lines = (HOST / name).read_text().splitlines(keepends=True)
            self.assertEqual(lines[:4], ['#!/usr/bin/env bash\n', 'set -euo pipefail\n',
                                         '# shellcheck source=SCRIPTDIR/install-steps.sh disable=SC1091\n', source], name)

    def test_ordinary_installer_runs_the_shared_steps_in_its_order(self):
        script = (HOST / 'install.sh').read_text()
        order = ['acquire_deploy_lock || fail', 'bundle=$(realpath "$1")\n', "|| fail 'incomplete host bundle'\n check_host_bundle\n",
                 'mountpoint -q /srv/trachuan/data',
                 'install -d -o trachuan -g trachuan -m 0755 /srv/trachuan/host/systemd\n', 'install_host_files\n',
                 'for config in images.env server.env web.env; do', '\n prune_connector\n',
                 'rm -f /srv/trachuan/host/quadlet/trachuan.network', 'install_host_templates\n', 'if ! semanage',
                 '/home/trachuan/.config/systemd/user\n render_host_units\n', '\n as_user systemctl --user daemon-reload\n']
        positions = [script.index(marker) for marker in order]
        self.assertEqual(positions, sorted(positions))
        for name in STEPS - {'replace_host_file'}:
            self.assertEqual(len(re.findall(r'^ *' + name + r'\b', script, re.M)), 1, name)
        self.assertIn("refuse() { fail \"$@\"; }\n", script)
        self.assertNotIn('as_user() {', script)
        self.assertNotIn('acquire_deploy_lock() {', script)


if __name__ == '__main__':
    unittest.main()
