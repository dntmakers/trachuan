import errno
import fcntl
import hashlib
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_codec
from . import deploy_ingress_journal
from . import deploy_ingress_lock
from .deploy_ingress_journal import Source
from .ingress_objects_test import restat
from .ingress_store_vectors import world


REPOSITORY = Path(__file__).resolve().parents[3]
NAME = 'deploy-hold-ownership.json'
OLD = b'{"old":true}\n'
EMPTY = hashlib.sha256(b'').hexdigest()
CHILD = r'''
import os, signal, sys
from deploy.host.updater import deploy_ingress_journal as journal, deploy_ingress_lock as holds
from deploy.host.updater.ingress_store_vectors import world
path, root, start, function, index, when = sys.argv[1:7]
index = int(index)
w = world()
if start == 'none':
    intent, source = w.init, journal.Source.absent()
else:
    intent, source = w.close(w.committed.raw, 'crash'), journal.Source.committed(w.committed.raw)
root = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
lock = holds.acquire(root, os.getuid(), timeout=0)
ledger = journal.Journal(os.open(path, os.O_RDONLY | os.O_DIRECTORY), lock, os.getuid(), site=holds.Site(root, os.getuid()))
counts = {}
def wrap(name, real):
    def call(*args, **kwargs):
        counts[name] = counts.get(name, 0) + 1
        hit = name == function and counts[name] == index
        if hit and when == 'before':
            os.kill(os.getpid(), signal.SIGKILL)
        if name == 'write':
            args = (args[0], args[1][:3])
        result = real(*args, **kwargs)
        if hit and when == 'after':
            os.kill(os.getpid(), signal.SIGKILL)
        return result
    return call
for name in ('fchmod', 'write', 'fsync', 'rename', 'unlink'):
    setattr(os, name, wrap(name, getattr(os, name)))
ledger.publish(intent, source)
sys.exit(3)
'''


def digest(data):
    return hashlib.sha256(data).hexdigest()


def metadata(info):
    return {'dev': str(info.st_dev), 'ino': str(info.st_ino), 'uid': info.st_uid, 'mode': info.st_mode}


class JournalFixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.uid = os.getuid()
        self.directory = self.root / 'trachuan-deploy'
        self.directory.mkdir(mode=0o755)
        (self.root / 'run').mkdir(mode=0o755)
        self.lock = self.root / 'run' / 'trachuan-holds.lock'
        self.lock.write_bytes(b'')
        self.lock.chmod(0o600)
        self.ledger = self.directory / NAME
        self.held = self._site = None
        self.w = world()

    def descriptor(self, path, flags=os.O_RDONLY | os.O_DIRECTORY):
        fd = os.open(path, flags)
        self.addCleanup(os.close, fd)
        return fd

    def site(self):
        if self._site is None:
            self._site = deploy_ingress_lock.Site(self.descriptor(self.root), self.uid)
            self.addCleanup(self._site.close)
        return self._site

    def acquire(self):
        lock = deploy_ingress_lock.acquire(self.descriptor(self.root), self.uid, timeout=0)
        self.addCleanup(lock.release)
        return lock

    def journal(self):
        if self.held is None:
            self.held = self.acquire()
        return deploy_ingress_journal.Journal(self.descriptor(self.directory), self.held, self.uid, site=self.site())

    def free(self):
        fd = os.open(self.lock, os.O_RDWR)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return True
        except BlockingIOError:
            return False
        finally:
            os.close(fd)

    def seed(self, data, mode=0o600):
        self.ledger.write_bytes(data)
        self.ledger.chmod(mode)

    def repair(self, raw):
        return self.w.repair(raw)


