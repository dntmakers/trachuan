import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import textwrap
import unittest
import urllib.request
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent
REPO = SCRIPTS.parent
sys.path.append(str(SCRIPTS))
sys.path.append(str(REPO / "deploy" / "github"))

import writer_services  # noqa: E402
from embedding_registry import checkout_registry  # noqa: E402

HANG_GUARD = 20
RECIPES = "internal/embedding/recipes"
SIDES = ("document", "query")
MAC = ("Darwin", "arm64")
OPEN = urllib.request.build_opener(urllib.request.ProxyHandler({})).open

HARNESS = """
import json, pathlib, sys
sys.path.insert(0, sys.argv[1])
import writer_services as script
settings = json.loads(sys.argv[2])
script.ROOT = pathlib.Path(settings["root"])
script.PORTS = settings["ports"]
script.READY_SECONDS = settings["ready"]
script.STOP_SECONDS = settings["stop"]
script.host = lambda: tuple(settings["host"])
sys.exit(script.main(sys.argv[3:]))
"""

FAKE_TOOL = """
import json, os, signal, subprocess, sys
from pathlib import Path

test = Path(os.environ["FAKE_DIR"])
name = Path(sys.argv[0]).name
side = "document" if name == "uv" else "query"
flag = "--port" if side == "document" else "--listen"
port = sys.argv[sys.argv.index(flag) + 1].rsplit(":", 1)[-1]
keys = ("UV_PROJECT_ENVIRONMENT", "GOTOOLCHAIN", "CGO_LDFLAGS")
record = {"argv": sys.argv[1:], "cwd": os.getcwd(), "env": {k: os.environ.get(k) for k in keys}}
(test / (side + ".call")).write_text(json.dumps(record))
mode = json.loads((test / "modes.json").read_text()).get(side, "serve")
if mode == "exit":
    sys.exit(3)
child = subprocess.Popen([sys.executable, str(test / "server.py"), side, port, mode])
(test / (side + ".pids")).write_text(json.dumps([os.getpid(), child.pid]))
if mode == "leftover":
    sys.exit(0)
sys.exit(child.wait())
"""

FAKE_SERVER = """
import signal, sys, time
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

test = Path(__file__).parent
side, port, mode = sys.argv[1], int(sys.argv[2]), sys.argv[3]
if mode == "stubborn":
    signal.signal(signal.SIGTERM, signal.SIG_IGN)
if mode in ("hang", "leftover"):
    while True:
        time.sleep(60)


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(503 if mode == "unready" else 200)
        self.end_headers()
        self.wfile.write((test / (side + ".report")).read_bytes())

    def log_message(self, *arguments):
        pass


HTTPServer(("127.0.0.1", port), Handler).serve_forever()
"""


def free_port():
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        return probe.getsockname()[1]


def envelope(report):
    fields = report._asdict()
    return {"protocol_version": 1, "recipe_hash": writer_services.recipe_hash(fields), "recipe": fields}


def running(pid):
    state = subprocess.run(["ps", "-o", "stat=", "-p", str(pid)], capture_output=True, text=True).stdout
    return bool(state.strip()) and not state.strip().startswith("Z")


