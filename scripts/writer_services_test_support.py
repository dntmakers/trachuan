import json
import os
import select
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import textwrap
import time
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
import json, os, pathlib, sys
sys.path.insert(0, sys.argv[1])
import writer_services as script
settings = json.loads(sys.argv[2])
script.ROOT = pathlib.Path(settings["root"])
script.PORTS = settings["ports"]
script.READY_SECONDS = settings["ready"]
script.STOP_SECONDS = settings["stop"]
script.host = lambda: tuple(settings["host"])
script.TOOL_SECONDS = settings["tool"]
os.environ.update(settings["environ"])
if "waitid" in settings["missing"]:
    del os.waitid
if "killpg" in settings["missing"]:
    def gone(group, number):
        raise ProcessLookupError
    os.killpg = gone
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
if side == "query":
    scratch = os.environ.get("GOTMPDIR") or os.environ["TMPDIR"]
    os.makedirs(os.path.join(scratch, "go-build-fake"), exist_ok=True)
record = {"argv": sys.argv[1:], "cwd": os.getcwd(), "env": dict(os.environ)}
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


def terminated(number, frame):
    (test / (side + ".term")).write_text("")
    sys.exit(0)


signal.signal(signal.SIGTERM, signal.SIG_IGN if mode == "stubborn" else terminated)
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


FAKE_SYSTEM_TOOL = """#!/bin/sh
case $(cat "$FAKE_DIR/{name}.mode") in
fail) echo broken >&2; exit 2;;
silent) exit 1;;
stall) : >"$FAKE_DIR/{name}.stalled"; exec sleep 60;;
foreign) {real} "$@"; echo 1;;
*) exec {real} "$@";;
esac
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


class ServicesCase(unittest.TestCase):
    def setUp(self):
        self.test = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.test, ignore_errors=True)
        self.root = self.test / "checkout"
        shutil.copytree(REPO / RECIPES, self.root / RECIPES)
        (self.root / "apps/docembed").mkdir(parents=True)
        for name in ("bin", "tools", "tmp"):
            (self.test / name).mkdir()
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

    def system_tool(self, name, mode):
        tool = self.test / "tools" / name
        if not tool.exists():
            tool.write_text(FAKE_SYSTEM_TOOL.format(name=name, real=shutil.which(name)))
            tool.chmod(0o755)
        (self.test / (name + ".mode")).write_text(mode)

    def launch(self, modes=None, python=None, ready=HANG_GUARD, stop=HANG_GUARD, host=MAC, extra=(), path=None,
               tool=HANG_GUARD, environ=None, missing=()):
        (self.test / "modes.json").write_text(json.dumps(modes or {}))
        settings = {"root": str(self.root), "ports": self.ports, "ready": ready, "stop": stop, "host": host,
                    "tool": tool, "environ": environ or {}, "missing": missing}
        usual = os.pathsep.join([str(self.test / "tools"), str(self.test / "bin"), os.environ["PATH"]])
        environment = {name: value for name, value in os.environ.items()
                       if not name.startswith(("GO", "CGO_", "UV_", "PYTHON"))}
        environment.update({"HOME": str(self.test), "FAKE_DIR": str(self.test), "TMPDIR": str(self.test / "tmp"),
                            "PATH": path or usual, "SECRET_VALUE": "not-for-output", "PYTHONDONTWRITEBYTECODE": "1"})
        arguments = ["--python", str(self.python) if python is None else python, "--model-dir", "models/bundle"]
        process = subprocess.Popen(
            [sys.executable, "-c", HARNESS, str(SCRIPTS), json.dumps(settings), *arguments, *extra],
            cwd=self.test, env=environment, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.processes.append(process)
        return process

    def line(self, process, stream):
        if not select.select([stream], [], [], HANG_GUARD)[0]:
            self.fail("no output within the hang guard")
        return stream.readline()

    def until(self, process, condition):
        deadline = time.monotonic() + HANG_GUARD
        while not condition():
            self.assertIsNone(process.poll())
            self.assertLess(time.monotonic(), deadline, "condition not met within the hang guard")
            time.sleep(0.01)

    def proven(self, **options):
        process = self.launch(**options)
        line = self.line(process, process.stdout)
        if "proven" not in line:
            self.fail("not proven: %r %r" % (line, process.communicate(timeout=HANG_GUARD)[1]))
        return process

    def refused(self, process, message, status=1):
        out, error = process.communicate(timeout=HANG_GUARD)
        self.assertEqual(process.returncode, status, error)
        self.assertIn(message, error)
        self.assertNotIn("proven", out)
        self.assertNotIn("not-for-output", out + error)
        self.assertEqual(os.listdir(self.test / "tmp"), [])
        self.stopped()

    def stopped(self):
        for side in SIDES:
            for pid in self.pids(side):
                self.assertFalse(running(pid), "%s process %d survived" % (side, pid))

    def ended(self, process, status):
        _, error = process.communicate(timeout=HANG_GUARD)
        self.assertEqual(process.returncode, status, error)
        self.assertNotIn("Traceback", error)
        self.assertEqual(os.listdir(self.test / "tmp"), [])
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
