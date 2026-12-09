import hashlib
import os
import unittest
from unittest import mock

from . import deploy_ingress_codec
from . import deploy_ingress_holds as holds_module
from . import deploy_ingress_lock
from . import deploy_ingress_projection
from .deploy_ingress_attempt import build_attempt
from .ingress_projection_test import selection
from .ingress_store_vectors import claim_record, enablement_ledger
from .ingress_holds_test import CLEARING, HELD, LEGACY, HoldsFixture


ARRANGEMENTS = {'legacy': (None, 'legacy'), 'selected': ('blocked', 'enabled')}
ROWS = tuple(ARRANGEMENTS)


class StaleMarkerTest(HoldsFixture):
    def deploy(self):
        marker, canonical = self.marker('deploy'), self.canonical('deploy')
        return (marker.read_bytes() if marker.exists() else None, canonical.read_bytes() if canonical.exists() else None)

    def reset(self, marker=None, canonical=None):
        for path in (self.marker('deploy'), self.canonical('deploy')):
            if path.exists():
                path.unlink()
        if marker is not None:
            self.write(self.marker('deploy'), marker)
        if canonical is not None:
            self.write(self.canonical('deploy'), canonical)

    def test_deploy_rows(self):
        table = {
            'unbacked marker': ((HELD, None), {'legacy': (None, None), 'selected': (HELD, HELD)}),
            'main canonical alone': ((None, LEGACY), {'legacy': (None, LEGACY), 'selected': (HELD, LEGACY)}),
            'main canonical with marker': ((HELD, LEGACY), {'legacy': (None, LEGACY), 'selected': (HELD, LEGACY)}),
            'bridge canonical alone': ((None, HELD), {row: (HELD, HELD) for row in ROWS}),
            'bridge pair': ((HELD, HELD), {row: (HELD, HELD) for row in ROWS}),
            'clearing with canonical': ((CLEARING, LEGACY), {'legacy': (None, LEGACY), 'selected': (HELD, LEGACY)}),
            'clearing alone': ((CLEARING, None), {row: (HELD, HELD) for row in ROWS}),
            'nothing': ((None, None), {row: (None, None) for row in ROWS}),
        }
        for label, (start, outcomes) in table.items():
            for row, projections in ARRANGEMENTS.items():
                for projection in projections:
                    with self.subTest(case=label, projection=projection):
                        self.arrange(projection)
                        self.reset(*start)
                        self.holds.reconcile(self.lock)
                        self.assertEqual(self.deploy(), outcomes[row])
                        self.holds.reconcile(self.lock)
                        self.assertEqual(self.deploy(), outcomes[row])

    def test_main_residue_is_unlinked_on_every_legacy_install(self):
        for attempt in range(3):
            with self.subTest(attempt=attempt):
                self.arrange('legacy' if attempt else None)
                self.reset(HELD, None)
                self.holds.reconcile(self.lock)
                self.assertEqual(self.deploy(), (None, None))

    def test_fresh_host_emergency_hold_cut_survives_install(self):
        self.arrange(None)
        self.reset(None, HELD)
        self.holds.reconcile(self.lock)
        self.assertEqual(self.deploy(), (HELD, HELD))

    def test_unreadable_projection_applies_the_selected_row_then_fails(self):
        for start, outcome in (((HELD, None), (HELD, HELD)), ((None, LEGACY), (HELD, LEGACY))):
            with self.subTest(start=start):
                self.reset(*start)
                self.arrange('unreadable')
                with self.assertRaises(holds_module.ProjectionUnreadable):
                    self.holds.reconcile(self.lock)
                self.assertEqual(self.deploy(), outcome)

    def test_operator_and_restore_keep_the_fail_closed_rule(self):
        for name in ('operator', 'restore'):
            for projection in (None, 'legacy', 'blocked', 'enabled'):
                for start in ((HELD, None), (None, LEGACY), (None, b'operator hold\n')):
                    with self.subTest(name=name, projection=projection, start=start):
                        for path in (self.marker(name), self.canonical(name)):
                            if path.exists():
                                path.unlink()
                        if start[0] is not None:
                            self.write(self.marker(name), start[0])
                        if start[1] is not None:
                            self.write(self.canonical(name), start[1])
                        self.arrange(projection)
                        self.holds.reconcile(self.lock)
                        self.assertEqual(self.marker(name).read_bytes(), HELD)
                        self.assertEqual(self.canonical(name).read_bytes(), start[1] or HELD)

    def test_private_markers_are_left_to_their_reconciliation(self):
        self.write(self.marker('portal-secret'), CLEARING)
        self.write(self.marker('connector-secret'), HELD)
        self.holds.reconcile(self.lock)
        self.assertEqual(self.marker('portal-secret').read_bytes(), CLEARING)
        self.assertEqual(self.marker('connector-secret').read_bytes(), HELD)

    def test_invalid_state_changes_nothing(self):
        for label, damage in (('marker bytes', lambda: self.write(self.marker('restore'), b'invalid\n')),
                              ('unknown entry', lambda: self.write(self.markers / 'stray', HELD)),
                              ('canonical symlink', lambda: self.canonical('operator').symlink_to(self.root / 'x')),
                              ('canonical mode', lambda: (self.write(self.canonical('deploy'), LEGACY),
                                                          self.canonical('deploy').chmod(0o600)))):
            with self.subTest(label):
                self.setUp()
                self.write(self.marker('deploy'), HELD)
                damage()
                before = self.snapshot()
                with self.assertRaises(ValueError):
                    self.holds.reconcile(self.lock)
                self.assertEqual(self.snapshot(), before)


