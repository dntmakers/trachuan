import hashlib
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

from updater import deploy_host_admin, deploy_host_caddy as caddy
from updater import host_caddy_verifier_test as fixtures


class CaddyMountBackingTest(unittest.TestCase):
    def test_same_device_ancestor_or_rootless_replacement_refuses(self):
        for namespace, target in (('host', 'ancestor'), ('host', 'root'), ('rootless', 'ancestor'),
                                  ('rootless', 'root')):
            with self.subTest(namespace=namespace, target=target), tempfile.TemporaryDirectory() as directory:
                host, candidate, profile, manager, generator = fixtures.HeldCaddyVerifierTest().fixture(directory)
                key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
                original = b'1 0 8:1 / / rw - ext4 /dev/synthetic rw\n'
                if target == 'root':
                    altered = b'1 0 8:1 /different / rw - ext4 /dev/synthetic rw\n'
                else:
                    altered = original + ('2 1 8:1 /other ' + profile['graph_root'] +
                                          ' rw - ext4 /dev/synthetic rw\n').encode()
                if namespace == 'host':
                    (host.paths.root / 'proc/self/mountinfo').write_bytes(altered)
                    manager['rootless_mounts'] = original
                else:
                    manager['rootless_mounts'] = altered
                with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                        mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                    with self.assertRaises(ValueError):
                        deploy_host_admin.verify_held_caddy(host, candidate)

    def test_unknown_subtree_mount_and_duplicate_mountpoint_refuse(self):
        for duplicate in (False, True):
            with self.subTest(duplicate=duplicate), tempfile.TemporaryDirectory() as directory:
                host, candidate, profile, manager, generator = fixtures.HeldCaddyVerifierTest().fixture(directory)
                key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
                target = '/' if duplicate else profile['graph_root'] + '/volumes/trachuan-caddy-data/_data/extra'
                data = ('1 0 8:1 / / rw - ext4 /dev/synthetic rw\n2 1 8:1 /other ' + target +
                        ' rw - ext4 /dev/synthetic rw\n').encode()
                manager['rootless_mounts'] = data
                with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                        mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                    with self.assertRaises(ValueError):
                        deploy_host_admin.verify_held_caddy(host, candidate)

    def test_dedicated_backing_mounts_allow_different_enrolled_namespace_chains(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = fixtures.HeldCaddyVerifierTest().fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            root = '11 0 8:1 / / rw - ext4 /dev/synthetic rw\n'
            point = profile['graph_root']
            host_line = '25 11 8:2 /storage ' + point + ' rw - ext4 /dev/trusted rw\n'
            rootless_line = '36 11 8:3 /tenant /home/trachuan rw - ext4 /dev/tenant rw\n'
            (host.paths.root / 'proc/self/mountinfo').write_text(root + host_line)
            manager['rootless_mounts'] = (root + rootless_line).encode()
            profile['backing_mounts']['host'] = profile['backing_mounts']['host'] + [{
                'device': '8:2', 'root': '/storage', 'mountpoint': point, 'options': ['rw'], 'optional': [],
                'filesystem': 'ext4', 'source': '/dev/trusted', 'super_options': ['rw']}]
            profile['backing_mounts']['rootless'] = profile['backing_mounts']['rootless'] + [{
                'device': '8:3', 'root': '/tenant', 'mountpoint': '/home/trachuan', 'options': ['rw'],
                'optional': [], 'filesystem': 'ext4', 'source': '/dev/tenant', 'super_options': ['rw']}]
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                result = deploy_host_admin.verify_held_caddy(host, candidate)
                self.assertNotEqual(result['volumes']['backing']['host'], result['volumes']['backing']['rootless'])
                (host.paths.root / 'proc/self/mountinfo').write_text(root.replace('11 0', '91 0') +
                    host_line.replace('25 11', '92 91'))
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['volumes']['backing'],
                                 result['volumes']['backing'])

    def test_backing_replacement_during_loopback_refuses(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = fixtures.HeldCaddyVerifierTest().fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            host.probe.side_effect = lambda: manager.update(
                rootless_mounts=b'1 0 8:1 /different / rw - ext4 /dev/synthetic rw\n')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                with self.assertRaisesRegex(ValueError, 'caddy volume backing mismatch'):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_invalid_or_unverified_propagation_fails_closed(self):
        cases = (b'1 0 8:1 / / rw shared:7 - ext4 /dev/synthetic rw\n',
                 b'1 0 8:1 / / rw mystery - ext4 /dev/synthetic rw\n',
                 b'1 0 8:1 / / rw - ext4 /dev/synthetic rw\n1 0 8:1 / /tmp rw - ext4 /dev/synthetic rw\n')
        for data in cases:
            with self.subTest(data=data), tempfile.TemporaryDirectory() as directory:
                host, candidate, profile, manager, generator = fixtures.HeldCaddyVerifierTest().fixture(directory)
                key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
                manager['rootless_mounts'] = data
                with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                        mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                    with self.assertRaises(ValueError):
                        deploy_host_admin.verify_held_caddy(host, candidate)

    def test_unrelated_overlay_is_ignored_and_backing_is_bound(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = fixtures.HeldCaddyVerifierTest().fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            data = ('1 0 8:1 / / rw - ext4 /dev/synthetic rw\n2 1 0:42 / ' + profile['graph_root'] +
                    '/overlay/other/merged rw - overlay overlay rw\n').encode()
            (host.paths.root / 'proc/self/mountinfo').write_bytes(data)
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                result = deploy_host_admin.verify_held_caddy(host, candidate)
            self.assertIn('backing', result['volumes'])
