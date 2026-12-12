import contextlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

from .ingress_host_fixture import HostFixture
from .ingress_install_fixture import LOCK_SCAN
from .ingress_projection_test import selection
from .ingress_support_plan_test import attempt, snapshot, write
from .ingress_support_test import A, B


HOST = Path(__file__).resolve().parents[1]
RECORD = LOCK_SCAN + '''import sys


def record(line):
    with open(os.environ['INSTALL_LOG'], 'a') as log:
        log.write(line + '\\n')
    if lock_descriptors(os.path.join(os.environ['INSTALL_ROOT'], 'run/trachuan-deploy.lock')):
        with open(os.environ['INSTALL_SEEN'], 'a') as seen:
            seen.write(line + '\\n')
'''
COMMAND = RECORD + '''

name = os.path.basename(sys.argv[0])
record(name + ' ' + ' '.join(sys.argv[1:]))
if name == 'id':
    print(0)
sys.exit(1 if name == 'mountpoint' else 0)
'''
STUB = RECORD + '''from pathlib import Path

sys.dont_write_bytecode = True
here = Path(__file__).resolve().parent
sys.path.insert(0, str(here.parent))
record('publish ' + ' '.join(sys.argv[1:]))
if sys.argv[1:] != ['support-check']:
    raise SystemExit(97)
from updater import publish_real as publish

root = Path(os.environ['INSTALL_ROOT'])
support = publish.candidate(here)
match = dict({'updater/' + name: data for name, data in support.files.items()}, **{'ingress-hold.py': support.helper_bytes})


def load(release):
    if release == os.environ.get('INSTALL_UNREADABLE'):
        raise OSError('retained bundle unreadable')
    return match if release in os.environ.get('INSTALL_RETAINED', '').split(',') else {}


publish.check_command(here, root=root, owner=os.getuid(), group=root.stat().st_gid, environ=os.environ, load_bundle=load)
'''
HOLDER = ('import fcntl, sys\nlock = open(sys.argv[1])\nfcntl.flock(lock, fcntl.LOCK_EX)\nprint("held", flush=True)\n'
          'sys.stdin.read()\n')
COMMANDS = ('mountpoint', 'install', 'useradd', 'usermod', 'systemctl', 'loginctl', 'firewall-cmd', 'sysctl', 'setfacl',
            'semanage', 'restorecon', 'podman', 'dnf', 'chown', 'chmod')
NOT_RETAINED = 'install: bundle is not a retained release'
FAILED = 'install: support check failed: '
REFUSALS = (
    ('no retained release', lambda t: t.write_state(active=A), {}, NOT_RETAINED),
    ('started target is not retained', lambda t: t.write_state(journal=t.journal('started', target=B), active=A),
     {'INSTALL_RETAINED': A}, NOT_RETAINED),
    ('retained bundle unreadable', lambda t: t.write_state(active=A), {'INSTALL_UNREADABLE': A}, FAILED),
    ('unreadable receipt without a projection', lambda t: (t.write_state(active=A), t.contracts()), {'INSTALL_RETAINED': A},
     FAILED + 'invalid contract receipt JSON'),
    ('unreadable receipt beside a legacy projection', lambda t: (t.write_state(active=A), t.contracts(), t.projection()),
     {'INSTALL_RETAINED': A}, FAILED + 'invalid contract receipt JSON'),
    ('attempt record without state', lambda t: attempt(t), {}, FAILED + 'attempt record without state'),
    ('unreadable attempt without a projection', lambda t: (t.write_state(active=A), attempt(t, raw=b'{}\n')),
     {'INSTALL_RETAINED': A}, FAILED),
    ('blocked rebuild needs a positive floor', lambda t: (t.write_state(active=A, floor=0), attempt(t)),
     {'INSTALL_RETAINED': A}, FAILED),
    ('corrupt projection', lambda t: (t.write_state(active=A), write(t.state_dir / 'ingress-capability.json', b'{}', 0o644)),
     {'INSTALL_RETAINED': A}, FAILED),
    ('corrupt state', lambda t: write(t.deploy_dir / 'state.json', b'{broken', 0o600), {}, FAILED),
)
PASSES = (
    ('fresh host', lambda t: t.deploy_dir.rmdir(), {}),
    ('absent state', lambda t: None, {}),
    ('retained release', lambda t: t.write_state(active=A), {'INSTALL_RETAINED': A}),
    ('legacy projection', lambda t: (t.write_state(active=A), t.projection()), {'INSTALL_RETAINED': A}),
)


