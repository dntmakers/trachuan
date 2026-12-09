import os
from pathlib import Path
import shutil
import tempfile
import unittest
from unittest import mock

from . import deploy_host_holds
from . import deploy_ingress_exec_rules as rules
from . import deploy_ingress_holds as holds_module
from . import deploy_ingress_lock
from .deploy_host import Host
from . import deploy_ingress_edges as edges
from .deploy_ingress_edges import EdgeStopUnproven
from .deploy_store import Paths
from .ingress_edges_test import BOTH, EdgeRunner
from .ingress_cli_test import CliFixture
from .ingress_holds_test import CLEARING, HELD, LEGACY, HoldsFixture


def read(path):
    return path.read_bytes() if path.exists() else None


class DeploySetRuleTest(HoldsFixture):
    def setUp(self):
        super().setUp()
        self.ledger_path = self.root / 'var/lib/trachuan-deploy/deploy-hold-ownership.json'

    def ledger(self):
        self.write(self.ledger_path, b'{}\n')
        self.ledger_path.chmod(0o600)

    def entries(self):
        return read(self.marker('deploy')), read(self.canonical('deploy'))

    def inodes(self):
        return tuple(os.stat(path).st_ino for path in (self.marker('deploy'), self.canonical('deploy')))

    def pinned(self):
        pins = self.state / '.deploy-hold-ownership'
        pins.mkdir(mode=0o700)
        for name, live in (('a' * 64, self.marker('deploy')), ('b' * 64, self.canonical('deploy'))):
            self.write(pins / name, HELD)
            os.link(pins / name, live)

    def test_a_live_held_entry_keeps_its_inode_and_pin_link(self):
        for ledger in (False, True):
            with self.subTest(ledger=ledger):
                self.setUp()
                if ledger:
                    self.ledger()
                self.pinned()
                before = self.inodes()
                self.assertEqual(self.holds.set('deploy', self.lock), ('marker', 'canonical'))
                self.assertEqual((self.inodes(), self.entries()), (before, (HELD, HELD)))
                self.assertEqual([os.stat(path).st_nlink for path in (self.marker('deploy'), self.canonical('deploy'))], [2, 2])

    def test_without_a_ledger_only_a_clearing_marker_or_legacy_canonical_is_replaced(self):
        for start in ((CLEARING, LEGACY), (CLEARING, HELD), (HELD, LEGACY), (None, b'operator note\n')):
            with self.subTest(start=start):
                self.setUp()
                for path, data in zip((self.marker('deploy'), self.canonical('deploy')), start):
                    if data is not None:
                        self.write(path, data)
                kept = {path: os.stat(path).st_ino for path, data in zip((self.marker('deploy'), self.canonical('deploy')), start)
                        if data == HELD}
                self.holds.set('deploy', self.lock)
                self.assertEqual(self.entries(), (HELD, HELD))
                self.assertEqual({path: os.stat(path).st_ino for path in kept}, kept)

    def test_a_missing_entry_is_created_without_replacing_one_that_appears(self):
        real = holds_module.create

        def racing(directory, name, data, *args):
            path = (self.markers if os.path.samestat(os.fstat(directory), os.stat(self.markers)) else self.state) / name
            self.write(path, b'raced\n')
            return real(directory, name, data, *args)
        with mock.patch.object(holds_module, 'create', side_effect=racing):
            self.holds.set('deploy', self.lock)
        self.assertEqual(self.entries(), (b'raced\n', b'raced\n'))
        self.assertEqual(sorted(name for name in os.listdir(self.state) if name.startswith('.')), [])

    def test_a_ledger_or_an_unreadable_ledger_makes_the_set_the_fence(self):
        def unreadable():
            self.ledger()
            (self.root / 'var/lib/trachuan-deploy').chmod(0o777)
        for label, prepare in (('ledger', self.ledger), ('unreadable', unreadable)):
            for start, expected in (((CLEARING, LEGACY), (CLEARING, LEGACY)), ((None, None), (HELD, HELD)),
                                    ((CLEARING, None), (CLEARING, HELD)), ((None, LEGACY), (HELD, LEGACY))):
                with self.subTest(label, start=start):
                    self.setUp()
                    prepare()
                    for path, data in zip((self.marker('deploy'), self.canonical('deploy')), start):
                        if data is not None:
                            self.write(path, data)
                    self.holds.set('deploy', self.lock)
                    self.assertEqual(self.entries(), expected)

    def test_the_fence_still_writes_canonical_when_the_marker_fails(self):
        self.ledger()
        real = holds_module.create

        def failing(directory, name, data, *args):
            if os.path.samestat(os.fstat(directory), os.stat(self.markers)):
                raise OSError('marker link failed')
            return real(directory, name, data, *args)
        with mock.patch.object(holds_module, 'create', side_effect=failing), self.assertRaises(OSError) as caught:
            self.holds.set('deploy', self.lock)
        self.assertEqual(caught.exception.args, ('marker link failed',))
        self.assertEqual(self.entries(), (None, HELD))

    def test_a_missing_holds_directory_creates_only_an_absent_canonical(self):
        for ledger, start, expected in ((False, None, HELD), (False, LEGACY, LEGACY), (True, None, HELD), (True, LEGACY, LEGACY)):
            with self.subTest(ledger=ledger, start=start):
                self.setUp()
                shutil.rmtree(self.markers)
                if ledger:
                    self.ledger()
                if start is not None:
                    self.write(self.canonical('deploy'), start)
                self.assertEqual(self.holds.set('deploy', self.lock), ('canonical',))
                self.assertEqual(read(self.canonical('deploy')), expected)
                self.assertFalse(self.markers.exists())

    def test_other_holds_still_need_the_holds_directory(self):
        shutil.rmtree(self.markers)
        for name in ('operator', 'restore'):
            with self.subTest(name=name), self.assertRaises(ValueError):
                self.holds.set(name, self.lock)


class HostHoldTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.paths = Paths(Path(os.path.realpath(temporary.name)))
        self.paths.trusted_owner = os.getuid()
        self.paths.trusted_group = self.paths.root.stat().st_gid
        self.markers = self.paths.holds_state / 'holds'
        self.markers.mkdir(parents=True, mode=0o755)
        self.markers.chmod(0o755)
        self.paths.holds_lock.parent.mkdir(mode=0o755)
        self.paths.state.mkdir(parents=True, mode=0o700)
        self.runtime = self.paths.root / 'run/trachuan-ingress'
        self.runtime.mkdir(mode=0o755)
        self.permit = self.runtime / 'caddy-permit.json'
        self.permit.write_bytes(b'{}\n')
        self.ledger_path = self.paths.state / 'deploy-hold-ownership.json'
        self.runner = EdgeRunner()
        self.host = Host(self.paths, runner=self.runner)

    def ledger(self):
        self.ledger_path.write_bytes(b'{}\n')
        self.ledger_path.chmod(0o600)

    def entries(self):
        return read(self.markers / 'deploy-hold'), read(self.paths.hold)

    def busy(self):
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        lock = deploy_ingress_lock.acquire(root_fd, self.paths.trusted_owner, timeout=0)
        self.addCleanup(lock.release)
        return mock.patch.object(deploy_host_holds, 'HOLDS_WAIT', 0)

    def test_deploy_sets_revoke_the_permit_only_under_a_ledger(self):
        self.host.hold()
        self.assertEqual((self.entries(), self.permit.exists()), ((HELD, HELD), True))
        self.ledger()
        self.host.hold()
        self.assertFalse(self.permit.exists())
        self.permit.write_bytes(b'{}\n')
        self.host.holds().set_hold('operator')
        self.assertTrue(self.permit.exists())

    def test_a_missing_holds_directory_writes_held_canonical_under_the_lock(self):
        shutil.rmtree(self.markers)
        self.host.hold()
        self.assertEqual(self.entries(), (None, HELD))

    def test_a_failed_locked_set_creates_canonical_only_when_absent_whatever_the_ledger(self):
        for ledger, start, expected in ((False, None, HELD), (False, LEGACY, LEGACY), (True, None, HELD), (True, LEGACY, LEGACY)):
            for name in ('hold', 'hold_for_interrupted_install'):
                with self.subTest(ledger=ledger, start=start, call=name):
                    self.setUp()
                    if ledger:
                        self.ledger()
                    if start is not None:
                        self.paths.hold.write_bytes(start)
                        self.paths.hold.chmod(0o644)
                    with self.busy(), self.assertRaises(deploy_ingress_lock.Busy):
                        getattr(self.host, name)()
                    self.assertEqual(self.entries(), (None, expected))

    def test_every_deploy_hold_set_stops_both_edges_after_success_and_failure(self):
        self.host.hold()
        self.assertEqual((self.runner.stopped(), self.runner.running), (BOTH, set()))
        self.runner.running.update(('caddy', 'cloudflared'))
        self.runner.calls.clear()
        with self.busy(), self.assertRaises(deploy_ingress_lock.Busy):
            self.host.hold()
        self.assertEqual((self.runner.stopped(), self.runner.running), (BOTH, set()))

    def test_an_unproven_stop_fails_the_set_and_never_masks_a_set_failure(self):
        self.runner.stuck = {'caddy'}
        with self.assertRaises(EdgeStopUnproven):
            self.host.hold()
        self.assertEqual(self.entries(), (HELD, HELD))
        with self.busy(), self.assertRaises(deploy_ingress_lock.Busy):
            self.host.hold()
        self.assertEqual(self.runner.stopped(), BOTH * 2)

    def test_an_unsafe_lock_directory_fails_the_hold_write_but_stops_the_edges_and_falls_back_to_the_canonical_hold(self):
        self.paths.holds_lock.parent.chmod(0o777)
        self.assertEqual(edges.mode_of(self.paths), 'absent')
        with self.assertRaises(ValueError):
            self.host.hold()
        self.assertEqual(self.entries(), (None, HELD))
        self.assertEqual((self.runner.stopped(), self.runner.running), (BOTH, set()))

    def test_interrupted_install_refuses_a_rendered_connector_without_markers(self):
        shutil.rmtree(self.markers)
        with mock.patch.object(self.host, 'connector_rendered', return_value=False):
            self.host.hold_for_interrupted_install()
        self.assertEqual(self.entries(), (None, HELD))
        with mock.patch.object(self.host, 'connector_rendered', return_value=True), self.assertRaises(ValueError):
            self.host.hold_for_interrupted_install()
        self.markers.mkdir(mode=0o755)
        self.markers.chmod(0o755)
        with mock.patch.object(self.host, 'connector_rendered', return_value=True):
            self.host.hold_for_interrupted_install()
        self.assertEqual(self.entries(), (HELD, HELD))


