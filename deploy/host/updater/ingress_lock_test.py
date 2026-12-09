import copy
import errno
import fcntl
import os
import pickle
import stat
import threading
import time
import unittest
from unittest import mock

from . import deploy_ingress_lock
from . import deploy_ingress_objects
from .ingress_objects_test import Fixture


class HoldsLockTest(Fixture):
    def setUp(self):
        super().setUp()
        self.run = self.root / 'run'
        self.run.mkdir(mode=0o755)
        self.path = self.run / 'trachuan-holds.lock'

    def acquire(self, timeout=0):
        lock = deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, timeout=timeout)
        self.addCleanup(lock.release)
        return lock

    def contender(self):
        fd = os.open(self.path, os.O_RDWR | os.O_CREAT, 0o600)
        self.addCleanup(os.close, fd)
        return fd

    def free(self):
        fd = os.open(self.path, os.O_RDWR)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return True
        except BlockingIOError:
            return False
        finally:
            os.close(fd)

    def test_acquire_creates_private_lock_and_release_frees_it(self):
        lock = self.acquire()
        self.assertEqual(stat.S_IMODE(self.path.stat().st_mode), 0o600)
        self.assertEqual((lock.dev, lock.ino), (self.path.stat().st_dev, self.path.stat().st_ino))
        lock.verify(self.uid)
        self.assertFalse(self.free())
        lock.release()
        lock.release()
        self.assertTrue(self.free())
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            lock.verify(self.uid)
        with deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, timeout=0) as scoped:
            deploy_ingress_lock.require(scoped, self.uid)
        self.assertTrue(self.free())

    def count(self):
        return len(os.listdir('/dev/fd'))

    def forge(self, **fields):
        forged = object.__new__(deploy_ingress_lock.HoldsLock)
        forged.__dict__.update(fields)
        return forged

    def test_capability_cannot_be_copied_or_pickled(self):
        lock = self.acquire()
        for clone in (copy.copy, copy.deepcopy, pickle.dumps):
            with self.subTest(clone=clone), self.assertRaises(TypeError):
                clone(lock)
        lock.verify(self.uid)

    def test_forged_capability_is_refused_over_unlocked_or_foreign_descriptor(self):
        directory = self.open_dir(self.run)
        unlocked = self.contender()
        info = os.fstat(unlocked)
        fields = dict(_directory=directory, owner=self.uid, dev=info.st_dev, ino=info.st_ino)
        for label in ('unlocked', 'locked by another holder'):
            if label != 'unlocked':
                fcntl.flock(unlocked, fcntl.LOCK_EX)
            forged = self.forge(_fd=unlocked, **fields)
            with self.subTest(label), self.assertRaises(deploy_ingress_lock.NotHeld):
                forged.verify(self.uid)
            with self.subTest(label), self.assertRaises(deploy_ingress_lock.NotHeld):
                deploy_ingress_lock.require(forged, self.uid)
        fcntl.flock(unlocked, fcntl.LOCK_UN)
        self.assertTrue(self.free())

    def test_kernel_probe_refuses_capability_whose_flock_was_dropped(self):
        lock = self.acquire()
        before = self.count()
        lock.verify(self.uid)
        self.assertEqual(self.count(), before)
        fcntl.flock(lock._fd, fcntl.LOCK_UN)
        real, calls = fcntl.flock, []

        def spy(fd, operation):
            calls.append((fd, operation))
            return real(fd, operation)

        with mock.patch.object(deploy_ingress_lock.fcntl, 'flock', side_effect=spy):
            with self.assertRaises(deploy_ingress_lock.NotHeld):
                lock.verify(self.uid)
        self.assertEqual([operation for _, operation in calls], [fcntl.LOCK_EX | fcntl.LOCK_NB, fcntl.LOCK_UN])
        self.assertEqual(len({fd for fd, _ in calls}), 1)
        self.assertNotEqual(calls[0][0], lock._fd)
        self.assertEqual(self.count(), before)
        self.assertTrue(self.free())

    def test_stale_copy_after_release_and_reacquire_is_refused(self):
        lock = self.acquire()
        stale = self.forge(**vars(lock))
        lock.release()
        fresh = self.acquire()
        stale._fd, stale._directory = fresh._fd, fresh._directory
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            stale.verify(self.uid)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            deploy_ingress_lock.require(stale, self.uid)
        fresh.verify(self.uid)

    def test_acquire_leaks_no_descriptor_on_failure(self):
        root = self.open_dir(self.root)
        holder = self.contender()
        victim = self.root / 'victim'
        victim.write_bytes(b'')
        before = self.count()
        fcntl.flock(holder, fcntl.LOCK_EX)
        with self.assertRaises(deploy_ingress_lock.Busy):
            deploy_ingress_lock.acquire(root, self.uid, timeout=0)
        self.assertEqual(self.count(), before)
        fcntl.flock(holder, fcntl.LOCK_UN)
        failures = ((deploy_ingress_lock.HoldsLock, 'verify', deploy_ingress_lock.NotHeld('injected')),
                    (deploy_ingress_lock, 'HoldsLock', OSError(errno.EIO, 'injected')))
        for target, name, failure in failures:
            with self.subTest(name=name), mock.patch.object(target, name, side_effect=failure):
                with self.assertRaises(type(failure)):
                    deploy_ingress_lock.acquire(root, self.uid, timeout=0)
            self.assertEqual(self.count(), before)
            self.assertTrue(self.free())
        self.path.chmod(0o644)
        with self.assertRaises(deploy_ingress_lock.LockError):
            deploy_ingress_lock.acquire(root, self.uid, timeout=0)
        self.assertEqual(self.count(), before)
        self.path.unlink()
        self.path.symlink_to(victim)
        with self.assertRaises(deploy_ingress_objects.Unreadable):
            deploy_ingress_lock.acquire(root, self.uid, timeout=0)
        self.assertEqual(self.count(), before)

    def test_capability_cannot_be_forged(self):
        with self.assertRaises(TypeError):
            deploy_ingress_lock.HoldsLock(object(), 3, 4, self.uid)
        lock = self.acquire()
        for value in (lock._fd, None, object()):
            with self.subTest(value=value), self.assertRaises(deploy_ingress_lock.NotHeld):
                deploy_ingress_lock.require(value, self.uid)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            deploy_ingress_lock.require(lock, self.uid + 1)

    def test_timeout_is_required_keyword(self):
        with self.assertRaises(TypeError):
            deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid)
        with self.assertRaises(TypeError):
            deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, 0)
        self.assertFalse(self.path.exists())

    def test_zero_timeout_is_busy_immediately_while_another_descriptor_holds(self):
        holder = self.contender()
        fcntl.flock(holder, fcntl.LOCK_EX)
        started = time.monotonic()
        with mock.patch.object(deploy_ingress_lock.time, 'sleep', side_effect=AssertionError('waited')):
            with self.assertRaises(deploy_ingress_lock.Busy):
                deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, timeout=0)
        self.assertLess(time.monotonic() - started, 0.5)
        with self.assertRaises(deploy_ingress_lock.Busy):
            deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, timeout=0.05)
        self.assertGreaterEqual(time.monotonic() - started, 0.05)

    def test_positive_timeout_waits_then_succeeds_when_holder_releases(self):
        holder = self.contender()
        fcntl.flock(holder, fcntl.LOCK_EX)
        timer = threading.Timer(0.2, fcntl.flock, (holder, fcntl.LOCK_UN))
        self.addCleanup(timer.cancel)
        started = time.monotonic()
        timer.start()
        lock = self.acquire(timeout=5)
        self.assertGreaterEqual(time.monotonic() - started, 0.15)
        lock.verify(self.uid)
        with self.assertRaises(BlockingIOError):
            fcntl.flock(holder, fcntl.LOCK_EX | fcntl.LOCK_NB)

    def test_waits_until_holder_releases(self):
        holder = self.contender()
        fcntl.flock(holder, fcntl.LOCK_EX)
        sleep, naps = time.sleep, []

        def release(seconds):
            naps.append(seconds)
            fcntl.flock(holder, fcntl.LOCK_UN)
            sleep(0)

        with mock.patch.object(deploy_ingress_lock.time, 'sleep', side_effect=release):
            lock = self.acquire(timeout=5)
        self.assertEqual(len(naps), 1)
        lock.verify(self.uid)

    def test_invalid_timeout_and_owner_are_refused(self):
        for timeout in (True, -1, float('nan'), float('inf'), '1', None):
            with self.subTest(timeout=timeout), self.assertRaises(ValueError):
                deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, timeout=timeout)
        for owner in (False, -1, self.uid + 1):
            with self.subTest(owner=owner), self.assertRaises(ValueError):
                deploy_ingress_lock.acquire(self.open_dir(self.root), owner, timeout=0)
        self.assertFalse(self.path.exists())

    def test_absent_lock_is_created_exclusively_without_following(self):
        real, calls = os.open, []

        def spy(path, flags, *args, **kwargs):
            calls.append((path, flags, args))
            return real(path, flags, *args, **kwargs)

        with mock.patch.object(deploy_ingress_lock.os, 'open', side_effect=spy):
            self.acquire()
        created = [(flags, args) for path, flags, args in calls if path == 'trachuan-holds.lock' and flags & os.O_CREAT]
        self.assertEqual(len(created), 1)
        flags, args = created[0]
        self.assertEqual(flags & (os.O_EXCL | os.O_NOFOLLOW), os.O_EXCL | os.O_NOFOLLOW)
        self.assertEqual(args, (0o600,))
        info = self.path.lstat()
        self.assertEqual((stat.S_IFMT(info.st_mode), stat.S_IMODE(info.st_mode), info.st_nlink, info.st_uid),
                         (stat.S_IFREG, 0o600, 1, self.uid))

    def test_preexisting_unsafe_lock_files_are_refused_and_kept(self):
        victim = self.root / 'victim'
        victim.write_bytes(b'keep')
        victim.chmod(0o600)
        cases = (('symlink', lambda: self.path.symlink_to(victim)),
                 ('dangling', lambda: self.path.symlink_to(self.root / 'absent')),
                 ('mode', lambda: (self.path.write_bytes(b''), self.path.chmod(0o644))),
                 ('hardlink', lambda: (self.path.write_bytes(b''), self.path.chmod(0o600),
                                       os.link(self.path, self.root / 'alias'))),
                 ('directory', lambda: self.path.mkdir(mode=0o700)))
        for label, make in cases:
            with self.subTest(label):
                make()
                before = self.path.lstat()
                with self.assertRaises(ValueError):
                    self.acquire()
                after = self.path.lstat()
                self.assertEqual((before.st_ino, before.st_mode), (after.st_ino, after.st_mode))
                self.assertEqual(victim.read_bytes(), b'keep')
                self.assertFalse((self.root / 'absent').exists())
                if label == 'directory':
                    self.path.rmdir()
                else:
                    self.path.unlink()
                if label == 'hardlink':
                    (self.root / 'alias').unlink()

    def test_lock_directory_must_be_a_validated_ancestor(self):
        self.run.rename(self.root / 'real-run')
        self.run.symlink_to(self.root / 'real-run')
        with self.assertRaises(deploy_ingress_objects.Unreadable):
            self.acquire()
        self.assertFalse((self.root / 'real-run' / 'trachuan-holds.lock').exists())
        self.run.unlink()
        (self.root / 'real-run').rename(self.run)

    def test_site_accepts_only_its_own_lock(self):
        site = deploy_ingress_lock.Site(self.open_dir(self.root), self.uid)
        self.addCleanup(site.close)
        lock = self.acquire()
        site.require(lock)
        other = self.root / 'other'
        (other / 'run').mkdir(parents=True, mode=0o755)
        foreign = deploy_ingress_lock.acquire(self.open_dir(other), self.uid, timeout=0)
        self.addCleanup(foreign.release)
        for value in (foreign, None, lock._fd):
            with self.subTest(value=value), self.assertRaises(deploy_ingress_lock.NotHeld):
                site.require(value)
        site.close()
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            site.require(lock)

    def test_unsafe_lock_file_or_directory_is_refused(self):
        victim = self.root / 'victim'
        victim.write_bytes(b'')
        victim.chmod(0o600)
        self.path.symlink_to(victim)
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            self.acquire()
        self.assertEqual(caught.exception.reason, 'unsafe')
        self.path.unlink()
        self.path.write_bytes(b'')
        self.path.chmod(0o644)
        with self.assertRaises(deploy_ingress_lock.LockError):
            self.acquire()
        self.path.chmod(0o600)
        self.run.chmod(0o775)
        with self.assertRaises(ValueError):
            self.acquire()
        self.run.chmod(0o755)
        self.assertTrue(self.free())
        self.acquire()


class ObjectCleanupLockTest(Fixture):
    def test_temporary_cleanup_requires_held_lock(self):
        directory, store = self.objects()
        temporary = directory / ('.' + 'c' * 64)
        temporary.write_bytes(b'par')
        lock = self.held()
        lock_path = self.root / 'run' / 'trachuan-holds.lock'
        unlocked = os.open(lock_path, os.O_RDWR)
        self.addCleanup(os.close, unlocked)
        for wrong in (None, unlocked, lock._fd):
            with self.subTest(lock=wrong), self.assertRaises(deploy_ingress_lock.NotHeld):
                store.remove_temporaries(wrong)
        self.assertTrue(temporary.exists())
        lock.release()
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            store.remove_temporaries(lock)
        self.assertTrue(temporary.exists())
        self.assertEqual(store.remove_temporaries(self.lock()), 1)
        self.assertFalse(temporary.exists())


if __name__ == '__main__':
    unittest.main()
