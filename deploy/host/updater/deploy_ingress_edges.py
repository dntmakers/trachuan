import os
from types import SimpleNamespace

from . import deploy_ingress_owed as owed
from .deploy_host_admin import stop_edge_for_interrupted_install
from .deploy_host_caddy import EDGE_UNITS, UNIT_INTERFACE, unit_property
from .deploy_ingress_codec import decode_ledger
from .deploy_ingress_elect import boot_id
from .deploy_ingress_files import open_directory
from .deploy_ingress_gate_rules import election_current, helper_current
from .deploy_ingress_holds import CANONICAL, MARKERS, STATE, Holds
from .deploy_ingress_journal import LIMIT, NAME
from .deploy_ingress_legacy import DEPLOY, ledger_exists
from .deploy_ingress_private import PrivateFile
from .deploy_ingress_projection import Projections
from .deploy_ingress_closing import (HOLD_FAILED, MODE_UNREADABLE, RECORD_UNREMOVABLE, RECORD_UNWRITABLE, STOP_FAILED, STOPPED_STATES, UNPROVEN, ClosingBlocked, EdgeStopUnproven, ModeUnreadable, RecordUnwritable,
                                     StopUnproven, UnreachableHost, closers, closing, failure_of, interrupt_among, prioritized, run_closers, without_closers, words)
from .deploy_io import CommandError, StopRequested, interrupt_of, interrupted, stop


EDGES = ('caddy', 'cloudflared')
CONNECTOR = ('cloudflared',)
PUBLIC = ('deploy', 'restore')
PUBLIC_FILES = tuple(CANONICAL[name] for name in PUBLIC)
LEGACY_FILES = (*PUBLIC_FILES, MARKERS + '/restore-hold')
RESTORE_FILES = (CANONICAL['restore'], MARKERS + '/restore-hold')
FORCED = {'deploy': EDGES, 'restore': EDGES, 'operator': CONNECTOR}
OWNER_HELD = frozenset(('hold', 'ledger', 'enabled'))
BROKEN_CLOSURE = ('unreadable', 'projection')


def _mode(root_fd, owner, group):
    store = Projections(root_fd, owner, group)
    try:
        record = store.read()
    finally:
        store.close()
    return None if record is None else record.value()['mode']


def _present(root_fd, owner, group, names):
    state = open_directory(root_fd, STATE, owner, group=group)
    try:
        for name in names:
            try:
                os.stat(name, dir_fd=state, follow_symlinks=False)
            except FileNotFoundError:
                continue
            return True
        return False
    finally:
        os.close(state)


def _marker_held(root_fd, owner, group, names=PUBLIC):
    with Holds(root_fd, owner, group) as holds:
        return any(holds.marker(name) is not None for name in names)


def _phase(root_fd, owner):
    directory = open_directory(root_fd, DEPLOY, owner)
    try:
        raw = PrivateFile(directory, NAME, LIMIT, owner, 'ledger').current()
    finally:
        os.close(directory)
    return None if raw is None else decode_ledger(raw).value()['state']['phase']


def _connector(root_fd, owner, group):
    try:
        with Holds(root_fd, owner, group) as holds:
            status = holds.check()
    except (OSError, ValueError):
        status = 255
    return None if status == 0 else 'hold' if status == 75 else 'unreadable'


def _caddy(root_fd, owner, group, legacy=LEGACY_FILES, names=PUBLIC):
    try:
        mode = _mode(root_fd, owner, group)
    except (OSError, ValueError):
        return 'unreadable'
    if mode not in ('legacy', 'enabled'):
        return 'projection'
    try:
        if mode == 'legacy':
            held = _present(root_fd, owner, group, legacy)
        else:
            held = (_present(root_fd, owner, group, tuple(CANONICAL[name] for name in names))
                    or _marker_held(root_fd, owner, group, names))
        if held:
            return 'hold'
    except (OSError, ValueError):
        return 'unreadable'
    if mode == 'enabled' or ledger_exists(root_fd, owner):
        try:
            phase = _phase(root_fd, owner)
        except (OSError, ValueError):
            return 'unreadable'
        if phase != 'open':
            return 'ledger'
    return None


def closure(paths):
    owner, group = paths.trusted_owner, paths.trusted_group
    try:
        root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    except OSError:
        return 'unreadable', EDGES
    try:
        reason = _caddy(root_fd, owner, group)
        if reason is not None:
            return reason, EDGES
        reason = _connector(root_fd, owner, group)
        return reason, (CONNECTOR if reason else ())
    finally:
        os.close(root_fd)


