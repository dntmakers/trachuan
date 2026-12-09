import json
import os
import shutil
import unittest
from unittest import mock

from updater import activation_test as fixture
from updater import deploy_ingress_owed as owed
from updater import deploy_ingress_lock
from updater import run_test


class HostHoldsMissingDirectoryTest(fixture.ActivationFixture, unittest.TestCase):
    def test_hold_and_clear_fall_back_to_the_canonical_file(self):
        shutil.rmtree(self.paths.holds_state / 'holds')
        self.host.hold()
        self.assertEqual(self.paths.hold.read_bytes(), b'held\n')
        self.host.clear_hold()
        self.assertFalse(self.paths.hold.exists())
        self.host.clear_hold()
        self.host.reconcile_holds()

    def test_present_directory_uses_both_files(self):
        self.host.hold()
        self.assertEqual((self.paths.holds_state / 'holds/deploy-hold').read_bytes(), b'held\n')
        self.host.clear_hold()
        self.assertFalse(self.paths.hold.exists() or (self.paths.holds_state / 'holds/deploy-hold').exists())


class RunReconcileRefusalTest(run_test.RunTest):
    def test_missing_holds_directory_is_not_a_refusal(self):
        shutil.rmtree(self.paths.holds_state / 'holds')
        with mock.patch.object(self.app.host, 'secure_ingress', create=True):
            self.app.run()
        result = json.loads(self.paths.result.read_bytes()) if self.paths.result.exists() else {}
        self.assertNotEqual(result.get('step'), 'holds')

    def test_each_cause_records_a_fixed_reason_and_keeps_edges_held(self):
        holds = self.paths.holds_state / 'holds'
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, root_fd)
        closed = 'ingress close failed: '
        refused = 'hold reconcile refused: '
        cases = (('unknown marker', lambda: (holds / 'stray').write_bytes(b'held\n'), refused + 'holds directory unsafe or unreadable'),
                 ('unsafe directory', lambda: holds.chmod(0o777), refused + 'holds directory unsafe or unreadable'),
                 ('unreadable projection', lambda: (self.paths.holds_state / 'ingress-capability.json').write_bytes(b'{}\n'),
                  closed + 'projection mode unreadable; no hold set; reopen record kept; ' + refused + 'projection unreadable'),
                 ('busy lock', lambda: self.addCleanup(
                     deploy_ingress_lock.acquire(root_fd, self.paths.trusted_owner, timeout=0).release),
                  refused + 'holds lock busy'))
        for label, damage, reason in cases:
            with self.subTest(label):
                self.paths.hold.unlink(missing_ok=True)
                (holds / 'deploy-hold').unlink(missing_ok=True)
                damage()
                self.calls.clear()
                with mock.patch('updater.deploy_host_holds.HOLDS_WAIT', 0):
                    self.assertEqual(self.app.run(), 1)
                result = json.loads(self.paths.result.read_bytes())
                self.assertEqual((result['status'], result['step'], result['message']),
                                 ('failed', 'holds', reason))
                self.assertIn(['systemctl', '--user', 'stop', 'trachuan-caddy.service'], [args for args, _ in self.calls])
                self.assertEqual(self.paths.hold.exists(), label != 'unreadable projection')
                if label == 'unreadable projection':
                    self.assertEqual(owed.intent_state(self.paths), 'opening')
                    owed.abandon_intent(self.paths)
                for path in (holds / 'stray', self.paths.holds_state / 'ingress-capability.json'):
                    path.unlink(missing_ok=True)
                holds.chmod(0o755)
                self.paths.hold.unlink(missing_ok=True)

    def test_bootstrap_continues_when_prune_cannot_read_the_projection(self):
        self.state.path.unlink()
        self.paths.mode.unlink()
        self.registry.find.return_value = self.old.directory
        self.paths.host.joinpath('images.env').write_bytes(run_test.pins(self.old.manifest))
        for name in ('server.env', 'web.env'):
            self.paths.host.joinpath(name).write_bytes(self.old.files[name])
        (self.paths.holds_state / 'ingress-capability.json').write_bytes(b'{}\n')
        self.calls.clear()
        self.assertEqual(self.app.bootstrap(self.old.hash, contracts=self.empty_contracts()), 0)
        self.assertEqual(self.paths.mode.read_text(), 'verify\n')
        self.assertIn(['systemctl', 'enable', '--now', 'trachuan-deploy.timer'], [args for args, _ in self.calls])
        self.assertEqual(json.loads(self.paths.result.read_bytes())['status'], 'bootstrapped')
        self.assertIn('release prune skipped', self.paths.log.read_text())

    def test_run_elects_through_barrier_resume_and_a_failure_never_fails_the_run(self):
        with mock.patch('updater.deploy_ingress_resume.resume_election', return_value=('elected', 'legacy')) as called, \
                mock.patch('updater.deploy_ingress_resume.running_version', return_value='a' * 64):
            self.app.run()
        self.assertEqual(called.call_count, 1)
        self.assertEqual(called.call_args.args[1], 'a' * 64)
        for effect in (('closed', 'support mismatch'), ValueError('broken')):
            with self.subTest(effect=effect):
                kwargs = dict(side_effect=effect) if isinstance(effect, Exception) else dict(return_value=effect)
                with mock.patch('updater.deploy_ingress_resume.resume_election', **kwargs), \
                        mock.patch('updater.deploy_ingress_resume.running_version', return_value='a' * 64):
                    code = self.app.run()
                result = json.loads(self.paths.result.read_bytes())
                self.assertNotEqual(result.get('step'), 'election')
                self.assertIn('ingress election', self.paths.log.read_text())
                self.assertIn(code, (0, 1))

    def test_barrier_publishes_before_the_closers_and_never_starts_caddy_before_them(self):
        start = ['systemctl', '--user', 'start', 'trachuan-caddy.service']

        class Reached(Exception):
            pass
        for interrupted in (False, True):
            with self.subTest(interrupted=interrupted):
                self.calls.clear()
                with mock.patch('updater.deploy_ingress_resume.resume_election', return_value=('elected', 'legacy')) as called, \
                        mock.patch('updater.deploy_ingress_resume.running_version', return_value='a' * 64), \
                        mock.patch('updater.deploy_run.Activator.interrupted_install', return_value=interrupted), \
                        mock.patch('updater.deploy_run.Activator.secure_ingress'), \
                        mock.patch('updater.deploy_run.Activator.enforce_stopped', side_effect=Reached), \
                        self.assertRaises(Reached):
                    self.app.run()
                self.assertEqual(called.call_count, 1)
                self.assertNotIn(start, [args for args, _ in self.calls])

    def test_run_passes_no_ledger_replay_today(self):
        with mock.patch.object(self.app.host, 'reconcile_holds') as reconcile:
            self.app.run()
        reconcile.assert_called_once_with(replay=None)


def load_tests(loader, tests, pattern):
    suite = loader.loadTestsFromTestCase(HostHoldsMissingDirectoryTest)
    for name in ('test_missing_holds_directory_is_not_a_refusal', 'test_each_cause_records_a_fixed_reason_and_keeps_edges_held',
                 'test_bootstrap_continues_when_prune_cannot_read_the_projection',
                 'test_run_elects_through_barrier_resume_and_a_failure_never_fails_the_run', 'test_run_passes_no_ledger_replay_today',
                 'test_barrier_publishes_before_the_closers_and_never_starts_caddy_before_them'):
        suite.addTest(RunReconcileRefusalTest(name))
    return suite


if __name__ == '__main__':
    unittest.main()