class InstallRefusalTest(HostFixture):
    def setUp(self):
        super().setUp()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = Path(os.path.realpath(temporary.name))
        self.bundle = self.work / 'bundle'
        shutil.copytree(HOST, self.bundle, ignore=shutil.ignore_patterns('__pycache__'))
        (self.bundle / 'updater/publish.py').rename(self.bundle / 'updater/publish_real.py')
        (self.bundle / 'updater/publish.py').write_text(STUB)
        steps = self.bundle / 'install-steps.sh'
        steps.write_text(steps.read_text().replace('/run/trachuan-deploy.lock', str(self.root / 'run/trachuan-deploy.lock')))
        self.bin = self.work / 'bin'
        self.bin.mkdir()
        self.log = self.work / 'log'
        self.seen = self.work / 'seen'
        for name in (*COMMANDS, 'id'):
            (self.bin / name).write_text('#!' + sys.executable + ' -I\n' + COMMAND)
        for path in self.bin.iterdir():
            path.chmod(0o755)
        write(self.root / 'run/trachuan-deploy.lock', b'', 0o600)

    def contracts(self):
        write(self.deploy_dir / 'contracts.json', b'{broken', 0o600)

    def projection(self):
        write(self.state_dir / 'ingress-capability.json', selection().raw, 0o644)

    def install(self, extra):
        self.log.write_text('')
        self.seen.write_text('')
        environ = {key: value for key, value in os.environ.items()
                   if not key.lower().endswith('_proxy') and key != 'TRACHUAN_DEPLOY_LOCK_FD'}
        environ.update(extra, PATH=str(self.bin) + os.pathsep + os.environ['PATH'], INSTALL_LOG=str(self.log),
                       INSTALL_ROOT=str(self.root), INSTALL_SEEN=str(self.seen), LC_ALL='C')
        result = subprocess.run(['bash', str(self.bundle / 'install.sh'), str(self.bundle)], env=environ,
                                capture_output=True, text=True)
        return result, self.log.read_text().splitlines()

    def test_each_refusal_stops_install_before_any_host_change(self):
        for label, prepare, extra, message in REFUSALS:
            with self.subTest(label):
                self.setUp()
                prepare(self)
                before = snapshot(self.root)
                result, calls = self.install(extra)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertIn(message, result.stderr)
                if message == FAILED:
                    self.assertNotIn(NOT_RETAINED, result.stderr)
                self.assertEqual(calls, ['id -u', 'publish support-check'])
                self.assertEqual(snapshot(self.root), before)

    def test_a_bundle_that_could_bind_reaches_the_first_host_check(self):
        for label, prepare, extra in PASSES:
            with self.subTest(label):
                self.setUp()
                prepare(self)
                before = snapshot(self.root)
                result, calls = self.install(extra)
                self.assertIn('install: mount /srv/trachuan/data first', result.stderr)
                self.assertEqual(calls, ['id -u', 'publish support-check', 'mountpoint -q /srv/trachuan/data'])
                self.assertEqual(snapshot(self.root), before)

    def test_standalone_install_does_not_probe_a_parent_lock(self):
        marker = self.work / 'parent-probed'
        (self.bundle / 'updater/parent_lock.py').write_text(
            'from pathlib import Path\nPath(%r).touch()\nraise SystemExit(1)\n' % str(marker))
        result, calls = self.install({})
        self.assertIn('install: mount /srv/trachuan/data first', result.stderr)
        self.assertEqual(calls, ['id -u', 'publish support-check', 'mountpoint -q /srv/trachuan/data'])
        self.assertFalse(marker.exists())

    def test_only_the_support_check_receives_the_deploy_lock(self):
        result, calls = self.install({})
        self.assertIn('install: mount /srv/trachuan/data first', result.stderr)
        self.assertEqual(calls, ['id -u', 'publish support-check', 'mountpoint -q /srv/trachuan/data'])
        self.assertEqual(self.seen.read_text().splitlines(), ['publish support-check'])

    def test_the_recorder_sees_the_lock_on_any_descriptor(self):
        self.seen.write_text('')
        environ = {key: value for key, value in os.environ.items() if key != 'TRACHUAN_DEPLOY_LOCK_FD'}
        environ.update(INSTALL_LOG=str(self.log), INSTALL_ROOT=str(self.root), INSTALL_SEEN=str(self.seen))
        with (self.root / 'run/trachuan-deploy.lock').open() as lock:
            spare = os.dup(lock.fileno())
            try:
                subprocess.run([str(self.bin / 'mountpoint'), 'unlocked'], env=environ, check=False)
                subprocess.run([str(self.bin / 'mountpoint'), 'duplicate'], env=environ, pass_fds=(spare,), check=False)
            finally:
                os.close(spare)
        self.assertEqual(self.seen.read_text().splitlines(), ['mountpoint duplicate'])

    def test_a_lock_held_by_another_process_refuses_before_the_support_check(self):
        lock = self.root / 'run/trachuan-deploy.lock'
        for opened in (False, True):
            with self.subTest(parent_opens_the_lock=opened):
                self.write_state(active=A)
                before = snapshot(self.root)
                with subprocess.Popen([sys.executable, '-I', '-c', HOLDER, str(lock)], stdin=subprocess.PIPE,
                                      stdout=subprocess.PIPE) as holder:
                    self.assertEqual(holder.stdout.readline(), b'held\n')
                    with lock.open() if opened else contextlib.nullcontext():
                        result, calls = self.install({'INSTALL_RETAINED': A})
                self.assertEqual((result.returncode, result.stderr), (1, 'install: deploy lock busy\n'))
                self.assertEqual(calls, ['id -u'])
                self.assertEqual(snapshot(self.root), before)

    def test_install_runs_one_support_check_and_the_updater_none(self):
        script = (HOST / 'install.sh').read_text()
        self.assertEqual(script.count('support-check'), 1)
        self.assertLess(script.index(' check_host_bundle\n} {deploy_lock_fd}<&-\npython3 -I "$bundle/updater/publish.py" support-check\n'),
                        script.index('mountpoint -q'))
        self.assertNotIn('support-check', (HOST / 'updater/install-updater.sh').read_text())
        self.assertNotIn('support-check', (HOST / 'install-closed.sh').read_text())


if __name__ == '__main__':
    unittest.main()
