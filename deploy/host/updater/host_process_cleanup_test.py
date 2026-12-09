import errno
import os
import select
import signal
import subprocess
import sys
import unittest
from unittest import mock

from updater import deploy_io as io


class ProcessCleanupTest(unittest.TestCase):
    @unittest.skipUnless(sys.platform == 'darwin', 'Darwin zombie process group semantics')
    def test_exited_leader_with_no_group_is_reaped_after_permission_error(self):
        process = subprocess.Popen([sys.executable, '-c', 'pass'], start_new_session=True)
        try:
            os.waitid(os.P_PID, process.pid, os.WEXITED | os.WNOWAIT)
            io.terminate(process)
            self.assertEqual(process.returncode, 0)
        finally:
            if process.returncode is None:
                process.wait()

    @unittest.skipUnless(sys.platform == 'darwin', 'Darwin zombie process group semantics')
    def test_output_limit_is_preserved_when_exited_process_is_reaped(self):
        original = io.bounded_output
        processes = []
        def observed(process, *args, **kwargs):
            processes.append(process)
            try:
                return original(process, *args, **kwargs)
            except io.CommandError:
                os.waitid(os.P_PID, process.pid, os.WEXITED | os.WNOWAIT)
                raise
        with mock.patch.object(io, 'bounded_output', side_effect=observed):
            with self.assertRaisesRegex(io.CommandError, 'output exceeds byte limit'):
                io.command([sys.executable, '-c', 'print("x" * 1000)'], stdout_limit=10)
        self.assertEqual(processes[0].returncode, 0)

    def test_exited_leader_with_live_descendant_terminates_group(self):
        descendant = ('import os,signal; signal.signal(signal.SIGTERM, signal.SIG_IGN); '
                      'print(os.getpid(), flush=True); signal.pause()')
        leader = ('import subprocess,sys; '
                  'subprocess.Popen([sys.executable,"-c",sys.argv[1]])')
        process = subprocess.Popen([sys.executable, '-c', leader, descendant], start_new_session=True,
                                   stdout=subprocess.PIPE)
        child_pid = int(process.stdout.readline())
        try:
            os.waitid(os.P_PID, process.pid, os.WEXITED | os.WNOWAIT)
            io.terminate(process)
            self.assertIsNotNone(process.returncode)
            self.assertTrue(select.select([process.stdout], [], [], 2)[0])
            self.assertEqual(process.stdout.read(), b'')
        finally:
            if not select.select([process.stdout], [], [], 0)[0]:
                try:
                    os.kill(child_pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
            if process.returncode is None:
                process.wait()
            process.stdout.close()

    def test_permission_error_for_live_leader_is_cleanup_failure(self):
        process = mock.Mock(pid=123, returncode=None)
        with mock.patch.object(sys, 'platform', 'darwin'), \
                mock.patch.object(io.os, 'killpg', side_effect=PermissionError(errno.EPERM, 'denied')), \
                mock.patch.object(io.os, 'waitid', return_value=None):
            with self.assertRaisesRegex(io.CommandError, 'process group cleanup'):
                io.terminate(process)
            process.wait.assert_not_called()

    def test_sigkill_permission_error_with_remaining_group_is_cleanup_failure(self):
        process = mock.Mock(pid=123, returncode=None)
        with mock.patch.object(sys, 'platform', 'darwin'), \
                mock.patch.object(io.os, 'killpg', side_effect=[None, PermissionError(errno.EPERM, 'denied'), None]), \
                mock.patch.object(io.os, 'waitid', return_value=object()):
            with self.assertRaisesRegex(io.CommandError, 'process group cleanup'):
                io.terminate(process)
            process.wait.assert_called_once()

    def test_permission_error_with_remaining_group_is_cleanup_failure(self):
        process = mock.Mock(pid=123, returncode=None)
        with mock.patch.object(sys, 'platform', 'darwin'), \
                mock.patch.object(io.os, 'killpg', side_effect=[PermissionError(errno.EPERM, 'denied'), None]), \
                mock.patch.object(io.os, 'waitid', return_value=object()):
            with self.assertRaisesRegex(io.CommandError, 'process group cleanup'):
                io.terminate(process)
            process.wait.assert_called_once()
