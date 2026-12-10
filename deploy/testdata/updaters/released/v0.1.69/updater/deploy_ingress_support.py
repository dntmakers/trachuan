from dataclasses import dataclass
import os
from pathlib import Path
import stat

from .deploy_ingress_attempt import AttemptStore
from .deploy_ingress_codec import build, digest
from .deploy_ingress_deploy_lock import held
from .deploy_ingress_lock import Site, acquire
from .deploy_ingress_projection import Projections
from .deploy_ingress_files import Missing, Unreadable, open_directory, open_file, read_stable
from .deploy_ingress_receipt import CONTRACT, NEVER_ENABLED, receipt_digest, receipt_enables
from .deploy_ingress_tree import bundle_matches, valid
from .deploy_io import CommandError, decode
from .deploy_state import STATE_LIMIT, State, digest as retained_hash


HOLDS_WAIT = 30
DEPLOY = ('var', 'lib', 'trachuan-deploy')


class SupportRefused(ValueError):
    pass


class NotRetained(SupportRefused):
    pass


@dataclass(frozen=True)
class Plan:
    outcome: str
    record: object = None
    delete_attempt: bool = False


def selection_digest(selection):
    return digest(selection.receipt() or NEVER_ENABLED)


def read_state(root_fd, owner=0):
    try:
        directory = open_directory(root_fd, DEPLOY, owner)
    except Missing:
        return None
    try:
        fd = open_file('state.json', directory, 'state')
        if fd is None:
            return None
        try:
            def check(info):
                if not stat.S_ISREG(info.st_mode):
                    raise Unreadable('unsafe', 'unsafe state', info)
            _, raw = read_stable(fd, STATE_LIMIT, 'state', check)
        finally:
            os.close(fd)
    finally:
        os.close(directory)
    return State(Path('/var/lib/trachuan-deploy/state.json'), decode(raw, 'state'))


def retained_files(store, release):
    if not retained_hash(release):
        raise ValueError('invalid retained hash')
    try:
        os.lstat(store.directory / release)
    except FileNotFoundError:
        return None
    try:
        return store.load(release).files
    except CommandError as error:
        raise ValueError('retained release verification failed: ' + str(error)) from error


def _matcher(load_bundle, support):
    def matches(release):
        files = load_bundle(release)
        return files is not None and bundle_matches(files, support)
    return matches


def bound_manifest(data, matches):
    journal = data['journal']
    status = None if journal is None else journal['status']
    fixed = {'started': 'target', 'recovering': 'previous'}.get(status)
    if fixed is not None:
        manifest = journal[fixed]
        if not matches(manifest):
            raise NotRetained('retained bundle does not match installed support')
        return manifest
    releases = [data['active']] + ([] if journal is None else [journal['target'], journal['previous']])
    for manifest in dict.fromkeys(releases):
        if matches(manifest):
            return manifest
    raise NotRetained('no retained bundle matches installed support')


def _seed(state, receipt, manifest, support):
    value = receipt()
    if receipt_enables(value):
        raise SupportRefused('projection missing after enabled history')
    return build('CapabilitySelection', dict(version=1, contract=CONTRACT, mode='legacy', selection=receipt_digest(value),
                                             manifest=manifest, helper=support.helper, updater=support.updater,
                                             floor=str(state.data.get('release_floor', 0))))


def _blocked(state, attempt, support):
    value = attempt.value()
    return build('CapabilitySelection', dict(version=1, contract=CONTRACT, mode='blocked', selection=value['selection'],
                                             manifest=value['manifest'], helper=support.helper, updater=support.updater,
                                             floor=str(state.data.get('release_floor', 0))))


def _load_attempt(attempts):
    try:
        return attempts.load(), False
    except Unreadable as error:
        if error.reason in ('io', 'denied'):
            raise
        return None, True


