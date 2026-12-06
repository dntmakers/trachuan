from contextlib import contextmanager
import dataclasses
import subprocess
import unittest
from types import SimpleNamespace
from unittest import mock

from updater import deploy_user
from updater.deploy_io import command, CommandError, StopRequested, stop
from updater.deploy_user import Account, Unavailable, UserCommand, wrap


ID = 'c' * 64
TOKEN = 'd' * 32
INSTALLED = frozenset({'/usr/bin/setpriv', '/usr/bin/env', '/usr/bin/podman', '/usr/bin/systemctl',
                       '/usr/bin/oras', '/usr/local/libexec/trachuan/bin/oras'})
PASSWD = SimpleNamespace(pw_uid=2001, pw_gid=2002, pw_dir='/home/trachuan')
GROUP = SimpleNamespace(gr_gid=2002)
PREFIX = ['/usr/bin/setpriv', '--reuid', '2001', '--regid', '2002', '--init-groups', '--inh-caps=-all',
          '--ambient-caps=-all', '/usr/bin/env', '-i', 'HOME=/home/trachuan', 'USER=trachuan', 'LOGNAME=trachuan',
          'PATH=/usr/local/libexec/trachuan/bin:/usr/local/bin:/usr/bin:/bin', 'XDG_RUNTIME_DIR=/run/user/2001',
          'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/2001/bus']
LIST = ('ps', '-a', '--no-trunc', '--filter', 'label=trachuan.updater', '--format', '{{.ID}}')
ONE = ('ps', '-a', '--no-trunc', '--filter', 'label=trachuan.updater=' + TOKEN, '--format', '{{.ID}}')
REMOVE = ('rm', '--force', '--time', '0', ID)
CADDY = ('--user', 'stop', 'trachuan-caddy.service')


@contextmanager
def installed(paths=INSTALLED, passwd=PASSWD, group=GROUP):
    checked = []

    def executable(path):
        checked.append(path)
        return path in paths

    def lookup(value):
        def find(name):
            if name != 'trachuan' or value is None:
                raise KeyError(name)
            return value
        return find

    deploy_user.account.cache_clear()
    try:
        with mock.patch.object(deploy_user, 'executable', executable), \
                mock.patch.object(deploy_user, 'pwd', SimpleNamespace(getpwnam=lookup(passwd))), \
                mock.patch.object(deploy_user, 'grp', SimpleNamespace(getgrnam=lookup(group))):
            yield checked
    finally:
        deploy_user.account.cache_clear()


def substitute(argv, started=None, after=None):
    real = subprocess.Popen

    def popen(args, **options):
        process = real(argv, **options)
        if started is not None:
            started.append((args, process))
        if after is not None:
            after()
        return process
    return popen


