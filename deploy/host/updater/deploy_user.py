from dataclasses import dataclass
import grp
import math
import os
import pwd
import re


USER = 'trachuan'
SETPRIV = '/usr/bin/setpriv'
ENV = '/usr/bin/env'
PATH = '/usr/local/libexec/trachuan/bin:/usr/local/bin:/usr/bin:/bin'
CLEANUP_SECONDS = 10
CADDY_STOP_SECONDS = 10
CADDY_STOP = ('systemctl', '--user', 'stop', 'trachuan-caddy.service')
CONTAINER_LIST = ('podman', 'ps', '-a', '--no-trunc', '--filter')
CONTAINER_REMOVE = ('podman', 'rm', '--force', '--time', '0')
BRIDGE_PREFIX = ['runuser', '-u', USER, '--', 'env']


class Unavailable(Exception):
    pass


@dataclass(frozen=True)
class UserCommand:
    program: str
    args: tuple = ()

    def __post_init__(self):
        args = tuple(self.args) if type(self.args) in (list, tuple) else None
        if (type(self.program) is not str or not re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9._+-]*', self.program)
                or args is None or any(type(arg) is not str or '\0' in arg for arg in args)):
            raise ValueError('invalid user command')
        object.__setattr__(self, 'args', args)

    @property
    def argv(self):
        return (self.program,) + self.args


@dataclass(frozen=True)
class Account:
    uid: int
    gid: int
    home: str

    def __post_init__(self):
        if (type(self.uid) is not int or type(self.gid) is not int or self.uid <= 0 or self.gid <= 0
                or type(self.home) is not str or not os.path.isabs(self.home) or '\0' in self.home):
            raise Unavailable('user account unavailable')


def account():
    try:
        entry, group = pwd.getpwnam(USER), grp.getgrnam(USER)
    except KeyError as error:
        raise Unavailable('user account unavailable') from error
    if group.gr_gid != entry.pw_gid:
        raise Unavailable('user account unavailable')
    return Account(entry.pw_uid, entry.pw_gid, entry.pw_dir)


def executable(path):
    return os.path.isfile(path) and os.access(path, os.X_OK)


def resolve(program):
    for directory in PATH.split(':'):
        if executable(directory + '/' + program):
            return directory + '/' + program
    raise Unavailable(program + ': unavailable')


def wrap(command, user=None):
    if not isinstance(command, UserCommand):
        raise ValueError('invalid user command')
    for tool in (SETPRIV, ENV):
        if not executable(tool):
            raise Unavailable(os.path.basename(tool) + ': unavailable')
    program = resolve(command.program)
    user = account() if user is None else user
    runtime = '/run/user/' + str(user.uid)
    return [SETPRIV, '--reuid', str(user.uid), '--regid', str(user.gid), '--init-groups',
            '--inh-caps=-all', '--ambient-caps=-all',
            ENV, '-i', 'HOME=' + user.home, 'USER=' + USER, 'LOGNAME=' + USER, 'PATH=' + PATH,
            'XDG_RUNTIME_DIR=' + runtime, 'DBUS_SESSION_BUS_ADDRESS=unix:path=' + runtime + '/bus',
            program, *command.args]


def bridge_command(args):
    args = list(args) if type(args) in (list, tuple) else []
    if args[:5] == BRIDGE_PREFIX:
        found = len(args) > 7 and re.fullmatch(r'XDG_RUNTIME_DIR=/run/user/([1-9][0-9]*)', args[5])
        if not found or args[6] != 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/' + found[1] + '/bus':
            raise ValueError('invalid cancellation command')
        args = args[7:]
    try:
        return UserCommand(args[0], args[1:])
    except (IndexError, ValueError) as error:
        raise ValueError('invalid cancellation command') from error


def check_cancel(command, timeout, input=None, input_file=None):
    argv = command.argv if isinstance(command, UserCommand) else ()
    bounded = type(timeout) in (int, float) and math.isfinite(timeout) and 0 < timeout <= CLEANUP_SECONDS
    listing = (len(argv) == 8 and argv[:5] == CONTAINER_LIST and argv[6:] == ('--format', '{{.ID}}')
               and re.fullmatch(r'label=trachuan\.updater(?:=[0-9a-f]{32})?', argv[5]))
    removal = len(argv) == 6 and argv[:5] == CONTAINER_REMOVE and re.fullmatch(r'[0-9a-f]{64}', argv[5])
    caddy = argv == CADDY_STOP and type(timeout) in (int, float) and timeout == CADDY_STOP_SECONDS
    if input is not None or input_file is not None or not (caddy or (bounded and (listing or removal))):
        raise ValueError('invalid cancellation command')
