import hashlib
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_lock
from . import deploy_ingress_objects


SEQUENCE = ('st_mode', 'st_ino', 'st_dev', 'st_nlink', 'st_uid', 'st_gid', 'st_size')
REPOSITORY = Path(__file__).resolve().parents[3]
PAYLOAD = b'complete payload\n'
EMPTY = hashlib.sha256(b'').hexdigest()
CHILD = r'''
import os, signal, sys
from deploy.host.updater import deploy_ingress_objects as store, deploy_ingress_lock as holds
kind, path, function, index, when = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5]
uid = os.getuid()
root = os.open(sys.argv[6], os.O_RDONLY | os.O_DIRECTORY)
site, lock = holds.Site(root, uid), holds.acquire(root, uid, timeout=0)
if kind == 'object':
    action = lambda: store.ObjectStore(os.open(path, os.O_RDONLY | os.O_DIRECTORY), uid, site).put(b'complete payload\n', lock)
else:
    pins = store.PinStore(os.open(os.path.join(path, 'pins'), os.O_RDONLY | os.O_DIRECTORY), uid, site)
    parent = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    action = lambda: pins.create(parent, 'deploy-hold', lock)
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
for name in ('fchmod', 'write', 'fsync', 'link', 'unlink'):
    setattr(os, name, wrap(name, getattr(os, name)))
action()
sys.exit(3)
'''


def restat(real, **changes):
    fields = list(real)
    extra = {name: getattr(real, name) for name in dir(real) if name.startswith('st_') and name not in SEQUENCE}
    for name, value in changes.items():
        if name in SEQUENCE:
            fields[SEQUENCE.index(name)] = value
        else:
            extra[name] = value
    return os.stat_result(fields, extra)


def as_root(uid):
    fstat = os.fstat

    def fake(descriptor):
        real = fstat(descriptor)
        return restat(real, st_uid=0, st_gid=0) if real.st_uid == uid else real
    return mock.patch.object(os, 'fstat', side_effect=fake)


def crash(kind, path, function, index, when, root):
    env = dict(os.environ, PYTHONDONTWRITEBYTECODE='1')
    return subprocess.run([sys.executable, '-c', CHILD, kind, str(path), function, str(index), when, str(root)],
                          cwd=REPOSITORY, env=env, capture_output=True, timeout=60).returncode


class Fixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.uid = os.getuid()
        self._site = self._lock = None

    def open_dir(self, path):
        fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, fd)
        return fd

    def site(self):
        if self._site is None:
            (self.root / 'run').mkdir(mode=0o755, exist_ok=True)
            self._site = deploy_ingress_lock.Site(self.open_dir(self.root), self.uid)
            self.addCleanup(self._site.close)
        return self._site

    def held(self):
        self.site()
        return deploy_ingress_lock.acquire(self.open_dir(self.root), self.uid, timeout=0)

    def lock(self):
        if self._lock is None:
            self._lock = self.held()
            self.addCleanup(self._lock.release)
        return self._lock

    def objects(self):
        directory = self.root / 'objects'
        directory.mkdir(mode=0o700, exist_ok=True)
        return directory, deploy_ingress_objects.ObjectStore(self.open_dir(directory), self.uid, self.site())

    def pins(self, content=b'held\n'):
        directory = self.root / 'pins'
        directory.mkdir(mode=0o700, exist_ok=True)
        marker = self.root / 'deploy-hold'
        if not marker.exists():
            marker.write_bytes(content)
            marker.chmod(0o644)
        parent = self.open_dir(self.root)
        return directory, marker, parent, deploy_ingress_objects.PinStore(self.open_dir(directory), self.uid, self.site())

    def interrupted_sync(self, failing):
        fsync, calls = os.fsync, []

        def sync(descriptor):
            calls.append(descriptor)
            if len(calls) == failing:
                raise OSError('injected')
            fsync(descriptor)
        return mock.patch.object(deploy_ingress_objects.os, 'fsync', side_effect=sync)


