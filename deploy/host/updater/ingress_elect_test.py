import fcntl
import hashlib
import os
import stat
from types import MappingProxyType
import unittest
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_deploy_lock as deploy_lock
from . import deploy_ingress_elect as elect
from . import deploy_ingress_projection as projection
from .deploy_contract import ContractError, Selection
from .deploy_ingress_lock import acquire
from .ingress_host_fixture import HELPER_BYTES, TINY, HostFixture
from .ingress_projection_test import selection
from .ingress_support_test import Contracts


BOOT = '0123456789abcdef0123456789abcdef'
ENABLED = Selection(MappingProxyType({'ingress_recovery_v1': (15, 15)}))


class ElectFixture(HostFixture):
    def setUp(self):
        super().setUp()
        self.runtime = self.root / 'run/trachuan-ingress'
        self.projection = self.state_dir / 'ingress-capability.json'
        self.contracts = Contracts(Selection.of({}))
        self.environ = {}
        self.boot = lambda: BOOT
        self.write_state()

    def run_elect(self, **kwargs):
        return elect.elect(self.root_fd, self.root, self.version, owner=self.owner, group=self.group, environ=self.environ,
                           contracts=self.contracts, boot=self.boot, **kwargs)

    def seed(self, mode='legacy', helper=None, updater=None, raw=None, selection_hash='e' * 64, floor=None):
        value = selection(mode=mode, helper=helper or hashlib.sha256(HELPER_BYTES).hexdigest(), updater=updater or self.version,
                          floor=floor or ('0' if mode == 'legacy' else '15')).value()
        value['selection'] = selection_hash
        data = raw if raw is not None else codec.build('CapabilitySelection', value).raw
        self.projection.write_bytes(data)
        self.projection.chmod(0o644)
        return data

    def stale_runtime(self):
        self.runtime.mkdir(mode=0o755, exist_ok=True)
        self.runtime.chmod(0o755)
        for name in ('election.json', 'caddy-permit.json', 'caddy-start-owed'):
            (self.runtime / name).write_bytes(b'{}\n')

    def assert_closed(self, reason):
        self.assertEqual(self.run_elect(), ('closed', reason))
        if self.runtime.exists():
            self.assertEqual(os.listdir(self.runtime), [])


