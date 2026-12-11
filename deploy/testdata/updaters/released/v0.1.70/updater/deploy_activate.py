import copy

from . import deploy_state
from .deploy_floor import bundle_floor
from .deploy_io import canonical, check_stop, interrupted, sync_dir
from .deploy_ingress_edges import gate_refusal
from .deploy_ready import IDLE, OPEN, PENDING, IngressRefused, Reopen, SecretPending, open_ingress, reopen_ingress
from .deploy_ingress_closing import HOLD_FAILED, STOP_FAILED, ClosingBlocked
from .deploy_ingress_edges import close_edges, closer_failure, hold_present
from .deploy_run_notes import reason_of


class ActivationDeferred(Exception):
    pass


class Activator:
    def __init__(self, state, store, host, public_pending=lambda: False):
        self.state, self.store, self.host = state, store, host
        self.public_pending = public_pending
        self.recovery_message = 'interrupted activation recovered'
        self.reopen = None
        self.after_failed_reopen = False
        self.opened = False

    def journal_open(self):
        journal = deploy_state.State(self.state.path).data['journal']
        return (journal or {}).get('status') in ('started', 'recovering', 'stopped')

    def interrupted_install(self):
        journal = self.state.data['journal'] or {}
        return self.state.data['installed_bundle'] is None and journal.get('status') in ('started', 'recovering')

    def secure_ingress(self):
        failure = close_edges(self.host, self.interrupted_install()).failure()
        if failure is not None:
            raise failure

    def secured(self, error):
        reopened, late = self.opened, None
        try:
            self.secure_ingress()
        except Exception as caught:
            late = caught
        if reopened:
            self.closed_again()
        return late if late is not None and interrupted(late) and not interrupted(error) else None

    def closed_again(self):
        refusal = gate_refusal(self.host.paths)
        self.opened = False
        self.reopen = Reopen('closed', refusal, None) if refusal else IDLE

    def closing(self, name, action, *arguments):
        try:
            return action(*arguments)
        except ClosingBlocked:
            raise
        except Exception as error:
            if interrupted(error):
                raise
            raise closer_failure(name, error)

    def step(self, name):
        check_stop()
        self.state.data['journal']['step'] = name
        self.state.save()

    def housekeeping(self):
        try:
            self.store.prune(self.state)
        except Exception as error:
            if interrupted(error):
                raise
            try:
                self.host.warning('prune', 'post-activation housekeeping failed; retry later')
            except OSError:
                pass

    def resume_ingress(self):
        self.state.data = deploy_state.State(self.state.path).data
        return reopen_ingress(self.host, self.state.data, self.public_pending,
                              lambda: sync_dir(self.state.path.parent))

    def apply(self, candidate, restart, prefix=''):
        self.step(prefix + 'install')
        interrupted_install = self.interrupted_install()
        if interrupted_install:
            self.secure_ingress()
        else:
            self.closing(HOLD_FAILED, self.host.hold)
            self.closing(STOP_FAILED, self.host.systemctl, 'stop', 'caddy',
                         *(('cloudflared',) if self.host.connector_rendered() else ()))
        bundle_hash = candidate.manifest['host_bundle']['sha256']
        if self.state.data['installed_bundle'] != bundle_hash:
            self.state.data['installed_bundle'] = None
            self.state.save()
            self.host.install(self.store.unpack(candidate))
            self.state.data['installed_bundle'] = bundle_hash
            self.state.save()
        if interrupted_install:
            self.host.reconcile_holds()
        self.step(prefix + 'configure')
        self.host.configure(candidate)
        self.step(prefix + 'stop')
        self.host.systemctl('stop', 'caddy', 'web', 'server', 'migrate', 'queryembed')
        self.step(prefix + 'postgres')
        if restart:
            self.host.postgres()
        self.step(prefix + 'migrate')
        self.host.migrate()
        self.step(prefix + 'services')
        self.host.systemctl('start', 'server', 'web')
        self.step(prefix + 'loopback')
        self.host.probe()
        self.step(prefix + 'edge')
        try:
            open_ingress(self.host, self.public_pending)
        except SecretPending as error:
            if not prefix:
                raise
            self.reopen = Reopen('closed', error.reason, None) if isinstance(error, IngressRefused) else PENDING
            return
        self.opened = True
        self.reopen = OPEN

    def preflight(self, candidate, baseline, restart, authorization, rollback, receipt=None):
        projected = deploy_state.State(self.state.path, copy.deepcopy(self.state.data))
        previous = projected.data['active']
        projected.data['retained'] = [previous] + [h for h in projected.data['retained'] if h != previous]
        projected.data['journal'] = dict(target=candidate.hash, previous=previous, baseline=baseline,
                                         restart_postgres=restart, status='started', step='started',
                                         authorization=authorization, **({'contracts': receipt} if receipt else {}))
        projected.save = lambda: None
        if authorization:
            projected.authorize(authorization, rollback, baseline)
        projected.data['installed_bundle'] = candidate.manifest['host_bundle']['sha256']
        projected.data['journal'].update(status='activated', step='complete')
        projected.activate(candidate.hash, 9999999999999999999, authorization=authorization,
                           release_floor=bundle_floor(candidate.files))
        projected.validate()
        if len(canonical(projected.data)) + 1 > deploy_state.STATE_LIMIT:
            raise ValueError('state too large')

    def activate(self, candidate, expected_schema=None, authorization=None, rollback=None, contracts=None,
                 selection=None):
        if (self.state.data['journal'] or {}).get('status') in ('started', 'recovering'):
            raise ValueError('open activation journal; recovery required')
        refusal = gate_refusal(self.host.paths)
        if refusal is not None:
            raise ActivationDeferred(refusal)
        self.state.check_floor(candidate.manifest['sequence'])
        previous = self.state.data['active']
        baseline = self.host.schema()
        if expected_schema is not None and baseline != expected_schema:
            raise ValueError('rollback schema changed before activation')
        restart = self.host.postgres_changed(candidate)
        receipt = selection.receipt() if selection is not None else None
        self.preflight(candidate, baseline, restart, authorization, rollback, receipt)
        self.store.retain(candidate)
        if selection is not None:
            contracts.sync(selection)
        self.state.data['retained'] = [previous] + [h for h in self.state.data['retained'] if h != previous]
        self.state.data['journal'] = dict(target=candidate.hash, previous=previous, baseline=baseline,
                                           restart_postgres=restart, status='started', step='started',
                                           authorization=authorization, **({'contracts': receipt} if receipt else {}))
        if authorization:
            self.state.authorize(authorization, rollback, baseline)
        else:
            self.state.save()
        try:
            self.apply(candidate, restart)
            schema = self.host.schema()
            self.state.data['journal'].update(status='activated', step='complete')
            self.state.activate(candidate.hash, schema, authorization=authorization,
                                release_floor=bundle_floor(candidate.files))
        except BaseException as error:
            late = self.secured(error)
            if late is not None:
                raise late
            raise
        self.housekeeping()

    def enforce_stopped(self):
        journal = self.state.data['journal']
        if journal and journal['status'] == 'stopped':
            self.secure_ingress()
            return True
        return False

    def recover(self):
        self.state.data = deploy_state.State(self.state.path).data
        journal = self.state.data['journal']
        if self.enforce_stopped():
            return None
        if journal is None or journal['status'] in ('activated', 'rolled_back'):
            if hold_present(self.host.paths):
                self.reopen = self.resume_ingress()
            return None
        if journal['status'] not in ('started', 'recovering'):
            return None
        self.secure_ingress()
        self.state.mark_failed(journal['target'])
        journal['status'] = 'recovering'
        self.state.save()
        try:
            self.host.systemctl('stop', 'web', 'server', 'migrate', 'queryembed')
            if journal['previous'] not in self.state.data['retained']:
                raise ValueError('previous manifest not retained')
            self.state.check_floor(self.state.image_sequence(journal['previous']))
            candidate = self.store.load(journal['previous'])
            self.state.check_floor(candidate.manifest['sequence'])
            if journal['restart_postgres']:
                self.host.restore_postgres(candidate)
            if self.host.schema() != journal['baseline']:
                raise ValueError('recovery schema changed or previous manifest not retained')
            restart = journal['restart_postgres'] or self.host.postgres_changed(candidate)
            self.apply(candidate, restart, 'rollback:')
            journal.update(status='rolled_back', step='complete')
            self.state.activate(candidate.hash, journal['baseline'])
        except BaseException as error:
            late = self.secured(error)
            if late is not None and interrupted(late):
                raise late
            if interrupted(error) or not isinstance(error, Exception):
                raise
            if (self.after_failed_reopen and journal['step'] == 'rollback:edge'
                    and hold_present(self.host.paths) and not self.host.unverified_ingress):
                journal.update(status='rolled_back', step='complete')
                self.state.activate(candidate.hash, journal['baseline'])
                return 'rolled_back'
            journal.update(status='stopped', step='recovery')
            self.state.save()
            self.recovery_message = reason_of(error, ())
            return 'stopped'
        self.housekeeping()
        return 'rolled_back'
