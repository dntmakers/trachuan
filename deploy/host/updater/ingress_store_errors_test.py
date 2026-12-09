import errno
import hashlib
import os
import unittest
from unittest import mock

from . import deploy_ingress_codec
from . import deploy_ingress_journal
from . import deploy_ingress_lock
from . import deploy_ingress_objects
from .ingress_objects_test import Fixture, as_root, restat
from .ingress_store_vectors import world


def metadata(info):
    return {'dev': str(info.st_dev), 'ino': str(info.st_ino), 'uid': info.st_uid, 'mode': info.st_mode}


class ObjectUnreadableTest(Fixture):
    def unreadable(self, action, reason, info):
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            action()
        error = caught.exception
        expected = None if info is None else metadata(info)
        self.assertNotIsInstance(error, OSError)
        self.assertEqual((error.reason, error.metadata, error.data), (reason, expected, None))
        self.assertEqual(error.fingerprint, deploy_ingress_codec.digest(expected))
        return error

    def stored(self, data=b'payload'):
        directory, store = self.objects()
        ref = store.put(data, self.lock())
        return directory / ref['sha256'], store, ref

    def test_symlink_and_mode_are_unsafe_with_file_metadata(self):
        target, store, ref = self.stored()
        target.chmod(0o644)
        self.unreadable(lambda: store.read(ref), 'unsafe', os.lstat(target))
        target.unlink()
        target.symlink_to('/dev/null')
        self.unreadable(lambda: store.read(ref), 'unsafe', os.lstat(target))

    @unittest.skipIf(os.getuid() == 0, 'root bypasses permission bits')
    def test_permission_denied_object_is_denied(self):
        target, store, ref = self.stored()
        target.chmod(0o000)
        self.unreadable(lambda: store.read(ref), 'denied', os.lstat(target))

    def test_open_and_read_errors_are_io(self):
        target, store, ref = self.stored()
        failure = OSError(errno.EIO, 'injected')
        for name in ('open', 'read'):
            with self.subTest(name=name), mock.patch.object(deploy_ingress_objects.os, name, side_effect=failure):
                self.unreadable(lambda: store.read(ref), 'io', os.lstat(target))
        stat = os.stat

        def unavailable(name, *args, **kwargs):
            if name == ref['sha256']:
                raise failure
            return stat(name, *args, **kwargs)

        with mock.patch.object(deploy_ingress_objects.os, 'open', side_effect=failure), \
                mock.patch.object(deploy_ingress_objects.os, 'stat', side_effect=unavailable):
            self.unreadable(lambda: store.read(ref), 'io', None)

    def test_oversize_object_is_oversize_and_unread(self):
        directory, store = self.objects()
        name = hashlib.sha256(b'x').hexdigest()
        target = directory / name
        target.write_bytes(b'')
        target.chmod(0o600)
        os.truncate(target, 16 * 1024 * 1024 + 1)
        with mock.patch.object(deploy_ingress_objects.os, 'read', side_effect=AssertionError('read')):
            self.unreadable(lambda: store.read({'sha256': name, 'bytes': 1}), 'oversize', os.lstat(target))

    def test_corrupt_object_fingerprints_exact_bytes(self):
        for changed in (b'changed', b'short', b''):
            with self.subTest(changed=changed):
                target, store, ref = self.stored()
                target.write_bytes(changed)
                with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
                    store.read(ref)
                error = caught.exception
                self.assertEqual((error.reason, error.data), ('corrupt', changed))
                self.assertEqual(error.fingerprint, hashlib.sha256(changed).hexdigest())
                target.unlink()

    def counted_reads(self):
        read, sizes = os.read, []

        def spy(descriptor, count):
            data = read(descriptor, count)
            sizes.append(len(data))
            return data
        return sizes, mock.patch.object(deploy_ingress_objects.os, 'read', side_effect=spy)

    def corrupt(self, action, data):
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            action()
        error = caught.exception
        self.assertEqual((error.reason, error.data), ('corrupt', data))
        self.assertEqual(error.fingerprint, hashlib.sha256(data).hexdigest())
        return error

    def test_size_mismatch_within_object_bound_is_corrupt_with_exact_bytes(self):
        target, store, ref = self.stored()
        for changed in (b'longer changed bytes' * 1000, b'short', b''):
            with self.subTest(size=len(changed)):
                target.write_bytes(changed)
                sizes, spy = self.counted_reads()
                with spy:
                    self.corrupt(lambda: store.read(ref), changed)
                self.assertEqual(sum(sizes), len(changed))
        empty = store.put_raw(b'', self.lock())
        (target.parent / empty['sha256']).write_bytes(b'not empty')
        self.corrupt(lambda: store.read_raw(empty), b'not empty')

    def test_object_above_bound_is_oversize_without_bytes(self):
        target, store, ref = self.stored()
        os.truncate(target, 16 * 1024 * 1024 + 1)
        sizes, spy = self.counted_reads()
        with spy:
            error = self.unreadable(lambda: store.read(ref), 'oversize', os.lstat(target))
        self.assertEqual((error.data, sizes), (None, []))

    def test_named_read_refuses_empty_payload(self):
        _, store = self.objects()
        empty = store.put_raw(b'', self.lock())
        self.assertEqual(store.read_raw(empty), b'')
        for limit in (1, 16384):
            with self.subTest(limit=limit):
                self.corrupt(lambda limit=limit: store.read_named(empty['sha256'], limit), b'')

    def test_object_growing_during_read_keeps_no_bytes(self):
        target, store, ref = self.stored()
        target.write_bytes(b'longer changed bytes' * 1000)
        fstat = os.fstat

        def shrunk(descriptor):
            real = fstat(descriptor)
            return restat(real, st_size=ref['bytes']) if real.st_size > ref['bytes'] else real

        sizes, spy = self.counted_reads()
        with spy, mock.patch.object(deploy_ingress_objects.os, 'fstat', side_effect=shrunk):
            with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
                store.read(ref)
        self.assertEqual((caught.exception.reason, caught.exception.data), ('unsafe', None))
        self.assertLessEqual(sum(sizes), 2 * len(b'longer changed bytes' * 1000))

    def test_root_reads_are_bounded_by_the_root_limit(self):
        directory, store = self.objects()
        data = b'r' * 100
        ref = store.put(data, self.lock())
        self.assertEqual(store.read_named(ref['sha256'], 100), data)
        sizes, spy = self.counted_reads()
        with spy:
            self.unreadable(lambda: store.read_named(ref['sha256'], 10), 'oversize', os.lstat(directory / ref['sha256']))
        self.assertEqual(sizes, [])

    def test_pin_errors_use_the_same_reasons(self):
        directory, marker, parent, store = self.pins()
        pin = store.create(parent, 'deploy-hold', self.lock())
        target = directory / pin['id']
        target.chmod(0o600)
        self.unreadable(lambda: store.verify(pin), 'unsafe', os.lstat(target))
        target.unlink()
        target.symlink_to(marker)
        self.unreadable(lambda: store.verify(pin), 'unsafe', os.lstat(target))
        target.unlink()
        with self.assertRaises(deploy_ingress_objects.Missing):
            store.verify(pin)


