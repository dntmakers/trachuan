from functools import wraps

from .deploy_release_shape import HEALTHY, SHAPE
from .deploy_user import UserCommand


CONNECT_CHECK = b'SET standard_conforming_strings=on;\nSELECT 1;'


def fake_argv(args):
    return list(args.argv) if isinstance(args, UserCommand) else args


def is_connect_check(args, kwargs):
    if 'psql' not in args or '-d' not in args or '-U' not in args or kwargs.get('input') != CONNECT_CHECK:
        return False
    return args[args.index('-d') + 1] != 'postgres' and args[args.index('-U') + 1] != 'postgres'


def is_shape_check(args, kwargs):
    return 'psql' in args and '-U' in args and args[args.index('-U') + 1] == 'auth_owner' and kwargs.get('input') == SHAPE.encode()


def fake_runner(function=None, *, sees_connect_check=False, sees_shape=False):
    def decorate(function):
        @wraps(function)
        def run(*args, **kwargs):
            args = tuple(fake_argv(value) for value in args)
            if not sees_connect_check and any(isinstance(value, list) and is_connect_check(value, kwargs) for value in args):
                return b'1\n'
            if not sees_shape and any(isinstance(value, list) and is_shape_check(value, kwargs) for value in args):
                return HEALTHY.encode() + b'\n'
            return function(*args, **kwargs)
        return run
    return decorate if function is None else decorate(function)
