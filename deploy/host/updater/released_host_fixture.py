import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess

from .released_host_stub import IMAGE_HBA, OCI, STUB


HOST = Path(__file__).resolve().parents[1]
STUBS = Path('/var/tmp/trachuan-stub')
RUNNING = ('trachuan-postgres', 'trachuan-server', 'trachuan-web', 'trachuan-caddy', 'trachuan-queryembed')
TOOLS = ('systemctl', 'loginctl', 'podman', 'firewall-cmd', 'sysctl', 'semanage', 'restorecon', 'getenforce', 'rpm',
         'dnf', 'mountpoint', 'curl', 'busctl')
ROOTS = ('/etc/trachuan', '/etc/systemd/system', '/etc/tmpfiles.d', '/etc/pgbackrest', '/etc/logrotate.d', '/etc/sysctl.d',
         '/srv/trachuan', '/usr/local/libexec/trachuan', '/home/trachuan', '/var/lib/trachuan-deploy', '/var/log/trachuan',
         '/run/trachuan-ingress', '/run/trachuan-holds', '/run/trachuan-admin')
READERS = (
    ('trachuan', '/usr/local/libexec/trachuan/ingress-hold.py', '-r'),
    ('trachuan', '/run/trachuan-ingress/election.json', '-r'),
    ('trachuan', '/srv/trachuan/state/ingress-capability.json', '-r'),
    ('trachuan', '/etc/trachuan/deploy-policy.json', '-r'),
    ('trachuan', '/srv/trachuan/host/render-units.sh', '-r'),
    ('trachuan', '/srv/trachuan/host/quadlet/trachuan-caddy.container', '-r'),
    ('trachuan', '/srv/trachuan/host/server.env', '-r'),
    ('trachuan', '/srv/trachuan/host/images.env', '-r'),
    ('trachuan', '/etc/pgbackrest/pgbackrest.conf', '-r'),
    ('trachuan', '/var/log/trachuan/backup.log', '-w'),
    ('trachuan', '/srv/trachuan/state/backup', '-w'),
    ('trachuan', '/home/trachuan/.config/containers/systemd/trachuan-caddy.container', '-r'),
    ('trachuan-metrics', '/usr/local/libexec/trachuan/publish-metrics.py', '-r'),
    ('trachuan-metrics', '/srv/trachuan/state/deploy/result.json', '-r'),
    ('trachuan-metrics', '/srv/trachuan/state/deploy/secrets.json', '-r'),
    ('trachuan-metrics', '/srv/trachuan/state/deploy/release.json', '-r'),
    ('trachuan-metrics', '/srv/trachuan/state/deploy/release-frameworks.json', '-r'),
    ('trachuan-watch', '/usr/local/libexec/trachuan/watch.py', '-r'),
    ('trachuan-watch', '/usr/local/libexec/trachuan/watch/runtime.py', '-r'),
    ('trachuan-watch', '/srv/trachuan/state/deploy/result.json', '-r'),
    ('trachuan-watch', '/srv/trachuan/state/watch', '-w'),
    ('trachuan-watch', '/var/log/trachuan/watch', '-w'),
)


def install_stubs():
    STUBS.mkdir(mode=0o777, exist_ok=True)
    STUBS.chmod(0o777)
    for kind in ('calls', 'conditions', 'unmatched', 'errors', 'vault', 'runtime'):
        path = STUBS / (kind + '.jsonl')
        path.write_text('')
        path.chmod(0o666)
    for store in ('units', 'secrets'):
        (STUBS / (store + '.json')).write_text('{}')
        (STUBS / (store + '.json')).chmod(0o666)
    (STUBS / 'pg_hba.conf').write_bytes(IMAGE_HBA)
    (STUBS / 'pg_hba.conf').chmod(0o666)
    for tool in TOOLS:
        path = Path('/usr/local/bin') / tool
        path.write_text(STUB)
        path.chmod(0o755)
    tools = Path('/usr/local/libexec/trachuan/bin')
    tools.mkdir(parents=True, mode=0o755, exist_ok=True)
    for tool in ('cosign', 'oras'):
        (tools / tool).write_text(STUB)
        (tools / tool).chmod(0o755)
    return {tool: hashlib.sha256((tools / tool).read_bytes()).hexdigest() for tool in ('cosign', 'oras')}




