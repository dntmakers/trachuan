IMAGE_HBA = b'''# TYPE  DATABASE        USER            ADDRESS                 METHOD

# "local" is for Unix domain socket connections only
local   all             all                                     scram-sha-256
# IPv4 local connections:
host    all             all             127.0.0.1/32            scram-sha-256
# IPv6 local connections:
host    all             all             ::1/128                 scram-sha-256
# Allow replication connections from localhost, by a user with the
# replication privilege.
local   replication     all                                     scram-sha-256
host    replication     all             127.0.0.1/32            scram-sha-256
host    replication     all             ::1/128                 scram-sha-256

host all all all scram-sha-256
'''
STUB = r'''#!/usr/bin/python3 -I
import base64
import fcntl
import hashlib
import json
import os
import re
import secrets
import shlex
import subprocess
import sys

BASE = '/var/tmp/trachuan-stub'
RUNTIME = ['exec', '-i', '--env', 'PGREQUIREAUTH=scram-sha-256', 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh',
           'bash', '-c']
FORMS = {
    'loginctl': (r'enable-linger trachuan',),
    'firewall-cmd': (r'--permanent --query-service=https?', r'--permanent --query-port=443/udp', r'--reload',
                     r'--permanent --direct --query-rule ipv4 filter OUTPUT 0 -d 169\.254\.169\.254 -p tcp --dport 80 '
                     r'-m owner --uid-owner [0-9]+(-[0-9]+)? -j REJECT'),
    'sysctl': (r'-p /etc/sysctl\.d/90-trachuan\.conf',),
    'restorecon': (r'-RF /(run/trachuan-admin|srv/trachuan|etc/pgbackrest)',),
    'rpm': (r'-q podman container-selinux firewalld policycoreutils-python-utils shadow-utils python3 acl tar gzip '
            r'logrotate( util-linux)?', r'-q python39-oci-sdk'),
    'mountpoint': (r'-q /srv/trachuan/data',),
    'semanage': (r'fcontext -l -C',
                 r'fcontext -a -t container_file_t( -r s0)? (/var/run/trachuan-admin|/srv/trachuan|/etc/pgbackrest)\(/\.\*\)\?'),
}
name, args = os.path.basename(sys.argv[0]), sys.argv[1:]
stdin = b''


def log(kind, value):
    fd = os.open(BASE + '/' + kind + '.jsonl', os.O_WRONLY | os.O_APPEND)
    try:
        os.write(fd, (json.dumps(value) + '\n').encode())
    finally:
        os.close(fd)


def done(status=0, out=''):
    log('calls', dict(command=name, args=args, uid=os.getuid(), status=status,
                      lock=os.environ.get('TRACHUAN_DEPLOY_LOCK_FD'),
                      stdin=hashlib.sha256(stdin).hexdigest() if stdin else None))
    sys.stdout.write(out)
    sys.exit(status)


def units(change=None, store='units'):
    with open(BASE + '/' + store + '.json', 'r+') as handle:
        fcntl.flock(handle, fcntl.LOCK_EX)
        data = json.loads(handle.read() or '{}')
        if change:
            change(data)
            handle.seek(0)
            handle.truncate()
            handle.write(json.dumps(data))
        return data


def conditions(unit):
    found, section = [], None
    path = '/home/trachuan/.config/containers/systemd/' + unit.replace('.service', '.container')
    try:
        lines = open(path).read().splitlines()
    except FileNotFoundError:
        return found
    for line in lines:
        line = line.strip()
        if line.startswith('['):
            section = line
        elif section == '[Service]' and line.startswith('ExecCondition='):
            found.append(line.split('=', 1)[1])
    return found


def start(unit):
    state = 'active'
    for command in conditions(unit):
        environ = dict(PATH='/usr/local/bin:/usr/bin', HOME='/home/trachuan', INVOCATION_ID=secrets.token_hex(16))
        result = subprocess.run(shlex.split(command), env=environ, capture_output=True)
        log('conditions', dict(unit=unit, command=command, uid=os.getuid(), status=result.returncode,
                               stderr=result.stderr.decode(errors='replace')))
        if result.returncode:
            state = 'failed' if result.returncode == 255 else 'skipped'
            break
    units(lambda data: data.__setitem__(unit, state))
    return 1 if state == 'failed' else 0


def systemctl():
    user = args[:1] == ['--user']
    rest = [arg for arg in (args[1:] if user else args) if arg != '--no-block']
    if rest[:1] == ['show']:
        prop = next(arg.split('=', 1)[1] for arg in rest if arg.startswith('--property='))
        unit = rest[-1]
        value = {'LoadState': 'not-found' if 'cloudflared' in unit else 'loaded', 'Result': 'success',
                 'ActiveState': 'active' if units().get(unit) == 'active' else 'inactive'}.get(prop)
        done(97 if value is None else 0, '' if value is None else value + '\n')
    if rest[:1] in (['daemon-reload'], ['enable'], ['disable'], ['reset-failed']):
        done()
    if rest[:1] == ['stop']:
        units(lambda data: data.update({unit: 'inactive' for unit in rest[1:]}))
        done()
    if rest[:1] in (['start'], ['restart']):
        status = 0
        for unit in rest[1:]:
            status = status or start(unit)
        done(status)
    if rest[:1] == ['is-active']:
        done(0 if units().get(rest[1]) == 'active' else 3, 'active\n' if units().get(rest[1]) == 'active' else 'inactive\n')
    done(97)


def secret():
    stored = units(store='secrets')
    target = args[-2] if args[1] == 'create' else args[-1]
    if args[1] == 'exists':
        done(0 if target in stored else 1)
    if args[1] == 'inspect':
        if target not in stored:
            done(125)
        done(0, json.dumps([dict(SecretData=stored[target])]))
    if args[1] == 'create':
        if target in stored and '--replace' not in args:
            done(125)
        units(lambda data: data.__setitem__(target, stdin.decode()), 'secrets')
        done()
    if args[1] == 'rm':
        units(lambda data: data.pop(target, None), 'secrets')
        done(0 if target in stored else 1)
    done(97)


def sql():
    tail = args[args.index('psql'):] if 'psql' in args else []
    if '-c' in tail[:-1]:
        return tail[tail.index('-c') + 1]
    return stdin.decode(errors='replace')


def installed(name):
    with open('/usr/local/libexec/trachuan/' + name, 'rb') as handle:
        return handle.read()


def runtime():
    if args[len(RUNTIME):len(RUNTIME) + 2] != [installed('provision-auth-runtime.sh').decode(), 'provision-auth-runtime']:
        done(97)
    command = args[len(RUNTIME) + 2:]
    answer = None
    if (command in (['hba', 'check'], ['hba', 'allow']) and stdin == installed('admin-portal-pg_hba.conf')
            and os.path.isfile(BASE + '/pg_hba.conf')):
        with open(BASE + '/pg_hba.conf', 'r+b') as handle:
            answer = 'hba ' + ('reloaded' if handle.read() == stdin else 'installed')
            handle.seek(0)
            handle.truncate()
            handle.write(stdin)
    elif command == ['disable'] and not stdin:
        answer = command[0] + ' ok'
    if answer is None:
        done(97)
    log('runtime', dict(command=command, answer='provision-auth-runtime: ' + answer,
                        observed=[path for path in config()['observed'] if os.path.lexists(path)]))
    done(0, 'provision-auth-runtime: ' + answer + '\n')


def podman():
    if args == ['--version']:
        done(0, 'podman version 4.9.4\n')
    if args[:1] == ['info']:
        done(0, 'v2\n')
    if args[:2] == ['unshare', 'cat']:
        done(0, '         0       %d          1\n         1     100000      65536\n' % os.getuid())
    if args[:1] == ['secret']:
        secret()
    if args[:2] == ['image', 'exists'] or args[:1] == ['pull']:
        done()
    if args[:2] == ['container', 'exists'] and len(args) == 3:
        done(0 if units().get(args[2] + '.service') == 'active' else 1)
    if args[:2] == ['image', 'inspect']:
        done(0, json.dumps([dict(RepoDigests=[args[-1]])]))
    if args[:1] == ['ps']:
        done(0, '')
    if args[:1] != ['exec']:
        done(97)
    if args[:len(RUNTIME)] == RUNTIME and args[len(RUNTIME) + 1:len(RUNTIME) + 2] == ['provision-auth-runtime']:
        runtime()
    if 'test' in args and '-r' in args:
        done()
    if 'bash' in args and '-s' in args:
        done()
    if any(arg.endswith('wait-postgres.sh') for arg in args) or 'pgbackrest' in args:
        done()
    text = sql()
    for marker, answer in (('goose_db_version', '12'), ('SELECT active_db FROM public.corpus_release', 'corpus_vn_20261127_2'),
                           ('pg_get_userbyid(datdba)', 'activator'), ('corpus_prewarm', 'ok'),
                           ("rolname OPERATOR(pg_catalog.=) 'auth_admin_portal'", '0')):
        if marker in text:
            done(0, answer + '\n')
    log('unmatched', dict(command=name, args=args, sql=text))
    done(0, '')


def busctl():
    if (args[:4] != ['--user', '--json=short', 'get-property', 'org.freedesktop.systemd1'] or len(args) != 7
            or not args[4].startswith('/org/freedesktop/systemd1/unit/')):
        done(97)
    escaped = args[4].rsplit('/', 1)[1]
    unit = re.sub('_([0-9a-f]{2})', lambda match: chr(int(match.group(1), 16)), escaped)
    known = not unit.startswith('trachuan-cloudflared')
    active = units().get(unit) == 'active'
    value = {('org.freedesktop.systemd1.Unit', 'LoadState'): ('s', 'loaded' if known else 'not-found'),
             ('org.freedesktop.systemd1.Unit', 'ActiveState'): ('s', 'active' if active else 'inactive'),
             ('org.freedesktop.systemd1.Unit', 'SubState'): ('s', 'running' if active else 'dead'),
             ('org.freedesktop.systemd1.Service', 'MainPID'): ('u', 4242 if active else 0),
             ('org.freedesktop.systemd1.Service', 'ControlPID'): ('u', 0)}.get((args[5], args[6]))
    if value is None:
        done(97)
    done(0, json.dumps(dict(type=value[0], data=value[1])) + '\n')


def config():
    with open(BASE + '/config.json') as handle:
        return json.load(handle)


def oras():
    served = config()['registry']
    if args[:1] == ['resolve']:
        if args[1].split(':')[0] != served['repository']:
            done(97)
        done(0, served['digest'] + '\n')
    if args[:2] == ['manifest', 'fetch']:
        with open(BASE + '/registry/oci-manifest.json') as handle:
            done(0, handle.read())
    if args[:2] == ['blob', 'fetch']:
        layer = served['layers'][args[-1].split('@', 1)[1]]
        with open(BASE + '/registry/' + layer, 'rb') as handle:
            log('calls', dict(command=name, args=args, uid=os.getuid(), status=0, stdin=None,
                              lock=os.environ.get('TRACHUAN_DEPLOY_LOCK_FD')))
            sys.stdout.buffer.write(handle.read())
            sys.exit(0)
    if args[:2] == ['repo', 'tags']:
        done(0, '{"tags":[]}')
    done(97)


def attestation():
    value = config()['release']
    with open('/etc/trachuan/deploy-policy.json') as handle:
        workflow = json.load(handle)['workflow_path']
    image = args[-1]
    source = 'https://github.com/' + value['repository']
    statement = {'_type': 'https://in-toto.io/Statement/v1', 'predicateType': 'https://slsa.dev/provenance/v1',
                 'subject': [{'name': image.split('@')[0], 'digest': {'sha256': image.split('@sha256:')[1]}}],
                 'predicate': {'buildDefinition': {
                     'externalParameters': {'workflow': {'ref': value['ref'], 'repository': source, 'path': workflow}},
                     'resolvedDependencies': [{'uri': 'git+' + source + '@' + value['ref'],
                                               'digest': {'gitCommit': value['commit']}}]}}}
    done(0, json.dumps({'payload': base64.b64encode(json.dumps(statement).encode()).decode()}))


def curl():
    url = args[-1]
    unit = 'trachuan-caddy.service' if url.startswith('https://') else 'trachuan-server.service'
    if units().get(unit) == 'active':
        done(0, '200')
    done(7)


try:
    stdin = b'' if os.isatty(0) else sys.stdin.buffer.read()
except (OSError, AttributeError, ValueError):
    stdin = b''
if name == 'systemctl':
    systemctl()
elif name == 'podman':
    podman()
elif name == 'curl':
    curl()
elif name == 'getenforce' and not args:
    done(0, 'Enforcing\n')
elif name == 'cosign' and args[:1] == ['verify-blob']:
    done()
elif name == 'cosign' and args[:1] == ['verify-attestation']:
    attestation()
elif name == 'oras':
    oras()
elif name == 'busctl':
    busctl()
elif any(re.fullmatch(form, ' '.join(args)) for form in FORMS.get(name, ())):
    done()
done(97)
'''

