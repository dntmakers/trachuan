from datetime import datetime, timezone
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import platform
import pwd
import secrets
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import unittest
from urllib.parse import quote

from . import released_host_fixture as host
from .deploy_secrets_partition import ROLE
from .deploy_vault import names
from .released_pins import passes_lock_fd, pinned, PINNED, release_floor, SEQUENCES
from .released_updater_test import borrowing_permitted


PINS = pinned()
MARKED = os.environ.get('TRACHUAN_DISPOSABLE_HOST') == '1'
SELECTED = os.environ.get('TRACHUAN_PREVIOUS_RELEASE') or PINS[-1].name
REFUSED = 'install: the installed updater refuses the new policy; it is published after the updater switch\n'
EARLY = {'v0.1.69': 'published', 'v0.1.70': 'published'}
NEEDED = ('bash', 'useradd', 'usermod', 'setfacl', 'getfacl', 'setpriv', 'runuser', 'flock', 'systemd-tmpfiles', 'tar',
          'gzip', 'sha256sum', 'getent', 'awk', 'realpath', 'install', 'mktemp', 'stat')
FAILED, TARGET_RELEASE = '8' * 64, 'v0.1.99'
TELEGRAM = ('telegram_bot_token', 'telegram_chat_id')
CADDY = '/home/trachuan/.config/containers/systemd/trachuan-caddy.container'
LIBEXEC = '/usr/local/libexec/trachuan/'
HELD = ['/srv/trachuan/state/deploy-hold', '/srv/trachuan/state/holds/deploy-hold']
STOPPED = ['--user', 'stop', *('trachuan-' + name + '.service' for name in ('caddy', 'web', 'server', 'migrate', 'queryembed'))]
REPLACED = ('render-units.sh', 'Caddyfile', 'quadlet/trachuan-caddy.container', 'systemd/trachuan-backup-full.service')
PRODUCTION_VAULT = ('current', None, 'Vault secrets reconciled; portal: not configured; connector: not configured',
                    ['portal', 'connector'])
