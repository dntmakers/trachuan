import json
import os
import subprocess
import sys

from .ingress_host_fixture import HERE


GATE = HERE.parent / 'ingress-hold.py'
SECONDS = 30
WAITS = 1000
BOUND_EXIT = 3
TEMPLATE = '''
import hashlib, importlib.util, itertools, json, os, signal, sys
from pathlib import Path
sys.dont_write_bytecode = True
signal.alarm(%(seconds)d)
request = json.loads(sys.argv[2])
ticks = itertools.count(0, %(step)d)
waits = itertools.count(1)


def sleep(seconds):
    waited = next(waits)
    reason = 'parent' if os.getppid() != request['parent'] else 'waits' if waited > %(waits)d else None
    if reason is not None:
        print(json.dumps({'bound': reason}), flush=True)
        os._exit(%(bound)d)


spec = importlib.util.spec_from_file_location('gate', sys.argv[1])
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)
root, owner, group, kind = Path(request['root']), request['owner'], request['group'], request['kind']
try:
    machine = gate.Gate(root=root, owner=owner, group=group, environ={}, pid=1, now=lambda: next(ticks), sleep=sleep)
    if kind == 'holds':
        out = gate.Holds(root / 'srv/trachuan/state', owner=owner, group=group).check()
    elif kind == 'boot':
        out = machine.boot()
    elif kind == 'helper':
        out = machine.helper_digest()
    elif kind == 'state':
        os.close(machine.state())
        out = 'valid'
    elif kind == 'runtime':
        out = gate.main(['caddy'], gate=lambda: machine)
    elif kind == 'permit':
        fd = os.open(root / 'run/trachuan-ingress', os.O_RDONLY | os.O_DIRECTORY)
        try:
            out = machine.permit(fd)
        finally:
            os.close(fd)
    elif kind == 'record':
        fd = os.open(root / request['directory'], os.O_RDONLY | os.O_DIRECTORY)
        try:
            raw = machine.record(request['record'], request['name'], fd)[0]
        finally:
            os.close(fd)
        out = None if raw is None else hashlib.sha256(raw).hexdigest()
    else:
        out = {'canonical': gate.CANONICAL, 'markers': sorted(gate.MARKERS), 'public': list(gate.PUBLIC)}
except Exception:
    out = 'invalid'
print(json.dumps(out))
'''


def driver(seconds=SECONDS, waits=WAITS, step=0):
    return TEMPLATE % dict(seconds=seconds, waits=waits, step=step, bound=BOUND_EXIT)


DRIVER = driver()


def environment():
    return {key: value for key, value in os.environ.items() if not key.lower().endswith('_proxy')}


def run_gate(request, program=DRIVER):
    request = dict(request, parent=os.getpid())
    return subprocess.run([sys.executable, '-I', '-B', '-c', program, str(GATE), json.dumps(request)],
                          capture_output=True, text=True, env=environment(), timeout=2 * SECONDS)


def gate_verdict(request, program=DRIVER):
    result = run_gate(request, program)
    if result.returncode != 0:
        raise AssertionError('gate driver exited %d: %s%s' % (result.returncode, result.stdout, result.stderr))
    return json.loads(result.stdout)
