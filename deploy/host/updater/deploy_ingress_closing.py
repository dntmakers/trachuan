from .deploy_io import StopRequested, interrupt_of


class EdgeStopUnproven(ValueError):
    pass


class Closer(str):
    pass


class Reason(str):
    closers = ()


def reasons(*parts):
    kept, segments = [part for part in parts if part], []
    for segment in (word for part in kept for word in str(part).split('; ')):
        if segment and segment not in segments:
            segments.append(segment)
    text = Reason('; '.join(segments))
    text.closers = tuple(closer for part in kept for closer in (
        part.closers if isinstance(part, Reason) else (part,) if isinstance(part, Closer) else ()))
    return text


class ReasonError(ValueError):
    def __str__(self):
        reason = self.args[0] if self.args else ''
        return reason if isinstance(reason, (Closer, Reason)) else str(reason)


class ClosingBlocked(ReasonError):
    def __str__(self):
        reason = self.args[0] if self.args else ''
        return reason if isinstance(reason, (Closer, Reason)) else Closer(reason)


class RecordUnwritable(ClosingBlocked):
    pass


class ModeUnreadable(ClosingBlocked):
    pass


class StopUnproven(ClosingBlocked):
    pass


HOLD_FAILED = Closer('deploy hold unavailable')
STOP_FAILED = Closer('edge stop failed')
UNPROVEN = Closer('edge stop unproven')
RECORD_UNWRITABLE = Closer('reopen record unwritable')
RECORD_UNREMOVABLE = Closer('reopen record unremovable')
MODE_UNREADABLE = Closer('projection mode unreadable; edges stopped')


def closers(host, interrupted_install=False):
    if interrupted_install:
        return host.hold_for_interrupted_install, host.stop_edges_for_interrupted_install
    return host.hold, host.cancel_edge


def run_closers(actions):
    errors = []
    for action in actions:
        try:
            action()
            errors.append(None)
        except Exception as error:
            errors.append(error)
    return errors


def interrupt_among(errors):
    return next((root for root in map(interrupt_of, errors) if root is not None), None)


def failure_of(errors):
    return interrupt_among(errors) or next((error for error in errors if error is not None), None)


def closing(*actions):
    return interrupt_among(run_closers(actions))


def prioritized(late, fatal, errors, unreadable):
    if late is not None:
        return late
    if fatal:
        return RecordUnwritable(RECORD_UNWRITABLE)
    ordinary = next((error for error in errors if error is not None), None)
    if ordinary is not None:
        return ordinary
    return ModeUnreadable(MODE_UNREADABLE) if unreadable else None


STOPPED_STATES = ('inactive', 'failed')


def unit_stopped(active, pid, control=0):
    return active in STOPPED_STATES and pid == 0 and control == 0


def words(facts, style):
    refused = facts.stop_error is not None and not isinstance(facts.stop_error, EdgeStopUnproven) and not isinstance(facts.stop_error, (StopRequested, InterruptedError))
    if style == 'reopen':
        if not facts.proven:
            return 'ingress may be open unverified'
        if facts.held:
            return 'deploy hold kept'
        return 'edges stopped without a hold; reopen record kept' if facts.recorded else (
            'edges stopped without a hold or a reopen record')
    stop = 'caddy stopped' if facts.proven else 'caddy stop failed' if refused else 'caddy stop unproven'
    hold = []
    if facts.held:
        hold = ['ingress hold set'] if facts.hold_error is not None and style == 'stop' else []
    else:
        hold = ['projection mode unreadable; no hold set' if facts.unreadable else 'ingress hold failed']
        if facts.recorded:
            hold.append('reopen record kept')
        elif facts.unwritten:
            hold.append('reopen record unwritable')
    pieces = hold + ([stop] if style == 'stop' or stop != 'caddy stopped' else [])
    return '; '.join(pieces) or None


def without_closers(reason):
    parts = str(reason).split('; ')
    for closer in [reason] if isinstance(reason, Closer) else getattr(reason, 'closers', ()):
        words = str(closer).split('; ')
        for index in range(len(parts) - len(words) + 1):
            if parts[index:index + len(words)] == words:
                del parts[index:index + len(words)]
                break
    return '; '.join(part for part in parts if part)


class UnreachableHost:
    last_close = None
    announce = False
