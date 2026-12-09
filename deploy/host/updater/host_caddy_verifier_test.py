import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

from updater import deploy_host_admin, deploy_host_caddy as caddy, deploy_host_caddy_volumes as caddy_volumes
from updater.deploy_io import CommandError
from updater.deploy_host import Host, pins
from updater.deploy_store import Paths


class HeldCaddyVerifierTest(unittest.TestCase):
    def fixture(self, directory):
        hostdir = Path(__file__).parents[1]
        paths = Paths(Path(directory))
        paths.trusted_owner = os.getuid()
        paths.trusted_group = paths.root.stat().st_gid
        for path in (paths.host / 'quadlet', paths.quadlet, paths.root / 'usr/lib/systemd/system-generators'):
            path.mkdir(parents=True)
        generator = paths.root / 'usr/lib/systemd/system-generators/podman-system-generator'
        generator.write_bytes(b'synthetic generator')
        names = ('Caddyfile', 'client-address-log.sh', 'wait-healthy.sh', 'client-address-check.caddy',
                 'quadlet/trachuan-caddy.container', 'quadlet/trachuan-caddy-data.volume',
                 'quadlet/trachuan-caddy-config.volume')
        files = {name: (hostdir / name).read_bytes() for name in names}
        reference = 'docker.io/library/caddy@sha256:' + 'b' * 64
        images = {name: 'example.test/%s@sha256:%s' % (name, 'b' * 64) for name in ('server', 'web', 'queryembed', 'postgres')}
        manifest = {'images': images, 'upstream': {'caddy': reference}, 'host_bundle': {'sha256': 'c' * 64}}
        candidate = SimpleNamespace(hash='a' * 64, manifest=manifest, files=files)
        (paths.host / 'images.env').write_bytes(pins(manifest))
        for name in ('Caddyfile', 'client-address-log.sh', 'wait-healthy.sh'):
            (paths.host / name).write_bytes(files[name])
        template = files['quadlet/trachuan-caddy.container']
        (paths.host / 'quadlet/trachuan-caddy.container').write_bytes(template)
        (paths.quadlet / 'trachuan-caddy.container').write_bytes(template.replace(b'@CADDY_IMAGE@', reference.encode()))
        for name in ('trachuan-caddy-data.volume', 'trachuan-caddy-config.volume'):
            (paths.quadlet / name).write_bytes(files['quadlet/' + name])
            (paths.host / 'quadlet' / name).write_bytes(files['quadlet/' + name])
        values = {'s': '', 'as': [], 'b': False, 't': 0, 'a(sb)': [], 'a(ssbt)': [],
                  'a(sasbttttuii)': [], '(bas)': [False, []], 'a(ss)': [], 'a(iayu)': [], '(aiai)': [[], []]}
        properties = {key: (caddy.expected_type(key[1]), values[caddy.expected_type(key[1])]) for key in caddy.REQUIRED}
        properties[(caddy.UNIT_INTERFACE, 'LoadState')] = ('s', 'loaded')
        properties[(caddy.UNIT_INTERFACE, 'SourcePath')] = ('s', str(paths.quadlet / 'trachuan-caddy.container'))
        properties[(caddy.UNIT_INTERFACE, 'FragmentPath')] = ('s', '/run/user/501/systemd/generator/trachuan-caddy.service')
        properties[(caddy.SERVICE, 'ExecStart')] = ('a(sasbttttuii)',
                                                  [['/usr/bin/podman', ['/usr/bin/podman', 'run', reference], False]])
        properties[(caddy.SERVICE, 'ExecCondition')] = ('a(sasbttttuii)',
            [['/usr/bin/python3', ['/usr/bin/python3', '-I', '/usr/local/libexec/trachuan/ingress-hold.py', 'caddy'], False]])
        properties[(caddy.SERVICE, 'ExecStartPre')] = ('a(sasbttttuii)',
            [['/usr/bin/test', ['/usr/bin/test', '!', '-e', '/srv/trachuan/state/deploy-hold'], False]])
        source = str(paths.quadlet / 'trachuan-caddy.container').encode()
        generated = (b'[Unit]\nSourcePath=@SOURCE@\n[Service]\n'
                     b'ExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy\n'
                     b'ExecStartPre=/usr/bin/test ! -e /srv/trachuan/state/deploy-hold\n'
                     b'ExecStart=/usr/bin/podman run @IMAGE@\n')
        profile = {'template_sha256': hashlib.sha256(template).hexdigest(), 'generated': generated,
                   'properties': properties, 'mounts': [], 'dropins': {}, 'manager_environment': []}
        manager = {'state': 'inactive', 'result': 'success', 'image': reference,
                   'generated': generated.replace(b'@SOURCE@', source).replace(b'@IMAGE@', reference.encode()),
                   'properties': dict(properties), 'container': None, 'exec_flags': {}, 'volume_options': {},
                   'condition': (b'ExecCondition={ path=/usr/bin/python3 ; argv[]=/usr/bin/python3 -I '
                                 b'/usr/local/libexec/trachuan/ingress-hold.py caddy ; ignore_errors=no ; '
                                 b'start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\n')}
        manager['volume_generated'], manager['volume_properties'] = {}, {}
        profile['volume_profiles'] = {}
        profile['graph_root'] = '/home/trachuan/.local/share/containers/storage'
        backing = {'device': '8:1', 'root': '/', 'mountpoint': '/', 'options': ['rw'], 'optional': [],
                   'filesystem': 'ext4', 'source': '/dev/synthetic', 'super_options': ['rw']}
        profile['backing_mounts'] = {'host': [backing], 'rootless': [backing]}
        manager['rootless_mounts'] = None
        for kind in ('data', 'config'):
            volume = 'trachuan-caddy-' + kind
            sourcepath = str(paths.quadlet / (volume + '.volume'))
            fragmentpath = '/run/user/501/systemd/generator/' + volume + '-volume.service'
            generated_volume = (b'[Unit]\nSourcePath=@SOURCE@\n[Service]\nExecStart=/usr/bin/podman volume create --ignore '
                                + volume.encode() + b'\n')
            volume_props = dict(properties)
            volume_props[(caddy.UNIT_INTERFACE, 'SourcePath')] = ('s', sourcepath)
            volume_props[(caddy.UNIT_INTERFACE, 'FragmentPath')] = ('s', fragmentpath)
            volume_props[(caddy.SERVICE, 'ExecStart')] = ('a(sasbttttuii)',
                [['/usr/bin/podman', ['/usr/bin/podman', 'volume', 'create', '--ignore', volume], False]])
            volume_props[(caddy.SERVICE, 'Type')] = ('s', 'oneshot')
            volume_props[(caddy.SERVICE, 'ExecStartPre')] = ('a(sasbttttuii)', [])
            volume_props[(caddy.SERVICE, 'ExecCondition')] = ('a(sasbttttuii)', [])
            manager['volume_properties'][volume] = dict(volume_props)
            manager['volume_generated'][volume] = generated_volume.replace(b'@SOURCE@', sourcepath.encode())
            profile['volume_profiles'][volume] = {'generated': generated_volume, 'properties': volume_props, 'dropins': {},
                'inspect': {'Name': volume, 'Driver': 'local', 'Options': {}, 'Scope': 'local',
                            'Mountpoint': profile['graph_root'] + '/volumes/' + volume + '/_data'}}
            fragment = paths.root / fragmentpath.lstrip('/')
            fragment.parent.mkdir(parents=True, exist_ok=True)
            fragment.write_bytes(manager['volume_generated'][volume])
            (paths.root / profile['volume_profiles'][volume]['inspect']['Mountpoint'].lstrip('/')).mkdir(parents=True)
        fragment = paths.root / 'run/user/501/systemd/generator/trachuan-caddy.service'
        fragment.parent.mkdir(parents=True, exist_ok=True)
        fragment.write_bytes(manager['generated'])
        def user(*args, **kwargs):
            if args[0] == 'busctl':
                interface, key = args[-2:]
                if key == 'Version':
                    value = ('s', 'synthetic-252')
                elif interface == caddy.MANAGER_INTERFACE and key == 'Environment':
                    value = ('as', [])
                elif key == 'ActiveState':
                    value = ('s', manager['state'])
                elif key == 'MainPID':
                    value = ('u', 0)
                elif key in ('ExecMainCode', 'ExecMainStatus'):
                    value = ('i', 0)
                elif key == 'Result':
                    value = ('s', manager['result'])
                else:
                    unit_path = args[-3]
                    volume = next((name for name in manager['volume_properties']
                                   if name.replace('-', '_2d') + '_2dvolume_2eservice' in unit_path), None)
                    props = manager['volume_properties'][volume] if volume else manager['properties']
                    if key.endswith('Ex') and key[:-2] in caddy.EXEC_PROPERTIES:
                        name = key[:-2]
                        rows = props[(interface, name)][1]
                        flags = manager['exec_flags'].get(name)
                        value = ('a(sasasttttuii)', [[path, argv, flags if flags is not None else
                                (['ignore-failure'] if ignored else []), *([0] * 7)] for path, argv, ignored in rows])
                    else:
                        value = props[(interface, key)]
                        if key in caddy.EXEC_PROPERTIES:
                            value = (value[0], [record + [0] * 7 for record in value[1]])
                return json.dumps({'type': value[0], 'data': value[1]}).encode()
            if args[:4] == ('systemctl', '--user', 'show', '--property=ExecCondition'):
                return manager['condition']
            if args[0] == 'env':
                return (b'---trachuan-caddy.service---\n' + manager['generated'] + b'\n' +
                        b''.join(('---' + name + '-volume.service---\n').encode() + contents + b'\n'
                                 for name, contents in manager['volume_generated'].items()))
            if args[:2] == ('podman', 'unshare'):
                return manager['rootless_mounts'] if manager['rootless_mounts'] is not None else \
                    (paths.root / 'proc/self/mountinfo').read_bytes()
            if args[:3] == ('podman', 'info', '--format'):
                return json.dumps({'store': {'graphRoot': profile['graph_root']}}).encode()
            if args[:3] == ('podman', 'volume', 'inspect'):
                row = dict(profile['volume_profiles'][args[3]]['inspect'])
                row['Options'] = manager['volume_options']
                return json.dumps([row]).encode()
            if args[:3] == ('podman', 'image', 'inspect'):
                return json.dumps([{'RepoDigests': [manager['image']]}]).encode()
            if args[:3] == ('podman', 'container', 'exists'):
                if manager['container'] is None:
                    raise CommandError('absent', returncode=1)
                return b''
            if args[:3] == ('podman', 'container', 'inspect'):
                return json.dumps([manager['container']]).encode()
            raise AssertionError(args)
        hold = paths.hold
        hold.parent.mkdir(parents=True, exist_ok=True)
        hold.write_bytes(b'held\n')
        marker = hold.parent / 'deploy-hold-marker'
        marker.write_bytes(b'held\n')
        boot = paths.root / 'proc/sys/kernel/random/boot_id'
        boot.parent.mkdir(parents=True)
        boot.write_text('00000000-0000-0000-0000-000000000001\n')
        mounts = paths.root / 'proc/self/mountinfo'
        mounts.parent.mkdir(parents=True)
        mounts.write_text('1 0 8:1 / / rw - ext4 /dev/synthetic rw\n')
        host = Host(paths)
        def observe(name):
            assert name == 'deploy'
            identity = lambda path: (path.stat().st_dev, path.stat().st_ino)
            return dict(marker=b'held\n', canonical=b'held\n', marker_id=identity(marker), canonical_id=identity(hold))
        host.holds = mock.Mock(return_value=SimpleNamespace(observe=observe, check=lambda: 75))
        host.user = user
        host.probe = mock.Mock()
        return host, candidate, profile, manager, generator

    def test_the_signed_inputs_refuse_an_images_env_that_differs_from_the_manifest(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate = self.fixture(directory)[:2]
            pinned = host.paths.host / 'images.env'
            with mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(caddy.signed_inputs(host, candidate)[0], candidate.manifest['upstream']['caddy'])
                original = pinned.read_bytes()
                for label, data in (('other digest', original.replace(b'b' * 64, b'd' * 64, 1)),
                                    ('extra image', original + b'CLOUDFLARED_IMAGE=example.test/tunnel@sha256:' + b'e' * 64 + b'\n')):
                    with self.subTest(label):
                        pinned.write_bytes(data)
                        with self.assertRaisesRegex(ValueError, 'held caddy manifest mismatch'):
                            caddy.signed_inputs(host, candidate)

    def test_synthetic_profile_verifies_and_refuses_tampering(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                manager['state'], manager['result'] = 'failed', 'exit-code'
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge_failed')
                manager['state'], manager['result'] = 'inactive', 'success'
                profile['mounts'] = [
                    {'Type': 'volume', 'Name': name, 'Source': profile['volume_profiles'][name]['inspect']['Mountpoint'],
                     'Destination': '/' + suffix, 'RW': True}
                    for name, suffix in (('trachuan-caddy-data', 'data'), ('trachuan-caddy-config', 'config'))
                ] + [
                    {'Type': 'bind', 'Source': source, 'Destination': target, 'RW': writable}
                    for source, target, writable in (
                        ('/srv/trachuan/host/Caddyfile', '/etc/caddy/Caddyfile', False),
                        ('/run/user/501/trachuan-caddy-proof', '/etc/caddy/proof', False),
                        ('/run/user/501/trachuan-caddy-proof-logs', '/var/log/caddy-proof', True))
                ]
                manager['container'] = {'ImageName': candidate.manifest['upstream']['caddy'],
                                        'State': {'Running': False}, 'Mounts': profile['mounts']}
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                manager['container']['State']['Running'] = True
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['container']['State']['Running'] = False
                manager['container']['Mounts'] = [{'Destination': '/wrong'}]
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['container'] = None
                manager['image'] = 'wrong'
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['image'] = candidate.manifest['upstream']['caddy']
                manager['generated'] += b'tampered\n'
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['generated'] = profile['generated'].replace(
                    b'@SOURCE@', str(host.paths.quadlet / 'trachuan-caddy.container').encode()).replace(
                    b'@IMAGE@', candidate.manifest['upstream']['caddy'].encode())
                manager['properties'][(caddy.SERVICE, 'Restart')] = ('s', 'always')
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['properties'][(caddy.SERVICE, 'Restart')] = profile['properties'][(caddy.SERVICE, 'Restart')]
                manager['properties'][(caddy.UNIT_INTERFACE, 'DropInPaths')] = ('as', ['/unapproved.conf'])
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['properties'][(caddy.UNIT_INTERFACE, 'DropInPaths')] = ('as', [])
                manager['state'] = 'activating'
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_loaded_startup_gate_must_be_the_caddy_action(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            good = manager['condition']
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                for loaded in (good.replace(b' caddy ;', b' check ;'), b'', good + good,
                               good.replace(b'ignore_errors=no', b'ignore_errors=yes')):
                    with self.subTest(loaded=loaded):
                        manager['condition'] = loaded
                        with self.assertRaisesRegex(ValueError, 'gate condition'):
                            deploy_host_admin.verify_held_caddy(host, candidate)
                manager['condition'] = good
                record = manager['properties'][(caddy.SERVICE, 'ExecCondition')]
                manager['properties'][(caddy.SERVICE, 'ExecCondition')] = ('a(sasbttttuii)', [])
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['properties'][(caddy.SERVICE, 'ExecCondition')] = record
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')

    def test_held_result_matrix(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            base = manager['condition']
            cases = (('inactive', 'success', b'status=0/0', 'held_bridge'), ('inactive', 'success', b'status=255', 'held_bridge'),
                     ('inactive', 'exec-condition', b'status=75', 'held_bridge'),
                     ('inactive', 'exec-condition', b'status=255', None), ('inactive', 'exec-condition', b'status=0/0', None),
                     ('inactive', 'exec-condition', b'status=750', None), ('inactive', 'exit-code', b'status=0/0', None),
                     ('failed', 'exec-condition', b'status=255', None), ('failed', 'exit-code', b'status=0/0', 'held_bridge_failed'),
                     ('activating', 'success', b'status=0/0', None))
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                for state, result, status, kind in cases:
                    with self.subTest(state=state, result=result, status=status):
                        manager['state'], manager['result'] = state, result
                        manager['condition'] = base.replace(b'status=0/0', status)
                        if kind is None:
                            with self.assertRaises(ValueError):
                                deploy_host_admin.verify_held_caddy(host, candidate)
                        else:
                            evidence = deploy_host_admin.verify_held_caddy(host, candidate)
                            self.assertEqual(evidence['kind'], kind)
                            if kind == 'held_bridge_failed':
                                self.assertEqual((evidence['diagnostic']['guard_code'], evidence['diagnostic']['guard_status']),
                                                 (0, 0))

    def test_generator_keeps_the_executable_as_systemd_does(self):
        for command in ('python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy', 'podman run x'):
            with self.subTest(command=command), self.assertRaises(ValueError):
                caddy.generator_argv(command, 501)

    def test_generator_reads_the_absolute_gate_command(self):
        self.assertEqual(caddy.generator_argv('/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy', 501),
                         ['/usr/bin/python3', ['/usr/bin/python3', '-I', '/usr/local/libexec/trachuan/ingress-hold.py',
                                               'caddy'], False])
        for command in ('python -I x', 'sh -c x', 'python3x -I'):
            with self.subTest(command=command), self.assertRaises(ValueError):
                caddy.generator_argv(command, 501)

    def test_signed_imports_helpers_and_installed_unit_are_bound(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                proof = host.paths.root / 'run/user/501/trachuan-caddy-proof'
                proof.mkdir(parents=True)
                snippet = proof / 'client-address-check.caddy'
                snippet.write_bytes(candidate.files['client-address-check.caddy'])
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                snippet.write_bytes(b'import /tmp/untrusted\n')
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                snippet.unlink()
                helper = host.paths.host / 'wait-healthy.sh'
                helper.write_bytes(b'wrong')
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                helper.write_bytes(candidate.files['wait-healthy.sh'])
                (host.paths.quadlet / 'trachuan-caddy.container').write_bytes(b'wrong')
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_hold_replacement_during_probe_invalidates_evidence(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            def replace_hold():
                replacement = host.paths.hold.with_name('replacement')
                replacement.write_bytes(b'held\n')
                os.replace(replacement, host.paths.hold)
            host.probe.side_effect = replace_hold
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                with self.assertRaisesRegex(ValueError, 'observation changed'):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_generator_parser_accepts_only_profiled_escapes_and_specifiers(self):
        self.assertEqual(caddy.generator_argv(r'/usr/bin/podman -v %t/example "a\x20b"', 501),
                         ['/usr/bin/podman', ['/usr/bin/podman', '-v', '/run/user/501/example', 'a b'], False])
        for command in (r'/usr/bin/podman %N', r'/usr/bin/podman "a\x2db"', "/usr/bin/podman 'abc'"):
            with self.subTest(command=command), self.assertRaises(ValueError):
                caddy.generator_argv(command, 501)

    def test_all_extended_exec_phases_bind_flags_and_command(self):
        commands = {name: [['/bin/true', ['/bin/true'], name == 'ExecStopPost']]
                    for name in caddy.EXEC_PROPERTIES}
        flags = {}
        def user(*args, **kwargs):
            name = args[-1][:-2]
            expected = ['ignore-failure'] if name == 'ExecStopPost' else []
            record = ['/bin/true', ['/bin/true'], flags.get(name, expected), *([0] * 7)]
            return json.dumps({'type': 'a(sasasttttuii)', 'data': [record]}).encode()
        host = SimpleNamespace(user=user)
        caddy_volumes.extended_commands(host, caddy.UNIT, commands)
        for name in caddy.EXEC_PROPERTIES:
            for bad in (['fully-privileged'], ['ignore-failure', 'ignore-failure']):
                flags[name] = bad
                with self.subTest(name=name, flags=bad), self.assertRaises(ValueError):
                    caddy_volumes.extended_commands(host, caddy.UNIT, commands)
            flags.pop(name)
        flags['ExecStopPost'] = []
        with self.assertRaises(ValueError):
            caddy_volumes.extended_commands(host, caddy.UNIT, commands)
        missing = SimpleNamespace(user=mock.Mock(side_effect=CommandError('property missing')))
        with self.assertRaises(CommandError):
            caddy_volumes.extended_commands(missing, caddy.UNIT, commands)
        malformed = SimpleNamespace(user=lambda *a, **kw: b'{"type":"as","data":[]}')
        with self.assertRaises(ValueError):
            caddy_volumes.extended_commands(malformed, caddy.UNIT, commands)

    def test_extended_exec_flags_cannot_change_legacy_execution_semantics(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                manager['exec_flags']['ExecStart'] = ['fully-privileged']
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_signed_and_installed_volume_cannot_change_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            name = 'trachuan-caddy-data.volume'
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                candidate.files['quadlet/' + name] = b'[Volume]\nVolumeName=unrelated\n'
                (host.paths.quadlet / name).write_bytes(candidate.files['quadlet/' + name])
                (host.paths.host / 'quadlet' / name).write_bytes(candidate.files['quadlet/' + name])
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_existing_volume_wrong_options_refuses_without_container(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                manager['volume_options'] = {'device': '/unexpected'}
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_volume_manager_source_and_fragment_drift_refuse(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                volume = 'trachuan-caddy-data'
                manager['volume_properties'][volume][(caddy.UNIT_INTERFACE, 'SourcePath')] = ('s', '/wrong')
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)
                manager['volume_properties'][volume][(caddy.UNIT_INTERFACE, 'SourcePath')] = \
                    profile['volume_profiles'][volume]['properties'][(caddy.UNIT_INTERFACE, 'SourcePath')]
                fragment = host.paths.root / 'run/user/501/systemd/generator/trachuan-caddy-data-volume.service'
                fragment.write_bytes(b'wrong')
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_external_bind_mount_in_volume_storage_refuses(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                self.assertEqual(deploy_host_admin.verify_held_caddy(host, candidate)['kind'], 'held_bridge')
                path = profile['graph_root'] + '/volumes/trachuan-caddy-data/_data'
                (host.paths.root / 'proc/self/mountinfo').write_text(
                    '1 0 8:1 / / rw - ext4 /dev/synthetic rw\n'
                    '2 1 8:1 /external ' + path + ' rw - ext4 /dev/synthetic rw\n')
                with self.assertRaisesRegex(ValueError, 'caddy volume backing mismatch'):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_container_volume_mount_must_bind_inspected_named_volume(self):
        with tempfile.TemporaryDirectory() as directory:
            host, candidate, profile, manager, generator = self.fixture(directory)
            key = (hashlib.sha256(generator.read_bytes()).hexdigest(), 'synthetic-252')
            mounts = [{'Type': 'volume', 'Name': 'trachuan-caddy-data', 'Source': '/wrong',
                       'Destination': '/data', 'RW': True}]
            profile['mounts'] = mounts
            manager['container'] = {'ImageName': candidate.manifest['upstream']['caddy'],
                                    'State': {'Running': False}, 'Mounts': mounts}
            with mock.patch.dict(caddy.PROFILES, {key: profile}), \
                    mock.patch.object(caddy, 'account', return_value=SimpleNamespace(uid=501)):
                with self.assertRaises(ValueError):
                    deploy_host_admin.verify_held_caddy(host, candidate)

    def test_unmeasured_manager_profile_refuses_without_side_effects(self):
        with tempfile.TemporaryDirectory() as directory:
            host = Host(Paths(Path(directory)))
            host.user = mock.Mock()
            candidate = SimpleNamespace(hash='a' * 64, manifest={}, files={})
            with self.assertRaisesRegex(ValueError, 'profile'):
                deploy_host_admin.verify_held_caddy(host, candidate)
            host.user.assert_not_called()
