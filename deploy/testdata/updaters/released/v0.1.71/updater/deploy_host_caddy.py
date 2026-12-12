import hashlib
import os
import re
import stat
from pathlib import Path

from .deploy_ingress_gate_units import SKIPPED, loaded_condition
from .deploy_io import canonical, CommandError, decode
from .deploy_user import account


PROFILES = {}
UNIT = '/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice'
EDGE_UNITS = {'caddy': UNIT, 'cloudflared': '/org/freedesktop/systemd1/unit/trachuan_2dcloudflared_2eservice'}
MANAGER = '/org/freedesktop/systemd1'
SERVICE = 'org.freedesktop.systemd1.Service'
UNIT_INTERFACE = 'org.freedesktop.systemd1.Unit'
MANAGER_INTERFACE = 'org.freedesktop.systemd1.Manager'
REQUIRED = {
    (UNIT_INTERFACE, name) for name in ('LoadState', 'FragmentPath', 'SourcePath', 'DropInPaths',
                                        'NeedDaemonReload', 'Requires', 'Wants', 'After', 'Before', 'Conflicts')
} | {
    (SERVICE, name) for name in ('ExecStart', 'ExecStartPre', 'ExecStartPost', 'ExecStop', 'ExecStopPost', 'ExecReload',
                                'ExecCondition', 'Environment', 'EnvironmentFiles', 'User', 'Group', 'Type',
                                'Restart', 'RestartUSec', 'TimeoutStartUSec', 'LimitCORE', 'MemorySwapMax',
                                'CapabilityBoundingSet', 'AmbientCapabilities', 'NoNewPrivileges',
                                'PrivateNetwork', 'ProtectSystem', 'ReadWritePaths', 'BindPaths', 'RootDirectory',
                                'Delegate', 'KillMode', 'ExecSearchPath', 'PassEnvironment', 'UnsetEnvironment',
                                'SupplementaryGroups', 'WorkingDirectory', 'RootImage', 'PrivateUsers', 'ProtectHome',
                                'SystemCallFilter', 'SystemCallArchitectures', 'RestrictAddressFamilies',
                                'BindReadOnlyPaths', 'InaccessiblePaths', 'TemporaryFileSystem', 'DeviceAllow',
                                'IPAddressAllow', 'IPAddressDeny', 'SuccessExitStatus', 'RestartPreventExitStatus',
                                'RestartForceExitStatus')
}
EXEC_PROPERTIES = {'ExecStart', 'ExecStartPre', 'ExecStartPost', 'ExecStop', 'ExecStopPost', 'ExecReload', 'ExecCondition'}
ARRAY_PROPERTIES = {'DropInPaths', 'Requires', 'Wants', 'After', 'Before', 'Conflicts', 'Environment', 'ReadWritePaths',
                    'ExecSearchPath', 'PassEnvironment', 'UnsetEnvironment', 'SupplementaryGroups',
                    'SystemCallArchitectures', 'InaccessiblePaths'}
BOOL_PROPERTIES = {'NeedDaemonReload', 'NoNewPrivileges', 'PrivateNetwork', 'Delegate', 'PrivateUsers'}
UINT_PROPERTIES = {'RestartUSec', 'TimeoutStartUSec', 'LimitCORE', 'MemorySwapMax', 'CapabilityBoundingSet',
                   'AmbientCapabilities'}


def expected_type(name):
    if name in EXEC_PROPERTIES:
        return 'a(sasbttttuii)'
    if name in ARRAY_PROPERTIES:
        return 'as'
    if name in BOOL_PROPERTIES:
        return 'b'
    if name in UINT_PROPERTIES:
        return 't'
    return {'EnvironmentFiles': 'a(sb)', 'BindPaths': 'a(ssbt)', 'BindReadOnlyPaths': 'a(ssbt)',
            'SystemCallFilter': '(bas)', 'RestrictAddressFamilies': '(bas)', 'TemporaryFileSystem': 'a(ss)',
            'DeviceAllow': 'a(ss)', 'IPAddressAllow': 'a(iayu)', 'IPAddressDeny': 'a(iayu)',
            'SuccessExitStatus': '(aiai)', 'RestartPreventExitStatus': '(aiai)',
            'RestartForceExitStatus': '(aiai)'}.get(name, 's')


