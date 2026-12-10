import ctypes
import fcntl
import os
import re
import stat
import sys


PIDFD_GETFD = 438
ENV = 'TRACHUAN_DEPLOY_LOCK_FD'
EXCLUSIVE = re.compile(r'lock:\s+[0-9]+:\s+FLOCK\s+ADVISORY\s+WRITE\s')


def identity(path):
    info = os.stat(path, follow_symlinks=False)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o600:
        raise ValueError('unsafe deploy lock')
    return info.st_dev, info.st_ino


def holding(path, pid):
    wanted = identity(path)
    base = '/proc/%d/' % pid
    for name in sorted(os.listdir(base + 'fd'), key=int):
        try:
            info = os.stat(base + 'fd/' + name)
            with open(base + 'fdinfo/' + name) as fdinfo:
                lines = fdinfo.read().splitlines()
        except OSError:
            continue
        if (info.st_dev, info.st_ino) == wanted and any(EXCLUSIVE.match(line) for line in lines):
            return int(name)
    return None


def duplicate(pid, number):
    libc = ctypes.CDLL(None, use_errno=True)
    libc.syscall.restype = ctypes.c_long
    pidfd = os.pidfd_open(pid)
    try:
        if os.getppid() != pid:
            raise ValueError('deploy lock owner is not the parent')
        fd = libc.syscall(ctypes.c_long(PIDFD_GETFD), ctypes.c_long(pidfd), ctypes.c_long(number), ctypes.c_long(0))
    finally:
        os.close(pidfd)
    if fd < 0:
        error = ctypes.get_errno()
        raise OSError(error, 'pidfd_getfd: ' + os.strerror(error))
    if fd <= 2:
        moved = fcntl.fcntl(fd, fcntl.F_DUPFD_CLOEXEC, 3)
        os.close(fd)
        fd = moved
    return fd


def borrow(path, pid, number, command):
    if os.getppid() != pid:
        raise ValueError('deploy lock owner is not the parent')
    wanted = identity(path)
    fd = duplicate(pid, number)
    info = os.fstat(fd)
    if (info.st_dev, info.st_ino) != wanted:
        raise ValueError('parent descriptor is not the deploy lock')
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        raise ValueError('deploy lock busy') from None
    os.set_inheritable(fd, True)
    os.execvpe(command[0], command, dict(os.environ, **{ENV: str(fd)}))


def main(argv):
    if len(argv) == 4 and argv[1] == 'find':
        try:
            found = holding(argv[2], int(argv[3]))
        except (OSError, ValueError):
            return 1
        if found is None:
            return 1
        print(found)
        return 0
    if len(argv) > 5 and argv[1] == 'borrow':
        try:
            borrow(argv[2], int(argv[3]), int(argv[4]), argv[5:])
        except (OSError, ValueError) as error:
            print('install: cannot use the parent deploy lock: %s' % error, file=sys.stderr)
            return 1
    print('usage: parent_lock.py find LOCK PID | borrow LOCK PID FD COMMAND...', file=sys.stderr)
    return 2


if __name__ == '__main__':
    sys.exit(main(sys.argv))