class ElectTest(ElectFixture):
    def test_legacy_projection_elects_bound_to_exact_bytes(self):
        data = self.seed(raw=self.seed().replace(b',', b', '))
        self.assertEqual(self.run_elect(), ('elected', 'legacy'))
        record = codec.decode('BootElection', (self.runtime / 'election.json').read_bytes())
        self.assertEqual(record.value(), dict(version=1, boot=BOOT, projection=hashlib.sha256(data).hexdigest(), mode='legacy'))
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)
        self.assertEqual((self.runtime / 'election.json').stat().st_mode & 0o777, 0o644)
        self.assertEqual(os.listdir(self.runtime), ['election.json'])

    def test_only_an_owing_legacy_election_records_an_owed_start(self):
        self.seed()
        self.assertEqual(self.run_elect(owe=True), ('elected', 'legacy'))
        owed = self.runtime / 'caddy-start-owed'
        published = (self.runtime / 'election.json').read_bytes()
        self.assertEqual(owed.read_bytes(), hashlib.sha256(published).hexdigest().encode() + b'\n')
        self.assertEqual(owed.stat().st_mode & 0o777, 0o600)
        owed.unlink()
        self.seed(mode='enabled', selection_hash=codec.digest(ENABLED.receipt()))
        self.contracts = Contracts(ENABLED)
        self.assertEqual(self.run_elect(owe=True), ('elected', 'enabled'))
        self.assertEqual(os.listdir(self.runtime), ['election.json'])

    def test_permit_survives_only_a_same_projection_election(self):
        data = self.seed()
        self.assertEqual(self.run_elect(), ('elected', 'legacy'))
        (self.runtime / 'caddy-permit.json').write_bytes(b'{}\n')
        self.assertEqual(self.run_elect(), ('elected', 'legacy'))
        self.assertTrue((self.runtime / 'caddy-permit.json').exists())
        stale = codec.build('BootElection', dict(version=1, boot=BOOT, projection='f' * 64, mode='legacy'))
        for previous in (stale.raw, b'{broken'):
            with self.subTest(previous=previous):
                (self.runtime / 'election.json').write_bytes(previous)
                (self.runtime / 'caddy-permit.json').write_bytes(b'{}\n')
                self.seed(raw=data)
                self.assertEqual(self.run_elect(), ('elected', 'legacy'))
                self.assertEqual(os.listdir(self.runtime), ['election.json'])
        (self.runtime / 'election.json').unlink()
        (self.runtime / 'caddy-permit.json').write_bytes(b'{}\n')
        self.assertEqual(self.run_elect(), ('elected', 'legacy'))
        self.assertEqual(os.listdir(self.runtime), ['election.json'])

    def test_no_projection_completes_closed(self):
        self.stale_runtime()
        self.assert_closed('projection absent')
        self.runtime.rmdir()
        self.assert_closed('projection absent')
        self.assertFalse(self.runtime.exists())

    def test_absent_state_publishes_nothing(self):
        self.seed()
        self.stale_runtime()
        (self.deploy_dir / 'state.json').unlink()
        self.assert_closed('state absent')

    def test_blocked_and_invalid_inputs_complete_closed(self):
        for label, prepare, reason in (
                ('blocked', lambda: self.seed(mode='blocked'), 'projection blocked'),
                ('malformed', lambda: self.seed(raw=b'{"version":1}\n'), 'projection invalid'),
                ('state', lambda: (self.seed(), (self.deploy_dir / 'state.json').write_bytes(b'{')), 'state invalid'),
                ('history', lambda: (self.seed(), setattr(self, 'contracts', Contracts(ContractError('x')))), 'history invalid')):
            with self.subTest(label):
                self.setUp()
                prepare()
                self.stale_runtime()
                self.assert_closed(reason)

    def test_history_must_agree_with_the_mode(self):
        self.seed()
        self.contracts = Contracts(ENABLED)
        self.assert_closed('history mismatch')
        digest = codec.digest(ENABLED.receipt())
        self.seed(mode='enabled', selection_hash=digest)
        self.contracts = Contracts(Selection.of({}))
        self.assert_closed('history mismatch')
        self.contracts = Contracts(ENABLED)
        self.assertEqual(self.run_elect(), ('elected', 'enabled'))
        self.seed(mode='enabled', selection_hash='f' * 64)
        self.assert_closed('history mismatch')

    def test_support_digests_must_match(self):
        cases = (
            ('helper digest', lambda: self.seed(helper='f' * 64)),
            ('updater digest', lambda: self.seed(updater='f' * 64)),
            ('helper bytes', lambda: (self.seed(), self.install_helper(b'replaced\n'))),
            ('tree bytes', lambda: (self.seed(), (self.tree_dir() / 'deploy_alpha.py').write_bytes(b'A = 9\n'))),
            ('pointer moved', lambda: (self.seed(), self.point(self.install_tree(dict(TINY, **{'main.py': b'x\n'}), pointer=False)))),
            ('helper mode', lambda: (self.seed(), (self.libexec / 'ingress-hold.py').chmod(0o644))),
            ('tree mode', lambda: (self.seed(), (self.tree_dir() / 'main.py').chmod(0o664))),
            ('ancestor mode', lambda: (self.seed(), (self.root / 'usr/local/libexec').chmod(0o777))),
            ('helper symlink', lambda: (self.seed(), self.symlinked(self.libexec / 'ingress-hold.py'))),
        )
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                prepare()
                self.stale_runtime()
                self.assertEqual(self.run_elect()[0], 'closed')
                self.assertEqual(os.listdir(self.runtime), [])
        self.setUp()
        self.seed()
        self.assertEqual(elect.elect(self.root_fd, self.root, self.version, owner=self.owner, group=self.group + 1,
                                     environ={}, contracts=self.contracts, boot=lambda: BOOT)[0], 'closed')

    def symlinked(self, path):
        real = path.with_name('real-helper')
        path.rename(real)
        path.symlink_to(real)

    def test_undecidable_outcomes_withdraw_election_and_permit(self):
        def boom():
            raise OSError('boot identity unreadable')
        cases = (('boot', lambda: setattr(self, 'boot', boom)),
                 ('history oserror', lambda: setattr(self, 'contracts', Contracts(OSError('receipt read failed')))),
                 ('identity encoding', lambda: mock.patch.object(elect, 'valid', side_effect=UnicodeEncodeError(
                     'ascii', 'x', 0, 1, 'bad')).start()))
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                self.seed()
                self.stale_runtime()
                prepare()
                self.addCleanup(mock.patch.stopall)
                outcome, reason = self.run_elect()
                mock.patch.stopall()
                self.assertEqual(outcome, 'closed')
                self.assertTrue(reason.startswith('history invalid' if label == 'history oserror' else 'undecided'))
                self.assertEqual(os.listdir(self.runtime), [])

    def test_unsafe_runtime_directory_fails_the_initializer(self):
        self.seed()
        self.runtime.mkdir(mode=0o755)
        self.runtime.chmod(0o775)
        with self.assertRaises(projection.RuntimeUnsafe):
            self.run_elect()
        self.assertEqual(os.listdir(self.runtime), [])
        self.runtime.rmdir()
        self.runtime.symlink_to(self.root / 'run')
        with self.assertRaises(projection.RuntimeUnsafe):
            self.run_elect()
        self.assertFalse((self.root / 'run/election.json').exists())

    def test_an_unsafe_runtime_directory_fails_before_any_decision_or_holds_lock(self):
        for label in ('holds lock absent', 'holds lock busy'):
            with self.subTest(label):
                self.setUp()
                holds = self.root / 'run/trachuan-holds.lock'
                self.seed()
                self.runtime.mkdir(mode=0o755)
                self.runtime.chmod(0o775)
                if label == 'holds lock busy':
                    self.addCleanup(acquire(self.root_fd, self.owner, timeout=0).release)
                with mock.patch.object(elect, 'HOLDS_WAIT', 0), \
                        mock.patch.object(elect, '_decide', side_effect=AssertionError('decided')), \
                        self.assertRaises(projection.RuntimeUnsafe):
                    self.run_elect()
                self.assertEqual(holds.exists(), label == 'holds lock busy')

    def test_a_crash_before_the_runtime_mode_is_set_converges_on_the_next_election(self):
        self.seed()
        real = os.fchmod

        def crash(fd, mode):
            if stat.S_ISDIR(os.fstat(fd).st_mode):
                raise KeyboardInterrupt()
            return real(fd, mode)
        with mock.patch.object(projection.os, 'fchmod', side_effect=crash), self.assertRaises(KeyboardInterrupt):
            self.run_elect(owe=True)
        self.assertEqual((self.runtime.stat().st_mode & 0o777, os.listdir(self.runtime)), (0o700, []))
        self.assertEqual(self.run_elect(owe=True), ('elected', 'legacy'))
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)
        self.assertEqual(sorted(os.listdir(self.runtime)), ['caddy-start-owed', 'election.json'])

    def test_boot_identity_comes_from_the_kernel(self):
        path = self.root / 'proc/sys/kernel/random/boot_id'
        path.parent.mkdir(parents=True)
        path.write_text('01234567-89ab-cdef-0123-456789abcdef\n')
        self.assertEqual(elect.boot_id(self.root), BOOT)
        for bad in ('', 'xyz\n', BOOT + '\n'):
            path.write_text(bad)
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                elect.boot_id(self.root)