OCI = '''import base64
import json
from types import SimpleNamespace


class ServiceError(Exception):
    def __init__(self, status, code):
        super().__init__(code)
        self.status, self.code = status, code


class NoneRetryStrategy:
    pass


class InstancePrincipalsSecurityTokenSigner:
    def __init__(self, **options):
        pass


class SecretsClient:
    def __init__(self, **options):
        pass

    def get_secret_bundle_by_name(self, secret_name, vault_id, **options):
        with open('/var/tmp/trachuan-stub/vault.json') as handle:
            stored = json.load(handle)
        with open('/var/tmp/trachuan-stub/vault.jsonl', 'a') as log:
            log.write(json.dumps(dict(name=secret_name, found=secret_name in stored)) + '\\n')
        if secret_name not in stored:
            raise ServiceError(404, 'NotAuthorizedOrNotFound')
        version, value = stored[secret_name]
        content = SimpleNamespace(content_type='BASE64', content=base64.b64encode(value.encode()).decode())
        return SimpleNamespace(data=SimpleNamespace(version_number=version, secret_bundle_content=content))


auth = SimpleNamespace(signers=SimpleNamespace(InstancePrincipalsSecurityTokenSigner=InstancePrincipalsSecurityTokenSigner))
retry = SimpleNamespace(NoneRetryStrategy=NoneRetryStrategy)
secrets = SimpleNamespace(SecretsClient=SecretsClient)
exceptions = SimpleNamespace(ServiceError=ServiceError)
'''