def serve(artifact, manifest, vault, existing, observed=()):
    registry = STUBS / 'registry'
    registry.mkdir(exist_ok=True)
    layers, served = [], {}
    for name in ('manifest.json', 'manifest.sigstore.json', 'host-bundle.tar.gz'):
        data = (artifact / name).read_bytes()
        (registry / name).write_bytes(data)
        digest = 'sha256:' + hashlib.sha256(data).hexdigest()
        served[digest] = name
        layers.append(dict(mediaType='application/octet-stream', digest=digest, size=len(data),
                           annotations={'org.opencontainers.image.title': name}))
    raw = json.dumps(dict(schemaVersion=2, mediaType='application/vnd.oci.image.manifest.v1+json',
                          artifactType='application/vnd.trachuan.release.v1', layers=layers)).encode()
    (registry / 'oci-manifest.json').write_bytes(raw)
    policy = json.loads(Path('/etc/trachuan/deploy-policy.json').read_text())
    value = dict(registry=dict(repository=policy['release_repository'], digest='sha256:' + hashlib.sha256(raw).hexdigest(),
                               layers=served),
                 release={key: manifest[key] for key in ('repository', 'ref', 'commit')}, observed=list(observed))
    (STUBS / 'config.json').write_text(json.dumps(value))
    (STUBS / 'vault.json').write_text(json.dumps(vault))
    (STUBS / 'secrets.json').write_text(json.dumps(existing))
    site = Path(subprocess.run(['/usr/bin/python3', '-I', '-c', 'import sysconfig; print(sysconfig.get_paths()["purelib"])'],
                               capture_output=True, text=True, check=True).stdout.strip())
    (site / 'oci').mkdir(parents=True, exist_ok=True)
    (site / 'oci/__init__.py').write_text(OCI)


def running(units):
    (STUBS / 'units.json').write_text(json.dumps({unit + '.service': 'active' for unit in units}))


def calls(kind='calls'):
    return [json.loads(line) for line in (STUBS / (kind + '.jsonl')).read_text().splitlines()]


def place(path, data, owner='root', mode=0o644):
    path = Path(path)
    path.write_bytes(data)
    shutil.chown(path, owner, owner)
    path.chmod(mode)


def prepare_platform():
    for path in ('/etc/sysctl.d', '/etc/logrotate.d', '/etc/tmpfiles.d', '/srv/trachuan/data'):
        Path(path).mkdir(mode=0o755, parents=True, exist_ok=True)
    kept = [line for line in Path('/etc/os-release').read_text().splitlines() if not line.startswith(('ID=', 'VERSION_ID='))]
    Path('/etc/os-release').write_text('\n'.join(['ID="ol"', 'VERSION_ID="9.8"', *kept]) + '\n')
    (STUBS / 'cgroup.controllers').write_text('cpuset cpu io memory pids\n')


def adapt(bundle, digests):
    tools = bundle / 'updater/install-tools.sh'
    text = tools.read_text()
    for tool, digest in digests.items():
        text = text.replace(next(line for line in text.splitlines() if line.startswith(tool + '_sha=')), tool + '_sha=' + digest)
    tools.write_text(text)
    install = bundle / 'install.sh'
    cgroup = '/sys/fs/cgroup/user.slice/user-$uid.slice/user@$uid.service/cgroup.controllers'
    if install.read_text().count(cgroup) != 1:
        raise ValueError('install.sh no longer reads the delegated cgroup controllers once')
    install.write_text(install.read_text().replace(cgroup, str(STUBS / 'cgroup.controllers')))


def snapshot():
    found = {}
    for root in ROOTS:
        if not os.path.lexists(root):
            continue
        for current, directories, files in os.walk(root):
            for name in [current, *(os.path.join(current, entry) for entry in directories + files)]:
                info = os.lstat(name)
                found[name] = (oct(info.st_mode), info.st_uid, info.st_gid)
    acl = subprocess.run(['getfacl', '-R', '-p', '-s', *[root for root in ROOTS if os.path.isdir(root)]],
                         capture_output=True, text=True).stdout
    return found, acl


def readable(user, path, test='-r'):
    return subprocess.run(['runuser', '-u', user, '--', 'test', test, path]).returncode == 0
