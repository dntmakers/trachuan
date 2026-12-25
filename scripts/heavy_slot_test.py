import os
import shutil
import signal
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent / "heavy-slot.sh"
SHARED_LOCKS = Path(os.environ.get("XDG_CACHE_HOME") or Path.home() / ".cache") / "trachuan"
HANG_GUARD = 20

UNQUEUED_SCRIPT = """#!/usr/bin/env bash
set -uo pipefail
dir=$TRACHUAN_LOCK_DIR
mkdir -p "$dir" 2>/dev/null || true
slots=${HEAVY_SLOTS:-2}
end=$((SECONDS + ${SLOT_WAIT:-5400}))
while :; do
  for ((i = 1; i <= slots; i++)); do
    lock="$dir/heavy$i.lock"
    [ -e "$lock" ] || : >"$lock" 2>/dev/null || true
    TRACHUAN_HEAVY_SLOT=$i flock -n -E 75 "$lock" "$@"
    rc=$?
    [ "$rc" -ne 75 ] && exit "$rc"
  done
  [ "$SECONDS" -lt "$end" ] || exit 75
  sleep 5
done
"""

SLEEP_STUB = """#!/bin/sh
echo $$ >"$TEST_ROOT/polls/$PPID.new" && mv "$TEST_ROOT/polls/$PPID.new" "$TEST_ROOT/polls/$PPID"
exec /bin/sleep "${TEST_POLL:-0.05}"
"""

HOLD = """echo "$1" >>"$TEST_ROOT/log"
while [ ! -e "$TEST_ROOT/release.$1" ] && [ ! -e "$TEST_ROOT/release-all" ]; do /bin/sleep 0.02; done
"""

RECORD = 'echo "$1" >>"$TEST_ROOT/log"'

OVERLAP = """mkdir "$TEST_ROOT/active/$$"
ls "$TEST_ROOT/active" | wc -l >>"$TEST_ROOT/counts"
/bin/sleep 0.1
ls "$TEST_ROOT/active" | wc -l >>"$TEST_ROOT/counts"
rmdir "$TEST_ROOT/active/$$"
"""

CLOSED_STREAMS = ("<&-", ">&-", "2>&-", "<&- >&- 2>&-")

OPEN_FILES = """
import os, stat
for fd in range(3, 256):
    try:
        info = os.fstat(fd)
    except OSError:
        continue
    if stat.S_ISREG(info.st_mode):
        print(info.st_ino)
"""


