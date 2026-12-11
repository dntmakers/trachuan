import os
from pathlib import Path
import tempfile

from .deploy_activate import ActivationDeferred, Activator
from .deploy_bundle import bundle
from .deploy_bootstrap_recovery import load_previous, plan_state
from .deploy_contract import Contracts, bootstrap_input, contract_failure
from .deploy_corpus import Corpus
from .deploy_corpus_kind import FRAMEWORKS
from .deploy_host_holds import reconciled
from .deploy_host import Host
from .deploy_floor import check_floor
from .deploy_io import StopRequested, atomic, Busy, command, CommandError, check_stop, decode, interrupted, Lock, read_json_bytes, remove, stop
from .deploy_result import Result, ResultTooLarge, ResultUnwritable
from .deploy_registry import Registry
from .deploy_ready import Reopen, combine, line_of, merged, report_ingress, stays_closed
from .deploy_run_notes import noop, reason_of
from .deploy_secret_scope import close_for_failure, contract_closed, public_pending
from . import deploy_secrets_partition
from .deploy_secrets import Secrets
from .deploy_state import State
from .deploy_ingress_bootstrap import BootstrapIngress
from .deploy_ingress_deploy_lock import Busy as DeployBusy, deploy_lock
from .deploy_ingress_closing import ClosingBlocked, reasons
from .deploy_ingress_edges import edges_closed
from .deploy_ingress_failures import describe
from .deploy_ingress_resume import publish_election, start_election
from .deploy_mode import read_mode
from .deploy_store import PruneRefused, Candidate, Paths, Store
from .deploy_verify import match, policy, positive, Verifier, verify_manifest


INTERRUPTED = 'interrupted'
SUPPORTED_CONTRACTS = frozenset()


LEDGER_REPLAY = None


