import grp
import os
from pathlib import Path
import pwd
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest

HOST = Path(__file__).resolve().parent
BASH = shutil.which('bash')
PRELUDE = '''set -euo pipefail
fail() { echo "steps: $*" >&2; exit 1; }
refuse() { echo "steps: $*" >&2; exit 65; }
source "$STEPS"
as_user() { "$@"; }
'''
SCRIPT_MODES = {'.sh': '0755'}
MISSING_OWNER = 'trachuan-no-such-owner'


def gnu_coreutils():
    if not sys.platform.startswith('linux'):
        return False
    try:
        output = subprocess.run(['mv', '--version'], capture_output=True, text=True).stdout
    except OSError:
        return False
    return 'GNU coreutils' in output


def installable_owner():
    if os.geteuid() == 0:
        for entry in sorted(pwd.getpwall(), key=lambda item: (item.pw_name != 'bin', item.pw_uid)):
            try:
                if entry.pw_uid > 0 and grp.getgrnam(entry.pw_name).gr_gid == entry.pw_gid:
                    return entry.pw_name
            except KeyError:
                continue
        return None
    entry = pwd.getpwuid(os.geteuid())
    try:
        return entry.pw_name if grp.getgrnam(entry.pw_name).gr_gid == os.getegid() else None
    except KeyError:
        return None


OWNER = installable_owner()


@unittest.skipUnless(gnu_coreutils(), 'needs Linux with GNU coreutils')
class RealToolTestCase(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.steps = self.root / 'install-steps.sh'
        text = (HOST / 'install-steps.sh').read_text()
        self.host = self.root / 'host'
        self.host.mkdir()
        text = text.replace('/srv/trachuan/host', str(self.host))
        text = re.sub(r' trachuan (0[0-9]{3})', lambda found: ' %s %s' % (OWNER or MISSING_OWNER, found[1]), text)
        self.steps.write_text(text)

    def bash(self, body, *args, umask='022'):
        return subprocess.run([BASH, '-c', 'umask %s\n%s%s' % (umask, PRELUDE, body), 'steps', *args], capture_output=True,
                              text=True, env=dict(os.environ, STEPS=str(self.steps)))

    def stray(self, directory):
        return sorted(path.name for path in directory.iterdir() if path.name.startswith('.'))


class ReplaceHostFileTest(RealToolTestCase):
    def setUp(self):
        super().setUp()
        self.source = self.root / 'source'
        self.source.write_bytes(b'new content\n')
        self.target = self.host / 'target'

    def replace(self, owner=None, mode='0755', source=None):
        return self.bash('replace_host_file "$@"\n', str(source or self.source), str(self.target),
                         owner or OWNER or MISSING_OWNER, mode, umask='077')

    def assertOwned(self, path, mode):
        status = path.stat()
        self.assertEqual(pwd.getpwuid(status.st_uid).pw_name, OWNER)
        self.assertEqual(grp.getgrgid(status.st_gid).gr_name, OWNER)
        self.assertEqual(status.st_mode & 0o7777, int(mode, 8))

    @unittest.skipUnless(OWNER, 'needs an account whose group has the same name')
    def test_creates_a_missing_target_with_the_owner_mode_and_content(self):
        for mode in ('0755', '0644'):
            with self.subTest(mode=mode):
                self.target.unlink(missing_ok=True)
                result = self.replace(mode=mode)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(self.target.read_bytes(), b'new content\n')
                self.assertOwned(self.target, mode)
                self.assertEqual(self.stray(self.host), [])

    @unittest.skipUnless(OWNER, 'needs an account whose group has the same name')
    def test_replaces_an_existing_target_by_rename_not_in_place(self):
        self.target.write_bytes(b'old content\n')
        self.target.chmod(0o600)
        before = self.target.stat().st_ino
        with self.target.open('rb') as held:
            result = self.replace()
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(held.read(), b'old content\n')
        self.assertNotEqual(self.target.stat().st_ino, before)
        self.assertEqual(self.target.read_bytes(), b'new content\n')
        self.assertOwned(self.target, '0755')
        self.assertEqual(self.stray(self.host), [])

    @unittest.skipUnless(OWNER, 'needs an account whose group has the same name')
    def test_a_reader_never_sees_a_partial_file(self):
        old, new = b'o' * (1 << 20), b'n' * (1 << 20)
        self.target.write_bytes(old)
        seen, stop = [], threading.Event()

        def read():
            while not stop.is_set():
                seen.append(self.target.read_bytes())

        reader = threading.Thread(target=read)
        reader.start()
        try:
            for index in range(12):
                self.source.write_bytes(new if index % 2 == 0 else old)
                result = self.replace(mode='0644')
                self.assertEqual(result.returncode, 0, result.stderr)
        finally:
            stop.set()
            reader.join()
        self.assertTrue(seen)
        self.assertLessEqual(set(seen), {old, new})

    @unittest.skipUnless(OWNER, 'needs an account whose group has the same name')
    def test_a_symlink_at_the_target_is_replaced_and_not_followed(self):
        other = self.root / 'other'
        other.write_bytes(b'other\n')
        self.target.symlink_to(other)
        result = self.replace()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.target.is_symlink())
        self.assertEqual(self.target.read_bytes(), b'new content\n')
        self.assertEqual(other.read_bytes(), b'other\n')

    def test_a_directory_at_the_target_is_refused_with_65(self):
        self.target.mkdir()
        (self.target / 'keep').write_bytes(b'keep\n')
        result = self.replace()
        self.assertEqual(result.returncode, 65, result.stderr)
        self.assertIn('unsafe host file target', result.stderr)
        self.assertEqual([path.name for path in self.target.iterdir()], ['keep'])
        self.assertEqual(self.stray(self.host), [])

    def test_a_missing_or_linked_source_is_refused_with_65(self):
        for source in (self.root / 'absent', self.root):
            with self.subTest(source=source):
                result = self.replace(source=source)
                self.assertEqual(result.returncode, 65, result.stderr)
                self.assertIn('incomplete host bundle', result.stderr)
        link = self.root / 'link'
        link.symlink_to(self.source)
        self.assertEqual(self.replace(source=link).returncode, 65)
        self.assertFalse(self.target.exists())

    def test_a_failed_install_keeps_exit_1_and_leaves_the_target_untouched(self):
        self.target.write_bytes(b'old content\n')
        result = self.replace(owner=MISSING_OWNER)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn('cannot replace', result.stderr)
        self.assertEqual(self.target.read_bytes(), b'old content\n')
        self.assertEqual(self.stray(self.host), [])

    def test_a_missing_target_directory_fails_with_exit_1(self):
        self.target = self.host / 'absent' / 'target'
        result = self.replace()
        self.assertNotIn(result.returncode, (0, 65), result.stderr)


