import fcntl
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


HOST = Path(__file__).resolve().parents[1]
LOCK_SCAN = '''import os


def lock_descriptors(path):
    lock = os.stat(path)
    directory = '/proc/self/fd' if os.path.isdir('/proc/self/fd') else '/dev/fd'
    found = []
    for name in os.listdir(directory):
        try:
            info = os.fstat(int(name))
        except (ValueError, OSError):
            continue
        if (info.st_dev, info.st_ino) == (lock.st_dev, lock.st_ino):
            found.append(int(name))
    return found
'''
PUBLISH = '''import os
from pathlib import Path
import runpy
import sys
import time

log = os.environ.get('INGRESS_LOG')
if log:
    with open(log, 'a') as output:
        output.write('publish ' + (sys.argv[1] if len(sys.argv) > 1 else '') + '\\n')
if sys.argv[1:] == ['ingress-withdraw'] and os.environ.get('INGRESS_ROOT'):
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
    from updater import publish_real
    root = os.environ['INGRESS_ROOT']
    publish_real.ingress_withdraw(root, os.getuid(), os.stat(root).st_gid)
    raise SystemExit(0)
if sys.argv[1:] == ['ingress-withdraw']:
    raise SystemExit(3 if os.environ.get('INGRESS_FAIL') == 'ingress-withdraw' else 0)
if sys.argv[1:2] == [os.environ.get('INGRESS_PUBLISH_FAIL')]:
    raise SystemExit(7)
if sys.argv[1:2] == [os.environ.get('INGRESS_PUBLISH_PAUSE')]:
    Path(os.environ['INGRESS_PAUSED']).write_text('')
    time.sleep(10)
sys.argv[0] = str(Path(__file__).with_name('publish_real.py'))
runpy.run_path(sys.argv[0], run_name='__main__')
'''
LAUNCHER = '''#!/usr/bin/env bash
[[ -z ${INGRESS_LOG:-} ]] || printf 'deploy %s\\n' "$*" >>"$INGRESS_LOG"
[[ ${INGRESS_FAIL:-} != "$1" ]] || exit 4
'''


def stage_updater(work, helper=True):
    source = Path(work) / 'source/updater'
    shutil.copytree(HOST / 'updater', source, ignore=shutil.ignore_patterns('__pycache__'))
    (source / 'publish.py').rename(source / 'publish_real.py')
    (source / 'publish.py').write_text(PUBLISH)
    (source / 'trachuan-deploy').write_text(LAUNCHER)
    (source / 'trachuan-deploy').chmod(0o755)
    if helper:
        shutil.copyfile(HOST / 'ingress-hold.py', source.parent / 'ingress-hold.py')
    return source


def run_locked(command, env=None, **options):
    with tempfile.NamedTemporaryFile() as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        environ = dict(os.environ if env is None else env, TRACHUAN_DEPLOY_LOCK_FD=str(lock.fileno()))
        return subprocess.run(command, env=environ, pass_fds=(lock.fileno(),), **options)


class InstallerCase(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = Path(os.path.realpath(temporary.name))
        self.source = stage_updater(self.work)
        self.target = self.work / 'libexec'
        self.log = self.work / 'log'

    def environ(self):
        environ = {key: value for key, value in os.environ.items()
                   if not key.lower().endswith('_proxy') and key != 'TRACHUAN_DEPLOY_LOCK_FD'}
        environ.update(INGRESS_LOG=str(self.log), LC_ALL=getattr(self, 'locale', 'C'))
        return environ

    def run_installer(self, target=None, environ=None, source=None, **options):
        self.log.write_text('')
        command = ['bash', str(HOST / 'updater/install-updater.sh'), str(self.source if source is None else source),
                   str(self.target if target is None else target)]
        return run_locked(command, env=environ or self.environ(), capture_output=True, text=True, **options)

    def install(self, fail=None):
        environ = self.environ()
        if fail:
            environ['INGRESS_FAIL'] = fail
        result = self.run_installer(environ=environ)
        return result.returncode, self.log.read_text().splitlines()
