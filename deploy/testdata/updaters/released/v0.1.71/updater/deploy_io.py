from datetime import datetime, timezone
from contextlib import ExitStack
import fcntl
import json
import os
import re
from pathlib import Path
import subprocess
import selectors
import stat
import time
import tempfile

from .deploy_user import check_cancel, Unavailable, UserCommand, wrap
from .deploy_process import terminate


JSON_LIMIT = 1024 * 1024


def read_json_bytes(path, what, limit=JSON_LIMIT):
    with Path(path).open('rb') as source:
        data = source.read(limit + 1)
    if len(data) > limit:
        raise ValueError(what + ' too large')
    return data


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()


def bounded_int(value):
    if len(value.lstrip('-')) > 4300:
        raise ValueError('JSON integer too long')
    return int(value)


def parse_json(data, **options):
    return json.loads(data, parse_int=bounded_int, **options)


def decoder():
    return json.JSONDecoder(parse_int=bounded_int)


def decode(data, what):
    try:
        return parse_json(data)
    except (ValueError, RecursionError) as error:
        raise ValueError('invalid ' + what + ' JSON') from error


def sync_dir(path):
    descriptor = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


class NotSynced(OSError):
    pass


def atomic(path, data, mode=0o600):
    path = Path(path)
    descriptor, name = tempfile.mkstemp(prefix='.' + path.name + '.', dir=path.parent)
    try:
        with os.fdopen(descriptor, 'wb') as output:
            os.fchmod(output.fileno(), mode)
            output.write(data)
            output.flush()
            os.fsync(output.fileno())
        os.replace(name, path)
        try:
            sync_dir(path.parent)
        except OSError as error:
            raise NotSynced(error.errno, error.strerror, str(path)) from error
    finally:
        Path(name).unlink(missing_ok=True)


def now():
    return datetime.now(timezone.utc).isoformat(timespec='seconds').replace('+00:00', 'Z')


def remove(path):
    path = Path(path)
    try:
        path.unlink()
    except FileNotFoundError:
        return
    descriptor = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


class Busy(Exception):
    pass


