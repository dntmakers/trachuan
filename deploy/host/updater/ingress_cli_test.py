from contextlib import redirect_stderr
import dataclasses
import fcntl
import io
import os
from pathlib import Path
import unittest
from unittest import mock

from updater import deploy_ingress_cli as cli
from updater import deploy_ingress_deploy_lock as deploy_lock
from updater import deploy_io
from updater import main
from updater.deploy_contract import Selection
from updater.deploy_ingress_failures import fold_note
from updater.deploy_ingress_projection import Projections
from updater.deploy_store import Paths
from updater.deploy_verify import COSIGN
from updater.ingress_edges_test import BOTH, EdgeRunner
from updater.ingress_host_fixture import HostFixture
from updater.ingress_projection_test import selection
from updater.ingress_support_store_test import retain
from updater.ingress_support_test import Contracts, bundle
from updater.verification_test import FIXTURE_POLICY


class CliFixture(HostFixture):
    def setUp(self):
        super().setUp()
        self.environ = {}
        self.marker = self.state_dir / 'holds/deploy-hold'
        self.canonical = self.state_dir / 'deploy-hold'
        self.projection = self.state_dir / 'ingress-capability.json'
        self.election = self.root / 'run/trachuan-ingress/election.json'
        self.runner = EdgeRunner()

    def context(self):
        return cli.Context(root=self.root, owner=self.owner, group=self.group, environ=self.environ,
                           load_bundle=lambda root, owner, group: (lambda release: bundle()),
                           contracts=lambda root, owner: Contracts(Selection.of({})),
                           boot=lambda root: '0' * 32, receipt=lambda root_fd, owner: (lambda: None),
                           runner=self.runner, executor=self.executor)

    def executor(self, ctx, root_fd, host, lock):
        raise AssertionError('executor used without a ledger')

    def invoke(self, *argv):
        errors = io.StringIO()
        forbidden = AssertionError('deploy-mode, backup lock or updater touched')
        with mock.patch.object(cli, 'context', side_effect=self.context), \
                mock.patch.object(main.os, 'geteuid', return_value=0), mock.patch.object(main.os, 'umask'), \
                mock.patch.object(main, 'Paths', side_effect=forbidden), mock.patch.object(main, 'Updater', side_effect=forbidden), \
                mock.patch.object(main, 'Lock', side_effect=forbidden), mock.patch.object(main, 'trusted', side_effect=forbidden), \
                mock.patch.object(main, 'deploy_lock', side_effect=forbidden), redirect_stderr(errors):
            code = main.main(list(argv), self.version)
        return code, errors.getvalue()


