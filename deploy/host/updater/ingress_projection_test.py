import os
import stat
import unittest
from unittest import mock

from . import deploy_ingress_codec as codec
from . import deploy_ingress_lock
from . import deploy_ingress_projection as projection
from .ingress_host_fixture import HostFixture


def selection(mode='legacy', manifest='a' * 64, helper='c' * 64, updater='d' * 64, floor='0'):
    return codec.build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode=mode, selection='e' * 64,
                                                   manifest=manifest, helper=helper, updater=updater, floor=floor))


class ProjectionFixture(HostFixture):
    def setUp(self):
        super().setUp()
        self.store = projection.Projections(self.root_fd, self.owner, self.group)
        self.addCleanup(self.store.close)
        self.path = self.state_dir / 'ingress-capability.json'
        self.runtime = self.root / 'run/trachuan-ingress'

    def lock(self):
        lock = deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0)
        self.addCleanup(lock.release)
        return lock


class ProjectionTest(ProjectionFixture):
    def test_round_trip_and_absence(self):
        self.assertIsNone(self.store.read())
        record = selection()
        self.store.write(record, self.lock())
        self.assertEqual(self.path.read_bytes(), record.raw)
        self.assertEqual(self.path.stat().st_mode & 0o777, 0o644)
        self.assertEqual(self.store.read().raw, record.raw)
        self.assertEqual(sorted(p.name for p in self.state_dir.iterdir()), ['holds', 'ingress-capability.json'])

    def test_reading_the_projection_never_depends_on_run(self):
        from updater.deploy_ingress_edges import mode_of
        from updater.deploy_store import Paths
        self.path.write_bytes(selection().raw)
        self.path.chmod(0o644)
        (self.root / 'run').chmod(0o777)
        self.addCleanup((self.root / 'run').chmod, 0o755)
        store = projection.Projections(self.root_fd, self.owner, self.group)
        try:
            self.assertEqual(store.read().raw, selection().raw)
            with self.assertRaises(ValueError):
                store.require_safe_runtime()
        finally:
            store.close()
        paths = Paths(self.root)
        paths.trusted_owner, paths.trusted_group = self.owner, self.group
        self.assertEqual(mode_of(paths), 'legacy')

    def test_noncanonical_bytes_keep_their_source_hash(self):
        raw = selection().raw.replace(b',', b', ')
        self.path.write_bytes(raw)
        self.path.chmod(0o644)
        self.assertEqual(self.store.read().source_sha256, codec.hashlib.sha256(raw).hexdigest())

    def test_unsafe_or_malformed_projection_fails(self):
        for label, data, mode in (('malformed', b'{}\n', 0o644), ('mode', selection().raw, 0o600),
                                  ('oversize', b' ' * 5000, 0o644), ('empty', b'', 0o644)):
            with self.subTest(label):
                self.path.write_bytes(data)
                self.path.chmod(mode)
                with self.assertRaises(ValueError):
                    self.store.read()
        self.path.unlink()
        self.path.symlink_to(self.root / 'elsewhere')
        with self.assertRaises(ValueError):
            self.store.read()

    def test_writes_need_the_holds_lock(self):
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.store.write(selection(), None)
        self.assertFalse(self.path.exists())
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.store.withdraw(None)

    def test_runtime_directory_rules(self):
        self.assertIsNone(self.store.require_safe_runtime())
        lock = self.lock()
        election = codec.build('BootElection', dict(version=1, boot='0' * 32, projection='a' * 64, mode='legacy'))
        self.store.elect(election, lock)
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)
        self.assertEqual((self.runtime / 'election.json').read_bytes(), election.raw)
        self.assertEqual((self.runtime / 'election.json').stat().st_mode & 0o777, 0o644)
        self.assertEqual(os.listdir(self.runtime), ['election.json'])
        (self.runtime / 'caddy-permit.json').write_bytes(b'{}')
        self.store.withdraw(lock)
        self.assertEqual(os.listdir(self.runtime), [])
        self.store.withdraw(lock)
        self.runtime.chmod(0o775)
        with self.assertRaises(projection.RuntimeUnsafe):
            self.store.require_safe_runtime()
        self.runtime.chmod(0o755)
        self.runtime.rmdir()
        self.runtime.symlink_to(self.root / 'run')
        with self.assertRaises(projection.RuntimeUnsafe):
            self.store.require_safe_runtime()

    def test_runtime_mode_is_set_on_the_no_follow_descriptor(self):
        directories, real = [], os.fchmod

        def fchmod(fd, mode):
            info = os.fstat(fd)
            if stat.S_ISDIR(info.st_mode):
                directories.append((info.st_ino, mode))
            return real(fd, mode)
        lock = self.lock()
        with mock.patch.object(projection.os, 'chmod', side_effect=NotImplementedError('follow_symlinks unavailable')), \
                mock.patch.object(projection.os, 'fchmod', side_effect=fchmod):
            self.store.elect(ELECTION, lock)
            self.store.elect(ELECTION, lock)
        self.assertEqual(directories, [(self.runtime.stat().st_ino, 0o755)])
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)

    def crash_before_fchmod(self, lock):
        real = os.fchmod

        def fchmod(fd, mode):
            if stat.S_ISDIR(os.fstat(fd).st_mode):
                raise Crash()
            return real(fd, mode)
        with mock.patch.object(projection.os, 'fchmod', side_effect=fchmod), self.assertRaises(Crash):
            self.store.elect(ELECTION, lock)
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o700)
        self.assertEqual(os.listdir(self.runtime), [])

    def test_a_crash_between_mkdir_and_fchmod_converges_on_the_next_open(self):
        reopen = (('withdraw', lambda lock: self.store.withdraw(lock)),
                  ('discharge', lambda lock: self.store.discharge(lock, None)),
                  ('elect', lambda lock: self.store.elect(ELECTION, lock)))
        for label, action in reopen:
            with self.subTest(label):
                self.setUp()
                lock = self.lock()
                self.crash_before_fchmod(lock)
                action(lock)
                self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)
                self.assertEqual(os.listdir(self.runtime), ['election.json'] if label == 'elect' else [])

    def test_the_runtime_check_accepts_an_unfinished_directory_without_repairing(self):
        self.crash_before_fchmod(self.lock())
        self.assertIsNone(self.store.require_safe_runtime())
        self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o700)
        self.assertEqual(os.listdir(self.runtime), [])

    def test_the_runtime_directory_is_repaired_only_under_the_holds_lock(self):
        readers = (('runtime check', lambda: self.store.require_safe_runtime()), ('election', lambda: self.store.election()),
                   ('owed record', lambda: self.store.owed_record()))
        for label, read in readers:
            with self.subTest(label):
                self.setUp()
                lock = self.lock()
                self.crash_before_fchmod(lock)
                lock.release()
                with self.unlocked_repairs() as repairs:
                    self.assertIsNone(read())
                    self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o700)
                    with deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0) as held:
                        self.store.withdraw(held)
                self.assertEqual(repairs, [])
                self.assertEqual(self.runtime.stat().st_mode & 0o777, 0o755)

    def test_only_an_owned_empty_0700_directory_is_repaired(self):
        cases = (('not empty', lambda: (self.runtime / 'election.json').write_bytes(ELECTION.raw), 0o700),
                 ('group searchable', lambda: self.runtime.chmod(0o750), 0o750),
                 ('other writable', lambda: self.runtime.chmod(0o702), 0o702))
        for label, prepare, mode in cases:
            with self.subTest(label):
                self.setUp()
                lock = self.lock()
                self.crash_before_fchmod(lock)
                prepare()
                for action in (self.store.require_safe_runtime, lambda: self.store.elect(ELECTION, lock)):
                    with self.assertRaises(projection.RuntimeUnsafe):
                        action()
                self.assertEqual(self.runtime.stat().st_mode & 0o777, mode)
        self.setUp()
        hidden = self.root / 'run/hidden'
        hidden.mkdir(mode=0o700)
        hidden.chmod(0o700)
        self.runtime.symlink_to(hidden)
        with self.assertRaises(projection.RuntimeUnsafe):
            self.store.require_safe_runtime()
        self.assertEqual(hidden.stat().st_mode & 0o777, 0o700)

