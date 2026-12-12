from contextlib import contextmanager
import hashlib
import os
import secrets

from . import deploy_ingress_reducer as reducer
from .deploy_ingress_closure import live_refs
from .deploy_ingress_codec import Invalid, Refused, decode_ledger
from .deploy_ingress_exec_files import Effects
from .deploy_ingress_exec_holds import drop_pins, hold_fence, link_hold, rehold_pins, revoke_permit, unlink_hold
from .deploy_ingress_exec_services import DEPLOY, Blocked, Foreign, NotRunning, ReplayPending, Result, Stale, Superseded, aliases
from .deploy_ingress_failures import FenceIncomplete, describe, fold_note
from .deploy_ingress_files import Unreadable, open_directory
from .deploy_ingress_journal import Conflict, Corrupt, Journal, Source
from .deploy_ingress_replay_bound import Exhausted, discard_stale, forget, spend
from .deploy_ingress_resolver import Resolver
from .deploy_ingress_table import event


PERMANENT = ('corrupt', 'oversize', 'unsafe')


def _sha(data):
    return None if data is None else hashlib.sha256(data).hexdigest()


def _outcome(build, target, observed):
    try:
        return build(target, observed)
    except Refused:
        raise
    except Invalid as error:
        return reducer.Fence(describe(error) or 'superseding ledger out of bounds')


def _episode(raw, nonce):
    return nonce() if decode_ledger(raw).value()['wal'] is None else None


def _source(raw):
    if raw is None:
        return Source.absent()
    try:
        wal = decode_ledger(raw).value()['wal']
    except Invalid:
        return Source.corrupt(raw)
    return Source.committed(raw) if wal is None else Source.pending(raw)


