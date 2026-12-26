import os
import sys

if __name__ == "__main__" and not sys.flags.isolated:
    os.execv(sys.executable, [sys.executable, "-I", os.path.abspath(__file__), *sys.argv[1:]])

import argparse  # noqa: E402
import hashlib  # noqa: E402
import http.client  # noqa: E402
import json  # noqa: E402
import math  # noqa: E402
import re  # noqa: E402
import shutil  # noqa: E402
import signal  # noqa: E402
import socket  # noqa: E402
import subprocess  # noqa: E402
import tempfile  # noqa: E402
import time  # noqa: E402
import urllib.error  # noqa: E402
import urllib.request  # noqa: E402
from pathlib import Path  # noqa: E402

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "deploy" / "github"))

from embedding_pairs import REPORT, RegistryError, closed, parse_exact  # noqa: E402
from embedding_registry import checkout_registry  # noqa: E402

PORTS = {"query": 8091, "document": 8092}
READY_SECONDS = 900
STOP_SECONDS = 15
REQUEST_SECONDS = 5
TOOL_SECONDS = 10
POLL_SECONDS = 0.05
BODY_LIMIT = 64 * 1024
SIGNALS = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP, signal.SIGQUIT)
LIBRARIES = {("Darwin", "arm64"): ("darwin-arm64", "libonnxruntime.dylib"),
             ("Linux", "arm64"): ("linux-arm64", "libonnxruntime.so"),
             ("Linux", "aarch64"): ("linux-arm64", "libonnxruntime.so")}
FILTERED = ("UV_", "PYTHON", "PYTORCH_", "GO", "CGO_", "PKG_CONFIG", "DYLD_", "LD_")
DROPPED = {"VIRTUAL_ENV", "CONDA_PREFIX", "CONDA_DEFAULT_ENV", "__PYVENV_LAUNCHER__", "CC", "CXX", "AR",
           "LIBRARY_PATH", "CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH"}
KEPT = {"UV_CACHE_DIR", "UV_DEFAULT_INDEX", "UV_INDEX", "UV_INDEX_URL", "UV_EXTRA_INDEX_URL", "UV_KEYRING_PROVIDER",
        "UV_SYSTEM_CERTS", "UV_TLS_CA_STORE", "UV_HTTP_TIMEOUT", "GOCACHE", "GOMODCACHE", "GOPATH", "GOPROXY",
        "GONOPROXY", "GOPRIVATE", "GOSUMDB", "GONOSUMDB", "GOAUTH", "UV_PROXY_INDEX"}
INDEX_SETTING = re.compile(r"UV_INDEX_[A-Z0-9_]+_(USERNAME|PASSWORD)"
                           r"|UV_PROXY_INDEX_[A-Z0-9_]+_(PROXY_FOR|ARTIFACT_BASE_URL)")


class Refusal(Exception):
    pass


class Stopped(Exception):
    def __init__(self, number):
        super().__init__("stopped by " + signal.Signals(number).name)
        self.status = 128 + number


def host():
    system = os.uname()
    return system.sysname, system.machine


def check_stop(received):
    if received:
        raise Stopped(received[0])


def recipe_hash(fields):
    encoded = json.dumps(fields, ensure_ascii=False, separators=(",", ":")).encode()
    return hashlib.sha256(encoded).hexdigest()


def difference(raw, expected):
    if len(raw) > BODY_LIMIT:
        return "is not a recipe report"
    try:
        body = parse_exact(raw)
        if not isinstance(body, dict) or set(body) != {"protocol_version", "recipe_hash", "recipe"}:
            return "is not a recipe report"
        if closed(body["protocol_version"], int, "protocol_version") != 1:
            return "is not a recipe report"
        fields = closed(body["recipe"], REPORT, "recipe")
        if body["recipe_hash"] != recipe_hash(fields):
            return "has a recipe_hash that its report does not produce"
    except (RecursionError, ValueError):
        return "is not a recipe report"
    changed = [name for name, value in expected._asdict().items() if fields[name] != value]
    return "differs from the writer pair in " + ", ".join(changed) if changed else None


def version(report, language):
    match = re.fullmatch(language + r" ([0-9]+\.[0-9]+\.[0-9]+)", report.language)
    if not match:
        raise Refusal("the writer pair names no exact %s version" % language)
    return match[1]


def environment_directory(root, python):
    checkout = hashlib.sha256(os.fsencode(root)).hexdigest()[:16]
    return Path.home() / ".local/share/trachuan/docembed" / checkout / ("python-" + python)