class HeavySlotTests:
    shell = None

    def setUp(self):
        self.root = Path(tempfile.mkdtemp(prefix="trachuan-heavy-slot-test.")).resolve()
        self.addCleanup(shutil.rmtree, self.root)
        for name in ("bin", "polls", "active", "home"):
            (self.root / name).mkdir()
        self.locks = self.root / "locks"
        stub = self.root / "bin" / "sleep"
        stub.write_text(SLEEP_STUB, encoding="utf-8")
        stub.chmod(0o755)
        self.unqueued = self.root / "unqueued.sh"
        self.unqueued.write_text(UNQUEUED_SCRIPT, encoding="utf-8")
        self.processes = []
        self.addCleanup(self.stop_processes)

    def stop_processes(self):
        (self.root / "release-all").touch()
        for process in self.processes:
            if process.poll() is None:
                process.kill()
            process.communicate()

    def environment(self, **extra):
        env = {
            "HOME": str(self.root / "home"),
            "PATH": f"{self.root / 'bin'}{os.pathsep}{os.environ['PATH']}",
            "TEST_ROOT": str(self.root),
            "TRACHUAN_LOCK_DIR": str(self.locks),
            "HEAVY_SLOTS": "1",
            "SLOT_WAIT": "60",
        }
        env.update(extra)
        locks = Path(env["TRACHUAN_LOCK_DIR"]).resolve()
        self.assertTrue(locks.is_relative_to(self.root), locks)
        self.assertFalse(locks.is_relative_to(SHARED_LOCKS.resolve()), locks)
        return env

    def start(self, *command, script=SCRIPT, redirects="", **extra):
        process = subprocess.Popen(
            [self.shell, "-c", f'exec "$@" {redirects}', "start", self.shell, str(script), *command],
            env=self.environment(**extra),
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            start_new_session=True)
        self.processes.append(process)
        return process

    def run_script(self, *command, stdin=b"", **extra):
        process = self.start(*command, **extra)
        out, err = process.communicate(stdin, timeout=HANG_GUARD)
        return process.returncode, out, err

    def wait_for(self, condition, what):
        deadline = time.monotonic() + HANG_GUARD
        while not condition():
            self.assertLess(time.monotonic(), deadline, what)
            time.sleep(0.01)

    def log(self):
        path = self.root / "log"
        return path.read_text(encoding="utf-8").split() if path.exists() else []

    def hold(self, name, **extra):
        process = self.start("/bin/sh", "-c", HOLD, "hold", name, **extra)
        self.wait_for(lambda: name in self.log(), f"{name} did not start")
        return process

    def release(self, name):
        (self.root / f"release.{name}").touch()

    def queue(self, name, **extra):
        process = self.start("/bin/sh", "-c", RECORD, "record", name, **extra)
        self.wait_until_polling(process)
        return process

    def wait_until_polling(self, process):
        self.wait_for((self.root / "polls" / str(process.pid)).exists,
                      "waiter did not start to wait")

    def finish(self, *processes):
        for process in processes:
            self.assertEqual(process.wait(timeout=HANG_GUARD), 0, process.args)

    def tickets(self):
        return [path.name for path in self.locks.glob("*/*") if path.name.isdigit()]

    def test_waiters_run_in_arrival_order(self):
        holder = self.hold("holder")
        names = [f"w{i}" for i in range(6)]
        waiters = [self.queue(name) for name in names]
        self.release("holder")
        self.finish(holder, *waiters)
        self.assertEqual(self.log(), ["holder", *names])
        self.assertEqual(self.tickets(), [])

    def test_two_slots_run_two_jobs_and_never_three(self):
        first = self.hold("first", HEAVY_SLOTS="2")
        second = self.hold("second", HEAVY_SLOTS="2")
        third = self.queue("third", HEAVY_SLOTS="2")
        self.assertEqual(self.log(), ["first", "second"])
        self.release("second")
        self.finish(second, third)
        self.assertIsNone(first.poll())
        self.release("first")
        self.finish(first)

    def overlap(self, scripts):
        jobs = [self.start("/bin/sh", "-c", OVERLAP, script=script, HEAVY_SLOTS="2")
                for script in scripts]
        self.finish(*jobs)
        counts = [int(line) for line in
                  (self.root / "counts").read_text(encoding="utf-8").split()]
        self.assertEqual(len(counts), 2 * len(jobs))
        self.assertLessEqual(max(counts), 2)

    def test_burst_never_exceeds_the_slots(self):
        self.overlap([SCRIPT] * 10)

    def test_mix_with_unqueued_copies_never_exceeds_the_slots(self):
        self.overlap([SCRIPT, self.unqueued] * 6)

    def test_killed_waiters_do_not_block_the_ones_behind(self):
        holder = self.hold("holder")
        killed_first = self.queue("killed-first", TEST_POLL="30")
        second = self.queue("second")
        killed_middle = self.queue("killed-middle", TEST_POLL="30")
        last = self.queue("last")
        sleepers = [int((self.root / "polls" / str(process.pid)).read_text(encoding="utf-8"))
                    for process in (killed_first, killed_middle)]
        try:
            for process in (killed_first, killed_middle):
                process.send_signal(signal.SIGKILL)
                process.wait(timeout=HANG_GUARD)
            self.release("holder")
            self.finish(holder, second, last)
            for pid in sleepers:
                os.kill(pid, 0)
        finally:
            for pid in sleepers:
                os.kill(pid, signal.SIGKILL)
        self.assertEqual(self.log(), ["holder", "second", "last"])
        self.assertEqual(self.tickets(), [])

    def test_timed_out_waiter_leaves_the_queue(self):
        holder = self.hold("holder")
        impatient = self.queue("impatient", SLOT_WAIT="3")
        patient = self.queue("patient")
        _, err = impatient.communicate(timeout=HANG_GUARD)
        self.assertEqual(impatient.returncode, 75)
        self.assertEqual(err, b"heavy-slot: no free slot after 3s\n")
        self.assertIsNone(patient.poll())
        self.release("holder")
        self.finish(holder, patient)
        self.assertEqual(self.log(), ["holder", "patient"])
        self.assertEqual(self.tickets(), [])

    def test_zero_wait_tries_once(self):
        self.assertEqual(self.run_script("true", SLOT_WAIT="0")[0], 0)
        holder = self.hold("holder")
        self.assertEqual(self.run_script("true", SLOT_WAIT="0")[0], 75)
        self.release("holder")
        self.finish(holder)

    def test_leftover_files_do_not_block(self):
        self.assertEqual(self.run_script("true")[0], 0)
        for queue in [path for path in self.locks.iterdir() if path.is_dir()]:
            for number in ("3", "08", "20"):
                (queue / number).touch()
        self.assertEqual(self.run_script("true", SLOT_WAIT="0")[0], 0)
        self.assertEqual(self.tickets(), [])

    def test_nested_call_uses_the_outer_slot(self):
        code, out, _ = self.run_script(
            self.shell, str(SCRIPT), "/bin/sh", "-c", 'echo "$TRACHUAN_HEAVY_SLOT"')
        self.assertEqual((code, out), (0, b"1\n"))

    def test_exit_codes(self):
        self.assertEqual(self.run_script()[0], 2)
        self.assertEqual(self.run_script("true", PATH=str(self.root / "bin"))[0], 2)
        for want in (0, 1, 42):
            with self.subTest(want=want):
                self.assertEqual(self.run_script("/bin/sh", "-c", f"exit {want}")[0], want)
        code, _, err = self.run_script("/bin/sh", "-c", "kill -TERM $$")
        self.assertEqual((code, err), (143, b""))

    def test_command_that_exits_75_runs_once(self):
        code, _, err = self.run_script(
            "/bin/sh", "-c", RECORD + "; exit 75", "record", "job", SLOT_WAIT="1", HEAVY_SLOTS="2")
        self.assertEqual((code, err), (75, b""))
        self.assertEqual(self.log(), ["job"])

    def test_streams_and_arguments_pass_through(self):
        code, out, err = self.run_script(
            "/bin/sh", "-c", 'cat; printf "<%s>" "$@"; echo problem >&2', "sh", "a b", "", "*",
            stdin=b"in\x00put\n")
        self.assertEqual((code, out, err), (0, b"in\x00put\n<a b><><*>", b"problem\n"))

    def test_command_inherits_only_the_slot_lock(self):
        code, out, err = self.run_script("python3", "-I", "-c", OPEN_FILES)
        self.assertEqual((code, err), (0, b""))
        self.assertEqual([int(line) for line in out.split()],
                         [(self.locks / "heavy1.lock").stat().st_ino])

    def test_closed_streams_with_a_free_slot(self):
        for redirects in CLOSED_STREAMS:
            scripts = (SCRIPT,) if redirects == CLOSED_STREAMS[-1] else (self.unqueued, SCRIPT)
            for script in scripts:
                with self.subTest(redirects=redirects, script=script.name):
                    before = len(self.log())
                    code, _, _ = self.run_script(
                        "/bin/sh", "-c", RECORD + "; exit 42", "record", "job",
                        script=script, redirects=redirects)
                    self.assertEqual((code, self.log()[before:]), (42, ["job"]))

    def test_closed_streams_while_waiting(self):
        holder = self.hold("holder")
        names, waiters = [], []
        for i, redirects in enumerate(CLOSED_STREAMS):
            names += [f"closed{i}", f"open{i}"]
            waiters.append(self.queue(f"closed{i}", redirects=redirects))
            waiters.append(self.queue(f"open{i}"))
        for redirects in CLOSED_STREAMS:
            with self.subTest(redirects=redirects):
                late = self.start("true", redirects=redirects, SLOT_WAIT="0")
                self.assertEqual(late.wait(timeout=HANG_GUARD), 75)
        self.assertEqual(len(self.tickets()), len(waiters))
        self.release("holder")
        self.finish(holder, *waiters)
        self.assertEqual(self.log(), ["holder", *names])

    def test_failing_liveness_check_counts_as_alive(self):
        holder = self.hold("holder")
        first = self.queue("first")
        real = shutil.which("flock")
        broken = self.root / "broken"
        broken.mkdir()
        stub = broken / "flock"
        stub.write_text(f"""#!/bin/sh
case " $* " in *" -s "*) exit 1 ;; esac
exec "{real}" "$@"
""", encoding="utf-8")
        stub.chmod(0o755)
        path = f"{broken}{os.pathsep}{self.environment()['PATH']}"
        first.send_signal(signal.SIGSTOP)
        try:
            self.release("holder")
            self.finish(holder)
            code, _, _ = self.run_script("true", PATH=path, SLOT_WAIT="0")
        finally:
            first.send_signal(signal.SIGCONT)
        self.assertEqual(code, 75)
        self.finish(first)

    def test_open_descriptors_reach_the_command_or_are_refused(self):
        data = self.root / "data"
        data.write_text("payload", encoding="utf-8")
        code, out, _ = self.run_script(
            self.shell, "-c", "cat <&199", redirects=f"199<'{data}'")
        self.assertEqual((code, out), (0, b"payload"))
        for number in range(200, 204):
            with self.subTest(number=number):
                code, out, err = self.run_script(
                    "echo", "ran", redirects=f"{number}<'{data}'")
                self.assertEqual((code, out), (2, b""))
                self.assertEqual(
                    err, f"heavy-slot: file descriptor {number} is in use; close it first\n".encode())

    def test_group_signal_reaches_the_command(self):
        command = 'trap "echo term >>\\"$TEST_ROOT/log\\"; exit 0" TERM\n' + HOLD
        process = self.start("/bin/sh", "-c", command, "hold", "job")
        self.wait_for(lambda: "job" in self.log(), "job did not start")
        os.killpg(process.pid, signal.SIGTERM)
        self.wait_for(lambda: "term" in self.log(), "signal did not reach the command")

    def test_command_keeps_the_slot_when_the_wrapper_dies(self):
        wrapper = self.hold("job")
        wrapper.kill()
        wrapper.wait(timeout=HANG_GUARD)
        waiter = self.queue("waiter")
        self.assertEqual(self.log(), ["job"])
        self.release("job")
        self.finish(waiter)
        self.assertEqual(self.log(), ["job", "waiter"])

    def test_read_only_lock_folder_still_works(self):
        self.locks.mkdir()
        (self.locks / "heavy1.lock").touch()
        self.locks.chmod(0o500)
        self.addCleanup(self.locks.chmod, 0o700)
        code, out, err = self.run_script("echo", "ran")
        self.assertEqual((code, out, err), (0, b"ran\n", b""))


class PathBashTests(HeavySlotTests, unittest.TestCase):
    shell = shutil.which("bash")


@unittest.skipIf(os.path.realpath("/bin/bash") == os.path.realpath(PathBashTests.shell),
                 "/bin/bash is the bash on PATH")
class SystemBashTests(HeavySlotTests, unittest.TestCase):
    shell = "/bin/bash"


if __name__ == "__main__":
    unittest.main()
