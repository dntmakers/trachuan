import os
import signal
import unittest

from writer_services_test_support import HANG_GUARD, SIDES, ServicesCase


class Stopping(ServicesCase):
    def test_each_service_leads_its_own_process_group(self):
        process = self.launch(modes={"document": "hang", "query": "hang"})
        self.until(process, lambda: self.pids("document") and self.pids("query"))
        for side in SIDES:
            leader, child = self.pids(side)
            self.assertEqual(os.getpgid(leader), leader, side)
            self.assertEqual(os.getpgid(child), leader, side)

    def test_stopping_asks_with_sigterm_first_and_leaves_no_build_directory(self):
        for number in (signal.SIGTERM, signal.SIGINT):
            with self.subTest(number=number):
                for side in SIDES:
                    (self.test / (side + ".term")).unlink(missing_ok=True)
                process = self.proven()
                self.assertEqual(len(os.listdir(self.test / "tmp")), 1)
                process.send_signal(number)
                self.ended(process, 128 + number)
                for side in SIDES:
                    self.assertTrue((self.test / (side + ".term")).exists(), side)

    def test_the_refusal_is_printed_after_both_services_stopped(self):
        process = self.proven(modes={"query": "stubborn"}, stop=0.5)
        os.kill(self.pids("document")[0], signal.SIGKILL)
        self.assertIn("refused: the document service exited", self.line(process, process.stderr))
        self.stopped()

    def test_the_wait_returns_when_the_group_is_not_found(self):
        process = self.proven(missing=("killpg",), stop=0.2)
        process.send_signal(signal.SIGTERM)
        self.assertEqual(process.wait(HANG_GUARD), 128 + signal.SIGTERM)

    def test_a_failing_or_stalled_ps_still_ends_in_sigkill(self):
        for mode in ("fail", "stall"):
            with self.subTest(mode=mode):
                self.system_tool("ps", "real")
                process = self.proven(modes={"query": "stubborn"}, stop=0.2, tool=0.3)
                self.system_tool("ps", mode)
                process.send_signal(signal.SIGTERM)
                self.ended(process, 128 + signal.SIGTERM)

    def test_interrupt_and_hangup_stop_both(self):
        for number in (signal.SIGINT, signal.SIGHUP, signal.SIGQUIT):
            with self.subTest(number=number):
                process = self.proven()
                process.send_signal(number)
                self.ended(process, 128 + number)

    def test_signal_before_ready_stops_both(self):
        process = self.launch(modes={"document": "hang", "query": "hang"})
        self.until(process, lambda: self.pids("document") and self.pids("query"))
        process.send_signal(signal.SIGTERM)
        self.refused(process, "stopped by SIGTERM", 128 + signal.SIGTERM)

    def test_a_child_that_ignores_sigterm_is_killed(self):
        process = self.proven(modes={"query": "stubborn"}, stop=0.2)
        process.send_signal(signal.SIGTERM)
        self.ended(process, 128 + signal.SIGTERM)

    def test_a_service_that_dies_after_success_stops_the_other_and_its_own_child(self):
        for side in SIDES:
            with self.subTest(side=side):
                process = self.proven()
                os.kill(self.pids(side)[0], signal.SIGKILL)
                self.assertIn("%s service exited" % side, self.ended(process, 1))

    def test_a_leftover_child_is_stopped(self):
        self.refused(self.launch(modes={"document": "leftover"}), "document service")


if __name__ == "__main__":
    unittest.main()
