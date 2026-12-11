import base64
import re
from urllib.parse import quote

from .deploy_io import CommandError, trusted_input
from .deploy_secret_scope import declared
from .deploy_secrets_runtime import password_form


SCRIPT = 'provision-auth-runtime.sh'
SQL = 'provision-auth-runtime.sql'
GRANTS = 'auth-runtime-grants.sql'
HBA = 'admin-portal-pg_hba.conf'
INPUTS = (SCRIPT, SQL, GRANTS, HBA)
OWNER_URL, OWNER_PASSWORD, OWNER_ROLE = 'auth_owner_database_url', 'auth_db_password', 'auth_owner'
RUNTIME_URL, RUNTIME_PASSWORD, RUNTIME_ROLE = 'auth_runtime_database_url', 'auth_runtime_db_password', 'auth_runtime'
SCRAM_ONLY = ('--env', 'PGREQUIREAUTH=scram-sha-256')
PREFIX = b'provision-auth-runtime: '
SAFE = re.compile(r'provision-auth-runtime: (configuration file error|reload not confirmed)')
REASONS = {'configuration file error': 'PostgreSQL configuration file error blocks the HBA reload',
           'reload not confirmed': 'HBA reload not confirmed'}
GRANT_OPTIONS = ('-c search_path=pg_catalog -c statement_timeout=30s -c lock_timeout=5s '
                 '-c idle_in_transaction_session_timeout=30s -c client_connection_check_interval=2s')


def consumes(paths, url):
    return any(url in declared(path.read_text()) for path in sorted(paths.quadlet.glob('*.container')))


def url_secret(role, password):
    return ('postgres://' + role + ':' + quote(password.decode('utf-8'), safe='') +
            '@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256').encode()


def present(host, name):
    try:
        host.user('podman', 'secret', 'exists', name, timeout=30)
    except CommandError as error:
        if error.returncode != 1:
            raise
        return False
    return True


def write_url(host, name, role, source):
    value = url_secret(role, password_form(host.secret_value(source)))
    if present(host, name) and host.secret_value(name) == value:
        return
    host.user('podman', 'secret', 'create', '--replace', name, '-', input=value, timeout=60)


def script(host, inputs, *arguments, data=b''):
    try:
        output = host.user('podman', 'exec', '-i', *SCRAM_ONLY, 'trachuan-postgres', '/usr/local/bin/postgres-admin.sh',
                           'bash', '-c', inputs[SCRIPT].decode('utf-8'), 'provision-auth-runtime', *arguments,
                           input=data, timeout=300, stdout_limit=4096, safe=SAFE)
    except CommandError as error:
        if error.returncode == 75:
            raise CommandError('operator hold required', returncode=75, code='OperatorHoldRequired') from error
        if error.safe in REASONS:
            raise ValueError(REASONS[error.safe]) from None
        raise
    if not output.startswith(PREFIX) or output.count(b'\n') != 1 or not output.endswith(b'\n'):
        raise ValueError('runtime provisioning not confirmed')
    return output[len(PREFIX):-1].decode('ascii', 'replace')


def confirm(found, *allowed):
    if found not in allowed:
        raise ValueError('runtime provisioning not confirmed')
    return found


def grants(host, inputs, mode):
    from .deploy_host import CLIENT_TAG, secret_arguments
    options = (GRANT_OPTIONS + ' -c trachuan.grants_mode=' + mode + ' -c trachuan.grants_drift=off' +
               (' -c default_transaction_read_only=on' if mode == 'check' else ''))
    arguments = secret_arguments(OWNER_PASSWORD, 'timeout', '--signal=TERM', '--kill-after=2s', '60s', 'env',
                                 'PGCONNECT_TIMEOUT=5', 'PGAPPNAME=' + CLIENT_TAG, 'PGOPTIONS=' + options, 'psql',
                                 '--no-password', '-XqAt', '-h', '127.0.0.1', '-U', OWNER_ROLE, '-v', 'ON_ERROR_STOP=1',
                                 '-d', 'auth')
    return host.owner_client(arguments, input=inputs[GRANTS], stdout_limit=4096, timeout=90)


def read(host):
    return {name: trusted_input(host.paths, name) for name in INPUTS}


def migrate_unit(host):
    host.provision_activator()
    host.systemctl('start', 'queryembed')
    host.systemctl('start', 'migrate')
    result = host.user('systemctl', '--user', 'show', '--property=Result', '--value', 'trachuan-migrate.service')
    if result.strip() != b'success':
        raise ValueError('auth migration failed')


def migrate(host, report=lambda step: None):
    inputs = read(host)
    owned, runtime = consumes(host.paths, OWNER_URL), consumes(host.paths, RUNTIME_URL)
    report(confirm(script(host, inputs, 'hba', 'allow' if host.operator_held() else 'check', data=inputs[HBA]),
                   'hba installed', 'hba reloaded'))
    if owned:
        write_url(host, OWNER_URL, OWNER_ROLE, OWNER_PASSWORD)
        report('owner url')
    migrate_unit(host)
    report('migrate')
    if not runtime:
        confirm(script(host, inputs, 'disable'), 'disable ok')
        report('disable')
        return
    line = base64.b64encode(password_form(host.secret_value(RUNTIME_PASSWORD))) + b'\n'
    confirm(script(host, inputs, 'role', data=line + inputs[SQL]), 'role ok')
    report('role')
    state = grants(host, inputs, 'check')
    if state != 'current':
        confirm(state, 'drift')
        confirm(grants(host, inputs, 'apply'), 'applied')
    report('grants')
    confirm(script(host, inputs, 'login', data=line), 'login ok')
    report('login')
    write_url(host, RUNTIME_URL, RUNTIME_ROLE, RUNTIME_PASSWORD)
    report('runtime url')
