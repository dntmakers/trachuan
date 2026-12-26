# Embedding services on the MacBook

Start the query and document embedders for [corpus runs](corpus-local.md) and
frameworks builds. Each runs in its own terminal and uses the model bundle in
`EMBEDDER_MODEL_DIR`.

## Query embedder

`make queryembed-run` builds the query service with the Go version pinned to its
recipe (`GOTOOLCHAIN`), whatever `go` is on PATH. A service started another way
with a different Go version reports a different recipe hash, and build and
search refuse it.

## Document embedder

`make docembed-run` uses the development default, Python 3.14.11. Do not use it
for a release build. The embed stage accepts only the runtime of the writer pair
in the [registry](../design/embedding-recipe-files.md#registry), now Python
3.14.10, and refuses another one only after the earlier stages have run.

For a release build, start the writer runtime from its own environment. This
leaves `apps/docembed/.venv` alone. `<model dir>` is the absolute path of the
bundle:

```sh
cd apps/docembed
UV_PROJECT_ENVIRONMENT="$HOME/.local/share/trachuan/docembed-3.14.10" \
  uv run --no-python-downloads \
  --python "$(pyenv root)/versions/3.14.10/bin/python" \
  --frozen --group document \
  python -m trachuan_docembed --model-dir "<model dir>"
```

Before the build, check that `curl -s http://127.0.0.1:8092/v1/recipe` reports
`"language": "python 3.14.10"`.

## Model bundle

In `apps/docembed`, run:

```sh
uv run python scripts/make_bundle.py <dir> \
  --model AITeamVN/Vietnamese_Embedding_v2 \
  --revision 18b44161e041bf1d3a333ab5144b5b7b93f914d2
```

It writes the INT8 query model `onnx/model_int8.onnx` from `onnx/model.onnx`
(about 12 seconds and 9.5 GB peak memory) before the manifest.
