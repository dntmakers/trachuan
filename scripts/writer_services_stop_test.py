import os
import signal
import socket
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from writer_services_test_support import HANG_GUARD, SIDES, ServicesCase  # noqa: E402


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

    def test_a_refusal_keeps_its_message_when_a_signal_arrives_during_the_stop(self):
        process = self.proven(modes={"query": "holding"})
        os.kill(self.pids("document")[0], signal.SIGKILL)
        self.until(process, (self.test / "query.term").exists)
        process.send_signal(signal.SIGTERM)
        (self.test / "release").write_text("")
        error = self.ended(process, 1)
        self.assertIn("refused: the document service exited", error)
        self.assertNotIn("stopped by", error)

    def test_the_wait_returns_when_the_group_is_not_found(self):
        process = self.proven(missing=("killpg",), stop=0.2)
        process.send_signal(signal.SIGTERM)
        self.assertEqual(process.wait(HANG_GUARD), 128 + signal.SIGTERM)

    def test_a_failing_or_stalled_ps_still_ends_in_sigkill(self):
        for mode in ("fail", "stall"):
            with self.subTest(mode=mode):
                self.system_tool("ps", "real")
                process = self.proven(modes={"query": "stubborn"}, stop=0.2, tool=60)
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

    def signalled(self, phase, count=1, **options):
        process = self.launch(signal_at=[phase, count], **options)
        self.refused(process, "stopped by SIGTERM", 128 + signal.SIGTERM)
        return self.trace()

    def test_a_signal_during_a_port_probe_starts_nothing(self):
        trace = self.signalled("probe")
        self.assertEqual(trace.count("probe"), 1)
        self.assertEqual(self.leaders(), [])

    def test_a_signal_during_the_last_port_probe_spawns_nothing(self):
        self.assertNotIn("spawn", self.signalled("probe", 2))

    def test_a_signal_wins_over_a_refusal(self):
        with socket.socket() as stale:
            stale.bind(("127.0.0.1", self.ports["document"]))
            stale.listen()
            self.signalled("probe")

    def test_a_signal_during_the_environment_build_stops_it_and_starts_nothing(self):
        process = self.launch(modes={"sync": "hang"})
        self.until(process, lambda: self.pids("sync"))
        process.send_signal(signal.SIGTERM)
        self.refused(process, "stopped by SIGTERM", 128 + signal.SIGTERM)
        self.assertEqual(self.leaders(), [])
        self.assertFalse((self.test / "query.call").exists())

    def test_a_signal_between_the_two_starts_leaves_the_second_unstarted(self):
        trace = self.signalled("start", 1)
        self.assertEqual(len(self.leaders()), 1)
        self.assertNotIn("fetch", trace)

    def test_a_signal_after_both_starts_asks_neither_service(self):
        self.assertNotIn("fetch", self.signalled("start", 2))

    def test_a_signal_during_a_request_asks_nothing_more(self):
        trace = self.signalled("fetch", modes={"document": "hang", "query": "hang"})
        self.assertEqual(trace.count("fetch"), 1)

    def test_a_signal_after_an_answer_runs_no_tool_for_the_proof(self):
        self.system_tool("lsof", "real")
        self.signalled("answered")
        log = self.test / "tools.log"
        self.assertNotIn("lsof", log.read_text() if log.exists() else "")

    def test_a_signal_during_the_last_proof_prints_no_success(self):
        self.signalled("report", 2)


if __name__ == "__main__":
    unittest.main()
