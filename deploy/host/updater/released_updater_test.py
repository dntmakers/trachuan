from collections import namedtuple
import functools
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest

from .ingress_host_fixture import HostFixture
from .ingress_install_fixture import LOCK_SCAN
from .install_refusal_test import COMMAND, COMMANDS, STUB
from .released_pins import passes_lock_fd, pinned, release_floor, SEQUENCES


HOST = Path(__file__).resolve().parents[1]
PREVIOUS, TARGET, INSTALLED = 'a' * 64, 'b' * 64, '1' * 64
PTRACER = '''
if sys.platform.startswith('linux'):
    import ctypes
    ctypes.CDLL(None, use_errno=True).prctl(0x59616d61, ctypes.c_ulong(-1), 0, 0, 0)
'''
DRIVER = '''import json
import os
from pathlib import Path
import sys

sys.dont_write_bytecode = True
''' + PTRACER + '''
sys.path.insert(0, sys.argv[1])
from updater import deploy_activate, deploy_io
from updater.deploy_activate import Activator
from updater.deploy_bundle import bundle
from updater.deploy_host import Host
from updater.deploy_ingress_deploy_lock import deploy_lock
from updater.deploy_state import State
from updater.deploy_store import Candidate, Paths, Store
from updater.deploy_user import UserCommand

previous, target, installed, passes = sys.argv[4:8]
sequence, floor = int(sys.argv[8]), int(sys.argv[9])
errors = []
describe = deploy_io.describe


def recording(args, stderr, returncode):
    errors.append(stderr.decode(errors='replace'))
    return describe(args, stderr, returncode)


def unwrapped(args, **options):
    return deploy_io.command(list(args.argv) if isinstance(args, UserCommand) else args, **options)


class Released(Host):
    def schema(self):
        return 7

    def postgres_changed(self, candidate):
        return False

    def cancel_edge(self):
        pass

    def hold(self):
        pass

    def configure(self, candidate):
        raise ValueError('install complete')


deploy_io.describe = recording
deploy_activate.gate_refusal = lambda paths: None
paths, artifact = Paths(Path(sys.argv[2])), Path(sys.argv[3])
paths.trusted_owner, paths.trusted_group = os.getuid(), os.getgid()
manifest = json.loads((artifact / 'manifest.json').read_bytes())
state = State.bootstrap(paths.state / 'state.json', previous, sequence, 7, installed, release_floor=floor)
state.accept('image', target, manifest['sequence'])
candidate = Candidate(target, manifest, artifact, bundle(artifact / 'host-bundle.tar.gz', manifest))
host = Released(paths, runner=unwrapped)
with deploy_lock(paths) as fd, deploy_io.Lock(paths.backup_lock, create=False):
    if passes == 'passes':
        host.deploy_lock_fd = fd
    try:
        Activator(state, Store(paths, None, deploy_io.command), host).activate(candidate)
        outcome = 'activated'
    except deploy_io.CommandError as error:
        outcome = str(error) + ': ' + error.detail
    except ValueError as error:
        outcome = str(error)
print(json.dumps(dict(outcome=outcome, errors=errors)))
'''
CONTRACT = LOCK_SCAN + '''import fcntl
import json
import sys

lock = os.environ['INSTALL_ROOT'] + '/run/trachuan-deploy.lock'
fresh = os.open(lock, os.O_RDONLY)
try:
    fcntl.flock(fresh, fcntl.LOCK_EX | fcntl.LOCK_NB)
    busy = False
except BlockingIOError:
    busy = True
with open(os.environ['INSTALL_LOG'], 'w') as log:
    json.dump(dict(argv=sys.argv[1:], variable=os.environ.get('TRACHUAN_DEPLOY_LOCK_FD'), busy=busy,
                   inherited=[fd for fd in lock_descriptors(lock) if fd != fresh],
                   session_leader=os.getsid(0) == os.getpid()), log)
'''
PROBE = '''import ctypes
import fcntl
import os
import subprocess
import sys
''' + PTRACER + '''
if sys.argv[2:] == ['child']:
    libc = ctypes.CDLL(None, use_errno=True)
    libc.syscall.restype = ctypes.c_long
    pidfd = os.pidfd_open(os.getppid())
    fd = libc.syscall(ctypes.c_long(438), ctypes.c_long(pidfd), ctypes.c_long(int(os.environ['PROBE_FD'])), ctypes.c_long(0))
    if fd < 0:
        sys.exit(1)
    fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    sys.exit(0)
held = os.open(sys.argv[1], os.O_RDWR | os.O_CREAT, 0o600)
fcntl.flock(held, fcntl.LOCK_EX)
child = subprocess.run([sys.executable, '-I', __file__, sys.argv[1], 'child'], env=dict(os.environ, PROBE_FD=str(held)),
                       pass_fds=(), stderr=subprocess.DEVNULL, start_new_session=True)
sys.exit(child.returncode)
'''


