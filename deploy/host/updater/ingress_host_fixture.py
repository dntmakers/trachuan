import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import tempfile
import unittest
from unittest import mock

from .deploy_state import State


HERE = Path(__file__).resolve().parent
HELPER_BYTES = b'#!/usr/bin/env python3\nraise SystemExit(75)\n'
TINY = {'__init__.py': b'\n', 'deploy_alpha.py': b'A = 1\n', 'deploy_beta.py': b'B = 2\n', 'deploy_corpus.py': b'C\n',
        'deploy_corpus_activate.py': b'D\n', 'deploy_Zeta.py': b'Z\n', 'deploy_z.py': b'z\n', 'main.py': b'\n',
        'proof.py': b'\n', 'publish.py': b'\n', 'fixtures/proof-manifest.json': b'{}\n'}
NEVER = {'version': 1, 'baselines': {}, 'enable': []}


def tree_identity(files):
    names = ['__init__.py', *sorted(n for n in files if n.startswith('deploy_')), 'main.py', 'proof.py', 'publish.py',
             'fixtures/proof-manifest.json']
    text = ''.join('%s  %s\n' % (hashlib.sha256(files[name]).hexdigest(), name) for name in names)
    return hashlib.sha256(text.encode()).hexdigest()


def real_tree():
    names = ['__init__.py', 'main.py', 'proof.py', 'publish.py', *(p.name for p in HERE.glob('deploy_*.py'))]
    files = {name: (HERE / name).read_bytes() for name in names}
    files['fixtures/proof-manifest.json'] = (HERE / 'fixtures/proof-manifest.json').read_bytes()
    return files


def digest_hex(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


class HostFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        self.owner, self.group = os.getuid(), self.root.stat().st_gid
        self.libexec = self.root / 'usr/local/libexec/trachuan'
        self.libexec.mkdir(parents=True, mode=0o755)
        for path in (self.root / 'usr', self.root / 'usr/local', self.root / 'usr/local/libexec', self.libexec):
            path.chmod(0o755)
        self.state_dir = self.root / 'srv/trachuan/state'
        (self.state_dir / 'holds').mkdir(parents=True, mode=0o755)
        (self.state_dir / 'holds').chmod(0o755)
        self.deploy_dir = self.root / 'var/lib/trachuan-deploy'
        self.deploy_dir.mkdir(parents=True, mode=0o700)
        (self.root / 'run').mkdir(mode=0o755)
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.version = self.install_tree(TINY)
        self.install_helper(HELPER_BYTES)

    def install_tree(self, files, version=None, pointer=True):
        version = version or tree_identity(files)
        base = self.libexec / 'updaters' / version / 'updater'
        if base.parent.exists():
            shutil.rmtree(base.parent)
        (base / 'fixtures').mkdir(parents=True)
        for path in (self.libexec / 'updaters', base.parent, base, base / 'fixtures'):
            path.chmod(0o755)
        for name, data in files.items():
            (base / name).write_bytes(data)
            (base / name).chmod(0o644)
        if pointer:
            self.point(version)
        return version

    def point(self, version):
        link = self.libexec / 'updater'
        if link.is_symlink() or link.exists():
            link.unlink()
        link.symlink_to('/usr/local/libexec/trachuan/updaters/%s/updater' % version)

    def tree_dir(self, version=None):
        return self.libexec / 'updaters' / (version or self.version) / 'updater'

    def install_helper(self, data):
        path = self.libexec / 'ingress-hold.py'
        path.write_bytes(data)
        path.chmod(0o755)

    def write_state(self, journal=None, active='a' * 64, bundle='1' * 64, floor=0):
        state = State.bootstrap(self.deploy_dir / 'state.json', active, 14, 7, bundle, release_floor=floor)
        state.data['journal'] = journal
        state.save()
        return state

    def journal(self, status, target='b' * 64, previous='a' * 64):
        return dict(target=target, previous=previous, baseline=7, restart_postgres=False, status=status, step='install',
                    authorization=None)

    def holds_lock_free(self):
        try:
            fd = os.open(self.root / 'run/trachuan-holds.lock', os.O_RDONLY | os.O_NOFOLLOW)
        except FileNotFoundError:
            return True
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return False
        finally:
            os.close(fd)
        return True

    @contextlib.contextmanager
    def unlocked_repairs(self):
        repairs, real = [], os.fchmod

        def fchmod(fd, mode):
            if stat.S_ISDIR(os.fstat(fd).st_mode) and self.holds_lock_free():
                repairs.append(mode)
            return real(fd, mode)
        with mock.patch('updater.deploy_ingress_projection.os.fchmod', side_effect=fchmod):
            yield repairs
