import contextlib
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_journal
from . import deploy_ingress_lock
from . import deploy_ingress_objects
from .ingress_objects_test import Fixture
from .ingress_store_vectors import world


NONCE = 'd' * 64
TOUCHING = ('open', 'link', 'unlink', 'rename', 'listdir', 'mkdir', 'fchmod', 'write', 'fsync')


class StoreLockTest(Fixture):
    def setUp(self):
        super().setUp()
        self.world = world()
        self.directory, self.store = self.objects()
        self.pin_directory, self.marker, self.parent, self.pin_store = self.pins()
        self.ref = self.store.put(b'payload', self.lock())
        self.pin = self.pin_store.create(self.parent, 'deploy-hold', self.lock())
        quarantine = self.directory
        for name in ('quarantine', NONCE, 'objects'):
            quarantine = quarantine / name
            quarantine.mkdir(mode=0o700)
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        self.quarantined = stack.enter_context(self.store.quarantine(NONCE))
        (self.directory / ('.' + 'c' * 64)).write_bytes(b'par')
        ledger = self.root / 'ledger'
        ledger.mkdir(mode=0o755)
        self.ledger = self.open_dir(ledger)

    def foreign(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        other = Path(temporary.name)
        (other / 'run').mkdir(mode=0o755)
        lock = deploy_ingress_lock.acquire(self.open_dir(other), self.uid, timeout=0)
        self.addCleanup(lock.release)
        return lock

    def released(self):
        self._lock.release()
        self._lock = None
        lock = self.held()
        lock.release()
        return lock

    def snapshot(self):
        paths = (self.directory, self.directory / 'quarantine' / NONCE / 'objects', self.pin_directory, self.root / 'ledger')
        return {path: sorted(os.listdir(path)) for path in paths}

    def mutations(self, lock):
        def journal():
            return deploy_ingress_journal.Journal(self.ledger, lock, self.uid, site=self.site()).publish(
                self.world.init, deploy_ingress_journal.Source.absent())
        return {'put': lambda: self.store.put(b'other', lock), 'put_raw': lambda: self.store.put_raw(b'', lock),
                'cleanup': lambda: self.store.remove_temporaries(lock),
                'pin_create': lambda: self.pin_store.create(self.parent, 'deploy-hold', lock),
                'pin_remove': lambda: self.pin_store.remove(self.pin['id'], lock),
                'quarantine_put': lambda: self.quarantined.put_raw(b'', lock), 'journal': journal}

    def refused(self, lock):
        before = self.snapshot()
        guards = [mock.patch.object(os, name, side_effect=AssertionError(name)) for name in TOUCHING]
        for label, call in self.mutations(lock).items():
            with self.subTest(label=label):
                for guard in guards:
                    guard.start()
                try:
                    with self.assertRaises(ValueError) as caught:
                        call()
                    self.assertNotIsInstance(caught.exception, AssertionError)
                finally:
                    for guard in guards:
                        guard.stop()
        self.assertEqual(self.snapshot(), before)

    def test_missing_or_forged_capability_refuses_before_any_filesystem_access(self):
        for lock in (None, 3, object()):
            with self.subTest(lock=lock):
                self.refused(lock)

    def test_capability_for_another_lock_file_refuses_before_any_filesystem_access(self):
        self.refused(self.foreign())

    def test_released_capability_refuses_before_any_filesystem_access(self):
        self.refused(self.released())

    def test_store_without_lock_binding_refuses_mutation(self):
        store = deploy_ingress_objects.ObjectStore(self.open_dir(self.directory), self.uid)
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            store.put(b'other', self.lock())
        self.assertEqual(store.read(self.ref), b'payload')
        with self.assertRaises(ValueError):
            deploy_ingress_objects.ObjectStore(self.open_dir(self.directory), self.uid, object())

    def test_reads_need_no_lock(self):
        self._lock.release()
        self._lock = None
        self.assertEqual(self.store.read(self.ref), b'payload')
        self.pin_store.verify(self.pin)
        self.assertEqual(self.pin_store.ids(), [self.pin['id']])
        with self.store.quarantine(NONCE) as store:
            with self.assertRaises(deploy_ingress_objects.Missing):
                store.read_raw({'sha256': self.ref['sha256'], 'bytes': 7})

    def test_held_capability_allows_every_mutation(self):
        results = {label: call() for label, call in self.mutations(self.lock()).items()}
        self.assertEqual(results['cleanup'], 1)
        self.assertEqual(self.pin_store.ids(), sorted([results['pin_create']['id']]))
        self.assertEqual(self.quarantined.read_raw(results['quarantine_put']), b'')
        self.assertEqual(os.listdir(self.root / 'ledger'), [deploy_ingress_journal.NAME])


if __name__ == '__main__':
    unittest.main()
