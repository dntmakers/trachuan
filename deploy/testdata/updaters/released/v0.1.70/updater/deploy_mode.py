import stat

from .deploy_io import interrupted


CONFIGURATION = 'configuration or state invalid; bootstrap may be required'
MODES = ('verify', 'activate')


def trusted(path, mode, owner):
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != owner or stat.S_IMODE(info.st_mode) != mode:
        raise ValueError('unsafe updater configuration permissions')


def read_mode(paths):
    try:
        trusted(paths.mode, 0o644, paths.trusted_owner)
        mode = paths.mode.read_text().strip()
    except (OSError, ValueError) as error:
        if interrupted(error):
            raise
        raise ValueError(CONFIGURATION) from error
    if mode not in MODES:
        raise ValueError(CONFIGURATION)
    return mode