class Crash(BaseException):
    pass


ELECTION = codec.build('BootElection', dict(version=1, boot='0' * 32, projection='a' * 64, mode='legacy'))
OWED = codec.hashlib.sha256(ELECTION.raw).hexdigest().encode() + b'\n'


class OwedStartTest(ProjectionFixture):
    def setUp(self):
        super().setUp()
        self.owed = self.runtime / 'caddy-start-owed'

    def elect_owing(self):
        self.store.elect(ELECTION, self.lock(), owe=True)

    def test_an_owing_election_records_the_published_bytes_before_the_rename(self):
        order, real = [], projection.replace

        def replace(fd, name, data, **kwargs):
            order.append((name, os.path.lexists(self.runtime / 'election.json')))
            return real(fd, name, data, **kwargs)
        with mock.patch.object(projection, 'replace', side_effect=replace):
            self.elect_owing()
        self.assertEqual(order, [('caddy-start-owed', False), ('election.json', False)])
        self.assertEqual(self.owed.read_bytes(), OWED)
        self.assertEqual(len(OWED), 65)
        self.assertEqual(self.owed.stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.owed.stat().st_uid, self.owner)
        self.assertEqual(self.store.owed_record(), OWED)

    def test_an_owing_election_needs_the_holds_lock(self):
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.store.elect(ELECTION, None, owe=True)
        self.assertFalse(self.owed.exists())

    def test_an_election_that_owes_nothing_writes_no_record(self):
        self.store.elect(ELECTION, self.lock())
        self.assertEqual(os.listdir(self.runtime), ['election.json'])
        self.assertIsNone(self.store.owed_record())

    def test_withdraw_and_discharge_remove_the_record(self):
        lock = self.lock()
        for label, action in (('withdraw', self.store.withdraw), ('discharge', lambda lock: self.store.discharge(lock, OWED))):
            with self.subTest(label):
                self.store.elect(ELECTION, lock, owe=True)
                self.assertEqual(self.store.owed_record(), OWED)
                action(lock)
                self.assertFalse(self.owed.exists())
                action(lock)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.store.discharge(None, OWED)

    def test_discharge_keeps_a_record_naming_the_current_election_it_did_not_act_on(self):
        lock = self.lock()
        other = codec.build('BootElection', dict(version=1, boot='1' * 32, projection='a' * 64, mode='legacy'))
        self.store.elect(other, lock, owe=True)
        current = self.owed.read_bytes()
        for acted in (OWED, False):
            self.store.discharge(lock, acted)
            self.assertEqual(self.owed.read_bytes(), current)
        self.store.discharge(lock, current)
        self.assertFalse(self.owed.exists())
        self.store.elect(ELECTION, lock, owe=True)
        self.store.elect(other, lock)
        self.assertIs(self.store.owed_record(), False)
        self.store.discharge(lock, OWED + b'x')
        self.assertFalse(self.owed.exists())

    def test_a_transient_read_error_is_raised_and_keeps_the_record(self):
        lock = self.lock()
        self.store.elect(ELECTION, lock, owe=True)
        real = projection.read_stable
        for name in ('caddy-start-owed', 'election.json'):
            with self.subTest(name):
                def read_stable(fd, limit, label, check):
                    if label == name:
                        raise projection.Unreadable('io', label + ' unreadable')
                    return real(fd, limit, label, check)
                with mock.patch.object(projection, 'read_stable', side_effect=read_stable):
                    for action in (self.store.owed_record, lambda: self.store.discharge(lock, False)):
                        with self.assertRaises(projection.Unreadable):
                            action()
                self.assertEqual(self.owed.read_bytes(), OWED)

    def test_withdraw_removes_the_owed_start_then_the_election_then_the_permit(self):
        lock = self.lock()
        self.store.elect(ELECTION, lock, owe=True)
        (self.runtime / 'caddy-permit.json').write_bytes(b'{}')
        order, real = [], projection.remove

        def remove(fd, name):
            order.append((name, sorted(os.listdir(self.runtime))))
            return real(fd, name)
        with mock.patch.object(projection, 'remove', side_effect=remove):
            self.store.withdraw(lock)
        self.assertEqual(order, [('caddy-start-owed', ['caddy-permit.json', 'caddy-start-owed', 'election.json']),
                                 ('election.json', ['caddy-permit.json', 'election.json']),
                                 ('caddy-permit.json', ['caddy-permit.json'])])
        self.assertEqual(os.listdir(self.runtime), [])

    def test_only_a_safe_record_naming_the_current_election_is_owed(self):
        other = codec.build('BootElection', dict(version=1, boot='1' * 32, projection='a' * 64, mode='legacy'))
        cases = (('other bytes', lambda: (self.runtime / 'election.json').write_bytes(other.raw)),
                 ('no election', lambda: (self.runtime / 'election.json').unlink()),
                 ('unsafe election', lambda: (self.runtime / 'election.json').chmod(0o666)),
                 ('uppercase', lambda: self.owed.write_bytes(OWED.upper())),
                 ('no newline', lambda: self.owed.write_bytes(OWED[:-1])),
                 ('extra byte', lambda: self.owed.write_bytes(OWED + b'\n')),
                 ('empty', lambda: self.owed.write_bytes(b'')),
                 ('mode', lambda: self.owed.chmod(0o644)),
                 ('symlink', lambda: (self.owed.unlink(), self.owed.symlink_to(self.runtime / 'election.json'))),
                 ('directory', lambda: (self.owed.unlink(), self.owed.mkdir())))
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                self.elect_owing()
                prepare()
                self.assertIs(self.store.owed_record(), False)
        self.setUp()
        self.assertIsNone(self.store.owed_record())
        self.runtime.mkdir(mode=0o755)
        self.runtime.chmod(0o755)
        self.assertIsNone(self.store.owed_record())


if __name__ == '__main__':
    unittest.main()
