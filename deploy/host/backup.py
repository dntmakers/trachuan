#!/usr/bin/env python3
import fcntl
from pathlib import Path
import re
import backup_process as process
import signal
import subprocess
import sys
import time

from backup_result import Result
from backup_status import Unknown, archiver_health, backup_health, backups, newest_good, verify_status


def interrupted(signum, frame):
    raise InterruptedError('backup interrupted')


CommandFailed = process.CommandFailed


def command(args, timeout, **kwargs):
    return process.command(args, timeout=timeout, **kwargs)


class OperationFailure(RuntimeError):
    def __init__(self, operation, category, exit_code=None):
        self.operation = operation if operation in {'backup', 'expire', 'info', 'verify', 'restore', 'archiver', 'inspect'} else 'unknown'
        self.category = category if category in {'exit', 'timeout', 'interrupted', 'os_error', 'invalid_output', 'reported_failure'} else 'unknown'
        self.exit_code = exit_code if type(exit_code) is int and 1 <= exit_code <= 255 else None
        super().__init__()

    def reason(self):
        reason = f'operation={self.operation} category={self.category}'
        if self.category in {'invalid_output', 'reported_failure'}:
            return reason
        code = str(self.exit_code) if self.exit_code is not None else 'unavailable'
        return f'{reason} exit_code={code}'


def work(kind, deadline, executor=None):
    pgbackrest = ['podman', 'exec', 'trachuan-postgres', 'pgbackrest', '--stanza=trachuan']
    def execute(args, operation, parse=lambda output: output):
        try:
            remaining = deadline-time.monotonic()
            if remaining <= 0:
                raise subprocess.TimeoutExpired(args, remaining)
            if args[:3] == ['podman', 'exec', 'trachuan-postgres']:
                output = executor.execute(args[3:], timeout=remaining)
            else:
                output = command(args, timeout=remaining, diagnostics=kind == 'restore-check')
            return parse(output)
        except (ValueError, TypeError, KeyError, IndexError, AttributeError, OverflowError, RecursionError) as error:
            raise OperationFailure(operation, 'invalid_output') from error
        except CommandFailed as error:
            raise OperationFailure(operation, 'exit', error.exit_code) from error
        except subprocess.TimeoutExpired as error:
            raise OperationFailure(operation, 'timeout', getattr(error, 'exit_code', None)) from error
        except InterruptedError as error:
            raise OperationFailure(operation, 'interrupted') from error
        except OSError as error:
            raise OperationFailure(operation, 'os_error') from error
    def repository(parse):
        return execute(pgbackrest + ['info', '--output=json'], 'info', parse)
    if kind in {'full', 'diff'}:
        execute(pgbackrest + ['backup', '--type='+kind, '--no-expire-auto'], 'backup')
        rows = repository(lambda text: backups(text, time.time()))
        if max(rows, key=lambda row: row['timestamp']['stop'])['error']:
            return 'failed', OperationFailure('backup', 'reported_failure').reason()
        execute(pgbackrest + ['expire'], 'expire')
        return 'ok', 'backup and expiry completed'
    if kind == 'verify':
        status, reason = execute(pgbackrest + ['verify', '--output=text', '--verbose'], 'verify', verify_status)
        if status != 'ok':
            reason = OperationFailure('verify', 'invalid_output' if status == 'unknown' else 'reported_failure').reason()
        return status, reason
    if kind == 'health':
        try:
            backup = repository(lambda text: backup_health(text, time.time()))
            if backup[0] == 'unknown':
                backup = ('unknown', OperationFailure('info', 'invalid_output').reason())
        except OperationFailure as error:
            if error.category not in {'exit', 'invalid_output'}:
                raise
            backup = ('unknown', error.reason())
        except Unknown:
            backup = ('unknown', 'repository unreachable')
        query = ("SELECT json_build_object('failed_count', failed_count, "
                 "'last_failed_time', extract(epoch FROM last_failed_time), "
                 "'last_archived_time', extract(epoch FROM last_archived_time), "
                 "'stats_reset', extract(epoch FROM stats_reset), "
                 "'wal_bytes', (SELECT coalesce(sum(size),0)::bigint FROM pg_ls_waldir())) "
                 "FROM pg_stat_archiver")
        try:
            archiver = execute(['podman', 'exec', 'trachuan-postgres', 'psql', '-XAt',
                                '--no-password', '--host=127.0.0.1', '--username=postgres',
                                '--dbname=postgres', '--set=ON_ERROR_STOP=1', '--command='+query], 'archiver',
                               lambda text: archiver_health(text, time.time()))
            if archiver[0] == 'unknown':
                archiver = ('unknown', OperationFailure('archiver', 'invalid_output').reason())
        except OperationFailure as error:
            if error.category not in {'exit', 'invalid_output'}:
                raise
            archiver = ('unknown', error.reason())
        for status in ['failed', 'unknown']:
            for result in [backup, archiver]:
                if result[0] == status:
                    return result
        return 'ok', 'backup and archiving healthy'
    label = repository(lambda text: newest_good(text, time.time())['label'])
    def image_identity(output):
        image = output.strip()
        if re.fullmatch(r'[0-9a-f]{64}', image):
            image = 'sha256:' + image
        if not re.fullmatch(r'sha256:[0-9a-f]{64}', image):
            raise ValueError('invalid image identity')
        return image
    image = execute(['podman', 'inspect', '--format', '{{.Image}}', 'trachuan-postgres'], 'inspect', image_identity)
    started = time.monotonic()
    execute(['bash', str(Path(__file__).with_name('restore-check.sh')), '--locked', label, image], 'restore')
    return 'ok', f'auth restore smoke passed in {int(time.monotonic()-started)} seconds'