@functools.lru_cache(maxsize=None)
def borrowing_permitted():
    if not sys.platform.startswith('linux') or not hasattr(os, 'pidfd_open'):
        return False
    with tempfile.TemporaryDirectory() as directory:
        probe = Path(directory) / 'probe.py'
        probe.write_text(PROBE)
        return subprocess.run([sys.executable, '-I', str(probe), str(Path(directory) / 'lock')],
                              capture_output=True, timeout=60).returncode == 0


def require_borrowing(test):
    if borrowing_permitted():
        return
    if os.environ.get('CI'):
        test.fail('pidfd_getfd from a child to its parent is refused here; CI must allow it (Linux, CAP_SYS_PTRACE)')
    test.skipTest('needs Linux where a child may duplicate a parent descriptor with pidfd_getfd')


def archive(source):
    data = io.BytesIO()
    with tarfile.open(fileobj=data, mode='w:gz') as output:
        for path in sorted(source.rglob('*')):
            output.add(str(path), arcname='deploy/host/' + str(path.relative_to(source)), recursive=False)
    return data.getvalue()


Updater = namedtuple('Updater', 'name tree sequence floor passes')


def updaters():
    released = [Updater(path.name, path, SEQUENCES[path.name], release_floor(path / 'deploy-policy.json'), passes_lock_fd(path))
                for path in pinned()]
    return released + [Updater('withholding', HOST, release_floor(), release_floor(), False)]


