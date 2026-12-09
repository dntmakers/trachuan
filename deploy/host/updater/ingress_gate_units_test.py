from configparser import ConfigParser
from pathlib import Path
import unittest

from . import deploy_ingress_gate_units as units


HOST = Path(__file__).resolve().parents[1]
CADDY_LINE = '/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy'
LOADED = ('ExecCondition={ path=/usr/bin/python3 ; argv[]=/usr/bin/python3 -I '
          '/usr/local/libexec/trachuan/ingress-hold.py %s ; ignore_errors=no ; start_time=[n/a] ; '
          'stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\n')


REAL_HOST = ('ExecCondition={ path=python3 ; argv[]=python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy ; '
             'ignore_errors=no ; start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\n')


def as_loaded(line):
    return ('ExecCondition={ path=%s ; argv[]=%s ; ignore_errors=no ; start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; '
            'code=(null) ; status=0/0 }\n') % (line.split()[0], line)


def parse(path):
    parser = ConfigParser(strict=True, interpolation=None, delimiters=('=',))
    parser.optionxform = str
    parser.read_string(path.read_text())
    return {section: dict(parser[section]) for section in parser.sections()}


class GateUnitTest(unittest.TestCase):
    def test_caddy_quadlet_carries_gate_and_keeps_canonical_guard(self):
        data = (HOST / 'quadlet/trachuan-caddy.container').read_bytes()
        lines = data.decode().splitlines()
        service = lines[lines.index('[Service]') + 1:]
        self.assertEqual([line for line in lines if line.startswith('ExecCondition')], ['ExecCondition=' + CADDY_LINE])
        self.assertIn('ExecCondition=' + CADDY_LINE, service)
        self.assertIn('ExecStartPre=/usr/bin/test ! -e /srv/trachuan/state/deploy-hold', service)
        units.template_condition(data, 'trachuan-caddy')

    def test_the_signed_caddy_line_passes_the_loaded_check_as_systemd_keeps_it(self):
        lines = (HOST / 'quadlet/trachuan-caddy.container').read_text().splitlines()
        line = next(entry for entry in lines if entry.startswith('ExecCondition=')).split('=', 1)[1]
        units.loaded_condition(as_loaded(line).encode(), 'trachuan-caddy')
        with self.assertRaises(ValueError):
            units.loaded_condition(REAL_HOST.encode(), 'trachuan-caddy')

    def test_template_condition_refuses_any_other_gate(self):
        good = b'[Service]\nExecCondition=' + CADDY_LINE.encode() + b'\n'
        units.template_condition(good, 'trachuan-caddy')
        for data in (b'[Service]\n', good.replace(b' caddy', b' check'), good + good,
                     good.replace(b'python3 -I', b'python3'), good.replace(b'=/usr/bin/python3', b'=-/usr/bin/python3'),
                     good.replace(b'=/usr/bin/python3', b'=python3'),
                     b'[Container]\nExecCondition=' + CADDY_LINE.encode() + b'\n',
                     good.replace(b' caddy', b' caddy extra'), good + b'ExecCondition=\n'):
            with self.subTest(data=data):
                with self.assertRaises(ValueError):
                    units.template_condition(data, 'trachuan-caddy')
        units.template_condition(good.replace(b' caddy', b' check'), 'trachuan-cloudflared')

    def test_loaded_condition_requires_the_exact_argv(self):
        units.loaded_condition((LOADED % 'caddy').encode(), 'trachuan-caddy')
        units.loaded_condition((LOADED % 'check').encode(), 'trachuan-cloudflared')
        bad = [LOADED % 'check', (LOADED % 'caddy') * 2, 'ExecCondition=\n', '',
               (LOADED % 'caddy').replace('ignore_errors=no', 'ignore_errors=yes'),
               (LOADED % 'caddy').replace('path=/usr/bin/python3', 'path=/tmp/python3'),
               (LOADED % 'caddy').replace('argv[]=/usr/bin/python3 -I', 'argv[]=/usr/bin/python3'),
               (LOADED % 'caddy').replace(' caddy ;', ' caddy extra ;'),
               (LOADED % 'caddy').replace('ingress-hold.py', 'ingress-hold.py.bak')]
        for output in bad:
            with self.subTest(output=output):
                with self.assertRaises(ValueError):
                    units.loaded_condition(output.encode(), 'trachuan-caddy')
        with self.assertRaises(KeyError):
            units.loaded_condition((LOADED % 'caddy').encode(), 'trachuan-web')

    def test_election_unit_matches_design(self):
        self.assertEqual((HOST / 'systemd/trachuan-ingress-election.service').read_text(), (
            '[Unit]\n'
            'Description=Elect the trachuan ingress capability for this boot\n'
            'RequiresMountsFor=/var/lib/trachuan-deploy /srv/trachuan/state\n'
            'JobTimeoutSec=30\n'
            '\n'
            '[Service]\n'
            'Type=oneshot\n'
            'RemainAfterExit=yes\n'
            'User=root\n'
            'Group=root\n'
            'RuntimeDirectory=trachuan-ingress\n'
            'RuntimeDirectoryMode=0755\n'
            'RuntimeDirectoryPreserve=yes\n'
            'TimeoutStartSec=60\n'
            'TimeoutStopSec=10\n'
            'ExecStart=/usr/local/libexec/trachuan/trachuan-deploy elect-ingress\n'
            'LimitCORE=0\n'
            'MemorySwapMax=0\n'))

    def test_user_manager_drop_in_only_wants_and_orders_after_election(self):
        self.assertEqual(parse(HOST / 'systemd/trachuan-ingress-election.conf'), {
            'Unit': {'Wants': 'trachuan-ingress-election.service', 'After': 'trachuan-ingress-election.service'},
        })


if __name__ == '__main__':
    unittest.main()
