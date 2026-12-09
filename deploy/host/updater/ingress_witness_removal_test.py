import functools
import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_closure
from . import deploy_ingress_codec
from . import deploy_ingress_files
from . import deploy_ingress_hold_links
from . import deploy_ingress_lock
from . import deploy_ingress_objects
from . import deploy_ingress_reducer
from . import deploy_ingress_resolver
from . import deploy_ingress_witness
from .deploy_ingress_journal import Source
from .ingress_objects_test import restat
from .deploy_ingress_attempt import build_attempt
from .ingress_store_vectors import enablement_ledger, held_ledger
from .ingress_witness_test import CLAIM, HELD, WitnessFixture, gate, layout


ASIDE = ('.marker.', '.canonical.')


class RemovalOrderTest(WitnessFixture):
    def asides(self):
        return [name for name in os.listdir(self.pins_dir) if name.startswith(ASIDE)]

    def recorded(self, call):
        unlink, fsync, rename, events = os.unlink, os.fsync, os.rename, []
        names = {self.state.stat().st_ino: 'state', (self.state / 'holds').stat().st_ino: 'holds',
                 self.pins_dir.stat().st_ino: 'pins', self.claim_path.parent.stat().st_ino: 'claims'}
        check = gate(self.root)

        def seen():
            self.assertNotEqual(check(), 255)

        def record_unlink(name, *args, **kwargs):
            if 'dir_fd' not in kwargs:
                return unlink(name, *args, **kwargs)
            seen()
            folder = names.get(os.fstat(kwargs['dir_fd']).st_ino, '?')
            events.append(('unlink', folder, 'pin' if len(name) == 64 else 'aside' if name.startswith(ASIDE) else name))
            return unlink(name, *args, **kwargs)

        def record_fsync(descriptor):
            seen()
            info = os.fstat(descriptor)
            events.append(('fsync', names.get(info.st_ino, '?') if stat.S_ISDIR(info.st_mode) else 'file'))
            return fsync(descriptor)

        def record_rename(*args, **kwargs):
            seen()
            result = rename(*args, **kwargs)
            seen()
            return result

        with mock.patch.object(os, 'unlink', side_effect=record_unlink), mock.patch.object(os, 'fsync', side_effect=record_fsync), \
                mock.patch.object(os, 'rename', side_effect=record_rename):
            result = call()
        seen()
        return result, events

    def test_void_removes_claim_syncs_then_both_pins(self):
        self.started()
        result, events = self.recorded(lambda: self.w.void(None, None, self.lock, receipt_enables=False))
        self.assertEqual(result, 'void')
        self.assertEqual(events, [('unlink', 'claims', CLAIM), ('fsync', 'claims'), ('unlink', 'pins', 'pin'),
                                  ('unlink', 'pins', 'pin'), ('fsync', 'pins')])
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
        self.assertEqual(self.w.void(None, None, self.lock, receipt_enables=False), 'absent')

    def test_void_drops_only_the_pins_its_claim_names(self):
        self.started()
        stray, other = self.w.create_pins(self.lock)
        self.assertEqual(self.w.void(None, None, self.lock, receipt_enables=False), 'void')
        self.assertEqual(self.pin_names(), sorted([stray['id'], other['id']]))
        self.claim_path.write_bytes(b'{}\n')
        self.claim_path.chmod(0o600)
        self.assertEqual(self.w.void(None, None, self.lock, receipt_enables=False), 'malformed')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, sorted([stray['id'], other['id']])))

    def test_void_refuses_a_claim_that_resume_would_roll_back(self):
        for marker_only in (False, True):
            with self.subTest(marker_only=marker_only):
                for path in (self.marker, self.canonical):
                    if path.exists():
                        path.unlink()
                if self.claim_path.exists():
                    self.claims.delete(self.lock)
                if marker_only:
                    self.started(first_linked=True)
                else:
                    self.claimed()
                before = (sorted(os.listdir(self.pins_dir)), self.claim_path.read_bytes())
                with self.assertRaises(ValueError):
                    self.w.void(None, None, self.lock, receipt_enables=False)
                self.assertEqual((sorted(os.listdir(self.pins_dir)), self.claim_path.read_bytes()), before)
                self.assertEqual(self.canonical.stat().st_nlink, 2)
        self.assertEqual(self.w.rollback(None, None, self.lock, receipt_enables=False), 'cleared')

    def test_void_allows_foreign_marker(self):
        self.started(first_linked=True)
        self.foreign(self.marker)
        self.assertEqual(self.w.void(None, None, self.lock, receipt_enables=False), 'void')
        self.assertEqual([path.stat().st_nlink for path in (self.marker, self.canonical)], [1, 1])

    def test_legacy_rollback_removes_links_then_claim_then_pins(self):
        self.claimed()
        result, events = self.recorded(lambda: self.w.rollback(None, None, self.lock, receipt_enables=False))
        self.assertEqual(result, 'cleared')
        self.assertEqual(events, [('unlink', 'pins', 'aside'), ('fsync', 'holds'), ('fsync', 'pins'),
                                  ('unlink', 'pins', 'aside'), ('fsync', 'state'), ('fsync', 'pins'),
                                  ('unlink', 'claims', CLAIM), ('fsync', 'claims'),
                                  ('unlink', 'pins', 'pin'), ('unlink', 'pins', 'pin'), ('fsync', 'pins')])
        self.assertFalse(self.marker.exists() or self.canonical.exists() or self.claim_path.exists())
        self.assertEqual((self.pin_names(), self.asides()), ([], []))

    def test_rollback_never_removes_a_foreign_hold(self):
        self.started(first_linked=True)
        self.foreign(self.marker)
        before = (self.canonical.stat().st_ino, self.marker.stat().st_ino)
        with self.assertRaises(ValueError):
            self.w.rollback(None, None, self.lock, receipt_enables=False)
        self.assertEqual((self.canonical.stat().st_ino, self.marker.stat().st_ino), before)
        self.assertTrue(self.claim_path.exists())
        self.claims.delete(self.lock)
        self.marker.unlink()
        self.assertEqual(self.w.rollback(None, None, self.lock, receipt_enables=False), 'absent')
        self.assertTrue(self.canonical.exists())

    def swapping(self, path, swapped):
        rename = os.rename

        def swap(source, destination, *args, **kwargs):
            if source == 'deploy-hold' and os.fstat(kwargs['src_dir_fd']).st_ino == path.parent.stat().st_ino and not swapped:
                path.unlink()
                swapped.append(self.foreign(path))
            return rename(source, destination, *args, **kwargs)
        return mock.patch.object(os, 'rename', side_effect=swap)

    def test_hold_swapped_before_rename_is_restored_and_the_claim_voided(self):
        for target in ('canonical', 'marker'):
            with self.subTest(target=target):
                for path in (self.marker, self.canonical):
                    if path.exists():
                        path.unlink()
                self.claimed()
                path, swapped = getattr(self, target), []
                with self.swapping(path, swapped):
                    result, _ = self.recorded(lambda: self.w.rollback(None, None, self.lock, receipt_enables=False))
                self.assertEqual(result, 'void')
                self.assertEqual((path.stat().st_ino, path.read_bytes(), path.stat().st_nlink), (swapped[0], HELD, 1))
                self.assertEqual((self.claim_path.exists(), self.pin_names(), self.asides()), (False, [], []))

    def test_foreign_hold_found_at_removal_stays_in_place(self):
        self.claimed()
        holds = (self.state / 'holds').stat().st_ino
        swapped, renames = [], []
        real = {name: getattr(os, name) for name in ('fsync', 'rename', 'link', 'unlink')}

        def watched(name):
            def call(*args, **kwargs):
                if swapped:
                    self.assertTrue(self.canonical.exists())
                if name == 'rename':
                    renames.append(args[0])
                result = real[name](*args, **kwargs)
                if name == 'fsync' and not swapped and os.fstat(args[0]).st_ino == holds:
                    self.canonical.unlink()
                    swapped.append(self.foreign(self.canonical))
                if swapped:
                    self.assertTrue(self.canonical.exists())
                return result
            return call

        patches = [mock.patch.object(os, name, side_effect=watched(name)) for name in real]
        for patch in patches:
            patch.start()
        try:
            self.assertEqual(self.w.rollback(None, None, self.lock, receipt_enables=False), 'void')
        finally:
            for patch in patches:
                patch.stop()
        self.assertEqual(renames, ['deploy-hold'])
        self.assertEqual((self.canonical.stat().st_ino, self.canonical.stat().st_nlink), (swapped[0], 1))
        self.assertEqual((self.claim_path.exists(), self.pin_names(), self.asides()), (False, [], []))

    def test_own_aside_is_never_linked_back_once_the_claim_is_gone(self):
        self.claimed()
        unlink, count = os.unlink, []

        def broken(name, *args, **kwargs):
            if name.startswith(ASIDE):
                count.append(name)
                if len(count) == 2:
                    raise OSError('injected crash after the marker aside')
            return unlink(name, *args, **kwargs)

        with mock.patch.object(os, 'unlink', side_effect=broken), self.assertRaises(OSError):
            self.w.rollback(None, None, self.lock, receipt_enables=False)
        self.assertEqual((len(self.asides()), self.marker.exists(), self.canonical.exists()), (1, False, False))
        self.claim_path.unlink()
        self.claim_path.write_bytes(b'{}\n')
        self.claim_path.chmod(0o600)
        self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'malformed')
        self.w.collect(self.lock)
        self.assertEqual((self.asides(), self.pin_names(), self.marker.exists(), self.canonical.exists()), ([], [], False, False))
        self.assertEqual(gate(self.root)(), 0)

    def test_non_regular_aside_is_skipped_and_reported(self):
        makers = (lambda path: path.mkdir(mode=0o700), lambda path: path.symlink_to(self.marker), lambda path: os.mkfifo(path, 0o600))
        for make in makers:
            with self.subTest(make=make):
                for path in (self.marker, self.canonical):
                    if path.exists():
                        path.unlink()
                self.claimed()
                name = '.marker.' + 'b' * 64
                path = self.pins_dir / name
                make(path)
                self.assertEqual(self.w.collect(self.lock), [])
                self.assertEqual(self.w.anomalies, (name,))
                self.assertEqual(self.canonical.stat().st_nlink, 2)
                self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'cleared')
                self.assertEqual(self.w.anomalies, (name,))
                self.assertTrue(path.is_symlink() or path.exists())
                self.assertEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'absent')
                self.assertEqual(self.w.anomalies, ())
                path.rmdir() if path.is_dir() and not path.is_symlink() else path.unlink()
                self.assertEqual(self.w.collect(self.lock), [])
                self.assertEqual(self.w.anomalies, ())

    def test_rollback_refuses_an_anomaly_at_its_own_aside_name(self):
        self.claimed()
        path = self.pins_dir / ('.marker.' + 'c' * 64)
        path.symlink_to(self.marker)
        before = sorted(os.listdir(self.pins_dir)), self.claim_path.read_bytes()
        with mock.patch.object(deploy_ingress_hold_links.secrets, 'token_hex', return_value='c' * 64):
            with self.assertRaises(deploy_ingress_witness.WitnessError):
                self.w.rollback(None, None, self.lock, receipt_enables=False)
        self.assertEqual((sorted(os.listdir(self.pins_dir)), self.claim_path.read_bytes()), before)
        self.assertEqual([p.stat().st_nlink for p in (self.marker, self.canonical)], [2, 2])
        self.assertTrue(path.is_symlink())

    def test_no_claim_needs_no_ledger_read(self):
        error = deploy_ingress_files.Unreadable('io', 'injected')
        with mock.patch.object(self.journal, 'read', side_effect=error):
            for name in ('resume', 'void', 'rollback'):
                with self.subTest(exit=name):
                    self.assertEqual(getattr(self.w, name)(None, None, self.lock, receipt_enables=False), 'absent')

    def test_retaken_name_keeps_both_foreign_entries_until_collection(self):
        self.claimed()
        swapped, link = [], os.link

        def retake(source, destination, *args, **kwargs):
            if destination == 'deploy-hold' and source.startswith(ASIDE):
                swapped.append(self.foreign(self.marker, HELD))
            return link(source, destination, *args, **kwargs)

        with self.swapping(self.marker, swapped), mock.patch.object(os, 'link', side_effect=retake):
            with self.assertRaises(ValueError):
                self.recorded(lambda: self.w.rollback(None, None, self.lock, receipt_enables=False))
        self.assertEqual((self.marker.stat().st_ino, self.marker.read_bytes()), (swapped[1], HELD))
        self.assertEqual(len(self.asides()), 1)
        self.assertTrue(self.claim_path.exists())
        self.assertEqual(sorted(os.listdir(self.state / 'holds')), ['deploy-hold'])
        self.assertNotEqual(gate(self.root)(), 255)
        self.w.collect(self.lock)
        self.assertEqual(len(self.asides()), 1)
        self.marker.unlink()
        self.w.collect(self.lock)
        self.assertEqual((self.asides(), self.marker.stat().st_ino), ([], swapped[0]))

    def test_removals_require_the_lock(self):
        marker, canonical = self.claimed()
        guards = [mock.patch.object(os, name, side_effect=AssertionError(name)) for name in ('unlink', 'fsync', 'link')]
        for call in (lambda: self.w.void(None, None, None, receipt_enables=False), lambda: self.w.rollback(None, None, None, receipt_enables=False),
                     lambda: self.w.resume(None, None, None, receipt_enables=False), lambda: self.w.collect(None),
                     lambda: self.w.claim(self.make_claim, None)):
            for guard in guards:
                guard.start()
            try:
                with self.assertRaises(deploy_ingress_lock.NotHeld):
                    call()
            finally:
                for guard in guards:
                    guard.stop()
        self.assertTrue(self.w.valid(marker, canonical))


