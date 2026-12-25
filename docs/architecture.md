# Architecture

What exists in the repository today. The intended shape of the whole system is
in the [system design](design/system.md); contracts live in the
[design notes](design/README.md) and [ADRs](adr/README.md).

## Corpus pipeline (`apps/corpus`)

One Go module, `danny.vn/trachuan`, at the repository root. The pipeline is one
binary, `corpus`, built from `apps/corpus/cmd/corpus`. It runs on the owner's
MacBook against native local services (`deploy/local`)
([runbook](runbooks/corpus-local.md)).

| Package            | Role                                                                                          |
| ------------------ | --------------------------------------------------------------------------------------------- |
| `cli`              | Command groups and dispatch in [`cli.go`](../apps/corpus/internal/cli/cli.go)                 |
| `config`           | Environment settings (`CORPUS_*`), defaults from [budgets](design/budgets.md)                 |
| `run`              | Run lifecycle: start protocol, snapshot, cancel, recover, gap acceptance, publication check   |
| `workflow`         | `BuildRelease` workflow, stage registry, Temporal activity adapters                           |
| `worker`           | Temporal worker wiring                                                                        |
| `stage`            | Stage contract, batch processing, fenced item commit, stage planning and closing              |
| `stage/discover`   | VBPL listings and the expected document set                                                   |
| `stage/expand`     | One-hop relation context and membership evidence                                              |
| `stage/fetch`      | Detail, tree, diagram and attachments into a content-addressed bundle                         |
| `stage/extract`    | Provision tree into provisions with verbatim text                                             |
| `stage/relate`     | Source relations and run-time target resolution                                               |
| `stage/chunk`      | Provision-owned chunks and source spans                                                       |
| `stage/embed`      | Document embeddings                                                                           |
| `stage/build`      | Corpus database, calibration and dump                                                         |
| `stage/eval`       | Evaluation artifacts and quality gaps                                                         |
| `stage/evidence`   | Findings and signed-release evidence inputs                                                   |
| `evaluation`       | Fixtures, calibration, scoring and report caches                                              |
| `artifact`         | Content-addressed artifact store with manifests and lock files                                |
| `checkpoint`       | Stage-boundary workshop dump and artifact copy                                                |
| `vbpl`             | VBPL gateway client (HTTP/1.1, rate and in-flight limits, size limits, bounded tree decoding) |
| `filecache`        | Read-only local attachment cache keyed by document id, name and size                          |
| `sgcache`          | Verified local Singapore objects by store and SHA-256                                         |
| `sgreplay`         | Offline comparison of two local snapshots                                                     |
| `sso/admission`    | Exclusive collection session, request pacing and persistent pauses                            |
| `sso/ledger`       | Workshop request reservations and actual byte charges                                         |
| `sso/attempt`      | One admitted transfer and its durable outcome                                                 |
| `sso/transport`    | One HTTPS request to the exact SSO host with address, redirect and size checks                |
| `sso/sanitize`     | Removes hidden fields, tokens and marked scripts from a fetched page before storage           |
| `sso/fixture`      | Ordered fixture capture with its budget, outcomes and manifest                                |
| `source`           | Country source lists (`sources/<cc>.yaml`)                                                    |
| `store`, `migrate` | sqlc data layer and goose migrations for the workshop database                                |
| `fault`            | Crash points compiled only with the `faultinject` build tag                                   |

The [default registry](../apps/corpus/internal/workflow/registry.go) follows the
[pipeline stage order](design/pipeline.md#stages). Decided runs become
`evaluated` after `evidence`; legacy runs without that decision finish after
`eval`.

## Server (`apps/server`)

The server command serves authenticated MCP tools and the session-based web API
from the active corpus release. Google login discovers its provider at startup.
The server shares account limits and retrieval caches between both transports,
and purges expired login transactions, deleted accounts, closed reports and
report export snapshots hourly. It holds an auth pool and lazily opens read-only
corpus pools through its release resolver. The query client checks each
release's query recipe and shares a vector cache across releases. Search,
document and read caches follow the active release. See the
[local runbook](runbooks/server-local.md).

The `oauth` package serves authorization server and protected resource metadata
under `/.well-known/`, and `/oauth/authorize`, `/oauth/consent/{handle}`,
`/oauth/token`, `/oauth/register` and `/oauth/revoke`. OAuth and login endpoints
share an IP limit. MCP accepts OAuth access tokens and personal tokens.
Signed-in accounts list and revoke grants through `/api/v1/me/grants`. OAuth
retention runs every ten minutes. The OAuth protocol helpers start from aboutme
`oauthsrv` at commit `1b1ece3d`.

The `reports` package validates and admits structured corpus issue reports. The
`reportsapi` package serves the session-based submission, listing and withdrawal
routes. The admin CLI triages and exports reports.

## Embedding services

| App               | Role                                                                                              |
| ----------------- | ------------------------------------------------------------------------------------------------- |
| `apps/queryembed` | Go query embedding service with verified local model bundle and native ONNX Runtime and tokenizer |
| `apps/docembed`   | Python document embedding service using PyTorch MPS on the MacBook                                |

## Shared retrieval (`internal/retrieval`)

The engine serves retrieval recipes 2, 3 and 4 over one corpus release database
(new builds write recipe 4, which restores diacritics before search;
[search without diacritics](design/unaccented-queries.md)): `Search` ranks and
shapes evidence, `Present` turns a response into compact or full results with
document entries and relation pointers, and `Read` reads handles in batches with
fixed parts and `next` tokens ([search results](design/mcp-results.md)).
Presentation limits are constants in `limits.go`, outside the recipe hash.

## Local services

Native PostgreSQL 18 with pgvector (`workshop` and `corpus_template`) and the
Temporal development server (Temporal CLI 1.10.0, server 1.32.2) with SQLite
persistence, started in order by `make services-up`.

## Tests

`make test` (unit tests and the heavy-slot queue test), `make test-integration`
(PostgreSQL and a shared Temporal dev server per package, about 5 s),
`make test-proof` (crash, restart and checkpoint recovery proofs, about 29 s),
`make pre-push` (static checks). CI runs them in
[its workflow](../.github/workflows/ci.yml). Markdown-only pull requests skip Go
jobs except for design and runbook changes, as specified in
[testing](../instructions/testing.md).