class HoldCommandFenceTest(CliFixture):
    def test_hold_set_deploy_revokes_the_permit_under_a_ledger(self):
        runtime = self.root / 'run/trachuan-ingress'
        runtime.mkdir(mode=0o755)
        permit = runtime / 'caddy-permit.json'
        permit.write_bytes(b'{}\n')
        ledger = self.deploy_dir / 'deploy-hold-ownership.json'
        ledger.write_bytes(b'{}\n')
        ledger.chmod(0o600)
        self.marker.write_bytes(CLEARING)
        self.marker.chmod(0o644)
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        self.assertFalse(permit.exists())
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (CLEARING, HELD))

    def test_hold_set_deploy_fails_after_writing_when_revocation_fails(self):
        runtime = self.root / 'run/trachuan-ingress'
        runtime.mkdir(mode=0o777)
        runtime.chmod(0o777)
        ledger = self.deploy_dir / 'deploy-hold-ownership.json'
        ledger.write_bytes(b'{}\n')
        ledger.chmod(0o600)
        self.assertEqual(self.invoke('hold', 'set', 'deploy')[0], 1)
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))


class SetHoldRuleTest(HoldsFixture):
    def test_set_hold_reports_the_covered_entries(self):
        root_fd = self.root_fd
        self.assertEqual(rules.set_hold(self.holds, 'deploy', self.lock, root_fd=root_fd, owner=self.owner, group=self.group),
                         ('marker', 'canonical'))
        shutil.rmtree(self.markers)
        self.assertEqual(rules.set_hold(self.holds, 'deploy', self.lock, root_fd=root_fd, owner=self.owner, group=self.group),
                         ('canonical',))


if __name__ == '__main__':
    unittest.main()
