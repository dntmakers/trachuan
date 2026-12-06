import os
from pathlib import Path
import tempfile

from .deploy_activate import Activator
from .deploy_bundle import bundle
from .deploy_contract import Contracts, bootstrap_input, contract_failure
from .deploy_corpus import Corpus
from .deploy_corpus_kind import FRAMEWORKS
from .deploy_host import Host
from .deploy_floor import check_floor
from .deploy_io import StopRequested, atomic, Busy, command, CommandError, check_stop, decode, interrupted, Lock, read_json_bytes, remove, stop
from .deploy_result import Result, ResultTooLarge
from .deploy_registry import Registry
from .deploy_secrets import Secrets
from .deploy_secrets_state import SecretsState
from .deploy_state import State
from .deploy_store import Candidate, Paths, Store
from .deploy_verify import match, policy, positive, Verifier, verify_manifest


INTERRUPTED = 'interrupted'
SUPPORTED_CONTRACTS = frozenset()


def hold_ingress(host):
    suffix = ''
    try:
        host.hold()
    except Exception:
        suffix += '; ingress hold failed'
    try:
        host.cancel_edge()
        suffix += '; caddy stopped'
    except Exception:
        suffix += '; caddy stop failed'
    return suffix


def contract_hold(error, make_host):
    if not contract_failure(error):
        return ''
    try:
        host = make_host()
    except Exception:
        return '; ingress hold failed'
    return hold_ingress(host)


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
        self.secrets_failed = False
        self.step, self.hash, self.manifest = 'starting', None, None

    def mode(self):
        mode = self.paths.mode.read_text().strip()
        if mode not in ('verify', 'activate'):
            raise ValueError('invalid deploy mode')
        return mode

    def backup_pending(self, result):
        if os.path.lexists(self.paths.backup_lock.with_name('active-job')):
            result.write('skipped', 'backup', 'backup cancellation unconfirmed; retry later')
            return True
        return False

    def noop(self, result, state):
        journal = state.data['journal'] or {}
        status = 'current' if self.hash == state.data['active'] else 'skipped'
        if self.hash in state.data['failed'] or journal.get('status') == 'stopped':
            status = journal.get('status') if journal.get('status') in ('rolled_back', 'stopped') else 'failed'
        message = 'manifest already seen'
        if journal.get('status') == 'stopped' and state.data.get('release_floor'):
            message += '; ingress stopped with release floor ' + str(state.data['release_floor'])
        result.write(status, 'noop', message, self.hash, self.manifest)

    def secret_pending(self):
        try:
            return bool(SecretsState(self.paths.state / 'secrets-state.json').data['pending'])
        except (OSError, ValueError):
            for action in (self.host.hold, self.host.cancel_edge):
                try:
                    action()
                except Exception:
                    pass
            try:
                self.host.note('secrets', 'secret state unreadable; recovery withheld')
            except Exception:
                pass
            return True

    def secrets(self, state, directory, mode, result, force=False, candidate=None):
        self.step = 'secrets'
        phase = Secrets(state, self.host, self.rules)
        proceed = phase.run(force=True) if force else phase.run()
        self.secrets_failed = self.secrets_failed or phase.failed
        if not proceed:
            result.write('failed', 'secrets', 'secret replacement pending')
            return False
        missing = phase.missing(candidate.files) if candidate else None
        if missing is not None:
            self.secrets_failed = True
            result.write('failed', 'secrets', 'secret missing: ' + missing, self.hash, self.manifest)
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
        if not self.secrets(state, candidate.directory, mode, result, force=True, candidate=candidate):
            return
        self.step = 'activate'
        Activator(state, self.store, self.host).activate(candidate, contracts=self.contracts,
                                                       selection=selection)
        result.write('ok', 'complete', 'release activated', candidate.hash, candidate.manifest)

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
            self.noop(result, state)

    def apply_rollback(self, state, authorization, mode, result):
        hash_value, auth = authorization
        record = state.data['accepted']['rollback'].get(str(auth['sequence']))
        if record and record['hash'] == hash_value and record['status'] == 'consumed':
            self.noop(result, state)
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
        self.step = 'rollback'
        Activator(state, self.store, self.host).activate(candidate, expected_schema=schema, authorization=hash_value,
                                                       rollback=auth, contracts=self.contracts, selection=selection)
        result.write('ok', 'rollback', 'authorized rollback activated', hash_value, candidate.manifest)

    def release(self, phase, directory, mode):
        outcome = phase.run(directory, mode)
        return INTERRUPTED if phase.interrupted else outcome

    def corpus(self, state, directory, mode, result):
        if (state.data['journal'] or {}).get('status') == 'stopped':
            return False
        return self.release(Corpus(state, self.store, self.host, self.rules, self.registry,
                                   prepare=lambda: self.secrets(state, directory, mode, result, force=True)),
                            directory, mode)

    def frameworks(self, state, directory, mode, result):
        if 'frameworks' not in self.rules:
            return None
        if (state.data['journal'] or {}).get('status') == 'stopped':
            return False
        return self.release(Corpus(state, self.store, self.host, self.rules, self.registry, kind=FRAMEWORKS,
                                   prepare=lambda: self.secrets(state, directory, mode, result, force=True)),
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

    def failure(self, result, state, error):
        status = None
        recovery_message = None
        stop_seen = interrupted(error) or stop.requested()
        held = contract_failure(error)
        if state and not held and not stop_seen and self.step != 'recovery' and not self.secret_pending():
            try:
                activator = Activator(state, self.store, self.host)
                status = activator.recover()
                if status == 'stopped':
                    recovery_message = activator.recovery_message
            except (OSError, ValueError, CommandError, InterruptedError, StopRequested) as recovery_error:
                held = contract_failure(recovery_error)
                stop_seen = interrupted(recovery_error) or stop.requested()
                status = 'failed'
        if isinstance(error, ValueError):
            reason = str(error)
        elif isinstance(error, CommandError) and error.detail:
            reason = str(error) + ': ' + error.detail
        else:
            reason = 'command failed or run interrupted'
        if recovery_message:
            reason += '; ' + recovery_message
        if held or ((stop_seen or stop.requested()) and self.host.unverified_ingress):
            reason += hold_ingress(self.host)
        elif (stop_seen or stop.requested()) and self.host.edge_cancelled:
            reason += '; caddy stopped'
        if isinstance(error, ResultTooLarge):
            result.publish(result.overflow())
            return 1
        try:
            result.write(status or 'failed', self.step, reason, self.hash, self.manifest)
        except ResultTooLarge:
            pass
        return 1

    def run(self):
        self.secrets_failed = False
        self.host.edge_cancelled = False
        try:
            with Lock(self.paths.lock) as deploy_lock, Lock(self.paths.backup_lock, create=False):
                self.host.deploy_lock_fd = deploy_lock.file.fileno()
                try:
                    result = Result(self.paths.result, self.paths.log)
                    try:
                        code = self.locked(result)
                    finally:
                        cleaned = self.cleanup(result)
                    return code if cleaned else 1
                finally:
                    self.host.deploy_lock_fd = None
        except Busy:
            return 0

    def locked(self, result):
        state = None
        try:
            state = State(self.paths.state / 'state.json')
            result.state = state
            mode = self.mode()
            self.step = 'recovery'
            activator = Activator(state, self.store, self.host)
            stopped = activator.enforce_stopped()
            if self.backup_pending(result):
                return 0
            self.contracts.for_run(state)
            recovered = None if stopped or self.secret_pending() else activator.recover()
            if recovered:
                journal = state.data['journal']
                result.write(recovered, 'recovery', activator.recovery_message, journal['target'])
                return 1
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
        try:
            with Lock(self.paths.lock), Lock(self.paths.backup_lock, create=False):
                result = Result(self.paths.result, self.paths.log)
                if not self.cleanup(result):
                    suffix = ''
                    try:
                        result.state = State(self.paths.state / 'state.json')
                    except (OSError, ValueError) as error:
                        suffix = contract_hold(error, lambda: self.host)
                    result.write('failed', 'cleanup', 'frameworks cleanup failed' + suffix)
                    return 1
                return self.bootstrap_locked(hash_value, release_floor, result, contracts)
        except Busy:
            return 1

    def bootstrap_locked(self, hash_value, release_floor, result, contracts=None):
        try:
            state_path = self.paths.state / 'state.json'
            previous = State(state_path) if state_path.exists() else None
            result.state = previous
            if release_floor is not None:
                positive(release_floor, 'release floor')
            proven = bootstrap_input(contracts) if contracts is not None else None
            history = self.contracts.history(previous, proven)
            known = max(previous.data.get('release_floor', 0) if previous else 0, release_floor or 0)
            floor = max(known, self.rules.get('release_floor', 0))
            if self.backup_pending(result):
                return 1
            with tempfile.TemporaryDirectory(prefix='bootstrap-', dir=self.paths.state) as directory:
                path = self.registry.find(hash_value, Path(directory))
                candidate = Candidate.read(path, self.rules, self.runner)
                if candidate.hash != hash_value:
                    raise ValueError('bootstrap hash mismatch')
                check_floor(candidate.manifest['sequence'], floor)
                self.verifier.images(candidate.manifest)
                selection = self.contracts.bootstrap(candidate, history, known)
                self.contracts.sync(selection)
                self.host.confirm(candidate)
                schema = self.host.schema()
                self.store.retain(candidate)
                atomic(self.paths.mode, b'verify\n', 0o644)
                state = State.bootstrap(self.paths.state / 'state.json', hash_value,
                                candidate.manifest['sequence'], schema,
                                candidate.manifest['host_bundle']['sha256'], release_floor=floor,
                                contracts=selection.receipt())
                result.state = state
                self.store.prune(state)
                self.runner(['systemctl', 'enable', '--now', 'trachuan-deploy.timer'])
                result.write('bootstrapped', 'complete', 'bootstrap verified; mode verify', hash_value, candidate.manifest)
                return 0
        except (OSError, ValueError, KeyError, TypeError, CommandError, InterruptedError, StopRequested) as error:
            return self.failure(result, None, error)

    def status(self):
        state = State(self.paths.state / 'state.json')
        result = None
        if self.paths.result.exists():
            result = decode(read_json_bytes(self.paths.result, 'result'), 'result')
            if not isinstance(result, dict):
                raise ValueError('invalid result')
        return dict(mode=self.mode(), active=state.data['active'], journal=state.data['journal'], result=result)
