from contextlib import contextmanager
from dataclasses import dataclass
import os
from pathlib import Path
import stat
import sys
from typing import Callable

from .deploy_ingress_deploy_lock import held
from .deploy_ingress_elect import boot_id, elect
from .deploy_ingress_failures import describe
from .deploy_ingress_hold_command import clear_command, set_command
from .deploy_ingress_holds import CANONICAL, Holds, ProjectionUnreadable
from .deploy_ingress_lock import acquire
from .deploy_ingress_receipt import read_receipt
from .deploy_ingress_support import HOLDS_WAIT, refresh, retained_files


COMMANDS = ('hold', 'ingress-support', 'elect-ingress')


@dataclass(frozen=True)
class Context:
    root: Path
    owner: int
    group: int
    environ: dict
    load_bundle: Callable
    contracts: Callable
    boot: Callable
    receipt: Callable
    runner: Callable
    executor: Callable


def _store(root, owner, group, runner, candidate=None):
    from .deploy_store import Paths, Store
    from .deploy_verify import candidate_policy, policy
    paths = Paths(root)
    paths.trusted_owner, paths.trusted_group = owner, group
    if candidate is not None:
        return Store(paths, candidate_policy(candidate, owner), runner), None
    info = paths.policy.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != owner or stat.S_IMODE(info.st_mode) != 0o644:
        raise ValueError('unsafe updater configuration permissions')
    rules = policy(paths.policy)
    return Store(paths, rules, runner), rules


def _bundles(root, owner, group, candidate=None):
    from .deploy_io import command
    store = _store(root, owner, group, command, candidate)[0]
    return lambda release: retained_files(store, release)


@contextmanager
def _executor(ctx, root_fd, host, lock):
    from .deploy_ingress_exec_adapter import HostServices
    from .deploy_ingress_exec_services import PRODUCTION_ALIASES
    from .deploy_ingress_executor import Executor
    from .deploy_ingress_objects import ProtectedStores
    from .deploy_secrets import Secrets
    from .deploy_state import State
    store, rules = _store(ctx.root, ctx.owner, ctx.group, host.runner)
    state = State(host.paths.state / 'state.json')
    host.installed_candidate = lambda: store.installed(state)
    with ProtectedStores(root_fd, ctx.owner) as stores:
        executor = Executor(root_fd, stores, HostServices(host, store, Secrets(state, host, rules)), PRODUCTION_ALIASES,
                            acquire=lock, owner=ctx.owner, group=ctx.group)
        try:
            yield executor
        finally:
            executor.close()


def _contracts(root, owner):
    from .deploy_contract import Contracts
    from .deploy_run import SUPPORTED_CONTRACTS
    from .deploy_store import Paths
    return Contracts(Paths(root), SUPPORTED_CONTRACTS, owner)


def _receipt(root_fd, owner):
    return lambda: read_receipt(root_fd, owner)


def context():
    from .deploy_io import command
    return Context(root=Path('/'), owner=0, group=0, environ=os.environ, load_bundle=_bundles, contracts=_contracts,
                   boot=boot_id, receipt=_receipt, runner=command, executor=_executor)


def register(subcommands):
    hold = subcommands.add_parser('hold')
    actions = hold.add_subparsers(dest='hold_action', required=True)
    for action in ('set', 'clear'):
        actions.add_parser(action).add_argument('name', choices=tuple(CANONICAL))
    actions.add_parser('reconcile')
    subcommands.add_parser('ingress-support').add_argument('--policy', type=Path)
    subcommands.add_parser('elect-ingress').add_argument('--installer', action='store_true')


def _hold(ctx, root_fd, args):
    if args.hold_action == 'set':
        return set_command(ctx, root_fd, args.name)
    if args.hold_action == 'clear':
        return clear_command(ctx, root_fd, args.name)
    with Holds(root_fd, ctx.owner, ctx.group) as holds:
        with held(root_fd, ctx.owner, environ=ctx.environ), acquire(root_fd, ctx.owner, timeout=HOLDS_WAIT) as lock:
            try:
                holds.reconcile(lock)
            except ProjectionUnreadable:
                print('deploy: hold reconcile closed every hold but failed: projection unreadable', file=sys.stderr)
                return 1
    return 0


def _support(ctx, root_fd, version, candidate=None):
    loaders = []

    def load(release):
        if not loaders:
            extra = () if candidate is None else (candidate,)
            loaders.append(ctx.load_bundle(ctx.root, ctx.owner, ctx.group, *extra))
        return loaders[0](release)
    refresh(root_fd, ctx.root, version, owner=ctx.owner, group=ctx.group, environ=ctx.environ, load_bundle=load,
            receipt=ctx.receipt(root_fd, ctx.owner))
    return 0


def _elect(ctx, root_fd, version, installer):
    outcome, reason = elect(root_fd, ctx.root, version, owner=ctx.owner, group=ctx.group, environ=ctx.environ,
                            contracts=ctx.contracts(ctx.root, ctx.owner), boot=lambda: ctx.boot(ctx.root),
                            owe=not installer)
    if outcome == 'closed':
        print('deploy: elect-ingress completed closed: ' + reason, file=sys.stderr)
    return 0


def run(args, version):
    ctx = context()
    try:
        if args.command != 'hold' and version is None:
            raise ValueError('install-time commands run only through the launcher')
        root_fd = os.open(ctx.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            if args.command == 'hold':
                return _hold(ctx, root_fd, args)
            if args.command == 'ingress-support':
                return _support(ctx, root_fd, version, args.policy)
            return _elect(ctx, root_fd, version, args.installer)
        finally:
            os.close(root_fd)
    except (OSError, ValueError) as error:
        print('deploy: %s failed: %s' % (args.command, describe(error)), file=sys.stderr)
        return 1