class UserCommandTest(unittest.TestCase):
    def setUp(self):
        stop.clear()
        self.addCleanup(stop.clear)

    def test_command_is_immutable_program_id_and_string_vector(self):
        value = UserCommand('podman', ['secret', 'inspect', 'name'])
        self.assertEqual(value.args, ('secret', 'inspect', 'name'))
        self.assertEqual(value.argv, ('podman', 'secret', 'inspect', 'name'))
        with self.assertRaises(dataclasses.FrozenInstanceError):
            value.program = 'sh'
        for program, args in (('/usr/bin/podman', ()), ('../podman', ()), ('.', ()), ('', ()), ('podman ', ()),
                              ('pod/man', ()), (b'podman', ()), (None, ()), ('podman', 'rm'),
                              ('podman', (b'rm',)), ('podman', ('rm', None)), ('podman', ('a\0b',))):
            with self.subTest(program=program, args=args), self.assertRaisesRegex(ValueError, 'invalid user command'):
                UserCommand(program, args)

    def test_wrapper_is_the_exact_setpriv_vector_from_numeric_lookup(self):
        with installed():
            self.assertEqual(wrap(UserCommand('podman', ('secret', 'inspect', '--showsecret', 'name'))),
                             PREFIX + ['/usr/bin/podman', 'secret', 'inspect', '--showsecret', 'name'])
            self.assertEqual(wrap(UserCommand('oras', ('version',)))[len(PREFIX):],
                             ['/usr/local/libexec/trachuan/bin/oras', 'version'])
            self.assertEqual(wrap(UserCommand('podman'), Account(3001, 3002, '/srv/home'))[:16],
                             PREFIX[:2] + ['3001', '--regid', '3002'] + PREFIX[5:10] +
                             ['HOME=/srv/home'] + PREFIX[11:14] +
                             ['XDG_RUNTIME_DIR=/run/user/3001', 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/3001/bus'])

    def test_user_identity_is_resolved_once_for_the_run(self):
        with installed(), mock.patch.object(deploy_user.pwd, 'getpwnam', return_value=PASSWD) as lookup:
            wrap(UserCommand('podman', ('run',)))
            wrap(UserCommand('podman', LIST))
            wrap(UserCommand('podman', REMOVE))
        self.assertEqual(lookup.call_count, 1)

    def test_account_lookup_refuses_missing_root_mismatched_or_relative_entries(self):
        for passwd, group in ((None, GROUP), (PASSWD, None), (SimpleNamespace(pw_uid=0, pw_gid=2002, pw_dir='/h'), GROUP),
                              (SimpleNamespace(pw_uid=2001, pw_gid=0, pw_dir='/h'), SimpleNamespace(gr_gid=0)),
                              (PASSWD, SimpleNamespace(gr_gid=2003)),
                              (SimpleNamespace(pw_uid=2001, pw_gid=2002, pw_dir='home'), GROUP),
                              (SimpleNamespace(pw_uid=True, pw_gid=2002, pw_dir='/h'), GROUP)):
            with self.subTest(passwd=passwd, group=group), installed(passwd=passwd, group=group), \
                    self.assertRaises(Unavailable):
                wrap(UserCommand('podman'))

    def test_missing_setpriv_env_or_program_refuses_without_fallback(self):
        for missing in ('/usr/bin/setpriv', '/usr/bin/env', '/usr/bin/podman'):
            with self.subTest(missing=missing), installed(INSTALLED - {missing}):
                with self.assertRaises(Unavailable):
                    wrap(UserCommand('podman', ('image', 'inspect', 'x')))
                with mock.patch('updater.deploy_io.subprocess.Popen') as popen, \
                        self.assertRaises(CommandError) as raised:
                    command(UserCommand('podman', ('image', 'inspect', 'x')))
                popen.assert_not_called()
                self.assertEqual(raised.exception.detail, missing.rsplit('/', 1)[1] + ': unavailable')
        with installed(), mock.patch('updater.deploy_io.subprocess.Popen') as popen, self.assertRaises(CommandError):
            command(UserCommand('runuser', ('-u', 'trachuan', '--', 'podman')))
        popen.assert_not_called()

    def test_permitted_cleanup_bypasses_stop_through_generated_wrapper(self):
        stop.request()
        for inner, timeout in ((('podman',) + LIST, 10), (('podman',) + ONE, 5), (('podman',) + REMOVE, 9.9),
                               (('systemctl',) + CADDY, 10)):
            started = []
            with self.subTest(inner=inner), installed(), \
                    mock.patch('updater.deploy_io.subprocess.Popen', substitute(['/usr/bin/true'], started)):
                self.assertEqual(command(UserCommand(inner[0], inner[1:]), timeout=timeout, stdout_limit=65,
                                         cancel=True), b'')
                self.assertEqual(started[0][0], PREFIX + ['/usr/bin/' + inner[0], *inner[1:]])
        with installed(), self.assertRaises(StopRequested):
            command(UserCommand('podman', REMOVE), timeout=10)

    def test_extra_flags_fake_programs_wrappers_stdin_and_bad_deadlines_cannot_bypass_stop(self):
        stop.request()
        rejected = [('podman',) + LIST + ('--all',), ('podman',) + LIST[:-1], ('podman', '--remote') + REMOVE,
                    ('podman',) + LIST[:4] + ('label=trachuan.updater=' + TOKEN.upper(),) + LIST[5:],
                    ('podman',) + LIST[:4] + ('label=trachuan.updater2',) + LIST[5:],
                    ('podman',) + LIST[:4] + ('label=trachuan.updater=' + TOKEN + '\n',) + LIST[5:],
                    ('podman',) + LIST[:4] + ('label=other',) + LIST[5:],
                    ('podman',) + LIST[:6] + ('{{.Names}}',), ('podman',) + REMOVE[:-1] + (ID[:-1],),
                    ('podman',) + REMOVE[:-1] + (ID.upper(),), ('podman', 'rm', '--force', '--time', '1', ID),
                    ('podman',) + REMOVE + (ID,), ('podman', 'stop', ID), ('podman2',) + REMOVE,
                    ('docker',) + REMOVE, ('env', 'podman') + REMOVE, ('sh', '-c', ' '.join(('podman',) + REMOVE)),
                    ('setpriv', '--reuid', '2001', 'podman') + REMOVE, ('systemctl',) + CADDY[:-1] + ('x.service',),
                    ('systemctl', '--user', 'start', 'trachuan-caddy.service'), ('systemctl',) + CADDY[1:],
                    ('systemctl', '--user', '--now') + CADDY[1:]]
        cases = [(UserCommand(inner[0], inner[1:]), {}) for inner in rejected]
        cases += [(PREFIX + ['/usr/bin/podman', *REMOVE], {}), (PREFIX + ['podman', *REMOVE], {}),
                  (UserCommand('podman', REMOVE), dict(input=b'x')), (UserCommand('podman', LIST), dict(input=b'')),
                  (UserCommand('podman', REMOVE), dict(input_file='/dev/null'))]
        cases += [(UserCommand('podman', LIST), dict(timeout=value))
                  for value in (0, -1, 10.1, 11, float('nan'), float('inf'), True, '5', None)]
        cases += [(UserCommand('systemctl', CADDY), dict(timeout=value)) for value in (9, 9.9, 11, True, '10')]
        with installed() as checked, mock.patch('updater.deploy_io.subprocess.Popen') as popen:
            for args, options in cases:
                options = dict(dict(timeout=10), **options)
                with self.subTest(args=args, options=options), \
                        self.assertRaisesRegex(ValueError, 'invalid cancellation command'):
                    command(args, cancel=True, **options)
            popen.assert_not_called()
            self.assertEqual(checked, [])

    def test_cleanup_deadline_includes_wrapper_setup_and_process(self):
        now = [0.0]
        clock = SimpleNamespace(monotonic=lambda: now[0])
        process = mock.Mock(returncode=None)
        def slow_wrap(args):
            now[0] += 8
            return ['/usr/bin/setpriv']
        def slow_output(child, limit, timeout, *args, **kwargs):
            now[0] += min(timeout, 6)
            if timeout < 6:
                raise subprocess.TimeoutExpired('podman', timeout)
            return b'', b''
        with mock.patch('updater.deploy_io.time', clock), \
                mock.patch('updater.deploy_io.wrap', side_effect=slow_wrap), \
                mock.patch('updater.deploy_io.subprocess.Popen', return_value=process), \
                mock.patch('updater.deploy_io.bounded_output', side_effect=slow_output), \
                mock.patch('updater.deploy_io.terminate'):
            with self.assertRaises(CommandError):
                command(UserCommand('podman', LIST), timeout=10, deadline=10, stdout_limit=65, cancel=True)
        self.assertEqual(now[0], 10)

    def test_cancellation_is_validated_before_resolution(self):
        stop.request()
        with installed(frozenset()) as checked, mock.patch('updater.deploy_io.subprocess.Popen') as popen:
            with self.assertRaisesRegex(ValueError, 'invalid cancellation command'):
                command(UserCommand('podman', REMOVE + ('--all',)), timeout=10, cancel=True)
            self.assertEqual(checked, [])
            with self.assertRaises(CommandError) as raised:
                command(UserCommand('podman', REMOVE), timeout=10, cancel=True)
            self.assertEqual(raised.exception.detail, 'setpriv: unavailable')
            popen.assert_not_called()

    def test_typed_command_keeps_bounded_secret_pipe_and_reap(self):
        started = []
        with installed(), mock.patch('updater.deploy_io.subprocess.Popen', substitute(['/bin/cat'], started)):
            self.assertEqual(command(UserCommand('podman', ('secret', 'create', 'name', '-')),
                                     input=b'synthetic-secret', stdout_limit=64, timeout=5), b'synthetic-secret')
            with self.assertRaisesRegex(CommandError, 'exceeds byte limit'):
                command(UserCommand('podman', ('secret', 'inspect', '--showsecret', 'name')),
                        input=b'x' * 200000, stdout_limit=16, timeout=5)
        self.assertEqual(started[0][0][-5:], ['/usr/bin/podman', 'secret', 'create', 'name', '-'])
        self.assertTrue(all(process.returncode is not None for _, process in started))

    def test_stop_after_launch_terminates_typed_process(self):
        started = []
        with installed(), mock.patch('updater.deploy_io.subprocess.Popen',
                                     substitute(['/bin/sleep', '5'], started, stop.request)):
            with self.assertRaises(StopRequested):
                command(UserCommand('podman', ('pull', 'image')), stdout_limit=64, timeout=5)
        self.assertIsNotNone(started[0][1].returncode)

    def test_failure_details_name_the_inner_program(self):
        with installed(), mock.patch('updater.deploy_io.subprocess.Popen', substitute(['/bin/sh', '-c', 'exit 3'])):
            with self.assertRaises(CommandError) as raised:
                command(UserCommand('podman', ('secret', 'inspect', '--showsecret', 'name')))
        self.assertEqual(raised.exception.detail, 'podman secret inspect: exit 3')
        with installed(), mock.patch('updater.deploy_io.subprocess.Popen', substitute(['/bin/sleep', '5'])):
            with self.assertRaises(CommandError) as raised:
                command(UserCommand('podman', ('pull', 'image')), timeout=0.05)
        self.assertEqual((raised.exception.reason, raised.exception.detail), ('timeout', 'podman: timeout'))


if __name__ == '__main__':
    unittest.main()
