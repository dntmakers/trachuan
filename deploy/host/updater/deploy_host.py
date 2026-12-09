import os
import re

from . import deploy_corpus_sql, deploy_frameworks_sql, deploy_host_admin
from .deploy_corpus_sql import (AUTH_ACTIVE_DATABASE, AUTH_SCHEMA_VERSION, CATALOG_PATH, LOCK_OPTIONS, PREWARM,
                                PREWARM_SKIPPED, SCHEMA_PATH, database_owner)
from .deploy_host_holds import HostHolds, hold_canonical_absent
from .deploy_ingress_deploy_lock import ENV as LOCK_ENV
from .deploy_ingress_edges import EDGES, edge_started, begin_close, hold_failure, note_hold_close, prove_stopped, run_closers
from .deploy_ingress_files import Missing
from .deploy_io import atomic, command, CommandError, decode, interrupted, JSON_LIMIT
from .deploy_result import Result
from .deploy_roles import AUTH_OWNER, Roles
from .deploy_secrets_work import sealed
from .deploy_transfer import program
from .deploy_user import UserCommand
from .deploy_verify import pull_image


AUTH_OUTPUT_LIMIT = 4096
AUTH_CLIENT_SECONDS = 30
AUTH_OPTIONS = (SCHEMA_PATH + ' -c statement_timeout=10s -c lock_timeout=5s '
                '-c idle_in_transaction_session_timeout=10s -c client_connection_check_interval=2s')
RELEASE_OUTPUT_LIMIT = 4 * 1024 * 1024
RELEASE_CLIENT_SECONDS = 60
SCRAM_ONLY = ('--env', 'PGREQUIREAUTH=scram-sha-256')
SUPERUSER_SHARED = ('postgres',)
CLIENT_TAG = 'trachuan-updater'
LOCK_TAG = 'trachuan-updater-lock'
OWNER_CLIENTS = ("FROM pg_catalog.pg_stat_activity a WHERE a.usename='" + AUTH_OWNER.name + "' AND a.datname='auth' "
                 "AND a.application_name='" + CLIENT_TAG + "' AND a.pid <> pg_catalog.pg_backend_pid()")
END_OWNER_CLIENTS = ('SELECT pg_catalog.count(pg_catalog.pg_terminate_backend(a.pid,5000)) ' + OWNER_CLIENTS + ';\n'
                     'SELECT EXISTS(SELECT ' + OWNER_CLIENTS + ');\n')


def client_database(name, shared=SUPERUSER_SHARED):
    if name in shared:
        return name
    for check in (deploy_corpus_sql.database, deploy_frameworks_sql.database):
        try:
            check(name)
            return name
        except ValueError:
            pass
    raise ValueError('invalid database name')


def pins(manifest):
    images = dict(manifest['images'], **manifest['upstream'])
    return ''.join(name.upper() + '_IMAGE=' + image + '\n' for name, image in sorted(images.items())).encode()


def inspected_secret(raw):
    records = decode(raw, 'secret inspection')
    if (not isinstance(records, list) or len(records) != 1 or not isinstance(records[0], dict)
            or not isinstance(records[0].get('SecretData'), str)):
        raise ValueError('invalid Podman secret inspection')
    return records[0]['SecretData'].encode('utf-8')


def secret_arguments(secret, *args):
    return ['podman', 'exec', '-i', 'trachuan-postgres', 'sh', '-c',
            'set +x; set -eu; export PGPASSWORD PGREQUIREAUTH; PGREQUIREAUTH=scram-sha-256; '
            'PGPASSWORD=$(cat /run/secrets/' + secret + '); '
            '[ -n "$PGPASSWORD" ]; exec "$@"', 'sh', *args]


def restore_arguments(role, *args):
    return secret_arguments(role.secret, *args)


def restore_client(roles, kind, database, options=SCHEMA_PATH):
    return ('env', 'PGOPTIONS=' + options, 'psql', '--no-password', '-XqAt', '-h', '127.0.0.1',
            '-U', roles.restore(kind).name, '-v', 'ON_ERROR_STOP=1', '-d', roles.database(kind, database))


def lock_arguments(roles):
    role = roles.lock()
    tag = ('PGAPPNAME=' + LOCK_TAG,) if role == AUTH_OWNER else ()
    return secret_arguments(role.secret, 'env', *tag, 'PGOPTIONS=' + LOCK_OPTIONS, 'psql', '--no-password', '-XqAt',
                            '-h', '127.0.0.1', '-U', role.name, '-v', 'ON_ERROR_STOP=1', '-d', 'auth')