def attempt_action(attempt, malformed, current, state, receipt):
    mode = None if current is None else current.value()['mode']
    if attempt is None:
        if mode is None and malformed:
            raise SupportRefused('unreadable attempt record blocks a legacy seed')
        if mode == 'legacy' and receipt_enables(receipt()):
            raise SupportRefused('legacy projection beside enabled history without a valid attempt record')
        return 'delete' if malformed and mode in ('legacy', 'enabled') else 'none'
    record = attempt.value()
    if mode == 'enabled':
        return 'delete'
    if mode == 'blocked':
        return 'none'
    value = receipt()
    covering = receipt_digest(value) == record['selection']
    if mode == 'legacy' and not receipt_enables(value):
        return 'delete'
    if covering or (mode is None and not receipt_enables(value)):
        if state is None:
            raise SupportRefused('attempt record without state')
        return 'rebuild'
    raise SupportRefused('receipt neither covers the attempt nor is never-enabled')


def _read_attempt(root_fd, owner, site):
    try:
        attempts = AttemptStore(root_fd, owner, site=site)
    except Missing:
        return None, False
    try:
        return _load_attempt(attempts)
    finally:
        attempts.close()


def _support_projection(current, state, support, load_bundle):
    value = current.value()
    if value['mode'] == 'blocked':
        return build('CapabilitySelection', dict(value, helper=support.helper, updater=support.updater))
    manifest = bound_manifest(state.data, _matcher(load_bundle, support))
    return build('CapabilitySelection', dict(value, helper=support.helper, updater=support.updater, manifest=manifest))


def plan(root_fd, support, *, owner=0, group=0, load_bundle, receipt):
    state = read_state(root_fd, owner)
    site = Site(root_fd, owner)
    store = Projections(root_fd, owner, group)
    try:
        attempt, malformed = _read_attempt(root_fd, owner, site)
        if attempt is None and not malformed and state is None:
            return Plan('absent')
        current = store.read()
        action = attempt_action(attempt, malformed, current, state, receipt)
        if action == 'rebuild':
            return Plan('rebuilt', _blocked(state, attempt, support))
        delete = action == 'delete'
        if state is None:
            return Plan('absent', None, delete)
        if current is None:
            manifest = bound_manifest(state.data, _matcher(load_bundle, support))
            return Plan('seeded', _seed(state, receipt, manifest, support), delete)
        record = _support_projection(current, state, support, load_bundle)
        if current.raw == record.raw and current.source_sha256 == record.sha256:
            return Plan('unchanged', None, delete)
        return Plan('updated', record, delete)
    finally:
        store.close()
        site.close()


def apply(root_fd, planned, *, owner=0, group=0):
    if planned.delete_attempt:
        site = Site(root_fd, owner)
        try:
            attempts = AttemptStore(root_fd, owner, site=site)
            try:
                with acquire(root_fd, owner, timeout=HOLDS_WAIT) as lock:
                    attempts.delete(lock)
            finally:
                attempts.close()
        finally:
            site.close()
    if planned.record is not None:
        store = Projections(root_fd, owner, group)
        try:
            with acquire(root_fd, owner, timeout=HOLDS_WAIT) as lock:
                store.withdraw(lock)
                store.write(planned.record, lock)
        finally:
            store.close()


def refresh(root_fd, root, version, *, owner=0, group=0, environ, load_bundle, receipt):
    with held(root_fd, owner, environ=environ):
        planned = plan(root_fd, valid(root_fd, version, owner, group), owner=owner, group=group,
                       load_bundle=load_bundle, receipt=receipt)
        apply(root_fd, planned, owner=owner, group=group)
        return planned.outcome


def pinned_releases(root_fd, owner=0, group=0):
    site = Site(root_fd, owner)
    store = Projections(root_fd, owner, group)
    try:
        attempts = AttemptStore(root_fd, owner, site=site)
        try:
            attempt = attempts.load()
        finally:
            attempts.close()
        current = store.read()
    finally:
        store.close()
        site.close()
    pinned = set()
    if attempt is not None:
        pinned.add(attempt.value()['manifest'])
    if current is not None and current.value()['mode'] == 'blocked':
        pinned.add(current.value()['manifest'])
    return pinned
