import fcntl
import os
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_deploy_lock as deploy_lock
from . import deploy_ingress_support as support
from .deploy_contract import ContractError
from .ingress_host_fixture import HELPER_BYTES, NEVER, TINY, HostFixture
from .ingress_projection_test import selection


A, B, C = 'a' * 64, 'b' * 64, 'c' * 64
ENABLED = dict(version=1, enable=['ingress_recovery_v1'], baselines={'ingress_recovery_v1': {'reader_floor': 15, 'producer_floor': 15}})


class Contracts:
    def __init__(self, result):
        self.result = result

    def for_run(self, state):
        if isinstance(self.result, Exception):
            raise self.result
        return self.result


def bundle(helper=HELPER_BYTES, files=TINY):
    result = {'updater/' + name: data for name, data in files.items()}
    result.update({'ingress-hold.py': helper, 'install.sh': b'#!/bin/sh\n'})
    return result


class SupportFixture(HostFixture):
    def setUp(self):
        super().setUp()
        self.bundles = {A: bundle(), B: bundle(), C: bundle()}
        self.receipt = None
        self.environ = {}
        self.projection = self.state_dir / 'ingress-capability.json'
        self.runtime = self.root / 'run/trachuan-ingress'
        self.loaded = []

    def load(self, manifest):
        self.loaded.append(manifest)
        value = self.bundles[manifest]
        if isinstance(value, Exception):
            raise value
        return value

    def refresh(self):
        return support.refresh(self.root_fd, self.root, self.version, owner=self.owner, group=self.group,
                               environ=self.environ, load_bundle=self.load, receipt=self.read_receipt)

    def read_receipt(self):
        if isinstance(self.receipt, Exception):
            raise self.receipt
        return self.receipt

    def seed_projection(self, record):
        self.projection.write_bytes(record.raw)
        self.projection.chmod(0o644)

    def seed_election(self):
        self.runtime.mkdir(mode=0o755)
        self.runtime.chmod(0o755)
        for name in ('election.json', 'caddy-permit.json'):
            (self.runtime / name).write_bytes(b'{}\n')

    def current(self):
        return codec.decode('CapabilitySelection', self.projection.read_bytes()).value()


class BranchTest(SupportFixture):
    def test_state_absent_validates_support_and_writes_nothing(self):
        self.assertEqual(self.refresh(), 'absent')
        self.assertFalse(self.projection.exists())
        old = selection(mode='enabled', floor='9')
        self.seed_projection(old)
        self.assertEqual(self.refresh(), 'absent')
        self.assertEqual(self.projection.read_bytes(), old.raw)
        self.assertEqual(self.loaded, [])
        (self.libexec / 'ingress-hold.py').chmod(0o775)
        with self.assertRaises(ValueError):
            self.refresh()

    def test_existing_projection_gets_new_support_digests_and_keeps_policy(self):
        for mode, floor in (('legacy', '0'), ('blocked', '15'), ('enabled', '15')):
            with self.subTest(mode=mode):
                self.write_state(active=A)
                self.seed_projection(selection(mode=mode, manifest=C, floor=floor))
                if not self.runtime.exists():
                    self.seed_election()
                self.assertEqual(self.refresh(), 'updated')
                value = self.current()
                self.assertEqual((value['mode'], value['selection'], value['floor']), (mode, 'e' * 64, floor))
                self.assertEqual((value['manifest'], value['updater']), (C if mode == 'blocked' else A, self.version))
                self.assertEqual(value['helper'], codec.hashlib.sha256(HELPER_BYTES).hexdigest())
                self.assertEqual(os.listdir(self.runtime), [])
                self.assertEqual(self.refresh(), 'unchanged')

    def test_unchanged_projection_keeps_the_election(self):
        self.write_state(active=A)
        self.seed_projection(selection(manifest=C))
        self.refresh()
        self.seed_election()
        before = self.projection.stat().st_ino
        self.assertEqual(self.refresh(), 'unchanged')
        self.assertEqual(sorted(os.listdir(self.runtime)), ['caddy-permit.json', 'election.json'])
        self.assertEqual(self.projection.stat().st_ino, before)

    def test_never_enabled_history_seeds_legacy(self):
        receipt = dict(version=1, enable=['serving_state_v1'],
                       baselines={'serving_state_v1': {'reader_floor': 13, 'producer_floor': 14}})
        for label, result, expected in (('no receipt', None, NEVER), ('other contracts', receipt, receipt)):
            with self.subTest(label):
                if self.projection.exists():
                    self.projection.unlink()
                self.write_state(active=A, floor=14)
                self.receipt = result
                self.assertEqual(self.refresh(), 'seeded')
                value = self.current()
                self.assertEqual((value['mode'], value['manifest'], value['floor']), ('legacy', A, '14'))
                self.assertEqual(value['selection'], codec.digest(expected))
                self.assertEqual(value['updater'], self.version)

    def test_missing_projection_without_never_enabled_history_fails_closed(self):
        self.write_state(active=A)
        enabled = ENABLED
        for result in (ContractError('receipt disagrees'), enabled):
            with self.subTest(result=result):
                self.receipt = result
                with self.assertRaises(ValueError):
                    self.refresh()
                self.assertFalse(self.projection.exists())

    def test_support_needs_the_pointer_to_name_this_version(self):
        self.write_state(active=A)
        self.point(self.install_tree(dict(TINY, **{'main.py': b'other\n'}), pointer=False))
        with self.assertRaisesRegex(ValueError, 'pointer'):
            self.refresh()
        self.assertFalse(self.projection.exists())

    def test_symlinked_state_parent_is_not_absent(self):
        real = self.root / 'elsewhere'
        self.deploy_dir.rename(real)
        self.deploy_dir.symlink_to(real)
        with self.assertRaises(ValueError):
            self.refresh()
        self.deploy_dir.unlink()
        real.rename(self.deploy_dir)
        state = self.deploy_dir / 'state.json'
        self.write_state(active=A)
        state.rename(self.deploy_dir / 'real-state.json')
        state.symlink_to(self.deploy_dir / 'real-state.json')
        with self.assertRaises(ValueError):
            self.refresh()
        state.unlink()
        self.assertEqual(self.refresh(), 'absent')

    def test_corrupt_inputs_write_nothing(self):
        self.write_state(active=A)
        self.projection.write_bytes(b'{"version":1}\n')
        self.projection.chmod(0o644)
        with self.assertRaises(ValueError):
            self.refresh()
        self.assertEqual(self.projection.read_bytes(), b'{"version":1}\n')
        self.projection.unlink()
        (self.deploy_dir / 'state.json').write_bytes(b'{broken')
        with self.assertRaises(ValueError):
            self.refresh()
        self.assertFalse(self.projection.exists())