def auth_arguments(sql):
    return secret_arguments('auth_db_password', 'timeout', '--signal=TERM', '--kill-after=2s', '15s',
                            'env', 'PGCONNECT_TIMEOUT=5', 'PGAPPNAME=' + CLIENT_TAG, 'PGOPTIONS=' + AUTH_OPTIONS, 'psql',
                            '--no-password', '-XqAt', '-h', '127.0.0.1', '-U', 'auth_owner', '-v', 'ON_ERROR_STOP=1',
                            '-d', 'auth', '-c', sql)


def release_options(write):
    return (SCHEMA_PATH + ' -c statement_timeout=30s -c lock_timeout=5s -c idle_in_transaction_session_timeout=30s '
            '-c default_transaction_read_only=' + ('off' if write else 'on') +
            ' -c standard_conforming_strings=on -c client_encoding=UTF8 -c client_connection_check_interval=2s')


def release_arguments(write):
    return secret_arguments('auth_db_password', 'timeout', '--signal=TERM', '--kill-after=2s', '45s',
                            'env', 'PGCONNECT_TIMEOUT=5', 'PGAPPNAME=' + CLIENT_TAG, 'PGOPTIONS=' + release_options(write), 'psql',
                            '--no-password', '-XqAt', '-h', '127.0.0.1', '-U', 'auth_owner',
                            '-v', 'ON_ERROR_STOP=1', '-d', 'auth')


