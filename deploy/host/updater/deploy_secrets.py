import base64
import os
import copy
from datetime import datetime, timezone
from pathlib import Path
import re
import time
from urllib.parse import quote

from .deploy_io import CommandError, interrupted, StopRequested
from .deploy_result import Result, ResultTooLarge
from .deploy_ready import Reopen, reopen_ingress
from .deploy_ingress_edges import ClosingBlocked, hold_maybe
from .deploy_secret_scope import IngressClosed, classify, closing, consumers, declared, partition_public, pending_names, public_pending
from .deploy_secrets_close import SecretsClosing, failure_code
from . import deploy_secrets_runtime
from .deploy_secrets_runtime import PASSWORDS, RUNTIME, password_form
from .deploy_secrets_state import raw_pending, SecretsState
from .deploy_secrets_work import connector_work, portal_work, public_work, sealed, settled, stored_failure


PORTAL = ('auth_admin_portal_db_password', 'server_admin_owner_email')
CONNECTOR = ('cloudflared_tunnel_token',)


def named(files):
    return sorted({name for path, data in files.items()
                   if path.startswith('quadlet/') and path.endswith('.container') and path.count('/') == 1
                   for name in declared(data.decode('utf-8'))})


def derived(name, value):
    dependency = {'auth_db_password': ('auth_owner', 'auth', 'server_auth_database_url'),
                  'auth_admin_portal_db_password': ('auth_admin_portal', 'auth', 'auth_admin_portal_database_url'),
                  'corpus_reader_password': ('corpus_reader', '{database}', 'server_corpus_database_url')}
    if name not in dependency:
        return {}
    role, database, target = dependency[name]
    password = quote(sealed('secret value is not UTF-8', value.decode, 'utf-8'), safe='')
    options = '?sslmode=disable' + ('&require_auth=scram-sha-256' if name == 'auth_admin_portal_db_password' else '')
    return {target: ('postgres://' + role + ':' + password + '@127.0.0.1:5432/' + database + options).encode()}


class ConnectorFailed(Exception):
    def __init__(self, cause):
        super().__init__(str(cause))
        self.cause = cause