class ToolBehaviourTest(RealToolTestCase):
    def run_tool(self, *args):
        return subprocess.run(args, capture_output=True, text=True)

    def test_mv_replaces_a_file_and_keeps_the_staged_inode(self):
        staged, target = self.root / 'staged', self.root / 'target'
        staged.write_bytes(b'new\n')
        target.write_bytes(b'old\n')
        inode = staged.stat().st_ino
        self.assertEqual(self.run_tool('mv', '-fT', str(staged), str(target)).returncode, 0)
        self.assertFalse(staged.exists())
        self.assertEqual((target.read_bytes(), target.stat().st_ino), (b'new\n', inode))

    def test_mv_replaces_a_symlink_itself(self):
        staged, target, other = self.root / 'staged', self.root / 'target', self.root / 'other'
        staged.write_bytes(b'new\n')
        other.write_bytes(b'other\n')
        target.symlink_to(other)
        self.assertEqual(self.run_tool('mv', '-fT', str(staged), str(target)).returncode, 0)
        self.assertFalse(target.is_symlink())
        self.assertEqual(other.read_bytes(), b'other\n')

    def test_mv_refuses_a_directory_target_and_changes_nothing(self):
        staged, target = self.root / 'staged', self.root / 'target'
        staged.write_bytes(b'new\n')
        target.mkdir()
        result = self.run_tool('mv', '-fT', str(staged), str(target))
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(staged.read_bytes(), b'new\n')
        self.assertTrue(target.is_dir())
        self.assertEqual(list(target.iterdir()), [])

    def test_sync_accepts_a_file_and_a_directory_and_rejects_a_missing_path(self):
        (self.root / 'file').write_bytes(b'x')
        self.assertEqual(self.run_tool('sync', str(self.root / 'file')).returncode, 0)
        self.assertEqual(self.run_tool('sync', str(self.root)).returncode, 0)
        self.assertNotEqual(self.run_tool('sync', str(self.root / 'absent')).returncode, 0)

    def test_mktemp_creates_a_private_staged_file_beside_the_target(self):
        result = self.run_tool('mktemp', str(self.host / '.name.XXXXXX'))
        self.assertEqual(result.returncode, 0, result.stderr)
        path = Path(result.stdout.strip())
        self.assertEqual(path.parent, self.host)
        self.assertRegex(path.name, r'\A\.name\.[A-Za-z0-9]{6}\Z')
        self.assertEqual((path.stat().st_mode & 0o777, path.stat().st_size), (0o600, 0))
        self.assertNotEqual(self.run_tool('mktemp', str(self.root / 'absent' / '.name.XXXXXX')).returncode, 0)

    @unittest.skipUnless(OWNER, 'needs an account whose group has the same name')
    def test_install_applies_owner_group_and_mode_over_the_umask(self):
        source, target = self.root / 'source', self.root / 'target'
        source.write_bytes(b'x\n')
        result = subprocess.run([BASH, '-c', 'umask 077; install -o "$1" -g "$1" -m 0755 "$2" "$3"', 'steps', OWNER, str(source),
                                 str(target)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        status = target.stat()
        self.assertEqual((pwd.getpwuid(status.st_uid).pw_name, grp.getgrgid(status.st_gid).gr_name, status.st_mode & 0o7777),
                         (OWNER, OWNER, 0o755))


@unittest.skipUnless(OWNER, 'needs an account whose group has the same name')
class HostStepsTest(RealToolTestCase):
    def setUp(self):
        super().setUp()
        self.bundle = self.root / 'bundle'
        shutil.copytree(HOST, self.bundle, ignore=shutil.ignore_patterns('__pycache__', '*_test.py'))

    def run_step(self, name):
        return self.bash('bundle=%s\n%s\n' % (self.bundle, name))

    def test_install_host_files_writes_signed_files_with_their_owner_and_mode(self):
        (self.host / 'wait-healthy.sh').write_text('stale')
        before = (self.host / 'wait-healthy.sh').stat().st_ino
        result = self.run_step('install_host_files')
        self.assertEqual(result.returncode, 0, result.stderr)
        names = sorted(path.name for path in self.host.iterdir())
        self.assertLessEqual({'render-units.sh', 'wait-healthy.sh', 'bootstrap.sh', 'backup.py', 'Caddyfile',
                              'client-address-check.caddy'}, set(names))
        for name in names:
            path = self.host / name
            with self.subTest(name=name):
                self.assertEqual(path.read_bytes(), (self.bundle / name).read_bytes())
                status = path.stat()
                self.assertEqual((pwd.getpwuid(status.st_uid).pw_name, grp.getgrgid(status.st_gid).gr_name), (OWNER, OWNER))
                self.assertEqual(status.st_mode & 0o7777, 0o755 if name.endswith('.sh') else 0o644)
        self.assertNotEqual((self.host / 'wait-healthy.sh').stat().st_ino, before)
        self.assertEqual(self.stray(self.host), [])
        inodes = {name: (self.host / name).stat().st_ino for name in names}
        self.assertEqual(self.run_step('install_host_files').returncode, 0)
        self.assertTrue(all((self.host / name).stat().st_ino != inodes[name] for name in names))

    def snapshot(self):
        return {str(path.relative_to(self.host)): (path.lstat().st_ino, None if path.is_dir() else path.read_bytes())
                for path in sorted(self.host.rglob('*'))}

    def populate(self):
        for kind in ('systemd', 'quadlet'):
            (self.host / kind).mkdir(exist_ok=True)
        self.assertEqual(self.run_step('check_host_bundle; install_host_files; install_host_templates').returncode, 0)
        for path in sorted(self.host.rglob('*')):
            if path.is_file():
                path.write_bytes(b'stale ' + path.name.encode())

    def refused_before_any_write(self, needle):
        before = self.snapshot()
        result = self.run_step('check_host_bundle; install_host_files; install_host_templates')
        self.assertEqual(result.returncode, 65, result.stderr)
        self.assertIn(needle, result.stderr)
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.stray(self.host), [])

    def test_check_host_bundle_accepts_a_complete_bundle_and_writes_nothing(self):
        result = self.run_step('check_host_bundle')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(list(self.host.iterdir()), [])

    def test_a_missing_late_bundle_file_leaves_every_earlier_target_untouched(self):
        self.populate()
        for name in ('client-address-check.caddy', 'backup_status.py', 'web.env', 'updater/deploy_transfer.py'):
            with self.subTest(name=name):
                path = self.bundle / name
                data = path.read_bytes()
                path.unlink()
                try:
                    self.refused_before_any_write('incomplete host bundle')
                finally:
                    path.write_bytes(data)

    def test_an_unsafe_late_template_leaves_every_earlier_target_untouched(self):
        self.populate()
        link = self.bundle / 'quadlet/zz-extra.container'
        link.symlink_to(self.bundle / 'images.env')
        self.refused_before_any_write('unsafe template')

    def test_an_unsafe_host_target_leaves_every_earlier_target_untouched(self):
        self.populate()
        (self.host / 'client-address-check.caddy').unlink()
        (self.host / 'client-address-check.caddy').mkdir()
        self.refused_before_any_write('unsafe host file target')
        (self.host / 'client-address-check.caddy').rmdir()
        (self.host / 'client-address-check.caddy').write_bytes(b'stale')
        (self.host / 'quadlet/trachuan-web.container').unlink()
        (self.host / 'quadlet/trachuan-web.container').mkdir()
        self.refused_before_any_write('unsafe host file target')

    def test_a_linked_host_directory_is_refused_before_any_write(self):
        self.populate()
        shutil.rmtree(self.host / 'systemd')
        (self.host / 'systemd').symlink_to(self.root)
        self.refused_before_any_write('unsafe host directory')

    def test_install_host_templates_writes_the_signed_templates(self):
        for kind in ('systemd', 'quadlet'):
            (self.host / kind).mkdir()
        (self.host / 'quadlet/trachuan-cloudflared.container').write_text('stale connector\n')
        (self.host / 'quadlet/trachuan-caddy.container').write_text('stale\n')
        result = self.run_step('install_host_templates')
        self.assertEqual(result.returncode, 0, result.stderr)
        root_units = re.compile(r'trachuan-(deploy|metrics|watch|ingress-election)\.')
        for kind in ('systemd', 'quadlet'):
            shipped = {path.name for path in (self.bundle / kind).iterdir() if not root_units.match(path.name)}
            self.assertEqual({path.name for path in (self.host / kind).iterdir()}, shipped)
            for name in shipped:
                path = self.host / kind / name
                with self.subTest(kind=kind, name=name):
                    self.assertEqual(path.read_bytes(), (self.bundle / kind / name).read_bytes())
                    self.assertEqual((path.stat().st_uid, path.stat().st_mode & 0o7777), (os.geteuid(), 0o644))
            self.assertEqual(self.stray(self.host / kind), [])

    def test_install_host_templates_keeps_a_connector_the_bundle_ships(self):
        for kind in ('systemd', 'quadlet'):
            (self.host / kind).mkdir()
        (self.bundle / 'quadlet/trachuan-cloudflared.container').write_bytes(b'[Container]\n')
        self.assertEqual(self.run_step('install_host_templates').returncode, 0)
        self.assertEqual((self.host / 'quadlet/trachuan-cloudflared.container').read_bytes(), b'[Container]\n')

    def test_install_host_templates_refuses_unsafe_templates_with_65(self):
        for kind in ('systemd', 'quadlet'):
            (self.host / kind).mkdir()
        connector = self.bundle / 'quadlet/trachuan-cloudflared.container'
        connector.symlink_to(self.bundle / 'images.env')
        result = self.run_step('install_host_templates')
        self.assertEqual(result.returncode, 65, result.stderr)
        self.assertIn('unsafe connector template', result.stderr)
        connector.unlink()
        for kind, name in (('quadlet', 'trachuan-extra.container'), ('systemd', 'trachuan-extra.service')):
            link = self.bundle / kind / name
            link.symlink_to(self.bundle / 'images.env')
            result = self.run_step('install_host_templates')
            self.assertEqual(result.returncode, 65, result.stderr)
            self.assertIn('unsafe template', result.stderr)
            self.assertFalse((self.host / kind / name).exists())
            link.unlink()


if __name__ == '__main__':
    unittest.main()
