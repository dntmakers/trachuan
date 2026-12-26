# Embedding services on the MacBook

Start the query and document embedders for [corpus runs](corpus-local.md) and
frameworks builds. Both use the model bundle in `EMBEDDER_MODEL_DIR`. For
development, run each `make` target below in its own terminal.

## Query embedder

`make queryembed-run` builds the query service with the Go version pinned to its
recipe (`GOTOOLCHAIN`), whatever `go` is on PATH. A service started another way
with a different Go version reports a different recipe hash, and build and
search refuse it.

## Document embedder

`make docembed-run` uses the development default, Python 3.14.11. Do not use it
for a release build.

## Release builds

Stop any service on 127.0.0.1:8091 and 8092, then start both with the runtimes
of the [writer pair](../design/embedding-runtime-builds.md#writer-script). The
interpreter must be the writer pair's Python, now 3.14.10:

```sh
make queryembed-native
make writer-services-run DOCEMBED_PYTHON="$(pyenv root)/versions/3.14.10/bin/python"
```

Build only after the script prints `proven:`. It keeps running in that terminal;
Ctrl-C stops both services. A `refused:` line names the reason and leaves
neither service running. A first run may download Python packages, Go modules
and the writer pair's Go toolchain, and the 900 second limit to become ready
includes that time.

The script ignores `uv.toml` files. Give a private package index through
`UV_DEFAULT_INDEX` or `UV_INDEX`, with `UV_INDEX_<name>_USERNAME` and
`UV_INDEX_<name>_PASSWORD` for its credentials.

Do not end the script with `kill -9`, which leaves the services and a
`trachuan-writer-*` build directory in `$TMPDIR`. To recover, find the services,
including one that is still loading and does not listen yet:

```sh
ps -axo pid,pgid,command | grep -E 'trachuan_docembed|queryembed'
lsof -nP -iTCP:8091 -iTCP:8092 -sTCP:LISTEN
```

Check that each process is yours, stop its whole group with
`kill -TERM -- -<pgid>`, then delete the build directory.

## Model bundle

In `apps/docembed`, run:

```sh
uv run python scripts/make_bundle.py <dir> \
  --model AITeamVN/Vietnamese_Embedding_v2 \
  --revision 18b44161e041bf1d3a333ab5144b5b7b93f914d2
```

It writes the INT8 query model `onnx/model_int8.onnx` from `onnx/model.onnx`
(about 12 seconds and 9.5 GB peak memory) before the manifest.
