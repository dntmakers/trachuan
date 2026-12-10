import sys

from .deploy_host import Host
from .deploy_host_runtime import OWNER_PASSWORD, RUNTIME_PASSWORD, RUNTIME_URL, consumes, present
from .deploy_ingress_deploy_lock import Busy as DeployBusy, deploy_lock
from .deploy_ingress_edges import hold_present
from .deploy_io import Busy, CommandError, Lock, command, interrupted
from .deploy_secrets_runtime import InvalidPassword, password_form


class Refused(ValueError):
    pass


def show(host, unit, name):
    return host.user('systemctl', '--user', 'show', '--property=' + name, '--value', 'trachuan-' + unit + '.service',
                     timeout=30).decode().strip()


def stopped(host, unit):
    if show(host, unit, 'LoadState') != 'not-found' and (
            show(host, unit, 'ActiveState') not in ('inactive', 'failed') or show(host, unit, 'MainPID') != '0'
            or show(host, unit, 'ControlPID') != '0'):
        return False
    try:
        host.user('podman', 'container', 'exists', 'trachuan-' + unit, timeout=30)
    except CommandError as error:
        if error.returncode == 1:
            return True
        raise
    return False


def require(host):
    units = ('caddy', 'server') + (('cloudflared',) if host.connector_rendered() else ())
    for unit in units:
        if not stopped(host, unit):
            raise Refused(unit + ' is not stopped')
    if (host.paths.state / 'state.json').exists() and not hold_present(host.paths):
        raise Refused('deploy hold is not present')


def check(host):
    names = (OWNER_PASSWORD,) + ((RUNTIME_PASSWORD,) if consumes(host.paths, RUNTIME_URL) else ())
    for name in names:
        if not present(host, name):
            raise Refused('secret missing: ' + name)
        try:
            password_form(host.secret_value(name))
        except InvalidPassword:
            raise Refused('secret invalid: ' + name) from None


def provision(host):
    require(host)
    check(host)
    print('used present Podman secrets')
    host.migrate(lambda step: print('logins: ' + step))
    print('logins: provisioned')


def run(paths, runner=command):
    try:
        with deploy_lock(paths) as fd, Lock(paths.backup_lock, create=False):
            host = Host(paths, runner)
            host.deploy_lock_fd = fd
            provision(host)
        return 0
    except (Busy, DeployBusy):
        print('deploy: logins provision failed: another deploy or backup is running', file=sys.stderr)
    except Refused as error:
        print('deploy: logins provision refused: ' + str(error), file=sys.stderr)
    except (OSError, ValueError, CommandError) as error:
        if interrupted(error):
            raise
        print('deploy: logins provision failed at ' + type(error).__name__, file=sys.stderr)
    return 1