class Host:
    def __init__(self, paths, runner=command, roles=None):
        self.paths, self.runner = paths, runner
        self.roles = Roles() if roles is None else roles
        self.unverified_ingress, self.proven = False, False
        self.edge_cancelled = False
        self.recorded = None
        self.last_close, self.closes, self.announce = None, 0, False
        self.deploy_lock_fd = None
        self.installed_candidate = None

    def user(self, *args, **kwargs):
        return self.runner(UserCommand(args[0], args[1:]), **kwargs)

    def systemctl(self, action, *names):
        if action == 'start' and 'caddy' in names:
            edge_started(self)
        result = self.user('systemctl', '--user', action, *['trachuan-' + name + '.service' for name in names])
        if action == 'stop' and 'caddy' in names:
            self.unverified_ingress = False
        return result

    def cancel_edge(self):
        units = ('trachuan-caddy.service',) + (('trachuan-cloudflared.service',) if self.connector_rendered() else ())
        result = self.user('systemctl', '--user', 'stop', *units, timeout=10, cancel=True)
        self.edge_cancelled = True
        if not self.proven:
            prove_stopped(self)
        return result

    def hold_helper(self):
        return self.holds()

    def hold(self):
        mode, unwritten = self.recorded or begin_close(self)
        failure, covered = None, None
        if mode is not None:
            try:
                covered = self.hold_helper().set_hold('deploy')
            except BaseException as error:
                failure = error
        errors = [unwritten, failure]
        if failure is not None:
            errors += run_closers([lambda: hold_canonical_absent(self.paths)])
        stop = run_closers([lambda: prove_stopped(self)])[0]
        raised = hold_failure(self, errors, failure, mode, stop, unwritten)
        note_hold_close(self, failure, stop, mode, unwritten)
        if raised is not None:
            raise raised
        return covered

    def hold_for_interrupted_install(self):
        return deploy_host_admin.hold_for_interrupted_install(self)

    def stop_edges_for_interrupted_install(self):
        self.proven = False
        deploy_host_admin.stop_edges_for_interrupted_install(self)
        self.proven, self.unverified_ingress = True, False

    def clear_hold(self):
        try:
            self.hold_helper().clear_hold('deploy')
        except Missing:
            self.hold_helper().clear_canonical()

    def reconcile_holds(self, replay=None):
        try:
            self.hold_helper().reconcile(replay)
        except Missing:
            return

    def start_connector_if_clear(self):
        try:
            if self.connector_rendered() and self.holds().check() == 0:
                self.start_connector()
        except (OSError, ValueError, CommandError) as error:
            if interrupted(error):
                raise
            self.note('connector', 'connector start skipped or failed; public ingress continues')

    def holds(self):
        return HostHolds(self.paths)

    def connector_rendered(self):
        return any(os.path.lexists(directory / 'trachuan-cloudflared.container')
                   for directory in (self.paths.quadlet, self.paths.host / 'quadlet'))

    def connector_absent(self):
        try:
            self.user('podman', 'container', 'exists', 'trachuan-cloudflared', timeout=30)
        except CommandError as error:
            if error.returncode == 1:
                return
            raise
        raise ValueError('connector container present without unit')

    def verify_connector(self, candidate, held):
        return deploy_host_admin.verify_connector(self, candidate, held)

    def cancel_connector(self):
        self.user('systemctl', '--user', 'stop', 'trachuan-cloudflared.service', timeout=10, cancel=True)

    def stop_connector(self):
        self.user('systemctl', '--user', 'stop', 'trachuan-cloudflared.service', timeout=60)

    def start_connector(self):
        edge_started(self, caddy=False)
        self.user('systemctl', '--user', 'start', 'trachuan-cloudflared.service', timeout=120)
        state = self.user('systemctl', '--user', 'show', '--property=ActiveState', '--value',
                          'trachuan-cloudflared.service', timeout=30)
        if state.strip() != b'active':
            raise ValueError('connector did not start')

    def secret_value(self, name):
        raw = self.user('podman', 'secret', 'inspect', '--showsecret', name, timeout=30, stdout_limit=4 * 1024 * 1024)
        return sealed('invalid Podman secret inspection', inspected_secret, raw)

    def provision_admin_portal(self, allowed):
        return deploy_host_admin.provision_admin_portal(self, allowed)

    def operator_held(self):
        return self.holds().operator_held()

    def warning(self, step, message):
        Result(self.paths.result, self.paths.log).append(dict(level='warning', step=step, message=message))

    def note(self, step, message):
        try:
            self.warning(step, message)
        except OSError:
            pass

    def publish_user(self, path, data, mode=0o644):
        self.user('python3', '-I', '-c', program(), str(path), format(mode, '04o'), input=data)

    def psql(self, database, sql, options=CATALOG_PATH):
        return self.user('podman', 'exec', '-i', '--env', 'PGOPTIONS=' + options, *SCRAM_ONLY, 'trachuan-postgres',
                         '/usr/local/bin/postgres-admin.sh', 'psql', '-XqAt',
                         '-h', '127.0.0.1', '-U', 'postgres', '-d', client_database(database, SUPERUSER_SHARED),
                         '-v', 'ON_ERROR_STOP=1', input=sql.encode())

    def restore(self, kind, *args, **kwargs):
        return self.user(*restore_arguments(self.roles.restore(kind), *args), **kwargs)

    def restore_psql(self, kind, database, sql, options=SCHEMA_PATH):
        return self.restore(kind, *restore_client(self.roles, kind, database, options),
                            input=('SET standard_conforming_strings=on;\n' + sql).encode(),
                            stdout_limit=JSON_LIMIT).decode().strip()

    def owner_client(self, args, **kwargs):
        try:
            output = self.user(*args, **kwargs)
        except CommandError as error:
            if not interrupted(error):
                self.end_owner_clients()
            raise
        return output.decode().strip()

    def end_owner_clients(self):
        try:
            lines = self.psql('postgres', END_OWNER_CLIENTS).decode().splitlines()
        except (CommandError, UnicodeDecodeError) as error:
            if interrupted(error):
                raise
            lines = []
        if not lines or lines[-1] != 'f':
            self.note('auth', 'auth owner leftover backend not ended')

    def auth_psql(self, sql):
        return self.owner_client(auth_arguments(sql), stdout_limit=AUTH_OUTPUT_LIMIT, timeout=AUTH_CLIENT_SECONDS)

    def release_sql(self, sql, write=False):
        return self.owner_client(release_arguments(write), input=sql.encode(), stdout_limit=RELEASE_OUTPUT_LIMIT,
                                 timeout=RELEASE_CLIENT_SECONDS)

    def schema(self):
        raw = self.auth_psql(AUTH_SCHEMA_VERSION)
        if not re.fullmatch('[0-9]{1,19}', raw):
            raise ValueError('invalid auth schema version')
        return int(raw)

    def postgres_changed(self, candidate):
        wanted = candidate.files['quadlet/trachuan-postgres.container'].replace(
            b'@POSTGRES_IMAGE@', candidate.manifest['images']['postgres'].encode()).rstrip(b'\n') + b'\n'
        try:
            return self.paths.postgres_unit.read_bytes() != wanted
        except FileNotFoundError:
            return True

    def install(self, directory):
        options = {} if self.deploy_lock_fd is None else self._inherited_lock()
        self.runner(['bash', str(directory / 'install.sh'), str(directory)], timeout=900, **options)

    def install_closed(self, directory):
        if self.deploy_lock_fd is None:
            raise ValueError('closed install requires the inherited deploy lock')
        self.runner(['bash', str(directory / 'install-closed.sh'), str(directory)], timeout=900, **self._inherited_lock())

    def _inherited_lock(self):
        return dict(pass_fds=(self.deploy_lock_fd,), env={LOCK_ENV: str(self.deploy_lock_fd)})

    def configure(self, candidate):
        atomic(self.paths.host / 'images.env', pins(candidate.manifest), 0o644)
        for name in ('server.env', 'web.env'):
            atomic(self.paths.host / name, candidate.files[name], 0o644)
        self.user('bash', str(self.paths.host / 'render-units.sh'),
                  str(self.paths.host / 'images.env'), str(self.paths.quadlet), str(self.paths.user_units))
        self.user('systemctl', '--user', 'daemon-reload')

    def restart_postgres(self):
        self.systemctl('restart', 'postgres')
        self.user('podman', 'exec', *SCRAM_ONLY, 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh',
                  '/usr/local/bin/wait-postgres.sh', timeout=150)

    def restore_postgres(self, candidate):
        template = candidate.files['quadlet/trachuan-postgres.container']
        for line in template.decode().splitlines():
            if not line.startswith('Volume='):
                continue
            source = line.split('=', 1)[1].split(':', 1)[0]
            if source.startswith('/srv/trachuan/host/'):
                name = source[len('/srv/trachuan/host/'):]
            elif source == '/etc/pgbackrest/pgbackrest.conf':
                name = 'pgbackrest.conf'
            else:
                continue
            atomic(self.paths.root / source.lstrip('/'), candidate.files[name],
                   0o755 if name.endswith('.sh') else 0o644)
        image = candidate.manifest['images']['postgres']
        self.publish_user(self.paths.postgres_unit, template.replace(b'@POSTGRES_IMAGE@', image.encode()))
        self.user('systemctl', '--user', 'daemon-reload')
        pull_image(image, self.runner)
        self.restart_postgres()

    def postgres(self):
        self.restart_postgres()
        self.user('podman', 'exec', *SCRAM_ONLY, 'trachuan-postgres', 'pgbackrest', '--stanza=trachuan', 'check')
        database = self.auth_psql(AUTH_ACTIVE_DATABASE)
        deploy_corpus_sql.database(database)
        self.prewarm_active(database)

    def prewarm_active(self, database):
        role = self.roles.restore('law')
        if not self.provision_activator():
            return self.prewarm_skipped(role.name + ' not provisioned')
        if self.psql('postgres', database_owner(database)).decode().strip() != role.name:
            return self.prewarm_skipped('database not owned by ' + role.name)
        if self.restore_psql('law', database, PREWARM, CATALOG_PATH) == PREWARM_SKIPPED:
            self.prewarm_skipped('database has no pg_prewarm')

    def prewarm_skipped(self, reason):
        self.note('prewarm', 'active corpus prewarm skipped: ' + reason)

    def provision_activator(self):
        try:
            script = (self.paths.host / 'provision-activator.sh').read_bytes()
        except FileNotFoundError:
            return False
        available = True
        secrets = tuple('/run/secrets/' + role.secret for role in self.roles.restorers())
        for path in ('/usr/local/bin/postgres-admin.sh', *secrets):
            try:
                self.user('podman', 'exec', 'trachuan-postgres', 'test', '-r', path)
            except CommandError as error:
                if error.returncode != 1:
                    raise
                available = False
        if not available:
            return False
        self.user('podman', 'exec', '-i', *SCRAM_ONLY, 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh',
                  'bash', '-s', '--', '--no-auth-tables', input=script)
        return True

    def migrate(self):
        self.provision_activator()
        self.systemctl('start', 'queryembed')
        self.systemctl('start', 'migrate')
        result = self.user('systemctl', '--user', 'show', '--property=Result', '--value', 'trachuan-migrate.service')
        if result.strip() != b'success':
            raise ValueError('auth migration failed')

    def probe(self, edge=False):
        args = ['curl', '--silent', '--show-error', '--fail', '--output', '/dev/null',
                '--write-out', '%{http_code}', '--retry', '30', '--retry-all-errors',
                '--retry-delay', '1', '--retry-max-time', '90', '--max-time', '3']
        if edge:
            args += ['--resolve', 'trachuan.vn:443:127.0.0.1', 'https://trachuan.vn/']
        else:
            args += ['http://127.0.0.1:8080/readyz']
        if self.runner(args, timeout=120).strip() != b'200':
            raise ValueError('edge probe failed' if edge else 'readiness failed')
        if edge:
            self.unverified_ingress = False

    def confirm(self, candidate, caddy_held=False):
        return deploy_host_admin.confirm(self, candidate, caddy_held)
