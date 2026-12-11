from dataclasses import dataclass
import hashlib
import os
import re
import stat


ANCESTORS = ('usr', 'local', 'libexec')
LIBEXEC = 'trachuan'
HELPER = 'ingress-hold.py'
POINTER = 'updater'
VERSIONS = 'updaters'
FIXTURES = 'fixtures'
FIXTURE = 'proof-manifest.json'
FIXED = ('__init__.py', 'main.py', 'proof.py', 'publish.py')
PREFIX = '/usr/local/libexec/trachuan/updaters/'
LIMIT = 4 * 1024 * 1024
HELPER_LIMIT = 1024 * 1024
_VERSION = re.compile(r'[0-9a-f]{64}\Z')
_MODULE = re.compile(r'deploy_[^/]*\.py\Z')
_FIELDS = ('st_dev', 'st_ino', 'st_size', 'st_mtime_ns', 'st_ctime_ns', 'st_mode', 'st_uid', 'st_gid')


class SupportError(ValueError):
    pass


@dataclass(frozen=True)
class Support:
    version: str
    files: dict
    helper_bytes: bytes

    @property
    def updater(self):
        return self.version

    @property
    def helper(self):
        return hashlib.sha256(self.helper_bytes).hexdigest()


def updater_path(version):
    return PREFIX + check_version(version) + '/' + POINTER


def check_version(version):
    if type(version) is not str or not _VERSION.fullmatch(version):
        raise SupportError('invalid updater version')
    return version


def version_of(path):
    text = str(path)
    if not text.startswith(PREFIX) or not text.endswith('/' + POINTER):
        raise SupportError('updater path outside the version store')
    version = text[len(PREFIX):-len('/' + POINTER)]
    return check_version(version)


def order(names):
    names = set(names)
    modules = sorted(name for name in names if _MODULE.fullmatch(name))
    expected = ['__init__.py', *modules, 'main.py', 'proof.py', 'publish.py', FIXTURES + '/' + FIXTURE]
    if names != set(expected):
        raise SupportError('updater tree is not the closed support set')
    return expected


def identity(files):
    lines = ''.join('%s  %s\n' % (hashlib.sha256(files[name]).hexdigest(), name) for name in order(files))
    return hashlib.sha256(lines.encode('utf-8')).hexdigest()


def _owned(info, owner, group):
    return info.st_uid == owner and info.st_gid == group


def _directory(fd, name, owner, group, exact):
    try:
        child = os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
    except OSError as error:
        raise SupportError('unsafe support directory ' + name) from error
    try:
        _check_directory(os.fstat(child), owner, group, exact, name)
    except BaseException:
        os.close(child)
        raise
    return child


def _check_directory(info, owner, group, exact, name):
    mode = stat.S_IMODE(info.st_mode)
    if not stat.S_ISDIR(info.st_mode) or not _owned(info, owner, group) or (mode != 0o755 if exact else mode & 0o022):
        raise SupportError('unsafe support directory ' + name)


def _read(fd, name, owner, group, mode, limit=LIMIT):
    try:
        number = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    except OSError as error:
        raise SupportError('unsafe support file ' + name) from error
    try:
        before = os.fstat(number)
        if (not stat.S_ISREG(before.st_mode) or not _owned(before, owner, group) or stat.S_IMODE(before.st_mode) != mode
                or before.st_size > limit):
            raise SupportError('unsafe support file ' + name)
        chunks, remaining = [], limit + 1
        while remaining:
            chunk = os.read(number, min(remaining, 65536))
            if not chunk:
                break
            chunks.append(chunk)
            remaining -= len(chunk)
        data = b''.join(chunks)
        after = os.fstat(number)
        if len(data) != before.st_size or any(getattr(before, field) != getattr(after, field) for field in _FIELDS):
            raise SupportError('support file changed during read ' + name)
        return data
    finally:
        os.close(number)


def libexec(root_fd, owner=0, group=0):
    _check_directory(os.fstat(root_fd), owner, group, False, '/')
    fd = os.dup(root_fd)
    try:
        for name in ANCESTORS:
            child = _directory(fd, name, owner, group, False)
            os.close(fd)
            fd = child
        child = _directory(fd, LIBEXEC, owner, group, True)
        os.close(fd)
        return child
    except BaseException:
        os.close(fd)
        raise


def _names(fd):
    return sorted(os.listdir(fd))


def tree(root_fd, version, owner=0, group=0):
    check_version(version)
    base = libexec(root_fd, owner, group)
    opened = [base]
    try:
        for name in (VERSIONS, version, POINTER):
            opened.append(_directory(opened[-1], name, owner, group, True))
        updater = opened[-1]
        files = {}
        for name in _names(updater):
            if name == FIXTURES:
                continue
            files[name] = _read(updater, name, owner, group, 0o644)
        if FIXTURES not in _names(updater):
            raise SupportError('updater tree is not the closed support set')
        fixtures = _directory(updater, FIXTURES, owner, group, True)
        opened.append(fixtures)
        if _names(fixtures) != [FIXTURE]:
            raise SupportError('updater fixtures are not the closed support set')
        files[FIXTURES + '/' + FIXTURE] = _read(fixtures, FIXTURE, owner, group, 0o644)
        if identity(files) != version:
            raise SupportError('updater tree digest does not match its version')
        return files
    finally:
        for fd in reversed(opened):
            os.close(fd)


def helper(root_fd, owner=0, group=0):
    fd = libexec(root_fd, owner, group)
    try:
        return _read(fd, HELPER, owner, group, 0o755, HELPER_LIMIT)
    finally:
        os.close(fd)


def pointer(root_fd, owner=0, group=0):
    fd = libexec(root_fd, owner, group)
    try:
        try:
            info = os.stat(POINTER, dir_fd=fd, follow_symlinks=False)
            target = os.readlink(POINTER, dir_fd=fd)
        except OSError as error:
            raise SupportError('updater pointer unreadable') from error
        if not stat.S_ISLNK(info.st_mode) or not _owned(info, owner, group):
            raise SupportError('unsafe updater pointer')
        return version_of(target)
    finally:
        os.close(fd)


def installed(root_fd, version, owner=0, group=0):
    files = tree(root_fd, version, owner, group)
    return Support(version, files, helper(root_fd, owner, group))


def valid(root_fd, version, owner=0, group=0):
    support = installed(root_fd, version, owner, group)
    if pointer(root_fd, owner, group) != version:
        raise SupportError('updater pointer names another version')
    return support


def bundle_matches(files, support):
    if files.get(HELPER) != support.helper_bytes:
        return False
    tree_files = {}
    for name, data in files.items():
        if not name.startswith(POINTER + '/'):
            continue
        relative = name[len(POINTER) + 1:]
        if relative in FIXED or _MODULE.fullmatch(relative) or relative == FIXTURES + '/' + FIXTURE:
            tree_files[relative] = data
    return tree_files == support.files