class HoldCommandTest(CliFixture):
    def test_set_takes_only_the_short_lock_and_clear_deploy_needs_the_deploy_lock(self):
        path = self.root / 'run/trachuan-deploy.lock'
        fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o600)
        self.addCleanup(os.close, fd)
        fcntl.flock(fd, fcntl.LOCK_EX)
        self.assertEqual(self.invoke('hold', 'set', 'deploy'), (0, ''))
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (b'held\n', b'held\n'))
        self.assertEqual(self.runner.stopped(), BOTH)
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (1, 'deploy: hold clear deploy failed: deploy lock busy\n'))
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (b'held\n', b'held\n'))
        fcntl.flock(fd, fcntl.LOCK_UN)
        self.assertEqual(self.invoke('hold', 'clear', 'deploy'), (0, ''))
        self.assertFalse(self.marker.exists() or self.canonical.exists())
        self.assertEqual(self.runner.stopped(), BOTH)

    def test_a_failed_command_prints_the_folded_notes(self):
        error = ValueError('boom')
        fold_note(error, 'pin cleanup failed: OSError()')
        with mock.patch.object(cli, '_support', side_effect=error):
            self.assertEqual(self.invoke('ingress-support'), (1, 'deploy: ingress-support failed: boom; pin cleanup failed: OSError()\n'))

    def test_hold_names_and_arguments_are_closed(self):
        for argv in (('hold', 'set', 'portal-secret'), ('hold', 'clear'),
                     ('hold', 'reconcile', '--projection-at-start', 'absent'), ('hold', 'check')):
            with self.subTest(argv=argv), self.assertRaises(SystemExit):
                self.invoke(*argv)

    def test_reconcile_reads_the_projection_live(self):
        self.marker.write_bytes(b'held\n')
        self.marker.chmod(0o644)
        self.assertEqual(self.invoke('hold', 'reconcile'), (0, ''))
        self.assertFalse(self.marker.exists() or self.canonical.exists())
        self.write_state(active='a' * 64)
        self.assertEqual(self.invoke('ingress-support')[0], 0)
        self.marker.write_bytes(b'held\n')
        self.marker.chmod(0o644)
        self.assertEqual(self.invoke('hold', 'reconcile'), (0, ''))
        self.assertFalse(self.marker.exists() or self.canonical.exists())
        self.projection.write_bytes(selection(mode='blocked', floor='9').raw)
        self.marker.write_bytes(b'held\n')
        self.marker.chmod(0o644)
        self.assertEqual(self.invoke('hold', 'reconcile'), (0, ''))
        self.assertEqual(self.canonical.read_bytes(), b'held\n')

    def test_reconcile_with_an_unreadable_projection_closes_and_fails(self):
        self.canonical.write_bytes(b'deployment held\n')
        self.canonical.chmod(0o644)
        self.projection.write_bytes(b'{}\n')
        self.projection.chmod(0o644)
        code, errors = self.invoke('hold', 'reconcile')
        self.assertEqual(code, 1)
        self.assertIn('projection', errors)
        self.assertEqual(self.marker.read_bytes(), b'held\n')

    def test_reconcile_needs_the_deploy_lock_and_reuses_an_inherited_one(self):
        path = self.root / 'run/trachuan-deploy.lock'
        fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o600)
        self.addCleanup(os.close, fd)
        fcntl.flock(fd, fcntl.LOCK_EX)
        self.assertEqual(self.invoke('hold', 'reconcile')[0], 1)
        self.environ = {deploy_lock.ENV: str(fd)}
        self.assertEqual(self.invoke('hold', 'reconcile'), (0, ''))


class InstallCommandTest(CliFixture):
    def test_fresh_host_install_succeeds_closed(self):
        self.assertEqual(self.invoke('ingress-support'), (0, ''))
        code, errors = self.invoke('elect-ingress')
        self.assertEqual(code, 0)
        self.assertIn('closed', errors)
        self.assertFalse(self.projection.exists() or self.election.exists())

    def test_support_then_installer_election_on_a_legacy_host_owes_no_start(self):
        self.write_state(active='a' * 64)
        self.assertEqual(self.invoke('ingress-support'), (0, ''))
        self.assertEqual(self.invoke('elect-ingress', '--installer'), (0, ''))
        self.assertTrue(self.election.exists())
        self.assertEqual(os.listdir(self.election.parent), ['election.json'])

    def test_an_election_without_the_installer_flag_owes_the_legacy_start(self):
        self.write_state(active='a' * 64)
        self.assertEqual(self.invoke('ingress-support'), (0, ''))
        self.assertEqual(self.invoke('elect-ingress'), (0, ''))
        self.assertEqual(sorted(os.listdir(self.election.parent)), ['caddy-start-owed', 'election.json'])
        store = Projections(self.root_fd, self.owner, self.group)
        self.addCleanup(store.close)
        self.assertEqual(store.owed_record(), (self.election.parent / 'caddy-start-owed').read_bytes())

    def test_the_installer_flag_belongs_only_to_the_election(self):
        for argv in (('ingress-support', '--installer'), ('elect-ingress', '--installer', 'extra'),
                     ('hold', 'reconcile', '--installer')):
            with self.subTest(argv=argv), self.assertRaises(SystemExit):
                self.invoke(*argv)

    def test_failures_exit_nonzero_with_a_fixed_message(self):
        self.write_state(active='a' * 64)
        (self.libexec / 'ingress-hold.py').chmod(0o777)
        code, errors = self.invoke('ingress-support')
        self.assertEqual(code, 1)
        self.assertTrue(errors.startswith('deploy: ingress-support failed'))
        (self.libexec / 'ingress-hold.py').chmod(0o755)
        (self.root / 'run/trachuan-ingress').mkdir(mode=0o777)
        (self.root / 'run/trachuan-ingress').chmod(0o777)
        self.assertEqual(self.invoke('elect-ingress')[0], 1)

    def test_install_commands_need_the_launcher_version(self):
        with mock.patch.object(cli, 'context', side_effect=self.context), \
                mock.patch.object(main.os, 'geteuid', return_value=0), mock.patch.object(main.os, 'umask'), \
                redirect_stderr(io.StringIO()):
            self.assertEqual(main.main(['ingress-support'], None), 1)
            self.assertEqual(main.main(['elect-ingress'], None), 1)