class ReleasedUpdaterInstallTest(HostFixture):
    def setUp(self):
        super().setUp()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = Path(os.path.realpath(temporary.name))
        self.bin = self.work / 'bin'
        self.bin.mkdir()
        for name in (*COMMANDS, 'id'):
            (self.bin / name).write_text('#!' + sys.executable + ' -I\n' + COMMAND)
            (self.bin / name).chmod(0o755)
        self.log, self.seen = self.work / 'log', self.work / 'seen'
        for path in (self.log, self.seen):
            path.write_text('')
        (self.root / 'run/trachuan-deploy.lock').touch(mode=0o600)
        backup = self.root / 'srv/trachuan/state/backup'
        backup.mkdir(parents=True)
        (backup / 'backup.lock').touch(mode=0o600)

    def bundle(self, sequence, contract=False):
        source = self.work / 'source'
        shutil.copytree(HOST, source, ignore=shutil.ignore_patterns('__pycache__'))
        (source / 'updater/publish.py').rename(source / 'updater/publish_real.py')
        (source / 'updater/publish.py').write_text(STUB)
        steps = source / 'install-steps.sh'
        steps.write_text(steps.read_text().replace('/run/trachuan-deploy.lock', str(self.root / 'run/trachuan-deploy.lock')))
        if contract:
            (source / 'contract.py').write_text(CONTRACT)
            (source / 'install.sh').write_text('exec python3 -I "$(dirname "$0")/contract.py" "$0" "$@"\n')
        artifact = self.work / 'artifact'
        artifact.mkdir()
        data = archive(source)
        (artifact / 'host-bundle.tar.gz').write_bytes(data)
        (artifact / 'manifest.sigstore.json').write_bytes(b'{}')
        images = {name: 'ghcr.io/dntmakers/trachuan-%s@sha256:%s' % (name, '2' * 64)
                  for name in ('postgres', 'queryembed', 'server', 'web')}
        manifest = dict(release='v0.1.99', sequence=sequence, images=images,
                        upstream={'caddy': 'docker.io/library/caddy@sha256:' + '3' * 64},
                        host_bundle=dict(sha256=hashlib.sha256(data).hexdigest(), size=len(data)))
        (artifact / 'manifest.json').write_text(json.dumps(manifest))
        return artifact, manifest['host_bundle']['sha256']

    def activate(self, updater, artifact):
        environ = {key: value for key, value in os.environ.items()
                   if not key.lower().endswith('_proxy') and key != 'TRACHUAN_DEPLOY_LOCK_FD'}
        environ.update(PATH=str(self.bin) + os.pathsep + os.environ['PATH'], INSTALL_LOG=str(self.log),
                       INSTALL_ROOT=str(self.root), INSTALL_SEEN=str(self.seen), INSTALL_RETAINED=TARGET, LC_ALL='C')
        result = subprocess.run([sys.executable, '-I', '-c', DRIVER, str(updater.tree), str(self.root), str(artifact), PREVIOUS,
                                 TARGET, INSTALLED, 'passes' if updater.passes else 'withholds', str(updater.sequence),
                                 str(updater.floor)], env=environ, capture_output=True, text=True, timeout=120)
        self.assertEqual(result.returncode, 0, result.stderr)
        return json.loads(result.stdout)

    def test_a_released_updater_holds_the_lock_and_passes_its_descriptor_only_after_sequence_81(self):
        for updater in updaters():
            with self.subTest(release=updater.name):
                self.setUp()
                artifact, digest = self.bundle(updater.sequence + 4, contract=True)
                outcome = self.activate(updater, artifact)
                self.assertEqual(outcome['outcome'], 'install complete', outcome)
                directory = str(self.root / 'srv/trachuan/bundles' / digest)
                seen = json.loads(self.log.read_text())
                if updater.passes:
                    self.assertEqual(seen.pop('inherited'), [int(seen.pop('variable'))])
                else:
                    self.assertEqual((seen.pop('variable'), seen.pop('inherited')), (None, []))
                self.assertEqual(seen, dict(argv=[directory + '/install.sh', directory], busy=True, session_leader=True))
                state = json.loads((self.deploy_dir / 'state.json').read_text())
                self.assertEqual((state['journal']['status'], state['journal']['step'], state['installed_bundle'],
                                  state['release_floor']), ('started', 'configure', digest, updater.floor))
                self.assertTrue((self.deploy_dir / 'artifacts' / TARGET / 'host-bundle.tar.gz').is_file())

    def test_install_runs_under_the_lock_a_released_updater_holds(self):
        require_borrowing(self)
        for updater in updaters():
            with self.subTest(release=updater.name):
                self.setUp()
                artifact, _ = self.bundle(updater.sequence + 4)
                outcome = self.activate(updater, artifact)
                self.assertEqual(outcome['outcome'], 'command failed: bash: exit 1', outcome)
                self.assertIn('install: mount /srv/trachuan/data first', outcome['errors'][-1])
                logged = self.log.read_text().splitlines()
                borrowed = [] if updater.passes else ['id -u']
                self.assertEqual(logged[logged.index('id -u'):],
                                 borrowed + ['id -u', 'publish support-check', 'mountpoint -q /srv/trachuan/data'])
                self.assertEqual(self.seen.read_text().splitlines(), ['id -u', 'publish support-check'])


if __name__ == '__main__':
    unittest.main()