class LedgerPinsTest(WitnessFixture):
    def published(self, marker, canonical):
        intent = held_ledger(deploy_ingress_resolver.Resolver(self.stores), marker, canonical)
        self.journal.publish(intent, Source.absent())
        return intent.ledger

    def closure(self):
        ledger = deploy_ingress_codec.decode_ledger(self.journal.read())
        return deploy_ingress_closure.live_refs(ledger, deploy_ingress_resolver.Resolver(self.stores)).pin_ids

    def test_crash_after_enablement_close_keeps_ledger_pins(self):
        exits = (('void', lambda m, c: self.w.void(None, None, self.lock, receipt_enables=False), 'void'),
                 ('resume', lambda m, c: self.w.resume(None, None, self.lock, receipt_enables=False), 'void'),
                 ('rollback', lambda m, c: self.w.rollback(None, None, self.lock, receipt_enables=False), 'void'))
        for label, run, outcome in exits:
            with self.subTest(exit=label):
                for path in (self.marker, self.canonical, self.ledger_path):
                    if path.exists():
                        path.unlink()
                for name in self.pin_names():
                    (self.pins_dir / name).unlink()
                marker, canonical = self.claimed()
                self.published(marker, canonical)
                self.assertFalse(self.w.valid(marker, canonical))
                self.assertEqual(run(marker, canonical), outcome)
                self.assertFalse(self.claim_path.exists())
                self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))
                self.assertEqual([path.stat().st_nlink for path in (self.marker, self.canonical)], [2, 2])
                self.assertEqual(self.closure(), frozenset([marker['id'], canonical['id']]))

    def test_permanently_unreadable_ledger_keeps_every_claimed_pin(self):
        cases = (('corrupt', b'', 0o600), ('oversize', b'x' * 16385, 0o600), ('unsafe', b'{}\n', 0o644))
        for reason, data, mode in cases:
            with self.subTest(reason=reason):
                for path in (self.marker, self.canonical, self.ledger_path):
                    if path.exists():
                        path.unlink()
                for name in self.pin_names():
                    (self.pins_dir / name).unlink()
                marker, canonical = self.claimed()
                self.ledger_path.write_bytes(data)
                self.ledger_path.chmod(mode)
                self.assertEqual(self.w.void(None, None, self.lock, receipt_enables=False), 'void')
                self.assertFalse(self.claim_path.exists())
                self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))
                with self.assertRaises(ValueError):
                    self.w.collect(self.lock)
                self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))

    def test_transient_ledger_errors_abort_with_nothing_changed(self):
        marker, canonical = self.claimed()
        errors = (deploy_ingress_files.Unreadable('io', 'injected'), deploy_ingress_files.Unreadable('denied', 'injected'),
                  deploy_ingress_lock.NotHeld('injected'), deploy_ingress_lock.Busy('injected'))
        calls = (lambda: self.w.void(None, None, self.lock, receipt_enables=False), lambda: self.w.resume(None, None, self.lock, receipt_enables=False),
                 lambda: self.w.rollback(None, None, self.lock, receipt_enables=False), lambda: self.w.collect(self.lock))
        before = self.claim_path.read_bytes()
        for error in errors:
            for index, call in enumerate(calls):
                with self.subTest(error=str(type(error).__name__) + getattr(error, 'reason', ''), call=index):
                    with mock.patch.object(self.journal, 'read', side_effect=error), self.assertRaises(type(error)) as caught:
                        call()
                    self.assertIs(caught.exception, error)
                    self.assertEqual(self.claim_path.read_bytes(), before)
                    self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))
                    self.assertEqual([path.stat().st_nlink for path in (self.marker, self.canonical)], [2, 2])
        self.assertTrue(self.w.valid(marker, canonical))

    @unittest.skipIf(os.getuid() == 0, 'needs a non-root test user')
    def test_denied_ledger_is_transient(self):
        marker, canonical = self.claimed()
        self.ledger_path.write_bytes(b'{}\n')
        self.ledger_path.chmod(0o000)
        with self.assertRaises(deploy_ingress_files.Unreadable) as caught:
            self.w.void(None, None, self.lock, receipt_enables=False)
        self.assertEqual(caught.exception.reason, 'denied')
        self.assertTrue(self.claim_path.exists())
        self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))

    def test_collect_with_a_ledger_keeps_exactly_its_pins(self):
        marker, canonical = self.claimed()
        stray, _ = self.w.create_pins(self.lock)
        self.published(marker, canonical)
        self.assertEqual(self.w.collect(self.lock), sorted([stray['id'], _['id']]))
        self.assertEqual(self.pin_names(), sorted([marker['id'], canonical['id']]))
        self.assertEqual(self.closure(), frozenset([marker['id'], canonical['id']]))

    def test_valid_claim_does_not_protect_pins_once_a_ledger_exists(self):
        old, older = self.w.create_pins(self.lock)
        marker, canonical = self.claimed()
        self.published(old, older)
        self.assertEqual(self.w.collect(self.lock), sorted([marker['id'], canonical['id']]))
        self.assertEqual(self.pin_names(), sorted([old['id'], older['id']]))


