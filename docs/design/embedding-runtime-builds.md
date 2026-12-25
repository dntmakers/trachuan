# Embedding runtime builds

Which language version each image, CI job, default build and release build uses
under [runtime upgrades](embedding-runtime-upgrades.md). Not implemented yet.
The [registry](embedding-recipe-files.md#registry) selects both pairs, so no
version below is a second hand-kept pin.

## Toolchain selection

| Consumer                                                                           | Go version                           |
| ---------------------------------------------------------------------------------- | ------------------------------------ |
| `deploy/images/queryembed.Containerfile` builder tag                               | `language` of `service_pair`'s query |
| The `queryembed` job in `.github/workflows/ci.yml`                                 | `language` of `service_pair`'s query |
| `QUERYEMBED_GO_VERSION` in `Makefile` (`queryembed-run` and `queryembed-test-ort`) | `language` of `service_pair`'s query |
| Every other image, CI job and default build                                        | `toolchain` line of `go.mod`         |
| The query service of a release build                                               | `language` of `writer_pair`'s query  |

- Until the writer advances, `go.mod` holds `go 1.27.3` as the minimum and
  `toolchain go1.27.5` as the
  [suggested toolchain](https://go.dev/doc/toolchain). The writer change raises
  the minimum to 1.27.5. Verify that both versions build the same source.
- Read the service version from the registry in the CI job and the `Makefile`,
  which take it from the `go` line today, and set `GOTOOLCHAIN=go<version>`.
  Never take it from either `go.mod` line. A job that only passes
  `go-version-file: go.mod` to `actions/setup-go` gets the
  [`toolchain` version](https://github.com/actions/setup-go/blob/v7.0.0/README.md).
- The official Go image sets
  [`GOTOOLCHAIN=local`](https://github.com/docker-library/golang/blob/master/Dockerfile-linux.template),
  so the builder tag alone decides an image's Go version. CI refuses a
  `queryembed.Containerfile` tag that differs from the service pair and a
  `server.Containerfile` tag that differs from the `toolchain` line.
- Before pushing, `images.yml` runs the built queryembed image with
  [`--describe-recipe`](query-model-distribution.md#host-staging-and-selection)
  on a public test manifest. Its reported `language` must equal the service
  pair's. A difference or no report fails the job, so nothing is pushed or
  signed. The host still checks the complete live report after start.

In the [bridge](embedding-runtime-upgrades.md#release-order) the service pair is
the reference, so queryembed stays on Go 1.27.3 while the server is built with
Go 1.27.5. Image A moves queryembed to Go 1.27.5 by changing `service_pair` and
the builder tag in one commit.

## Release builds and trials

Every build that writes a release directory uses `writer_pair`: ordinary runs,
`--trial-retrieval-4` and
[ranking proof](frameworks-ranking-proof.md#restore-and-replay) builds. A local
trial may not select another pair, even a listed one or a member of the same
class. No flag, variable or file offers the choice. A document or query service
that reports another pair fails the step before it writes a row. To try a new
runtime in a release, advance `writer_pair` in the
[release order](embedding-runtime-upgrades.md#release-order).

A recorded trial built with another listed pair stays readable for verification
and exact replay. Never resume or rebuild it under that pair. The
[equivalence replays](embedding-runtime-upgrades.md#proof-before-admission) are
measurements and write no release.

## Writer script

One script starts the document and query services of a release build. It takes
both versions from `writer_pair` in the same reviewed checkout and has no pair
argument. `make queryembed-run` follows the service pair and may not stand in
for it.

- **Query.** Set `GOTOOLCHAIN=go<version>` for that process only.
- **Document.** Require the absolute path of a Python interpreter and run
  `uv run --no-python-downloads --python <path> --frozen --group document` with
  a separate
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

The script refuses a missing or relative path, a path that is not an executable
file, a port that already answers, an unavailable Go version, a service that
does not become ready and any difference in either report. On a refusal it stops
both services it started, exits nonzero and starts no build step. It never falls
back to `.python-version`, another interpreter, another Go version or a download
of Python. Advance both writer selections together.
