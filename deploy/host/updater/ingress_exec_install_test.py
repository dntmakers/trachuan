import errno
import hashlib
from pathlib import Path
import tempfile
import unittest

from .deploy_host import Host
from .deploy_ingress_exec_adapter import HostServices
from .deploy_ingress_exec_services import Foreign
from .deploy_io import CommandError
from .deploy_store import Candidate, Paths


MANIFEST, BUNDLE = 'a' * 64, 'b' * 64
CONTRACTS = b'{"baselines":{},"enable":[],"version":1}\n'
CLOSED = ('install-closed.sh', 'install-steps.sh')
LOCKED = dict(timeout=900, pass_fds=(7,), env={'TRACHUAN_DEPLOY_LOCK_FD': '7'})


class Runner:
    def __init__(self):
        self.calls, self.kwargs, self.answers = [], [], {}

    def __call__(self, args, **kwargs):
        argv = tuple(args)
        self.calls.append(argv)
        self.kwargs.append(kwargs)
        answer = self.answers.get(argv)
        if answer is None:
            raise AssertionError('unexpected command %r' % (argv,))
        if isinstance(answer, BaseException):
            raise answer
        return answer


class Store:
    def __init__(self, candidate, directory, error=None):
        self.candidate, self.directory, self.error, self.calls = candidate, directory, error, []

    def load(self, hash_value):
        self.calls.append(('load', hash_value))
        if self.error is not None:
            raise self.error
        return self.candidate

    def unpack(self, candidate):
        self.calls.append(('unpack', candidate.hash))
        return self.directory


class HostInstallClosedTest(unittest.TestCase):
    def setUp(self):
        self.runner = Runner()
        self.host = Host(Paths(Path('/nonexistent')), runner=self.runner)
        self.directory = Path('/srv/trachuan/bundles') / BUNDLE
        self.argv = ('bash', str(self.directory / 'install-closed.sh'), str(self.directory))

    def test_runs_the_bundle_closed_installer_with_the_inherited_deploy_lock(self):
        self.runner.answers[self.argv] = b''
        self.host.deploy_lock_fd = 7
        self.assertIsNone(self.host.install_closed(self.directory))
        self.assertEqual(self.runner.calls, [self.argv])
        self.assertEqual(self.runner.kwargs, [LOCKED])

    def test_refuses_without_the_inherited_deploy_lock(self):
        with self.assertRaises(ValueError) as caught:
            self.host.install_closed(self.directory)
        self.assertNotIsInstance(caught.exception, Foreign)
        self.assertEqual(self.runner.calls, [])


class ClosedInstallEffectTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        paths = Paths(root)
        paths.trusted_owner = root.stat().st_uid
        paths.state.mkdir(parents=True)
        (paths.state / 'contracts.json').write_bytes(CONTRACTS)
        (paths.state / 'contracts.json').chmod(0o600)
        self.runner = Runner()
        self.host = Host(paths, runner=self.runner)
        self.host.deploy_lock_fd = 7
        self.candidate = Candidate(MANIFEST, dict(sequence=120, host_bundle=dict(sha256=BUNDLE, size=1)), root,
                                   dict.fromkeys(CLOSED, b'#!/usr/bin/env bash\n'))
        self.directory = paths.bundles / BUNDLE
        self.store = Store(self.candidate, self.directory)
        self.services = HostServices(self.host, self.store, None)
        self.closed = ('bash', str(self.directory / 'install-closed.sh'), str(self.directory))
        self.spent = []

    def spend(self):
        self.spent.append((len(self.runner.calls), tuple(self.store.calls)))

    def gate(self, **change):
        contracts = dict(sha256=hashlib.sha256(CONTRACTS).hexdigest(), bytes=len(CONTRACTS))
        return dict(dict(manifest=MANIFEST, bundle=BUNDLE, contracts=contracts, floor='101'), **change)

    def failing(self, error):
        self.services.store = Store(self.candidate, self.directory, error)
        return self.services.store

    def test_install_runs_only_the_closed_installer_of_the_gate_release(self):
        self.runner.answers[self.closed] = b''
        self.assertIsNone(self.services.install(self.gate(), self.spend))
        self.assertEqual(self.store.calls, [('load', MANIFEST), ('unpack', MANIFEST)])
        self.assertEqual(self.runner.calls, [self.closed])
        self.assertEqual(self.runner.kwargs, [LOCKED])

    def test_install_spends_once_after_the_load_and_before_the_installer_runs(self):
        self.runner.answers[self.closed] = b''
        self.services.install(self.gate(), self.spend)
        self.assertEqual(self.spent, [(0, (('load', MANIFEST), ('unpack', MANIFEST)))])
        self.assertEqual(self.runner.calls, [self.closed])

    def test_install_spends_nothing_when_the_release_checks_or_load_fail(self):
        for error in (FileNotFoundError(errno.ENOENT, 'missing'), ValueError('bundle hash mismatch'),
                      CommandError('command failed', returncode=1), CommandError('command timed out', reason='timeout'),
                      PermissionError(errno.EACCES, 'denied'), OSError(errno.EIO, 'input/output error')):
            with self.subTest(error=error):
                self.failing(error)
                with self.assertRaises((Foreign, type(error))):
                    self.services.install(self.gate(), self.spend)
        self.services.store = self.store
        for gate in (self.gate(bundle='c' * 64), self.gate(floor='999')):
            with self.assertRaises(Foreign):
                self.services.install(gate, self.spend)
        self.candidate.files = {}
        with self.assertRaises(Foreign):
            self.services.install(self.gate(), self.spend)
        self.assertEqual((self.spent, self.runner.calls), ([], []))

    def test_install_refuses_a_release_that_differs_from_the_gate(self):
        for gate in (self.gate(bundle='c' * 64), self.gate(floor='999')):
            self.store.calls.clear()
            with self.assertRaises(Foreign):
                self.services.install(gate, self.spend)
            self.assertEqual(self.store.calls, [('load', MANIFEST)])
        self.assertEqual(self.runner.calls, [])

    def test_a_missing_or_unverified_retained_release_is_foreign(self):
        for error in (FileNotFoundError(errno.ENOENT, 'missing'), NotADirectoryError(errno.ENOTDIR, 'not a directory'),
                      IsADirectoryError(errno.EISDIR, 'is a directory'), ValueError('bundle hash mismatch'), ValueError('retained manifest hash mismatch'),
                      CommandError('command failed', returncode=1)):
            with self.subTest(error=error):
                store = self.failing(error)
                with self.assertRaises(Foreign):
                    self.services.install(self.gate(), self.spend)
                self.assertEqual(store.calls, [('load', MANIFEST)])
        self.assertEqual(self.runner.calls, [])

    def test_load_failures_without_a_verdict_stay_transient(self):
        for error in (CommandError('command timed out', reason='timeout'), CommandError('command failed'),
                      CommandError('command failed', returncode=-9), PermissionError(errno.EACCES, 'denied'),
                      OSError(errno.EIO, 'input/output error')):
            with self.subTest(error=error):
                self.failing(error)
                with self.assertRaises(type(error)) as caught:
                    self.services.install(self.gate(), self.spend)
                self.assertNotIsInstance(caught.exception, Foreign)
        self.assertEqual(self.runner.calls, [])

    def test_a_release_without_the_closed_installer_is_foreign(self):
        for name in CLOSED:
            with self.subTest(name=name):
                self.store.calls.clear()
                self.candidate.files = {other: b'' for other in CLOSED if other != name}
                with self.assertRaises(Foreign):
                    self.services.install(self.gate(), self.spend)
                self.assertEqual(self.store.calls, [('load', MANIFEST)])
        self.assertEqual(self.runner.calls, [])

    def test_install_without_the_deploy_lock_is_transient(self):
        self.host.deploy_lock_fd = None
        with self.assertRaises(ValueError) as caught:
            self.services.install(self.gate(), self.spend)
        self.assertNotIsInstance(caught.exception, Foreign)
        self.assertEqual(self.runner.calls, [])

    def test_installer_failure_is_transient(self):
        self.runner.answers[self.closed] = CommandError('failed', returncode=1)
        with self.assertRaises(CommandError):
            self.services.install(self.gate(), self.spend)
        self.assertEqual(self.runner.calls, [self.closed])

    def test_installer_exit_65_is_foreign(self):
        self.runner.answers[self.closed] = CommandError('failed', returncode=65)
        with self.assertRaises(Foreign):
            self.services.install(self.gate(), self.spend)
        self.assertEqual(self.runner.calls, [self.closed])

    def test_other_installer_failures_stay_transient(self):
        for error in (CommandError('failed', returncode=64), CommandError('failed', returncode=66),
                      CommandError('failed', returncode=2), CommandError('failed', returncode=127),
                      CommandError('failed', returncode=-9), CommandError('command timed out', reason='timeout'),
                      CommandError('failed')):
            with self.subTest(error=error):
                self.runner.answers[self.closed] = error
                with self.assertRaises(CommandError) as caught:
                    self.services.install(self.gate(), self.spend)
                self.assertNotIsInstance(caught.exception, Foreign)
        self.assertEqual(len(self.runner.calls), 7)


if __name__ == '__main__':
    unittest.main()