def projection(mode, manifest='f' * 64):
    return deploy_ingress_codec.build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode=mode, selection='1' * 64,
                                                                   manifest=manifest, helper='2' * 64, updater='3' * 64, floor='101'))


def journal(status, target='f' * 64):
    return dict(target=target, previous='9' * 64, baseline=1, restart_postgres=False, status=status, step='preparing',
                authorization=None)


class GateTest(WitnessFixture):
    def snapshot(self):
        folders = (self.state, self.state / 'holds', self.pins_dir, self.claim_path.parent)
        return [sorted(os.listdir(folder)) for folder in folders], [path.stat().st_nlink for path in (self.marker, self.canonical)]

    def exits(self, receipt_enables=False):
        return {name: functools.partial(getattr(self.w, name), receipt_enables=receipt_enables)
                for name in ('void', 'resume', 'rollback')}

    def attempt(self, raw=None):
        path = self.claim_path.parent / 'ingress-enable-attempt.json'
        path.write_bytes(raw if raw is not None else build_attempt('f' * 64, 'e' * 64).raw)
        path.chmod(0o600)
        return path

    def test_legacy_state_needs_no_valid_attempt_and_a_never_enabled_receipt(self):
        self.claimed()
        path = self.attempt()
        before = self.snapshot()
        for name, run in self.exits().items():
            with self.subTest(case='valid attempt', exit=name):
                if name == 'resume':
                    self.assertEqual(run(projection('legacy'), None, self.lock), 'kept')
                else:
                    with self.assertRaises(ValueError):
                        run(projection('legacy'), None, self.lock)
                self.assertEqual(self.snapshot(), before)
        path.unlink()
        before = self.snapshot()
        for name, run in self.exits(receipt_enables=True).items():
            with self.subTest(case='receipt enables', exit=name):
                if name == 'resume':
                    self.assertEqual(run(projection('legacy'), None, self.lock), 'kept')
                else:
                    with self.assertRaises(ValueError):
                        run(projection('legacy'), None, self.lock)
                self.assertEqual(self.snapshot(), before)
        for value in (None, 'false', 0):
            with self.subTest(receipt=value), self.assertRaises(ValueError):
                self.w.resume(None, None, self.lock, receipt_enables=value)
        self.attempt(b'{}\n')
        self.assertEqual(self.w.rollback(None, None, self.lock, receipt_enables=False), 'cleared')

    def test_projection_lost_in_the_barrier_window_never_rolls_back(self):
        self.claimed()
        self.attempt()
        before = self.snapshot()
        with self.assertRaises(ValueError):
            self.w.rollback(None, None, self.lock, receipt_enables=False)
        self.assertEqual(self.snapshot(), before)
        self.assertNotEqual(self.w.resume(None, None, self.lock, receipt_enables=False), 'cleared')
        self.assertTrue(self.marker.exists() and self.canonical.exists())

    def test_transient_attempt_read_errors_abort(self):
        self.claimed()
        path = self.attempt()
        before = self.snapshot()
        path.chmod(0o000)
        real = os.open

        def denied(name, *args, **kwargs):
            if name == 'ingress-enable-attempt.json':
                raise PermissionError(13, 'denied')
            return real(name, *args, **kwargs)
        with mock.patch.object(os, 'open', side_effect=denied), self.assertRaises(ValueError):
            self.w.resume(None, None, self.lock, receipt_enables=False)
        path.chmod(0o600)
        self.assertEqual(self.snapshot(), before)

    def test_holds_are_kept_outside_the_legacy_state(self):
        self.claimed()
        refused = (('enabled', projection('enabled'), None), ('blocked', projection('blocked'), None),
                   ('legacy open journal', projection('legacy'), journal('started')), ('recovering', None, journal('recovering')),
                   ('stopped', None, journal('stopped')),
                   ('enabled stale journal', projection('enabled', 'a' * 64), journal('started')),
                   ('bad projection', b'legacy', None), ('claim as projection', self.claims.load(), None),
                   ('bad journal', None, 'started'), ('bad status', None, dict(journal('started'), status=5)))
        before = self.snapshot()
        for index, (label, selection, state) in enumerate(refused):
            for name, run in self.exits().items():
                with self.subTest(case=label, exit=name):
                    if name == 'resume' and index < 6:
                        self.assertEqual(run(selection, state, self.lock), 'kept')
                    else:
                        with self.assertRaises(ValueError):
                            run(selection, state, self.lock)
                    self.assertEqual(self.snapshot(), before)

    def test_legacy_states_reach_the_claimed_hold_rollback(self):
        for selection, state in ((projection('legacy'), None), (None, journal('rolled_back')), (None, journal('activated')), (None, None)):
            with self.subTest(selection=selection is not None, state=state and state['status']):
                self.claimed()
                self.assertEqual(self.w.rollback(selection, state, self.lock, receipt_enables=False), 'cleared')
                self.assertFalse(self.marker.exists() or self.canonical.exists() or self.claim_path.exists())

    def test_malformed_or_missing_claim_never_blocks_startup(self):
        stray, other = self.w.create_pins(self.lock)
        modes = ((projection('enabled'), journal('started')), (projection('blocked'), None), (None, journal('stopped')), (None, None))
        for selection, state in modes:
            for name in ('void', 'resume'):
                with self.subTest(selection=selection and selection.value()['mode'], state=state and state['status'], exit=name):
                    self.assertEqual(self.exits()[name](selection, state, self.lock), 'absent')
                    self.claim_path.write_bytes(b'{}\n')
                    self.claim_path.chmod(0o600)
                    self.assertEqual(self.exits()[name](selection, state, self.lock), 'malformed')
                    self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, sorted([stray['id'], other['id']])))

    def test_stale_claim_outside_legacy_is_voided_and_its_hold_stays_unowned(self):
        for name in ('void', 'resume'):
            with self.subTest(exit=name):
                for path in (self.marker, self.canonical):
                    if path.exists():
                        path.unlink()
                self.claimed()
                self.assertEqual(self.exits()[name](projection('enabled', 'a' * 64), journal('started', 'b' * 64), self.lock), 'void')
                self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, []))
                self.assertEqual([path.stat().st_nlink for path in (self.marker, self.canonical)], [1, 1])
        for path in (self.marker, self.canonical):
            path.unlink()
        self.assertIsNotNone(self.claimed())
        with self.assertRaises(ValueError):
            self.w.rollback(projection('enabled', 'a' * 64), None, self.lock, receipt_enables=False)
        self.assertTrue(self.claim_path.exists())