def child_environment(parent, own):
    environment = {}
    for name, value in parent.items():
        dropped = name in DROPPED or name.startswith(FILTERED)
        if not dropped or name in KEPT or INDEX_SETTING.fullmatch(name):
            environment[name] = value
    return {**environment, **own}


def require_host():
    if not hasattr(os, "waitid"):
        raise Refusal("this Python needs os.waitid; on macOS use Python 3.13 or newer")
    for tool in ("lsof", "ps"):
        if not shutil.which(tool):
            raise Refusal(tool + " is not on PATH")


def interpreter(path):
    if not os.path.isabs(path) or not os.path.isfile(path) or not os.access(path, os.X_OK):
        raise Refusal("--python must be the absolute path of an executable file")
    return path


class Service:
    def __init__(self, side, label, expected, command, directory, environment, preparation=None):
        self.side, self.label, self.expected = side, label, expected
        self.command, self.directory, self.environment = command, directory, environment
        self.preparation = preparation
        self.port = PORTS[side]
        self.process = None
        self.proven = False

    def start(self):
        self.spawn(self.command)

    def spawn(self, command):
        try:
            self.process = subprocess.Popen(command, cwd=self.directory, stdin=subprocess.DEVNULL,
                                            env=child_environment(os.environ, self.environment),
                                            start_new_session=True)
        except OSError:
            raise Refusal("cannot run " + command[0]) from None

    def ended(self):
        return os.waitid(os.P_PID, self.process.pid, os.WEXITED | os.WNOHANG | os.WNOWAIT)

    def prepare(self, received):
        deadline = time.monotonic() + READY_SECONDS
        self.spawn(self.preparation)
        while self.ended() is None:
            check_stop(received)
            if time.monotonic() >= deadline:
                raise Refusal("the %s environment was not built within %s seconds" % (self.side, READY_SECONDS))
            time.sleep(POLL_SECONDS)
        signal_group(self, signal.SIGKILL)
        status = self.process.wait()
        self.process = None
        if status:
            raise Refusal("the %s environment could not be built (%s, status %d)" % (self.side, self.label, status))

    def require_running(self):
        ended = self.ended()
        if ended is not None:
            raise Refusal("the %s service exited (%s, status %d)" % (self.side, self.label, ended.si_status))


def services(root, python, model, scratch):
    try:
        writer = checkout_registry(root).writer
    except (OSError, RegistryError):
        raise Refusal("cannot read the embedding registry of this checkout") from None
    if host() not in LIBRARIES:
        raise Refusal("unsupported platform")
    platform, library = LIBRARIES[host()]
    native = root / "work/native" / platform
    python_version = version(writer.document, "python")
    go_version = version(writer.query, "go")
    uv = ["--no-config", "--no-python-downloads", "--python", python, "--frozen"]
    document = Service(
        "document", "python " + python_version, writer.document,
        ["uv", "run", *uv, "--no-sync", "python", "-m", "trachuan_docembed", "--model-dir", model,
         "--port", str(PORTS["document"])],
        root / "apps/docembed",
        {"UV_PROJECT_ENVIRONMENT": str(environment_directory(root.resolve(), python_version)),
         "PYTHONPATH": str(root / "apps/docembed/src")},
        ["uv", "sync", *uv, "--no-install-project", "--no-build", "--group", "document"])
    query = Service(
        "query", "go " + go_version, writer.query,
        ["go", "run", "-tags", "ort", "./apps/queryembed/cmd/queryembed", "--model-dir", model,
         "--ort-lib", str(native / library), "--listen", "127.0.0.1:%d" % PORTS["query"]],
        root,
        {"GOTOOLCHAIN": "go" + go_version, "GOENV": "off", "GOWORK": "off", "GOTMPDIR": scratch,
         "CGO_ENABLED": "1", "CGO_LDFLAGS": "-L%s" % native})
    return [document, query]


def port_answers(port):
    with socket.socket() as probe:
        probe.settimeout(1)
        return probe.connect_ex(("127.0.0.1", port)) == 0


def run_tool(command, interrupted, until=math.inf):
    check_stop(interrupted)
    try:
        tool = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                                start_new_session=True)
    except OSError:
        raise Refusal("cannot run " + command[0]) from None
    deadline = min(until, time.monotonic() + TOOL_SECONDS)
    while True:
        try:
            out, error = tool.communicate(timeout=POLL_SECONDS)
            return tool.returncode, out, error
        except subprocess.TimeoutExpired:
            if not interrupted and time.monotonic() < deadline:
                continue
        try:
            os.killpg(tool.pid, signal.SIGKILL)
        except (PermissionError, ProcessLookupError):
            pass
        tool.kill()
        tool.communicate()
        check_stop(interrupted)
        raise Refusal("%s did not answer within %s seconds" % (command[0], TOOL_SECONDS))


