import json
import os
from pathlib import Path
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

from updater import deploy_host_admin as admin
from updater.deploy_io import CommandError


REFERENCE = 'example.test/caddy@sha256:' + 'a' * 64
TEMPLATE = b'[Container]\nImage=@CADDY_IMAGE@\n'


class FakeHost:
    def __init__(self, quadlet, exists=False, running=False, digests=(REFERENCE,)):
        self.paths = SimpleNamespace(quadlet=quadlet)
        self.exists, self.running, self.digests, self.calls = exists, running, list(digests), []

    def user(self, *args, **kwargs):
        self.calls.append(args)
        if args[:3] == ('podman', 'container', 'exists'):
            if not self.exists:
                raise CommandError('no such container', returncode=1)
            return b''
        if args[:3] == ('podman', 'container', 'inspect'):
            if not self.exists:
                raise CommandError('no such container', returncode=125)
            return b'true\n' if self.running else b'false\n'
        if args[:3] == ('podman', 'image', 'inspect'):
            return json.dumps([{'RepoDigests': self.digests}]).encode()
        raise AssertionError('unexpected command %r' % (args,))


class StoppedCaddyTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.base = Path(temporary.name)
        self.quadlet = self.base / 'quadlet'
        self.quadlet.mkdir()
        (self.base / 'root').mkdir()
        self.candidate = SimpleNamespace(files={'quadlet/trachuan-caddy.container': TEMPLATE},
                                         manifest={'images': {}, 'upstream': {'caddy': REFERENCE}})
        self.properties = dict(LoadState='loaded', SourcePath=str(self.quadlet / 'trachuan-caddy.container'),
                               NeedDaemonReload=False, DropInPaths=[], ActiveState='inactive', MainPID=0, ControlPID=0)

    def verify(self, host):
        host.paths.user_units = self.base / 'user'
        host.paths.root = self.base / 'root'
        with mock.patch.object(admin, 'signed_inputs', return_value=(REFERENCE, b'', {})) as signed, \
                mock.patch.object(admin, 'account', return_value=SimpleNamespace(uid=1001)), \
                mock.patch.object(admin, 'unit_property',
                                  side_effect=lambda host, unit, interface, name, kind: self.properties[name]):
            admin.verify_stopped_caddy(host, self.candidate)
        signed.assert_called_once_with(host, self.candidate)

    def test_a_removed_or_stopped_container_is_held(self):
        for exists in (False, True):
            with self.subTest(exists=exists):
                self.verify(FakeHost(self.quadlet, exists=exists))

    def test_a_unit_left_failed_by_the_stop_is_held(self):
        self.properties.update(ActiveState='failed')
        self.verify(FakeHost(self.quadlet))

    def test_a_running_container_is_refused(self):
        with self.assertRaisesRegex(ValueError, 'held caddy running'):
            self.verify(FakeHost(self.quadlet, exists=True, running=True))

    def test_the_loaded_unit_must_be_the_signed_source_current_and_stopped(self):
        for name, value in (('LoadState', 'not-found'), ('SourcePath', '/elsewhere'), ('NeedDaemonReload', True),
                            ('DropInPaths', ['/etc/systemd/user/trachuan-caddy.service.d/x.conf']),
                            ('ActiveState', 'active'), ('MainPID', 7), ('ControlPID', 9)):
            with self.subTest(name):
                self.setUp()
                self.properties[name] = value
                with self.assertRaisesRegex(ValueError, 'held caddy loaded unit mismatch'):
                    self.verify(FakeHost(self.quadlet))
        self.setUp()
        self.properties.update(ActiveState='failed', ControlPID=9)
        with self.assertRaisesRegex(ValueError, 'held caddy loaded unit mismatch'):
            self.verify(FakeHost(self.quadlet))
        self.setUp()
        self.properties.update(DropInPaths=['/usr/lib/systemd/user/service.d/10-vendor.conf'])
        self.verify(FakeHost(self.quadlet))

    def test_every_drop_in_directory_quadlet_or_systemd_would_read_is_refused_even_empty(self):
        searched = ('quadlet/', 'root/run/user/1001/containers/systemd/', 'root/etc/containers/systemd/users/1001/',
                    'root/etc/containers/systemd/users/', 'root/usr/share/containers/systemd/users/1001/',
                    'root/usr/share/containers/systemd/users/')
        forms = ('trachuan-caddy.container.d', 'trachuan-.container.d', 'container.d')
        depths = ('', 'proofsub/', 'proofsub/deeper/')
        directories = [base + depth + form for base in searched for depth in depths for form in forms]
        for directory in directories + ['user/trachuan-caddy.service.d']:
            with self.subTest(directory):
                self.setUp()
                (self.base / directory).mkdir(parents=True)
                with self.assertRaisesRegex(ValueError, 'caddy drop-in present'):
                    self.verify(FakeHost(self.quadlet))

    def test_a_drop_in_reached_through_a_symlinked_directory_or_a_dangling_link_is_refused(self):
        outside = self.base / 'outside'
        (outside / 'trachuan-.container.d').mkdir(parents=True)
        self.quadlet.joinpath('linked').symlink_to(outside)
        with self.assertRaisesRegex(ValueError, 'caddy drop-in present'):
            self.verify(FakeHost(self.quadlet))
        for dangling in ('quadlet/trachuan-caddy.container.d', 'user/trachuan-caddy.service.d'):
            with self.subTest(dangling):
                self.setUp()
                (self.base / dangling).parent.mkdir(parents=True, exist_ok=True)
                (self.base / dangling).symlink_to(self.base / 'missing')
                with self.assertRaisesRegex(ValueError, 'caddy drop-in present'):
                    self.verify(FakeHost(self.quadlet))

    def test_a_chain_at_the_depth_bound_is_searched_and_one_past_it_is_too_deep(self):
        for depth, refused in ((31, False), (32, True)):
            with self.subTest(depth=depth):
                self.setUp()
                chain = self.quadlet.joinpath(*['d'] * depth)
                chain.mkdir(parents=True)
                if refused:
                    with self.assertRaisesRegex(ValueError, '^caddy drop-in search too deep$'):
                        self.verify(FakeHost(self.quadlet))
                else:
                    self.verify(FakeHost(self.quadlet))

    def test_a_tree_past_the_entry_budget_fails_closed(self):
        for count, refused in ((1000, False), (1001, True)):
            with self.subTest(count=count):
                self.setUp()
                many = self.base / 'many'
                many.mkdir()
                for index in range(count - 1):
                    many.joinpath(str(index)).touch()
                self.quadlet.joinpath('linked').symlink_to(many)
                if refused:
                    with self.assertRaisesRegex(ValueError, '^caddy drop-in search too large$'):
                        self.verify(FakeHost(self.quadlet))
                else:
                    self.verify(FakeHost(self.quadlet))

    def test_the_entry_budget_spans_every_search_directory(self):
        for count, refused in ((500, False), (501, True)):
            with self.subTest(count=count):
                self.setUp()
                other = self.base / 'root/etc/containers/systemd/users'
                other.mkdir(parents=True)
                for directory in (self.quadlet, other):
                    for index in range(count):
                        directory.joinpath(str(index)).touch()
                if refused:
                    with self.assertRaisesRegex(ValueError, '^caddy drop-in search too large$'):
                        self.verify(FakeHost(self.quadlet))
                else:
                    self.verify(FakeHost(self.quadlet))

    def test_an_entry_that_cannot_be_inspected_fails_closed(self):
        self.quadlet.joinpath('self').symlink_to(self.quadlet / 'self')
        with self.assertRaisesRegex(ValueError, '^caddy drop-in search failed$'):
            self.verify(FakeHost(self.quadlet))
        self.setUp()
        (self.base / 'root/run/user').mkdir(parents=True)
        (self.base / 'root/run/user/1001').write_text('not a directory\n')
        with self.assertRaisesRegex(ValueError, '^caddy drop-in search failed$'):
            self.verify(FakeHost(self.quadlet))

    def test_a_symlink_loop_or_an_unreadable_directory_fails_closed(self):
        (self.quadlet / 'proofsub').mkdir()
        (self.quadlet / 'proofsub/back').symlink_to(self.quadlet)
        with self.assertRaisesRegex(ValueError, '^caddy drop-in search loop$'):
            self.verify(FakeHost(self.quadlet))
        if os.geteuid() == 0:
            return
        self.setUp()
        hidden = self.quadlet / 'hidden'
        hidden.mkdir()
        hidden.chmod(0)
        self.addCleanup(hidden.chmod, 0o755)
        with self.assertRaisesRegex(ValueError, 'caddy drop-in search failed'):
            self.verify(FakeHost(self.quadlet))

    def test_a_drop_in_for_another_unit_or_type_is_not_read(self):
        for directory in ('trachuan-web.container.d', 'volume.d', 'trachuan-caddy-data.volume.d'):
            with self.subTest(directory):
                self.setUp()
                (self.quadlet / directory).mkdir(parents=True)
                self.verify(FakeHost(self.quadlet))

    def test_the_local_image_digest_must_match(self):
        with self.assertRaisesRegex(ValueError, 'caddy image digest mismatch'):
            self.verify(FakeHost(self.quadlet, digests=('example.test/caddy@sha256:' + 'b' * 64,)))

    def test_an_unexpected_container_error_is_not_read_as_stopped(self):
        host = FakeHost(self.quadlet)
        real = host.user

        def broken(*args, **kwargs):
            if args[:3] == ('podman', 'container', 'exists'):
                raise CommandError('podman failed', returncode=125)
            return real(*args, **kwargs)
        host.user = broken
        with self.assertRaises(CommandError):
            self.verify(host)

    def test_a_held_bootstrap_verifies_the_connector_it_just_stopped_as_held(self):
        for caddy_held, markers, expected in ((True, 0, True), (False, 0, False), (False, 75, True)):
            with self.subTest(caddy_held=caddy_held, markers=markers):
                host = mock.Mock()
                host.holds.return_value.check.return_value = markers
                host.user.side_effect = lambda *args, **kwargs: (
                    b'' if args[2] == 'exists' else b'true\n' if '{{.State.Running}}' in args else b'server\n')
                candidate = SimpleNamespace(manifest={'images': {'server': 'server'}, 'upstream': {'cloudflared': 'tunnel'}})
                with mock.patch.object(admin, 'installed_release'), mock.patch.object(admin, 'connector_identity'):
                    admin.confirm(host, candidate, caddy_held)
                host.verify_connector.assert_called_once_with(candidate, expected)