class LedgerClaimTest(WitnessFixture):
    def resolver(self):
        return deploy_ingress_resolver.Resolver(self.stores)

    def committed(self, marker, canonical):
        resolver = self.resolver()
        intent = held_ledger(resolver, marker, canonical)
        self.journal.publish(intent, Source.absent())
        first = deploy_ingress_reducer.advance(intent.ledger.raw, resolver)
        self.journal.checkpoint(intent.ledger.raw, first)
        second = deploy_ingress_reducer.advance(first.raw, resolver)
        self.journal.checkpoint(first.raw, second)
        self.journal.commit(second.raw, deploy_ingress_reducer.commit(second.raw, resolver))

    def seed_ledger(self, record):
        self.ledger_path.write_bytes(record.raw)
        self.ledger_path.chmod(0o600)

    def test_committed_ledger_deletes_a_same_manifest_claim_and_its_orphan_pins(self):
        old, older = self.w.create_pins(self.lock)
        marker, canonical = self.claimed()
        self.committed(old, older)
        for path in (self.marker, self.canonical):
            path.unlink()
        operator = [self.foreign(path) for path in (self.marker, self.canonical)]
        for name in ('resume', 'void'):
            with self.subTest(exit=name):
                if not self.claim_path.exists():
                    self.claims.write(self.make_claim(marker, canonical), self.lock)
                run = functools.partial(getattr(self.w, name), receipt_enables=False)
                self.assertEqual(run(projection('enabled'), journal('started'), self.lock), 'void')
                self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, sorted([old['id'], older['id']])))
                self.assertEqual([path.stat().st_ino for path in (self.marker, self.canonical)], operator)
                self.assertEqual([path.read_bytes() for path in (self.marker, self.canonical)], [HELD, HELD])

    def test_non_enablement_pending_ledger_deletes_the_claim(self):
        old, older = self.w.create_pins(self.lock)
        marker, canonical = self.claimed()
        self.journal.publish(held_ledger(self.resolver(), old, older), Source.absent())
        self.assertEqual(self.w.resume(projection('blocked'), None, self.lock, receipt_enables=False), 'void')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, sorted([old['id'], older['id']])))
        self.assertEqual([path.stat().st_nlink for path in (self.marker, self.canonical)], [1, 1])

    def test_enablement_pending_ledger_keeps_its_claim(self):
        marker, canonical = self.claimed()
        self.seed_ledger(enablement_ledger(marker, canonical))
        before = (self.claim_path.read_bytes(), self.pin_names())
        self.assertEqual(self.w.resume(projection('enabled'), journal('started'), self.lock, receipt_enables=False), 'kept')
        with self.assertRaises(ValueError):
            self.w.void(projection('enabled'), journal('started'), self.lock, receipt_enables=False)
        self.assertEqual((self.claim_path.read_bytes(), self.pin_names()), before)
        self.assertEqual([path.stat().st_nlink for path in (self.marker, self.canonical)], [2, 2])

    def test_enablement_ledger_for_other_pins_deletes_the_claim(self):
        old, older = self.w.create_pins(self.lock)
        self.claimed()
        self.seed_ledger(enablement_ledger(old, older))
        self.assertEqual(self.w.resume(projection('enabled'), journal('started'), self.lock, receipt_enables=False), 'void')
        self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, sorted([old['id'], older['id']])))

    def test_malformed_claim_with_a_ledger_drops_pins_outside_the_ledger(self):
        old, older = self.w.create_pins(self.lock)
        self.w.create_pins(self.lock)
        self.committed(old, older)
        for name in ('resume', 'void'):
            with self.subTest(exit=name):
                self.claim_path.write_bytes(b'{}\n')
                self.claim_path.chmod(0o600)
                self.w.create_pins(self.lock)
                self.assertEqual(getattr(self.w, name)(projection('enabled'), None, self.lock, receipt_enables=False), 'malformed')
                self.assertEqual((self.claim_path.exists(), self.pin_names()), (False, sorted([old['id'], older['id']])))

    def test_inert_claim_without_a_ledger_is_kept_by_resume(self):
        self.claimed()
        before = (self.claim_path.read_bytes(), self.pin_names())
        self.assertEqual(self.w.resume(projection('enabled'), journal('started'), self.lock, receipt_enables=False), 'kept')
        self.assertEqual((self.claim_path.read_bytes(), self.pin_names()), before)


