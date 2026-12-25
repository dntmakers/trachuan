import fnmatch
import os
import pathlib
import re
import shlex
import subprocess
import unittest
from unittest.mock import patch


ROOT = pathlib.Path(__file__).resolve().parents[2]
VALUE_FLAGS = {"-o", "-tags", "-ldflags"}


def go_builds(text):
    copied = []
    for line in re.sub(r"\\\n", " ", re.sub(r"(?m)^\s*#.*\n", "", text)).splitlines():
        instruction, _, rest = line.strip().partition(" ")
        if instruction == "FROM":
            copied = []
        elif instruction == "COPY" and not rest.startswith("--from="):
            *sources, destination = rest.split()
            for source in sources:
                target = os.path.normpath(os.path.join(destination, os.path.basename(source))
                                          if destination.endswith("/") and not source.endswith("/") else destination)
                if target == os.path.normpath(source):
                    copied.append(target)
        elif instruction == "RUN":
            for command in re.split(r"&&|\|\||;", rest):
                words = shlex.split(command)
                env = {}
                while words and "=" in words[0]:
                    name, _, value = words.pop(0).partition("=")
                    env[name] = value
                if "go" not in words or words == ["go", "mod", "download"]:
                    continue
                if words[:2] != ["go", "build"]:
                    raise ValueError("unsupported Go command: " + command.strip())
                yield list(copied), env, *build_arguments(words[2:])


def build_arguments(words):
    tags, packages = "", []
    while words:
        word = words.pop(0)
        flag, separator, value = word.partition("=")
        if flag in VALUE_FLAGS:
            value = value if separator else words.pop(0)
            tags = value if flag == "-tags" else tags
        elif word.startswith("./"):
            packages.append(word)
        elif word != "-trimpath":
            raise ValueError("unsupported go build argument: " + word)
    if not packages:
        raise ValueError("go build names no package")
    return tags, packages


def module_directories(env, tags, packages):
    command = ["go", "list", "-deps", "-tags", tags,
               "-f", "{{if and .Module .Module.Main}}{{.Dir}}{{end}}", *packages]
    try:
        result = subprocess.run(
            command, cwd=ROOT, env={**os.environ, "GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "1", **env},
            capture_output=True, text=True)
    except FileNotFoundError as error:
        raise AssertionError("go is not on PATH; this test needs the go.mod toolchain") from error
    if result.returncode:
        raise AssertionError(f"go list failed with exit {result.returncode}: {result.stderr.strip()}")
    return sorted(pathlib.Path(line).resolve().relative_to(ROOT).as_posix() for line in result.stdout.split())


def covered(path, sources):
    return any(path == source or path.startswith(source + "/") for source in sources)


class BuildSourcesTest(unittest.TestCase):
    def test_missing_go_and_failed_go_list_fail_with_the_reason(self):
        with patch.dict(os.environ, {"PATH": ""}), self.assertRaisesRegex(AssertionError, "go is not on PATH"):
            module_directories({}, "", ["./deploy/images/healthcheck"])
        with self.assertRaisesRegex(AssertionError, "(?s)go list failed.*no-such-package"):
            module_directories({}, "", ["./no-such-package"])

    def test_every_go_build_stage_copies_the_packages_it_imports(self):
        checked = set()
        for containerfile in sorted((ROOT / "deploy/images").glob("*Containerfile")):
            for copied, env, tags, packages in go_builds(containerfile.read_text()):
                checked.add(containerfile.name)
                with self.subTest(containerfile=containerfile.name, packages=packages):
                    needed = ["go.mod", "go.sum", *module_directories(env, tags, packages)]
                    self.assertEqual([path for path in needed if not covered(path, copied)], [])
        self.assertLessEqual({"queryembed.Containerfile", "server.Containerfile"}, checked)

    def test_queryembed_job_runs_for_every_image_source(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        patterns = re.search(r"(?m)^\s*(\S+)\) queryembed=true ;;$", workflow).group(1).split("|")
        needed = set()
        text = (ROOT / "deploy/images/queryembed.Containerfile").read_text()
        for copied, env, tags, packages in go_builds(text):
            for path in [*copied, *module_directories(env, tags, packages)]:
                needed.add(path + "/probe.go" if (ROOT / path).is_dir() else path)
        self.assertEqual([path for path in sorted(needed)
                          if not any(fnmatch.fnmatchcase(path, pattern) for pattern in patterns)], [])


if __name__ == "__main__":
    unittest.main()
