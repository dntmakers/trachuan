import fcntl
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

from . import deploy_ingress_lock
from . import deploy_ingress_tree
from . import publish
from .deploy_ingress_deploy_lock import Busy
from .deploy_ingress_support import NotRetained, SupportRefused
from .deploy_verify import policy
from .ingress_host_fixture import HELPER_BYTES, TINY, HostFixture
from .ingress_install_fixture import HOST, LOCK_SCAN, InstallerCase, run_locked
from .ingress_projection_test import selection
from .ingress_support_test import bundle


SEEN = LOCK_SCAN + '''
import sys

if lock_descriptors(os.environ['INGRESS_LOCK']):
    with open(os.environ['INGRESS_SEEN'], 'a') as seen:
        seen.write(' '.join(os.path.basename(arg) for arg in sys.argv[:4]) + '\\n')
'''
TOOLS = ('python3', 'install', 'mktemp', 'chmod', 'sha256sum', 'cut', 'mv', 'ln', 'touch', 'rm', 'rmdir', 'dirname')


class InstallOrderTest(InstallerCase):
    def support(self):
        return 'deploy ingress-support --policy %s' % (self.source.parent / 'deploy-policy.json')

    def test_without_the_inherited_deploy_lock_nothing_runs(self):
        command = ['bash', str(HOST / 'updater/install-updater.sh'), str(self.source), str(self.target)]
        for value in (None, '', '0', '2', '03', '1x'):
            with self.subTest(value=value):
                environ = self.environ()
                if value is not None:
                    environ['TRACHUAN_DEPLOY_LOCK_FD'] = value
                self.log.write_text('')
                result = subprocess.run(command, env=environ, capture_output=True, text=True)
                self.assertEqual((result.returncode, result.stderr), (1, 'install-updater: requires the inherited deploy lock\n'))
                self.assertEqual(self.log.read_text(), '')
                self.assertFalse(self.target.exists())

    def test_a_descriptor_that_is_not_the_lock_writes_nothing_under_the_target(self):
        root = self.work / 'root'
        (root / 'run/trachuan-ingress').mkdir(parents=True)
        for path in (root / 'run', root / 'run/trachuan-ingress'):
            path.chmod(0o755)
        lock = root / 'run/trachuan-deploy.lock'
        lock.write_bytes(b'')
        lock.chmod(0o600)
        command = ['bash', str(HOST / 'updater/install-updater.sh'), str(self.source), str(self.target)]
        for existing in (False, True):
            with self.subTest(existing=existing), (self.work / 'other').open('w') as other:
                if existing:
                    self.target.mkdir()
                self.log.write_text('')
                environ = dict(self.environ(), INGRESS_ROOT=str(root), TRACHUAN_DEPLOY_LOCK_FD=str(other.fileno()))
                result = subprocess.run(command, env=environ, pass_fds=(other.fileno(),), capture_output=True, text=True)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('inherited descriptor is not the deploy lock', result.stderr)
                self.assertEqual(self.log.read_text(), 'publish ingress-withdraw\n')
                self.assertEqual(os.listdir(self.target) if existing else self.target.exists(), [] if existing else False)
        self.target.rmdir()
        (root / 'run/trachuan-ingress/election.json').write_bytes(b'{}')
        with lock.open() as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            environ = dict(self.environ(), INGRESS_ROOT=str(root), TRACHUAN_DEPLOY_LOCK_FD=str(held.fileno()))
            result = subprocess.run(command, env=environ, pass_fds=(held.fileno(),), capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse((root / 'run/trachuan-ingress/election.json').exists())
        self.assertTrue((self.target / 'updater/main.py').is_file())

    def test_the_retire_step_imports_nothing_from_the_working_directory(self):
        marker = self.work / 'imported'
        (self.work / 'shutil.py').write_text('open(%r, "w").close()\nraise SystemExit(5)\n' % str(marker))
        self.log.write_text('')
        result = run_locked(['bash', str(HOST / 'updater/install-updater.sh'), str(self.source), str(self.target)],
                            env=self.environ(), cwd=self.work, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(marker.exists())

    def test_withdrawal_first_order(self):
        code, events = self.install()
        self.assertEqual(code, 0)
        self.assertEqual(events, ['publish ingress-withdraw', 'publish tree', 'publish directory', 'publish executable',
                                  'publish rename', 'publish executable', 'publish executable', self.support(),
                                  'deploy elect-ingress --installer'])
        code, events = self.install()
        self.assertEqual(events[:2], ['publish ingress-withdraw', 'publish executable'])
        self.assertEqual(events[-2:], [self.support(), 'deploy elect-ingress --installer'])

    def test_failed_withdrawal_publishes_nothing(self):
        code, events = self.install(fail='ingress-withdraw')
        self.assertNotEqual(code, 0)
        self.assertEqual(events, ['publish ingress-withdraw'])
        self.assertFalse(self.target.exists())

    def test_support_failure_skips_the_election_and_fails(self):
        code, events = self.install(fail='ingress-support')
        self.assertNotEqual(code, 0)
        self.assertEqual(events[-1], self.support())
        code, events = self.install(fail='elect-ingress')
        self.assertNotEqual(code, 0)
        self.assertEqual(events[-1], 'deploy elect-ingress --installer')

    def test_version_name_equals_identity_under_a_non_c_locale(self):
        available = subprocess.run(['locale', '-a'], capture_output=True, text=True).stdout.split()
        chosen = next((name for name in ('en_US.UTF-8', 'en_US.utf8', 'C.UTF-8', 'C.utf8') if name in available),
                      next((name for name in available if name.lower().endswith(('.utf-8', '.utf8'))), None))
        if chosen is None:
            self.skipTest('no UTF-8 locale installed; cannot exercise non-C glob collation')
        for name in ('deploy_Zeta.py', 'deploy_corpus.py', 'deploy_corpus_activate.py', 'deploy_z.py'):
            (self.source / name).write_text('')
        environ = dict(os.environ, LC_ALL=chosen)
        globbed = subprocess.run(['bash', '-c', 'printf "%s\\n" deploy_*.py'], cwd=self.source, env=environ,
                                 capture_output=True, text=True, check=True).stdout.split()
        if globbed == sorted(globbed):
            self.skipTest(chosen + ' globs deploy_*.py in byte order here; it cannot show a collation difference')
        self.locale = chosen
        self.assertEqual(self.install()[0], 0)
        names = [*(p.name for p in self.source.glob('deploy_*.py')), '__init__.py', 'main.py', 'proof.py', 'publish.py']
        files = {name: (self.source / name).read_bytes() for name in names}
        files['fixtures/proof-manifest.json'] = (self.source / 'fixtures/proof-manifest.json').read_bytes()
        self.assertEqual((self.target / 'updater').resolve().parent.name, deploy_ingress_tree.identity(files))

    def run_seen(self, failing_rm=False, **extra):
        lock, seen, commands = self.work / 'deploy.lock', self.work / 'seen', self.work / 'commands'
        lock.touch(mode=0o600)
        seen.write_text('')
        commands.mkdir(exist_ok=True)
        for name in TOOLS:
            real = shutil.which(name)
            (commands / name).write_text('#!%s -I\n%sos.execv(%r, [%r, *sys.argv[1:]])\n' % (sys.executable, SEEN, real, real))
            (commands / name).chmod(0o755)
        if failing_rm:
            (commands / 'rm').write_text('#!%s -I\n%sraise SystemExit(1)\n' % (sys.executable, SEEN))
        (self.source / 'trachuan-deploy').write_text('#!%s -I\n%s' % (sys.executable, SEEN))
        with lock.open() as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            environ = {key: value for key, value in os.environ.items() if not key.lower().endswith('_proxy')}
            environ.update(LC_ALL='C', PATH=str(commands) + os.pathsep + os.environ['PATH'], INGRESS_LOCK=str(lock),
                           INGRESS_SEEN=str(seen), TRACHUAN_DEPLOY_LOCK_FD=str(held.fileno()), **extra)
            result = subprocess.run(['bash', str(HOST / 'updater/install-updater.sh'), str(self.source), str(self.target)],
                                    env=environ, pass_fds=(held.fileno(),), capture_output=True, text=True)
        return result, seen.read_text().splitlines()

    def test_only_the_deploy_commands_receive_the_inherited_lock(self):
        result, seen = self.run_seen()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(seen, ['python3 -I publish.py ingress-withdraw', 'trachuan-deploy ingress-support --policy deploy-policy.json',
                                'trachuan-deploy elect-ingress --installer'])

    def test_a_failed_publish_step_cleans_up_without_the_lock(self):
        for step in ('tree', 'executable', 'rename'):
            with self.subTest(step=step):
                if self.target.exists():
                    shutil.rmtree(self.target)
                result, seen = self.run_seen(INGRESS_PUBLISH_FAIL=step)
                self.assertEqual(result.returncode, 7, result.stderr)
                self.assertEqual(seen, ['python3 -I publish.py ingress-withdraw'])
                self.assertEqual(sorted(path.name for path in self.target.rglob('.*') if path.name.startswith(
                    ('.updater-link.', '.staging.'))), [])
                if step != 'tree':
                    versions = [path for path in (self.target / 'updaters').iterdir() if re.fullmatch('[0-9a-f]{64}', path.name)]
                    self.assertEqual(len(versions), 1)
                    result, seen = self.run_seen()
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual((self.target / 'updater').resolve().parent, versions[0])

    def test_a_failing_cleanup_keeps_the_installer_status(self):
        for step, status in (('tree', 7), (None, 0)):
            with self.subTest(step=step):
                if self.target.exists():
                    shutil.rmtree(self.target)
                extra = {'INGRESS_PUBLISH_FAIL': step} if step else {}
                result, seen = self.run_seen(failing_rm=True, **extra)
                self.assertEqual(result.returncode, status, result.stderr)

    def interrupted(self, number):
        paused = self.work / 'paused'
        with tempfile.NamedTemporaryFile() as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            environ = dict(self.environ(), TRACHUAN_DEPLOY_LOCK_FD=str(lock.fileno()), INGRESS_PUBLISH_PAUSE='tree',
                           INGRESS_PAUSED=str(paused))
            process = subprocess.Popen(['bash', str(HOST / 'updater/install-updater.sh'), str(self.source), str(self.target)],
                                       env=environ, pass_fds=(lock.fileno(),), start_new_session=True,
                                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            try:
                for _ in range(200):
                    if paused.exists() or process.poll() is not None:
                        break
                    time.sleep(0.05)
                self.assertTrue(paused.exists())
                self.assertEqual(len(list((self.target / 'updaters').glob('.staging.*'))), 1)
                os.killpg(process.pid, number)
                return process.wait(timeout=30)
            finally:
                if process.poll() is None:
                    os.killpg(process.pid, signal.SIGKILL)
                    process.wait()

    def test_a_terminated_install_removes_its_staging_tree(self):
        self.assertEqual(self.interrupted(signal.SIGTERM), -signal.SIGTERM)
        self.assertEqual(list((self.target / 'updaters').glob('.staging.*')), [])

    def test_a_killed_install_leaves_staging_that_the_next_install_removes(self):
        self.assertEqual(self.interrupted(signal.SIGKILL), -signal.SIGKILL)
        self.assertEqual(len(list((self.target / 'updaters').glob('.staging.*'))), 1)
        self.assertEqual(self.install()[0], 0)
        self.assertEqual(list((self.target / 'updaters').glob('.staging.*')), [])

    def test_closed_tree_check_refuses_a_tampered_version(self):
        self.assertEqual(self.install()[0], 0)
        installed = (self.target / 'updater').resolve()
        (installed / 'main.py').chmod(0o664)
        code, events = self.install()
        self.assertNotEqual(code, 0)
        self.assertNotIn('deploy ingress-support', events)


class WithdrawTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        self.runtime = self.root / 'run/trachuan-ingress'
        self.runtime.mkdir(parents=True)
        (self.root / 'run').chmod(0o755)
        self.runtime.chmod(0o755)
        self.owner, self.group = os.getuid(), self.root.stat().st_gid
        self.lock = self.root / 'run/trachuan-deploy.lock'
        self.lock.write_bytes(b'')
        self.lock.chmod(0o600)

    def withdraw(self, environ=None):
        publish.ingress_withdraw(self.root, self.owner, self.group, environ={} if environ is None else environ)

    def test_needs_the_deploy_lock_and_reuses_an_inherited_one(self):
        (self.runtime / 'election.json').write_bytes(b'{}')
        holder = os.open(self.lock, os.O_RDWR)
        self.addCleanup(os.close, holder)
        fcntl.flock(holder, fcntl.LOCK_EX)
        with self.assertRaises(Busy):
            self.withdraw()
        self.assertTrue((self.runtime / 'election.json').exists())
        self.lock.chmod(0o644)
        for environ, message in (({}, '^unsafe deploy lock$'),
                                 ({'TRACHUAN_DEPLOY_LOCK_FD': str(holder)}, '^inherited descriptor is not the deploy lock$')):
            with self.subTest(environ=environ), self.assertRaisesRegex(ValueError, message):
                self.withdraw(environ)
        self.assertTrue((self.runtime / 'election.json').exists())
        self.lock.chmod(0o600)
        self.withdraw({'TRACHUAN_DEPLOY_LOCK_FD': str(holder)})
        self.assertFalse((self.runtime / 'election.json').exists())

    def test_unlinks_election_and_permit_and_allows_absence(self):
        for name in ('election.json', 'caddy-permit.json', 'caddy-start-owed', 'other'):
            (self.runtime / name).write_bytes(b'{}')
        self.withdraw()
        self.assertEqual(os.listdir(self.runtime), ['other'])
        self.withdraw()
        (self.runtime / 'other').unlink()
        self.runtime.rmdir()
        self.withdraw()

    def test_needs_the_holds_lock_and_a_safe_directory(self):
        (self.runtime / 'election.json').write_bytes(b'{}')
        root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        lock = deploy_ingress_lock.acquire(root_fd, self.owner, timeout=0)
        with mock.patch.object(publish, 'HOLDS_WAIT', 0), self.assertRaises(deploy_ingress_lock.Busy):
            self.withdraw()
        lock.release()
        self.assertTrue((self.runtime / 'election.json').exists())
        self.runtime.chmod(0o775)
        with self.assertRaises(ValueError):
            self.withdraw()
        self.assertTrue((self.runtime / 'election.json').exists())

    def test_cli_action_takes_no_path(self):
        for argv in (['ingress-withdraw', '/run/trachuan-ingress'], ['support-check', '/srv/trachuan/bundles'], ['tree']):
            with self.subTest(argv=argv):
                result = subprocess.run([sys.executable, '-I', '-B', str(HOST / 'updater/publish.py'), *argv],
                                        capture_output=True)
                self.assertEqual(result.returncode, 2)


class SupportCheckTest(HostFixture):
    def setUp(self):
        super().setUp()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.source = Path(temporary.name) / 'bundle/updater'
        (self.source / 'fixtures').mkdir(parents=True)
        for name, data in {**TINY, 'install-updater.sh': b'#!/bin/sh\n', 'trachuan-deploy': b'#!/bin/sh\n'}.items():
            (self.source / name).write_bytes(data)
        (self.source.parent / 'ingress-hold.py').write_bytes(HELPER_BYTES)
        self.bundles = {'a' * 64: bundle(), 'b' * 64: bundle(helper=b'other\n')}
        self.loaded = []
        self.write_state(active='a' * 64)
        lock = self.root / 'run/trachuan-deploy.lock'
        lock.write_bytes(b'')
        lock.chmod(0o600)
        runtime = self.root / 'run/trachuan-ingress'
        runtime.mkdir(mode=0o755)
        (runtime / 'election.json').write_bytes(b'{"election":1}\n')
        (self.state_dir / 'ingress-capability.json').write_bytes(selection().raw)

    def load(self, release):
        self.loaded.append(release)
        return self.bundles[release]

    def check(self, environ=None):
        publish.support_check(self.source, self.root, self.owner, self.group, environ=environ or {},
                              load_bundle=self.load)

    def snapshot(self):
        result = {}
        for path in sorted(self.root.rglob('*')):
            if path.is_symlink():
                result[str(path)] = ('link', os.readlink(path))
            elif path.is_file():
                result[str(path)] = ('file', path.read_bytes(), path.stat().st_mode)
            else:
                result[str(path)] = ('directory', path.stat().st_mode)
        return result

    def test_a_retained_release_passes_without_writing(self):
        before = self.snapshot()
        self.check()
        self.assertEqual(self.loaded, ['a' * 64])
        self.assertEqual(self.snapshot(), before)

    def test_a_bundle_that_is_not_retained_refuses_and_changes_nothing(self):
        before = self.snapshot()
        for name, data in (('ingress-hold.py', HELPER_BYTES + b'\n'), ('updater/deploy_alpha.py', b'A = 3\n'),
                           ('updater/deploy_extra.py', b'')):
            with self.subTest(name=name):
                path = self.source.parent / name
                original = path.read_bytes() if path.exists() else None
                path.write_bytes(data)
                with self.assertRaises(NotRetained):
                    self.check()
                if original is None:
                    path.unlink()
                else:
                    path.write_bytes(original)
                self.assertEqual(self.snapshot(), before)
        self.check()

    def test_the_journal_status_fixes_the_release_like_ingress_support(self):
        self.write_state(active='a' * 64, journal=self.journal('started', target='b' * 64))
        with self.assertRaises(SupportRefused):
            self.check()
        self.assertEqual(self.loaded, ['b' * 64])
        self.write_state(active='b' * 64, journal=self.journal('recovering', target='b' * 64))
        self.loaded.clear()
        self.check()
        self.assertEqual(self.loaded, ['a' * 64])
        self.write_state(active='b' * 64, journal=self.journal('stopped', target='b' * 64))
        self.loaded.clear()
        self.check()
        self.assertEqual(self.loaded, ['b' * 64, 'a' * 64])

    def test_absent_state_passes_without_loading_a_bundle(self):
        (self.deploy_dir / 'state.json').unlink()
        (self.source.parent / 'ingress-hold.py').write_bytes(b'changed\n')
        self.check()
        self.assertEqual(self.loaded, [])

    def test_invalid_state_or_a_busy_deploy_lock_fails_before_loading(self):
        fd = os.open(self.root / 'run/trachuan-deploy.lock', os.O_RDWR)
        self.addCleanup(os.close, fd)
        fcntl.flock(fd, fcntl.LOCK_EX)
        with self.assertRaises(Busy):
            self.check()
        self.check(environ={'TRACHUAN_DEPLOY_LOCK_FD': str(fd)})
        fcntl.flock(fd, fcntl.LOCK_UN)
        self.loaded.clear()
        (self.deploy_dir / 'state.json').write_bytes(b'{}')
        with self.assertRaises(ValueError) as caught:
            self.check()
        self.assertNotIsInstance(caught.exception, SupportRefused)
        self.assertEqual(self.loaded, [])

    def test_retained_bundles_verify_under_the_candidate_policy(self):
        candidate_policy = self.source.parent / 'deploy-policy.json'
        candidate_policy.write_bytes((HOST / 'deploy-policy.json').read_bytes())
        with mock.patch.object(publish, 'candidate_bundles', return_value=self.load) as bundles:
            publish.support_check(self.source, self.root, self.owner, self.group, environ={})
        bundles.assert_called_once_with(self.root, candidate_policy, self.owner)
        self.assertEqual(self.loaded, ['a' * 64])
        with mock.patch('updater.deploy_store.Store') as store:
            load = publish.candidate_bundles(self.root, candidate_policy, self.owner)
            store.assert_not_called()
            store.return_value.directory = self.root / 'artifacts'
            for name in ('a' * 64, 'b' * 64):
                (self.root / 'artifacts' / name).mkdir(parents=True)
            store.return_value.load.return_value.files = {'name': b'data'}
            self.assertEqual(load('a' * 64), {'name': b'data'})
            load('b' * 64)
        self.assertEqual(store.call_count, 1)
        paths, rules, _ = store.call_args[0]
        self.assertEqual((paths.root, rules), (self.root, policy(HOST / 'deploy-policy.json')))
        self.assertEqual([call[0] for call in store.return_value.load.call_args_list], [('a' * 64,), ('b' * 64,)])

    def test_an_untrusted_candidate_policy_refuses_in_the_check_before_any_change(self):
        candidate = self.source.parent / 'deploy-policy.json'
        link = self.source.parent / 'linked-policy.json'
        link.symlink_to(HOST / 'deploy-policy.json')
        for name, prepare in (('writable', lambda: (candidate.write_bytes((HOST / 'deploy-policy.json').read_bytes()),
                                                    candidate.chmod(0o666))),
                              ('link', lambda: (candidate.unlink(missing_ok=True), candidate.symlink_to(link)))):
            with self.subTest(name=name):
                candidate.unlink(missing_ok=True)
                prepare()
                before = self.snapshot()
                with self.assertRaisesRegex(ValueError, 'unsafe candidate policy'):
                    publish.support_check(self.source, self.root, self.owner, self.group, environ={})
                self.assertEqual(self.snapshot(), before)

    def test_a_fresh_host_never_checks_the_candidate_policy_owner(self):
        (self.deploy_dir / 'state.json').unlink()
        candidate = self.source.parent / 'deploy-policy.json'
        candidate.write_bytes(b'{}')
        candidate.chmod(0o666)
        publish.support_check(self.source, self.root, self.owner, self.group, environ={})

    def test_cli_refusal_prints_the_install_message(self):
        for error, message in ((NotRetained('no match'), 'install: bundle is not a retained release'),
                               (SupportRefused('attempt record without state'),
                                'install: support check failed: attempt record without state'),
                               (Busy('deploy lock busy'), 'install: support check failed: deploy lock busy'),
                               (OSError('disk'), 'install: support check failed: disk')):
            with self.subTest(error=error), mock.patch.object(sys, 'argv', ['publish.py', 'support-check']), \
                    mock.patch.object(publish, 'support_check', side_effect=error) as check, \
                    self.assertRaises(SystemExit) as caught:
                publish.main()
            self.assertEqual(caught.exception.code, message)
            self.assertEqual(check.call_args[0], (Path(publish.__file__).resolve().parent,))


if __name__ == '__main__':
    unittest.main()
