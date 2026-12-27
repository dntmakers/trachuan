# Embedding runtime builds

Which language version each image, CI job, default build and release build uses
under [runtime upgrades](embedding-runtime-upgrades.md). The toolchain
selection, its tests, the image check and the
[writer script](../../scripts/writer_services.py) are implemented. Choosing the
writer pair for a release build is not. The
[registry](embedding-recipe-files.md#registry) selects both pairs. The
Containerfile, the `Makefile` and CI keep literal versions, and one test refuses
a literal that differs from the selected pair's report.

## Toolchain selection

| Consumer                                                                             | Go version                           |
| ------------------------------------------------------------------------------------ | ------------------------------------ |
| `deploy/images/queryembed.Containerfile` builder tag                                 | `language` of `service_pair`'s query |
| The `queryembed` job in `.github/workflows/ci.yml`                                   | `language` of `service_pair`'s query |
| `QUERYEMBED_GO_VERSION` in `Makefile` (`queryembed-run` and `queryembed-test-ort`)   | `language` of `service_pair`'s query |
| Every other image, CI job and default build, [`corpus`](#the-corpus-binary) included | `toolchain` line of `go.mod`         |
| The query service of a release build                                                 | `language` of `writer_pair`'s query  |

- Until the writer advances, `go.mod` holds `go 1.27.3` as the minimum and
  `toolchain go1.27.5` as the
  [suggested toolchain](https://go.dev/doc/toolchain). The writer change raises
  the minimum to 1.27.5. Verify that both versions build the same source.
- `QUERYEMBED_GO_VERSION` and the `queryembed` job's `GOTOOLCHAIN` are literals.
  `internal/embedding/recipe_test.go:TestQueryToolchain_MatchesRecipe` resolves
  `service_pair` to its query report and requires its `language` in the
  `Makefile`, `ci.yml` and the `queryembed.Containerfile` tag. The same test
  requires the `toolchain` version in `.tool-versions` and the
  `server.Containerfile` tag. A job that only passes `go-version-file: go.mod`
  to `actions/setup-go` gets the
  [`toolchain` version](https://github.com/actions/setup-go/blob/v7.0.0/README.md).
- The official Go image sets
  [`GOTOOLCHAIN=local`](https://github.com/docker-library/golang/blob/master/Dockerfile-linux.template),
  so `go.mod` does not switch the compiler inside an image. Each Containerfile
  pins `tag@sha256`, and the digest decides the content: a wrong digest or a
  later `ENV GOTOOLCHAIN` changes the compiler while the tag still reads right.
  Only the built image proves its Go version.
- One script checks the built images. It runs queryembed with
  [`--describe-recipe`](query-model-distribution.md#host-staging-and-selection)
  on a public test manifest and requires the service pair's `language`. It
  copies the server binary out and requires
  [`go version <file>`](https://pkg.go.dev/cmd/go#hdr-Print_Go_version) to
  report the `toolchain` version. No recipe names the server's Go version, but
  the security patch this upgrade ships depends on it.
- `images.yml` runs the script before pushing, so a difference or a missing
  report means nothing is pushed or signed. `ci.yml` builds the affected image
  and runs the script when `queryembed.Containerfile`, `server.Containerfile`,
  `go.mod`, the registry, its reader, the script, the public test manifest, the
  native build script or `ci.yml` itself changes, and on every push to `main`,
  so an error appears before the tag. The host still checks the complete live
  report after start.

In the [bridge](embedding-runtime-upgrades.md#release-order) the service pair is
the reference, so queryembed stays on Go 1.27.3 while the server is built with
Go 1.27.5. Image A moves queryembed to Go 1.27.5 by changing `service_pair` and
the builder tag, digest and literals in one commit.

### The `corpus` binary

`corpus` is a default build in every use, release builds included. The
frameworks build step records the Go version that compiled it in
`lexical_runtime` ([runtime.go](../../internal/frameworks/build/runtime.go)).

- The value is independent of `writer_pair`. No check compares it with a dense
  pair.
- It enters the recipe and hash of the frameworks build step, and the signed
  manifest binds both. The Go version of a default build is therefore not free
  of recipe effects: raising the `toolchain` line gives the next frameworks
  build a new `lexical_runtime` value and build step hash and changes nothing in
  the dense recipe.
- Another Go version refuses to resume a sealed build step. Run every step of a
  release with one Go version. A toolchain change in between costs a fresh build
  ID. Never rewrite the recorded value.
- The `toolchain` line is a minimum: a newer installed Go
  [compiles with itself](https://go.dev/doc/toolchain). Do not upgrade Go on the
  build machine during a release build.
- The historical reader of the ranking proof
  ([proof_historical_build.go](../../internal/frameworks/build/proof_historical_build.go))
  accepts any valid recorded Go version, so older releases stay readable.

## Release builds and trials

Every build that writes a release directory uses `writer_pair`: ordinary runs,
`--trial-retrieval-4` and
[ranking proof](frameworks-ranking-proof.md#restore-and-replay) builds. A local
trial may not select another pair, even a listed one or a member of the same
class. No flag, variable or file offers the choice. A document or query service
that reports another pair fails the step before it writes a row. To try a new
runtime in a release, advance `writer_pair` in the
[release order](embedding-runtime-upgrades.md#release-order).

A recorded trial built with another listed pair stays readable for offline
verification and as private evidence for the runtime patch proof. The ranking
proof refuses it. Never resume or rebuild it under that pair. The
[equivalence replays](embedding-runtime-upgrades.md#proof-before-admission) are
measurements and write no release.

## Writer script

One script starts the document and query services of a release build. It takes
both versions from `writer_pair` in the same reviewed checkout and has no pair
argument. `make queryembed-run` follows the service pair and may not stand in
for it.

- **Query.** Set `GOTOOLCHAIN=go<version>` for that process only, with a private
  `GOTMPDIR` that the script deletes after stopping both services, so `go run`
  leaves no build directory.
- **Document.** Require the absolute path of a Python interpreter. First run
  `uv sync --no-python-downloads --python <path> --frozen --no-install-project --no-build --group document`,
  then `uv run` with `--no-sync` and `PYTHONPATH` set to the checkout's
  `apps/docembed/src`. The project is never installed, so no build backend or
  source distribution runs, which `uv.lock` would not pin. `uv run` alone cannot
  skip the project in uv 0.14.0. Both use a separate
  [UV_PROJECT_ENVIRONMENT](https://docs.astral.sh/uv/concepts/projects/config/#project-environment-path)
  per checkout and exact version. uv accepts an
  [executable path](https://docs.astral.sh/uv/concepts/python-versions/) as a
  request. A version request is not enough: on the MacBook
  `uv python find 3.14.10` finds nothing although pyenv holds that version,
  because downloads are manual and the search path offers only the default. Keep
  Python 3.14.11 as that default.
- **Proof.** Trust only the report of the running service. Read `/v1/recipe`
  from both, recompute each hash and require the complete reports to equal the
  writer pair's. The interpreter path, its name, `--version` output and
  `GOTOOLCHAIN` prove nothing.
- **Owner.** A report counts only if every process listening on its port belongs
  to the process group that the script started for that service. The script
  needs `lsof` and `ps` for this and refuses to start without them; a failing or
  stalled tool is a refusal.
- **Environment.** Each service gets the operator's environment without the
  variables that can change its code, packages, interpreter or toolchain:
  `UV_*`, `PYTHON*`, `PYTORCH_*`, `GO*`, `CGO_*`, `PKG_CONFIG*`, `DYLD_*`,
  `LD_*`, the virtual environment and Conda markers, the C compiler selectors
  and header and library paths. Cache, index, TLS, timeout and Go module proxy
  settings from [uv](https://docs.astral.sh/uv/reference/environment/) and
  [Go](https://pkg.go.dev/cmd/go#hdr-Environment_variables) stay, as do proxy
  variables. The query service builds with `GOENV=off`, `GOWORK=off`,
  `CGO_ENABLED=1` and `CGO_LDFLAGS` naming only the checkout's native libraries,
  so settings saved with `go env -w` do not apply. The document service runs uv
  with [`--no-config`](https://docs.astral.sh/uv/concepts/configuration-files/),
  so no `uv.toml` applies. The script itself runs isolated
  ([`python -I`](https://docs.python.org/3.14/using/cmdline.html#cmdoption-I))
  and restarts itself that way, so an inherited `PYTHONPATH` cannot replace the
  registry reader.
- **Signals.** After SIGINT, SIGTERM, SIGHUP or SIGQUIT the script starts
  nothing more, stops what it started and exits 128 plus the signal number.

The script refuses a missing or relative path, a path that is not an executable
file, a Python without `os.waitid` (older than 3.13 on macOS), a port that
already answers, an unavailable Go version, a service that does not become ready
and any difference in either report. On a refusal it stops both services it
started, exits nonzero and starts no build step. It never falls back to
`.python-version`, another interpreter, another Go version or a download of
Python. Advance both writer selections together.