class HeldConnectorTest(unittest.TestCase):
    def verify(self, **properties):
        values = dict(LoadState='loaded', SourcePath='/units/trachuan-cloudflared.container', ActiveState='inactive',
                      MainPID=0, ControlPID=0, Result='success', NeedDaemonReload=False)
        values.update(properties)
        host = FakeHost(Path('/units'), digests=('example.test/tunnel@sha256:' + 'c' * 64,))
        real = host.user

        def user(*args, **kwargs):
            if args[0] == 'env':
                return b'---trachuan-cloudflared.service---\n'
            return real(*args, **kwargs)
        host.user = user
        with mock.patch.object(admin, 'unit_property', side_effect=lambda host, unit, interface, name, kind: values[name]):
            admin.verify_held_connector(host, Path('/units/trachuan-cloudflared.container'),
                                        'example.test/tunnel@sha256:' + 'c' * 64)

    def test_a_stop_that_leaves_the_connector_failed_is_held(self):
        for result in ('exit-code', 'signal', 'timeout'):
            with self.subTest(result):
                self.verify(ActiveState='failed', Result=result)

    def test_a_failed_connector_with_a_process_left_is_not_held(self):
        for name, value in (('MainPID', 7), ('ControlPID', 9)):
            with self.subTest(name), self.assertRaisesRegex(ValueError, 'held connector unit state mismatch'):
                self.verify(ActiveState='failed', Result='exit-code', **{name: value})

    def test_an_inactive_connector_with_a_process_left_is_not_held(self):
        for name, value in (('MainPID', 7), ('ControlPID', 9)):
            with self.subTest(name), self.assertRaisesRegex(ValueError, 'held connector unit state mismatch'):
                self.verify(ActiveState='inactive', **{name: value})

    def test_a_stale_loaded_connector_unit_is_not_held(self):
        with self.assertRaisesRegex(ValueError, 'held connector unit state mismatch'):
            self.verify(NeedDaemonReload=True)

    def test_an_inactive_connector_keeps_its_result_checks(self):
        self.verify()
        for state in ('active', 'activating', 'deactivating'):
            with self.subTest(state), self.assertRaisesRegex(ValueError, 'held connector unit state mismatch'):
                self.verify(ActiveState=state)
        with self.assertRaisesRegex(ValueError, 'connector unit failed'):
            self.verify(Result='exit-code')