class Updater:
    def __init__(self, paths=None, runner=command):
        self.paths, self.runner = paths or Paths(), runner
        self.rules = policy(self.paths.policy)
        self.host = Host(self.paths, runner)
        self.verifier = Verifier(self.rules, runner)
        self.registry = Registry(self.rules, runner)
        self.store = Store(self.paths, self.rules, runner)
        self.contracts = Contracts(self.paths, SUPPORTED_CONTRACTS)
        self.phases = ('secrets', 'images', 'corpus', 'frameworks')
        self.secrets_failed, self.blocked = False, None
        self.reopen = None
        self.reached = False
        self.step, self.hash, self.manifest = 'starting', None, None

    def mode(self):
        return read_mode(self.paths)

    def backup_pending(self, result):
        if os.path.lexists(self.paths.backup_lock.with_name('active-job')):
            result.write('skipped', 'backup', 'backup cancellation unconfirmed; retry later')
            return True
        return False

    def secret_pending(self):
        return public_pending(self.paths, self.host, self.rules)

    def secrets(self, state, directory, mode, result, force=False, candidate=None, forward=False):
        self.step = 'secrets'
        phase = Secrets(state, self.host, self.rules)
        phase.prior = self.reopen
        proceed = phase.run(force=True) if force else phase.run()
        self.secrets_failed, self.blocked = self.secrets_failed or phase.failed, phase.blocked
        self.reopen = combine(self.reopen, phase.reopen, phase.withheld)
        result.refresh()
        if not proceed:
            result.write('failed', 'secrets', phase.blocked or 'secret replacement pending')
            return False
        refused = phase.admit(candidate.files) if candidate and forward else None
        missing = None if refused else phase.missing(candidate.files) if candidate else None
        if refused or missing is not None:
            self.secrets_failed = True
            reason, name = refused or (phase.reason, missing)
            result.write('failed', 'secrets', 'secret ' + reason + ': ' + name, self.hash, self.manifest)
            return False
        return True

    def verified(self, state, candidate, mode, result):
        self.step = 'images'
        self.verifier.images(candidate.manifest)
        self.step = 'bundle'
        candidate.files = bundle(candidate.directory / 'host-bundle.tar.gz', candidate.manifest)
        selection = self.contracts.select(candidate, state)
        if mode == 'verify':
            result.write('verified', 'complete', 'release verified; activation disabled', candidate.hash, candidate.manifest)
            return
        if not self.secrets(state, candidate.directory, mode, result, force=True, candidate=candidate, forward=True):
            return
        self.activate(state, result, 'activate', ('ok', 'complete', 'release activated', candidate.hash, candidate.manifest),
                      candidate, contracts=self.contracts, selection=selection)

    def activate(self, state, result, step, done, candidate, **options):
        self.step = step
        activator = Activator(state, self.store, self.host, public_pending=self.secret_pending)
        try:
            activator.activate(candidate, **options)
        except ActivationDeferred as deferred:
            self.reopen = combine(self.reopen, None, Reopen('closed', str(deferred), None))
            result.write('skipped', step, 'activation deferred: ingress closed (' + str(deferred) + ')', done[3], done[4])
            return
        self.reopen = None
        result.write(*done)

    def images(self, state, directory, mode, result):
        self.step = 'fetch'
        production = self.registry.fetch(self.rules['release_repository'], 'production', directory / 'production', 'release')
        tag = self.registry.latest_rollback(bool(state.data['accepted'].get('rollback')))
        if getattr(self.registry, 'rollback_unreadable', False) is True:
            result.append(dict(status='warning', step='fetch',
                               message='rollback channel unreadable; rollback authorizations withheld'))
        authorization = None
        if tag:
            rollback_path = self.registry.fetch(self.rules['rollback_repository'], tag, directory / 'rollback', 'rollback')
            authorization = verify_manifest(rollback_path, self.rules, self.runner, 'rollback')
        self.step = 'manifest'
        self.hash, self.manifest = verify_manifest(production, self.rules, self.runner)
        if authorization and authorization[1]['current'] == state.data['active'] and authorization[0] not in state.data['consumed']:
            self.apply_rollback(state, authorization, mode, result)
            return
        decision = state.decision('image', self.hash, self.manifest['sequence'])
        if decision != 'noop':
            state.accept('image', self.hash, self.manifest['sequence'])
            self.verified(state, Candidate(self.hash, self.manifest, production, {}), mode, result)
        elif authorization:
            self.apply_rollback(state, authorization, mode, result)
        else:
            noop(result, state, self.hash, self.manifest)

    def apply_rollback(self, state, authorization, mode, result):
        hash_value, auth = authorization
        record = state.data['accepted']['rollback'].get(str(auth['sequence']))
        if record and record['hash'] == hash_value and record['status'] == 'consumed':
            noop(result, state, self.hash, self.manifest)
            return
        self.step, self.hash, self.manifest = 'rollback', hash_value, auth
        if mode != 'verify' and not self.secrets(state, None, mode, result, force=True):
            return
        self.step = 'rollback'
        schema = self.host.schema()
        state.check_rollback(hash_value, auth, schema)
        candidate = self.store.load(auth['target'])
        current = self.store.load(state.data['active'])
        if candidate.manifest['sequence'] >= current.manifest['sequence']:
            raise ValueError('rollback target must have a lower sequence')
        state.accept('rollback', hash_value, auth['sequence'])
        self.verifier.images(candidate.manifest)
        selection = self.contracts.select(candidate, state)
        if mode == 'verify':
            result.write('verified', 'rollback', 'rollback verified; activation disabled', hash_value, auth)
            return
        if not self.secrets(state, candidate.directory, mode, result, force=True, candidate=candidate):
            return
        self.activate(state, result, 'rollback', ('ok', 'rollback', 'authorized rollback activated', hash_value, candidate.manifest),
                      candidate, expected_schema=schema, authorization=hash_value, rollback=auth, contracts=self.contracts,
                      selection=selection)

    def release(self, phase, directory, mode):
        outcome = phase.run(directory, mode)
        return INTERRUPTED if phase.interrupted else outcome

    def corpus(self, state, directory, mode, result):
        if (state.data['journal'] or {}).get('status') == 'stopped':
            return False
        return self.release(Corpus(state, self.store, self.host, self.rules, self.registry,
                                   prepare=lambda: self.secrets(state, directory, mode, result, force=True) or self.blocked),
                            directory, mode)

    def frameworks(self, state, directory, mode, result):
        if 'frameworks' not in self.rules:
            return None
        if (state.data['journal'] or {}).get('status') == 'stopped':
            return False
        return self.release(Corpus(state, self.store, self.host, self.rules, self.registry, kind=FRAMEWORKS,
                                   prepare=lambda: self.secrets(state, directory, mode, result, force=True) or self.blocked),
                            directory, mode)

    def cleanup(self, result):
        try:
            FRAMEWORKS.discard(self.paths.releases)
            if 'frameworks' not in self.rules:
                remove(self.paths.result.with_name(FRAMEWORKS.result + '.json'))
                remove(self.paths.state / FRAMEWORKS.marker)
            return True
        except OSError:
            try:
                result.append(dict(status='warning', step='cleanup', message='frameworks cleanup failed'))
            except OSError:
                pass
            return False

    def failure(self, result, state, error, notes=()):
        status = recovery_message = None
        reopened = False
        stop_seen = interrupted(error) or stop.requested()
        held, recovered = contract_failure(error), self.step in ('recovery', 'election', 'configuration')
        if state and not held and not stop_seen and not recovered:
            try:
                activator = Activator(state, self.store, self.host, public_pending=self.secret_pending)
                activator.after_failed_reopen = self.reopen is not None and self.reopen.kind == 'failed'
                if activator.journal_open() and not self.secret_pending():
                    status = activator.recover()
                    reopened = activator.opened
                    self.reopen = None if reopened else merged(self.reopen, activator.reopen)
                if status == 'stopped':
                    recovery_message = activator.recovery_message
            except (OSError, ValueError, CommandError, InterruptedError, StopRequested) as recovery_error:
                held = contract_failure(recovery_error)
                stop_seen = interrupted(recovery_error) or stop.requested()
                status = 'failed'
        blocked = isinstance(error, ClosingBlocked)
        reason = reasons(*notes) if blocked else reason_of(error, notes)
        closing = held or ((stop_seen or stop.requested()) and (self.host.unverified_ingress or self.host.edge_cancelled))
        if closing:
            close_for_failure(self.host, held or self.host.unverified_ingress)
        elif blocked and status != 'rolled_back':
            reason = reasons(str(error), reason)
        reason = reasons(reason, recovery_message)
        if not reason and status == 'rolled_back':
            reason = 'ingress reopened by the rollback' if reopened else stays_closed(self.reopen)
        reason = reason or str(error)
        if isinstance(error, ResultTooLarge):
            result.publish(result.overflow())
            return 1
        step = error.step(self.step) if isinstance(error, ResultUnwritable) else self.step
        try:
            result.write(status or 'failed', step, reason, self.hash, self.manifest)
        except ResultTooLarge:
            pass
        return 1

    def run(self):
        self.secrets_failed = False
        self.reopen, self.reached = None, False
        self.host.edge_cancelled, self.host.last_close, self.host.proven, self.host.announce = False, None, False, False
        try:
            with deploy_lock(self.paths) as fd, Lock(self.paths.backup_lock, create=False):
                self.host.deploy_lock_fd = fd
                try:
                    result = Result(self.paths.result, self.paths.log, host=self.host)
                    result.ingress = lambda: line_of(self.reopen)
                    try:
                        code = self.locked(result)
                    finally:
                        cleaned = self.cleanup(result)
                    return code if cleaned else 1
                finally:
                    self.host.deploy_lock_fd = None
        except (Busy, DeployBusy):
            return 0

    def locked(self, result):
        code = self.phased(result)
        return report_ingress(result, self.paths, self.reopen, code, self.reached)

    def phased(self, result):
        state = None
        try:
            state = State(self.paths.state / 'state.json')
            result.state = state
            self.host.installed_candidate = lambda: self.store.installed(state)
            self.step = 'recovery'
            activator = Activator(state, self.store, self.host, public_pending=self.secret_pending)
            if interrupted_install := activator.interrupted_install():
                activator.secure_ingress()
            elif not reconciled(self.host, activator, result, LEDGER_REPLAY):
                return 1
            closed, broken = edges_closed(self.host, result)
            if not closed:
                return 1
            self.reopen = Reopen('closed', broken, None) if broken else self.reopen
            self.step = 'election'
            publish_election(self.paths, self.contracts, self.host, result)
            self.step = 'recovery'
            stopped = activator.enforce_stopped()
            self.contracts.for_run(state)
            pending = self.secret_pending()
            if self.backup_pending(result):
                return 0
            recovered = None if stopped or pending else activator.recover()
            self.reopen = merged(self.reopen, activator.reopen)
            if recovered:
                journal = state.data['journal']
                result.write(recovered, 'recovery', activator.recovery_message, journal['target'])
                return 1
            self.step = 'election'
            start_election(self.paths, self.host, result, reconciled=not interrupted_install, closed=stopped or pending, outcome=self.reopen)
            self.step = 'configuration'
            mode = self.mode()
            self.reached = True
            failed = False
            with tempfile.TemporaryDirectory(prefix='run-', dir=self.paths.state) as directory:
                for phase in self.phases:
                    check_stop()
                    outcome = getattr(self, phase)(state, Path(directory), mode, result)
                    check_stop()
                    if outcome == INTERRUPTED:
                        return 1
                    if outcome is False:
                        if phase not in ('corpus', 'frameworks'):
                            return 1
                        failed = True
            return int(failed or self.secrets_failed)
        except (OSError, ValueError, KeyError, TypeError, CommandError, InterruptedError, StopRequested) as error:
            return self.failure(result, state, error)

    def bootstrap(self, hash_value, release_floor=None, contracts=None):
        match('[0-9a-f]{64}', hash_value, 'bootstrap manifest hash')
        self.host.last_close, self.host.announce = None, False
        try:
            with deploy_lock(self.paths), Lock(self.paths.backup_lock, create=False):
                result = Result(self.paths.result, self.paths.log, host=self.host)
                if not self.cleanup(result):
                    try:
                        result.state = State(self.paths.state / 'state.json')
                    except (OSError, ValueError) as error:
                        result.host = contract_closed(error, lambda: self.host) or result.host
                    result.write('failed', 'cleanup', 'frameworks cleanup failed')
                    return 1
                return self.bootstrap_locked(hash_value, release_floor, result, contracts)
        except (Busy, DeployBusy):
            return 1

    def bootstrap_locked(self, hash_value, release_floor, result, contracts=None):
        self.step, ingress, state_path = 'bootstrap', None, self.paths.state / 'state.json'
        try:
            previous = load_previous(self.paths, self.contracts.owner)
            result.state = previous
            ingress = BootstrapIngress(self.paths)
            ingress.withdraw()
            if release_floor is not None:
                positive(release_floor, 'release floor')
            proven = bootstrap_input(contracts) if contracts is not None else None
            history = self.contracts.history(previous, proven)
            known = max(previous.data.get('release_floor', 0) if previous else 0, release_floor or 0)
            floor = max(known, self.rules.get('release_floor', 0))
            if self.backup_pending(result):
                return 1
            with tempfile.TemporaryDirectory(prefix='bootstrap-', dir=self.paths.state) as directory:
                with ingress.closing(self.host):
                    path = self.registry.find(hash_value, Path(directory))
                    candidate = Candidate.read(path, self.rules, self.runner)
                    if candidate.hash != hash_value:
                        raise ValueError('bootstrap hash mismatch')
                    check_floor(candidate.manifest['sequence'], floor)
                    self.verifier.images(candidate.manifest)
                    selection = self.contracts.bootstrap(candidate, history, known)
                    recorded = previous.data['schemas'].get(candidate.hash, 0) if previous else 0
                    plan_state(state_path, previous, candidate, selection, floor, recorded)
                    self.step = 'election'
                    ingress.check(self.host, selection, candidate, floor)
                    self.step = 'bootstrap'
                    deploy_secrets_partition.claim_bootstrap(self.host, candidate.files)
                    self.contracts.sync(selection)
                    self.step = 'election'
                    ingress.elect(selection, candidate, floor)
                    self.step = 'verify'
                    ingress.start(self.host, result, candidate)
                    self.host.confirm(candidate, ingress.held is not None)
                    self.host.installed_candidate = lambda: candidate
                    plan = plan_state(state_path, previous, candidate, selection, floor, self.host.schema())
                self.step = 'finalize'
                ingress.settle()
                self.store.retain(candidate)
                atomic(self.paths.mode, b'verify\n', 0o644)
                if previous is None or previous.data != plan['state']:
                    atomic(state_path, plan['bytes'])
                result.state = state = State(state_path, plan['state'])
                try:
                    self.store.prune(state)
                except PruneRefused as error:
                    result.append(dict(level='warning', step='prune', message=describe(error)))
                self.runner(['systemctl', 'enable', '--now', 'trachuan-deploy.timer'])
                result.write(*ingress.outcome(), hash_value, candidate.manifest)
                return 0 if ingress.held is None else 1
        except (OSError, ValueError, KeyError, TypeError, CommandError, InterruptedError, StopRequested) as error:
            return self.failure(result, None, error, () if ingress is None else ingress.failures)

    def status(self):
        state = State(self.paths.state / 'state.json')
        result = None
        if self.paths.result.exists():
            result = decode(read_json_bytes(self.paths.result, 'result'), 'result')
            if not isinstance(result, dict):
                raise ValueError('invalid result')
        return dict(mode=self.mode(), active=state.data['active'], journal=state.data['journal'], result=result)
