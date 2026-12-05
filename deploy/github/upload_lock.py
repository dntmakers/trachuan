from contextlib import contextmanager
from contextvars import ContextVar
import fcntl
import os
from pathlib import Path
import signal


LOCK_FDS = ContextVar('upload_lock_fds', default=())


def lock_fds():
    return LOCK_FDS.get()


@contextmanager
def upload_lock():
    home = os.environ.get('HOME')
    if not home:
        raise ValueError('HOME is required')
    directory = Path(home) / '.cache' / 'trachuan'
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    directory.chmod(0o700)
    descriptor = os.open(directory / 'corpus-upload.lock', os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(descriptor, 'w') as stream:
        try:
            fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ValueError('Another corpus upload holds the local lock') from None
        previous = signal.getsignal(signal.SIGTERM)

        def terminate(number, frame):
            raise SystemExit(128 + number)

        signal.signal(signal.SIGTERM, terminate)
        token = LOCK_FDS.set((descriptor,))
        try:
            yield
        finally:
            LOCK_FDS.reset(token)
            signal.signal(signal.SIGTERM, previous)