class StopProofTest(unittest.TestCase):
    def proof(self, exists, running):
        host = FakeHost(Path('/units'), exists=exists, running=running)
        values = dict(LoadState='loaded', ActiveState='inactive', MainPID=0, ControlPID=0)
        with mock.patch.object(admin, 'unit_property', side_effect=lambda host, path, interface, name, kind: values[name]):
            admin._proof(host, 'caddy', admin.EDGE_UNITS['caddy'], None)
        return host.calls

    def test_a_stopped_container_that_still_exists_proves_the_stop(self):
        calls = self.proof(exists=True, running=False)
        self.assertIn(('podman', 'container', 'inspect', '--format', '{{.State.Running}}', 'trachuan-caddy'), calls)

    def test_a_container_that_still_runs_does_not(self):
        with self.assertRaisesRegex(admin.EdgeStopUnproven, 'edge container still running'):
            self.proof(exists=True, running=True)

    def test_a_removed_container_proves_the_stop(self):
        self.proof(exists=False, running=False)


class ImagePinsTest(unittest.TestCase):
    def test_one_parse_rule_for_the_installed_release_and_the_held_caddy_inputs(self):
        from updater import deploy_image_pins as image_pins
        images = {name: 'example.test/%s@sha256:%s' % (name, 'a' * 64) for name in ('server', 'web', 'queryembed', 'postgres')}
        manifest = {'images': images, 'upstream': {'caddy': REFERENCE}}
        lines = ['CADDY_IMAGE=' + REFERENCE] + ['%s_IMAGE=%s' % (name.upper(), value) for name, value in sorted(images.items())]
        canonical = '\n'.join(lines) + '\n'
        cases = (('canonical', canonical, None),
                 ('reordered with a comment and blank line', '# pins\n\n' + '\n'.join(reversed(lines)) + '\n', None),
                 ('duplicate', canonical + 'CADDY_IMAGE=%s\n' % REFERENCE, 'refused: duplicate CADDY_IMAGE'),
                 ('missing', '\n'.join(lines[1:]) + '\n', 'refused: missing CADDY_IMAGE'),
                 ('unknown key', canonical + 'OTHER_IMAGE=x\n', 'refused: unknown image key'),
                 ('no separator', canonical + 'SERVER_IMAGE\n', 'refused: invalid image assignment'),
                 ('bad digest', canonical.replace(REFERENCE, 'x@sha256:abc'), 'refused: invalid digest reference for CADDY_IMAGE'),
                 ('other digest', canonical.replace('a' * 64, 'b' * 64), 'refused'))
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'images.env'
            for label, text, outcome in cases:
                with self.subTest(label):
                    path.write_text(text)
                    if outcome is None:
                        image_pins.require_pins(path, manifest, 'refused')
                        continue
                    with self.assertRaises(ValueError) as caught:
                        image_pins.require_pins(path, manifest, 'refused')
                    self.assertEqual(str(caught.exception), outcome)

    def test_an_images_env_that_is_not_a_regular_file_names_itself(self):
        from updater import deploy_image_pins as image_pins
        with tempfile.TemporaryDirectory() as directory:
            for label in ('directory', 'symlink', 'missing'):
                with self.subTest(label):
                    path = Path(directory) / label / 'images.env'
                    path.parent.mkdir()
                    if label == 'directory':
                        path.mkdir()
                    elif label == 'symlink':
                        path.symlink_to(Path(directory) / 'elsewhere')
                    with self.assertRaisesRegex(ValueError, '^images.env is not a readable regular file$'):
                        image_pins.read_pins(path)

if __name__ == '__main__':
    unittest.main()