class Changes(unittest.TestCase):
    def setUp(self):
        self.writer = checkout_registry(REPO).writer

    def check(self, side, body):
        return writer_services.difference(json.dumps(body).encode(), getattr(self.writer, side))

    def test_the_writer_report_is_accepted(self):
        for side in SIDES:
            self.assertIsNone(self.check(side, envelope(getattr(self.writer, side))))

    def test_every_report_field_changed_alone_is_refused(self):
        for side in SIDES:
            report = getattr(self.writer, side)
            for field, value in report._asdict().items():
                changed = not value if isinstance(value, bool) else value + 1 if isinstance(value, int) else value + "0"
                with self.subTest(side=side, field=field):
                    body = envelope(report._replace(**{field: changed}))
                    self.assertEqual(self.check(side, body), "differs from the writer pair in " + field)

    def test_the_hash_is_recomputed(self):
        for side in SIDES:
            body = envelope(getattr(self.writer, side))
            body["recipe_hash"] = "0" * 64
            self.assertEqual(self.check(side, body), "has a recipe_hash that its report does not produce")

    def test_the_envelope_and_report_shape_are_closed(self):
        report = self.writer.query
        good = envelope(report)
        missing = {name: value for name, value in good["recipe"].items() if name != "token_cap"}
        shapes = [[], {**good, "extra": 1}, {**good, "protocol_version": 2}, {**good, "protocol_version": True}]
        for recipe in ({**good["recipe"], "extra": 1}, missing, {**good["recipe"], "dimensions": "1024"}, None):
            shapes.append({**good, "recipe": recipe})
        for body in shapes:
            with self.subTest(body=body):
                self.assertEqual(writer_services.difference(json.dumps(body).encode(), report),
                                 "is not a recipe report")
        field = '"protocol_version": 1'
        duplicate = json.dumps(good).replace(field, field + ", " + field).encode()
        oversized = json.dumps(good).encode() + b" " * writer_services.BODY_LIMIT
        for raw in (duplicate, b"not json", oversized):
            self.assertEqual(writer_services.difference(raw, report), "is not a recipe report")