class StabilityTest(Fixture):
    def read_with(self, change):
        _, store = self.objects()
        ref = store.put(b'payload', self.lock())
        fstat, calls = os.fstat, []

        def fake(descriptor):
            real = fstat(descriptor)
            calls.append(1)
            return change(len(calls), real)

        with mock.patch.object(deploy_ingress_objects.os, 'fstat', side_effect=fake):
            return store.read(ref)

    def test_link_count_change_during_read_is_not_corruption(self):
        self.assertEqual(self.read_with(
            lambda count, real: restat(real, st_nlink=real.st_nlink + 1, st_ctime_ns=real.st_ctime_ns + 1)
            if count % 2 == 0 else real), b'payload')

    def test_transient_change_is_retried_once(self):
        self.assertEqual(self.read_with(
            lambda count, real: restat(real, st_mtime_ns=real.st_mtime_ns + 1) if count == 2 else real), b'payload')

    def test_persistent_change_is_unsafe_including_nanosecond_fields(self):
        changes = (lambda real: restat(real, st_mtime_ns=real.st_mtime_ns + 1),
                   lambda real: restat(real, st_ctime_ns=real.st_ctime_ns + 1),
                   lambda real: restat(real, st_size=real.st_size + 1))
        for change in changes:
            with self.subTest(change=change), self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
                self.read_with(lambda count, real, change=change: change(real) if count % 2 == 0 else real)
            self.assertEqual(caught.exception.reason, 'unsafe')

    def test_pin_read_tolerates_concurrent_link(self):
        directory, marker, parent, store = self.pins()
        pin = store.create(parent, 'deploy-hold', self.lock())
        link = os.link
        fstat, calls = os.fstat, []

        def linking(descriptor):
            calls.append(1)
            if len(calls) == 2:
                link(marker, self.root / 'extra-link')
            return fstat(descriptor)

        with mock.patch.object(deploy_ingress_objects.os, 'fstat', side_effect=linking):
            store.verify(pin)
        self.assertEqual(marker.stat().st_nlink, 3)