ABSENT = ('auth_admin_portal_db_password', 'auth_runtime_db_password', 'cloudflared_tunnel_token', 'server_admin_owner_email')
PROBED = ('auth_admin_portal_db_password', 'cloudflared_tunnel_token', 'server_admin_owner_email')
PRIVATE_FILES = ('/var/lib/trachuan-deploy/portal-secrets-state.json', '/var/lib/trachuan-deploy/connector-secrets-state.json')
ROLE_CHECK = hashlib.sha256(ROLE.encode()).hexdigest()
SEED = '''import json
from pathlib import Path
import sys
import time

sys.dont_write_bytecode = True
sys.path.insert(0, sys.argv[1])
from updater.deploy_corpus_result import ReleaseResult
from updater.deploy_io import command
from updater.deploy_result import Result
from updater.deploy_secrets_state import SecretsState
from updater.deploy_state import State
from updater.deploy_store import Candidate, Paths, Store
from updater.deploy_vault import names
from updater.deploy_verify import policy

value = json.loads(sys.argv[2])
paths = Paths(Path('/'))
rules = policy(paths.policy)
active = Candidate.read(Path(value['artifact']), rules, command)
store = Store(paths, rules, command)
store.retain(active)
unpacked = store.unpack(active)
state = State.bootstrap(paths.state / 'state.json', active.hash, value['sequence'], 12,
                        active.manifest['host_bundle']['sha256'], release_floor=value['floor'])
state.accept('image', value['failed'], value['sequence'] + 3)
state.mark_failed(value['failed'])
state.data['journal'] = dict(target=value['failed'], previous=active.hash, baseline=12, restart_postgres=True,
                             status='rolled_back', step='complete', authorization=None)
state.save()
secrets = SecretsState(paths.state / 'secrets-state.json')
secrets.data['versions'] = {name: value['versions'][name] for name in names() if name in value['versions']}
secrets.data['last_success_at'] = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
secrets.save()
Result(paths.result, paths.log).write('rolled_back', 'noop', 'manifest already seen', value['failed'],
                                      dict(release='v0.1.98', sequence=value['sequence'] + 3))
Result(paths.result.with_name('secrets.json'), paths.log).write('current', 'secrets', **value['settled'])
ReleaseResult(paths, time.time).write('current', 'noop', 'corpus manifest already seen', '7' * 64,
                                      dict(rel='20261127_2', sequence=10), 'new')
ReleaseResult(paths, time.time, 'release-frameworks').write('current', 'noop', 'frameworks manifest already seen',
                                                            '9' * 64, dict(rel='20261204_3', sequence=1))
print(json.dumps(dict(names=sorted(secrets.data['versions']), bundle=str(unpacked))))
'''
RECORD = '''describe = deploy_io.describe


def recording(args, stderr, returncode):
    with open('/var/tmp/trachuan-stub/errors.jsonl', 'a') as log:
        log.write(json.dumps(dict(args=[str(arg) for arg in args], returncode=returncode,
                                  stderr=stderr.decode(errors='replace')[-4000:])) + '\\n')
    return describe(args, stderr, returncode)


deploy_io.describe = recording
'''
STARTS = '''
popen = subprocess.Popen


class Recorded(popen):
    def __init__(self, args, *rest, **options):
        if list(args[:1]) == ['bash'] and str(args[1]).endswith('/install.sh'):
            environ = os.environ if options.get('env') is None else options['env']
            with open('/var/tmp/trachuan-stub/starts.jsonl', 'a') as log:
                log.write(json.dumps(dict(variable=environ.get('TRACHUAN_DEPLOY_LOCK_FD'),
                                          pass_fds=list(options.get('pass_fds', ())))) + '\\n')
        super().__init__(args, *rest, **options)


subprocess.Popen = Recorded
'''
OLD_RUN = '''import json
import os
from pathlib import Path
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, sys.argv[1])
import subprocess
from updater import deploy_io, deploy_run
from updater.deploy_store import Paths
''' + RECORD + STARTS + '''
os.umask(int(os.environ['RUN_UMASK'], 8))
updater = deploy_run.Updater(Paths(Path('/')))
updater.phases = ('secrets', 'images')
sys.exit(updater.run())
'''
NEW_RUN = '''import json
import os
import runpy
import sys

sys.dont_write_bytecode = True
root = os.path.realpath('/usr/local/libexec/trachuan/updater')
sys.path.insert(0, os.path.dirname(root))
from updater import deploy_io, deploy_run
''' + RECORD + '''
initial = deploy_run.Updater.__init__


def limited(self, *args, **options):
    initial(self, *args, **options)
    self.phases = ('secrets', 'images')


deploy_run.Updater.__init__ = limited
sys.argv = [root + '/main.py', 'run']
runpy.run_path(root + '/main.py', run_name='__main__')
'''


def archive(source):
    data = io.BytesIO()
    with tarfile.open(fileobj=data, mode='w:gz') as output:
        for path in sorted(source.rglob('*')):
            if '__pycache__' not in path.parts:
                output.add(str(path), arcname='deploy/host/' + str(path.relative_to(source)), recursive=False)
    return data.getvalue()