class ClaimedHoldTest(HoldsFixture):
    def claimed(self):
        pins = self.state / '.deploy-hold-ownership'
        pins.mkdir(mode=0o700)
        marker, canonical = pins / ('a' * 64), pins / ('b' * 64)
        for pin, live in ((marker, self.marker('deploy')), (canonical, self.canonical('deploy'))):
            self.write(pin, HELD)
            os.link(pin, live)
        return marker, canonical

    def test_set_keeps_live_pins_and_never_writes_through_them(self):
        pins = self.claimed()
        identities = [os.stat(pin).st_ino for pin in pins]
        self.holds.set('deploy', self.lock)
        for pin, live, inode in zip(pins, (self.marker('deploy'), self.canonical('deploy')), identities):
            self.assertEqual((os.stat(pin).st_ino, os.stat(pin).st_nlink, pin.read_bytes()), (inode, 2, HELD))
            self.assertEqual(os.stat(live).st_ino, inode)

    def test_clear_keeps_the_claimed_pins(self):
        pins = self.claimed()
        self.holds.clear('deploy', self.lock)
        self.assertFalse(self.marker('deploy').exists() or self.canonical('deploy').exists())
        for pin in pins:
            self.assertEqual((pin.read_bytes(), os.stat(pin).st_nlink), (HELD, 1))

    def test_clear_then_set_never_yields_the_claimed_inode(self):
        pins = self.claimed()
        identities = {os.stat(pin).st_ino for pin in pins}
        self.holds.clear('deploy', self.lock)
        self.holds.set('deploy', self.lock)
        for live in (self.marker('deploy'), self.canonical('deploy')):
            self.assertNotIn(os.stat(live).st_ino, identities)
            self.assertEqual(os.stat(live).st_nlink, 1)

    def test_reconcile_recreates_canonical_without_touching_the_marker_pin(self):
        marker_pin, canonical_pin = self.claimed()
        self.canonical('deploy').unlink()
        self.arrange('blocked')
        self.holds.reconcile(self.lock)
        self.assertEqual(os.stat(self.marker('deploy')).st_ino, os.stat(marker_pin).st_ino)
        self.assertNotEqual(os.stat(self.canonical('deploy')).st_ino, os.stat(canonical_pin).st_ino)
        self.assertEqual(sorted(p.name for p in self.markers.iterdir()), ['deploy-hold'])


