import argparse
import json
import os
from pathlib import Path
import signal
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from updater.deploy_ingress_launch import start
LAUNCH = start(sys.argv, Path(__file__).resolve().parent) if __name__ == '__main__' else None

from updater import deploy_ingress_cli, deploy_logins
from updater.deploy_contract import contract_failure
from updater.deploy_ingress_deploy_lock import DeployLockError, deploy_lock
from updater.deploy_host import Host
from updater.deploy_mode import CONFIGURATION, trusted
from updater.deploy_run import contract_closed, Updater
from updater.deploy_store import Paths
from updater.deploy_io import Busy, Lock, stop
from updater.deploy_result import Result, ResultUnwritable
from updater.deploy_state import State


def interrupted(signum, frame):
    stop.request()


def unwritable(failure):
    print('deploy: ' + str(failure), file=sys.stderr)
    print('deploy: ' + failure.intended(), file=sys.stderr)
    return 1


def main(argv=None, version=None):
    if os.geteuid() != 0:
        sys.exit('deploy: run as root')
    os.umask(0o077)
    parser = argparse.ArgumentParser()
    subcommands = parser.add_subparsers(dest='command', required=True)
    subcommands.add_parser('run')
    subcommands.add_parser('status')
    bootstrap = subcommands.add_parser('bootstrap')
    bootstrap.add_argument('manifest_sha256')
    bootstrap.add_argument('--release-floor', type=int)
    bootstrap.add_argument('--contracts')
    logins = subcommands.add_parser('logins').add_subparsers(dest='logins_action', required=True)
    logins.add_parser('provision')
    deploy_ingress_cli.register(subcommands)
    args = parser.parse_args(argv)
    if args.command in deploy_ingress_cli.COMMANDS:
        return deploy_ingress_cli.run(args, version)
    paths = Paths()
    if args.command == 'logins':
        return deploy_logins.run(paths)
    try:
        trusted(paths.policy, 0o644, paths.trusted_owner)
        app = Updater(paths)
        if args.command == 'status':
            print(json.dumps(app.status(), sort_keys=True))
            return 0
        if args.command == 'bootstrap':
            return app.bootstrap(args.manifest_sha256, release_floor=args.release_floor, contracts=args.contracts)
        return app.run()
    except DeployLockError as failure:
        print('deploy: ' + str(failure), file=sys.stderr)
        return 1
    except ResultUnwritable as failure:
        return unwritable(failure)
    except (OSError, ValueError, KeyError, TypeError) as failure:
        if args.command == 'status' and contract_failure(failure):
            print('deploy: contract receipt invalid; the next locked deploy run holds ingress', file=sys.stderr)
            return 1
        if args.command != 'status':
            try:
                with deploy_lock(paths), Lock(paths.backup_lock, create=False):
                    result = Result(paths.result, paths.log)
                    try:
                        result.state = State(paths.state / 'state.json')
                    except ValueError as error:
                        result.host = contract_closed(error, lambda: Host(paths))
                    result.write('failed', 'configuration', CONFIGURATION)
            except ResultUnwritable as unwritten:
                unwritable(unwritten)
            except (OSError, ValueError, Busy):
                pass
        print('deploy: ' + CONFIGURATION, file=sys.stderr)
        return 1


if __name__ == '__main__':
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    sys.exit(main(LAUNCH.argv, LAUNCH.version))
