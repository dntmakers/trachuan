import datetime
import os
import selectors
import signal
import subprocess
import sys
import threading
import time

MAX_OUTPUT = 64
COMMAND_TIMEOUT = 5
FAILURE_CATEGORIES = frozenset({
    'command', 'invalid-output', 'output', 'output-limit', 'runner', 'timeout',
})
OPERATION = 'postgres-connection-sample'
stopping = threading.Event()
output_path, log_path = sys.argv[1:]


def record_failure(code, category):
    if category not in FAILURE_CATEGORIES:
        code, category = 1, 'runner'
    try:
        with open(log_path, 'a', encoding='ascii') as log:
            log.write(f'operation={OPERATION} exit={code} category={category}\n')
    except OSError:
        pass


def signal_group(process, signum):
    try:
        os.killpg(process.pid, signum)
    except PermissionError:
        if process.poll() is None:
            try:
                process.send_signal(signum)
            except ProcessLookupError:
                pass
    except ProcessLookupError:
        pass


def group_exists(process):
    try:
        os.killpg(process.pid, 0)
        return True
    except PermissionError:
        return True
    except ProcessLookupError:
        return False


def stop_group(process):
    signal_group(process, signal.SIGTERM)
    deadline = time.monotonic() + 0.2
    while time.monotonic() < deadline and group_exists(process):
        time.sleep(0.01)
    signal_group(process, signal.SIGKILL)
    try:
        process.wait(timeout=1)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()


def run_bounded(argv):
    try:
        process = subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, start_new_session=True)
    except OSError:
        return 1, b'', 'runner'
    collected = bytearray()
    closed = False
    deadline = time.monotonic() + COMMAND_TIMEOUT
    try:
        with selectors.DefaultSelector() as selector:
            selector.register(process.stdout, selectors.EVENT_READ)
            while process.poll() is None or not closed:
                if stopping.is_set() and process.poll() is None:
                    stop_group(process)
                    return 0, b'', 'stopped'
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    stop_group(process)
                    return 124, b'', 'timeout'
                for key, _ in selector.select(min(remaining, 0.1)):
                    chunk = os.read(key.fd, MAX_OUTPUT + 1 - len(collected))
                    if not chunk:
                        selector.unregister(key.fileobj)
                        closed = True
                        continue
                    collected.extend(chunk)
                    if len(collected) > MAX_OUTPUT:
                        stop_group(process)
                        return 75, b'', 'output-limit'
        status = process.wait()
        signal_group(process, signal.SIGTERM)
        signal_group(process, signal.SIGKILL)
    except Exception:
        stop_group(process)
        raise
    if status != 0:
        return status if status > 0 else 128 - status, b'', 'command'
    return 0, bytes(collected), ''


def request_stop(signum, frame):
    stopping.set()


signal.signal(signal.SIGTERM, request_stop)
signal.signal(signal.SIGINT, request_stop)
try:
    output = open(output_path, 'x', encoding='ascii', buffering=1)
except OSError:
    record_failure(1, 'output')
    sys.exit(1)
try:
    with output:
        while not stopping.is_set():
            code, data, category = run_bounded([
                'podman', 'exec', 'trachuan-postgres',
                '/usr/local/bin/postgres-admin.sh', 'psql', '-XAt', '--no-password',
                '--host=127.0.0.1', '--username=postgres', '--dbname=postgres',
                '--set=ON_ERROR_STOP=1',
                "--command=SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend'",
            ])
            if category == 'stopped':
                break
            if category:
                record_failure(code, category)
                sys.exit(code)
            if stopping.is_set():
                break
            digits = data[:-1] if data.endswith(bytes([10])) else b''
            if not digits or not digits.isdigit() or len(digits) > 10 or int(digits) > 2147483647:
                record_failure(65, 'invalid-output')
                sys.exit(65)
            timestamp = datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
            try:
                output.write(f'{timestamp} {digits.decode("ascii")}\n')
            except OSError:
                record_failure(1, 'output')
                sys.exit(1)
            if stopping.wait(1):
                break
except Exception:
    record_failure(1, 'runner')
    sys.exit(1)
