import hashlib
import posixpath
import re
import stat
from pathlib import Path

from .deploy_io import canonical, decode


VOLUMES = ('trachuan-caddy-data', 'trachuan-caddy-config')


def extended_commands(host, unit, commands):
    from . import deploy_host_caddy as caddy
    result = {}
    for name in sorted(caddy.EXEC_PROPERTIES):
        kind, records = caddy.property_value(host, unit, caddy.SERVICE, name + 'Ex')
        if kind != 'a(sasasttttuii)' or not isinstance(records, list):
            raise ValueError('invalid extended caddy command')
        expected = [[path, argv, ['ignore-failure'] if ignore else []] for path, argv, ignore in commands[name]]
        found = []
        for record in records:
            if (not isinstance(record, list) or len(record) != 10 or type(record[0]) is not str
                    or not isinstance(record[1], list) or not all(type(item) is str for item in record[1])
                    or not isinstance(record[2], list) or record[2] not in ([], ['ignore-failure'])):
                raise ValueError('invalid extended caddy command')
            found.append(record[:3])
        if found != expected:
            raise ValueError('extended caddy command mismatch')
        result[name] = found
    return result


def directory(root, path):
    if not isinstance(path, str) or not path.startswith('/') or '..' in Path(path).parts:
        raise ValueError('invalid caddy volume path')
    current = root
    for part in Path(path).parts[1:]:
        current = current / part
        info = current.lstat()
        if not stat.S_ISDIR(info.st_mode):
            raise ValueError('invalid caddy volume directory')


def dropins(host, actual, expected):
    from .deploy_host_caddy import read_regular
    if not isinstance(expected, dict) or actual != sorted(expected):
        raise ValueError('caddy volume drop-in mismatch')
    for path, digest in expected.items():
        if not isinstance(path, str) or not path.startswith('/usr/lib/systemd/user/') or '..' in Path(path).parts:
            raise ValueError('untrusted caddy volume drop-in')
        target = host.paths.root / path.lstrip('/')
        info = target.lstat()
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != host.paths.trusted_owner or info.st_mode & 0o022
                or hashlib.sha256(read_regular(target)).hexdigest() != digest):
            raise ValueError('untrusted caddy volume drop-in')


def volume_unit(host, candidate, output, profile, uid, name):
    from . import deploy_host_caddy as caddy
    source = host.paths.quadlet / (name + '.volume')
    signed = candidate.files['quadlet/' + name + '.volume']
    if signed != ('[Volume]\nVolumeName=' + name + '\n').encode():
        raise ValueError('unsupported signed caddy volume')
    if (caddy.read_regular(source) != signed or
            caddy.read_regular(host.paths.host / 'quadlet' / (name + '.volume')) != signed):
        raise ValueError('caddy volume source mismatch')
    service = name + '-volume.service'
    marker = ('---' + service + '---\n').encode()
    if output.count(marker) != 1:
        raise ValueError('caddy volume generator failed')
    generated = output.split(marker, 1)[1].split(b'\n---', 1)[0].rstrip(b'\n') + b'\n'
    if generated.replace(str(source).encode(), b'@SOURCE@') != profile['generated']:
        raise ValueError('caddy volume generator mismatch')
    fragment = '/run/user/' + str(uid) + '/systemd/generator/' + service
    if caddy.read_regular(host.paths.root / fragment.lstrip('/')) != generated:
        raise ValueError('caddy volume fragment mismatch')
    object_path = '/org/freedesktop/systemd1/unit/' + service.replace('-', '_2d').replace('.', '_2e')
    if set(profile['properties']) != caddy.REQUIRED:
        raise ValueError('incomplete caddy volume profile')
    observed = {}
    for (interface, prop), expected in profile['properties'].items():
        kind, data = caddy.property_value(host, object_path, interface, prop)
        data = caddy.normalize_property(prop, data)
        if kind != caddy.expected_type(prop) or (kind, data) != expected:
            raise ValueError('caddy volume loaded unit mismatch')
        observed[(interface, prop)] = data
    unit = lambda prop: observed[(caddy.UNIT_INTERFACE, prop)]
    if (unit('LoadState') != 'loaded' or unit('NeedDaemonReload') is not False
            or unit('SourcePath') != str(source) or unit('FragmentPath') != fragment):
        raise ValueError('caddy volume loaded identity mismatch')
    dropins(host, unit('DropInPaths'), profile['dropins'])
    commands = caddy.generator_commands(generated, uid)
    for prop, expected in commands.items():
        if observed[(caddy.SERVICE, prop)] != expected:
            raise ValueError('caddy volume execution mismatch')
    if (observed[(caddy.SERVICE, 'Type')] != 'oneshot' or
            commands['ExecStart'] != [['/usr/bin/podman',
                                       ['/usr/bin/podman', 'volume', 'create', '--ignore', name], False]]):
        raise ValueError('unsupported caddy volume command')
    extended = extended_commands(host, object_path, commands)
    return {'unit': hashlib.sha256(generated).hexdigest(), 'commands': extended}