class ClaimAwareReconcileTest(HoldsFixture):
    def claim(self, link):
        pins = self.state / '.deploy-hold-ownership'
        pins.mkdir(mode=0o700)
        records = {}
        for target, name in (('marker', 'a' * 64), ('canonical', 'b' * 64)):
            path = pins / name
            self.write(path, HELD)
            info = path.stat()
            records[target] = dict(id=name, dev=str(info.st_dev), ino=str(info.st_ino), uid=0, mode=0o644,
                                   bytes=5, sha256=hashlib.sha256(HELD).hexdigest())
            if target in link:
                os.link(path, self.marker('deploy') if target == 'marker' else self.canonical('deploy'))
        path = self.root / 'var/lib/trachuan-deploy/ingress-enable-claim.json'
        path.write_bytes(claim_record(records['marker'], records['canonical']).raw)
        path.chmod(0o600)
        return {target: (int(record['dev']), int(record['ino'])) for target, record in records.items()}

    def live(self):
        result = {}
        for target, path in (('marker', self.marker('deploy')), ('canonical', self.canonical('deploy'))):
            result[target] = (path.stat().st_dev, path.stat().st_ino) if path.exists() else None
        return result

    def test_claimed_hold_files_are_left_alone_after_every_step_1d_cut(self):
        for projection in (None, 'legacy', 'blocked'):
            for link in ((), ('canonical',), ('canonical', 'marker'), ('marker',)):
                with self.subTest(projection=projection, link=link):
                    self.setUp()
                    self.arrange(projection)
                    pins = self.claim(link)
                    self.holds.reconcile(self.lock)
                    self.assertEqual(self.live(), {target: pins[target] if target in link else None
                                                   for target in ('marker', 'canonical')})
                    self.assertTrue((self.root / 'var/lib/trachuan-deploy/ingress-enable-claim.json').exists())

    def test_a_claim_that_names_other_inodes_does_not_protect(self):
        self.claim(())
        self.write(self.marker('deploy'), HELD)
        self.arrange('legacy')
        self.holds.reconcile(self.lock)
        self.assertFalse(self.marker('deploy').exists())
        claim = self.root / 'var/lib/trachuan-deploy/ingress-enable-claim.json'
        claim.unlink()
        self.write(self.marker('deploy'), HELD)
        self.holds.reconcile(self.lock)
        self.assertFalse(self.marker('deploy').exists())

    def test_an_unreadable_claim_store_protects_the_deploy_hold(self):
        claim = self.root / 'var/lib/trachuan-deploy/ingress-enable-claim.json'
        self.arrange('legacy')
        for label, prepare in (('malformed', lambda: (claim.write_bytes(b'{}\n'), claim.chmod(0o600))),
                               ('unsafe mode', lambda: (claim.write_bytes(b'{}\n'), claim.chmod(0o644))),
                               ('symlink', lambda: claim.symlink_to(self.root / 'missing'))):
            with self.subTest(label):
                prepare()
                self.write(self.marker('deploy'), HELD)
                self.holds.reconcile(self.lock)
                self.assertEqual(self.marker('deploy').read_bytes(), HELD)
                self.marker('deploy').unlink()
                claim.unlink()