def acquire(lock, kind, deadline, result):
    waiting = False
    while True:
        if time.monotonic() >= deadline:
            result.write('failed', 'backup lock not acquired before the deadline')
            return 1
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return None
        except BlockingIOError:
            if not waiting:
                result.write('running', 'waiting for backup lock')
                waiting = True
            if kind == 'health':
                result.write('skipped', 'another backup unit holds the lock')
                return 0
            remaining = deadline-time.monotonic()
            if remaining > 0:
                time.sleep(min(0.1, remaining))


def run(kind, state=Path('/srv/trachuan/state/backup'), log=Path('/var/log/trachuan/backup.log')):
    if kind not in {'full', 'diff', 'verify', 'health', 'restore-check'}:
        raise ValueError('invalid backup unit')
    limits = {'full': 14400, 'diff': 7200, 'verify': 14400, 'health': 300, 'restore-check': 1200}
    deadline = time.monotonic()+limits[kind]
    result = Result(state / (kind+'.json'), log=log)
    with (state / 'backup.lock').open('a') as lock:
        try:
            code = acquire(lock, kind, deadline, result)
            if code is not None:
                return code
            result.write('running', 'starting')
            executor = process.Executor(state, deadline)
            executor.recover()
            status, reason = work(kind, deadline, executor)
        except OperationFailure as error:
            status, reason = ('unknown' if error.operation == 'info' else 'failed'), error.reason()
        except process.CancellationUnconfirmed as error:
            status, reason = 'failed', str(error)
        except subprocess.TimeoutExpired:
            status, reason = 'failed', 'deadline exceeded'
        except Unknown:
            status, reason = 'unknown', 'repository unreachable or invalid output'
        except CommandFailed:
            status, reason = 'failed', 'command failed'
        except (OSError, InterruptedError):
            status, reason = 'failed', 'command failed, interrupted or exceeded deadline'
        result.write(status, reason)
        return 0 if status in {'ok', 'skipped'} else 1


if __name__ == '__main__':
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    if len(sys.argv) != 2:
        sys.exit('usage: backup.py full|diff|verify|health|restore-check')
    sys.exit(run(sys.argv[1]))
