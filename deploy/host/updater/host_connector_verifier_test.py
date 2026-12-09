import json
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock

from updater.deploy_host import Host
from updater.deploy_host_admin import validate_connector_unit
from updater.deploy_store import Paths
from updater.deploy_io import CommandError


CONNECTOR_UNIT = '/org/freedesktop/systemd1/unit/trachuan_2dcloudflared_2eservice'
INTERFACES = {'LoadState': 'org.freedesktop.systemd1.Unit', 'SourcePath': 'org.freedesktop.systemd1.Unit',
              'ActiveState': 'org.freedesktop.systemd1.Unit', 'MainPID': 'org.freedesktop.systemd1.Service',
              'Result': 'org.freedesktop.systemd1.Service', 'ControlPID': 'org.freedesktop.systemd1.Service',
              'NeedDaemonReload': 'org.freedesktop.systemd1.Unit'}


TEMPLATE = (b'[Container]\nImage=@CLOUDFLARED_IMAGE@\nUser=65532:65532\n'
            b'Volume=/run/trachuan-admin:/run/trachuan-admin:ro,z\n'
            b'Secret=cloudflared_tunnel_token,type=mount,uid=65532,gid=65532,mode=0400\n'
            b'Exec=tunnel run --token-file /run/secrets/cloudflared_tunnel_token\n'
            b'[Service]\nExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check\n')