def mount_field(value):
    escapes = {'040': ' ', '011': '\t', '012': '\n', '134': '\\'}
    def replace(match):
        code = match.group(1)
        if code not in escapes:
            raise ValueError('invalid caddy volume mount escape')
        return escapes[code]
    decoded = re.sub(r'\\([0-7]{3})', replace, value)
    if '\\' in decoded or not decoded or any(ord(char) < 32 for char in decoded):
        raise ValueError('invalid caddy volume mount field')
    return decoded


def mount_options(value):
    options = [mount_field(part) for part in value.split(',')]
    if len(options) != len(set(options)):
        raise ValueError('invalid caddy volume mount options')
    return sorted(options)


def check_mount_table(data, graph_root, expected):
    protected = [graph_root.rstrip('/') + '/volumes/' + name + '/_data' for name in VOLUMES]
    records, ids = [], set()
    for line in data.decode('utf-8').splitlines():
        fields = line.split(' ')
        if (len(fields) < 10 or fields.count('-') != 1 or '' in fields or
                not re.fullmatch(r'[0-9]+', fields[0]) or not re.fullmatch(r'[0-9]+', fields[1]) or
                int(fields[0]) <= 0 or not re.fullmatch(r'[0-9]+:[0-9]+', fields[2])):
            raise ValueError('invalid caddy volume mount table')
        separator = fields.index('-')
        if separator < 6 or len(fields) != separator + 4 or fields[0] in ids:
            raise ValueError('ambiguous caddy volume mount table')
        ids.add(fields[0])
        root, point = mount_field(fields[3]), mount_field(fields[4])
        if any(not path.startswith('/') or posixpath.normpath(path) != path for path in (root, point)):
            raise ValueError('invalid caddy volume mount path')
        options, super_options = mount_options(fields[5]), mount_options(fields[separator + 3])
        filesystem, source = mount_field(fields[separator + 1]), mount_field(fields[separator + 2])
        optional = fields[6:separator]
        if (len(optional) != len(set(optional)) or
                any(field != 'unbindable' and not re.fullmatch(r'(shared|master|propagate_from):[0-9]+', field)
                    for field in optional)):
            raise ValueError('invalid caddy volume mount propagation')
        if not any(point == '/' or path == point or path.startswith(point + '/') or point.startswith(path + '/')
                   for path in protected):
            continue
        if any(field != 'unbindable' for field in optional):
            raise ValueError('unsupported caddy volume mount propagation')
        records.append({'id': fields[0], 'parent': fields[1], 'device': fields[2], 'root': root,
                        'mountpoint': point, 'options': options, 'optional': sorted(optional),
                        'filesystem': filesystem, 'source': source, 'super_options': super_options})
    points = [record['mountpoint'] for record in records]
    if not records or '/' not in points or len(points) != len(set(points)):
        raise ValueError('ambiguous caddy volume mount chain')
    for record in records:
        point = record['mountpoint']
        if point == '/':
            continue
        parents = [other for other in records if other['mountpoint'] == '/' or
                   point.startswith(other['mountpoint'] + '/')]
        if not parents or record['parent'] != max(parents, key=lambda parent: len(parent['mountpoint']))['id']:
            raise ValueError('invalid caddy volume mount topology')
    normalized = [{key: value for key, value in record.items() if key not in ('id', 'parent')}
                  for record in sorted(records, key=lambda record: record['mountpoint'])]
    if not isinstance(expected, list) or normalized != expected:
        raise ValueError('caddy volume backing mismatch')
    return normalized


