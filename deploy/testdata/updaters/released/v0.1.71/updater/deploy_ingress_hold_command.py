from contextlib import ExitStack
import os
import sys

from . import deploy_ingress_owed as owed
from .deploy_host import Host
from .deploy_host_holds import hold_canonical_absent
from .deploy_ingress_deploy_lock import DeployLockError, held
from .deploy_ingress_edges import FORCED, EdgeStopUnproven, ensure_edges_closed
from .deploy_ingress_exec_rules import set_hold
from .deploy_ingress_failures import describe
from .deploy_ingress_files import open_directory
from .deploy_ingress_holds import CANONICAL, STATE, Holds
from .deploy_ingress_legacy import ledger_exists, ledger_present
from .deploy_ingress_lock import acquire
from .deploy_ingress_manual import ManualRefused, manual_clear
from .deploy_ingress_support import HOLDS_WAIT
from .deploy_io import Lock
from .deploy_store import Paths


def host(ctx):
    paths = Paths(ctx.root)
    paths.trusted_owner, paths.trusted_group = ctx.owner, ctx.group
    return Host(paths, ctx.runner)


def _report(action, message):
    print('deploy: hold %s %s' % (action, message), file=sys.stderr)


def _locked_set(ctx, root_fd, name):
    with Holds(root_fd, ctx.owner, ctx.group) as holds, acquire(root_fd, ctx.owner, timeout=HOLDS_WAIT) as lock:
        if name == 'deploy':
            set_hold(holds, name, lock, root_fd=root_fd, owner=ctx.owner, group=ctx.group)
        else:
            holds.set(name, lock)


def _present(ctx, root_fd, name):
    try:
        state = open_directory(root_fd, STATE, ctx.owner, group=ctx.group)
        try:
            os.stat(CANONICAL[name], dir_fd=state, follow_symlinks=False)
            return 'hold present'
        except FileNotFoundError:
            pass
        finally:
            os.close(state)
        with Holds(root_fd, ctx.owner, ctx.group) as holds:
            return 'hold not written' if holds.marker(name) is None else 'hold marker present'
    except (OSError, ValueError):
        return 'hold state unknown'


def set_command(ctx, root_fd, name):
    edges, failure = host(ctx), None
    try:
        _locked_set(ctx, root_fd, name)
    except BaseException as error:
        if name == 'deploy':
            try:
                hold_canonical_absent(edges.paths)
            except Exception:
                pass
        if not isinstance(error, Exception):
            try:
                ensure_edges_closed(edges, FORCED[name])
            except Exception:
                pass
            raise
        failure = error
    try:
        ensure_edges_closed(edges, FORCED[name])
        stop = None
    except EdgeStopUnproven as error:
        stop = error
    if failure is None and stop is None:
        return 0
    state = 'hold written' if failure is None else _present(ctx, root_fd, name)
    if failure is not None:
        _report('set ' + name, 'failed: %s; %s' % (describe(failure), state))
    if stop is not None:
        _report('set ' + name, 'failed: %s; %s' % (stop, state))
    return 1


def _release(ctx, root_fd, lock):
    owed.released_by_operator(owed.at_root(ctx.root, ctx.owner, ctx.group), root_fd, lock)


def _manual(ctx, root_fd, fd):
    edges = host(ctx)

    def lock():
        return acquire(root_fd, ctx.owner, timeout=HOLDS_WAIT)
    try:
        with Lock(edges.paths.backup_lock, create=False):
            edges.deploy_lock_fd = fd
            try:
                with ctx.executor(ctx, root_fd, edges, lock) as executor:
                    result = manual_clear(executor, lock)
            finally:
                edges.deploy_lock_fd = None
    except ManualRefused as error:
        _report('clear deploy', 'refused: %s; nothing written' % describe(error))
        return 1
    except Exception as error:
        _report('clear deploy', 'failed: %s' % describe(error, str(error) or type(error).__name__))
        return 1
    if result.status != 'committed':
        _report('clear deploy', 'failed: ledger %s: %s' % (result.status, result.reason))
        return 1
    failures = []
    try:
        ensure_edges_closed(edges)
    except EdgeStopUnproven as error:
        failures.append(str(error))
    try:
        with acquire(root_fd, ctx.owner, timeout=HOLDS_WAIT) as lock:
            _release(ctx, root_fd, lock)
    except (OSError, ValueError) as error:
        failures.append('reopen record not released: ' + describe(error))
    if failures:
        _report('clear deploy', 'failed: %s; ledger blocked manual' % '; '.join(failures))
        return 1
    return 0


def clear_command(ctx, root_fd, name):
    with ExitStack() as stack:
        if name == 'deploy':
            try:
                fd = stack.enter_context(held(root_fd, ctx.owner, environ=ctx.environ))
            except DeployLockError as error:
                _report('clear deploy', 'failed: %s' % describe(error))
                return 1
            try:
                present = ledger_present(root_fd, ctx.owner)
            except (OSError, ValueError):
                _report('clear deploy', 'refused: ledger presence unknown; nothing written')
                return 1
            try:
                owed.require_removable(owed.at_root(ctx.root, ctx.owner, ctx.group))
            except (OSError, ValueError) as error:
                _report('clear deploy', 'refused: reopen record not removable: %s; nothing written' % describe(error))
                return 1
            if present:
                return _manual(ctx, root_fd, fd)
        try:
            with Holds(root_fd, ctx.owner, ctx.group) as holds, acquire(root_fd, ctx.owner, timeout=HOLDS_WAIT) as lock:
                if name == 'deploy':
                    if ledger_exists(root_fd, ctx.owner):
                        raise ValueError('ledger appeared; nothing written')
                    _release(ctx, root_fd, lock)
                holds.clear(name, lock)
        except (OSError, ValueError) as error:
            if name != 'deploy':
                raise
            _report('clear deploy', 'failed: %s' % describe(error))
            return 1
    return 0