class ConnectorVerifierTest(unittest.TestCase):
    def test_rejects_unsafe_connector_directives(self):
        reference = 'image@sha256:' + 'a' * 64
        unit = ('[Container]\nImage=' + reference + '\nUser=65532:65532\n'
                'Volume=/run/trachuan-admin:/run/trachuan-admin:ro,z\n'
                'Secret=cloudflared_tunnel_token,uid=65532,gid=65532,mode=0400\n'
                'Exec=tunnel run --token-file /run/secrets/cloudflared_tunnel_token\n'
                '[Service]\nExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check\n')
        validate_connector_unit(unit.encode(), reference)
        for bad in (unit.replace(':ro,z', ':rw,z'), unit.replace('mode=0400', 'mode=0444'),
                    unit.replace('User=65532:65532', 'User=0:0'),
                    unit.replace('[Service]', 'Secret=other\n[Service]'),
                    unit.replace('[Service]', 'PodmanArgs=--privileged\n[Service]'),
                    unit + 'ExecCondition=/bin/true\n'):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                validate_connector_unit(bad.encode(), reference)

    def test_held_connector_requires_generator_unit_state_and_digest(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.quadlet.mkdir(parents=True)
            path = paths.quadlet / 'trachuan-cloudflared.container'
            template = (b'[Container]\nImage=@CLOUDFLARED_IMAGE@\nUser=65532:65532\n'
                        b'Volume=/run/trachuan-admin:/run/trachuan-admin:ro,z\n'
                        b'Secret=cloudflared_tunnel_token,type=mount,uid=65532,gid=65532,mode=0400\n'
                        b'Exec=tunnel run --token-file /run/secrets/cloudflared_tunnel_token\n'
                        b'[Service]\nExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check\n')
            reference = 'docker.io/cloudflare/cloudflared@sha256:' + 'a' * 64
            path.write_bytes(template.replace(b'@CLOUDFLARED_IMAGE@', reference.encode()))
            candidate = SimpleNamespace(files={'quadlet/trachuan-cloudflared.container': template},
                                        manifest={'upstream': {'cloudflared': reference}})
            properties = {'LoadState': 'loaded', 'SourcePath': str(path), 'ActiveState': 'inactive',
                          'MainPID': 0, 'ControlPID': 0, 'Result': 'success', 'NeedDaemonReload': False}
            observed = {'generator': b'---trachuan-cloudflared.service---\n', 'digests': [reference], 'running': None}
            def user(*args, **kwargs):
                if args[0] == 'env':
                    return observed['generator']
                if args[0] == 'busctl':
                    name = args[7]
                    self.assertEqual(args, ('busctl', '--user', '--json=short', 'get-property', 'org.freedesktop.systemd1',
                                            CONNECTOR_UNIT, INTERFACES[name], name))
                    return json.dumps({'type': 'u' if name in ('MainPID', 'ControlPID') else 'b' if name == 'NeedDaemonReload' else 's', 'data': properties[name]}).encode()
                if args[0] == 'systemctl':
                    self.assertEqual(args[:5], ('systemctl', '--user', 'show', '--property=ExecCondition', '--value'))
                    return properties['ExecCondition'].encode()
                if args[1:3] == ('image', 'inspect'):
                    return json.dumps([{'RepoDigests': observed['digests']}]).encode()
                if args[1:3] == ('container', 'exists') and observed['running'] is not None:
                    return b''
                if args[1:3] == ('container', 'inspect'):
                    return observed['running']
                raise CommandError('absent', returncode=1)
            host = Host(paths)
            host.user = user
            host.verify_connector(candidate, True)
            observed['running'] = b'false'
            host.verify_connector(candidate, True)
            observed['running'] = b'true'
            with self.assertRaises(ValueError):
                host.verify_connector(candidate, True)
            observed['running'] = None
            observed['digests'] = []
            with self.assertRaises(ValueError):
                host.verify_connector(candidate, True)
            observed['digests'] = [reference]
            observed['generator'] = b''
            with self.assertRaises(ValueError):
                host.verify_connector(candidate, True)
            observed['generator'] = b'---trachuan-cloudflared.service---\n'
            properties['Result'] = 'exec-condition'
            properties['ExecCondition'] = ('{ path=/usr/bin/python3 ; argv[]=/usr/bin/python3 -I '
                                           '/usr/local/libexec/trachuan/ingress-hold.py check ; ignore_errors=no ; '
                                           'start_time=[n/a] ; stop_time=[n/a] ; pid=4242 ; code=exited ; status=75 }')
            host.verify_connector(candidate, True)
            properties['ExecCondition'] = properties['ExecCondition'].replace('status=75', 'status=255')
            with self.assertRaises(ValueError):
                host.verify_connector(candidate, True)
            properties['Result'] = 'success'
            for name, value in (('SourcePath', '/wrong'), ('LoadState', 'not-found'), ('ActiveState', 'active'), ('MainPID', 31),
                                ('NeedDaemonReload', True)):
                original, properties[name] = properties[name], value
                with self.subTest(property=name), self.assertRaises(ValueError):
                    host.verify_connector(candidate, True)
                properties[name] = original
            host.verify_connector(candidate, True)

    def test_a_held_connector_record_of_its_signed_line_confirms_the_hold(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.quadlet.mkdir(parents=True)
            path = paths.quadlet / 'trachuan-cloudflared.container'
            reference = 'docker.io/cloudflare/cloudflared@sha256:' + 'a' * 64
            line = TEMPLATE.decode().split('ExecCondition=', 1)[1].strip()
            path.write_bytes(TEMPLATE.replace(b'@CLOUDFLARED_IMAGE@', reference.encode()))
            candidate = SimpleNamespace(files={'quadlet/trachuan-cloudflared.container': TEMPLATE},
                                        manifest={'upstream': {'cloudflared': reference}})
            properties = {'LoadState': 'loaded', 'SourcePath': str(path), 'ActiveState': 'inactive', 'MainPID': 0,
                          'Result': 'exec-condition', 'ControlPID': 0, 'NeedDaemonReload': False}
            record = ('{ path=%s ; argv[]=%s ; ignore_errors=no ; start_time=[Mon 2026-12-07 10:00:00 UTC] ; '
                      'stop_time=[Mon 2026-12-07 10:00:00 UTC] ; pid=4242 ; code=exited ; status=75 }\n')

            def user(*args, **kwargs):
                if args[0] == 'env':
                    return b'---trachuan-cloudflared.service---\n'
                if args[0] == 'busctl':
                    name = args[7]
                    return json.dumps({'type': 'u' if name in ('MainPID', 'ControlPID') else 'b' if name == 'NeedDaemonReload' else 's', 'data': properties[name]}).encode()
                if args[0] == 'systemctl':
                    return (record % (line.split()[0], line)).encode()
                if args[1:3] == ('image', 'inspect'):
                    return json.dumps([{'RepoDigests': [reference]}]).encode()
                raise CommandError('absent', returncode=1)
            host = Host(paths)
            host.user = user
            host.verify_connector(candidate, True)
            line = 'python3 ' + line.split(' ', 1)[1]
            with self.assertRaisesRegex(ValueError, 'connector hold condition not confirmed'):
                host.verify_connector(candidate, True)

    def test_running_connector_requires_signed_unit_and_image(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(Path(root))
            paths.quadlet.mkdir(parents=True)
            template = (b'[Container]\nImage=@CLOUDFLARED_IMAGE@\nUser=65532:65532\n'
                        b'Volume=/run/trachuan-admin:/run/trachuan-admin:ro,z\n'
                        b'Secret=cloudflared_tunnel_token,type=mount,uid=65532,gid=65532,mode=0400\n'
                        b'Exec=tunnel run --token-file /run/secrets/cloudflared_tunnel_token\n'
                        b'[Service]\nExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check\n')
            reference = 'docker.io/cloudflare/cloudflared@sha256:' + 'a' * 64
            candidate = SimpleNamespace(files={'quadlet/trachuan-cloudflared.container': template},
                                        manifest={'upstream': {'cloudflared': reference}})
            unit = paths.quadlet / 'trachuan-cloudflared.container'
            unit.write_bytes(template.replace(b'@CLOUDFLARED_IMAGE@', reference.encode()))
            host = Host(paths)
            host.user = Mock(side_effect=[reference.encode(), b'true'])
            host.verify_connector(candidate, False)
            unit.write_bytes(b'wrong')
            with self.assertRaises(ValueError):
                host.verify_connector(candidate, False)
