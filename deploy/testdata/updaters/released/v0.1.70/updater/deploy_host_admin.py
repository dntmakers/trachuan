import base64
import os
import secrets
import shlex
import stat

from .deploy_host_caddy import EDGE_UNITS, SERVICE, UNIT_INTERFACE, signed_inputs, unit_property
from .deploy_image_pins import require_pins
from .deploy_host_holds import hold_canonical_absent
from .deploy_ingress_gate_units import condition_skipped, template_condition
from .deploy_ingress_closing import EdgeStopUnproven, unit_stopped
from .deploy_io import CommandError, decode, interrupted, trusted_input
from .deploy_user import account


PORTAL_INPUTS = ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf')
VENDOR_DROPINS = '/usr/lib/systemd/user/'
SEARCH_DEPTH = 32
SEARCH_ENTRIES = 1000
SCRAM_ONLY = ('--env', 'PGREQUIREAUTH=scram-sha-256')


def hold_for_interrupted_install(host):
    try:
        covered = host.holds().set_hold('deploy')
    except BaseException:
        hold_canonical_absent(host.paths)
        raise
    if 'marker' not in covered and host.connector_rendered():
        raise ValueError('cannot prove connector remains held without hold markers')


def _proof(host, name, path, refused):
    load = unit_property(host, path, UNIT_INTERFACE, 'LoadState', 's')
    if load == 'loaded':
        if refused is not None:
            raise refused
        active = unit_property(host, path, UNIT_INTERFACE, 'ActiveState', 's')
        pid = unit_property(host, path, SERVICE, 'MainPID', 'u')
        control = unit_property(host, path, SERVICE, 'ControlPID', 'u')
        if not unit_stopped(active, pid, control):
            raise EdgeStopUnproven('edge did not stop')
    elif load != 'not-found':
        raise EdgeStopUnproven('edge unit state unknown')
    try:
        host.user('podman', 'container', 'exists', 'trachuan-' + name, timeout=10)
    except CommandError as error:
        if error.returncode == 1:
            return
        raise
    running = host.user('podman', 'container', 'inspect', '--format', '{{.State.Running}}',
                        'trachuan-' + name, timeout=10)
    if running.strip() != b'false':
        raise EdgeStopUnproven('edge container still running')


def stop_edge_for_interrupted_install(host, name):
    unit, path = 'trachuan-' + name + '.service', EDGE_UNITS[name]
    try:
        host.user('systemctl', '--user', 'stop', unit, timeout=10, cancel=True)
        refused = None
    except CommandError as error:
        refused = error
    try:
        _proof(host, name, path, refused)
    except Exception as error:
        if error is refused or isinstance(error, EdgeStopUnproven) or interrupted(error):
            raise
        raise EdgeStopUnproven(str(error) or type(error).__name__) from error


def stop_edges_for_interrupted_install(host):
    failure = None
    for name in ('caddy', 'cloudflared'):
        try:
            stop_edge_for_interrupted_install(host, name)
        except Exception as error:
            failure = failure or error
    if failure is not None:
        raise failure


