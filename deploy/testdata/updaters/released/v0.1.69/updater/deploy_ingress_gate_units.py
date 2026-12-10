import re


PYTHON = '/usr/bin/python3'
HELPER = '/usr/local/libexec/trachuan/ingress-hold.py'
GATES = {'trachuan-caddy': 'caddy', 'trachuan-cloudflared': 'check'}
SKIPPED = re.compile(r'\bstatus=75(?:/[^ ;}]*)?(?:[ ;}]|$)')


def gate_command(unit):
    return f'{PYTHON} -I {HELPER} {GATES[unit]}'


def template_condition(data, unit):
    expected = gate_command(unit)
    section, found = None, []
    for line in data.decode('utf-8').splitlines():
        line = line.strip()
        if line.startswith('[') and line.endswith(']'):
            section = line[1:-1]
        elif section == 'Service' and line.split('=', 1)[0].strip() == 'ExecCondition':
            found.append(line.split('=', 1)[1].strip())
    if found != [expected]:
        raise ValueError('invalid ingress gate condition')


def _entry(unit):
    return (r'\{ path=' + re.escape(PYTHON) + r' ; argv\[\]=' + re.escape(gate_command(unit))
            + r' ; ignore_errors=no ; [^{}]*\}')


def loaded_condition(output, unit):
    lines = output.decode('utf-8').splitlines()
    if len(lines) != 1 or re.fullmatch('ExecCondition=' + _entry(unit), lines[0]) is None:
        raise ValueError('loaded ingress gate condition mismatch')


def condition_skipped(value, unit):
    value = value.strip()
    return re.fullmatch(_entry(unit), value) is not None and SKIPPED.search(value) is not None