def verify_volume_mounts(host, graph_root, profile):
    from .deploy_host_caddy import read_regular
    if not isinstance(profile, dict) or set(profile) != {'host', 'rootless'}:
        raise ValueError('caddy volume backing profile unavailable')
    host_data = read_regular(host.paths.root / 'proc/self/mountinfo', 4 * 1024 * 1024)
    rootless_data = host.user('podman', 'unshare', 'cat', '/proc/self/mountinfo', timeout=30,
                              stdout_limit=4 * 1024 * 1024)
    host_mounts = check_mount_table(host_data, graph_root, profile['host'])
    user_mounts = check_mount_table(rootless_data, graph_root, profile['rootless'])
    return {'host': hashlib.sha256(canonical(host_mounts)).hexdigest(),
            'rootless': hashlib.sha256(canonical(user_mounts)).hexdigest()}


def verify_container_mounts(mounts, profile, uid):
    if not isinstance(mounts, list) or len(mounts) != 5 or not all(isinstance(item, dict) for item in mounts):
        raise ValueError('invalid caddy container mounts')
    by_target = {item.get('Destination'): item for item in mounts}
    expected = {'/data', '/config', '/etc/caddy/Caddyfile', '/etc/caddy/proof', '/var/log/caddy-proof'}
    if set(by_target) != expected:
        raise ValueError('invalid caddy container mounts')
    for suffix, target in (('data', '/data'), ('config', '/config')):
        name = 'trachuan-caddy-' + suffix
        record = by_target[target]
        if (record.get('Type') != 'volume' or record.get('Name') != name or record.get('RW') is not True
                or record.get('Source') != profile['volume_profiles'][name]['inspect']['Mountpoint']):
            raise ValueError('caddy container volume binding mismatch')
    sources = {'/etc/caddy/Caddyfile': ('/srv/trachuan/host/Caddyfile', False),
               '/etc/caddy/proof': ('/run/user/' + str(uid) + '/trachuan-caddy-proof', False),
               '/var/log/caddy-proof': ('/run/user/' + str(uid) + '/trachuan-caddy-proof-logs', True)}
    for target, (source, writable) in sources.items():
        record = by_target[target]
        if record.get('Type') != 'bind' or record.get('Source') != source or record.get('RW') is not writable:
            raise ValueError('caddy container bind mismatch')


def verify_volumes(host, candidate, output, profile, uid):
    profiles = profile['volume_profiles']
    if not isinstance(profiles, dict) or set(profiles) != set(VOLUMES):
        raise ValueError('incomplete caddy volume profile')
    graph_root = profile['graph_root']
    directory(host.paths.root, graph_root)
    backing = verify_volume_mounts(host, graph_root, profile['backing_mounts'])
    graph_device = (host.paths.root / graph_root.lstrip('/')).stat().st_dev
    info = decode(host.user('podman', 'info', '--format', 'json', timeout=30, stdout_limit=1024 * 1024),
                  'caddy volume storage')
    if (not isinstance(info, dict) or not isinstance(info.get('store'), dict)
            or info['store'].get('graphRoot') != graph_root):
        raise ValueError('caddy volume storage mismatch')
    evidence = {}
    for name in VOLUMES:
        selected = profiles[name]
        unit = volume_unit(host, candidate, output, selected, uid, name)
        expected = selected['inspect']
        mountpoint = graph_root.rstrip('/') + '/volumes/' + name + '/_data'
        if (not isinstance(expected, dict) or set(expected) != {'Name', 'Driver', 'Options', 'Mountpoint', 'Scope'}
                or expected['Name'] != name or expected['Driver'] != 'local' or expected['Scope'] != 'local'
                or expected['Options'] not in ({}, None) or expected['Mountpoint'] != mountpoint):
            raise ValueError('unsupported caddy volume profile')
        directory(host.paths.root, mountpoint)
        if (host.paths.root / mountpoint.lstrip('/')).stat().st_dev != graph_device:
            raise ValueError('caddy volume storage device mismatch')
        rows = decode(host.user('podman', 'volume', 'inspect', name, timeout=30, stdout_limit=1024 * 1024),
                      'caddy volume inspection')
        if (not isinstance(rows, list) or len(rows) != 1 or not isinstance(rows[0], dict)
                or any(key not in rows[0] or rows[0][key] != value for key, value in expected.items())):
            raise ValueError('caddy volume configuration mismatch')
        evidence[name] = {'unit': unit['unit'], 'identity': hashlib.sha256(canonical(expected)).hexdigest(),
                          'commands': hashlib.sha256(canonical(unit['commands'])).hexdigest()}
    if verify_volume_mounts(host, graph_root, profile['backing_mounts']) != backing:
        raise ValueError('caddy volume backing changed')
    evidence['backing'] = backing
    return evidence
