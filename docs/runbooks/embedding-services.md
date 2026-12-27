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
neither service running. Building the Python environment and then starting the
services each have their own 900 second limit. A first run may download Python
packages in the first and Go modules and the writer pair's Go toolchain in the
second.

The script ignores `uv.toml` files, and `--frozen` downloads from the URLs in
`uv.lock`, so `UV_DEFAULT_INDEX` and `UV_INDEX` do not move those downloads to a
mirror. Use uv's experimental
[proxy index](https://docs.astral.sh/uv/concepts/indexes/) instead:

```sh
export UV_PROXY_INDEX='corp=<mirror>/simple'
export UV_PROXY_INDEX_CORP_PROXY_FOR='https://pypi.org/simple'
export UV_PROXY_INDEX_CORP_ARTIFACT_BASE_URL='<mirror>/<files path>'
export UV_INDEX_CORP_USERNAME='<user>' UV_INDEX_CORP_PASSWORD='<password>'
```

The artifact base URL stands for `https://files.pythonhosted.org/packages`, so
the mirror must keep the same paths below it.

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