class Executor:
    def __init__(self, root_fd, stores, services, alias_table, *, acquire, owner=0, group=0, nonce=None):
        self.root_fd, self.stores, self.services, self.owner, self.group = root_fd, stores, services, owner, group
        self.resolver = Resolver(stores, services.secret_policy)
        self._acquire, self._nonce = acquire, nonce or (lambda: secrets.token_hex(32))
        self._lock, self._borrowed, self._after, self._expected = None, False, [], None
        self.effects = Effects(root_fd, aliases(alias_table), stores.objects, services, owner, self._owned, self._spend)
        self._ledger_fd = open_directory(root_fd, DEPLOY, owner)

    def close(self):
        fd, self._ledger_fd = self._ledger_fd, None
        if fd is not None:
            os.close(fd)

    def _journal(self, lock=None):
        return Journal(self._ledger_fd, lock or self._lock, self.owner, site=self.stores.site)

    @contextmanager
    def _held(self):
        if self._lock is not None:
            raise ValueError('executor already holds the holds lock')
        self._lock = self._acquire()
        try:
            yield
        finally:
            lock, self._lock = self._lock, None
            if lock is not None:
                lock.release()

    @contextmanager
    def _released(self, raw):
        if self._borrowed:
            raise ReplayPending('this step runs outside the holds lock; run the executor replay first')
        lock, self._lock, self._expected = self._lock, None, raw
        lock.release()
        yield
        self._lock = self._acquire()
        self._expect(raw)

    def _relock(self, raw):
        if self._lock is None:
            self._lock = self._acquire()
            self._expect(raw)

    def _owned(self):
        lock = self._acquire()
        try:
            if self._journal(lock).read() != self._expected:
                raise Stale('ledger changed under a running effect')
        finally:
            lock.release()

    def _spend(self):
        self._owned()
        wal = decode_ledger(self._expected).value()['wal']
        spend(self._ledger_fd, self.owner, wal['id'], wal['next'])

    def _read(self):
        try:
            return self._journal().read()
        except Corrupt as error:
            return error.data

    def _expect(self, raw):
        if self._journal().read() != raw:
            raise Stale('ledger changed; this process stops advancing')

    def _revoke(self):
        revoke_permit(self.root_fd, self.owner, self.group, self.stores.site, self._lock)

    def _publish(self, intent, source):
        try:
            self._journal().publish(intent, source, self.stores)
        except Conflict:
            raise Stale('ledger changed before publication') from None

    def _locked(self, body):
        try:
            with self._held():
                result = body()
        except Exception as error:
            try:
                self.finish()
            except Exception as cleanup:
                fold_note(error, 'deferred action failed: %r' % cleanup)
            raise
        self.finish()
        return result

    def run(self, intent):
        def body():
            self._revoke()
            raw = self._read()
            if intent.ledger.value()['wal']['before'] != _sha(raw):
                raise Stale('ledger changed since the intent was built')
            self._publish(intent, _source(raw))
            return self._complete(intent.ledger.raw)
        return self._locked(body)

    def replay(self):
        return self._locked(self._replay)

    def discharge(self, committed=None):
        return self._locked(lambda: self._discharge(committed))

    def _discharge(self, committed):
        raw = self._journal().read()
        if raw is None or decode_ledger(raw).value()['wal'] is not None:
            return None
        intent = reducer.discharge(raw, self.resolver, wal_id=self._nonce(), observed=self._observe(raw), committed=committed)
        if intent is None:
            return None
        self._publish(intent, Source.committed(raw))
        return self._complete(intent.ledger.raw)

    def _observe(self, raw):
        observed = {}
        for group in live_refs(decode_ledger(raw), self.resolver).groups:
            try:
                data = self.effects.current(group.alias)
            except (Foreign, Unreadable):
                continue
            observed[group.alias] = None if data is None else dict(sha256=_sha(data), bytes=len(data))
        return observed

    def reconcile_hook(self, lock):
        if self._lock is not None:
            raise ValueError('executor already holds the holds lock')
        self._lock, self._borrowed = lock, True
        try:
            return self._replay()
        finally:
            self._lock, self._borrowed = None, False

    def finish(self):
        actions, self._after = self._after, []
        for action in dict.fromkeys(actions):
            getattr(self.services, action)()

    def _replay(self):
        try:
            raw = self._journal().read()
        except Unreadable as error:
            if error.reason not in PERMANENT:
                raise
            return self._fence(error.data or b'', 'ledger unreadable: ' + error.reason)
        if raw is None:
            return None
        try:
            wal = decode_ledger(raw).value()['wal']
        except Invalid:
            return self._fence(raw, 'ledger does not decode')
        discard_stale(self._ledger_fd, self.owner, None if wal is None else wal['id'])
        if wal is None:
            return None
        self._revoke()
        return self._complete(raw)

    def _complete(self, raw, failing=False):
        self._current = raw
        try:
            return self._commit(self._steps(raw))
        except (Invalid, Foreign, Superseded, Exhausted) as error:
            self._relock(self._current)
            reason = describe(error)
            if failing:
                return self._fence(self._current, reason)
            if isinstance(error, Foreign):
                return self._close(self._current, reason, 'evidence', blocked='evidence',
                                   checks=reducer.EvidenceEntryChecks(local_deterministic_cause=True))
            if isinstance(error, Superseded):
                return self._close(self._current, reason, 'aborted' if isinstance(error, NotRunning) else 'superseded')
            if isinstance(error, Exhausted):
                return self._close(self._current, reason, 'budget', blocked='budget')
            return self._fail(self._current, reason)

    def _steps(self, raw):
        while True:
            wal = decode_ledger(raw).value()['wal']
            if wal['next'] >= len(wal['steps']):
                return raw
            step = reducer.authorized_step(raw, self.resolver)
            self._apply(step, raw)
            checkpoint = reducer.advance(raw, self.resolver)
            try:
                self._journal().checkpoint(raw, checkpoint)
            except Conflict:
                raise Stale('ledger changed before the checkpoint') from None
            raw = self._current = checkpoint.raw

    def _apply(self, step, raw):
        kind = step.step['kind']
        if kind == 'link-hold':
            link_hold(self.stores, step.step, self._lock)
        elif kind == 'unlink-hold':
            unlink_hold(self.stores, step.step, self._lock)
        elif kind == 'work':
            with self._released(raw):
                self.effects.run(step.root['effects'], step.step['effect'])

    def _commit(self, raw):
        value = decode_ledger(raw).value()
        if event(value['wal']) == 'activate':
            admission = value['state']['admission']
            with self._released(raw):
                running = self.services.running(admission['boot'], admission['invocation'])
            if running is not True:
                raise NotRunning('the admitted Caddy invocation no longer runs')
        committed = reducer.commit(raw, self.resolver)
        try:
            self._journal().commit(raw, committed)
        except Conflict:
            raise Stale('ledger changed before the commit') from None
        if value['state']['phase'] in ('held', 'blocked'):
            self._after.append('stop_edges')
        try:
            forget(self._ledger_fd)
        except Exception:
            return Result('committed', committed.raw, 'replay record not removed')
        return Result('committed', committed.raw)

    def _fence(self, raw, reason, *cleanup):
        self._after.append('stop_edges')
        failures = []
        for action in (self._revoke, lambda: hold_fence(self.stores, self._lock), *cleanup):
            try:
                action()
            except Exception as error:
                failures.append(error)
        if failures:
            raise FenceIncomplete('emergency fence incomplete: ' + reason, failures)
        return Result('fenced', raw, reason)

    def _rehold(self, raw, reason):
        try:
            live_refs(decode_ledger(raw), self.resolver)
            return rehold_pins(self.stores, decode_ledger(raw).value(), self._lock)
        except Unreadable as error:
            if error.reason not in PERMANENT:
                raise
            return self._fence(raw, '%s; %s' % (reason, describe(error)))
        except (Invalid, Foreign, ValueError) as error:
            return self._fence(raw, '%s; %s' % (reason, describe(error)))

    def _drop_created(self, raw, created):
        if created and self._read() == raw:
            drop_pins(self.stores, created, self._lock)

    def _guarded(self, raw, created, call):
        try:
            return call()
        except Exception as error:
            try:
                self._drop_created(raw, created)
            except Exception as cleanup:
                fold_note(error, 'pin cleanup failed: %r' % cleanup)
            raise

    def _publish_close(self, raw, intent):
        self._publish(intent, Source.pending(raw))
        return self._complete(intent.ledger.raw, failing=True)

    def _supersede(self, raw, reason, status, build):
        prepared = self._rehold(raw, reason)
        if isinstance(prepared, Result):
            return prepared
        target, observed, created = prepared
        try:
            intent = self._guarded(raw, created, lambda: _outcome(build, target, observed))
        except Refused as error:
            raise Blocked('%s; the reducer refused the superseding close: %s' % (reason, describe(error))) from None
        if isinstance(intent, reducer.Fence):
            return self._fence(raw, '%s; %s' % (reason, intent.reason), lambda: self._drop_created(raw, created))
        result = self._guarded(raw, created, lambda: self._publish_close(raw, intent))
        return Result(status if result.status == 'committed' else result.status, result.ledger,
                      '; '.join(part for part in (reason, result.reason) if part))

    def _close(self, raw, reason, status, **change):
        def build(target, observed):
            return reducer.supersede(raw, self.resolver, generation=self._nonce(), transaction=self._nonce(), wal_id=self._nonce(),
                                     cause='failure', owner=decode_ledger(raw).value()['state']['owner'], holds=target,
                                     observed=observed, episode_id=_episode(raw, self._nonce), **change)
        return self._supersede(raw, reason, status, build)

    def _fail(self, raw, reason):
        def build(target, observed):
            return reducer.classify_failure(raw, self.resolver, generation=self._nonce(), transaction=self._nonce(), wal_id=self._nonce(),
                                            holds=target, observed=observed)
        return self._supersede(raw, reason, 'blocked', build)