def read_regular(path, limit=1024 * 1024):
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(descriptor, 'rb') as source:
        if not stat.S_ISREG(os.fstat(source.fileno()).st_mode):
            raise ValueError('invalid held caddy input')
        data = source.read(limit + 1)
    if len(data) > limit:
        raise ValueError('held caddy input too large')
    return data


def property_value(host, path, interface, name):
    raw = host.user('busctl', '--user', '--json=short', 'get-property', 'org.freedesktop.systemd1',
                    path, interface, name, timeout=30, stdout_limit=1024 * 1024)
    value = decode(raw, 'unit property')
    if (not isinstance(value, dict) or set(value) != {'type', 'data'} or not isinstance(value['type'], str)
            or (value['type'] == 's' and type(value['data']) is not str)
            or (value['type'] == 'b' and type(value['data']) is not bool)
            or (value['type'] in ('t', 'u') and (type(value['data']) is not int or value['data'] < 0))
            or (value['type'] == 'as' and (type(value['data']) is not list or
                not all(type(item) is str for item in value['data'])))):
        raise ValueError('invalid unit property')
    return value['type'], value['data']


def unit_property(host, path, interface, name, kind):
    found, data = property_value(host, path, interface, name)
    if found != kind:
        raise ValueError('invalid unit property ' + name)
    return data


def check_imports(host, candidate, uid):
    source = candidate.files['Caddyfile']
    if read_regular(host.paths.host / 'Caddyfile') != source:
        raise ValueError('held caddy config mismatch')
    if b'\\' in source:
        raise ValueError('unsupported caddy syntax')
    imports = []
    for line in source.decode('utf-8').splitlines():
        if line.lstrip().startswith('#'):
            continue
        if re.search(r'\bimport\b', line):
            found = re.fullmatch(r'\s*import\s+(tls_policy|/etc/caddy/proof/\*\.caddy)\s*', line)
            if found is None:
                raise ValueError('unsupported caddy import')
            imports.append(found[1])
    if imports.count('/etc/caddy/proof/*.caddy') != 1:
        raise ValueError('unsupported caddy imports')
    for name in ('client-address-log.sh', 'wait-healthy.sh'):
        if read_regular(host.paths.host / name) != candidate.files[name]:
            raise ValueError('held caddy helper mismatch')
    inputs = {name: hashlib.sha256(candidate.files[name]).hexdigest()
              for name in ('client-address-log.sh', 'wait-healthy.sh')}
    directory = host.paths.root / 'run/user' / str(uid) / 'trachuan-caddy-proof'
    try:
        info = directory.lstat()
    except FileNotFoundError:
        return inputs
    if not stat.S_ISDIR(info.st_mode):
        raise ValueError('invalid caddy proof directory')
    for entry in directory.iterdir():
        if (entry.name != 'client-address-check.caddy'
                or read_regular(entry) != candidate.files['client-address-check.caddy']):
            raise ValueError('unexpected caddy proof import')
        if re.search(rb'\bimport\b', read_regular(entry)):
            raise ValueError('nested caddy proof import')
        inputs[entry.name] = hashlib.sha256(candidate.files[entry.name]).hexdigest()
    return inputs


def normalize_property(name, data):
    if name in {'Requires', 'Wants', 'After', 'Before', 'Conflicts'}:
        if not isinstance(data, list) or len(data) != len(set(data)):
            raise ValueError('invalid held caddy dependencies')
        return sorted(data)
    if name not in EXEC_PROPERTIES:
        return data
    if not isinstance(data, list):
        raise ValueError('invalid held caddy execution property')
    result = []
    for record in data:
        if (not isinstance(record, list) or len(record) != 10 or not isinstance(record[0], str)
                or not isinstance(record[1], list) or not all(isinstance(arg, str) for arg in record[1])
                or type(record[2]) is not bool):
            raise ValueError('invalid held caddy execution record')
        result.append(record[:3])
    return result