def _gate_refusal(root_fd, paths):
    owner, group = paths.trusted_owner, paths.trusted_group
    store = Projections(root_fd, owner, group)
    try:
        try:
            record = store.read()
        except (OSError, ValueError):
            return 'unreadable', None
        if record is None or record.value()['mode'] not in ('legacy', 'enabled'):
            return 'projection', None
        mode = record.value()['mode']
        if not election_current(store, record, lambda: boot_id(paths.root)):
            return 'election', mode
        if not helper_current(root_fd, owner, group, record):
            return 'helper', mode
    finally:
        store.close()
    return _caddy(root_fd, owner, group, RESTORE_FILES, ('restore',)), mode


def gate_refusal(paths):
    try:
        root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    except OSError:
        return 'unreadable'
    try:
        reason, mode = _gate_refusal(root_fd, paths)
        return 'enabled' if reason is None and mode != 'legacy' else reason
    except Exception:
        return 'unreadable'
    finally:
        os.close(root_fd)


def owner_held(reason):
    return reason in OWNER_HELD


def _running(host, name):
    try:
        return unit_property(host, EDGE_UNITS[name], UNIT_INTERFACE, 'ActiveState', 's') not in STOPPED_STATES
    except (CommandError, OSError, ValueError) as error:
        if interrupted(error):
            raise
        return True


def ensure_edges_closed(host, forced=()):
    reason, required = closure(host.paths)
    stopped, errors = False, []
    covered = [name for name in EDGES if name in required or name in forced]
    for name in covered:
        try:
            running = _running(host, name)
        except Exception as error:
            running = True
            errors.append(error)
        try:
            stop_edge_for_interrupted_install(host, name)
            stopped = stopped or running
        except Exception as error:
            errors.append(error)
    failure = failure_of(errors)
    if failure is not None:
        host.proven = False
        raise EdgeStopUnproven('edge stop unproven: ' + str(failure)) from failure
    if len(covered) == len(EDGES):
        host.proven, host.unverified_ingress = True, False
    return (reason or 'hold') if stopped else None


def prove_stopped(host):
    if stop.requested():
        host.proven = False
        raise EdgeStopUnproven('edge stop unproven: stop requested') from StopRequested('updater interrupted')
    ensure_edges_closed(host, EDGES)


def mode_of(paths):
    try:
        root_fd = os.open(paths.root, os.O_RDONLY | os.O_DIRECTORY)
    except OSError:
        return None
    try:
        return _mode(root_fd, paths.trusted_owner, paths.trusted_group) or 'absent'
    except (OSError, ValueError):
        return None
    finally:
        os.close(root_fd)


def hold_probe(paths):
    try:
        return 'present' if paths.hold.exists() else 'absent'
    except OSError:
        return 'unreadable'


def hold_present(paths):
    return hold_probe(paths) == 'present'


def hold_maybe(paths):
    return hold_probe(paths) != 'absent'


def persisted(paths):
    return hold_present(paths) or owed.intent_state(paths) == 'opening'


def record_first(host):
    paths = host.paths
    mode = mode_of(paths)
    if hold_present(paths) or mode == 'enabled':
        return mode, None
    try:
        owed.intend(paths)
    except Exception as error:
        return mode, error
    return mode, None


def closer_failure(name, error):
    wrapped = ClosingBlocked(UNPROVEN if isinstance(error, EdgeStopUnproven) else name)
    wrapped.__cause__ = error
    return wrapped


class Closed:
    def __init__(self, steps, errors, unwritten, written, readable, proven):
        self.steps, self.errors, self.unwritten, self.proven = steps, errors, unwritten, proven
        self.fatal = unwritten is not None and not written
        self.unreadable = not readable

    def late(self):
        return interrupt_among([*self.errors, self.unwritten])

    def failed(self):
        return next(((name, error) for name, error in zip(self.steps, self.errors) if error is not None), None)

    def stopping(self):
        if self.proven:
            return None
        refused = self.errors[-1] is not None and not isinstance(self.errors[-1], EdgeStopUnproven)
        return StopUnproven('caddy stop failed' if refused else 'caddy stop unproven')

    def blocked(self):
        return prioritized(self.late(), self.fatal, [self.stopping()], self.unreadable)

    def failure(self):
        found = prioritized(self.late(), self.fatal, [*self.errors, self.stopping()], self.unreadable)
        if found is None or isinstance(found, ClosingBlocked) or interrupt_of(found) is not None:
            return found
        return closer_failure(next((name for name, error in zip(self.steps, self.errors) if error is found), STOP_FAILED), found)