def provision_admin_portal(host, allowed):
    script, sql, hba = (trusted_input(host.paths, name) for name in PORTAL_INPUTS)
    stage = '/var/run/postgresql/.admin-portal-hba.' + secrets.token_hex(16)
    prefix = ('podman', 'exec', '-i', *SCRAM_ONLY, 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh')
    create = 'set -eu; umask 077; set -C; exec 3> "$1"; trap \'rm -f -- "$1"\' EXIT; cat >&3; exec 3>&-; trap - EXIT'
    try:
        host.user(*prefix, 'bash', '-c', create, 'stage', stage, input=hba, timeout=60, stdout_limit=4096)
        data = base64.b64encode(host.secret_value('auth_admin_portal_db_password')) + b'\n' + sql
        try:
            output = host.user(*prefix, 'bash', '-c', script.decode('utf-8'), 'provision-admin-portal',
                               'allow' if allowed else 'check', stage, input=data, timeout=300, stdout_limit=4096)
        except CommandError as error:
            if error.returncode == 75:
                raise CommandError('operator hold required', returncode=75, code='OperatorHoldRequired') from error
            raise
        if output != b'provision-admin-portal: ok\n':
            raise ValueError('portal provisioning not confirmed')
    finally:
        host.user('podman', 'exec', 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh',
                  'rm', '-f', '--', stage, timeout=10, stdout_limit=4096, cancel=True)


def verify_held_caddy(host, candidate):
    from .deploy_host_caddy import verify_held_caddy as verify
    return verify(host, candidate)


def installed_release(host, candidate):
    mismatch = 'bootstrap images or PostgreSQL unit do not match manifest'
    require_pins(host.paths.host / 'images.env', candidate.manifest, mismatch)
    if host.postgres_changed(candidate):
        raise ValueError(mismatch)
    for name in ('server.env', 'web.env'):
        if (host.paths.host / name).read_bytes() != candidate.files[name]:
            raise ValueError('bootstrap env does not match bundle')


def _container(host, name):
    try:
        host.user('podman', 'container', 'exists', 'trachuan-' + name, timeout=30)
    except CommandError as error:
        if error.returncode == 1:
            return None
        raise
    image = host.user('podman', 'container', 'inspect', '--format', '{{.ImageName}}', 'trachuan-' + name)
    running = host.user('podman', 'container', 'inspect', '--format', '{{.State.Running}}', 'trachuan-' + name)
    return image.decode().strip(), running.strip() == b'true'


def _image_present(host, reference, label):
    images = decode(host.user('podman', 'image', 'inspect', reference, timeout=30, stdout_limit=1024 * 1024),
                    label + ' image inspection')
    if (not isinstance(images, list) or len(images) != 1 or not isinstance(images[0], dict)
            or not isinstance(images[0].get('RepoDigests'), list) or reference not in images[0]['RepoDigests']):
        raise ValueError(label + ' image digest mismatch')


def _unit_loaded(host, name, source):
    unit = EDGE_UNITS[name]
    return (unit_property(host, unit, UNIT_INTERFACE, 'LoadState', 's') == 'loaded'
            and unit_property(host, unit, UNIT_INTERFACE, 'SourcePath', 's') == str(source)
            and unit_property(host, unit, UNIT_INTERFACE, 'NeedDaemonReload', 'b') is False)


def _unit_stopped(host, name):
    unit = EDGE_UNITS[name]
    active = unit_property(host, unit, UNIT_INTERFACE, 'ActiveState', 's')
    pid = unit_property(host, unit, SERVICE, 'MainPID', 'u')
    control = unit_property(host, unit, SERVICE, 'ControlPID', 'u')
    return unit_stopped(active, pid, control), active


def quadlet_dropins(host, uid):
    root = host.paths.root
    searched = (root / 'run/user' / str(uid) / 'containers/systemd', host.paths.quadlet,
                root / 'etc/containers/systemd/users' / str(uid), root / 'etc/containers/systemd/users',
                root / 'usr/share/containers/systemd/users' / str(uid), root / 'usr/share/containers/systemd/users')
    forms = {'trachuan-caddy.container.d', 'trachuan-.container.d', 'container.d'}
    seen, listed = set(), [0]

    def search(directory, ancestors):
        try:
            info = os.stat(directory)
        except FileNotFoundError:
            return
        except OSError as error:
            raise ValueError('caddy drop-in search failed') from error
        if not stat.S_ISDIR(info.st_mode):
            return
        identity = (info.st_dev, info.st_ino)
        if identity in ancestors:
            raise ValueError('caddy drop-in search loop')
        if len(ancestors) >= SEARCH_DEPTH:
            raise ValueError('caddy drop-in search too deep')
        if identity in seen:
            return
        seen.add(identity)
        try:
            names = sorted(os.listdir(directory))
        except OSError as error:
            raise ValueError('caddy drop-in search failed') from error
        listed[0] += len(names)
        if listed[0] > SEARCH_ENTRIES:
            raise ValueError('caddy drop-in search too large')
        if forms.intersection(names):
            raise ValueError('caddy drop-in present')
        for name in names:
            search(directory / name, ancestors | {identity})
    for directory in searched:
        search(directory, frozenset())


def verify_stopped_caddy(host, candidate):
    reference = signed_inputs(host, candidate)[0]
    name = 'trachuan-caddy'
    quadlet_dropins(host, account().uid)
    if os.path.lexists(host.paths.user_units / (name + '.service.d')):
        raise ValueError('caddy drop-in present')
    dropins = unit_property(host, EDGE_UNITS['caddy'], UNIT_INTERFACE, 'DropInPaths', 'as')
    if (not _unit_loaded(host, 'caddy', host.paths.quadlet / (name + '.container'))
            or any(not path.startswith(VENDOR_DROPINS) for path in dropins) or not _unit_stopped(host, 'caddy')[0]):
        raise ValueError('held caddy loaded unit mismatch')
    _image_present(host, reference, 'caddy')
    container = _container(host, 'caddy')
    if container is not None and container[1]:
        raise ValueError('held caddy running')


def confirm(host, candidate, caddy_held=False):
    installed_release(host, candidate)
    images = dict(candidate.manifest['images'], **candidate.manifest['upstream'])
    for name, reference in images.items():
        if name == 'cloudflared':
            continue
        if caddy_held and name == 'caddy':
            verify_stopped_caddy(host, candidate)
            continue
        container = _container(host, name)
        if container is None:
            raise ValueError('bootstrap container not running')
        if container[0] != reference:
            raise ValueError('bootstrap running image mismatch')
        if not container[1]:
            raise ValueError('bootstrap container not running')
    if connector_identity(host, candidate) is not None:
        held = host.holds().check()
        if held not in (0, 75):
            raise ValueError('connector hold state invalid')
        host.verify_connector(candidate, caddy_held or held == 75)
    host.probe()
    if not caddy_held:
        host.probe(edge=True)


def verify_held_connector(host, path, reference):
    output = host.user('env', 'QUADLET_UNIT_DIRS=' + str(path.parent),
                       '/usr/lib/systemd/system-generators/podman-system-generator', '--user', '--dryrun',
                       timeout=30, stdout_limit=1024 * 1024)
    if b'---trachuan-cloudflared.service---\n' not in output:
        raise ValueError('connector generator did not produce unit')
    unit = EDGE_UNITS['cloudflared']
    if not _unit_loaded(host, 'cloudflared', path):
        raise ValueError('held connector unit state mismatch')
    stopped, active = _unit_stopped(host, 'cloudflared')
    if not stopped:
        raise ValueError('held connector unit state mismatch')
    result = unit_property(host, unit, SERVICE, 'Result', 's')
    if active != 'failed' and result == 'exec-condition':
        condition = host.user('systemctl', '--user', 'show', '--property=ExecCondition', '--value',
                              'trachuan-cloudflared.service', timeout=30, stdout_limit=16384).decode()
        if not condition_skipped(condition, 'trachuan-cloudflared'):
            raise ValueError('connector hold condition not confirmed')
    elif active != 'failed' and result != 'success':
        raise ValueError('connector unit failed')
    _image_present(host, reference, 'connector')
    try:
        host.user('podman', 'container', 'exists', 'trachuan-cloudflared', timeout=30)
    except CommandError as error:
        if error.returncode == 1:
            return
        raise
    running = host.user('podman', 'container', 'inspect', '--format', '{{.State.Running}}',
                        'trachuan-cloudflared', timeout=30)
    if running.strip() != b'false':
        raise ValueError('held connector container is running')


def validate_connector_unit(data, reference):
    section = None
    values = {}
    for line in data.decode('utf-8').splitlines():
        line = line.strip()
        if not line or line.startswith(('#', ';')):
            continue
        if line.startswith('[') and line.endswith(']'):
            section = line[1:-1]
            continue
        if '=' not in line or section is None or '\\' in line:
            raise ValueError('invalid connector unit')
        key, value = line.split('=', 1)
        values.setdefault((section, key), []).append(value)
    forbidden = (('Container', 'PodmanArgs'), ('Container', 'Mount'), ('Container', 'VolumesFrom'),
                 ('Container', 'Environment'), ('Container', 'EnvironmentFile'), ('Service', 'ExecStart'),
                 ('Service', 'ExecStartPre'), ('Service', 'ExecStartPost'))
    if any(key in values for key in forbidden):
        raise ValueError('unsupported connector unit directive')
    def one(section, key):
        entries = values.get((section, key), [])
        if len(entries) != 1:
            raise ValueError('ambiguous connector unit directive')
        return entries[0]
    if one('Container', 'Image') != reference or one('Container', 'User') != '65532:65532':
        raise ValueError('invalid connector image or user')
    volume = one('Container', 'Volume').split(':')
    if (len(volume) != 3 or volume[:2] != ['/run/trachuan-admin', '/run/trachuan-admin']
            or set(volume[2].split(',')) != {'ro', 'z'} or len(volume[2].split(',')) != 2):
        raise ValueError('invalid connector socket mount')
    secret = one('Container', 'Secret').split(',')
    options = secret[1:]
    if (secret[0] != 'cloudflared_tunnel_token' or len(options) != len(set(options))
            or set(options) not in ({'uid=65532', 'gid=65532', 'mode=0400'},
                                    {'type=mount', 'uid=65532', 'gid=65532', 'mode=0400'})):
        raise ValueError('invalid connector secret mount')
    args = shlex.split(one('Container', 'Exec'))
    if (args.count('--token-file') != 1 or args.count('/run/secrets/cloudflared_tunnel_token') != 1
            or args.index('--token-file') + 1 >= len(args)
            or args[args.index('--token-file') + 1] != '/run/secrets/cloudflared_tunnel_token'
            or any(arg == '--token' or arg.startswith(('--token=', '--token-file=')) for arg in args)):
        raise ValueError('invalid connector token argument')
    try:
        template_condition(data, 'trachuan-cloudflared')
    except ValueError:
        raise ValueError('invalid connector hold condition') from None


def connector_identity(host, candidate):
    name = 'trachuan-cloudflared.container'
    template = candidate.files.get('quadlet/' + name)
    reference = candidate.manifest['upstream'].get('cloudflared')
    if template is None:
        if reference is not None or host.connector_rendered():
            raise ValueError('connector does not match signed bundle')
        host.connector_absent()
        return
    if reference is None:
        raise ValueError('connector image missing from manifest')
    wanted = template.replace(b'@CLOUDFLARED_IMAGE@', reference.encode()).rstrip(b'\n') + b'\n'
    validate_connector_unit(wanted, reference)
    path = host.paths.quadlet / name
    if path.is_symlink() or path.read_bytes() != wanted:
        raise ValueError('connector unit does not match signed bundle')
    return path, reference


def verify_connector(host, candidate, held):
    identity = connector_identity(host, candidate)
    if identity is None:
        return
    path, reference = identity
    if held:
        return verify_held_connector(host, path, reference)
    image = host.user('podman', 'container', 'inspect', '--format', '{{.ImageName}}', 'trachuan-cloudflared')
    running = host.user('podman', 'container', 'inspect', '--format', '{{.State.Running}}', 'trachuan-cloudflared')
    if image.decode().strip() != reference or running.strip() != b'true':
        raise ValueError('connector running image mismatch')
