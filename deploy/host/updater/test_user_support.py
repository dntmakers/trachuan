from functools import wraps

from .deploy_user import UserCommand


def fake_argv(args):
    return list(args.argv) if isinstance(args, UserCommand) else args


def fake_runner(function):
    @wraps(function)
    def run(*args, **kwargs):
        return function(*(fake_argv(value) for value in args), **kwargs)
    return run