class Lock:
    def __init__(self, path, create=True):
        self.path, self.create = path, create

    def __enter__(self):
        descriptor = os.open(self.path, (os.O_CREAT if self.create else 0) | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        self.file = os.fdopen(descriptor, 'r+')
        try:
            fcntl.flock(self.file, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as error:
            self.file.close()
            raise Busy('lock busy') from error
        return self

    def __exit__(self, *args):
        self.file.close()


class StopRequested(Exception):
    pass


class StopState:
    def __init__(self):
        self.flag = False

    def request(self):
        self.flag = True

    def requested(self):
        return self.flag

    def clear(self):
        self.flag = False


stop = StopState()


def check_stop():
    if stop.requested():
        raise StopRequested('updater interrupted')


class CommandError(Exception):
    def __init__(self, message, reason='failed', returncode=None, detail=None, code=None, safe=None):
        super().__init__(message)
        self.reason = reason
        self.returncode = returncode
        self.detail = detail
        self.code = code
        self.safe = safe


PROGRAMS = ('pg_restore', 'pg_dump', 'psql', 'createdb', 'dropdb', 'oras', 'cosign', 'podman', 'systemctl', 'curl')
STDERR_TAIL = ('oras', 'cosign')


def describe(args, stderr, returncode):
    names = [Path(arg).name for arg in args]
    known = [index for index, name in enumerate(names) if name in PROGRAMS]
    start = known[-1] if known else (args.index('--') + 1 if '--' in args else 0)
    program = list(args[start:])
    words = [Path(program[0]).name]
    for arg in program[1:3]:
        if not re.fullmatch('-?[a-z][a-z-]*', arg):
            break
        words.append(arg)
    detail = ' '.join(words) + ': exit ' + str(returncode)
    if words[0] not in STDERR_TAIL:
        return detail
    text = ' '.join(stderr.decode('utf-8', errors='replace').split())
    if re.search('auth|basic|bearer|password|secret|token|credential', text, re.IGNORECASE):
        return detail + ': error output withheld'
    return detail + ': ' + text[-300:]


def safe_line(pattern, stderr):
    if pattern is None:
        return None
    found = [match[1] for line in stderr.decode('utf-8', errors='replace').split('\n')
             if (match := pattern.fullmatch(line))]
    return found[-1] if found else None


def failure_reason(args, stderr):
    text = stderr.decode('utf-8', errors='replace').lower()
    if Path(args[0]).name == 'oras' and (args[1:3] == ['repo', 'tags'] or args[1:2] == ['resolve']):
        if re.search(r'(?:^|[:\n]\s*)(?:name unknown|repository not found)(?::|$)', text):
            return 'not_found'
        if re.search(r'get "[^"\n]+/v2/[^"\n]+/tags/list(?:\?[^"\n]*)?": response status code 404:', text):
            return 'not_found'
        if args[1:2] == ['resolve'] and re.search(
                r'^error response from registry: failed to resolve digest: [a-z0-9._:/@-]+: not found$', text, re.M):
            return 'not_found'
        if 'denied: requested access to the resource is denied' in text:
            return 'denied'
    if Path(args[0]).name == 'cosign' and 'verify-attestation' in args:
        if 'none of the expected identities matched what was in the certificate' in text:
            return 'identity'
        if 'no matching certificateidentity found' in text and ('expected san value' in text or 'expected san value to match regex' in text):
            return 'identity'
    return 'failed'


def bounded_output(process, limit, timeout, input=None, check=check_stop, deadline=None):
    deadline = min(time.monotonic() + timeout, deadline) if deadline is not None else time.monotonic() + timeout
    output, errors = bytearray(), bytearray()
    pending = memoryview(input) if input else None
    def finish_input(selector=None):
        if selector is not None:
            selector.unregister(process.stdin)
        process.stdin.close()
        process.stdin = None
    with selectors.DefaultSelector() as selector:
        selector.register(process.stdout, selectors.EVENT_READ, output)
        selector.register(process.stderr, selectors.EVENT_READ, errors)
        if process.stdin is not None:
            if pending:
                os.set_blocking(process.stdin.fileno(), False)
                selector.register(process.stdin, selectors.EVENT_WRITE, 'input')
            else:
                finish_input()
        while selector.get_map():
            check()
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise subprocess.TimeoutExpired('host command', timeout)
            ready = selector.select(min(remaining, 0.2))
            check()
            if not ready:
                continue
            for key, _ in ready:
                if key.data == 'input':
                    try:
                        pending = pending[os.write(key.fd, pending[:65536]):]
                    except BlockingIOError:
                        continue
                    except BrokenPipeError:
                        pending = None
                    if not pending:
                        finish_input(selector)
                    continue
                size = min(65536, limit + 1 - len(output)) if key.data is output else 65536
                chunk = os.read(key.fd, size)
                if not chunk:
                    selector.unregister(key.fileobj)
                elif key.data is output:
                    output.extend(chunk)
                    if len(output) > limit:
                        raise CommandError('command output exceeds byte limit')
                else:
                    errors.extend(chunk[:max(0, 65536 - len(errors))])
        while True:
            check()
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise subprocess.TimeoutExpired('host command', timeout)
            try:
                process.wait(timeout=min(remaining, 0.2))
                check()
                if time.monotonic() > deadline:
                    raise subprocess.TimeoutExpired('host command', timeout)
                break
            except subprocess.TimeoutExpired:
                continue
    return bytes(output), bytes(errors)


def command(args, input=None, timeout=300, stdout_limit=None, error_prefix=None, input_file=None, safe=None, cancel=False,
            deadline=None, pass_fds=(), env=None):
    if input is not None and input_file is not None:
        raise ValueError('conflicting command input')
    typed = isinstance(args, UserCommand)
    if cancel:
        check_cancel(args, timeout, input, input_file)
    check = (lambda: None) if cancel else check_stop
    check()
    shown = list(args.argv) if typed else args
    if typed:
        try:
            args = wrap(args)
        except Unavailable as error:
            raise CommandError('command unavailable', reason='unavailable', detail=str(error)) from error
    process = None
    finished = False
    try:
        with ExitStack() as stack:
            source = stack.enter_context(open(input_file, 'rb')) if input_file is not None else None
            try:
                if deadline is not None:
                    timeout = min(timeout, deadline - time.monotonic())
                    if timeout <= 0:
                        raise subprocess.TimeoutExpired(shown[0], timeout)
                process = subprocess.Popen(
                    args, stdin=source if source is not None else subprocess.PIPE if input is not None else subprocess.DEVNULL,
                    stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True,
                    pass_fds=pass_fds, env=None if env is None else dict(os.environ, **env))
                check()
                if stdout_limit is None:
                    end = time.monotonic() + timeout
                    end = min(end, deadline) if deadline is not None else end
                    pending = input
                    while True:
                        check()
                        remaining = end - time.monotonic()
                        if remaining <= 0:
                            raise subprocess.TimeoutExpired(args[0], timeout)
                        try:
                            output, errors = process.communicate(input=pending, timeout=min(remaining, 0.2))
                            check()
                            if time.monotonic() > end:
                                raise subprocess.TimeoutExpired(args[0], timeout)
                            break
                        except subprocess.TimeoutExpired:
                            pending = None
                else:
                    if type(stdout_limit) is not int or stdout_limit < 0:
                        raise ValueError('invalid streaming command limits')
                    output, errors = bounded_output(process, stdout_limit, timeout, input, check, deadline)
                if process.returncode:
                    code = None
                    if error_prefix:
                        found = re.fullmatch(re.escape(error_prefix.encode()) + rb'([A-Za-z][A-Za-z0-9_]{0,79})\n', errors)
                        code = found[1].decode() if found else 'SDKError'
                    finished = True
                    raise CommandError('command failed', reason=failure_reason(shown, errors),
                                       returncode=process.returncode, code=code,
                                       detail=describe(shown, errors, process.returncode),
                                       safe=safe_line(safe, errors))
                finished = True
            finally:
                if process is not None:
                    try:
                        if not finished:
                            terminate(process)
                    finally:
                        for stream in (process.stdin, process.stdout, process.stderr):
                            if stream is not None:
                                stream.close()
    except subprocess.TimeoutExpired as error:
        raise CommandError('command timed out', reason='timeout',
                           detail=Path(shown[0]).name + ': timeout') from error
    except (OSError, subprocess.SubprocessError) as error:
        raise CommandError('command failed') from error
    if len(output) > 16 * 1024 * 1024:
        raise CommandError('command output too large')
    return output


def caused_by(error, kinds):
    seen, pending = set(), [error]
    while pending:
        error = pending.pop()
        if error is None or id(error) in seen:
            continue
        if isinstance(error, kinds):
            return error
        seen.add(id(error))
        pending += [error.__context__, error.__cause__]
    return None


def interrupt_of(error):
    return caused_by(error, (InterruptedError, StopRequested))


def interrupted(error):
    return interrupt_of(error) is not None


def trusted_input(paths, name, limit=1024 * 1024):
    directory = paths.libexec.lstat()
    if not stat.S_ISDIR(directory.st_mode) or directory.st_uid != paths.trusted_owner or directory.st_mode & 0o022:
        raise ValueError('untrusted host input directory')
    descriptor = os.open(paths.libexec / name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(descriptor, 'rb') as source:
        info = os.fstat(source.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != paths.trusted_owner or info.st_mode & 0o022:
            raise ValueError('untrusted host input')
        data = source.read(limit + 1)
    if len(data) > limit:
        raise ValueError('host input too large')
    return data