class Services(unittest.TestCase):
    def setUp(self):
        self.test = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.test, ignore_errors=True)
        self.root = self.test / "checkout"
        shutil.copytree(REPO / RECIPES, self.root / RECIPES)
        (self.root / "apps/docembed").mkdir(parents=True)
        (self.test / "bin").mkdir()
        for name in ("uv", "go"):
            tool = self.test / "bin" / name
            tool.write_text("#!%s\n%s" % (sys.executable, textwrap.dedent(FAKE_TOOL)))
            tool.chmod(0o755)
        (self.test / "server.py").write_text(FAKE_SERVER)
        self.python = self.test / "python"
        self.python.write_text("")
        self.python.chmod(0o755)
        self.ports = {side: free_port() for side in SIDES}
        self.writer = checkout_registry(self.root).writer
        for side in SIDES:
            self.report(side, envelope(getattr(self.writer, side)))
        self.processes = []
        self.addCleanup(self.reap)

    def reap(self):
        for process in self.processes:
            if process.poll() is None:
                process.send_signal(signal.SIGTERM)
                try:
                    process.wait(HANG_GUARD)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
            for stream in (process.stdout, process.stderr):
                if stream:
                    stream.close()
        for side in SIDES:
            for pid in self.pids(side):
                if running(pid):
                    os.kill(pid, signal.SIGKILL)

    def report(self, side, body):
        (self.test / (side + ".report")).write_text(json.dumps(body))

    def pids(self, side):
        try:
            return json.loads((self.test / (side + ".pids")).read_text())
        except (OSError, ValueError):
            return []

    def call(self, side):
        return json.loads((self.test / (side + ".call")).read_text())

    def launch(self, modes=None, python=None, ready=HANG_GUARD, stop=HANG_GUARD, host=MAC, extra=(), path=None):
        (self.test / "modes.json").write_text(json.dumps(modes or {}))
        settings = {"root": str(self.root), "ports": self.ports, "ready": ready, "stop": stop, "host": host}
        environment = {**os.environ, "HOME": str(self.test), "FAKE_DIR": str(self.test),
                       "PATH": path or "%s%s%s" % (self.test / "bin", os.pathsep, os.environ["PATH"]),
                       "SECRET_VALUE": "not-for-output", "PYTHONDONTWRITEBYTECODE": "1"}
        environment.pop("GOTOOLCHAIN", None)
        environment.pop("CGO_LDFLAGS", None)
        arguments = ["--python", str(self.python) if python is None else python, "--model-dir", "models/bundle"]
        process = subprocess.Popen(
            [sys.executable, "-c", HARNESS, str(SCRIPTS), json.dumps(settings), *arguments, *extra],
            cwd=self.test, env=environment, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.processes.append(process)
        return process

    def proven(self, **options):
        process = self.launch(**options)
        line = process.stdout.readline()
        if "proven" not in line:
            self.fail("not proven: %r %r" % (line, process.communicate(timeout=HANG_GUARD)[1]))
        return process

    def refused(self, process, message, status=1):
        out, error = process.communicate(timeout=HANG_GUARD)
        self.assertEqual(process.returncode, status, error)
        self.assertIn(message, error)
        self.assertNotIn("proven", out)
        self.assertNotIn("not-for-output", out + error)
        self.stopped()

    def stopped(self):
        for side in SIDES:
            for pid in self.pids(side):
                self.assertFalse(running(pid), "%s process %d survived" % (side, pid))

    def ended(self, process, status):
        _, error = process.communicate(timeout=HANG_GUARD)
        self.assertEqual(process.returncode, status, error)
        self.stopped()
        return error

    def never_started(self):
        for side in SIDES:
            self.assertFalse((self.test / (side + ".call")).exists())

    def bystander(self):
        process = subprocess.Popen(["sleep", "60"], start_new_session=True)
        self.addCleanup(process.wait)
        self.addCleanup(process.kill)
        return process

    def test_success_uses_the_writer_runtimes_and_keeps_running_until_stopped(self):
        bystander = self.bystander()
        process = self.proven()
        for side in SIDES:
            self.assertEqual(os.getpgid(self.pids(side)[1]), self.pids(side)[0])
        document, query = self.call("document"), self.call("query")
        model = str(self.test / "models/bundle")
        self.assertEqual(document["argv"], [
            "run", "--no-python-downloads", "--python", str(self.python), "--frozen", "--group", "document",
            "python", "-m", "trachuan_docembed", "--model-dir", model, "--port", str(self.ports["document"])])
        self.assertEqual(document["cwd"], str(self.root / "apps/docembed"))
        environment = Path(document["env"]["UV_PROJECT_ENVIRONMENT"])
        self.assertEqual(environment.name, "python-3.14.10")
        self.assertTrue(environment.is_relative_to(self.test / ".local/share/trachuan/docembed"))
        self.assertIsNone(document["env"]["GOTOOLCHAIN"])
        native = self.root / "work/native/darwin-arm64"
        self.assertEqual(query["argv"], [
            "run", "-tags", "ort", "./apps/queryembed/cmd/queryembed", "--model-dir", model,
            "--ort-lib", str(native / "libonnxruntime.dylib"), "--listen", "127.0.0.1:%d" % self.ports["query"]])
        self.assertEqual(query["cwd"], str(self.root))
        self.assertEqual(query["env"]["GOTOOLCHAIN"], "go1.27.3")
        self.assertEqual(query["env"]["CGO_LDFLAGS"], "-L%s" % native)
        for side in SIDES:
            with OPEN("http://127.0.0.1:%d/v1/recipe" % self.ports[side]) as response:
                self.assertEqual(response.status, 200)
        self.assertIsNone(process.poll())
        process.send_signal(signal.SIGTERM)
        self.ended(process, 128 + signal.SIGTERM)
        self.assertIsNone(bystander.poll())

    def test_the_versions_follow_the_writer_pair_of_the_checkout(self):
        registry = self.root / RECIPES / "compatibility.json"
        document = json.loads(registry.read_text())
        document["writer_pair"] = "python-3-14-11_go-1-27-5"
        registry.write_text(json.dumps(document))
        writer = checkout_registry(self.root).writer
        for side in SIDES:
            self.report(side, envelope(getattr(writer, side)))
        self.proven()
        self.assertEqual(Path(self.call("document")["env"]["UV_PROJECT_ENVIRONMENT"]).name, "python-3.14.11")
        self.assertEqual(self.call("query")["env"]["GOTOOLCHAIN"], "go1.27.5")

    def test_each_checkout_has_its_own_environment(self):
        first = writer_services.environment_directory(Path("/one"), "3.14.10")
        self.assertNotEqual(first, writer_services.environment_directory(Path("/two"), "3.14.10"))
        self.assertNotIn(".venv", first.parts)

    def test_interrupt_and_hangup_stop_both(self):
        for number in (signal.SIGINT, signal.SIGHUP):
            with self.subTest(number=number):
                process = self.proven()
                process.send_signal(number)
                self.ended(process, 128 + number)

    def test_signal_before_ready_stops_both(self):
        process = self.launch(modes={"document": "hang", "query": "hang"})
        while not (self.pids("document") and self.pids("query")):
            self.assertIsNone(process.poll())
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

    def test_wrong_report_from_either_service(self):
        for side in SIDES:
            with self.subTest(side=side):
                report = getattr(self.writer, side)
                self.report(side, envelope(report._replace(language=report.language + "9")))
                self.refused(self.launch(), "%s service differs from the writer pair in language" % side)
                self.report(side, envelope(report))

    def test_a_service_that_dies_during_startup_is_named_with_its_version(self):
        for side, other, version in (("document", "query", "python 3.14.10"), ("query", "document", "go 1.27.3")):
            with self.subTest(side=side):
                process = self.launch(modes={side: "exit", other: "hang"})
                self.refused(process, "%s service exited (%s" % (side, version))

    def test_a_leftover_child_is_stopped(self):
        self.refused(self.launch(modes={"document": "leftover"}), "document service")

    def test_a_service_that_never_becomes_ready(self):
        for mode in ("hang", "unready"):
            with self.subTest(mode=mode):
                self.refused(self.launch(modes={"query": mode}, ready=0.6), "query service was not ready")

    def test_the_interpreter_path(self):
        plain = self.test / "plain"
        plain.write_text("")
        (self.test / "directory").mkdir()
        for value in ("", "python", "./python", str(self.test / "absent"), str(plain), str(self.test / "directory")):
            with self.subTest(value=value):
                self.refused(self.launch(python=value), "--python must be the absolute path of an executable file")
        self.never_started()

    def test_no_pair_argument(self):
        process = self.launch(extra=("--pair", "python-3-14-11_go-1-27-5"))
        self.refused(process, "unrecognized arguments", 2)
        self.never_started()

    def test_a_port_that_already_answers(self):
        for side in SIDES:
            with self.subTest(side=side), socket.socket() as stale:
                stale.bind(("127.0.0.1", self.ports[side]))
                stale.listen()
                self.refused(self.launch(), "port %d already answers" % self.ports[side])
                socket.create_connection(("127.0.0.1", self.ports[side])).close()
        self.never_started()

    def test_an_answer_from_a_process_that_was_not_started_here(self):
        process = self.launch(modes={"query": "hang"})
        while not self.pids("query"):
            self.assertIsNone(process.poll())
        stale = subprocess.Popen(
            [sys.executable, str(self.test / "server.py"), "query", str(self.ports["query"]), "serve"],
            start_new_session=True)
        self.addCleanup(stale.wait)
        self.addCleanup(stale.kill)
        self.refused(process, "another process answers on port %d" % self.ports["query"])
        self.assertIsNone(stale.poll())

    def test_an_unsupported_platform_and_an_unreadable_registry(self):
        self.refused(self.launch(host=("Darwin", "x86_64")), "unsupported platform")
        (self.root / RECIPES / "stray.json").write_text("{}")
        self.refused(self.launch(), "cannot read the embedding registry")
        self.never_started()

    def test_a_missing_tool_stops_what_was_started(self):
        (self.test / "bin/go").unlink()
        tools = self.test / "tools"
        tools.mkdir()
        for name in ("ps", "lsof"):
            (tools / name).symlink_to(shutil.which(name))
        self.refused(self.launch(path="%s%s%s" % (self.test / "bin", os.pathsep, tools)), "cannot run go")


if __name__ == "__main__":
    unittest.main()