def sha(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def provisioned(call):
    args = call['args']
    return (('-c', *args[args.index('-c') + 2:]) if '-c' in args else tuple(args[-3:])), call['stdin']


class ReleasedActivationPlanTest(unittest.TestCase):
    def test_every_pin_declares_the_outcome_of_the_early_policy_step(self):
        self.assertEqual(sorted(EARLY), sorted(path.name for path in PINS))
        self.assertTrue(set(EARLY.values()) <= {'refused', 'published'})


@unittest.skipUnless(MARKED, 'runs only in a disposable root marked TRACHUAN_DISPOSABLE_HOST=1')
class ReleasedActivationTest(unittest.TestCase):
    maxDiff = None

    def prepare(self, release):
        self.assertTrue(sys.platform.startswith('linux'), 'the disposable root must be Linux')
        self.assertEqual(os.geteuid(), 0, 'the disposable root test runs as root')
        self.assertEqual(platform.machine(), 'aarch64', 'the disposable root must be arm64 like the production host')
        self.assertEqual([tool for tool in NEEDED if shutil.which(tool) is None], [], 'missing host programs')
        self.assertRaises(KeyError, pwd.getpwnam, 'trachuan')
        self.assertTrue(borrowing_permitted(), 'pidfd_getfd from a child to its parent is refused; add CAP_SYS_PTRACE')
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = Path(temporary.name)
        self.release, self.sequence = release, SEQUENCES[release.name]
        self.floor = release_floor(release / 'deploy-policy.json')
        self.digests = host.install_stubs()
        host.prepare_platform()
        policy = json.loads((release / 'deploy-policy.json').read_text())
        repository = policy['repositories'][0]
        self.images = {name: image + '@sha256:' + hashlib.sha256(name.encode()).hexdigest()
                       for name, image in policy['images'][repository].items()}
        self.upstream = {'caddy': policy['upstream']['caddy'] + '@sha256:' + '3' * 64}
        old = {key: value.split('@')[0] + '@sha256:' + hashlib.sha256(b'old ' + key.encode()).hexdigest()
               for key, value in dict(self.images, **self.upstream).items()}
        self.install_released({key.upper() + '_IMAGE': value for key, value in old.items()})
        active, _ = self.build_artifact('active', release, repository, release.name, self.sequence,
                                        {key: old[key] for key in self.images}, {'caddy': old['caddy']})
        self.artifact, self.manifest = self.build_artifact('artifact', host.HOST, repository, TARGET_RELEASE,
                                                           self.sequence + 4, self.images, self.upstream)
        values = {name: [index + 3, 'owner@example.test' if name == 'server_admin_owner_email' else secrets.token_hex(20)]
                  for index, name in enumerate(sorted({*names(), *TELEGRAM}))}
        self.later = {name: values[name] for name in ABSENT}
        self.vault = {name: value for name, value in values.items() if name not in ABSENT}
        seeded = subprocess.run([sys.executable, '-I', '-c', SEED, str(self.release),
                                 json.dumps(dict(artifact=str(active), failed=FAILED, sequence=self.sequence, floor=self.floor,
                                                 versions={name: value[0] for name, value in self.vault.items()},
                                                 settled=self.settled()))],
                                env=self.environ(), check=True, capture_output=True, text=True)
        seeded = json.loads(seeded.stdout)
        self.released_names = seeded['names']
        self.reinstall(Path(seeded['bundle']))
        host.running(host.RUNNING)
        existing = {name: self.vault[name][1] for name in self.released_names}
        for password, role, database, target in (('auth_db_password', 'auth_owner', 'auth', 'server_auth_database_url'),
                                                  ('corpus_reader_password', 'corpus_reader', '{database}',
                                                   'server_corpus_database_url')):
            existing[target] = ('postgres://' + role + ':' + quote(existing[password], safe='') + '@127.0.0.1:5432/' +
                                database + '?sslmode=disable')
        self.existing = existing
        host.serve(self.artifact, self.manifest, self.vault, self.existing, observed=HELD)

    def install_released(self, images):
        bundle = self.work / 'released'
        shutil.copytree(self.release, bundle)
        host.adapt(bundle, self.digests)
        (bundle / 'images.env').write_text(''.join(key + '=' + value + '\n' for key, value in sorted(images.items())))
        Path('/etc/trachuan').mkdir(mode=0o755)
        host.place('/etc/trachuan/deploy-mode', b'activate\n')
        result = subprocess.run(['bash', str(bundle / 'install.sh'), str(bundle)], env=self.environ(), capture_output=True,
                                text=True, timeout=900, preexec_fn=lambda: os.umask(0o077))
        self.assertEqual([call for call in host.calls() if call['status'] == 97], [])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(Path('/etc/trachuan/deploy-policy.json').read_bytes(),
                         (self.release / 'deploy-policy.json').read_bytes())
        gated = (self.release / 'ingress-hold.py').exists()
        self.assertEqual(os.path.lexists('/usr/local/libexec/trachuan/ingress-hold.py'), gated)
        self.assertEqual('ExecCondition=' in Path(CADDY).read_text(), gated)
        for name in REPLACED:
            self.assertEqual(sha('/srv/trachuan/host/' + name), sha(self.release / name), name)

    def partitions(self):
        return (self.release / 'updater/deploy_secrets_partition.py').exists()

    def settled(self):
        if self.partitions():
            return dict(message=PRODUCTION_VAULT[2], unconfigured=PRODUCTION_VAULT[3])
        return dict(message='Vault secrets reconciled')

    def reinstall(self, bundle):
        self.assertEqual(sha(bundle / 'install.sh'), sha(self.work / 'released/install.sh'))
        result = subprocess.run(['bash', str(bundle / 'install.sh'), str(bundle)], env=self.environ(), capture_output=True,
                                text=True, timeout=900, preexec_fn=lambda: os.umask(0o077))
        self.assertEqual([call for call in host.calls() if call['status'] == 97], [])
        self.assertEqual(result.returncode, 0, result.stderr)

    def build_artifact(self, name, tree, repository, release, sequence, images, upstream):
        source = self.work / ('source' if name == 'artifact' else name + '-source')
        shutil.copytree(tree, source, ignore=shutil.ignore_patterns('__pycache__'))
        host.adapt(source, self.digests)
        artifact = self.work / name
        artifact.mkdir()
        data = archive(source)
        (artifact / 'host-bundle.tar.gz').write_bytes(data)
        (artifact / 'manifest.sigstore.json').write_bytes(b'{}')
        manifest = dict(kind='trachuan.image-release', version=1, repository=repository, commit='5' * 40,
                        ref='refs/tags/' + release, release=release, sequence=sequence, target='production',
                        images=images, upstream=upstream, corpus_release=None, rollback_target=None,
                        host_bundle=dict(sha256=hashlib.sha256(data).hexdigest(), size=len(data)))
        raw = json.dumps(manifest, sort_keys=True, separators=(',', ':')).encode()
        (artifact / 'manifest.json').write_bytes(raw)
        manifest['hash'] = hashlib.sha256(raw).hexdigest()
        return artifact, manifest

    def environ(self):
        return dict(PATH='/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin', HOME='/root', USER='root', LOGNAME='root',
                    SHELL='/bin/sh', LANG='C.UTF-8', INVOCATION_ID=secrets.token_hex(16),
                    RUN_UMASK=os.environ.get('RUN_UMASK', '0077'))

    def run_driver(self, program, *args):
        kinds = ('calls', 'conditions', 'unmatched', 'errors', 'vault', 'starts', 'runtime')
        for kind in kinds:
            (host.STUBS / (kind + '.jsonl')).write_text('')
        result = subprocess.run([sys.executable, '-I', '-c', program, *args], env=self.environ(), capture_output=True,
                                text=True, timeout=900)
        return result, {kind: host.calls(kind) for kind in kinds}

    def report(self, name, value):
        target = os.environ.get('TRACHUAN_ACTIVATION_REPORT')
        if target:
            Path(target).mkdir(parents=True, exist_ok=True)
            (Path(target) / (name + '.json')).write_text(json.dumps(value, indent=1, sort_keys=True, default=str))

    def result(self, name='result'):
        return json.loads(Path('/srv/trachuan/state/deploy/' + name + '.json').read_text())

    def early_policy(self):
        target = self.work / 'policy-target'
        target.mkdir()
        shutil.copy('/etc/trachuan/deploy-policy.json', target / 'deploy-policy.json')
        source = self.work / 'source'
        return subprocess.run(['python3', '-I', str(source / 'updater/publish.py'), 'policy-early',
                               str(source / 'deploy-policy.json'), str(target / 'deploy-policy.json')],
                              capture_output=True, text=True), (target / 'deploy-policy.json').read_bytes()

    def test_the_named_previous_release_is_pinned(self):
        self.assertIn(SELECTED, [path.name for path in PINS])

    def activates_the_current_bundle_and_the_new_updater_settles(self):
        early, kept = self.early_policy()
        refused = EARLY[self.release.name] == 'refused'
        self.assertEqual((early.returncode, early.stderr, kept), (0, REFUSED if refused else '', (
            (self.release if refused else host.HOST) / 'deploy-policy.json').read_bytes()))
        before = host.snapshot()
        result, seen = self.run_driver(OLD_RUN, str(self.release))
        after = host.snapshot()
        outcome = self.result()
        self.report('old-run', dict(returncode=result.returncode, stderr=result.stderr, result=outcome, **seen))
        self.report('snapshot', dict(before=before[0], after=after[0], acl=after[1]))
        self.assertEqual((result.returncode, outcome['status'], outcome['message']), (0, 'ok', 'release activated'),
                         (result.stderr, outcome, seen['errors']))
        [start] = seen['starts']
        [mounted] = [call['lock'] for call in seen['calls'] if call['command'] == 'mountpoint']
        if passes_lock_fd(self.release):
            self.assertEqual((start['pass_fds'], mounted), ([int(start['variable'])], start['variable']))
        else:
            self.assertEqual(start, dict(variable=None, pass_fds=[]))
            self.assertRegex(mounted, '^[1-9][0-9]*$')
        state = json.loads(Path('/var/lib/trachuan-deploy/state.json').read_text())
        self.assertEqual((state['active'], state['journal']['status'], state['installed_bundle']),
                         (self.manifest['hash'], 'activated', self.manifest['host_bundle']['sha256']))
        floor = max(self.floor, release_floor())
        self.assertEqual((state['release_floor'], outcome['release_floor']), (floor, floor))
        self.assertEqual(Path('/etc/trachuan/deploy-policy.json').read_bytes(), (host.HOST / 'deploy-policy.json').read_bytes())
        self.assertEqual([call for call in seen['calls'] if call['status'] == 97], [])
        self.assertEqual(seen['unmatched'], [])
        self.assertIn('ExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy', Path(CADDY).read_text())
        for name in REPLACED:
            self.assertEqual(sha('/srv/trachuan/host/' + name), sha(host.HOST / name), name)
        self.assertEqual([(row['unit'], row['command'], row['uid'], row['status']) for row in seen['conditions']],
                         [('trachuan-caddy.service', '/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy',
                           pwd.getpwnam('trachuan').pw_uid, 0)])
        provisions = [call for call in seen['calls'] if call['command'] == 'podman' and 'bash' in call['args']]
        runtime = {(('-c', 'provision-auth-runtime', 'hba', 'check'), sha(LIBEXEC + 'admin-portal-pg_hba.conf')),
                   (('-c', 'provision-auth-runtime', 'disable'), None)}
        self.assertEqual({provisioned(call) for call in provisions},
                         {(('-s', '--', '--no-auth-tables'), sha('/srv/trachuan/host/provision-activator.sh')),
                          *(runtime if (self.release / 'provision-auth-runtime.sh').exists() else ())})
        self.assertEqual(sha('/srv/trachuan/host/provision-activator.sh'), sha(self.release / 'provision-activator.sh'))
        if (self.release / 'provision-auth-runtime.sh').exists():
            self.assertEqual(seen['runtime'], [
                dict(command=['hba', 'check'], answer='provision-auth-runtime: hba installed', observed=HELD),
                dict(command=['disable'], answer='provision-auth-runtime: disable ok', observed=HELD)])
            self.assertEqual((host.STUBS / 'pg_hba.conf').read_bytes(), Path(LIBEXEC + 'admin-portal-pg_hba.conf').read_bytes())
            self.assertMigrationOrder(seen['calls'])
        else:
            self.assertEqual(seen['runtime'], [])
            self.assertEqual((host.STUBS / 'pg_hba.conf').read_bytes(), host.IMAGE_HBA)
        order = [(call['command'], call['args'][:3]) for call in seen['calls']
                 if call['command'] in ('systemctl', 'curl') and call['uid'] != 0 or call['command'] == 'curl']
        self.assertIn(('systemctl', ['--user', 'restart', 'trachuan-postgres.service']), order)
        self.assertEqual(order[-3:], [('curl', ['--silent', '--show-error', '--fail']),
                                      ('systemctl', ['--user', 'start', 'trachuan-caddy.service']),
                                      ('curl', ['--silent', '--show-error', '--fail'])])
        election = json.loads(Path('/run/trachuan-ingress/election.json').read_text())
        capability = json.loads(Path('/srv/trachuan/state/ingress-capability.json').read_text())
        self.assertEqual((election['mode'], capability['mode']), ('legacy', 'legacy'))
        for hold in ('deploy-hold', 'restore-hold', 'holds/restore-hold'):
            self.assertFalse(os.path.lexists('/srv/trachuan/state/' + hold), hold)
        for user, path, test in host.READERS:
            with self.subTest(user=user, path=path):
                self.assertTrue(host.readable(user, path, test))

        partitioned = self.partitions()
        self.assertEqual(sorted({row['name'] for row in seen['vault'] if row['found']}), sorted(self.released_names))
        self.assertEqual(sorted({row['name'] for row in seen['vault'] if not row['found']}),
                         sorted(PROBED if partitioned else ()))
        public = self.podman_secrets()
        stored = Path('/srv/trachuan/state/deploy/secrets.json')
        earlier = dict(self.result('secrets'), last_success_at=time.strftime('%Y-%m-%dT%H:%M:%SZ',
                                                                             time.gmtime(time.time() - 600)))
        first = self.result('secrets') if partitioned else None
        if not partitioned:
            stored.write_text(json.dumps(earlier))
        for label, age, found in (('first', None, None if partitioned else []), ('second', None, None),
                                  ('hourly', 7200, self.released_names)):
            with self.subTest(run=label):
                if age is not None:
                    self.age(age)
                result, seen = self.new_run(label)
                private = self.result('secrets')
                self.assertEqual((result.returncode, self.result()['status'], self.result()['message']),
                                 (0, 'current', 'manifest already seen'), (result.stderr, seen['errors']))
                self.assertEqual((private['status'], private.get('kind'), private['message'], private.get('unconfigured')),
                                 PRODUCTION_VAULT, private)
                if found is None:
                    self.assertEqual((seen['vault'], private), ([], first))
                else:
                    self.assertEqual(sorted(row['name'] for row in seen['vault'] if row['found']), sorted(found))
                    self.assertEqual(sorted(row['name'] for row in seen['vault'] if not row['found']), sorted(PROBED))
                    self.assertEqual(len(seen['vault']), len(found) + len(PROBED))
                public_stamp = json.loads(Path('/var/lib/trachuan-deploy/secrets-state.json').read_text())['last_success_at']
                self.assertEqual(private['last_success_at'], public_stamp)
                self.assertNotEqual(private['last_success_at'], earlier['last_success_at'])
                first = private
                checks = [call for call in seen['calls'] if call['args'][:1] == ['exec'] and call['stdin'] == ROLE_CHECK]
                self.assertEqual(len(checks), 0 if found is None else 1)
                self.assertEqual([call for call in seen['calls'] if call not in checks and (
                    call['command'] == 'curl' or call['args'][:1] == ['exec'] or 'caddy' in ' '.join(call['args'])
                    or 'trachuan-cloudflared' in ' '.join(call['args']))], [])
                self.assertEqual(self.podman_secrets(), public)
                self.assertEqual(seen['unmatched'], [])
                self.assertEqual(sorted(os.listdir('/srv/trachuan/state/holds')), [])
                self.assertEqual([path for path in PRIVATE_FILES if os.path.lexists(path)], [])
                metrics = self.metrics()
                self.assertEqual((metrics[('secrets_failed', None)], metrics[('secrets_unconfigured', 'portal')],
                                  metrics[('secrets_unconfigured', 'connector')]), (0, 1, 1))

        held = subprocess.run(['/usr/local/libexec/trachuan/trachuan-deploy', 'hold', 'set', 'operator'], env=self.environ(),
                              capture_output=True, text=True, timeout=300)
        self.assertEqual(held.returncode, 0, held.stderr)
        self.assertEqual(sorted(os.listdir('/srv/trachuan/state/holds')), ['operator-hold'])
        self.assertTrue(os.path.exists('/srv/trachuan/state/admin-hold'))
        vault = dict(self.vault, **{name: value for name, value in self.later.items() if name != 'auth_runtime_db_password'})
        (host.STUBS / 'vault.json').write_text(json.dumps(vault))
        self.age(7200)
        result, seen = self.new_run('completed')
        self.assertEqual((result.returncode, self.result()['status']), (0, 'current'), (result.stderr, seen['errors']))
        private = self.result('secrets')
        self.assertEqual((private['status'], private.get('kind'), private['message'], private.get('unconfigured')),
                         ('failed', 'private', 'portal: provisioning: ReconcileError', []))
        self.assertEqual(sorted(os.listdir('/srv/trachuan/state/holds')), ['operator-hold', 'portal-secret-hold'])
        streamed = [call for call in seen['calls'] if call['args'][:1] == ['exec']]
        self.assertTrue(any('provision-admin-portal' in ' '.join(call['args']) for call in streamed), streamed)
        self.assertEqual(sorted(set(self.podman_secrets()) - set(public)),
                         ['auth_admin_portal_db_password', 'cloudflared_tunnel_token', 'server_admin_owner_email'])
        self.assertEqual([path for path in PRIVATE_FILES if os.path.lexists(path)], list(PRIVATE_FILES))

    def assertMigrationOrder(self, calls):
        def index(match):
            found = [number for number, call in enumerate(calls) if match(call)]
            self.assertEqual(len(found), 1, found)
            return found[0]

        services = index(lambda call: call['command'] == 'systemctl' and call['args'] == STOPPED)
        proved = [number for number, call in enumerate(calls[:services]) if call['command'] == 'busctl'
                  and call['args'][4].endswith('/trachuan_2dcaddy_2eservice') and call['args'][5:] == [
                      'org.freedesktop.systemd1.Service', 'MainPID']]
        self.assertNotEqual(proved, [])
        steps = [proved[-1], services,
                 index(lambda call: call['args'] == ['--user', 'restart', 'trachuan-postgres.service']),
                 index(lambda call: provisioned(call)[0] == ('-c', 'provision-auth-runtime', 'hba', 'check')),
                 index(lambda call: call['args'] == ['--user', 'start', 'trachuan-migrate.service']),
                 index(lambda call: provisioned(call)[0] == ('-c', 'provision-auth-runtime', 'disable'))]
        self.assertEqual(steps, sorted(steps))

    def age(self, seconds):
        path = Path('/var/lib/trachuan-deploy/secrets-state.json')
        data = json.loads(path.read_text())
        data['last_success_at'] = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time() - seconds))
        path.write_text(json.dumps(data, sort_keys=True, separators=(',', ':')) + '\n')

    def metrics(self):
        spec = importlib.util.spec_from_file_location('installed_publisher', '/usr/local/libexec/trachuan/publish-metrics.py')
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        collected = module.collect('disposable', datetime.now(timezone.utc))
        return {(name, dimensions.get('scope')): value for name, value, dimensions in collected}

    def podman_secrets(self):
        return json.loads((host.STUBS / 'secrets.json').read_text())

    def new_run(self, label):
        result, seen = self.run_driver(NEW_RUN)
        self.report('new-run-' + label, dict(returncode=result.returncode, stderr=result.stderr, result=self.result(),
                                             secrets=self.result('secrets'), state=sorted(os.listdir('/var/lib/trachuan-deploy')),
                                             holds=sorted(os.listdir('/srv/trachuan/state/holds')), **seen))
        self.assertEqual([call for call in seen['calls'] if call['status'] == 97], [])
        return result, seen


def previous(tag):
    @unittest.skipUnless(tag == SELECTED, tag + ' needs its own disposable root: set TRACHUAN_PREVIOUS_RELEASE=' + tag)
    def test(self):
        self.prepare(PINNED / tag)
        self.activates_the_current_bundle_and_the_new_updater_settles()
    return test


for pin in PINS:
    setattr(ReleasedActivationTest, 'test_the_' + pin.name.replace('.', '_') + '_updater_activates_the_current_bundle',
            previous(pin.name))


if __name__ == '__main__':
    unittest.main()