class CollectTest(WitnessFixture):
    def test_claimed_pins_survive_only_with_valid_claim_and_no_ledger(self):
        marker, canonical = self.claimed()
        stray, _ = self.w.create_pins(self.lock)
        kept = sorted([marker['id'], canonical['id']])
        self.assertEqual(self.w.collect(self.lock), sorted([stray['id'], _['id']]))
        self.assertEqual(self.pin_names(), kept)
        self.assertEqual(self.w.collect(self.lock), [])

    def test_invalid_claim_does_not_protect_pins(self):
        cases = (('hold cleared', lambda: self.canonical.unlink()), ('claim deleted', lambda: self.claim_path.unlink()),
                 ('claim malformed', lambda: (self.claim_path.unlink(), self.claim_path.write_bytes(b'{}\n'), self.claim_path.chmod(0o600))),
                 ('extra link', lambda: os.link(self.marker, self.root / 'extra')))
        for label, breaker in cases:
            with self.subTest(label):
                for path in (self.marker, self.canonical, self.claim_path, self.root / 'extra'):
                    if path.exists():
                        path.unlink()
                marker, canonical = self.claimed()
                breaker()
                self.assertFalse(self.w.valid(marker, canonical))
                self.assertEqual(self.w.collect(self.lock), sorted([marker['id'], canonical['id']]))
                self.assertEqual(self.pin_names(), [])

    def test_unclaimed_pins_are_collected(self):
        first, second = self.w.create_pins(self.lock)
        self.assertEqual(self.w.collect(self.lock), sorted([first['id'], second['id']]))
        self.assertEqual(self.w.collect(self.lock), [])


class PinDirectoryTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.uid = os.getuid()
        layout(self.root, pins=False)
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.site = deploy_ingress_lock.Site(self.root_fd, self.uid)
        self.addCleanup(self.site.close)
        self.lock = deploy_ingress_lock.acquire(self.root_fd, self.uid, timeout=0)
        self.addCleanup(self.lock.release)
        self.path = self.root / 'srv/trachuan/state/.deploy-hold-ownership'

    def ensure(self, lock):
        return deploy_ingress_witness.ensure_pin_directory(self.root_fd, self.site, lock, self.uid)

    def test_creates_private_directory_once_and_always_syncs_parent(self):
        fsync, synced = os.fsync, []

        def spy(descriptor):
            synced.append(os.fstat(descriptor).st_ino)
            return fsync(descriptor)

        with mock.patch.object(os, 'fsync', side_effect=spy):
            self.assertTrue(self.ensure(self.lock))
            self.assertEqual(synced, [self.path.parent.stat().st_ino])
            self.assertFalse(self.ensure(self.lock))
        self.assertEqual(synced, [self.path.parent.stat().st_ino] * 2)
        self.assertEqual(stat.S_IMODE(self.path.stat().st_mode), 0o700)

    def test_pin_directory_must_share_the_holds_filesystem(self):
        self.ensure(self.lock)
        holds, fstat = (self.root / 'srv/trachuan/state/holds').stat().st_ino, os.fstat

        def elsewhere(descriptor):
            real = fstat(descriptor)
            return restat(real, st_dev=real.st_dev + 1) if real.st_ino == holds else real

        with mock.patch.object(os, 'fstat', side_effect=elsewhere):
            with self.assertRaises(ValueError):
                self.ensure(self.lock)
            with self.assertRaises(ValueError):
                deploy_ingress_objects.ProtectedStores(self.root_fd, self.uid)

    def test_refuses_unsafe_directory_or_missing_lock(self):
        with self.assertRaises(deploy_ingress_lock.NotHeld):
            self.ensure(None)
        self.assertFalse(self.path.exists())
        self.path.symlink_to(self.root)
        with self.assertRaises(ValueError):
            self.ensure(self.lock)
        self.path.unlink()
        self.path.mkdir(mode=0o755)
        with self.assertRaises(ValueError):
            self.ensure(self.lock)


if __name__ == '__main__':
    unittest.main()
