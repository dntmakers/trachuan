import os
from types import SimpleNamespace
import unittest
from unittest import mock

from updater import deploy_ingress_hold_command as command
from updater import deploy_ingress_holds as holds_module
from updater import deploy_ingress_owed as owed
from updater.activation_test import Crash
from updater.deploy_ingress_files import Unreadable
from updater.ingress_owed_test import owed_record
from updater.reopen_report_test import ReportFixture


class ClearCrashTest(ReportFixture, unittest.TestCase):
    def clear(self):
        ctx = SimpleNamespace(root=self.paths.root, owner=self.paths.trusted_owner, group=self.paths.trusted_group,
                              environ={}, runner=self.host.runner)
        root_fd = os.open(self.paths.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            return command.clear_command(ctx, root_fd, 'deploy')
        finally:
            os.close(root_fd)

    def marker(self):
        path = self.paths.holds_state / 'holds' / 'deploy-hold'
        return path.read_bytes() if path.exists() else None

    def failing_remove(self, call):
        real, seen = holds_module.remove, []

        def remove(directory, name):
            seen.append(name)
            if len(seen) == call:
                raise Crash()
            return real(directory, name)
        return mock.patch.object(holds_module, 'remove', side_effect=remove)

    def test_every_failure_inside_the_clear_leaves_a_hold_the_next_run_reopens(self):
        cases = (('after release', lambda: mock.patch.object(holds_module.Holds, 'clear', side_effect=Crash()), b'held\n', True),
                 ('validation', lambda: mock.patch.object(holds_module.Holds, '_canonical',
                                                          side_effect=Unreadable('io', 'hold unreadable')),
                  b'held\n', True),
                 ('after clearing', lambda: self.failing_remove(1), b'clearing\n', True),
                 ('after canonical', lambda: self.failing_remove(2), b'clearing\n', False))
        for label, patch, marker, canonical in cases:
            with self.subTest(label):
                self.setUp()
                self.host.hold()
                owed.intend(self.paths)
                owed.owe_start(self.paths)
                try:
                    with patch():
                        self.clear()
                except Crash:
                    pass
                self.assertEqual((self.marker(), self.paths.hold.exists()), (marker, canonical))
                self.assertIsNone(owed.intent_state(self.paths))
                self.assertIsNone(owed_record(self.paths))
                self.secret_calls.clear()
                self.app.phases = ('images',)
                self.assertEqual(self.app.run(), 0)
                self.assertEqual(self.result()['status'], 'current')
                self.assertTrue(self.caddy_open())
                self.assertFalse(self.paths.hold.exists())
                self.assertIsNone(self.marker())


    def test_an_unsafe_holds_directory_keeps_the_hold_and_the_next_run_fails_visibly_until_it_is_fixed(self):
        self.host.hold()
        owed.intend(self.paths)
        markers = self.paths.holds_state / 'holds'
        markers.chmod(0o775)
        self.assertEqual(self.clear(), 1)
        self.assertTrue(self.paths.hold.exists())
        self.secret_calls.clear()
        self.app.phases = ('images',)
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'failed')
        self.assertFalse(self.caddy_open())
        markers.chmod(0o755)
        self.secret_calls.clear()
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.result()['status'], 'current')
        self.assertTrue(self.caddy_open())

if __name__ == '__main__':
    unittest.main()
