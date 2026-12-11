import os
from pathlib import Path
import re
import stat
import subprocess
import time

from . import network, storage


INTEGRITY = ('pointer_changed', 'serving_database_gone', 'active_cleared', 'adoption_failed', 'record_rebuilt',
             'journal_row_refused', 'lock_unavailable')


def result(path, kind):
    value = storage.read(path)
    if value is None:
        return None
    statuses = {
        'deploy': ('ok', 'current', 'failed', 'rolled_back', 'stopped', 'verified', 'skipped', 'bootstrapped', 'running'),
        'release': ('ok', 'current', 'verified', 'failed', 'waiting', 'skipped', 'running'),
        'secrets': ('ok', 'current', 'failed', 'skipped', 'running'),
        'backup': ('ok', 'failed', 'unknown', 'running', 'skipped'),
    }
    if value.get('status') not in statuses[kind]:
        raise ValueError('invalid watch job status')
    fields = ('started_at', 'finished_at', 'last_success_at', 'waiting_since')
    for field in fields:
        value[field] = storage.timestamp(value.get(field))
    if value['status'] in ('failed', 'rolled_back', 'unknown') and value['started_at'] is None:
        raise ValueError('missing watch attempt timestamp')
    if value['status'] == 'waiting' and value['waiting_since'] is None:
        raise ValueError('missing watch waiting timestamp')
    if value.get('release') is not None and (not isinstance(value['release'], str) or
                                            not 0 < len(value['release']) <= 256):
        raise ValueError('invalid watch release identity')
    if value.get('sequence') is not None and (type(value['sequence']) is not int or value['sequence'] < 1):
        raise ValueError('invalid watch sequence')
    if value.get('message') is not None and not isinstance(value['message'], str):
        raise ValueError('invalid watch job message')
    integrity = value.get('integrity', [])
    if not isinstance(integrity, list) or not all(code in INTEGRITY for code in integrity):
        raise ValueError('invalid watch integrity list')
    return value


ADMIN_REASONS = ('ready', 'operator', 'restore', 'deploy', 'configuration', 'socket', 'database', 'keys',
                 'holds', 'connector_secret')


def admin_enabled(path):
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(descriptor, 'rb') as source:
        if not stat.S_ISREG(os.fstat(source.fileno()).st_mode):
            raise ValueError('invalid admin watch configuration')
        raw = source.read(65537)
    if len(raw) > 65536:
        raise ValueError('invalid admin watch configuration')
    try:
        lines = raw.decode('utf-8').splitlines()
    except UnicodeDecodeError as error:
        raise ValueError('invalid admin watch configuration') from error
    values = []
    for line in lines:
        line = line.strip()
        if not line or line.startswith('#'):
            continue
        if re.match(r'(?:export\s+)?SERVER_ADMIN_ENABLED(?:=|\s|$)', line):
            match = re.fullmatch(r'SERVER_ADMIN_ENABLED=(true|false)', line)
            if match is None:
                raise ValueError('invalid admin watch configuration')
            values.append(match.group(1))
    if len(values) > 1:
        raise ValueError('invalid admin watch configuration')
    return values == ['true']


def read_admin_health(path):
    try:
        value = storage.read(path)
        if value is None:
            raise ValueError('missing admin health')
        if set(value) != {'version', 'checked_at', 'status', 'reason'}:
            raise ValueError('invalid admin health')
        if type(value['version']) is not int or value['version'] != 1:
            raise ValueError('invalid admin health')
        if value['status'] not in ('ok', 'held', 'failed'):
            raise ValueError('invalid admin health')
        if value['reason'] not in ADMIN_REASONS:
            raise ValueError('invalid admin health')
        value['checked_at'] = storage.timestamp(value['checked_at'])
        if value['checked_at'] is None:
            raise ValueError('invalid admin health')
        return value
    except (OSError, ValueError, TypeError, RecursionError, OverflowError):
        return dict(version=1, checked_at=0, status='failed', reason='configuration')


def filesystem(path):
    value = os.statvfs(path)
    used = value.f_blocks-value.f_bfree
    return used/(used+value.f_bavail)*100


def memory(path=Path('/proc/meminfo')):
    values = {}
    for line in path.read_text().splitlines():
        name, _, value = line.partition(':')
        if name in ('MemTotal', 'MemAvailable'):
            fields = value.split()
            if len(fields) != 2 or fields[1] != 'kB':
                raise ValueError('invalid watch memory input')
            values[name] = int(fields[0])
    total, available = values.get('MemTotal', 0), values.get('MemAvailable', -1)
    if total <= 0 or not 0 <= available <= total:
        raise ValueError('invalid watch memory input')
    return available/total*100


def unit_state(unit):
    result = subprocess.run(['/usr/bin/systemctl', 'is-active', unit],
                            capture_output=True, timeout=5, check=False)
    if result.returncode not in (0, 3):
        raise ValueError('deploy activity read failed')
    return result.stdout.decode().strip()


def deploy_state():
    return unit_state('trachuan-deploy.service')


def timer_state():
    return unit_state('trachuan-deploy.timer')


def timer_since():
    result = subprocess.run(['/usr/bin/systemctl', 'show', '-p', 'ActiveEnterTimestampMonotonic', '--value',
                             'trachuan-deploy.timer'], capture_output=True, timeout=5, check=False)
    if result.returncode != 0:
        raise ValueError('deploy activity read failed')
    text = result.stdout.decode().strip()
    return int(text) if text.isascii() and text.isdigit() and int(text) > 0 else None


def collect(root=Path('/srv/trachuan/state'), activity=deploy_state,
            get=network.local, disk=filesystem, mem=memory,
            admin_config=Path('/srv/trachuan/host/server.env'),
            admin_health_path=Path('/run/trachuan-admin/health.json'), timer=timer_state,
            since=timer_since, monotonic=time.monotonic):
    data = {name: result(root / 'deploy' / file, kind) for name, file, kind in
            (('deploy', 'result.json', 'deploy'), ('release', 'release.json', 'release'),
             ('frameworks', 'release-frameworks.json', 'release'), ('secrets', 'secrets.json', 'secrets'))}
    data['backups'] = {job: result(root / 'backup' / (job+'.json'), 'backup')
                       for job in ('full', 'diff', 'verify', 'health', 'restore-check')}
    data['ready'] = None
    deploying = activity() in ('active', 'activating')
    data['deploying'] = deploying
    data['deploy_timer'] = timer() == 'active'
    data['deploy_timer_age'] = None
    if data['deploy_timer']:
        entered = since()
        age = None if entered is None else monotonic()-entered/10**6
        data['deploy_timer_age'] = age if age is not None and age >= 0 else None
    if not deploying:
        try:
            data['ready'] = get('/readyz', 5)[0]
        except Exception:
            data['ready'] = 0
    data['corpus'] = None
    try:
        status, body = get('/api/v1/public/status', 5)
        release = body.get('release') if isinstance(body, dict) else None
        if status == 200 and isinstance(release, str) and 0 < len(release) <= 256:
            data['corpus'] = release
    except Exception:
        pass
    data['disk'] = {mount: disk(mount) for mount in ('/', '/srv/trachuan/data')}
    data['memory'] = mem()
    data['admin_enabled'] = admin_enabled(admin_config)
    data['admin_health'] = None
    if data['admin_enabled'] and not deploying:
        data['admin_health'] = read_admin_health(admin_health_path)
    return data
