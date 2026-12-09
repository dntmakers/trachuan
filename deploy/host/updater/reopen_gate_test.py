import hashlib
import os
import unittest
from unittest import mock

from updater import deploy_activate
from updater import deploy_run
from updater.activation_test import ActivationFixture, Crash
from updater.deploy_ingress_codec import build
from updater.deploy_ingress_edges import gate_refusal
from updater.deploy_ready import reopen_ingress
from updater.deploy_state import State
from updater.ingress_projection_test import selection
from updater.ingress_gate_driver import driver, gate_verdict
from updater.ingress_vectors import fixture
from updater.reopen_forward_test import ForwardFixture
from updater.test_user_support import fake_argv


class GateRuleTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def test_an_open_gate_has_no_refusal(self):
        self.assertIsNone(gate_refusal(self.paths))

    def test_a_missing_election_refuses(self):
        (self.paths.root / 'run/trachuan-ingress/election.json').unlink()
        self.assertEqual(gate_refusal(self.paths), 'election')

    def test_a_missing_runtime_directory_refuses(self):
        (self.paths.root / 'run/trachuan-ingress/election.json').unlink()
        (self.paths.root / 'run/trachuan-ingress').rmdir()
        self.assertEqual(gate_refusal(self.paths), 'election')

    def test_an_election_from_another_boot_refuses(self):
        (self.paths.root / 'proc/sys/kernel/random/boot_id').write_text('ffffabcd-0123-4abc-8def-0123456789ab\n')
        self.assertEqual(gate_refusal(self.paths), 'election')

    def test_an_unreadable_boot_identity_refuses(self):
        (self.paths.root / 'proc/sys/kernel/random/boot_id').write_text('not a boot id\n')
        self.assertEqual(gate_refusal(self.paths), 'election')

    def test_an_election_for_another_projection_refuses(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        raw = projection.read_bytes()
        projection.write_bytes(raw.replace(b'"floor":"0"', b'"floor":"1"'))
        self.assertNotEqual(projection.read_bytes(), raw)
        self.assertEqual(gate_refusal(self.paths), 'election')

    def test_a_helper_that_differs_from_the_projection_refuses(self):
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.assertEqual(gate_refusal(self.paths), 'helper')

    def test_an_unopenable_root_refuses(self):
        with mock.patch('updater.deploy_ingress_edges.os.open', side_effect=OSError('no root')):
            self.assertEqual(gate_refusal(self.paths), 'unreadable')

    def test_a_restore_hold_still_refuses(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(gate_refusal(self.paths), 'hold')


class GateParityTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def gate_opens(self):
        request = dict(root=str(self.paths.root), owner=os.getuid(), group=self.paths.trusted_group, kind='runtime')
        return gate_verdict(request) == 0

    def prepare(self, label):
        root, holds = self.paths.root, self.paths.holds_state
        projection, helper = holds / 'ingress-capability.json', self.paths.libexec / 'ingress-hold.py'
        if label == 'no election':
            (root / 'run/trachuan-ingress/election.json').unlink()
        elif label == 'other boot':
            (root / 'proc/sys/kernel/random/boot_id').write_text('ffffabcd-0123-4abc-8def-0123456789ab\n')
        elif label == 'other projection':
            projection.write_bytes(projection.read_bytes().replace(b'"floor":"0"', b'"floor":"1"'))
        elif label == 'other helper':
            helper.write_bytes(helper.read_bytes() + b'\n')
        elif label == 'no helper':
            helper.unlink()
        elif label == 'unsafe helper':
            helper.chmod(0o775)
        elif label == 'restore hold':
            (holds / 'restore-hold').write_bytes(b'held\n')

    def test_the_updater_refuses_exactly_when_the_gate_would(self):
        for label in ('open', 'no election', 'other boot', 'other projection', 'other helper', 'no helper', 'unsafe helper',
                      'restore hold'):
            with self.subTest(label):
                self.setUp()
                self.prepare(label)
                self.assertEqual(gate_refusal(self.paths) is None, self.gate_opens())
                self.assertEqual(self.gate_opens(), label == 'open')


class Enabling:
    def enable(self):
        helper = hashlib.sha256((self.paths.libexec / 'ingress-hold.py').read_bytes()).hexdigest()
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(selection(mode='enabled', helper=helper, floor='15').raw)
        self.elect_boot('enabled')
        directory = self.paths.root / 'var/lib/trachuan-deploy'
        directory.mkdir(parents=True, exist_ok=True)
        directory.chmod(0o700)
        self.ledger = directory / 'deploy-hold-ownership.json'
        self.ledger.write_bytes(build('Ledger', fixture('ledger-steady-open')).raw)
        self.ledger.chmod(0o600)

    def real_gate_verdict(self):
        request = dict(root=str(self.paths.root), owner=os.getuid(), group=self.paths.trusted_group, kind='runtime')
        return gate_verdict(request, driver(step=2000))


class EnabledGateTest(Enabling, ActivationFixture, unittest.TestCase):
    real_gate = True

    def setUp(self):
        super().setUp()
        self.enable()

    def test_the_real_gate_refuses_an_enabled_start_without_a_permit_and_so_does_the_check(self):
        self.assertEqual(self.real_gate_verdict(), 75)
        self.assertEqual(gate_refusal(self.paths), 'enabled')

    def test_an_enabled_projection_closes_the_reopen(self):
        self.host.hold()
        outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual((outcome.kind, outcome.reason), ('closed', 'enabled'))
        self.assertTrue(self.paths.hold.exists())

    def test_the_activation_defers_in_enabled_mode_before_any_write(self):
        before = self.state.path.read_bytes()
        self.calls.clear()
        with self.assertRaises(deploy_activate.ActivationDeferred) as caught:
            self.engine.activate(self.new)
        self.assertEqual(str(caught.exception), 'enabled')
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertIsNone(State(self.state.path).data['journal'])
        self.assertEqual(self.calls, [])

    def test_a_restore_hold_is_reported_before_the_mode(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(gate_refusal(self.paths), 'hold')

    def test_a_restore_marker_refuses(self):
        (self.paths.holds_state / 'holds' / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(gate_refusal(self.paths), 'hold')

    def test_a_ledger_that_is_not_open_refuses(self):
        self.ledger.write_bytes(build('Ledger', fixture('ledger-steady-held')).raw)
        self.assertEqual(gate_refusal(self.paths), 'ledger')

    def test_a_blocked_projection_refuses(self):
        projection = self.paths.holds_state / 'ingress-capability.json'
        projection.write_bytes(selection(mode='blocked', floor='15').raw)
        self.assertEqual(gate_refusal(self.paths), 'projection')


class EnabledRollbackTest(Enabling, ActivationFixture, unittest.TestCase):
    real_gate = True

    def test_a_legacy_rollback_in_enabled_mode_restores_services_and_skips_the_caddy_start(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.enable()
        self.calls.clear()
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(any('start' in args and 'trachuan-caddy.service' in args for args, _ in self.calls))
        self.assertTrue(any('start' in args and 'trachuan-server.service' in args for args, _ in self.calls))


class EnabledRunTest(Enabling, ForwardFixture, unittest.TestCase):
    activated = False

    def test_a_run_in_enabled_mode_reports_the_deferred_activation_and_why(self):
        self.enable()
        self.assertEqual(self.app.run(), 0)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('skipped', 'activate'))
        self.assertIn('activation deferred', report['message'])
        self.assertIn('enabled', report['message'])
        self.assertIsNone(State(self.state.path).data['journal'])


class ActivationDeferTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def deferred(self):
        before = self.state.path.read_bytes()
        self.calls.clear()
        with mock.patch.object(self.store, 'retain') as retain, \
                self.assertRaises(deploy_activate.ActivationDeferred) as caught:
            self.engine.activate(self.new)
        retain.assert_not_called()
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertIsNone(State(self.state.path).data['journal'])
        self.assertEqual(self.calls, [])
        return str(caught.exception)

    def test_a_restore_hold_defers_the_activation_before_any_write(self):
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.assertEqual(self.deferred(), 'hold')

    def test_a_missing_election_defers_the_activation_before_any_write(self):
        (self.paths.root / 'run/trachuan-ingress/election.json').unlink()
        self.assertEqual(self.deferred(), 'election')


class DeferredReleaseTest(ForwardFixture, unittest.TestCase):
    activated = False

    def test_a_deferred_activation_reports_why_and_runs_after_the_closure_clears(self):
        restore = self.paths.holds_state / 'restore-hold'
        restore.write_bytes(b'held\n')
        self.assertEqual(self.app.run(), 0)
        report = self.result()
        self.assertEqual((report['status'], report['step']), ('skipped', 'activate'))
        self.assertIn('deferred', report['message'])
        self.assertIn('hold', report['message'])
        self.assertIsNone(State(self.state.path).data['journal'])
        self.assertEqual(State(self.state.path).data['active'], self.old.hash)
        restore.unlink()
        (self.paths.holds_state / 'holds' / 'restore-hold').unlink(missing_ok=True)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(State(self.state.path).data['active'], self.new.hash)
        self.assertEqual(self.result()['status'], 'ok')


class RollbackRefusalTest(ActivationFixture, unittest.TestCase):
    real_gate = True

    def started(self, unit):
        return any('start' in args and 'trachuan-' + unit + '.service' in args for args, _ in self.calls)

    def test_a_rollback_while_the_gate_refuses_restores_services_and_keeps_the_hold(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        (self.paths.holds_state / 'restore-hold').write_bytes(b'held\n')
        self.calls.clear()
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertEqual(State(self.state.path).data['journal']['status'], 'rolled_back')
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue(self.started('server') and self.started('web'))
        self.assertFalse(self.started('caddy'))
        self.assertFalse(any(args[:1] == ['curl'] and 'https://trachuan.vn/' in args for args, _ in self.calls))

    def test_a_rollback_with_an_open_gate_still_reopens(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(self.new)
        self.calls.clear()
        self.assertEqual(self.engine.recover(), 'rolled_back')
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(self.started('caddy'))


if __name__ == '__main__':
    unittest.main()