def members(group, interrupted=(), until=math.inf):
    status, out, _ = run_tool(["ps", "-A", "-o", "pid=,pgid=,stat="], interrupted, until)
    if status != 0:
        raise Refusal("ps failed with status %d" % status)
    rows = (line.split() for line in out.splitlines())
    return {int(pid) for pid, pgid, state in rows if int(pgid) == group and not state.startswith("Z")}


def listeners(port, interrupted):
    status, out, error = run_tool(["lsof", "-w", "-nP", "-iTCP:%d" % port, "-sTCP:LISTEN", "-t"], interrupted)
    if status != 0 and (status != 1 or out or error):
        raise Refusal("lsof failed with status %d" % status)
    return {int(pid) for pid in out.split()}


def fetch(port):
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open("http://127.0.0.1:%d/v1/recipe" % port, timeout=REQUEST_SECONDS) as response:
            return response.status, response.read(BODY_LIMIT + 1)
    except urllib.error.HTTPError as error:
        return error.code, b""
    except (OSError, http.client.HTTPException):
        return None, b""


def prove(service, interrupted):
    status, body = fetch(service.port)
    if status is None:
        return
    found = listeners(service.port, interrupted)
    if not found or not found <= members(service.process.pid, interrupted):
        service.require_running()
        raise Refusal("another process answers on port %d" % service.port)
    if status != 200:
        return
    reason = difference(body, service.expected)
    if reason:
        raise Refusal("the %s service %s" % (service.side, reason))
    service.proven = True


def signal_group(service, number):
    try:
        os.killpg(service.process.pid, number)
    except (PermissionError, ProcessLookupError):
        pass


def stop(started):
    running = [service for service in started if service.process]
    try:
        for service in running:
            signal_group(service, signal.SIGTERM)
        deadline = time.monotonic() + STOP_SECONDS
        try:
            while time.monotonic() < deadline and any(
                    members(service.process.pid, until=deadline) for service in running):
                time.sleep(POLL_SECONDS)
        except Refusal:
            time.sleep(max(0, deadline - time.monotonic()))
    finally:
        for service in running:
            signal_group(service, signal.SIGKILL)
            service.process.kill()
            service.process.wait()


def supervise(pair, received):
    def check():
        check_stop(received)
        for service in pair:
            service.require_running()

    for service in pair:
        check_stop(received)
        if port_answers(service.port):
            raise Refusal("port %d already answers; stop that service first" % service.port)
    for service in pair:
        check_stop(received)
        if service.preparation:
            service.prepare(received)
    deadline = time.monotonic() + READY_SECONDS
    for service in pair:
        check_stop(received)
        service.start()
    while not all(service.proven for service in pair):
        check()
        for service in pair:
            if not service.proven:
                check_stop(received)
                prove(service, received)
        if time.monotonic() >= deadline:
            for service in pair:
                if not service.proven:
                    raise Refusal("the %s service was not ready within %s seconds of starting"
                                  % (service.side, READY_SECONDS))
        time.sleep(POLL_SECONDS)
    check()
    print("proven: both services report the writer pair (%s on port %d, %s on port %d); stop with Ctrl-C"
          % (pair[0].label, pair[0].port, pair[1].label, pair[1].port), flush=True)
    while True:
        check()
        time.sleep(POLL_SECONDS)


def run(options, received):
    pair, scratch = [], None
    try:
        try:
            python = interpreter(options.python)
            require_host()
            scratch = tempfile.mkdtemp(prefix="trachuan-writer-")
            pair = services(ROOT, python, os.path.abspath(options.model_dir), scratch)
            supervise(pair, received)
        finally:
            check_stop(received)
    finally:
        try:
            stop(pair)
        finally:
            if scratch:
                shutil.rmtree(scratch, ignore_errors=True)


def main(arguments=None):
    parser = argparse.ArgumentParser(
        description="Start and prove both embedding services with the runtimes of the writer pair.")
    parser.add_argument("--python", required=True, help="absolute path of the writer pair's Python interpreter")
    parser.add_argument("--model-dir", required=True, help="model bundle directory")
    options = parser.parse_args(arguments)
    received = []
    for number in SIGNALS:
        signal.signal(number, lambda got, frame: received.append(got))
    try:
        run(options, received)
    except Refusal as refusal:
        print("refused: %s" % refusal, file=sys.stderr)
        return 1
    except Stopped as stopped:
        print(stopped, file=sys.stderr)
        return stopped.status


if __name__ == "__main__":
    sys.exit(main())
