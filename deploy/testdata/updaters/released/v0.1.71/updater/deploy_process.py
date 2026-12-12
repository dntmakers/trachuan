import os
import signal
import subprocess
import sys
import time


PERMISSION_EXIT_WAIT = 0.2


def group_permission_failure(process, error):
    from .deploy_io import CommandError
    if sys.platform != 'darwin':
        raise CommandError('process group cleanup failed', detail='process group signal denied') from error
    deadline = time.monotonic() + PERMISSION_EXIT_WAIT
    while True:
        try:
            exited = os.waitid(os.P_PID, process.pid, os.WEXITED | os.WNOHANG | os.WNOWAIT)
        except OSError as observe_error:
            raise CommandError('process group cleanup failed', detail='process state unknown') from observe_error
        if exited is not None:
            break
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise CommandError('process group cleanup failed', detail='process group signal denied') from error
        time.sleep(min(0.02, remaining))
    try:
        process.wait(timeout=0.2)
    except subprocess.TimeoutExpired as wait_error:
        raise CommandError('process group cleanup failed', detail='process did not exit') from wait_error
    try:
        os.killpg(process.pid, 0)
    except ProcessLookupError:
        return
    except OSError as probe_error:
        raise CommandError('process group cleanup failed', detail='process group state unknown') from probe_error
    raise CommandError('process group cleanup failed', detail='process group still exists') from error


def terminate(process):
    from .deploy_io import CommandError
    if process.returncode is not None:
        return
    try:
        os.killpg(process.pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    except PermissionError as error:
        return group_permission_failure(process, error)
    deadline = time.monotonic() + 0.2
    while time.monotonic() < deadline:
        if os.waitid(os.P_PID, process.pid, os.WEXITED | os.WNOHANG | os.WNOWAIT) is not None:
            break
        time.sleep(min(0.02, max(0, deadline - time.monotonic())))
    try:
        os.killpg(process.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    except PermissionError as error:
        return group_permission_failure(process, error)
    try:
        process.wait(timeout=0.2)
    except subprocess.TimeoutExpired as error:
        raise CommandError('process did not exit', detail='process did not exit') from error
