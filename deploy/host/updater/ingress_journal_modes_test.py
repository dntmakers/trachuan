import hashlib
import json
import os
from unittest import mock

from . import deploy_ingress_journal
from . import deploy_ingress_lock
from . import deploy_ingress_objects
from .deploy_ingress_journal import Source
from .ingress_journal_test import NAME, OLD, JournalFixture
from .ingress_store_vectors import forged


TOUCHING = ('open', 'link', 'unlink', 'rename', 'listdir', 'mkdir', 'fchmod', 'write', 'fsync', 'read')


def digest(data):
    return hashlib.sha256(data).hexdigest()


def spaced(raw):
    return json.dumps(json.loads(raw), indent=1).encode() + b'\n'


class JournalModesTest(JournalFixture):
    def untouched(self, call):
        before = sorted(os.listdir(self.directory))
        guards = [mock.patch.object(os, name, side_effect=AssertionError(name)) for name in TOUCHING]
        for guard in guards:
            guard.start()
        try:
            with self.assertRaises(ValueError) as caught:
                call()
        finally:
            for guard in guards:
                guard.stop()
        self.assertNotIsInstance(caught.exception, AssertionError)
        self.assertEqual(sorted(os.listdir(self.directory)), before)
        return caught.exception

    def stores(self):
        for path in ('var/lib/trachuan-deploy/ingress-objects', 'srv/trachuan/state/.deploy-hold-ownership'):
            (self.root / path).mkdir(parents=True, mode=0o700)
        (self.root / 'srv/trachuan/state/holds').mkdir(mode=0o755)
        os.chmod(self.root / 'var/lib/trachuan-deploy/ingress-objects', 0o700)
        stores = deploy_ingress_objects.ProtectedStores(self.descriptor(self.root), self.uid)
        self.addCleanup(stores.close)
        return stores

    def test_four_publication_sources(self):
        journal = self.journal()
        journal.publish(self.w.init, Source.absent())
        journal.checkpoint(self.w.init.ledger.raw, self.w.first)
        journal.checkpoint(self.w.first.raw, self.w.second)
        journal.commit(self.w.second.raw, self.w.committed)
        committed = self.w.committed.raw
        superseding = self.w.close(committed, 'a')
        journal.publish(superseding, Source.committed(committed))
        self.assertEqual(journal.read(), superseding.ledger.raw)
        pending = superseding.ledger.raw
        again = self.w.close(pending, 'b')
        journal.publish(again, Source.pending(pending))
        self.assertEqual(journal.read(), again.ledger.raw)
        self.seed(OLD)
        repair = self.w.repair(OLD)
        journal.publish(repair, Source.corrupt(OLD))
        self.assertEqual(journal.read(), repair.ledger.raw)

    def test_full_chain_matches_reducer_bytes(self):
        journal = self.journal()
        steps = ((lambda: journal.publish(self.w.init, Source.absent()), self.w.init.ledger.raw),
                 (lambda: journal.checkpoint(self.w.init.ledger.raw, self.w.first), self.w.first.raw),
                 (lambda: journal.checkpoint(self.w.first.raw, self.w.second), self.w.second.raw),
                 (lambda: journal.commit(self.w.second.raw, self.w.committed), self.w.committed.raw))
        for write, raw in steps:
            self.assertEqual(write(), digest(raw))
            self.assertEqual(self.ledger.read_bytes(), raw)

    def test_each_write_mode_accepts_only_its_issued_object(self):
        journal = self.journal()
        ledger = self.w.init.ledger
        foreign = (ledger, ledger.raw, None, object(), self.w.first.ledger, self.w.committed.raw)
        for intent in foreign + (self.w.first, self.w.committed, forged(self.w.init)):
            with self.subTest(publish=type(intent).__name__):
                self.untouched(lambda intent=intent: journal.publish(intent, Source.absent()))
        for item in foreign + (self.w.init, self.w.committed, forged(self.w.first)):
            with self.subTest(checkpoint=type(item).__name__):
                self.untouched(lambda item=item: journal.checkpoint(self.w.init.ledger.raw, item))
        for item in foreign + (self.w.init, self.w.first, forged(self.w.committed)):
            with self.subTest(commit=type(item).__name__):
                self.untouched(lambda item=item: journal.commit(self.w.second.raw, item))
        self.assertFalse(hasattr(journal, 'replace'))
        self.assertFalse(self.ledger.exists())

    def test_forged_objects_are_refused_by_every_write_mode(self):
        journal = self.journal()
        self.untouched(lambda: journal.publish(forged(self.w.init), Source.absent()))
        journal.publish(self.w.init, Source.absent())
        self.untouched(lambda: journal.checkpoint(self.w.init.ledger.raw, forged(self.w.first)))
        journal.checkpoint(self.w.init.ledger.raw, self.w.first)
        journal.checkpoint(self.w.first.raw, self.w.second)
        self.untouched(lambda: journal.commit(self.w.second.raw, forged(self.w.committed)))
        self.assertEqual(self.ledger.read_bytes(), self.w.second.raw)

    def test_publication_source_must_match_the_intent(self):
        journal = self.journal()
        committed, pending = self.w.committed.raw, self.w.close(self.w.committed.raw, 'a')
        repair = self.w.repair(OLD)
        cases = ((self.w.init, Source.committed(committed)), (pending, Source.absent()),
                 (pending, Source.pending(committed)), (pending, Source.corrupt(committed)),
                 (pending, Source.committed(self.w.init.ledger.raw)), (repair, Source.corrupt(b'other')),
                 (repair, Source.committed(OLD)), (self.w.repair(committed), Source.corrupt(committed)),
                 (self.w.close(pending.ledger.raw, 'b'), Source.committed(pending.ledger.raw)),
                 (self.w.init, 'absent'))
        for index, (intent, source) in enumerate(cases):
            with self.subTest(index=index):
                self.untouched(lambda intent=intent, source=source: journal.publish(intent, source))
        for kind, raw in (('absent', b'x'), ('committed', None), ('corrupt', 'text'), ('other', b'x'),
                          ('committed', b'x' * 16385)):
            with self.subTest(kind=kind), self.assertRaises(ValueError):
                Source(kind, raw)

    def test_publication_compares_disk_bytes_under_the_lock(self):
        journal = self.journal()
        committed = self.w.committed.raw
        self.seed(committed + b' ')
        with self.assertRaises(deploy_ingress_journal.Conflict):
            journal.publish(self.w.close(committed, 'a'), Source.committed(committed))
        self.assertEqual(self.ledger.read_bytes(), committed + b' ')

    def test_stage_objects_go_only_to_the_active_store_before_the_intent(self):
        journal = self.journal()
        stores = self.stores()
        intent = self.w.staged((b'stage one\n', b'stage two\n'))
        self.untouched(lambda: journal.publish(intent, Source.absent()))
        self.untouched(lambda: journal.publish(intent, Source.absent(), stores.objects))
        order = []
        put, write = stores.objects.put, deploy_ingress_journal.PrivateFile.write

        def record_put(data, lock):
            order.append(('put', data))
            return put(data, lock)

        def record_write(file, data):
            order.append(('ledger', data))
            return write(file, data)

        with mock.patch.object(stores.objects, 'put', side_effect=record_put), \
                mock.patch.object(deploy_ingress_journal.PrivateFile, 'write', autospec=True, side_effect=record_write):
            journal.publish(intent, Source.absent(), stores)
        self.assertEqual(order, [('put', b'stage one\n'), ('put', b'stage two\n'), ('ledger', self.w.init.ledger.raw)])
        for data in intent.stage:
            self.assertEqual(stores.objects.read({'sha256': digest(data), 'bytes': len(data)}), data)

    def test_publication_rechecks_lock_and_disk_after_staging(self):
        stores = self.stores()
        intent = self.w.staged((b'stage one\n',))
        journal = self.journal()
        put = stores.objects.put

        def change_disk(data, lock):
            self.seed(OLD)
            return put(data, lock)

        with mock.patch.object(stores.objects, 'put', side_effect=change_disk):
            with self.assertRaises(deploy_ingress_journal.Conflict):
                journal.publish(intent, Source.absent(), stores)
        self.assertEqual(self.ledger.read_bytes(), OLD)
        self.ledger.unlink()

        def release(data, lock):
            result = put(data, lock)
            self.held.release()
            return result

        with mock.patch.object(stores.objects, 'put', side_effect=release):
            with self.assertRaises(deploy_ingress_lock.NotHeld):
                journal.publish(intent, Source.absent(), stores)
        self.assertFalse(self.ledger.exists())

    def test_checkpoint_writes_only_through_the_reducer_check(self):
        journal = self.journal()
        init = self.w.init.ledger.raw
        journal.publish(self.w.init, Source.absent())
        with self.assertRaises(deploy_ingress_journal.Conflict):
            journal.checkpoint(self.w.first.raw, self.w.second)
        self.untouched(lambda: journal.checkpoint(init, self.w.second))
        self.assertEqual(self.ledger.read_bytes(), init)
        loose = spaced(init)
        self.seed(loose)
        self.untouched(lambda: journal.checkpoint(loose, self.w.advance(loose)))
        self.assertEqual(self.ledger.read_bytes(), loose)
        self.seed(init)
        journal.checkpoint(self.w.init.ledger.raw, self.w.first)
        self.assertEqual(self.ledger.read_bytes(), self.w.first.raw)

    def test_commit_writes_exactly_the_reducer_commit(self):
        journal = self.journal()
        journal.publish(self.w.init, Source.absent())
        journal.checkpoint(self.w.init.ledger.raw, self.w.first)
        with self.assertRaises(deploy_ingress_journal.Conflict):
            journal.commit(self.w.second.raw, self.w.committed)
        self.untouched(lambda: journal.commit(self.w.first.raw, self.w.committed))
        journal.checkpoint(self.w.first.raw, self.w.second)
        journal.commit(self.w.second.raw, self.w.committed)
        self.assertEqual(self.ledger.read_bytes(), self.w.committed.raw)

    def test_repair_checkpoint_and_corrupt_source_flow(self):
        journal = self.journal()
        self.seed(b'')
        repair = self.w.repair(b'')
        journal.publish(repair, Source.corrupt(b''))
        step = self.w.advance(repair.ledger.raw)
        journal.checkpoint(repair.ledger.raw, step)
        self.assertEqual(self.ledger.read_bytes(), step.raw)
        self.assertEqual(os.listdir(self.directory), [NAME])
