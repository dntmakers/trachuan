import os
from pathlib import Path
import tempfile
import unittest

from . import deploy_ingress_lock
from . import deploy_ingress_objects


PAYLOAD = b'payload\n'


def layout(root):
    objects = root / 'var/lib/trachuan-deploy/ingress-objects'
    pins = root / 'srv/trachuan/state/.deploy-hold-ownership'
    markers = root / 'srv/trachuan/state/holds'
    objects.mkdir(parents=True, mode=0o700)
    pins.mkdir(parents=True, mode=0o700)
    markers.mkdir(mode=0o700)
    for path in (markers / 'deploy-hold', root / 'srv/trachuan/state/deploy-hold'):
        path.write_bytes(b'held\n')
        path.chmod(0o644)
    (root / 'run').mkdir(mode=0o755)


class IngressStoreBindingTest(unittest.TestCase):
    def test_closed_stores_refuse_every_operation(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            layout(root)
            root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
            lock = deploy_ingress_lock.acquire(root_fd, os.getuid(), timeout=0)
            try:
                stores = deploy_ingress_objects.ProtectedStores(root_fd, os.getuid())
                ref = stores.objects.put(PAYLOAD, lock)
                pin = stores.pin_hold('marker', lock)
                objects, pins = stores.objects, stores.pins
                stores.close()
                stores.close()
                reused = root / 'reused'
                reused.mkdir(mode=0o700)
                fds = [os.open(reused, os.O_RDONLY | os.O_DIRECTORY) for _ in range(4)]
                try:
                    calls = (lambda: objects.read(ref), lambda: objects.read_raw(ref), lambda: objects.put(PAYLOAD, lock),
                             lambda: objects.put_raw(b'', lock), lambda: objects.remove_temporaries(lock),
                             lambda: objects.directory_fd, lambda: pins.verify(pin), lambda: pins.ids(),
                             lambda: pins.remove(pin['id'], lock), lambda: pins.create(root_fd, 'deploy-hold', lock),
                             lambda: stores.pin_hold('marker', lock), lambda: stores.verify_hold('marker', pin),
                             lambda: stores.site.require(lock))
                    for index, call in enumerate(calls):
                        with self.subTest(index=index), self.assertRaises(ValueError):
                            call()
                    self.assertEqual(os.listdir(reused), [])
                finally:
                    for fd in fds:
                        os.close(fd)
                with deploy_ingress_objects.ProtectedStores(root_fd, os.getuid()) as fresh:
                    self.assertEqual(fresh.objects.read(ref), PAYLOAD)
                    fresh.verify_hold('marker', pin)
            finally:
                lock.release()
                os.close(root_fd)

    def test_fixed_marker_and_canonical_directories(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            layout(root)
            root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
            lock = deploy_ingress_lock.acquire(root_fd, os.getuid(), timeout=0)
            try:
                with deploy_ingress_objects.ProtectedStores(root_fd, os.getuid()) as stores:
                    marker = stores.pin_hold('marker', lock)
                    canonical = stores.pin_hold('canonical', lock)
                    stores.verify_hold('marker', marker)
                    stores.verify_hold('canonical', canonical)
                    with self.assertRaises(ValueError):
                        stores.verify_hold('marker', canonical)
                    with self.assertRaises(ValueError):
                        stores.pin_hold('other', lock)
            finally:
                lock.release()
                os.close(root_fd)

    def test_unsafe_ancestor_refuses_construction(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'var/lib/trachuan-deploy/ingress-objects').mkdir(parents=True, mode=0o700)
            (root / 'srv/trachuan/state/.deploy-hold-ownership').mkdir(parents=True, mode=0o700)
            (root / 'srv/trachuan/state/holds').mkdir(mode=0o700)
            (root / 'srv/trachuan').chmod(0o777)
            root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
            try:
                with self.assertRaises(ValueError):
                    deploy_ingress_objects.ProtectedStores(root_fd, os.getuid())
            finally:
                os.close(root_fd)
