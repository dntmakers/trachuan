import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

sys.path.append(str(pathlib.Path(__file__).resolve().parents[1] / "github"))

from embedding_registry import checkout_registry


ROOT = pathlib.Path(__file__).resolve().parents[2]
TEST_BUNDLE = ROOT / "apps/queryembed/internal/bundle/testdata"


def server_go(root):
    module = (root / "go.mod").read_text()
    line = re.search(r"(?m)^toolchain go(\S+)$", module) or re.search(r"(?m)^go (\S+)$", module)
    return line.group(1)


def query_language(root):
    return checkout_registry(root).service.query.language


def check(image, kind):
    if kind == "server":
        check_server(image)
    elif kind == "queryembed":
        check_queryembed(image)


def check_server(image):
    wanted = server_go(ROOT)
    with tempfile.TemporaryDirectory() as directory:
        binary = os.path.join(directory, "server")
        container = output("docker", "create", "--entrypoint", "/unused", image).strip()
        try:
            output("docker", "cp", container + ":/app/server", binary)
        finally:
            output("docker", "rm", "--volumes", container)
        reported = output("go", "version", binary, cwd=directory, env={**os.environ, "GOTOOLCHAIN": "local"})
    if reported != f"{binary}: go{wanted}\n":
        raise ValueError(f"server binary must be built with go{wanted}, go version printed {reported!r}")
    print(f"server: built with go{wanted}")


def check_queryembed(image):
    wanted = query_language(ROOT)
    printed = output("docker", "run", "--rm", "--network", "none", "--volume", f"{TEST_BUNDLE}:/models:ro", image,
                     "--model-dir", "/models", "--ort-lib", "/opt/native/libonnxruntime.so", "--describe-recipe")
    description = json.loads(printed)
    recipe = description.get("recipe") if isinstance(description, dict) else None
    reported = recipe.get("language") if isinstance(recipe, dict) else None
    if reported != wanted:
        raise ValueError(f"queryembed must report {wanted!r}, reported {reported!r}")
    print(f"queryembed: reports {wanted}")


def output(*command, **options):
    return subprocess.run(command, check=True, stdout=subprocess.PIPE, text=True, **options).stdout
