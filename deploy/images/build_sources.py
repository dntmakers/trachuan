import fnmatch
import json
import os
import pathlib
import re
import shlex
import subprocess
from typing import NamedTuple


ROOT = pathlib.Path(__file__).resolve().parents[2]
VALUE_FLAGS = {"-o", "-tags", "-ldflags"}


class Build(NamedTuple):
    copied: list
    env: dict
    tags: str
    packages: list
    output: str
    go: str


def go_builds(text):
    builds, shipped, stages, stage, commands = [], set(), {}, ([], ""), []
    for line in re.sub(r"\\\n", " ", re.sub(r"(?m)^\s*#.*\n", "", text)).splitlines():
        instruction, _, rest = line.strip().partition(" ")
        words = rest.split()
        if instruction == "FROM":
            words = [word for word in words if not word.startswith("--")]
            version = re.search(r"golang:([0-9.]+)", words[0])
            stage = stages.get(words[0]) or ([], version.group(1) if version else "")
            stage = (list(stage[0]), stage[1])
            if len(words) == 3:
                stages[words[2]] = stage
        elif instruction == "COPY":
            origin, sources, destination = copy_arguments(words)
            if origin:
                shipped.update(source for source in sources if source.startswith("/out/"))
            else:
                stage[0].extend(copied_sources(sources, destination))
        elif instruction in ("ENV", "ARG"):
            names = words[:1] + [word for word in words[1:] if "=" in word]
            if any(re.match(r"(GO|CGO_)", name) for name in names):
                raise ValueError("unsupported Go setting outside the go build line: " + line.strip())
        elif instruction == "RUN":
            commands.append((stage, rest))
    if any(version for (_, version), _ in commands):
        for (copied, version), rest in commands:
            for env, words in run_commands(rest):
                if words[0] == "go" and words[1:2] == ["build"]:
                    builds.append(Build(list(copied), env, *build_arguments(words[2:]), version))
    elif any(re.search(r"\bgo\s+(build|install|run)\b", rest) for _, rest in commands):
        raise ValueError("unsupported Go build outside a golang image")
    outputs = {build.output for build in builds}
    if outputs != shipped:
        raise ValueError(f"/out/ binaries shipped {sorted(shipped)} differ from parsed builds {sorted(outputs)}")
    yield from builds


def copy_arguments(words):
    origin = False
    while words and words[0].startswith("--"):
        origin = words.pop(0).startswith("--from=") or origin
    *sources, destination = words
    return origin, sources, destination


def copied_sources(sources, destination):
    for source in sources:
        into = destination.endswith("/") or destination == "."
        name = os.path.basename(source) if into and not (ROOT / source).is_dir() else ""
        target = os.path.normpath(os.path.join(destination, name))
        if target == os.path.normpath(source):
            yield target


def run_commands(line):
    lexer = shlex.shlex(line, posix=True, punctuation_chars=True)
    lexer.whitespace_split = True
    words = []
    for word in [*lexer, ";"]:
        if word and not set(word) - set(lexer.punctuation_chars):
            if words:
                yield checked_command(words)
            words = []
        else:
            words.append(word)


def checked_command(words):
    env = {}
    while words and "=" in words[0]:
        name, _, value = words.pop(0).partition("=")
        env[name] = value
    known = bool(words) and (words[0] in ("test", "apt-get", "rm")
                             or words[:2] == ["go", "build"]
                             or words == ["go", "mod", "download"]
                             or words == ["bash", "scripts/queryembed-native.sh", "linux-arm64"])
    if not known or any("$(" in word and re.search(r"\b(go|make|sh|bash)\b", word) or "`" in word for word in words):
        raise ValueError("unsupported RUN command in a Go build file: " + " ".join(words))
    return env, words


def build_arguments(words):
    tags, packages, output = "", [], ""
    while words:
        word = words.pop(0)
        flag, separator, value = word.partition("=")
        if flag in VALUE_FLAGS:
            value = value if separator else words.pop(0)
            tags = value if flag == "-tags" else tags
            output = value if flag == "-o" else output
        elif word.startswith("./"):
            packages.append(word)
        elif word != "-trimpath":
            raise ValueError("unsupported go build argument: " + word)
    if not packages:
        raise ValueError("go build names no package")
    return tags, packages, output


def module_directories(env, tags, packages, test=False):
    command = ["go", "list", "-deps", *(["-test"] if test else []), "-tags", tags,
               "-f", "{{if not .Standard}}{{.Dir}}{{end}}", *packages]
    settings = {"GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "1", "GOFLAGS": "-mod=readonly", "GOWORK": "off"}
    try:
        result = subprocess.run(
            command, cwd=ROOT, env={**os.environ, **settings, **env},
            capture_output=True, text=True)
    except FileNotFoundError as error:
        raise AssertionError("go is not on PATH; this test needs the go.mod toolchain") from error
    if result.returncode:
        raise AssertionError(f"go list failed with exit {result.returncode}: {result.stderr.strip()}")
    found = {pathlib.Path(line).resolve() for line in result.stdout.splitlines() if line}
    listed = {path.relative_to(ROOT).as_posix() for path in found if path.is_relative_to(ROOT)}
    for package in packages:
        base = os.path.normpath(package.removesuffix("/..."))
        if not any(path == base or package.endswith("/...") and path.startswith(base + "/") for path in listed):
            raise AssertionError(f"go list did not list {package}")
    return sorted(listed)


def covered(path, sources):
    return any(path == source or path.startswith(source + "/") for source in sources)


def filter_gaps(workflow, output, needed):
    patterns = re.search(rf"(?m)^\s*(\S+)\) {output}=true ;;$", workflow).group(1).split("|")
    files = [path + "/probe.go" if (ROOT / path).is_dir() else path for path in needed]
    return [path for path in sorted(files) if not any(fnmatch.fnmatchcase(path, pattern) for pattern in patterns)]


def wrong_builder(containerfile, builder):
    if containerfile == "queryembed.Containerfile":
        recipe = json.loads((ROOT / "internal/embedding/recipes/vi-v2-query.json").read_text())
        wanted = recipe["language"].removeprefix("go ")
    else:
        wanted = re.search(r"(?m)^go (\S+)$", (ROOT / "go.mod").read_text()).group(1)
    return None if builder == wanted else wanted