class PlainLegacyTest(HoldsFixture):
    def deploy(self):
        marker, canonical = self.marker('deploy'), self.canonical('deploy')
        return (marker.read_bytes() if marker.exists() else None, canonical.read_bytes() if canonical.exists() else None)

    def private(self, name, data):
        path = self.root / 'var/lib/trachuan-deploy' / name
        path.write_bytes(data)
        path.chmod(0o600)
        return path

    def first_write(self):
        order = []

        def recorder(real):
            def record(directory, entry, *args):
                order.append('marker' if os.fstat(directory).st_ino == self.markers.stat().st_ino else 'canonical')
                return real(directory, entry, *args)
            return record
        with mock.patch.object(holds_module, 'replace', side_effect=recorder(holds_module.replace)), \
                mock.patch.object(holds_module, 'create', side_effect=recorder(holds_module.create)):
            self.holds.set('deploy', self.lock)
        self.holds.clear('deploy', self.lock)
        return order[0]

    def test_each_fact_leaves_the_plain_legacy_state(self):
        self.arrange('legacy')
        self.assertEqual(self.first_write(), 'canonical')
        cases = (('attempt', lambda: self.private('ingress-enable-attempt.json', build_attempt('a' * 64, 'e' * 64).raw)),
                 ('receipt unreadable', lambda: self.private('contracts.json', b'{broken')),
                 ('ledger', lambda: self.private('deploy-hold-ownership.json', b'{}\n')))
        for label, prepare in cases:
            with self.subTest(label):
                path = prepare()
                self.assertEqual(self.first_write(), 'marker')
                self.write(self.marker('deploy'), HELD)
                self.holds.reconcile(self.lock)
                self.assertEqual(self.deploy()[0], HELD)
                for entry in (self.marker('deploy'), self.canonical('deploy')):
                    if entry.exists():
                        entry.unlink()
                path.unlink()
        self.private('ingress-enable-attempt.json', b'{}\n')
        self.assertEqual(self.first_write(), 'canonical')

    def test_interrupted_clear_then_set_rewrites_only_the_marker(self):
        self.arrange('legacy')
        self.write(self.marker('deploy'), CLEARING)
        self.write(self.canonical('deploy'), HELD)
        canonical = os.stat(self.canonical('deploy')).st_ino
        real, calls = holds_module.replace, []

        def record(directory, entry, *args):
            calls.append(entry)
            return real(directory, entry, *args)
        with mock.patch.object(holds_module, 'replace', side_effect=record):
            self.holds.set('deploy', self.lock)
        self.assertEqual((calls, self.deploy(), os.stat(self.canonical('deploy')).st_ino), (['deploy-hold'], (HELD, HELD), canonical))
        self.holds.reconcile(self.lock)
        self.assertEqual(self.deploy(), (HELD, HELD))

    def test_ledger_pins_are_never_touched_and_replay_runs_first(self):
        pins = self.state / '.deploy-hold-ownership'
        pins.mkdir(mode=0o700)
        records = {}
        for target, name in (('marker', 'a' * 64), ('canonical', 'b' * 64)):
            path = pins / name
            self.write(path, HELD)
            info = path.stat()
            records[target] = dict(id=name, dev=str(info.st_dev), ino=str(info.st_ino), uid=0, mode=0o644, bytes=5,
                                   sha256=hashlib.sha256(HELD).hexdigest())
        os.link(pins / ('a' * 64), self.marker('deploy'))
        self.private('deploy-hold-ownership.json', enablement_ledger(records['marker'], records['canonical']).raw)
        calls = []
        self.holds.reconcile(self.lock, replay=lambda lock: calls.append(lock))
        self.assertEqual(calls, [self.lock])
        self.assertEqual(self.deploy(), (HELD, None))
        self.assertEqual(os.stat(self.marker('deploy')).st_ino, os.stat(pins / ('a' * 64)).st_ino)
        self.private('deploy-hold-ownership.json', b'{broken')
        self.holds.reconcile(self.lock)
        self.assertEqual(self.deploy(), (HELD, None))

    def test_projection_writer_cannot_interleave_with_hold_set(self):
        self.arrange('legacy')
        attempts = []

        def pausing(real):
            def paused(directory, entry, *args):
                store = deploy_ingress_projection.Projections(self.root_fd, self.owner)
                try:
                    with self.assertRaises(deploy_ingress_lock.Busy):
                        deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0)
                    with self.assertRaises(deploy_ingress_lock.NotHeld):
                        store.write(selection(mode='blocked', floor='9'), None)
                    attempts.append(entry)
                finally:
                    store.close()
                return real(directory, entry, *args)
            return paused
        with mock.patch.object(holds_module, 'replace', side_effect=pausing(holds_module.replace)), \
                mock.patch.object(holds_module, 'create', side_effect=pausing(holds_module.create)):
            self.holds.set('deploy', self.lock)
        self.assertEqual(len(attempts), 2)
        self.assertEqual(deploy_ingress_codec.decode('CapabilitySelection', self.projection.read_bytes()).value()['mode'],
                         'legacy')


if __name__ == '__main__':
    unittest.main()