class IngressObjectsTest(Fixture):
    def test_directory_walk_rejects_symlink_and_writable_ancestor(self):
        (self.root / 'state' / 'objects').mkdir(mode=0o700, parents=True)
        (self.root / 'state').chmod(0o700)
        root_fd = self.open_dir(self.root)
        os.close(deploy_ingress_objects.open_directory(root_fd, ('state', 'objects'), self.uid, True))
        (self.root / 'state').chmod(0o777)
        with self.assertRaises(ValueError):
            deploy_ingress_objects.open_directory(root_fd, ('state', 'objects'), self.uid, True)
        (self.root / 'state').chmod(0o700)
        (self.root / 'alias').symlink_to(self.root / 'state')
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            deploy_ingress_objects.open_directory(root_fd, ('alias', 'objects'), self.uid, True)
        self.assertEqual(caught.exception.reason, 'unsafe')
        self.assertNotIsInstance(caught.exception, OSError)
        with self.assertRaises(deploy_ingress_objects.Missing):
            deploy_ingress_objects.open_directory(root_fd, ('absent', 'objects'), self.uid, True)

    def test_object_roundtrip_and_corruption_fail_closed(self):
        directory, store = self.objects()
        ref = store.put(b'payload', self.lock())
        self.assertEqual(ref, {'sha256': hashlib.sha256(b'payload').hexdigest(), 'bytes': 7})
        self.assertEqual(store.read(ref), b'payload')
        (directory / ref['sha256']).write_bytes(b'changed')
        with self.assertRaises(ValueError):
            store.read(ref)

    def test_object_read_accepts_access_time_change(self):
        _, store = self.objects()
        ref = store.put(b'payload', self.lock())
        fstat, count = os.fstat, []

        def changed_atime(descriptor):
            real = fstat(descriptor)
            count.append(1)
            if len(count) == 2:
                return restat(real, st_atime_ns=real.st_atime_ns + 10 ** 9, st_atime=real.st_atime + 1)
            return real

        with mock.patch.object(deploy_ingress_objects.os, 'fstat', side_effect=changed_atime):
            self.assertEqual(store.read(ref), b'payload')

    def test_references_reject_boolean_size_and_symlink(self):
        directory, store = self.objects()
        ref = store.put(b'x', self.lock())
        for size in (True, 1.0):
            with self.subTest(size=size), self.assertRaises(ValueError):
                store.read(dict(ref, bytes=size))
        target = directory / ref['sha256']
        target.unlink()
        target.symlink_to('/dev/null')
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            store.read(ref)
        self.assertEqual(caught.exception.reason, 'unsafe')
        self.assertNotIsInstance(caught.exception, OSError)

    def test_existing_corrupt_object_is_never_replaced(self):
        directory, store = self.objects()
        target = directory / hashlib.sha256(b'payload').hexdigest()
        target.write_bytes(b'corrupt')
        target.chmod(0o600)
        with self.assertRaises(ValueError):
            store.put(b'payload', self.lock())
        self.assertEqual(target.read_bytes(), b'corrupt')

    def test_empty_raw_evidence_is_distinct_from_normal_object(self):
        _, store = self.objects()
        ref = store.put_raw(b'', self.lock())
        self.assertEqual(ref, {'sha256': EMPTY, 'bytes': 0})
        self.assertEqual(store.read(ref, raw=True), b'')
        self.assertEqual(store.read_raw(ref), b'')
        with self.assertRaises(ValueError):
            store.read(ref)
        with self.assertRaises(ValueError):
            store.put(b'', self.lock())

    def test_absent_raw_object_is_broken_evidence_not_empty(self):
        directory, store = self.objects()
        ref = store.put_raw(b'', self.lock())
        (directory / EMPTY).unlink()
        with self.assertRaises(deploy_ingress_objects.Missing) as caught:
            store.read_raw(ref)
        self.assertIsInstance(caught.exception, ValueError)
        self.assertNotIsInstance(caught.exception, OSError)
        with self.assertRaises(deploy_ingress_objects.Missing):
            store.read({'sha256': hashlib.sha256(b'x').hexdigest(), 'bytes': 1})

    def test_raw_reference_bounds_match_wire(self):
        directory, store = self.objects()
        (directory / ('a' * 64)).write_bytes(b'')
        (directory / ('a' * 64)).chmod(0o600)
        for ref in ({'sha256': 'a' * 64, 'bytes': 0}, {'sha256': EMPTY, 'bytes': -1},
                    {'sha256': EMPTY, 'bytes': 16777217}, {'sha256': EMPTY, 'bytes': False},
                    {'sha256': EMPTY.upper(), 'bytes': 0}, {'sha256': EMPTY, 'bytes': 0, 'extra': 1}):
            with self.subTest(ref=ref), self.assertRaises(ValueError):
                store.read_raw(ref)
        with self.assertRaises(ValueError):
            store.read(ref, raw=1)
        with self.assertRaises(ValueError):
            store.put_raw(bytearray(b'x'), self.lock())
        raw = store.put_raw(b'opaque', self.lock())
        self.assertEqual(store.read(raw), b'opaque')

    def test_pin_retains_exact_inode_when_name_is_removed(self):
        directory, marker, parent, store = self.pins()
        pin = store.create(parent, 'deploy-hold', self.lock())
        marker.unlink()
        store.verify(pin)
        self.assertEqual((directory / pin['id']).read_bytes(), b'held\n')
        with self.assertRaises(ValueError):
            store.verify(dict(pin, bytes=True))

    def test_pin_refuses_source_name_replaced_during_link(self):
        directory, marker, parent, store = self.pins()
        link = os.link

        def replace_source(*args, **kwargs):
            link(*args, **kwargs)
            marker.rename(self.root / 'old-marker')
            marker.write_bytes(b'held\n')
            marker.chmod(0o644)

        with mock.patch.object(deploy_ingress_objects.os, 'link', side_effect=replace_source):
            with self.assertRaises(ValueError):
                store.create(parent, 'deploy-hold', self.lock())
        self.assertEqual(list(directory.iterdir()), [])

    def test_pin_sync_failure_keeps_source_and_retry_succeeds(self):
        directory, marker, parent, store = self.pins()
        with self.interrupted_sync(2), self.assertRaises(OSError):
            store.create(parent, 'deploy-hold', self.lock())
        self.assertEqual(marker.read_bytes(), b'held\n')
        self.assertEqual(list(directory.iterdir()), [])
        store.verify(store.create(parent, 'deploy-hold', self.lock()))

    def test_pin_rejects_boolean_byte_count(self):
        _, _, parent, store = self.pins(b'x')
        pin = store.create(parent, 'deploy-hold', self.lock())
        with self.assertRaises(ValueError):
            store.verify(dict(pin, bytes=True))

    def test_pin_shape_matches_wire(self):
        _, _, parent, store = self.pins()
        pin = store.create(parent, 'deploy-hold', self.lock())
        self.assertEqual(set(pin), {'id', 'dev', 'ino', 'uid', 'mode', 'bytes', 'sha256'})
        self.assertEqual((pin['mode'], pin['bytes'], pin['uid']), (0o644, 5, self.uid))
        for change in ({'dev': int(pin['dev'])}, {'ino': '0' + pin['ino']}, {'ino': '1' + '0' * 20},
                       {'mode': 0o600}, {'uid': self.uid + 1}, {'id': pin['id'].upper()}, {'extra': 1}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                store.verify(dict(pin, **change))
        with self.assertRaises(ValueError):
            store.create(parent, 'other-hold', self.lock())

    def test_interrupted_write_is_removed_and_can_be_retried(self):
        directory, store = self.objects()
        with mock.patch.object(deploy_ingress_objects.os, 'write', side_effect=OSError('injected')):
            with self.assertRaises(OSError):
                store.put(b'payload', self.lock())
        self.assertEqual(list(directory.iterdir()), [])
        self.assertEqual(store.read(store.put(b'payload', self.lock())), b'payload')

    def test_partial_writes_are_completed_before_publish(self):
        _, store = self.objects()
        write = os.write
        with mock.patch.object(deploy_ingress_objects.os, 'write', side_effect=lambda f, data: write(f, data[:1])):
            ref = store.put(b'payload', self.lock())
        self.assertEqual(store.read(ref), b'payload')

    def test_publish_failure_can_be_retried_without_changing_existing_data(self):
        directory, store = self.objects()
        with mock.patch.object(deploy_ingress_objects.os, 'link', side_effect=OSError('injected')):
            with self.assertRaises(OSError):
                store.put(b'payload', self.lock())
        self.assertEqual(list(directory.iterdir()), [])
        self.assertEqual(store.read(store.put(b'payload', self.lock())), b'payload')

    def test_interrupted_directory_sync_keeps_published_object_for_retry(self):
        directory, store = self.objects()
        with self.interrupted_sync(2), self.assertRaises(OSError):
            store.put(b'payload', self.lock())
        ref = store.put(b'payload', self.lock())
        self.assertEqual(store.read(ref), b'payload')
        self.assertEqual([entry.name for entry in directory.iterdir()], [ref['sha256']])

    def test_failed_object_sync_can_be_retried(self):
        directory, store = self.objects()
        with self.interrupted_sync(1), self.assertRaises(OSError):
            store.put(b'payload', self.lock())
        self.assertEqual(list(directory.iterdir()), [])
        self.assertEqual(store.read(store.put(b'payload', self.lock())), b'payload')

    def test_object_rejects_unsafe_mode(self):
        directory, store = self.objects()
        ref = store.put(b'payload', self.lock())
        (directory / ref['sha256']).chmod(0o644)
        with self.assertRaises(ValueError):
            store.read(ref)


class IngressObjectCrashTest(Fixture):
    def test_killed_object_writer_leaves_absent_or_complete_object(self):
        cuts = (('fchmod', 1, 'before', False, 1), ('write', 1, 'after', False, 1), ('fsync', 1, 'before', False, 1),
                ('fsync', 1, 'after', False, 1), ('link', 1, 'after', True, 1),
                ('fsync', 2, 'before', True, 1), ('fsync', 2, 'after', True, 1),
                ('unlink', 1, 'after', True, 0))
        ref = {'sha256': hashlib.sha256(PAYLOAD).hexdigest(), 'bytes': len(PAYLOAD)}
        site = self.site()
        for function, index, when, visible, leftovers in cuts:
            with self.subTest(cut=(function, index, when)):
                directory = self.root / f'{function}-{index}-{when}'
                directory.mkdir(mode=0o700)
                self.assertEqual(crash('object', directory, function, index, when, self.root), -signal.SIGKILL)
                temporaries = [name for name in os.listdir(directory) if name.startswith('.')]
                self.assertEqual(len(temporaries), leftovers)
                store = deploy_ingress_objects.ObjectStore(self.open_dir(directory), self.uid, site)
                if visible:
                    self.assertEqual(store.read(ref), PAYLOAD)
                else:
                    with self.assertRaises(deploy_ingress_objects.Missing):
                        store.read(ref)
                with self.held() as lock:
                    self.assertEqual(store.put(PAYLOAD, lock), ref)
                    self.assertEqual(store.remove_temporaries(lock), leftovers)
                self.assertEqual(os.listdir(directory), [ref['sha256']])
                self.assertEqual(store.read(ref), PAYLOAD)

    def test_temporary_cleanup_never_follows_or_touches_foreign_names(self):
        directory, store = self.objects()
        lock = self.lock()
        victim = self.root / 'victim'
        victim.write_bytes(b'keep')
        (directory / 'notes').write_bytes(b'foreign')
        (directory / ('.' + 'b' * 64)).symlink_to(victim)
        with self.assertRaises(ValueError):
            store.remove_temporaries(lock)
        self.assertEqual(victim.read_bytes(), b'keep')
        (directory / ('.' + 'b' * 64)).unlink()
        (directory / ('.' + 'c' * 64)).write_bytes(b'par')
        self.assertEqual(store.remove_temporaries(lock), 1)
        self.assertEqual(sorted(os.listdir(directory)), ['notes'])

    def test_killed_pin_writer_never_disturbs_marker(self):
        cuts = (('link', 1, 'before', 0), ('link', 1, 'after', 1), ('fsync', 1, 'before', 1),
                ('fsync', 1, 'after', 1), ('fsync', 2, 'before', 1), ('fsync', 2, 'after', 1))
        site = self.site()
        for function, index, when, orphans in cuts:
            with self.subTest(cut=(function, index, when)):
                base = self.root / f'{function}-{index}-{when}'
                (base / 'pins').mkdir(mode=0o700, parents=True)
                marker = base / 'deploy-hold'
                marker.write_bytes(b'held\n')
                marker.chmod(0o644)
                inode = marker.stat().st_ino
                self.assertEqual(crash('pin', base, function, index, when, self.root), -signal.SIGKILL)
                self.assertEqual((marker.read_bytes(), marker.stat().st_ino), (b'held\n', inode))
                store = deploy_ingress_objects.PinStore(self.open_dir(base / 'pins'), self.uid, site)
                leftover = store.ids()
                self.assertEqual(len(leftover), orphans)
                for name in leftover:
                    self.assertEqual(((base / 'pins' / name).read_bytes(), (base / 'pins' / name).stat().st_ino),
                                     (b'held\n', inode))
                with self.held() as lock:
                    pin = store.create(self.open_dir(base), 'deploy-hold', lock)
                    for name in leftover:
                        store.remove(name, lock)
                self.assertEqual(store.ids(), [pin['id']])
                store.verify(pin)
                self.assertEqual(marker.stat().st_nlink, 2)


class IngressAncestorTest(Fixture):
    def layout(self, mode=0o755):
        for path in ('var/lib/trachuan-deploy/ingress-objects', 'srv/trachuan/state/.deploy-hold-ownership',
                     'srv/trachuan/state/holds'):
            (self.root / path).mkdir(parents=True, mode=0o700, exist_ok=True)
        for path in ('var', 'var/lib', 'var/lib/trachuan-deploy', 'srv', 'srv/trachuan', 'srv/trachuan/state',
                     'srv/trachuan/state/holds'):
            (self.root / path).chmod(mode)
        for path in ('srv/trachuan/state/holds/deploy-hold', 'srv/trachuan/state/deploy-hold'):
            (self.root / path).write_bytes(b'held\n')
            (self.root / path).chmod(0o644)
        (self.root / 'run').mkdir(mode=0o755, exist_ok=True)
        return self.open_dir(self.root)

    def test_owner_is_checked_at_every_component(self):
        root_fd = self.layout()
        fstat = os.fstat
        for depth in range(5):
            calls = []

            def foreign(descriptor, depth=depth, calls=calls):
                real = fstat(descriptor)
                calls.append(1)
                return restat(real, st_uid=real.st_uid + 1) if len(calls) == depth + 1 else real

            with self.subTest(depth=depth), self.assertRaises(ValueError):
                with mock.patch.object(deploy_ingress_objects.os, 'fstat', side_effect=foreign):
                    deploy_ingress_objects.open_directory(
                        root_fd, ('var', 'lib', 'trachuan-deploy', 'ingress-objects'), self.uid, True)
        with self.assertRaises(ValueError):
            deploy_ingress_objects.ProtectedStores(root_fd, self.uid + 1)
        objects = self.open_dir(self.root / 'var/lib/trachuan-deploy/ingress-objects')
        with self.assertRaises(ValueError):
            deploy_ingress_objects.ObjectStore(objects, self.uid + 1)
        with self.assertRaises(ValueError):
            deploy_ingress_objects.PinStore(objects, self.uid + 1)

    def test_mode_rules_for_ancestors_and_private_stores(self):
        cases = (('srv/trachuan', 0o775), ('var/lib', 0o757), ('srv/trachuan/state/holds', 0o770),
                 ('var/lib/trachuan-deploy/ingress-objects', 0o750),
                 ('srv/trachuan/state/.deploy-hold-ownership', 0o755))
        for path, mode in cases:
            with self.subTest(path=path):
                root_fd = self.layout()
                (self.root / path).chmod(mode)
                with self.assertRaises(ValueError):
                    deploy_ingress_objects.ProtectedStores(root_fd, self.uid)
                (self.root / path).chmod(0o700 if path.endswith(('objects', 'ownership')) else 0o755)
                deploy_ingress_objects.ProtectedStores(root_fd, self.uid).close()

    def test_symlinked_or_non_directory_ancestor_is_refused_without_fd_leak(self):
        root_fd = self.layout()
        before = len(os.listdir('/dev/fd'))
        state = self.root / 'srv/trachuan/state'
        state.rename(self.root / 'srv/trachuan/real-state')
        state.symlink_to(self.root / 'srv/trachuan/real-state')
        for make in (lambda: None, lambda: (state.unlink(), state.write_bytes(b''))):
            make()
            with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
                deploy_ingress_objects.ProtectedStores(root_fd, self.uid)
            self.assertEqual(caught.exception.reason, 'unsafe')
        for name in ('', '.', '..', 'a/b', 3):
            with self.subTest(name=name), self.assertRaises(ValueError):
                deploy_ingress_objects.open_directory(root_fd, ('srv', name), self.uid)
        self.assertEqual(len(os.listdir('/dev/fd')), before)

    def test_bound_stores_use_canonical_names_and_close(self):
        root_fd = self.layout()
        lock = self.lock()
        before = len(os.listdir('/dev/fd'))
        with deploy_ingress_objects.ProtectedStores(root_fd, self.uid) as stores:
            ref = stores.objects.put(PAYLOAD, lock)
            marker = stores.pin_hold('marker', lock)
            stores.verify_hold('marker', marker)
            self.assertGreater(len(os.listdir('/dev/fd')), before)
        self.assertEqual(len(os.listdir('/dev/fd')), before)
        self.assertTrue((self.root / 'var/lib/trachuan-deploy/ingress-objects' / ref['sha256']).exists())
        self.assertTrue((self.root / 'srv/trachuan/state/.deploy-hold-ownership' / marker['id']).exists())
        (self.root / 'srv/trachuan/state/holds/deploy-hold').unlink()
        with deploy_ingress_objects.ProtectedStores(root_fd, self.uid) as stores:
            with self.assertRaises(ValueError):
                stores.verify_hold('marker', marker)
            stores.pins.verify(marker)


if __name__ == '__main__':
    unittest.main()
