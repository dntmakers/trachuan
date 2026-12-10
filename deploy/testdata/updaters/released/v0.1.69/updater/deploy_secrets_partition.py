import os

from .deploy_ingress_edges import ClosingBlocked
from .deploy_io import CommandError, interrupted, StopRequested
from .deploy_ready import Reopen
from .deploy_secret_scope import IngressClosed, URLS, declared
from .deploy_secrets_close import failure_code


PORTAL = ('auth_admin_portal_db_password', 'server_admin_owner_email')
CONNECTOR = ('cloudflared_tunnel_token',)
SCOPES = (('portal', PORTAL), ('connector', CONNECTOR))
ABSENT = 'NotAuthorizedOrNotFound'
ROLE = ("SELECT pg_catalog.count(*) FROM pg_catalog.pg_roles "
        "WHERE rolname OPERATOR(pg_catalog.=) 'auth_admin_portal';\n")


class Unproved(Exception):
    def __init__(self, cause):
        super().__init__(str(cause))
        self.cause = cause


class TraceUnknown(Exception):
    pass


class ConnectorFailed(Exception):
    def __init__(self, cause):
        super().__init__(str(cause))
        self.cause = cause


def present(path):
    try:
        os.lstat(path)
    except FileNotFoundError:
        return False
    except OSError:
        return True
    return True


def held_names(wanted):
    return sorted(set(wanted).union(*(URLS.get(name, ()) for name in wanted)))


def consumes(units, scope, wanted):
    targets = set(held_names(wanted))
    for name, read in units:
        if not name.endswith('.container'):
            continue
        if scope == 'connector' and name == 'trachuan-cloudflared.container':
            return True
        try:
            text = read().decode('utf-8')
        except (OSError, ValueError):
            return True
        if targets.intersection(declared(text)):
            return True
    return False


def declares(directory, scope, wanted):
    try:
        entries = sorted(os.listdir(directory))
    except FileNotFoundError:
        return False
    except OSError:
        return True
    return consumes(((entry, (directory / entry).read_bytes) for entry in entries), scope, wanted)


def claim(host, files, reconciled=()):
    units = []
    for path, data in sorted(files.items()):
        if path.startswith('quadlet/') and path.count('/') == 1 and path.endswith('.container'):
            try:
                data.decode('utf-8')
            except UnicodeDecodeError as error:
                raise ValueError('invalid candidate unit') from error
            units.append((path[len('quadlet/'):], lambda data=data: data))
    for scope, names in SCOPES:
        if scope not in reconciled and consumes(units, scope, names):
            host.holds().set_private(scope + '-secret', lambda: None)


def configured(paths):
    return {scope for scope, _ in SCOPES if present(paths.state / (scope + '-secrets-state.json'))}


def claim_bootstrap(host, files):
    claim(host, files, configured(host.paths))


def traced(paths, scope, wanted):
    return (present(paths.state / (scope + '-secrets-state.json'))
            or present(paths.holds_state / 'holds' / (scope + '-secret-hold'))
            or any(declares(directory, scope, wanted) for directory in (paths.quadlet, paths.host / 'quadlet')))


def held(secrets, scope, wanted):
    try:
        if any(secrets.exists(name) for name in held_names(wanted)):
            return True
    except Exception as error:
        if interrupted(error):
            raise
        raise TraceUnknown('trace check failed: Podman secrets') from error
    if scope != 'portal':
        return False
    try:
        answer = secrets.host.psql('postgres', ROLE).strip()
    except Exception as error:
        if interrupted(error):
            raise
        raise TraceUnknown('trace check failed: PostgreSQL role') from error
    if answer not in (b'0', b'1'):
        raise TraceUnknown('trace check failed: PostgreSQL role')
    return answer == b'1'


def absent(answer):
    return isinstance(answer, CommandError) and answer.code == ABSENT and not interrupted(answer)


def probe(secrets, wanted):
    answers = {}
    for name in wanted:
        try:
            answers[name] = secrets.fetch(name)
        except Exception as error:
            if interrupted(error):
                raise Unproved(error) from error
            answers[name] = error
            if not absent(error):
                break
    return answers


def classify(secrets, scope, wanted, probing):
    if traced(secrets.host.paths, scope, wanted):
        return True, None
    if not probing:
        return False, None
    answers = probe(secrets, wanted)
    failed = [name for name in wanted if isinstance(answers.get(name), Exception)]
    if not failed:
        return True, answers
    unset = len(failed) == len(wanted) and all(absent(answers[name]) for name in failed)
    try:
        trace = held(secrets, scope, wanted)
    except Exception as error:
        if unset or interrupted(error):
            raise Unproved(error) from error
        trace = False
    secrets.name = failed[0]
    if trace:
        raise answers[failed[0]]
    if unset:
        return False, None
    raise Unproved(answers[failed[0]])


def scopes(secrets):
    failures = []
    secrets.connector_failed = False
    for scope, names, method in (('portal', PORTAL, secrets.portal), ('connector', CONNECTOR, secrets.connector)):
        wanted = [name for name in secrets.rules['secrets'] if name in names]
        if not wanted or (scope == 'connector' and secrets.connector_failed):
            continue
        secrets.name, secrets.provisioning = 'state', False
        try:
            configured, bundles = classify(secrets, scope, wanted, secrets.probing)
            if not configured:
                secrets.unconfigured.append(scope)
                continue
            method(wanted, bundles)
            secrets.reconciled.add(scope)
        except Unproved as failure:
            cause = failure.cause
            if interrupted(cause):
                raise cause
            failures.append(scope + ': ' + (str(cause) if isinstance(cause, TraceUnknown) else secrets.failure_text(cause)))
        except ConnectorFailed as failure:
            if interrupted(failure.cause):
                raise failure.cause
            secrets.reconciled.add(scope)
            secrets.connector_failed = True
            failures.append('connector: connector: ' + failure_code(failure.cause))
        except IngressClosed as error:
            secrets.withheld = Reopen('withheld', str(error), None)
        except ClosingBlocked:
            raise
        except (OSError, ValueError, TypeError, CommandError, InterruptedError, StopRequested) as error:
            failures.append(engaged_failure(secrets, scope, wanted, error))
    return '; '.join(failures)


def engaged_failure(secrets, scope, wanted, error):
    public, engaged = secrets.partition_state(scope, wanted)
    late = secrets.engage(scope) if engaged else None
    if public:
        secrets.failed = True
        try:
            secrets.closing_after(scope + ': ' + secrets.failure_text(error), secrets.secure_ingress, wanted)
        except ClosingBlocked:
            if late is not None or interrupted(error):
                raise late or error
            raise
    if late is not None or interrupted(error):
        raise late or error
    return scope + ': ' + secrets.failure_text(error)
