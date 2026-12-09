import os
from unittest import mock

from . import deploy_ingress_exec_holds as holds
from .deploy_ingress_exec_services import Foreign
from .deploy_ingress_failures import FenceIncomplete
from .deploy_ingress_lock import NotHeld
from .ingress_exec_fixture import CLEARING, HELD, ExecFixture, sha


class HoldEffectTest(ExecFixture):
    def setUp(self):
        super().setUp()
        self.lock = self.locked()

    def pin(self, data=HELD):
        return holds.create_pin(self.stores, data, self.lock)

    def link(self, target, before, after):
        return holds.link_hold(self.stores, dict(kind='link-hold', target=target, before=before, after=after), self.lock)

    def unlink(self, target, before):
        return holds.unlink_hold(self.stores, dict(kind='unlink-hold', target=target, before=before), self.lock)

    def asides(self):
        return sorted(name for name in os.listdir(self.pins_dir) if name.startswith('.'))

    def test_created_pin_verifies_by_descriptor(self):
        pin = self.pin(CLEARING)
        self.assertEqual((pin['uid'], pin['mode'], pin['bytes'], pin['sha256']), (0, 0o644, 9, sha(CLEARING)))
        self.stores.pins.verify(pin)
        with self.assertRaises(ValueError):
            holds.create_pin(self.stores, b'other\n', self.lock)

    def test_link_from_absence_then_recognised_as_present(self):
        pin = self.pin()
        self.assertEqual(self.link('marker', None, pin), 'applied')
        self.assertTrue(self.same(self.marker, pin))
        self.assertEqual(os.stat(self.marker).st_nlink, 2)
        self.assertEqual(self.link('marker', None, pin), 'present')
        self.assertTrue(self.same(self.marker, pin))

    def test_link_replaces_exactly_the_before_pin(self):
        held, clearing = self.pin(), self.pin(CLEARING)
        self.link('marker', None, held)
        self.assertEqual(self.link('marker', held, clearing), 'applied')
        self.assertTrue(self.same(self.marker, clearing))
        self.assertEqual(self.marker.read_bytes(), CLEARING)
        self.assertEqual(self.asides(), [])
        self.assertEqual(self.link('marker', held, clearing), 'present')

    def test_link_refuses_any_third_state(self):
        held, other = self.pin(), self.pin()
        self.canonical.write_bytes(HELD)
        os.chmod(self.canonical, 0o644)
        inode = os.stat(self.canonical).st_ino
        for before in (None, other):
            with self.subTest(before=before), self.assertRaises(Foreign):
                self.link('canonical', before, held)
            self.assertEqual(os.stat(self.canonical).st_ino, inode)
        with self.assertRaises(Foreign):
            self.link('marker', other, held)
        self.assertFalse(self.marker.exists())
        os.symlink('elsewhere', self.marker)
        with self.assertRaises(Foreign):
            self.link('marker', None, held)
        self.assertTrue(os.path.islink(self.marker))

    def test_unlink_removes_only_the_before_pin(self):
        pin, other = self.pin(), self.pin()
        self.link('canonical', None, pin)
        self.assertEqual(self.unlink('canonical', pin), 'applied')
        self.assertFalse(self.canonical.exists())
        self.assertEqual(self.unlink('canonical', pin), 'present')
        self.link('canonical', None, other)
        with self.assertRaises(Foreign):
            self.unlink('canonical', pin)
        self.assertTrue(self.same(self.canonical, other))
        self.assertEqual(self.asides(), [])

    def test_every_hold_write_needs_the_live_capability(self):
        pin = self.pin()
        self.lock.release()
        with self.assertRaises(NotHeld):
            self.link('marker', None, pin)
        with self.assertRaises(NotHeld):
            holds.hold_fence(self.stores, self.lock)
        self.assertFalse(self.marker.exists())

    def test_permit_revocation(self):
        self.permit.write_bytes(b'{}\n')
        self.assertTrue(holds.revoke_permit(self.root_fd, 0, self.group, self.stores.site, self.lock))
        self.assertFalse(self.permit.exists())
        self.assertFalse(holds.revoke_permit(self.root_fd, 0, self.group, self.stores.site, self.lock))
        os.rmdir(self.root / 'run/trachuan-ingress')
        self.assertFalse(holds.revoke_permit(self.root_fd, 0, self.group, self.stores.site, self.lock))

    def test_fence_writes_marker_then_canonical_only_where_absent(self):
        order = []
        real = holds.os.link

        def link(source, name, **kwargs):
            order.append(os.path.samestat(holds.os.fstat(kwargs['dst_dir_fd']), os.stat(self.state / 'holds')))
            return real(source, name, **kwargs)
        with mock.patch.object(holds.os, 'link', link):
            self.assertEqual(holds.hold_fence(self.stores, self.lock), ('marker', 'canonical'))
        self.assertEqual(order, [True, False])
        for path in (self.marker, self.canonical):
            self.assertEqual((path.read_bytes(), os.stat(path).st_mode & 0o777), (HELD, 0o644))
        self.assertEqual(sorted(name for name in os.listdir(self.state) if name.startswith('.deploy-hold.')), [])
        self.canonical.write_bytes(b'deployment held\n')
        self.assertEqual(holds.hold_fence(self.stores, self.lock), ())
        self.assertEqual(self.canonical.read_bytes(), b'deployment held\n')

    def test_fence_reports_every_target_failure(self):
        errors = dict(marker=OSError('marker'), canonical=OSError('canonical'))

        def create(stores, target):
            raise errors[target]
        with mock.patch.object(holds, '_create_absent', create), self.assertRaises(FenceIncomplete) as caught:
            holds.hold_fence(self.stores, self.lock)
        self.assertEqual(caught.exception.failures, (errors['marker'], errors['canonical']))
        self.assertEqual(str(caught.exception), "hold fence incomplete: OSError('marker'); OSError('canonical')")

    def fsyncs(self, call):
        synced = []
        real = holds.os.fsync

        def fsync(fd):
            synced.append(holds.os.fstat(fd).st_ino)
            return real(fd)
        with mock.patch.object(holds.os, 'fsync', fsync):
            call()
        return synced

    def test_idempotent_returns_sync_the_target_directory(self):
        pin = self.pin()
        self.link('canonical', None, pin)
        state = os.stat(self.state).st_ino
        self.assertIn(state, self.fsyncs(lambda: self.assertEqual(self.link('canonical', None, pin), 'present')))
        self.unlink('canonical', pin)
        self.assertIn(state, self.fsyncs(lambda: self.assertEqual(self.unlink('canonical', pin), 'present')))
        holds.hold_fence(self.stores, self.lock)
        synced = self.fsyncs(lambda: self.assertEqual(holds.hold_fence(self.stores, self.lock), ()))
        self.assertTrue({state, os.stat(self.state / 'holds').st_ino} <= set(synced))

    def test_fence_never_replaces_a_pinned_witness(self):
        pin = self.pin()
        self.link('marker', None, pin)
        self.assertEqual(holds.hold_fence(self.stores, self.lock), ('canonical',))
        self.assertTrue(self.same(self.marker, pin))
        self.assertEqual(os.stat(self.marker).st_nlink, 2)

    def test_rehold_pins_reuse_known_pins_and_pin_observations(self):
        known, clearing = self.pin(), self.pin(CLEARING)
        self.link('canonical', None, known)
        self.link('marker', None, clearing)
        value = dict(state=dict(holds=dict(kind='cleared', marker=self.pin(), canonical=known, clearing=clearing)),
                     wal=dict(steps=[], retain=dict(pins=[])))
        target, observed, created = holds.rehold_pins(self.stores, value, self.lock)
        self.assertEqual(target['kind'], 'held')
        self.assertEqual((target['canonical'], observed['canonical']), (known, known))
        self.assertEqual(observed['marker'], clearing)
        self.assertNotEqual(target['marker'], clearing)
        self.assertEqual(target['marker']['sha256'], sha(HELD))
        self.assertEqual(created, [target['marker']['id']])

    def test_rehold_pins_pin_unknown_live_files_and_absence(self):
        self.canonical.write_bytes(HELD)
        os.chmod(self.canonical, 0o644)
        value = dict(state=dict(holds=dict(kind='none')), wal=None)
        target, observed, created = holds.rehold_pins(self.stores, value, self.lock)
        self.assertIsNone(observed['marker'])
        self.assertEqual(observed['canonical'], target['canonical'])
        self.assertTrue(self.same(self.canonical, target['canonical']))
        self.assertEqual(sorted(created), sorted([target['marker']['id'], target['canonical']['id']]))
