import hashlib
import os
from pathlib import Path
import tempfile
import unittest

from . import deploy_ingress_closure as closure
from . import deploy_ingress_codec as codec
from . import deploy_ingress_lock
from . import deploy_ingress_objects
from . import deploy_ingress_resolver
from .ingress_objects_test import as_root
from .ingress_store_binding_test import layout
from .ingress_vectors import h, state


EMPTY = {'sha256': hashlib.sha256(b'').hexdigest(), 'bytes': 0}
NONCE = h('quarantine')
OBJECTS = 'var/lib/trachuan-deploy/ingress-objects'
PINS = 'srv/trachuan/state/.deploy-hold-ownership'


def quarantine_layout(root):
    for base, kind in ((OBJECTS, 'objects'), (PINS, 'pins')):
        path = root / base
        for name in ('quarantine', NONCE, kind):
            path = path / name
            path.mkdir(mode=0o700)


class ResolverTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.uid = os.getuid()
        layout(self.root)
        quarantine_layout(self.root)
        self.root_fd = self.descriptor(self.root)
        self.stores = deploy_ingress_objects.ProtectedStores(self.root_fd, self.uid)
        self.addCleanup(self.stores.close)
        self.lock = deploy_ingress_lock.acquire(self.root_fd, self.uid, timeout=0)
        self.addCleanup(self.lock.release)
        self.resolver = deploy_ingress_resolver.Resolver(self.stores)

    def descriptor(self, path):
        fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, fd)
        return fd

    def quarantine(self, data=None):
        if data is not None:
            with self.stores.objects.quarantine(NONCE) as store:
                return store.put_raw(data, self.lock)
        with self.stores.pins.quarantine(NONCE) as store:
            return store.create(self.descriptor(self.root / 'srv/trachuan/state/holds'), 'deploy-hold', self.lock)

    def test_active_objects_roots_and_pins(self):
        ref = self.stores.objects.put(b'payload', self.lock)
        for role in ('verification', 'refusal', 'provisioning', 'inventory', 'payload', 'deployment'):
            with self.subTest(role=role):
                self.assertEqual(self.resolver.object(role, ref), b'payload')
        root = {'sha256': ref['sha256'], 'bytes': None}
        self.assertEqual(self.resolver.object('root', root), b'payload')
        for role, value in (('other', ref), ('payload', root), ('root', {'sha256': ref['sha256']}),
                            ('payload', dict(ref, bytes=1.0))):
            with self.subTest(role=role, value=value), self.assertRaises(ValueError):
                self.resolver.object(role, value)
        pin = self.stores.pin_hold('marker', self.lock)
        self.assertIsNone(self.resolver.pin(pin))
        with self.assertRaises(ValueError):
            self.resolver.pin(dict(pin, sha256=h('other')))

    def test_root_read_is_bounded(self):
        large = self.stores.objects.put(b'x' * (closure.ROOT_LIMIT + 1), self.lock)
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            self.resolver.object('root', {'sha256': large['sha256'], 'bytes': None})
        self.assertEqual(caught.exception.reason, 'oversize')
        with self.assertRaises(deploy_ingress_objects.Missing):
            self.resolver.object('root', {'sha256': h('absent'), 'bytes': None})

    def test_empty_payload_is_never_resolved(self):
        empty = self.stores.objects.put_raw(b'', self.lock)
        self.assertEqual(empty, EMPTY)
        with self.assertRaises(ValueError):
            self.resolver.object('payload', dict(EMPTY))
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            self.resolver.object('root', {'sha256': EMPTY['sha256'], 'bytes': None})
        self.assertEqual((caught.exception.reason, caught.exception.data), ('corrupt', b''))

    def test_quarantine_namespace_is_per_store_and_separate_from_active(self):
        empty = self.quarantine(b'')
        opaque = self.quarantine(b'opaque')
        pin = self.quarantine()
        self.assertEqual(empty, EMPTY)
        self.assertEqual(self.resolver.quarantined_object(NONCE, empty), b'')
        self.assertEqual(self.resolver.quarantined_object(NONCE, opaque), b'opaque')
        self.assertIsNone(self.resolver.quarantined_pin(NONCE, pin))
        self.assertTrue((self.root / OBJECTS / 'quarantine' / NONCE / 'objects' / opaque['sha256']).is_file())
        self.assertTrue((self.root / PINS / 'quarantine' / NONCE / 'pins' / pin['id']).is_file())
        with self.assertRaises(deploy_ingress_objects.Missing):
            self.resolver.object('payload', opaque)
        with self.assertRaises(deploy_ingress_objects.Missing):
            self.resolver.pin(pin)
        with self.assertRaises(deploy_ingress_objects.Missing):
            self.resolver.quarantined_object(h('other'), opaque)
        self.assertEqual(self.stores.pins.ids(), [])
        for nonce in ('../' + NONCE, NONCE.upper(), 'quarantine', NONCE[:63], 7):
            with self.subTest(nonce=nonce), self.assertRaises(ValueError):
                self.resolver.quarantined_object(nonce, opaque)
            with self.subTest(nonce=nonce), self.assertRaises(ValueError):
                self.resolver.quarantined_pin(nonce, pin)

    def test_quarantine_directories_must_be_private_and_not_symlinks(self):
        opaque = self.quarantine(b'opaque')
        for path in ('quarantine', 'quarantine/' + NONCE, 'quarantine/' + NONCE + '/objects'):
            with self.subTest(path=path):
                target = self.root / OBJECTS / path
                target.chmod(0o755)
                with self.assertRaises(ValueError):
                    self.resolver.quarantined_object(NONCE, opaque)
                target.chmod(0o700)
        nonce = self.root / OBJECTS / 'quarantine' / NONCE
        nonce.rename(nonce.with_name(h('real')))
        nonce.symlink_to(nonce.with_name(h('real')))
        with self.assertRaises(deploy_ingress_objects.Unreadable) as caught:
            self.resolver.quarantined_object(NONCE, opaque)
        self.assertEqual(caught.exception.reason, 'unsafe')

    def test_closed_stores_refuse_resolution(self):
        ref = self.stores.objects.put(b'payload', self.lock)
        opaque = self.quarantine(b'opaque')
        self.stores.close()
        for call in (lambda: self.resolver.object('payload', ref),
                     lambda: self.resolver.quarantined_object(NONCE, opaque)):
            with self.assertRaises(ValueError):
                call()


