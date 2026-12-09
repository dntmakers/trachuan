import inspect
from pathlib import Path
import shutil
import unittest
from unittest import mock

from . import deploy_ingress_cli as cli
from .deploy_host import Host
from .deploy_ingress_exec_adapter import HostServices
from .deploy_ingress_exec_services import Foreign, Services
from .deploy_store import Paths
from .deploy_verify import policy
from .ingress_exec_fixture import FakeServices
from .ingress_hold_command_test import HoldCommandFixture
from .ingress_objects_test import restat
from .ingress_vectors import canonical, deployment, h


POLICY = Path(__file__).resolve().parent.parent / 'deploy-policy.json'


def members(cls):
    return {name: list(inspect.signature(getattr(cls, name)).parameters) for name in vars(Services)
            if not name.startswith('_') and callable(getattr(Services, name))}


class ServicesShapeTest(unittest.TestCase):
    def test_host_and_fake_services_match_the_protocol(self):
        expected = members(Services)
        self.assertIn('secret_policy', expected)
        self.assertEqual(expected['unit'], ['self', 'action', 'gate', 'after_install', 'spend'])
        self.assertEqual(expected['install'], ['self', 'gate', 'spend'])
        self.assertEqual(members(HostServices), expected)
        self.assertEqual(members(FakeServices), expected)


class ProductionExecutorTest(HoldCommandFixture):
    def test_the_production_factory_builds_an_executor_over_real_services(self):
        paths = Paths(self.root)
        paths.policy.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(POLICY, paths.policy)
        paths.policy.chmod(0o644)
        (paths.state / 'state.json').write_bytes(canonical(deployment(h('manifest'), bundle=h('bundle'))) + b'\n')
        (paths.state / 'state.json').chmod(0o600)
        real = Path.lstat

        def lstat(path):
            info = real(path)
            return restat(info, st_uid=0) if path == paths.policy else info
        host = Host(paths, runner=self.runner)
        gate = dict(manifest=h('manifest'), bundle=h('bundle'), contracts=dict(sha256=h('contracts'), bytes=1), floor='1')
        with mock.patch.object(Path, 'lstat', lstat), cli._executor(self.context(), self.root_fd, host, self.lock) as executor:
            self.assertIsInstance(executor.services, HostServices)
            self.assertEqual(executor.resolver.secret_policy(), frozenset(policy(POLICY)['secrets']))
            self.assertIsNone(executor.replay())
            with self.assertRaisesRegex(Foreign, 'retained release is missing'):
                executor.effects.run([dict(kind='install', gate=gate), dict(kind='unit', action='reset-caddy', gate=gate)], 1)
        self.assertFalse((self.deploy_dir / 'ingress-replay.json').exists())


if __name__ == '__main__':
    unittest.main()