def generator_argv(command, uid):
    arguments, token, quoted, started, index = [], '', False, False, 0
    ignore = command.startswith('-')
    if ignore:
        command = command[1:]
    while index < len(command):
        char = command[index]
        if char == '"':
            quoted = not quoted
            started = True
        elif char == '\\':
            if command[index:index + 4] != r'\x20':
                raise ValueError('unsupported caddy generator escape')
            token += ' '
            index += 3
            started = True
        elif char == '%':
            if command[index:index + 2] != '%t':
                raise ValueError('unsupported caddy generator specifier')
            token += '/run/user/' + str(uid)
            index += 1
            started = True
        elif char.isspace() and not quoted:
            if started:
                arguments.append(token)
                token, started = '', False
        elif not char.isprintable() or char in "'":
            raise ValueError('unsupported caddy generator syntax')
        else:
            token += char
            started = True
        index += 1
    if quoted:
        raise ValueError('invalid caddy generator command')
    if started:
        arguments.append(token)
    if not arguments or not arguments[0].startswith('/'):
        raise ValueError('invalid caddy generator command')
    return [arguments[0], arguments, ignore]


def generator_commands(output, uid):
    section, commands = None, {key: [] for key in EXEC_PROPERTIES}
    for line in output.decode('utf-8').splitlines():
        if line.startswith('[') and line.endswith(']'):
            section = line[1:-1]
        elif section == 'Service' and '=' in line:
            name, value = line.split('=', 1)
            if name in commands:
                commands[name].append(generator_argv(value, uid))
    return commands


def hold_observation(host):
    holds = host.holds()
    seen = holds.observe('deploy')
    if seen['canonical'] is None or seen['marker'] not in (None, b'held\n') or holds.check() not in (0, 75):
        raise ValueError('held caddy closure not established')
    return {'canonical': list(seen['canonical_id']),
            'marker': list(seen['marker_id']) if seen['marker_id'] is not None else None}


def boot_id(host):
    data = read_regular(host.paths.root / 'proc/sys/kernel/random/boot_id', 128).decode('ascii').strip()
    if not re.fullmatch(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}', data):
        raise ValueError('invalid boot identity')
    return data


def signed_inputs(host, candidate):
    from .deploy_image_pins import require_pins
    reference = candidate.manifest['upstream']['caddy']
    template = candidate.files['quadlet/trachuan-caddy.container']
    require_pins(host.paths.host / 'images.env', candidate.manifest, 'held caddy manifest mismatch')
    name = 'trachuan-caddy.container'
    if read_regular(host.paths.host / 'quadlet' / name) != template:
        raise ValueError('held caddy source mismatch')
    rendered = template.replace(b'@CADDY_IMAGE@', reference.encode()).rstrip(b'\n') + b'\n'
    if read_regular(host.paths.quadlet / name) != rendered:
        raise ValueError('held caddy rendered unit mismatch')
    for volume in ('trachuan-caddy-data.volume', 'trachuan-caddy-config.volume'):
        if read_regular(host.paths.quadlet / volume) != candidate.files['quadlet/' + volume]:
            raise ValueError('held caddy volume mismatch')
    return reference, rendered, check_imports(host, candidate, account().uid)


