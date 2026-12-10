from dataclasses import dataclass
import importlib
import os
from pathlib import Path

from .deploy_ingress_tree import PREFIX, SupportError, pointer, tree, version_of


@dataclass(frozen=True)
class Launch:
    argv: list
    version: str


def _claimed(root, here):
    return '/' + Path(here).relative_to(Path(root)).as_posix()


def start(argv, here, *, root=Path('/'), owner=0, group=0, package='updater'):
    try:
        claimed = _claimed(root, here)
        version = version_of(claimed)
        rest = list(argv[1:])
        if rest and rest[0].startswith(PREFIX):
            if rest[0] != claimed:
                raise SupportError('launcher resolved another updater path')
            rest = rest[1:]
        root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            files = tree(root_fd, version, owner, group)
            if pointer(root_fd, owner, group) != version:
                raise SupportError('updater pointer names another version')
        finally:
            os.close(root_fd)
    except (SupportError, OSError, ValueError) as error:
        raise SystemExit('deploy: updater tree invalid: ' + str(error)) from None
    for name in sorted(files):
        if not (name.startswith('deploy_ingress_') and name.endswith('.py')):
            continue
        try:
            module = importlib.import_module(package + '.' + name[:-3])
            loaded = Path(module.__file__).resolve().parent
        except Exception as error:
            raise SystemExit('deploy: updater module failed to load: ' + name + ': ' + type(error).__name__) from None
        if loaded != Path(here):
            raise SystemExit('deploy: updater module loaded from another tree: ' + name)
    return Launch(rest, version)
