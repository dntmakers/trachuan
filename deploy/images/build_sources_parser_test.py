import os
import pathlib
import tempfile
import unittest
from unittest.mock import patch

import build_sources


GOLANG = "FROM docker.io/library/golang:1.27.3-trixie AS build\n"
BUILD = "RUN go build -o /out/a ./deploy/images/healthcheck\n"
RUNTIME = "FROM scratch\nCOPY --from=build /out/a /app/\n"


def copied(lines):
    return next(build_sources.go_builds(GOLANG + lines + BUILD + RUNTIME)).copied


class ContainerfileParserTest(unittest.TestCase):
    def test_directory_contents_copied_elsewhere_do_not_cover(self):
        for line in ("COPY internal ./", "COPY internal/embedding internal/exactjson ./internal/"):
            with self.subTest(line=line):
                self.assertEqual(copied(line + "\n"), [])
        self.assertEqual(copied("COPY internal ./internal/\nCOPY go.mod go.sum ./\n"), ["internal", "go.mod", "go.sum"])

    def test_copy_from_another_stage_after_other_options_is_not_a_context_copy(self):
        self.assertEqual(copied("COPY --chmod=0644 --from=other internal/ ./internal/\n"), [])

    def test_copy_after_the_build_does_not_cover_it(self):
        text = GOLANG + BUILD + "COPY go.mod ./\n" + RUNTIME
        self.assertEqual(next(build_sources.go_builds(text)).copied, [])

    def test_command_substitution_and_unlisted_stage_files_are_refused(self):
        for command in ('test -n "$(./compile -o /bin/a)"', 'test -n "`./compile`"', "apt-get install $(cat list)"):
            with self.subTest(command=command), self.assertRaisesRegex(ValueError, "unsupported RUN"):
                list(build_sources.go_builds(GOLANG + BUILD + "RUN " + command + "\n" + RUNTIME))
        for origin in ("build", "0"):
            with self.subTest(origin=origin), self.assertRaisesRegex(ValueError, "/bin/queryembed"):
                list(build_sources.go_builds(GOLANG + BUILD + RUNTIME + f"COPY --from={origin} /bin/queryembed /app/\n"))

    def test_workdir_after_a_copy_in_a_golang_stage_is_refused(self):
        for lines in ("COPY go.mod ./\nWORKDIR /elsewhere\n", "COPY go.mod ./\nFROM build AS more\nWORKDIR /x\n"):
            with self.subTest(lines=lines), self.assertRaisesRegex(ValueError, "WORKDIR"):
                list(build_sources.go_builds(GOLANG + lines + BUILD + RUNTIME))

    def test_go_built_in_an_unknown_form_is_refused(self):
        for command in ("/usr/local/go/bin/go build -o /out/a ./x", 'sh -c "go build -o /out/a ./x"',
                        "bash scripts/build.sh", "make queryembed", 'test -n "$(make queryembed)"',
                        "test -d x | make queryembed"):
            with self.subTest(command=command), self.assertRaisesRegex(ValueError, "unsupported"):
                list(build_sources.go_builds(GOLANG + BUILD + "RUN " + command + "\n" + RUNTIME))
        with self.assertRaisesRegex(ValueError, "unsupported"):
            list(build_sources.go_builds(GOLANG + "FROM build AS more\nRUN make x\n"))

    def test_go_built_outside_a_golang_image_is_refused(self):
        with self.assertRaisesRegex(ValueError, "unsupported"):
            list(build_sources.go_builds("FROM debian AS build\nRUN /usr/local/go/bin/go build -o /bin/a ./x\n"))

    def test_shipped_binaries_must_come_from_parsed_builds(self):
        for text in (GOLANG + RUNTIME, "FROM debian AS build\nRUN make a\n" + RUNTIME,
                     GOLANG + BUILD + "FROM scratch\n"):
            with self.subTest(text=text), self.assertRaisesRegex(ValueError, "shipped"):
                list(build_sources.go_builds(text))

    def test_go_settings_in_env_and_arg_are_refused(self):
        for line in ("ENV CGO_ENABLED=0", "ENV A=1 GOFLAGS=-tags=x", "ENV GOOS linux", "ARG GOARCH"):
            with self.subTest(line=line), self.assertRaisesRegex(ValueError, "Go setting"):
                list(build_sources.go_builds(GOLANG + line + "\n" + BUILD + RUNTIME))

    def test_developer_go_flags_and_workspace_do_not_reach_go_list(self):
        with patch.dict(os.environ, {"GOFLAGS": "-mod=vendor", "GOWORK": "/no/such/go.work"}):
            self.assertIn("deploy/images/healthcheck",
                          build_sources.module_directories({}, "", ["./deploy/images/healthcheck"]))

    def test_locally_replaced_module_is_listed_and_empty_output_fails(self):
        files = {"go.mod": "module example.com/main\ngo 1.27\nrequire example.com/lib v0.0.0\n"
                           "replace example.com/lib => ./lib\n",
                 "cmd/main.go": 'package main\nimport _ "example.com/lib"\nfunc main() {}\n',
                 "lib/go.mod": "module example.com/lib\ngo 1.27\n", "lib/lib.go": "package lib\n"}
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory).resolve()
            for name, text in files.items():
                (root / name).parent.mkdir(exist_ok=True)
                (root / name).write_text(text)
            with patch.object(build_sources, "ROOT", root):
                self.assertEqual(build_sources.module_directories({}, "", ["./cmd"]), ["cmd", "lib"])
        with patch.object(build_sources.subprocess, "run") as run:
            run.return_value.returncode, run.return_value.stdout = 0, ""
            with self.assertRaisesRegex(AssertionError, "did not list"):
                build_sources.module_directories({}, "", ["./deploy/images/healthcheck"])


if __name__ == "__main__":
    unittest.main()