class RealStoreTest(CliFixture):
    def setUp(self):
        super().setUp()
        self.policy = Paths(self.root).policy
        self.policy.parent.mkdir(parents=True, exist_ok=True)
        self.policy.write_bytes(deploy_io.canonical(FIXTURE_POLICY))
        self.policy.chmod(0o644)
        self.verified = []
        patch = mock.patch.object(deploy_io, 'command', side_effect=self.cosign)
        patch.start()
        self.addCleanup(patch.stop)

    def cosign(self, args, **kwargs):
        self.assertEqual(list(args[:2]), [COSIGN, 'verify-blob'])
        self.verified.append(Path(args[-1]).parent.name)
        return b''

    def context(self):
        return dataclasses.replace(super().context(), load_bundle=cli._bundles)

    def test_support_verifies_a_retained_release_through_the_real_store(self):
        active = retain(self.deploy_dir / 'artifacts', 21, bundle())
        self.write_state(active=active)
        self.assertEqual(self.invoke('ingress-support'), (0, ''))
        self.assertEqual(self.verified, [active])
        self.assertTrue(self.projection.exists())

    def candidate_policy(self, data=None, mode=0o644):
        path = self.root / 'bundle-policy.json'
        path.write_bytes(deploy_io.canonical(FIXTURE_POLICY) if data is None else data)
        path.chmod(mode)
        return path

    def test_support_verifies_under_the_policy_the_flag_names_not_the_installed_one(self):
        active = retain(self.deploy_dir / 'artifacts', 21, bundle())
        self.write_state(active=active)
        self.policy.write_bytes(b'{}')
        self.assertEqual(self.invoke('ingress-support')[0], 1)
        self.assertEqual(self.invoke('ingress-support', '--policy', str(self.candidate_policy())), (0, ''))
        self.assertEqual(self.verified, [active])

    def test_support_refuses_a_flag_policy_that_does_not_validate_or_is_unsafe(self):
        active = retain(self.deploy_dir / 'artifacts', 21, bundle())
        self.write_state(active=active)
        link = self.root / 'link.json'
        link.symlink_to(self.candidate_policy())
        for name, path in (('invalid', self.candidate_policy(b'{}')), ('writable', self.candidate_policy(mode=0o666)),
                           ('link', link), ('relative', Path('bundle-policy.json')), ('missing', self.root / 'absent.json')):
            with self.subTest(name=name):
                self.assertEqual(self.invoke('ingress-support', '--policy', str(path))[0], 1)
        self.assertEqual(self.verified, [])
        self.assertFalse(self.projection.exists())

    def test_the_policy_flag_belongs_only_to_ingress_support(self):
        for argv in (('elect-ingress', '--policy', '/x'), ('hold', 'reconcile', '--policy', '/x')):
            with self.subTest(argv=argv), self.assertRaises(SystemExit):
                self.invoke(*argv)

    def test_the_store_trusts_only_a_policy_its_owner_wrote(self):
        store, rules = cli._store(self.root, self.owner, self.group, deploy_io.command)
        self.assertEqual((store.paths.trusted_owner, store.paths.trusted_group), (self.owner, self.group))
        self.assertEqual(rules, store.rules)
        with self.assertRaisesRegex(ValueError, 'unsafe updater configuration permissions'):
            cli._store(self.root, self.owner + 1, self.group, deploy_io.command)


if __name__ == '__main__':
    unittest.main()