def begin_close(host):
    host.proven, host.closes, host.last_close = False, host.closes + 1, None
    return record_first(host)


def close_edges(host, interrupted_install=False):
    mode, unwritten = begin_close(host)
    hold_action, stop_action = closers(host, interrupted_install)
    steps = ([(HOLD_FAILED, hold_action)] if mode is not None else []) + [(STOP_FAILED, stop_action)]
    host.recorded = (mode, unwritten)
    try:
        errors = run_closers([action for _, action in steps])
    finally:
        host.recorded = None
    host.last_close = Closed([name for name, _ in steps], errors, unwritten, persisted(host.paths), mode is not None, host.proven)
    host.last_close.held = hold_present(host.paths)
    return host.last_close


def describe_close(host, closed=None, style='cause'):
    paths = host.paths
    errors = dict(zip(closed.steps, closed.errors)) if closed else {}
    return words(SimpleNamespace(
        held=hold_present(paths), recorded=owed.intent_state(paths) == 'opening', hold_error=errors.get(HOLD_FAILED),
        stop_error=errors.get(STOP_FAILED), unreadable=bool(closed and closed.unreadable),
        unwritten=bool(closed and closed.unwritten is not None), proven=host.proven), style)


def closing_lead(host, reason):
    if isinstance(host, UnreachableHost):
        outcome = 'ingress hold failed'
    elif host.last_close is None and not host.announce:
        return reason
    else:
        outcome = describe_close(host, host.last_close, 'stop' if host.announce else 'cause')
    if not outcome:
        return reason
    if outcome == 'caddy stopped':
        return '; '.join(part for part in (reason, outcome) if part)
    rest = without_closers(reason)
    return 'ingress close failed: ' + outcome + ('; ' + rest if rest else '')


def edge_started(host, caddy=True, unverified=True):
    host.proven = False
    if caddy:
        host.last_close = None
        if unverified:
            host.unverified_ingress, host.edge_cancelled = True, False


def note_hold_close(host, failure, stop, mode, unwritten):
    if host.recorded is None:
        steps = [HOLD_FAILED, STOP_FAILED] if mode is not None else [STOP_FAILED]
        host.last_close = Closed(steps, [failure, stop][-len(steps):], unwritten, persisted(host.paths), mode is not None, host.proven)
        host.last_close.held = hold_present(host.paths)


def hold_failure(host, errors, failure, mode, stop, unwritten):
    if failure is not None and not isinstance(failure, Exception):
        return failure
    late = next((error for error in (*errors, stop) if interrupt_of(error) is not None), None)
    fatal = unwritten is not None and not persisted(host.paths)
    return prioritized(late, fatal, [failure, stop], mode is None)


def edges_closed(host, result):
    paths = host.paths
    state, mode = owed.intent_state(paths), mode_of(paths)
    if state is not None and mode == 'enabled':
        try:
            owed.abandon_intent(paths)
        except Exception as error:
            if interrupted(error):
                raise
            result.write('failed', 'holds', RECORD_UNREMOVABLE)
            return False, None
        state = None
    reason, required = closure(paths)
    broken = reason if reason in BROKEN_CLOSURE and 'caddy' in required else None
    held = mode != 'enabled' and (broken is not None or state == 'unsafe' or (state == 'opening' and not hold_present(paths)))
    unreadable = False
    if held:
        closed = close_edges(host)
        unreadable = closed.unreadable
        late = closed.late()
        if late is not None:
            raise late
        if closed.fatal:
            result.write('failed', 'holds', RECORD_UNWRITABLE)
            return False, None
        failure = closed.failed()
        if failure is not None:
            name, error = failure
            result.write('failed', 'holds', closer_failure(name, error).args[0])
            return False, None
    if stop.requested():
        raise StopRequested('updater interrupted')
    try:
        stopped = ensure_edges_closed(host)
    except EdgeStopUnproven as error:
        if interrupted(error):
            raise interrupt_of(error)
        result.write('failed', 'holds', UNPROVEN)
        return False, None
    if unreadable:
        result.write('failed', 'holds', MODE_UNREADABLE)
        return False, broken
    stopped = (reason or 'unfinished reopen') if held else stopped
    if stopped is not None:
        result.append(dict(level='warning', step='holds', message='edges stopped: ' + stopped))
    return True, broken