class Secrets(SecretsClosing):
    def __init__(self, state, host, rules, clock=time.time):
        self.state, self.host, self.rules, self.clock = state, host, rules, clock
        try:
            self.storage = SecretsState(host.paths.state / 'secrets-state.json')
        except (OSError, ValueError):
            self.storage = None
        self.data = self.storage.data if self.storage else None
        self.failed = False
        self.reopen = None
        self.withheld = None
        self.prior = None
        self.changed = False
        self.provisioning = False
        self.connector_failed = False
        self.blocked = None
        self.reason = 'missing'
        self.name = 'vault'

    def due(self, force):
        last = self.data['last_success_at']
        return (force or bool(self.data['pending']) or self.private_pending() or hold_maybe(self.host.paths) or
                stored_failure(self.host.paths.result.with_name('secrets.json')) == 'withheld' or
                last is None or
                self.clock() - datetime.fromisoformat(last.replace('Z', '+00:00')).timestamp() >= 3600)

    def private_pending(self):
        return any(self.partition_pending(scope, names) for scope, names in (('portal', PORTAL), ('connector', CONNECTOR)))

    def partition_pending(self, scope, names):
        if not any(name in names for name in self.rules['secrets']):
            return False
        return (raw_pending(self.host.paths.state / (scope + '-secrets-state.json'))
                or os.path.lexists(self.host.paths.holds_state / 'holds' / (scope + '-secret-hold')))

    def ready(self):
        if self.failed:
            return ''
        outcome = self.prior
        if outcome is None or outcome.kind not in ('closed', 'failed') or self.changed:
            outcome = self.reopen = reopen_ingress(
                self.host, self.state.data, lambda: public_pending(self.host.paths, self.host, self.rules))
        return 'release: ' + failure_code(outcome.error) if outcome.kind == 'failed' else ''

    def stamp(self):
        return datetime.fromtimestamp(self.clock(), timezone.utc).isoformat(timespec='seconds').replace('+00:00', 'Z')

    def fetch(self, name):
        self.name = name
        raw = self.host.runner(['python3', '-I', str(Path(__file__).with_name('deploy_vault.py')),
                                self.rules['region'], self.rules['vault_id'], name],
                               timeout=60, stdout_limit=700000, error_prefix='OCI_ERROR:')
        fields = raw.split(b'\0')
        if len(fields) != 4 or fields[0] != name.encode() or fields[3] or not re.fullmatch(rb'[1-9][0-9]{0,19}', fields[1]):
            raise ValueError('invalid Vault record')
        value = base64.b64decode(fields[2], validate=True)
        if name in PASSWORDS:
            password_form(value)
        if not value or len(value) > 512000:
            raise ValueError('invalid Vault value size')
        return int(fields[1]), value

    def exists(self, name):
        try:
            self.host.user('podman', 'secret', 'exists', name, timeout=30)
            return True
        except CommandError as error:
            if error.returncode != 1:
                raise
            return False

    def missing(self, files):
        self.reason = 'missing'
        return deploy_secrets_runtime.missing(self, named(files), CONNECTOR)

    def admit(self, files):
        return deploy_secrets_runtime.admit(self, named(files))

    def equal(self, name, value):
        return sealed('invalid Podman secret value', self.host.secret_value, name) == value

    def plan(self, bundles, data=None):
        data = self.data if data is None else data
        work = {}
        for name, (version, value) in bundles.items():
            self.name = name
            dependencies = derived(name, value)
            missing = not self.exists(name)
            missing_derived = any(not self.exists(target) for target in dependencies)
            recorded = data['versions'].get(name)
            pending = name in data['pending']
            if not pending and not missing and not missing_derived:
                if recorded == version:
                    continue
                if recorded is None and self.equal(name, value):
                    data['versions'][name] = version
                    continue
            work[name] = dict({name: value}, **dependencies)
        return work

    def replace(self, work, include=lambda target: True):
        for name, values in work.items():
            self.changed = True
            self.name = name
            for target, value in values.items():
                if include(target):
                    self.host.user('podman', 'secret', 'create', '--replace', target, '-', input=value, timeout=60)

    def recreate(self, affected, hold=True):
        if affected:
            if hold:
                self.host.hold()
            self.host.systemctl('stop', 'caddy', 'web', 'server', 'migrate', 'queryembed')
            if 'postgres' in affected:
                self.host.postgres()
            self.host.migrate()
            self.host.systemctl('start', 'server', 'web')
            self.host.probe()

    def reconcile(self, bundles):
        work = self.plan(bundles)
        public = public_work(self, work, lambda: self.intend(None, None, self.storage, bundles, work))
        previous = copy.deepcopy(self.data)
        self.data['versions'].update(self.data['pending'])
        self.data['pending'] = {}
        self.data['held'] = False
        self.data['last_success_at'] = self.stamp()
        try:
            self.storage.save()
        except BaseException:
            self.data = previous
            self.storage.data = previous
            raise
        return bool(work)

    def report(self, *failures):
        return '; '.join(failure for failure in failures if failure)

    def default_names(self):
        return set(self.data['pending']) if self.data else set(self.rules['secrets']) - set(PORTAL + CONNECTOR + RUNTIME)

    def attempt(self, force):
        self.failed = False
        self.reopen = None
        self.withheld = None
        self.changed = False
        self.blocked = None
        result = Result(self.host.paths.result.with_name('secrets.json'), self.host.paths.log, host=self.host)
        try:
            if self.storage is None:
                self.name = 'state'
                raise ValueError('invalid secret state')
            due, changed = self.due(force), False
            if due:
                if 'REPLACE' in self.rules['vault_id'].upper():
                    raise ValueError('placeholder vault id')
                bundles = {name: self.fetch(name) for name in self.rules['secrets'] if name not in PORTAL + CONNECTOR + RUNTIME}
                try:
                    changed = self.reconcile(bundles)
                except IngressClosed as error:
                    changed, self.withheld = False, Reopen('withheld', str(error), None)
            status, message, kind, held = self.conclude(changed)
            stored = stored_failure(result.path) if not due else None
            if due or (status in ('failed', 'skipped') and stored != 'vault') or (status == 'current' and stored == 'private'):
                result.write(status, 'secrets', message, kind=kind)
            return not self.failed and not held
        except ResultTooLarge:
            self.pending_public()
            raise
        except ClosingBlocked:
            raise
        except (OSError, ValueError, TypeError, CommandError, InterruptedError, StopRequested) as error:
            pending = bool(self.data and self.data['pending']) or (
                self.storage is None and raw_pending(self.host.paths.state / 'secrets-state.json'))
            pending = self.closing_after(self.failure_text(error), self.pending_public) or pending
            if interrupted(error):
                raise
            self.failed = True
            result.write('failed', 'secrets', self.failure_text(error), kind='vault')
            return not pending
        except BaseException:
            self.pending_public()
            raise

    def pending_public(self):
        return public_pending(self.host.paths, self.host, self.rules)

    def conclude(self, changed=False):
        failures = self.report(self.private(), self.ready())
        held = self.withheld is not None and public_pending(self.host.paths, self.host, self.rules)
        return (*settled(self, self.report(failures, 'secret replacement pending' if held else ''), changed), held)

    def scope(self, names):
        return classify(self.host, self.host.paths.quadlet, set(names))

    def partition_state(self, scope, wanted):
        pending = pending_names(self.host.paths.state / (scope + '-secrets-state.json'))
        try:
            public = partition_public(self.host, self.host.paths.quadlet, pending, wanted, scope)
        except Exception:
            public = scope == 'portal' and (pending is None or bool(pending))
        marker = os.path.lexists(self.host.paths.holds_state / 'holds' / (scope + '-secret-hold'))
        return public, public or pending is None or bool(pending) or marker or self.provisioning or self.absent(wanted)

    def absent(self, wanted):
        names = set(wanted).union(*(derived(name, b'x') for name in wanted))
        try:
            return any(not self.exists(name) for name in sorted(names))
        except Exception as error:
            if interrupted(error):
                raise
            return True

    def engage(self, scope):
        return closing(lambda: self.host.holds().set_private(scope + '-secret', lambda: None),
                       *((self.host.cancel_connector,) if self.host.connector_rendered() else ()))

    def private(self):
        try:
            return self.private_scopes()
        finally:
            self.provisioning = False

    def private_scopes(self):
        failures = []
        self.connector_failed = False
        for scope, names, method in (('portal', PORTAL, self.portal), ('connector', CONNECTOR, self.connector)):
            wanted = [name for name in self.rules['secrets'] if name in names]
            if not wanted or (scope == 'connector' and self.connector_failed):
                continue
            self.name, self.provisioning = 'state', False
            try:
                method(wanted)
            except ConnectorFailed as failure:
                if interrupted(failure.cause):
                    raise failure.cause
                self.connector_failed = True
                failures.append('connector: connector: ' + failure_code(failure.cause))
            except IngressClosed as error:
                self.withheld = Reopen('withheld', str(error), None)
            except ClosingBlocked:
                raise
            except (OSError, ValueError, TypeError, CommandError, InterruptedError, StopRequested) as error:
                public, engaged = self.partition_state(scope, wanted)
                late = self.engage(scope) if engaged else None
                if public:
                    self.failed = True
                    try:
                        self.closing_after(scope + ': ' + self.failure_text(error), self.secure_ingress, wanted)
                    except ClosingBlocked:
                        if late is not None or interrupted(error):
                            raise late or error
                        raise
                if late is not None or interrupted(error):
                    raise late or error
                failures.append(scope + ': ' + self.failure_text(error))
        return '; '.join(failures)

    def commit(self, holds, marker, storage, work):
        data = storage.data

        def finish():
            data['versions'].update(data['pending'])
            data['pending'] = {}
            data['held'] = False
            data['last_success_at'] = self.stamp()
            storage.save()
        if work or holds.marker(marker) is not None:
            holds.clear_private(marker, finish)
            return True
        finish()
        return False

    def intend(self, holds, marker, storage, bundles, work):
        data = storage.data

        def record():
            data['pending'] = {name: bundles[name][0] for name in work}
            storage.save()
        if not data['pending']:
            data['held'] = hold_maybe(self.host.paths)
        if marker is None:
            record()
        else:
            holds.set_private(marker, record)

    def connector_status(self, holds):
        status = holds.check()
        if status not in (0, 75):
            raise ValueError('connector hold state unknown')
        return status

    def verify_connector(self, holds):
        status = self.connector_status(holds)
        if self.host.installed_candidate is None:
            raise ValueError('installed candidate unavailable')
        candidate = self.host.installed_candidate()
        signed = 'quadlet/trachuan-cloudflared.container' in candidate.files
        if signed != self.host.connector_rendered():
            raise ValueError('connector unit differs from signed bundle')
        if signed:
            self.host.verify_connector(candidate, held=status == 75)
        else:
            self.host.connector_absent()
        return candidate, signed

    def start_verified_connector(self, holds, candidate, signed):
        if self.connector_status(holds) == 0 and signed:
            self.host.start_connector()
            self.host.verify_connector(candidate, held=False)

    def portal(self, wanted):
        storage = SecretsState(self.host.paths.state / 'portal-secrets-state.json')
        bundles = {name: self.fetch(name) for name in wanted}
        work = self.plan(bundles, storage.data)
        holds = self.host.holds()
        public, candidate, signed = portal_work(
            self, work, holds, lambda: self.intend(holds, 'portal-secret', storage, bundles, work))
        cleared = self.commit(holds, 'portal-secret', storage, work)
        if cleared:
            self.name = 'connector'
            try:
                self.start_verified_connector(holds, candidate, signed)
            except Exception as error:
                late = closing(lambda: holds.set_private('connector-secret', lambda: None), self.host.cancel_connector)
                raise (late or ConnectorFailed(error)) from error

    def connector(self, wanted):
        storage = SecretsState(self.host.paths.state / 'connector-secrets-state.json')
        holds = self.host.holds()
        rendered = self.host.connector_rendered()
        bundles = {name: self.fetch(name) for name in wanted}
        work = self.plan(bundles, storage.data)
        try:
            candidate, signed = connector_work(
                self, work, holds, rendered, lambda: self.intend(holds, 'connector-secret', storage, bundles, work))
            cleared = self.commit(holds, 'connector-secret', storage, work)
            if cleared:
                self.name = 'connector'
                self.start_verified_connector(holds, candidate, signed)
        except BaseException as error:
            late = closing(lambda: holds.set_private('connector-secret', storage.save),
                           *((self.host.cancel_connector,) if rendered else ()))
            if late is not None and not interrupted(error):
                raise late
            raise
