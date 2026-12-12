import os
import secrets

from . import deploy_ingress_reducer as reducer
from .deploy_ingress_closure import live_refs
from .deploy_ingress_codec import Invalid, build, decode_ledger, digest
from .deploy_ingress_exec_holds import CLEARING, HELD, create_pin, drop_pins, observe_pins
from .deploy_ingress_failures import fold_note
from .deploy_ingress_files import open_directory
from .deploy_ingress_journal import Journal
from .deploy_ingress_legacy import DEPLOY


class ManualRefused(ValueError):
    pass


def manual_intent(raw, resolver, *, marker, canonical, clearing, nonce):
    current = decode_ledger(raw)
    state = current.value()['state']
    change = dict(generation=nonce(), transaction=nonce(), owner='unowned', release='forbidden', phase='blocked',
                  blocked='manual', holds=dict(kind='none'), verification=None, admission=None, stability=None)
    if state['stability'] is not None and state['stability']['kind'] == 'stable':
        change['episode'] = dict(id=nonce(), attempts=0, known=True)
    target = dict(state, **change)
    live = live_refs(current, resolver)
    steps = [dict(kind='link-hold', target='marker', before=marker, after=clearing),
             dict(kind='unlink-hold', target='canonical', before=canonical),
             dict(kind='unlink-hold', target='marker', before=clearing)]
    wal = dict(id=nonce(), kind='clear', before=current.source_sha256, after=digest(target),
               prior_release=reducer.committed_release(current), detail=dict(kind='manual'), steps=steps, next=0,
               retain=dict(roots=[], objects=list(live.saved), pins=list(live.pins)))
    return reducer.validate_publish(current, build('Ledger', dict(version=1, state=target, wal=wal)), resolver)


def _committed(raw):
    if raw is None:
        raise ManualRefused('ledger absent')
    try:
        value = decode_ledger(raw).value()
    except Invalid:
        raise ManualRefused('ledger does not decode') from None
    if value['wal'] is not None:
        raise ManualRefused('ledger WAL still pending')
    if value['state']['blocked'] not in (None, 'manual'):
        raise ManualRefused('ledger blocked: ' + value['state']['blocked'])
    return value


def _prepare(executor, read, lock, nonce):
    stores, created = executor.stores, []
    try:
        raw = read(lock)
        observed, created = observe_pins(stores, _committed(raw), lock)
        clearing = create_pin(stores, CLEARING, lock)
        created.append(clearing['id'])
        canonical = observed['canonical']
        if canonical is None:
            canonical = create_pin(stores, HELD, lock)
            created.append(canonical['id'])
        intent = manual_intent(raw, executor.resolver, marker=observed['marker'], canonical=canonical, clearing=clearing,
                               nonce=nonce)
    except BaseException:
        drop_pins(stores, created, lock)
        raise
    return raw, intent, created


def _unpublished(executor, read, acquire, raw, created, error):
    try:
        lock = acquire()
        try:
            if read(lock) == raw:
                drop_pins(executor.stores, created, lock)
        finally:
            lock.release()
    except Exception as cleanup:
        fold_note(error, 'pin cleanup failed: %r' % cleanup)


def manual_clear(executor, acquire, nonce=None):
    nonce = nonce or (lambda: secrets.token_hex(32))
    executor.replay()
    directory = open_directory(executor.root_fd, DEPLOY, executor.owner)
    try:
        def read(lock):
            return Journal(directory, lock, executor.owner, site=executor.stores.site).read()
        lock = acquire()
        try:
            raw, intent, created = _prepare(executor, read, lock, nonce)
        finally:
            lock.release()
        try:
            return executor.run(intent)
        except BaseException as error:
            _unpublished(executor, read, acquire, raw, created, error)
            raise
    finally:
        os.close(directory)