class RootOwnerTest(Fixture):
    def test_default_owner_is_root(self):
        directory = self.root / 'objects'
        directory.mkdir(mode=0o700)
        fd = self.open_dir(directory)
        (self.root / 'run').mkdir(mode=0o755)
        (self.root / 'ledger').mkdir(mode=0o755)
        if self.uid != 0:
            for build in (deploy_ingress_objects.ObjectStore, deploy_ingress_objects.PinStore):
                with self.subTest(build=build), self.assertRaises(ValueError):
                    build(fd)
            with self.assertRaises(ValueError):
                deploy_ingress_lock.acquire(self.open_dir(self.root), timeout=0)
            with self.assertRaises(ValueError):
                deploy_ingress_lock.Site(self.open_dir(self.root))
        with as_root(self.uid):
            site = deploy_ingress_lock.Site(self.open_dir(self.root))
            self.addCleanup(site.close)
            lock = deploy_ingress_lock.acquire(self.open_dir(self.root), timeout=0)
            self.addCleanup(lock.release)
            store = deploy_ingress_objects.ObjectStore(fd, site=site)
            self.assertEqual(store.read(store.put(b'x', lock)), b'x')
            self.assertEqual(deploy_ingress_objects.PinStore(fd).owner, 0)
            journal = deploy_ingress_journal.Journal(self.open_dir(self.root / 'ledger'), lock, site=site)
            self.assertEqual((store.owner, lock.owner, site.owner, journal.owner), (0, 0, 0, 0))
            intent = world().init
            journal.publish(intent, deploy_ingress_journal.Source.absent())
            self.assertEqual(journal.read(), intent.ledger.raw)

    def test_root_owned_records_reject_boolean_and_float_numbers(self):
        directory = self.root / 'pins'
        directory.mkdir(mode=0o700)
        marker = self.root / 'deploy-hold'
        marker.write_bytes(b'x')
        marker.chmod(0o644)
        (self.root / 'run').mkdir(mode=0o755)
        with as_root(self.uid):
            site = deploy_ingress_lock.Site(self.open_dir(self.root))
            self.addCleanup(site.close)
            lock = deploy_ingress_lock.acquire(self.open_dir(self.root), timeout=0)
            self.addCleanup(lock.release)
            store = deploy_ingress_objects.PinStore(self.open_dir(directory), site=site)
            pin = store.create(self.open_dir(self.root), 'deploy-hold', lock)
            self.assertEqual((pin['uid'], pin['mode'], pin['bytes']), (0, 0o644, 1))
            store.verify(pin)
            for change in ({'uid': False}, {'uid': 0.0}, {'mode': True}, {'mode': 420.0}, {'bytes': 1.0},
                           {'bytes': True}):
                with self.subTest(change=change), self.assertRaises(ValueError):
                    store.verify(dict(pin, **change))
            objects = self.root / 'objects'
            objects.mkdir(mode=0o700)
            object_store = deploy_ingress_objects.ObjectStore(self.open_dir(objects), site=site)
            ref = object_store.put(b'x', lock)
            for size in (True, 1.0):
                with self.subTest(size=size), self.assertRaises(ValueError):
                    object_store.read(dict(ref, bytes=size))
            for owner in (False, True, -1, 1 << 32, 0.0, '0'):
                with self.subTest(owner=owner), self.assertRaises(ValueError):
                    deploy_ingress_objects.ObjectStore(self.open_dir(objects), owner)


if __name__ == '__main__':
    unittest.main()
