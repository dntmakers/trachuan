"""Restore default logging and remove every proof log after diagnostics."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

HOST = Path(__file__).resolve().parent
SNIPPET = "runtime/trachuan-caddy-proof/client-address-check.caddy"


class LogLifecycleTest(unittest.TestCase):
    def run_case(self, work, action, fail_restart=False, active=3, fail_stop=False, failing_restarts=None,
                 fail_install=False, stuck_snippet=False):
        work = Path(work)
        (work / "runtime").mkdir(exist_ok=True, mode=0o700)
        binary_dir = work / "bin"
        binary_dir.mkdir(exist_ok=True)
        if stuck_snippet:
            (work / SNIPPET).mkdir(parents=True)
            (work / SNIPPET / "pinned").write_text("")
        if fail_install:
            (binary_dir / "install").write_text('''#!/usr/bin/env python3
import os, sys
if not os.path.isdir(sys.argv[-1]):
    with open(sys.argv[-1], 'w') as partial:
        partial.write('log client_')
sys.exit(1)
''')
        (binary_dir / "systemctl").write_text('''#!/usr/bin/env python3
import os, sys
with open(os.environ['SYSTEMCTL_CALLS'], 'a') as calls:
    calls.write(' '.join(sys.argv[1:]) + '\\n')
if 'is-active' in sys.argv: sys.exit(int(os.environ['IS_ACTIVE']))
if 'stop' in sys.argv: sys.exit(int(os.environ['FAIL_STOP']))
with open(os.environ['SYSTEMCTL_CALLS']) as calls:
    restarts = sum(line.split()[1:2] == ['restart'] for line in calls)
sys.exit(1 if 'restart' in sys.argv and restarts <= int(os.environ['FAIL_RESTARTS']) else 0)
''')
        (binary_dir / "podman").write_text('''#!/usr/bin/env python3
import subprocess, sys
if sys.argv[1] != 'unshare': sys.exit(90)
sys.exit(subprocess.run(sys.argv[2:]).returncode)
''')
        for binary in binary_dir.iterdir():
            binary.chmod(0o755)
        script = work / "client-address-log.sh"
        if (HOST / script.name).exists():
            shutil.copyfile(HOST / script.name, script)
        snippet = HOST / "client-address-check.caddy"
        (work / snippet.name).write_text(snippet.read_text() if snippet.exists() else "log client_address_check\n")
        env = dict(os.environ, PATH=str(binary_dir) + os.pathsep + os.environ["PATH"],
                   XDG_RUNTIME_DIR=str(work / "runtime"),
                   FAIL_RESTARTS=str(failing_restarts if failing_restarts is not None else 99 * int(fail_restart)),
                   SYSTEMCTL_CALLS=str(work / "systemctl-calls"), IS_ACTIVE=str(active), FAIL_STOP=str(int(fail_stop)))
        return subprocess.run(["bash", str(script), action], env=env, text=True, capture_output=True)

    def test_failed_restart_stops_caddy_only_while_it_may_still_log(self):
        restart, check, stop = ("--user restart trachuan-caddy.service", "--user is-active --quiet trachuan-caddy.service",
                                "--user stop trachuan-caddy.service")
        stopped = ("client-address-log: caddy restart failed; caddy stopped so client addresses are not logged; "
                   "no hold or reopen record was written; start it as trachuan with "
                   "systemctl --user start trachuan-caddy.service; if it stays inactive, a hold or the ingress election "
                   "keeps it closed and their owner reopens it")
        left = "client-address-log: caddy restart failed; caddy left to its unit"
        failed = "client-address-log: caddy restart failed; caddy may still log client addresses: stopping it failed"
        cases = [
            ("disable", 0, False, [restart, check, stop], stopped),
            ("disable", 3, False, [restart, check], left),
            ("disable", 1, False, [restart, check, stop], stopped),
            ("disable", 4, False, [restart, check, stop], stopped),
            ("disable", 0, True, [restart, check, stop], failed),
            ("enable", 0, False, [restart, restart, check, stop], stopped),
            ("enable", 3, False, [restart, restart, check], left),
        ]
        for action, active, fail_stop, expected, message in cases:
            with self.subTest(action=action, active=active, fail_stop=fail_stop), \
                    tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
                result = self.run_case(work, action, fail_restart=True, active=active, fail_stop=fail_stop)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertFalse((Path(work) / "runtime/trachuan-caddy-proof/client-address-check.caddy").exists())
                self.assertEqual((Path(work) / "systemctl-calls").read_text().splitlines(), expected)
                self.assertEqual(result.stderr.splitlines(), [message])

    def test_enable_restart_failure_with_a_working_disable_says_logging_is_off(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
            result = self.run_case(work, "enable", active=0, failing_restarts=1)
            self.assertEqual(result.returncode, 1, result.stderr)
            self.assertFalse((Path(work) / "runtime/trachuan-caddy-proof/client-address-check.caddy").exists())
            self.assertEqual((Path(work) / "systemctl-calls").read_text().splitlines(),
                             ["--user restart trachuan-caddy.service"] * 2)
            self.assertEqual(result.stderr.splitlines(),
                             ["client-address-log: caddy restart failed; proof logging disabled again"])

    def test_an_unremovable_snippet_stops_caddy_without_a_restart(self):
        stop = "--user stop trachuan-caddy.service"
        stopped = ("client-address-log: proof snippet not removed; caddy stopped so client addresses are not logged; "
                   "no hold or reopen record was written; remove {} as trachuan, then run disable again")
        failed = "client-address-log: proof snippet not removed; caddy may still log client addresses: stopping it failed"
        cases = [
            ("disable", {}, False, [stop], stopped),
            ("disable", {}, True, [stop], failed),
            ("enable", dict(failing_restarts=1), False, ["--user restart trachuan-caddy.service", stop], stopped),
        ]
        for action, options, fail_stop, expected, message in cases:
            with self.subTest(action=action, fail_stop=fail_stop), \
                    tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
                logs = Path(work) / "runtime/trachuan-caddy-proof-logs"
                logs.mkdir(parents=True)
                (logs / "client-address-check.json").write_text("fixture\n")
                result = self.run_case(work, action, active=0, fail_stop=fail_stop, stuck_snippet=True, **options)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertEqual((Path(work) / "systemctl-calls").read_text().splitlines(), expected)
                self.assertEqual(result.stderr.splitlines()[-1], message.format(Path(work) / SNIPPET))
                self.assertEqual(list(logs.iterdir()), [])

    def test_a_failed_install_removes_the_partial_snippet_and_leaves_caddy_alone(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
            result = self.run_case(work, "enable", active=0, fail_install=True)
            self.assertEqual(result.returncode, 1, result.stderr)
            self.assertFalse((Path(work) / SNIPPET).exists())
            self.assertFalse((Path(work) / "systemctl-calls").exists())
            self.assertEqual(result.stderr.splitlines(), ["client-address-log: proof snippet not installed; caddy unchanged"])

    def test_a_failed_install_with_an_unremovable_snippet_stops_caddy(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
            result = self.run_case(work, "enable", active=0, fail_install=True, stuck_snippet=True)
            self.assertEqual(result.returncode, 1, result.stderr)
            self.assertEqual((Path(work) / "systemctl-calls").read_text().splitlines(), ["--user stop trachuan-caddy.service"])
            self.assertTrue(result.stderr.splitlines()[-1].startswith(
                "client-address-log: proof snippet not removed; caddy stopped so client addresses are not logged"))

    def test_a_failed_directory_creation_changes_nothing(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
            (Path(work) / "runtime").mkdir(mode=0o700)
            (Path(work) / "runtime/trachuan-caddy-proof").write_text("")
            for action in ["prepare", "enable"]:
                with self.subTest(action=action):
                    result = self.run_case(work, action, active=0)
                    self.assertEqual(result.returncode, 1, result.stderr)
                    self.assertFalse((Path(work) / "systemctl-calls").exists())

    def test_prepare_never_calls_systemctl(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
            result = self.run_case(work, "prepare", fail_restart=True, active=0, fail_stop=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertFalse((Path(work) / "systemctl-calls").exists())

    def test_logging_requires_explicit_enable_then_disable(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
            proof = Path(work) / "runtime/trachuan-caddy-proof/client-address-check.caddy"
            self.assertEqual(self.run_case(work, "prepare").returncode, 0)
            self.assertFalse(proof.exists())
            self.assertEqual(self.run_case(work, "enable").returncode, 0)
            self.assertTrue(proof.exists())
            self.assertEqual(self.run_case(work, "disable").returncode, 0)
            self.assertFalse(proof.exists())

    def test_cleanup_removes_active_rotated_and_compressed_logs_even_after_restart_failure(self):
        for failure in [False, True]:
            with self.subTest(restart_failure=failure), tempfile.TemporaryDirectory(prefix="trachuan-log-test-") as work:
                root = Path(work) / "runtime"
                proof = root / "trachuan-caddy-proof/client-address-check.caddy"
                proof.parent.mkdir(parents=True)
                proof.write_text("log client_address_check\n")
                logs = root / "trachuan-caddy-proof-logs"
                logs.mkdir()
                for name in ["client-address-check.json", "client-address-check-old.json",
                             "client-address-check-old.json.gz", "client-address-check-old.json.zst", "unrelated"]:
                    (logs / name).write_text("fixture\n")
                result = self.run_case(work, "disable", fail_restart=failure)
                self.assertEqual(result.returncode == 0, not failure, result.stderr)
                self.assertFalse(proof.exists())
                self.assertEqual([p.name for p in logs.iterdir()], ["unrelated"])


@unittest.skipUnless(shutil.which("caddy"), "native Caddy is unavailable")
class ProofSnippetTest(unittest.TestCase):
    def test_explicit_snippet_enables_only_the_bounded_proof_log(self):
        with tempfile.TemporaryDirectory(prefix="trachuan-caddy-proof-test-") as work:
            work = Path(work)
            proof = work / "proof"
            proof.mkdir()
            shutil.copyfile(HOST / "client-address-check.caddy", proof / "client-address-check.caddy")
            config_file = work / "Caddyfile"
            config_file.write_text((HOST / "Caddyfile").read_text().replace("/etc/caddy/proof/*.caddy", str(proof / "*.caddy")))
            config = json.loads(subprocess.check_output([
                "caddy", "adapt", "--config", str(config_file), "--adapter", "caddyfile",
            ], text=True))
            log = config["logging"]["logs"]["client_address_check"]
            self.assertEqual(log["writer"]["filename"], "/var/log/caddy-proof/client-address-check.json")
            self.assertEqual(log["writer"]["roll_size_mb"], 1)
            self.assertEqual(log["encoder"]["fields"]["request>headers"]["filter"], "delete")
            self.assertEqual(log["encoder"]["fields"]["request>uri"]["filter"], "delete")


if __name__ == "__main__":
    unittest.main()
