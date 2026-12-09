import os
import shutil
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from updater.deploy_host import Host
from updater.deploy_host_holds import HostHolds
from updater.deploy_store import Paths
from updater.deploy_io import CommandError
from updater.deploy_ingress_closing import EdgeStopUnproven


CADDY_UNIT = '/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice'
CONNECTOR_UNIT = '/org/freedesktop/systemd1/unit/trachuan_2dcloudflared_2eservice'
GET = ('busctl', '--user', '--json=short', 'get-property', 'org.freedesktop.systemd1')


def unit_property(args, values):
    if args[:5] != GET or args[5] not in (CADDY_UNIT, CONNECTOR_UNIT) or args[7] not in values:
        return None
    kind, data = values[args[7]]
    return ('{"type":"%s","data":%s}' % (kind, data if kind == 'u' else '"%s"' % data)).encode()


class HoldVerifierTest(unittest.TestCase):
    def test_operator_authorization_needs_settled_valid_pair(self):
        host = Host(Paths(Path('/synthetic')))
        observe = Mock()
        holds = HostHolds(host.paths)
        with patch.object(host, 'holds', return_value=holds), patch.object(holds, 'observe', observe):
            for marker, canonical, allowed in ((b'held\n', b'held\n', True), (b'clearing\n', b'held\n', False),
                                               (b'held\n', None, False), (None, b'held\n', False),
                                               (None, None, False)):
                observe.return_value = dict(marker=marker, canonical=canonical, marker_id=None, canonical_id=None)
                self.assertEqual(host.operator_held(), allowed)
            observe.side_effect = ValueError('invalid')
            with self.assertRaises(ValueError):
                host.operator_held()

    def test_operator_hold_uses_real_file_validation(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.trusted_owner = os.getuid()
            paths.trusted_group = paths.root.stat().st_gid
            paths.holds_lock.parent.mkdir(parents=True, exist_ok=True)
            markers = paths.holds_state / 'holds'
            markers.mkdir(parents=True, mode=0o755)
            markers.chmod(0o755)
            host = Host(paths)
            host.holds().set_hold('operator')
            self.assertTrue(host.operator_held())
            marker, canonical = markers / 'operator-hold', paths.holds_state / 'admin-hold'
            marker.write_bytes(b'clearing\n')
            self.assertFalse(host.operator_held())
            marker.write_bytes(b'held\n')
            canonical.unlink()
            self.assertFalse(host.operator_held())
            marker.write_bytes(b'invalid\n')
            with self.assertRaises(ValueError):
                host.operator_held()

    def test_interrupted_install_checks_both_edges(self):
        host = Host(Paths(Path('/synthetic')))
        calls = []
        def user(*args, **kwargs):
            calls.append(args)
            if args[0] == 'podman':
                raise CommandError('absent', returncode=1)
            if args[:3] == ('systemctl', '--user', 'stop'):
                raise CommandError('not loaded', returncode=5)
            found = unit_property(args, {'LoadState': ('s', 'not-found')})
            if found is None:
                raise AssertionError(args)
            return found
        host.user = user
        host.stop_edges_for_interrupted_install()
        self.assertEqual([args[3] for args in calls if args[:3] == ('systemctl', '--user', 'stop')],
                         ['trachuan-caddy.service', 'trachuan-cloudflared.service'])
        self.assertIn(GET + (CADDY_UNIT, 'org.freedesktop.systemd1.Unit', 'LoadState'), calls)
        self.assertIn(GET + (CONNECTOR_UNIT, 'org.freedesktop.systemd1.Unit', 'LoadState'), calls)

    def test_a_failed_stop_of_a_loaded_edge_is_not_masked_by_its_state(self):
        host = Host(Paths(Path('/synthetic')))

        def user(*args, **kwargs):
            if args[:3] == ('systemctl', '--user', 'stop'):
                raise CommandError('command timed out', reason='timeout')
            if args[0] == 'podman':
                raise CommandError('absent', returncode=1)
            return unit_property(args, {'LoadState': ('s', 'loaded'), 'ActiveState': ('s', 'inactive'), 'MainPID': ('u', 0), 'ControlPID': ('u', 0)})
        host.user = user
        with self.assertRaisesRegex(CommandError, 'timed out'):
            host.stop_edges_for_interrupted_install()

    def test_interrupted_install_checks_second_edge_after_first_fails(self):
        host = Host(Paths(Path('/synthetic')))
        calls = []
        def user(*args, **kwargs):
            calls.append(args)
            if 'trachuan-caddy.service' in args or CADDY_UNIT in args:
                raise CommandError('failed')
            if args[0] == 'podman':
                raise CommandError('absent', returncode=1)
            found = unit_property(args, {'LoadState': ('s', 'loaded'), 'ActiveState': ('s', 'inactive'), 'MainPID': ('u', 0), 'ControlPID': ('u', 0)})
            return b'' if found is None else found
        host.user = user
        with self.assertRaises(EdgeStopUnproven):
            host.stop_edges_for_interrupted_install()
        self.assertTrue(any(args[:3] == ('systemctl', '--user', 'stop') and
                            'trachuan-cloudflared.service' in args for args in calls))
        self.assertTrue(any('trachuan-cloudflared' in args and args[0] == 'podman' for args in calls))

    def test_interrupted_install_sets_canonical_hold_without_markers(self):
        with tempfile.TemporaryDirectory() as root:
            host = Host(Paths(Path(root)))
            host.paths.trusted_owner = os.getuid()
            host.paths.trusted_group = host.paths.root.stat().st_gid
            host.paths.hold.parent.mkdir(parents=True)
            host.paths.holds_lock.parent.mkdir(parents=True)
            host.hold_for_interrupted_install()
            self.assertEqual(host.paths.hold.read_bytes(), b'held\n')
            with patch.object(host, 'connector_rendered', return_value=True), self.assertRaises(ValueError):
                host.hold_for_interrupted_install()
            shutil.rmtree(host.paths.holds_lock.parent)
            host.paths.hold.unlink()
            with self.assertRaises(ValueError):
                host.hold_for_interrupted_install()
            self.assertEqual(host.paths.hold.read_bytes(), b'held\n')

    def test_interrupted_install_writes_both_holds_when_markers_exist(self):
        with tempfile.TemporaryDirectory() as root:
            host = Host(Paths(Path(root)))
            host.paths.trusted_owner = os.getuid()
            host.paths.trusted_group = host.paths.root.stat().st_gid
            host.paths.holds_lock.parent.mkdir(parents=True)
            (host.paths.holds_state / 'holds').mkdir(parents=True, mode=0o755)
            (host.paths.holds_state / 'holds').chmod(0o755)
            host.hold_for_interrupted_install()
            self.assertEqual((host.paths.holds_state / 'holds/deploy-hold').read_bytes(), b'held\n')
            self.assertEqual(host.paths.hold.read_bytes(), b'held\n')
            (host.paths.holds_state / 'holds').chmod(0o775)
            host.paths.hold.unlink()
            with self.assertRaises(ValueError):
                host.hold_for_interrupted_install()
            self.assertEqual(host.paths.hold.read_bytes(), b'held\n')