def verify_held_caddy(host, candidate):
    from .deploy_host_caddy_volumes import extended_commands, verify_container_mounts, verify_volume_mounts, verify_volumes
    if not PROFILES:
        raise ValueError('held caddy profile unavailable')
    held = hold_observation(host)
    boot = boot_id(host)
    generator = host.paths.root / 'usr/lib/systemd/system-generators/podman-system-generator'
    resolved = generator.resolve(strict=True)
    info = resolved.stat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != host.paths.trusted_owner or info.st_mode & 0o022:
        raise ValueError('untrusted caddy generator')
    generator_hash = hashlib.sha256(read_regular(resolved, 64 * 1024 * 1024)).hexdigest()
    version = property_value(host, MANAGER, MANAGER_INTERFACE, 'Version')
    profile = PROFILES.get((generator_hash, version[1])) if version[0] == 's' else None
    if profile is None:
        raise ValueError('held caddy profile unavailable')
    if property_value(host, MANAGER, MANAGER_INTERFACE, 'Environment') != ('as', profile['manager_environment']):
        raise ValueError('held caddy manager environment mismatch')
    if (not re.fullmatch(r'[0-9a-f]{64}', candidate.hash)
            or not re.fullmatch(r'[0-9a-f]{64}', candidate.manifest['host_bundle']['sha256'])):
        raise ValueError('invalid held caddy target')
    if hashlib.sha256(candidate.files['quadlet/trachuan-caddy.container']).hexdigest() != profile['template_sha256']:
        raise ValueError('unsupported caddy unit')
    reference, rendered, inputs = signed_inputs(host, candidate)
    name = 'trachuan-caddy.container'
    uid = account().uid
    output = host.user('env', 'QUADLET_UNIT_DIRS=' + str(host.paths.quadlet), str(generator),
                       '--user', '--dryrun', timeout=30, stdout_limit=1024 * 1024)
    marker = b'---trachuan-caddy.service---\n'
    if output.count(marker) != 1:
        raise ValueError('held caddy generator failed')
    raw_generated = output.split(marker, 1)[1].split(b'\n---', 1)[0].rstrip(b'\n') + b'\n'
    commands = generator_commands(raw_generated, uid)
    generated = raw_generated.replace(str(host.paths.quadlet / name).encode(), b'@SOURCE@')
    generated = generated.replace(reference.encode(), b'@IMAGE@')
    if generated != profile['generated']:
        raise ValueError('held caddy generator mismatch')
    if set(profile['properties']) != REQUIRED:
        raise ValueError('incomplete held caddy profile')
    observed = {}
    records = {}
    for (interface, prop), expected in profile['properties'].items():
        kind, data = property_value(host, UNIT, interface, prop)
        if prop in EXEC_PROPERTIES:
            records[prop] = data
        if kind != expected_type(prop) or (kind, normalize_property(prop, data)) != expected:
            raise ValueError('held caddy loaded unit mismatch')
        observed[(interface, prop)] = normalize_property(prop, data)
    unit = lambda name: observed[(UNIT_INTERFACE, name)]
    service = lambda name: observed[(SERVICE, name)]
    if (unit('LoadState') != 'loaded' or unit('NeedDaemonReload') is not False
            or unit('SourcePath') != str(host.paths.quadlet / name)
            or unit('FragmentPath') != '/run/user/' + str(uid) + '/systemd/generator/trachuan-caddy.service'):
        raise ValueError('held caddy loaded identity mismatch')
    fragment = host.paths.root / ('run/user/' + str(uid) + '/systemd/generator/trachuan-caddy.service')
    if read_regular(fragment) != raw_generated:
        raise ValueError('held caddy fragment mismatch')
    dropins = profile['dropins']
    if not isinstance(dropins, dict) or unit('DropInPaths') != sorted(dropins):
        raise ValueError('held caddy drop-in mismatch')
    for path, digest in dropins.items():
        if not isinstance(path, str) or not path.startswith('/usr/lib/systemd/user/') or '..' in Path(path).parts:
            raise ValueError('untrusted caddy drop-in')
        target = host.paths.root / path.lstrip('/')
        info = target.lstat()
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != host.paths.trusted_owner or info.st_mode & 0o022
                or hashlib.sha256(read_regular(target)).hexdigest() != digest):
            raise ValueError('untrusted caddy drop-in')
    guard = ['/usr/bin/test', ['test', '!', '-e', '/srv/trachuan/state/deploy-hold'], False]
    conditions = service('ExecStartPre')
    if not any(record[0] == guard[0] and record[2] is False and
               record[1] in (guard[1], ['/usr/bin/test', *guard[1][1:]]) for record in conditions):
        raise ValueError('held caddy guard missing')
    starts = service('ExecStart')
    if (len(starts) != 1 or starts[0][0] != '/usr/bin/podman' or starts[0][2] is not False
            or reference not in starts[0][1]):
        raise ValueError('held caddy execution mismatch')
    for name, expected in commands.items():
        if service(name) != expected:
            raise ValueError('held caddy generated execution mismatch')
    extended = extended_commands(host, UNIT, commands)
    volumes = verify_volumes(host, candidate, output, profile, uid)
    condition = host.user('systemctl', '--user', 'show', '--property=ExecCondition', 'trachuan-caddy.service',
                          timeout=30, stdout_limit=16384)
    loaded_condition(condition, 'trachuan-caddy')
    state = property_value(host, UNIT, UNIT_INTERFACE, 'ActiveState')
    pid = property_value(host, UNIT, SERVICE, 'MainPID')
    result = property_value(host, UNIT, SERVICE, 'Result')
    if state not in (('s', 'inactive'), ('s', 'failed')) or pid != ('u', 0) or result[0] != 's':
        raise ValueError('held caddy state invalid')
    if state[1] == 'inactive' and result[1] not in ('success', 'exec-condition'):
        raise ValueError('held caddy result invalid')
    if state[1] == 'inactive' and result[1] == 'exec-condition' and not SKIPPED.search(condition.decode('utf-8')):
        raise ValueError('held caddy gate status invalid')
    diagnostic = None
    if state[1] == 'failed':
        if result[1] != 'exit-code':
            raise ValueError('held caddy result invalid')
        code = property_value(host, UNIT, SERVICE, 'ExecMainCode')
        status = property_value(host, UNIT, SERVICE, 'ExecMainStatus')
        if (code[0] != 'i' or type(code[1]) is not int or not 0 <= code[1] <= 6
                or status[0] != 'i' or type(status[1]) is not int or not 0 <= status[1] <= 255):
            raise ValueError('held caddy diagnostic invalid')
        guard_index = next(i for i, record in enumerate(conditions) if record[0] == guard[0] and
                           record[1] in (guard[1], ['/usr/bin/test', *guard[1][1:]]))
        guard_record = records['ExecStartPre'][guard_index]
        ran = all(type(value) is int and 0 <= value <= 255 for value in guard_record[8:10])
        diagnostic = {'code': code[1], 'status': status[1], 'guard_code': guard_record[8] if ran else None,
                      'guard_status': guard_record[9] if ran else None}
    images = decode(host.user('podman', 'image', 'inspect', reference, timeout=30, stdout_limit=1024 * 1024),
                    'held caddy image')
    if (not isinstance(images, list) or len(images) != 1 or not isinstance(images[0], dict)
            or not isinstance(images[0].get('RepoDigests'), list) or reference not in images[0]['RepoDigests']):
        raise ValueError('held caddy image mismatch')
    try:
        host.user('podman', 'container', 'exists', 'trachuan-caddy', timeout=30)
    except CommandError as error:
        if error.returncode != 1:
            raise
    else:
        records = decode(host.user('podman', 'container', 'inspect', 'trachuan-caddy', timeout=30,
                                   stdout_limit=1024 * 1024), 'held caddy container')
        if (not isinstance(records, list) or len(records) != 1 or not isinstance(records[0], dict)
                or records[0].get('ImageName') != reference or not isinstance(records[0].get('State'), dict)
                or records[0]['State'].get('Running') is not False or records[0].get('Mounts') != profile['mounts']):
            raise ValueError('held caddy container mismatch')
        verify_container_mounts(records[0]['Mounts'], profile, uid)
    host.probe()
    if hold_observation(host) != held or boot_id(host) != boot:
        raise ValueError('held caddy observation changed')
    if verify_volume_mounts(host, profile['graph_root'], profile['backing_mounts']) != volumes['backing']:
        raise ValueError('caddy volume backing changed')
    observation = [[MANAGER_INTERFACE, 'Environment', 'as', profile['manager_environment']]] + [
        [interface, name, profile['properties'][(interface, name)][0], value]
        for (interface, name), value in sorted(observed.items())]
    return {'kind': 'held_bridge' if state[1] == 'inactive' else 'held_bridge_failed',
            'manifest': candidate.hash, 'bundle': candidate.manifest['host_bundle']['sha256'],
            'generator': generator_hash, 'config': hashlib.sha256(candidate.files['Caddyfile']).hexdigest(),
            'unit': hashlib.sha256(rendered).hexdigest(), 'loaded': hashlib.sha256(canonical(observation)).hexdigest(),
            'inputs': inputs, 'boot': boot, 'hold': held, 'result': result[1], 'diagnostic': diagnostic,
            'extended': hashlib.sha256(canonical(extended)).hexdigest(), 'volumes': volumes}
