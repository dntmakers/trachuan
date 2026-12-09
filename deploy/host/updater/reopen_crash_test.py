import hashlib
import os
import unittest
from unittest import mock

from updater import deploy_ingress_codec as codec
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections
from updater.deploy_ingress_support import HOLDS_WAIT

from updater import deploy_ingress_owed as owed
from updater.activation_test import Crash
from updater.deploy_io import CommandError
from updater.deploy_ready import reopen_ingress
from updater.deploy_state import State
from updater.ingress_owed_test import owed_record
from updater.reopen_report_test import ReportFixture


EARLY = ('owe', 'clear', 'start', 'probe', 'verified')
POINTS = ('owe', 'clear', 'start', 'probe', 'verified', 'discharge', 'settle')
RECORD = dict(owe='opening', clear='opening', start='opening', probe='opening', verified='opening',
              discharge='verified', settle='verified')


class CrashAtEveryStepTest(ReportFixture, unittest.TestCase):
    def patcher(self, point):
        real_systemctl, real_probe = self.host.systemctl, self.host.probe

        def systemctl(action, *names):
            if action == 'start' and 'caddy' in names:
                raise Crash()
            return real_systemctl(action, *names)

        def probe(edge=False):
            if edge:
                raise Crash()
            return real_probe(edge=edge)
        return {'owe': lambda: mock.patch.object(owed, 'owe_start', side_effect=Crash()),
                'clear': lambda: mock.patch.object(self.host, 'clear_hold', side_effect=Crash()),
                'start': lambda: mock.patch.object(self.host, 'systemctl', side_effect=systemctl),
                'probe': lambda: mock.patch.object(self.host, 'probe', side_effect=probe),
                'verified': lambda: mock.patch.object(owed, 'verify_intent', side_effect=Crash()),
                'discharge': lambda: mock.patch.object(owed, 'discharge_start', side_effect=Crash()),
                'settle': lambda: mock.patch.object(owed, 'settle_intent', side_effect=Crash())}[point]()

    def crashed(self, point):
        self.host.hold()
        with self.patcher(point), mock.patch('updater.deploy_ready.close_edges'), self.assertRaises(Crash):
            reopen_ingress(self.host, State(self.state.path).data, lambda: False)

    def reboot(self):
        runtime = self.paths.root / 'run/trachuan-ingress'
        runtime.joinpath('caddy-start-owed').unlink(missing_ok=True)
        new = 'ffffabcd-0123-4abc-8def-0123456789ab'
        (self.paths.root / 'proc/sys/kernel/random/boot_id').write_text(new + '\n')
        self.host.user('systemctl', '--user', 'stop', 'trachuan-caddy.service')
        projection = (self.paths.holds_state / 'ingress-capability.json').read_bytes()
        election = codec.build('BootElection', dict(version=1, boot=new.replace('-', ''), mode='legacy',
                                                    projection=hashlib.sha256(projection).hexdigest()))
        runtime.joinpath('election.json').unlink()
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            store = Projections(root_fd, self.paths.trusted_owner, self.paths.trusted_group)
            try:
                with acquire(root_fd, self.paths.trusted_owner, timeout=HOLDS_WAIT) as lock:
                    store.elect(election, lock, owe=True)
            finally:
                store.close()
        finally:
            os.close(root_fd)

    def run_after(self, point, reboot):
        self.crashed(point)
        self.assertEqual(owed.intent_state(self.paths), RECORD[point])
        if reboot:
            self.reboot()
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.result()['status'], 'current')
        self.assertFalse(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertIsNone(owed_record(self.paths))

    def test_every_crash_point_converges_with_the_owed_record_present(self):
        for point in POINTS:
            with self.subTest(point):
                self.setUp()
                self.run_after(point, False)
                starts = len(self.caddy_starts())
                self.assertEqual(starts, 1 if point in EARLY else 0)
                if point in EARLY:
                    self.assertTrue(self.caddy_open())

    def test_every_crash_point_converges_after_a_reboot_changes_the_boot_and_loses_the_owed_record(self):
        for point in POINTS:
            with self.subTest(point):
                self.setUp()
                self.run_after(point, True)
                self.assertEqual(len(self.caddy_starts()), 1)
                self.assertTrue(self.caddy_open())

    def test_an_opening_record_with_no_hold_and_no_owed_start_reopens_through_the_verified_path(self):
        self.paths.state.joinpath(owed.INTENT).write_bytes(owed.content(self.paths, 'opening'))
        self.paths.state.joinpath(owed.INTENT).chmod(0o600)
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(len(self.caddy_starts()), 1)
        self.assertTrue(any(args[:1] == ['curl'] and 'https://trachuan.vn/' in args for args, _, _ in self.secret_calls))
        self.assertIsNone(owed.intent_state(self.paths))

    def backup_running(self):
        job = self.paths.backup_lock.with_name('active-job')
        job.touch()
        return job

    def test_an_unfinished_reopen_is_held_before_a_backup_can_end_the_run(self):
        for label, content in (('opening', owed.content(self.paths, 'opening')), ('unsafe', b'tampered\n')):
            with self.subTest(label):
                self.setUp()
                self.paths.state.joinpath(owed.INTENT).write_bytes(content)
                self.paths.state.joinpath(owed.INTENT).chmod(0o600)
                job = self.backup_running()
                self.secret_calls.clear()
                self.app.phases = ('images',)
                self.assertEqual(self.app.run(), 0)
                self.assertEqual((self.result()['status'], self.result()['step']), ('skipped', 'backup'))
                self.assertTrue(self.paths.hold.exists())
                self.assertFalse(self.caddy_open())
                job.unlink()
                self.secret_calls.clear()
                self.assertEqual(self.app.run(), 0)
                self.assertFalse(self.paths.hold.exists())
                self.assertTrue(self.caddy_open())
                self.assertIsNone(owed.intent_state(self.paths))

    def test_a_verified_record_that_cannot_be_written_is_removed_instead_and_nothing_stops(self):
        self.host.hold()
        with mock.patch.object(owed, 'verify_intent', side_effect=OSError('no space left')):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'open')
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertFalse(self.paths.hold.exists())
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual([args for args in self.restarts() if 'trachuan-caddy.service' in args], [])

    def test_a_failed_verified_write_still_discharges_the_owed_start_before_it_removes_the_record(self):
        self.host.hold()
        with mock.patch.object(owed, 'verify_intent', side_effect=OSError('no space left')):
            reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertIsNone(owed_record(self.paths))
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_failed_reopen_that_re_set_the_hold_leaves_no_record_to_prove_a_clear(self):
        self.host.hold()
        real = self.host.systemctl

        def systemctl(action, *names):
            if action == 'start' and 'caddy' in names:
                raise CommandError('start failed')
            return real(action, *names)
        with mock.patch.object(self.host, 'systemctl', side_effect=systemctl):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'failed')
        self.assertTrue(self.paths.hold.exists())
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertIsNone(owed_record(self.paths))

    def test_a_failed_reopen_that_could_not_re_set_the_hold_keeps_the_record(self):
        self.host.hold()
        real = self.host.systemctl

        def systemctl(action, *names):
            if action == 'start' and 'caddy' in names:
                raise CommandError('start failed')
            return real(action, *names)
        with mock.patch.object(self.host, 'systemctl', side_effect=systemctl), \
                mock.patch.object(self.host, 'hold', side_effect=OSError('hold unavailable')):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'failed')
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')

    def test_a_reopen_whose_verified_write_and_discharge_both_fail_keeps_the_record_and_fails(self):
        self.host.hold()
        with mock.patch.object(owed, 'verify_intent', side_effect=OSError('no space left')), \
                mock.patch.object(owed, 'discharge_start', side_effect=OSError('busy')):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'failed')
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertTrue(owed_record(self.paths))

    def test_a_discharge_that_fails_once_is_retried_after_a_failed_verified_write(self):
        self.host.hold()
        real = owed.discharge_start
        calls = []

        def discharge(paths):
            calls.append(1)
            if len(calls) == 1:
                raise OSError('busy')
            return real(paths)
        with mock.patch.object(owed, 'verify_intent', side_effect=OSError('no space left')), \
                mock.patch.object(owed, 'discharge_start', side_effect=discharge):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual((outcome.kind, len(calls)), ('open', 2))
        self.assertIsNone(owed_record(self.paths))
        self.assertIsNone(owed.intent_state(self.paths))

    def test_no_bare_start_follows_a_reopen_that_could_not_discharge_its_owed_start(self):
        self.host.hold()
        with mock.patch.object(owed, 'verify_intent', side_effect=OSError('no space left')), \
                mock.patch.object(owed, 'discharge_start', side_effect=OSError('busy')):
            self.assertEqual(reopen_ingress(self.host, State(self.state.path).data, lambda: False).kind, 'failed')
        self.host.user('systemctl', '--user', 'stop', 'trachuan-caddy.service')
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertTrue(any(args[:1] == ['curl'] and 'https://trachuan.vn/' in args for args, _, _ in self.secret_calls))
        self.assertTrue(self.caddy_open())

    def test_a_reopen_that_can_neither_write_nor_remove_the_record_fails_and_keeps_the_hold(self):
        self.host.hold()
        with mock.patch.object(owed, 'verify_intent', side_effect=OSError('no space left')), \
                mock.patch.object(owed, 'abandon_intent', side_effect=OSError('read-only')):
            outcome = reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(outcome.kind, 'failed')
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(owed.intent_state(self.paths), 'opening')

    def test_a_directory_at_the_record_is_replaced_and_the_reopen_completes(self):
        self.paths.state.joinpath(owed.INTENT).mkdir()
        self.host.hold()
        self.assertEqual(reopen_ingress(self.host, State(self.state.path).data, lambda: False).kind, 'open')
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_symlink_at_the_record_is_replaced_without_following_it(self):
        target = self.paths.state / 'elsewhere'
        target.write_bytes(b'keep\n')
        self.paths.state.joinpath(owed.INTENT).symlink_to(target)
        self.host.hold()
        self.assertEqual(reopen_ingress(self.host, State(self.state.path).data, lambda: False).kind, 'open')
        self.assertEqual(target.read_bytes(), b'keep\n')
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_run_over_a_directory_record_holds_reopens_and_leaves_no_directory(self):
        self.paths.state.joinpath(owed.INTENT).mkdir()
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertIsNone(owed.intent_state(self.paths))
        self.assertTrue(self.caddy_open())

    def test_a_verified_record_is_removed_and_starts_nothing(self):
        self.paths.state.joinpath(owed.INTENT).write_bytes(owed.content(self.paths, 'verified'))
        self.paths.state.joinpath(owed.INTENT).chmod(0o600)
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.caddy_starts(), [])
        self.assertIsNone(owed.intent_state(self.paths))

    def test_the_record_says_how_far_the_reopen_got(self):
        seen = {}
        real_clear, real_probe = self.host.clear_hold, self.host.probe

        def clear():
            seen['clear'] = owed.intent_state(self.paths)
            return real_clear()

        def probe(edge=False):
            real_probe(edge=edge)
            if edge:
                seen['probed'] = owed.intent_state(self.paths)
        self.host.hold()
        with mock.patch.object(self.host, 'clear_hold', side_effect=clear), mock.patch.object(self.host, 'probe', side_effect=probe):
            reopen_ingress(self.host, State(self.state.path).data, lambda: False)
        self.assertEqual(seen, dict(clear='opening', probed='opening'))
        self.assertIsNone(owed.intent_state(self.paths))


if __name__ == '__main__':
    unittest.main()