class ResolverClosureTest(unittest.TestCase):
    def test_live_refs_through_real_stores(self):
        uid = os.getuid()
        with tempfile.TemporaryDirectory() as tmp, as_root(uid):
            root = Path(tmp)
            layout(root)
            quarantine_layout(root)
            root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
            markers = os.open(root / 'srv/trachuan/state/holds', os.O_RDONLY | os.O_DIRECTORY)
            lock = deploy_ingress_lock.acquire(root_fd, timeout=0)
            try:
                with deploy_ingress_objects.ProtectedStores(root_fd) as stores:
                    resolver = deploy_ingress_resolver.Resolver(stores)
                    held = dict(kind='held', marker=stores.pin_hold('marker', lock), canonical=stores.pin_hold('canonical', lock))
                    value = state()
                    value['holds'] = held
                    live = closure.live_refs(codec.build('Ledger', dict(version=1, state=value, wal=None)), resolver)
                    self.assertEqual(live.pin_ids, frozenset({held['marker']['id'], held['canonical']['id']}))
                    before = b'{"before":1}\n'
                    with stores.objects.quarantine(NONCE) as store:
                        ledger, member = store.put_raw(b'', lock), store.put_raw(before, lock)
                    with stores.pins.quarantine(NONCE) as store:
                        kept = store.create(markers, 'deploy-hold', lock)
                    inventory = stores.objects.put(codec.build('Inventory', dict(
                        version=1, nonce=NONCE, ledger=ledger, objects=[member], pins=[kept])).raw, lock)
                    work = stores.objects.put(codec.build('WorkRoot', dict(version=1, kind='quarantine', inventory=inventory)).raw, lock)
                    value = state('blocked', 'unowned')
                    value.update(roots=[work['sha256']], blocked='quarantine')
                    live = closure.live_refs(codec.build('Ledger', dict(version=1, state=value, wal=None)), resolver)
                    self.assertEqual(live.roots, frozenset({work['sha256']}))
                    self.assertEqual(live.quarantined_objects, frozenset({(NONCE, ledger['sha256']), (NONCE, member['sha256'])}))
                    self.assertEqual(live.quarantined_pins, frozenset({(NONCE, kept['id'])}))
                    self.assertIn(inventory['sha256'], live.object_hashes)
            finally:
                lock.release()
                os.close(markers)
                os.close(root_fd)


if __name__ == '__main__':
    unittest.main()
