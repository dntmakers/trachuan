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
sys.path.insert(0, str(SCRIPTS))
sys.path.insert(0, str(REPO / "deploy" / "github"))

import writer_services  # noqa: E402
from embedding_registry import checkout_registry  # noqa: E402

HANG_GUARD = 20
RECIPES = "internal/embedding/recipes"
SIDES = ("document", "query")
MAC = ("Darwin", "arm64")
OPEN = urllib.request.build_opener(urllib.request.ProxyHandler({})).open

HARNESS = """
import json, os, pathlib, signal, sys, time, types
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

counts = {}


def note(line):
    with open(settings["trace"], "a") as log:
        log.write(line + "\\n")


def reached(phase):
    note(phase)
    counts[phase] = counts.get(phase, 0) + 1
    if settings["signal"] == [phase, counts[phase]]:
        os.kill(os.getpid(), signal.SIGTERM)
    if counts[phase] == 1:
        clock[0] += settings["advance"].get(phase, 0)


clock = [0.0]
if settings["advance"]:
    script.time = types.SimpleNamespace(monotonic=lambda: time.monotonic() + clock[0], sleep=time.sleep)


def watch(owner, name, after):
    original = getattr(owner, name)

    def wrapper(*arguments):
        if name == "start" and arguments[0].side == "query" and settings["await_document"]:
            end = time.monotonic() + settings["guard"]
            while not os.path.exists(settings["await_document"]) and time.monotonic() < end:
                time.sleep(0.01)
        result = original(*arguments)
        after(arguments, result)
        return result

    setattr(owner, name, wrapper)


def started(arguments, result):
    note("pid %d" % arguments[0].process.pid)
    reached("start")


def fetched(arguments, result):
    reached("fetch")
    if result[0] is not None:
        reached("answered")


watch(script.Service, "start", started)
watch(script.Service, "prepare", lambda arguments, result: reached("built"))
watch(script.Service, "spawn", lambda arguments, result: note("spawn"))
watch(script, "fetch", fetched)
watch(script, "port_answers", lambda arguments, result: reached("probe"))
watch(script, "difference", lambda arguments, result: reached("report"))
sys.exit(script.main(sys.argv[3:]))
"""

FAKE_TOOL = """
import json, os, signal, subprocess, sys, time
from pathlib import Path

test = Path(os.environ["FAKE_DIR"])
name = Path(sys.argv[0]).name
side = "document" if name == "uv" else "query"
modes = json.loads((test / "modes.json").read_text())
record = {"argv": sys.argv[1:], "cwd": os.getcwd(), "env": dict(os.environ)}
if sys.argv[1] == "sync":
    (test / "sync.call").write_text(json.dumps(record))
    mode = modes.get("sync")
    if mode in ("hang", "leftover"):
        child = subprocess.Popen(["/bin/sleep", "60"])
        (test / "sync.pids").write_text(json.dumps([os.getpid(), child.pid]))
        if mode == "hang":
            child.wait()
    sys.exit(3 if mode == "exit" else 0)
flag = "--port" if side == "document" else "--listen"
port = sys.argv[sys.argv.index(flag) + 1].rsplit(":", 1)[-1]
if side == "query":
    scratch = os.environ.get("GOTMPDIR") or os.environ["TMPDIR"]
    os.makedirs(os.path.join(scratch, "go-build-fake"), exist_ok=True)
(test / (side + ".call")).write_text(json.dumps(record))
mode = modes.get(side, "serve")
if mode == "exit":
    other = test / (("query" if side == "document" else "document") + ".pids")
    end = time.monotonic() + 10
    while not other.exists() and time.monotonic() < end:
        time.sleep(0.01)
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
    while mode == "holding" and not (test / "release").exists():
        time.sleep(0.01)
    sys.exit(0)


signal.signal(signal.SIGTERM, signal.SIG_IGN if mode == "stubborn" else terminated)
if mode in ("hang", "leftover"):
    while True:
        time.sleep(60)


NOT_READY = b'{"error":{"code":"not_ready","message":"not ready","index":null,"token_count":null}}'


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        status, body = 200, (test / (side + ".report")).read_bytes()
        if mode == "unready":
            status, body = 503, NOT_READY
        if self.path != "/v1/recipe":
            status, body = 404, b'{"detail":"Not Found"}'
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *arguments):
        pass


HTTPServer(("127.0.0.1", port), Handler).serve_forever()
"""


FAKE_SYSTEM_TOOL = """#!/bin/sh
echo {name} >>"$FAKE_DIR/tools.log"
case $(/bin/cat "$FAKE_DIR/{name}.mode") in
fail) echo broken >&2; exit 2;;
silent) exit 1;;
stall) : >"$FAKE_DIR/{name}.stalled"; exec /bin/sleep 60;;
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
        for side in (*SIDES, "sync"):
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
               tool=HANG_GUARD, environ=None, missing=(), signal_at=None, await_document=False,
               advance=None):
        (self.test / "trace").unlink(missing_ok=True)
        (self.test / "modes.json").write_text(json.dumps(modes or {}))
        settings = {"root": str(self.root), "ports": self.ports, "ready": ready, "stop": stop, "host": host,
                    "tool": tool, "environ": environ or {}, "missing": missing, "signal": signal_at,
                    "trace": str(self.test / "trace"), "guard": HANG_GUARD, "advance": advance or {},
                    "await_document": str(self.test / "document.pids") if await_document else ""}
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

    def trace(self):
        path = self.test / "trace"
        return path.read_text().splitlines() if path.exists() else []

    def leaders(self):
        return [int(line.split()[1]) for line in self.trace() if line.startswith("pid ")]

    def stopped(self):
        table = subprocess.run(["ps", "-A", "-o", "pgid=,stat="], capture_output=True, text=True).stdout.split()
        alive = {int(group) for group, state in zip(table[::2], table[1::2]) if not state.startswith("Z")}
        self.assertEqual([leader for leader in self.leaders() if leader in alive], [])
        for side in (*SIDES, "sync"):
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
        for side in (*SIDES, "sync"):
            self.assertFalse((self.test / (side + ".call")).exists())

    def bystander(self):
        process = subprocess.Popen(["sleep", "60"], start_new_session=True)
        self.addCleanup(process.wait)
        self.addCleanup(process.kill)
        return process
