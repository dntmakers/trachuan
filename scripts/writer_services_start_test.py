import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from writer_services_test_support import (  # noqa: E402
    HANG_GUARD,
    OPEN,
    RECIPES,
    SCRIPTS,
    SIDES,
    ServicesCase,
    checkout_registry,
    envelope,
    running,
    writer_services,
)


class Starting(ServicesCase):
    def test_success_uses_the_writer_runtimes_and_keeps_running_until_stopped(self):
        bystander = self.bystander()
        process = self.proven()
        document, query = self.call("document"), self.call("query")
        model = str(self.test / "models/bundle")
        sync = self.call("sync")
        self.assertEqual(sync["argv"], [
            "sync", "--no-config", "--no-python-downloads", "--python", str(self.python), "--frozen",
            "--no-install-project", "--no-build", "--group", "document"])
        self.assertEqual(sync["cwd"], document["cwd"])
        self.assertEqual(sync["env"]["UV_PROJECT_ENVIRONMENT"], document["env"]["UV_PROJECT_ENVIRONMENT"])
        self.assertEqual(document["argv"], [
            "run", "--no-config", "--no-python-downloads", "--python", str(self.python), "--frozen", "--no-sync",
            "python", "-m", "trachuan_docembed", "--model-dir", model,
            "--port", str(self.ports["document"])])
        self.assertEqual(document["cwd"], str(self.root / "apps/docembed"))
        environment = Path(document["env"]["UV_PROJECT_ENVIRONMENT"])
        self.assertEqual(environment.name, "python-3.14.10")
        self.assertTrue(environment.is_relative_to(self.test / ".local/share/trachuan/docembed"))
        self.assertNotIn("GOTOOLCHAIN", document["env"])
        self.assertEqual(document["env"]["PYTHONPATH"], str(self.root / "apps/docembed/src"))
        self.assertTrue((SCRIPTS.parent / "apps/docembed/src/trachuan_docembed/__main__.py").is_file())
        native = self.root / "work/native/darwin-arm64"
        self.assertEqual(query["argv"], [
            "run", "-tags", "ort", "./apps/queryembed/cmd/queryembed", "--model-dir", model,
            "--ort-lib", str(native / "libonnxruntime.dylib"), "--listen", "127.0.0.1:%d" % self.ports["query"]])
        self.assertEqual(query["cwd"], str(self.root))
        self.assertEqual(query["env"]["GOTOOLCHAIN"], "go1.27.3")
        for side in SIDES:
            with OPEN("http://127.0.0.1:%d/v1/recipe" % self.ports[side]) as response:
                self.assertEqual(response.status, 200)
        self.assertIsNone(process.poll())
        process.send_signal(signal.SIGTERM)
        self.ended(process, 128 + signal.SIGTERM)
        self.assertIsNone(bystander.poll())

    def test_each_child_gets_an_environment_that_cannot_change_its_code(self):
        hostile = ("UV_PROJECT UV_WORKING_DIR UV_WORKING_DIRECTORY UV_NO_SYNC UV_PYTHON UV_ENV_FILE UV_CONFIG_FILE "
                   "UV_NO_CONFIG UV_NO_PROJECT UV_ISOLATED UV_INSECURE_HOST PYTHONPATH PYTHONSTARTUP PYTHONOPTIMIZE "
                   "VIRTUAL_ENV CONDA_PREFIX __PYVENV_LAUNCHER__ PYTORCH_ENABLE_MPS_FALLBACK DYLD_LIBRARY_PATH "
                   "LD_LIBRARY_PATH "
                   "GOFLAGS GOWORK GOENV GO111MODULE GOEXPERIMENT GOROOT GODEBUG GOOS GOARCH GOCACHEPROG GOTMPDIR "
                   "GOTOOLCHAIN GOPACKAGESDRIVER CC CXX AR CGO_ENABLED CGO_CFLAGS CGO_CPPFLAGS CGO_LDFLAGS "
                   "CGO_CFLAGS_ALLOW PKG_CONFIG PKG_CONFIG_PATH LIBRARY_PATH CPATH C_INCLUDE_PATH").split()
        kept = ("UV_CACHE_DIR UV_DEFAULT_INDEX UV_INDEX_PRIVATE_PASSWORD UV_HTTP_TIMEOUT UV_TLS_CA_STORE GOPROXY "
                "GOCACHE GOMODCACHE GOPATH GOSUMDB HTTPS_PROXY SSL_CERT_FILE UV_PROXY_INDEX "
                "UV_PROXY_INDEX_CORP_PROXY_FOR UV_PROXY_INDEX_CORP_ARTIFACT_BASE_URL").split()
        self.proven(environ={**{name: "hostile" for name in hostile}, **{name: "kept" for name in kept}})
        native = self.root / "work/native/darwin-arm64"
        own = {"document": {"UV_PROJECT_ENVIRONMENT", "PYTHONPATH"},
               "query": {"GOENV", "GOWORK", "GOTOOLCHAIN", "CGO_ENABLED", "CGO_LDFLAGS", "GOTMPDIR"}}
        own["sync"] = own["document"]
        for side in (*SIDES, "sync"):
            environment = self.call(side)["env"]
            with self.subTest(side=side):
                self.assertEqual([name for name in hostile if environment.get(name) == "hostile"], [])
                self.assertEqual([name for name in kept if environment.get(name) != "kept"], [])
                changed = {name for name in environment if name.startswith(("UV_", "PYTHON", "GO", "CGO_"))}
                self.assertEqual(changed - set(kept), own[side])
        query = self.call("query")["env"]
        self.assertEqual([query["GOENV"], query["GOWORK"], query["GOTOOLCHAIN"], query["CGO_ENABLED"]],
                         ["off", "off", "go1.27.3", "1"])
        self.assertEqual(query["CGO_LDFLAGS"], "-L%s" % native)
        self.assertTrue(Path(query["GOTMPDIR"]).is_relative_to(self.test / "tmp"))

    def test_a_failed_environment_build_starts_no_service(self):
        self.refused(self.launch(modes={"sync": "exit"}), "document environment could not be built (python 3.14.10, ")
        self.assertFalse((self.test / "document.call").exists())
        self.assertFalse((self.test / "query.call").exists())

    def test_an_environment_build_that_never_ends_is_refused(self):
        process = self.launch(modes={"sync": "hang"}, ready=1)
        self.refused(process, "document environment was not built within 1 seconds")
        self.assertFalse((self.test / "query.call").exists())

    def test_a_slow_environment_build_leaves_the_services_their_full_time(self):
        self.proven(ready=1000, advance={"built": 900, "start": 900})

    def test_a_child_left_by_the_environment_build_is_stopped(self):
        self.proven(modes={"sync": "leftover"})
        self.assertFalse(running(self.pids("sync")[1]))

    def test_the_reports_are_read_without_a_proxy(self):
        proxy = "http://127.0.0.1:1"
        self.proven(environ={"http_proxy": proxy, "HTTP_PROXY": proxy, "no_proxy": "", "NO_PROXY": ""})

    def test_a_port_with_no_listed_listener(self):
        self.system_tool("lsof", "silent")
        self.refused(self.launch(), "another process answers on port")

    def test_our_listener_beside_a_foreign_one(self):
        self.system_tool("lsof", "foreign")
        self.refused(self.launch(), "another process answers on port")

    def test_a_failing_tool_is_reported_as_the_tool(self):
        for name in ("lsof", "ps"):
            with self.subTest(name=name):
                self.system_tool(name, "fail")
                process = self.launch(stop=0.2)
                self.refused(process, "refused: %s failed with status 2" % name)
                self.system_tool(name, "real")

    def test_a_stalled_tool_is_refused(self):
        self.system_tool("lsof", "stall")
        self.refused(self.launch(tool=0.3), "lsof did not answer")

    def test_a_signal_takes_effect_while_a_tool_runs(self):
        self.system_tool("lsof", "stall")
        process = self.launch(tool=60)
        self.until(process, (self.test / "lsof.stalled").exists)
        process.send_signal(signal.SIGTERM)
        self.refused(process, "stopped by SIGTERM", 128 + signal.SIGTERM)

    def test_a_missing_system_tool_is_refused_before_anything_starts(self):
        for present, absent in (("ps", "lsof"), ("lsof", "ps")):
            with self.subTest(absent=absent):
                only = self.test / ("only-" + present)
                only.mkdir()
                (only / present).symlink_to(shutil.which(present))
                path = "%s%s%s" % (self.test / "bin", os.pathsep, only)
                self.refused(self.launch(path=path), "%s is not on PATH" % absent)
        self.never_started()

    def test_a_python_without_waitid_is_refused_before_anything_starts(self):
        self.refused(self.launch(missing=("waitid",)), "needs os.waitid")
        self.never_started()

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
                self.assertTrue(self.pids(other))
                (self.test / (other + ".pids")).unlink()

    def test_a_service_that_never_becomes_ready(self):
        for mode in ("hang", "unready"):
            with self.subTest(mode=mode):
                process = self.launch(modes={"query": mode}, ready=1000, advance={"report": 1e9})
                self.refused(process, "query service was not ready within 1000 seconds of starting")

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
        self.until(process, lambda: self.pids("query"))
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
        for name in ("ps", "lsof"):
            self.system_tool(name, "real")
        path = "%s%s%s" % (self.test / "bin", os.pathsep, self.test / "tools")
        self.refused(self.launch(path=path, await_document=True), "cannot run go")
        self.assertTrue(self.pids("document"))
        self.assertEqual(len(self.leaders()), 1)

    def hostile_modules(self):
        hostile = self.test / "hostile"
        hostile.mkdir()
        for name in ("embedding_pairs", "embedding_registry", "argparse"):
            (hostile / (name + ".py")).write_text(
                "open(%r, 'a').write(__name__)\nraise SystemExit(9)\n" % str(self.test / "imported"))
        return {**os.environ, "PYTHONPATH": str(hostile), "PYTHONDONTWRITEBYTECODE": "1"}

    def test_a_direct_start_ignores_an_inherited_python_path(self):
        run = subprocess.run(
            [sys.executable, str(SCRIPTS / "writer_services.py"), "--python", "relative", "--model-dir", "x"],
            env=self.hostile_modules(), capture_output=True, text=True, timeout=HANG_GUARD)
        self.assertEqual(run.returncode, 1, run.stderr)
        self.assertIn("refused: --python must be", run.stderr)
        self.assertFalse((self.test / "imported").exists())

    def test_the_registry_reader_comes_from_this_checkout(self):
        code = ("import sys; sys.path.insert(0, sys.argv[1]); import writer_services as script; "
                "print(script.checkout_registry.__code__.co_filename)")
        environment = self.hostile_modules()
        (Path(environment["PYTHONPATH"]) / "argparse.py").unlink()
        run = subprocess.run([sys.executable, "-c", code, str(SCRIPTS)], env=environment, capture_output=True,
                             text=True, timeout=HANG_GUARD)
        self.assertEqual(run.stdout.strip(), str(SCRIPTS.parent / "deploy/github/embedding_registry.py"), run.stderr)


if __name__ == "__main__":
    unittest.main()