class IngressJournalTest(JournalFixture):
    def test_absent_ledger_is_none_and_initialization_requires_absence(self):
        journal = self.journal()
        self.assertIsNone(journal.read())
        raw = self.w.init.ledger.raw
        self.assertEqual(journal.publish(self.w.init, Source.absent()), digest(raw))
        self.assertEqual(journal.read(), raw)
        self.assertEqual(self.ledger.stat().st_mode & 0o777, 0o600)
        with self.assertRaises(deploy_ingress_journal.Conflict):
            journal.publish(self.w.init, Source.absent())
        self.assertEqual(self.ledger.read_bytes(), raw)

    def test_zero_byte_ledger_is_corrupt_not_absent(self):
        self.seed(b'')
        journal = self.journal()
        with self.assertRaises(deploy_ingress_journal.Corrupt) as caught:
            journal.read()
        self.assertEqual((caught.exception.data, caught.exception.sha256), (b'', EMPTY))
        with self.assertRaises(deploy_ingress_journal.Conflict):
            journal.publish(self.w.init, Source.absent())
        intent = self.repair(caught.exception.data)
        self.assertEqual(journal.publish(intent, Source.corrupt(b'')), digest(intent.ledger.raw))
        self.assertEqual(journal.read(), intent.ledger.raw)

    def test_unsafe_ledger_files_fail_closed_and_are_never_replaced(self):
        victim = self.root / 'victim'
        victim.write_bytes(OLD)
        victim.chmod(0o600)
        cases = (('mode', 'unsafe', lambda: self.seed(OLD, 0o644)),
                 ('symlink', 'unsafe', lambda: self.ledger.symlink_to(victim)),
                 ('directory', 'unsafe', lambda: self.ledger.mkdir(mode=0o700)),
                 ('fifo', 'unsafe', lambda: os.mkfifo(self.ledger, 0o600)),
                 ('oversize', 'oversize', lambda: self.seed(b'x' * 16385)))
        journal = self.journal()
        for label, reason, make in cases:
            with self.subTest(label):
                make()
                expected = metadata(os.lstat(self.ledger))
                with self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
                    journal.read()
                self.assertEqual((caught.exception.reason, caught.exception.metadata), (reason, expected))
                self.assertEqual(caught.exception.fingerprint, deploy_ingress_codec.digest(expected))
                self.assertIsNone(caught.exception.data)
                for intent, source in ((self.w.init, Source.absent()), (self.repair(OLD), Source.corrupt(OLD))):
                    with self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
                        journal.publish(intent, source)
                    self.assertEqual(caught.exception.reason, reason)
                self.assertEqual(victim.read_bytes(), OLD)
                if label == 'oversize':
                    self.assertEqual(self.ledger.read_bytes(), b'x' * 16385)
                if self.ledger.is_dir() and not self.ledger.is_symlink():
                    self.ledger.rmdir()
                else:
                    self.ledger.unlink()

    @unittest.skipIf(os.getuid() == 0, 'needs a non-root test user')
    def test_permission_denied_ledger_is_denied(self):
        self.seed(OLD, 0o000)
        with self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
            self.journal().read()
        self.assertEqual((caught.exception.reason, caught.exception.metadata), ('denied', metadata(os.lstat(self.ledger))))

    def test_io_errors_are_io_with_metadata_or_null(self):
        self.seed(OLD)
        journal = self.journal()
        expected = metadata(os.lstat(self.ledger))
        failure = OSError(errno.EIO, 'injected')
        with mock.patch.object(deploy_ingress_journal.os, 'read', side_effect=failure):
            with self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
                journal.read()
        self.assertEqual((caught.exception.reason, caught.exception.metadata), ('io', expected))
        stat, opener = os.stat, os.open

        def broken(name, *args, **kwargs):
            if name == NAME:
                raise failure
            return opener(name, *args, **kwargs)

        with mock.patch.object(deploy_ingress_journal.os, 'open', side_effect=broken):
            with self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
                journal.read()
        self.assertEqual((caught.exception.reason, caught.exception.metadata), ('io', expected))

        def unavailable(name, *args, **kwargs):
            if name == NAME:
                raise failure
            return stat(name, *args, **kwargs)

        with mock.patch.object(deploy_ingress_journal.os, 'open', side_effect=broken), \
                mock.patch.object(deploy_ingress_journal.os, 'stat', side_effect=unavailable):
            with self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
                journal.read()
        self.assertEqual((caught.exception.reason, caught.exception.metadata), ('io', None))
        self.assertEqual(caught.exception.fingerprint, deploy_ingress_codec.digest(None))

    def read_with(self, change):
        self.seed(OLD)
        journal = self.journal()
        fstat, calls, ledger = os.fstat, [], self.ledger.stat().st_ino

        def fake(descriptor):
            real = fstat(descriptor)
            if real.st_ino != ledger:
                return real
            calls.append(1)
            return change(len(calls), real)

        with mock.patch.object(deploy_ingress_journal.os, 'fstat', side_effect=fake):
            return journal.read()

    def test_ledger_changed_during_read_is_unsafe(self):
        changes = (lambda real: restat(real, st_ino=real.st_ino + 1),
                   lambda real: restat(real, st_mtime_ns=real.st_mtime_ns + 1),
                   lambda real: restat(real, st_ctime_ns=real.st_ctime_ns + 1))
        for change in changes:
            with self.subTest(change=change), self.assertRaises(deploy_ingress_journal.Unreadable) as caught:
                self.read_with(lambda count, real, change=change: change(real) if count % 2 == 0 else real)
            self.assertEqual(caught.exception.reason, 'unsafe')

    def test_transient_or_link_count_change_is_not_unreadable(self):
        self.assertEqual(self.read_with(
            lambda count, real: restat(real, st_mtime_ns=real.st_mtime_ns + 1) if count == 2 else real), OLD)
        self.assertEqual(self.read_with(
            lambda count, real: restat(real, st_nlink=real.st_nlink + 1, st_ctime_ns=real.st_ctime_ns + 1)
            if count % 2 == 0 else real), OLD)

    def test_journal_uses_held_capability_and_never_acquires_or_releases(self):
        journal = self.journal()
        self.assertFalse(self.free())
        journal.publish(self.w.init, Source.absent())
        self.assertEqual(journal.read(), self.w.init.ledger.raw)
        second = deploy_ingress_journal.Journal(self.descriptor(self.directory), self.held, self.uid, site=self.site())
        self.assertEqual(second.checkpoint(self.w.init.ledger.raw, self.w.first), digest(self.w.first.raw))
        self.assertFalse(self.free())
        self.held.release()
        self.assertTrue(self.free())
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            journal.read()
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            second.checkpoint(self.w.first.raw, self.w.second)
        self.assertTrue(self.free())
        self.assertEqual(self.ledger.read_bytes(), self.w.first.raw)

    def test_not_held_lock_is_refused_without_acquiring(self):
        self.seed(OLD)
        directory = self.descriptor(self.directory)
        unlocked = self.descriptor(self.lock, os.O_RDWR)
        released = self.acquire()
        released.release()
        for lock in (unlocked, released, None):
            with self.subTest(lock=lock), self.assertRaises(deploy_ingress_lock.NotHeld):
                deploy_ingress_journal.Journal(directory, lock, self.uid, site=self.site())
            self.assertTrue(self.free())
        self.assertEqual(self.ledger.read_bytes(), OLD)

    def test_wrong_regular_file_is_not_the_holds_lock(self):
        self.seed(OLD)
        other = self.root / 'other'
        other.write_bytes(b'')
        other.chmod(0o600)
        directory = self.descriptor(self.directory)
        for wrong in (self.descriptor(self.ledger, os.O_RDWR), self.descriptor(other, os.O_RDWR)):
            with self.subTest(fd=wrong), self.assertRaises(deploy_ingress_lock.NotHeld):
                deploy_ingress_journal.Journal(directory, wrong, self.uid, site=self.site())
        journal = self.journal()
        swapped = os.open(other, os.O_RDWR)
        self.addCleanup(os.close, swapped)
        saved = os.dup(self.held._fd)
        self.addCleanup(os.close, saved)
        os.dup2(swapped, self.held._fd)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            journal.publish(self.repair(OLD), Source.corrupt(OLD))
        os.dup2(saved, self.held._fd)
        self.assertEqual(journal.read(), OLD)
        replacement = self.root / 'run' / 'replacement'
        replacement.write_bytes(b'')
        replacement.chmod(0o600)
        replacement.rename(self.lock)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            journal.publish(self.repair(OLD), Source.corrupt(OLD))
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            deploy_ingress_journal.Journal(directory, self.held, self.uid + 1, site=self.site())
        self.assertEqual(self.ledger.read_bytes(), OLD)

    def test_unsafe_directory_and_lock_are_refused(self):
        directory = self.descriptor(self.directory)
        lock = self.acquire()
        with self.assertRaises(ValueError):
            deploy_ingress_journal.Journal(directory, lock, self.uid + 1, site=self.site())
        self.directory.chmod(0o775)
        with self.assertRaises(ValueError):
            deploy_ingress_journal.Journal(directory, lock, self.uid, site=self.site())
        self.directory.chmod(0o755)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            deploy_ingress_journal.Journal(directory, directory, self.uid, site=self.site())
        journal = deploy_ingress_journal.Journal(directory, lock, self.uid, site=self.site())
        self.lock.chmod(0o644)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            journal.read()

    def test_leftover_temporaries_are_ignored_cleaned_and_foreign_names_kept(self):
        self.seed(OLD)
        stale = self.directory / ('.' + NAME + '.' + 'a' * 64)
        stale.write_bytes(b'{"par')
        (self.directory / 'notes').write_bytes(b'foreign')
        journal = self.journal()
        self.assertEqual(journal.read(), OLD)
        intent = self.repair(OLD)
        journal.publish(intent, Source.corrupt(OLD))
        self.assertEqual(sorted(os.listdir(self.directory)), [NAME, 'notes'])
        victim = self.root / 'victim'
        victim.write_bytes(b'keep')
        stale.symlink_to(victim)
        with self.assertRaises(deploy_ingress_journal.Unsafe):
            journal.checkpoint(intent.ledger.raw, self.w.advance(intent.ledger.raw))
        self.assertEqual((victim.read_bytes(), self.ledger.read_bytes()), (b'keep', intent.ledger.raw))

    def test_failed_rename_leaves_previous_ledger_and_no_temporary(self):
        self.seed(OLD)
        journal = self.journal()
        with mock.patch.object(deploy_ingress_journal.os, 'rename', side_effect=OSError('injected')):
            with self.assertRaises(OSError):
                journal.publish(self.repair(OLD), Source.corrupt(OLD))
        self.assertEqual(os.listdir(self.directory), [NAME])
        self.assertEqual(journal.read(), OLD)

    def test_killed_writer_leaves_previous_or_complete_successor(self):
        cuts = (('fchmod', 1, 'before', False), ('write', 1, 'after', False), ('fsync', 1, 'before', False),
                ('fsync', 1, 'after', False), ('rename', 1, 'after', True), ('fsync', 2, 'before', True),
                ('fsync', 2, 'after', True))
        env = dict(os.environ, PYTHONDONTWRITEBYTECODE='1')
        committed = self.w.committed.raw
        for start in (None, committed):
            published = self.w.init if start is None else self.w.close(committed, 'crash')
            for function, index, when, replaced in cuts:
                with self.subTest(start=start is not None, cut=(function, index, when)):
                    for name in os.listdir(self.directory):
                        os.unlink(self.directory / name)
                    if start is not None:
                        self.seed(start)
                    result = subprocess.run(
                        [sys.executable, '-c', CHILD, str(self.directory), str(self.root), 'none' if start is None else 'committed',
                         function, str(index), when], cwd=REPOSITORY, env=env, capture_output=True, timeout=60)
                    self.assertEqual(result.returncode, -signal.SIGKILL, result.stderr)
                    leftovers = [name for name in os.listdir(self.directory) if name != NAME]
                    self.assertEqual(len(leftovers), 0 if replaced else 1)
                    directory_fd = os.open(self.directory, os.O_RDONLY | os.O_DIRECTORY)
                    root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
                    lock = deploy_ingress_lock.acquire(root_fd, self.uid, timeout=0)
                    try:
                        journal = deploy_ingress_journal.Journal(directory_fd, lock, self.uid, site=self.site())
                        seen = journal.read()
                        self.assertEqual(seen, published.ledger.raw if replaced else start)
                        source = Source.absent() if start is None else Source.committed(start)
                        if replaced:
                            with self.assertRaises(deploy_ingress_journal.Conflict):
                                journal.publish(published, source)
                            journal.checkpoint(seen, self.w.advance(seen))
                        else:
                            journal.publish(published, source)
                            self.assertEqual(journal.read(), published.ledger.raw)
                        self.assertEqual(os.listdir(self.directory), [NAME])
                    finally:
                        lock.release()
                        os.close(root_fd)
                        os.close(directory_fd)


if __name__ == '__main__':
    unittest.main()
