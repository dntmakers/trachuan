import argparse
import errno
import os
from pathlib import Path
import re
import stat
import subprocess
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from updater.deploy_ingress_deploy_lock import held
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections
from updater.deploy_ingress_receipt import read_receipt
from updater.deploy_ingress_support import NotRetained, plan, retained_files
from updater.deploy_ingress_tree import FIXED, FIXTURE, FIXTURES, HELPER, Support, identity
from updater.deploy_io import atomic
from updater.deploy_verify import candidate_policy, policy


HOLDS_WAIT = 30
REFUSED = 3
INSTALLED_CHECK = ('import sys\nsys.dont_write_bytecode = True\nsys.path.insert(0, sys.argv[1])\n'
                   'from updater.deploy_verify import policy\n'
                   'try:\n    policy(sys.argv[2])\nexcept ValueError:\n    sys.exit(%d)\n' % REFUSED)


def sync_directory(path):
    descriptor = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def file(source, target, policy_file=False, mode=0o644):
    source, target = Path(source), Path(target)
    if policy_file:
        policy(source)
    atomic(target, source.read_bytes(), mode)


def installed_tree(root):
    pointer = Path(root) / 'usr/local/libexec/trachuan/updater'
    if not os.path.lexists(pointer):
        return None
    versions = Path(os.path.realpath(Path(root) / 'usr/local/libexec/trachuan/updaters'))
    resolved = Path(os.path.realpath(pointer))
    if (not pointer.is_symlink() or resolved.name != 'updater' or resolved.parent.parent != versions
            or re.fullmatch('[0-9a-f]{64}', resolved.parent.name) is None):
        sys.exit('install: the installed updater pointer is not an updater tree')
    if not os.path.lexists(resolved):
        return None
    if not resolved.is_dir():
        sys.exit('install: the installed updater pointer is not an updater tree')
    return resolved.parent


def policy_early(source, target, root='/'):
    source = Path(source)
    if source.is_symlink() or not source.is_file():
        sys.exit('install: the candidate policy is not a regular file')
    installed = installed_tree(root)
    if installed is None:
        return 'absent'
    result = subprocess.run([sys.executable, '-I', '-c', INSTALLED_CHECK, str(installed), str(source)],
                            stdin=subprocess.DEVNULL, capture_output=True)
    if result.returncode == REFUSED:
        return 'refused'
    if result.returncode != 0:
        sys.exit('install: the installed updater could not check the candidate policy')
    file(source, target, policy_file=True)
    return 'published'


def tree(path):
    path = Path(path)
    directories = [path]
    for child in path.rglob('*'):
        if child.is_dir():
            directories.append(child)
        else:
            with child.open('rb') as source:
                os.fsync(source.fileno())
    for directory in reversed(directories):
        sync_directory(directory)


def rename(source, target):
    os.replace(source, target)
    sync_directory(Path(target).parent)


def ingress_withdraw(root='/', owner=0, group=0, environ=os.environ):
    root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        with held(root_fd, owner, environ=environ):
            store = Projections(root_fd, owner, group)
            try:
                with acquire(root_fd, owner, timeout=HOLDS_WAIT) as lock:
                    store.withdraw(lock)
            finally:
                store.close()
    finally:
        os.close(root_fd)


def regular(base, relative):
    *directories, name = relative.split('/')
    fd = os.open(base, os.O_RDONLY | os.O_DIRECTORY)
    try:
        for part in directories:
            child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = child
        number = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    except OSError as error:
        if error.errno in (errno.ELOOP, errno.ENOTDIR, errno.ENXIO):
            raise ValueError('%s is not a regular file' % relative) from None
        raise
    finally:
        os.close(fd)
    if not stat.S_ISREG(os.fstat(number).st_mode):
        os.close(number)
        raise ValueError('%s is not a regular file' % relative)
    with os.fdopen(number, 'rb') as stream:
        return stream.read()


def candidate(source):
    source = Path(source)
    names = [*FIXED, *(path.name for path in source.glob('deploy_*.py')), FIXTURES + '/' + FIXTURE]
    files = {name: regular(source, name) for name in names}
    return Support(identity(files), files, regular(source.parent, HELPER))


def candidate_bundles(root, policy_file, owner=0):
    stores = []

    def load(release):
        if not stores:
            from updater.deploy_io import command
            from updater.deploy_store import Paths, Store
            stores.append(Store(Paths(root), candidate_policy(policy_file, owner), command))
        return retained_files(stores[0], release)
    return load


def support_check(source, root='/', owner=0, group=0, environ=os.environ, load_bundle=None, receipt=None):
    source = Path(source)
    support = candidate(source)
    root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        with held(root_fd, owner, environ=environ):
            plan(root_fd, support, owner=owner, group=group,
                 load_bundle=load_bundle or candidate_bundles(Path(root), source.parent / 'deploy-policy.json', owner),
                 receipt=receipt or (lambda: read_receipt(root_fd, owner)))
    finally:
        os.close(root_fd)


def check_command(source, **options):
    try:
        support_check(source, **options)
    except NotRetained:
        sys.exit('install: bundle is not a retained release')
    except (OSError, ValueError) as error:
        sys.exit('install: support check failed: %s' % error)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('kind', choices=('policy', 'policy-early', 'file', 'executable', 'tree', 'rename', 'directory',
                                         'ingress-withdraw', 'support-check'))
    parser.add_argument('source', type=Path, nargs='?')
    parser.add_argument('target', type=Path, nargs='?')
    args = parser.parse_args()
    if (args.kind in ('ingress-withdraw', 'support-check')) != (args.source is None):
        parser.error('ingress-withdraw and support-check take no path; every other action needs one')
    if args.kind == 'support-check':
        check_command(Path(__file__).resolve().parent)
    elif args.kind == 'ingress-withdraw':
        ingress_withdraw()
    elif args.kind == 'tree':
        tree(args.source)
    elif args.kind == 'directory':
        sync_directory(args.source)
    elif args.kind == 'rename':
        rename(args.source, args.target)
    elif args.kind == 'policy-early':
        if policy_early(args.source, args.target) == 'refused':
            print('install: the installed updater refuses the new policy; it is published after the updater switch',
                  file=sys.stderr)
    else:
        file(args.source, args.target, policy_file=args.kind == 'policy',
             mode=0o755 if args.kind == 'executable' else 0o644)


if __name__ == '__main__':
    main()