class ManifestRuleTest(SupportFixture):
    def bound(self, journal, active=A):
        if self.projection.exists():
            self.projection.unlink()
        self.write_state(journal=journal, active=active)
        self.loaded.clear()
        self.refresh()
        return self.current()['manifest']

    def test_started_binds_the_target_and_recovering_the_previous(self):
        self.assertEqual(self.bound(self.journal('started', target=B, previous=C)), B)
        self.assertEqual(self.loaded, [B])
        self.assertEqual(self.bound(self.journal('recovering', target=B, previous=C)), C)
        self.assertEqual(self.loaded, [C])

    def test_other_statuses_take_the_first_matching_release(self):
        for status in ('stopped', 'activated', 'rolled_back'):
            with self.subTest(status=status):
                journal = self.journal(status, target=B, previous=C)
                self.assertEqual(self.bound(journal), A)
                self.assertEqual(self.loaded, [A])
                self.bundles[A] = bundle(helper=b'old helper')
                self.assertEqual(self.bound(journal), B)
                self.assertEqual(self.loaded, [A, B])
                self.bundles[B] = bundle(files=dict(TINY, **{'main.py': b'other\n'}))
                self.assertEqual(self.bound(journal), C)
                self.bundles[C] = bundle(files=dict(TINY, **{'deploy_gamma.py': b'g\n'}))
                with self.assertRaises(ValueError):
                    self.bound(journal)
                self.bundles[A] = self.bundles[B] = self.bundles[C] = bundle()
        self.assertEqual(self.bound(None), A)
        self.bundles[A] = bundle(helper=b'old helper')
        with self.assertRaises(ValueError):
            self.bound(None)

    def test_byte_check_fails_closed(self):
        for status, release in (('started', B), ('recovering', C)):
            with self.subTest(status=status):
                self.bundles[release] = bundle(helper=b'other')
                with self.assertRaises(ValueError):
                    self.bound(self.journal(status, target=B, previous=C))
                self.assertFalse(self.projection.exists())
                self.bundles[release] = bundle()
        self.bundles[A] = OSError('retained bundle unreadable')
        with self.assertRaises(OSError):
            self.bound(None)
        self.assertFalse(self.projection.exists())


class LockTest(SupportFixture):
    def lock_path(self):
        path = self.root / 'run/trachuan-deploy.lock'
        fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o600)
        os.chmod(path, 0o600)
        self.addCleanup(os.close, fd)
        return fd

    def test_foreign_holder_fails_busy_and_writes_nothing(self):
        self.write_state(active=A)
        fcntl.flock(self.lock_path(), fcntl.LOCK_EX)
        with self.assertRaises(deploy_lock.Busy):
            self.refresh()
        self.assertFalse(self.projection.exists())

    def test_inherited_lock_is_reused(self):
        self.write_state(active=A)
        fd = self.lock_path()
        fcntl.flock(fd, fcntl.LOCK_EX)
        self.environ = {deploy_lock.ENV: str(fd)}
        self.assertEqual(self.refresh(), 'seeded')


if __name__ == '__main__':
    unittest.main()