class ElectLockTest(ElectFixture):
    def deploy_lock(self):
        path = self.root / 'run/trachuan-deploy.lock'
        fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o600)
        os.chmod(path, 0o600)
        self.addCleanup(os.close, fd)
        return fd

    def test_busy_lock_fails_without_withdrawing_and_inherited_lock_is_reused(self):
        self.seed()
        self.assertEqual(self.run_elect(), ('elected', 'legacy'))
        (self.runtime / 'caddy-permit.json').write_bytes(b'{}\n')
        before = (self.runtime / 'election.json').read_bytes()
        fd = self.deploy_lock()
        fcntl.flock(fd, fcntl.LOCK_EX)
        with self.assertRaises(deploy_lock.Busy):
            self.run_elect()
        self.assertEqual((self.runtime / 'election.json').read_bytes(), before)
        self.assertTrue((self.runtime / 'caddy-permit.json').exists())
        self.environ = {deploy_lock.ENV: str(fd)}
        self.assertEqual(self.run_elect(), ('elected', 'legacy'))

    def test_an_unusable_deploy_lock_fails_without_withdrawing(self):
        self.seed()
        self.assertEqual(self.run_elect(owe=True), ('elected', 'legacy'))
        (self.runtime / 'caddy-permit.json').write_bytes(b'{}\n')
        before = {name: (self.runtime / name).read_bytes() for name in os.listdir(self.runtime)}
        path = self.root / 'run/trachuan-deploy.lock'
        path.chmod(0o644)
        fd = os.open(path, os.O_RDWR)
        self.addCleanup(os.close, fd)
        for environ in ({}, {deploy_lock.ENV: str(fd)}, {deploy_lock.ENV: 'x'}):
            with self.subTest(environ=environ):
                self.environ = environ
                with self.assertRaises(deploy_lock.DeployLockError):
                    self.run_elect(owe=True)
                self.assertEqual({name: (self.runtime / name).read_bytes() for name in os.listdir(self.runtime)}, before)

    def lock_probe(self, seen):
        real = elect.acquire

        def acquire(*args, **kwargs):
            fd = self.deploy_lock()
            try:
                fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
                fcntl.flock(fd, fcntl.LOCK_UN)
                seen.append('free')
            except BlockingIOError:
                seen.append('busy')
            return real(*args, **kwargs)
        return mock.patch.object(elect, 'acquire', side_effect=acquire)

    def test_the_deploy_lock_is_held_from_the_decision_through_the_write(self):
        self.seed()
        seen = []
        with self.lock_probe(seen):
            self.assertEqual(self.run_elect(owe=True), ('elected', 'legacy'))
        self.assertEqual(seen, ['busy'])
        value = codec.decode('BootElection', (self.runtime / 'election.json').read_bytes()).value()
        self.assertEqual(value['projection'], hashlib.sha256(self.projection.read_bytes()).hexdigest())
        self.projection.unlink()
        seen.clear()
        with self.lock_probe(seen):
            self.assertEqual(self.run_elect(owe=True), ('closed', 'projection absent'))
        self.assertEqual(seen, ['busy'])
        self.assertEqual(os.listdir(self.runtime), [])

if __name__ == '__main__':
    unittest.main()
