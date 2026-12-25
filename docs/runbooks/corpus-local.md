# Local corpus operations

## Start the local services

Local development runs natively, without containers: the MacBook and the host
are both arm64. Install `brew install postgresql@18 pgvector temporal` once.
`make services-up` starts PostgreSQL 18 on `127.0.0.1:25433` with its data in
`~/.local/share/trachuan-pg18` (initialized on first start with the `trachuan`
superuser), creates the `pipeline` and `corpus_builder` roles, the `workshop`
database and the `corpus_template` database with `vector` and `ltree`, and
starts the Temporal development server on `127.0.0.1:27233` (UI
`http://127.0.0.1:28233`) with its state in a SQLite file under
`~/.local/share/trachuan-temporal` and the `corpus` namespace at 30-day
retention. Every step is idempotent. `.env` must hold `POSTGRES_PASSWORD`,
`PIPELINE_PASSWORD` and `BUILDER_PASSWORD` (see `.env.example`).
`make services-down` stops both and keeps their data. Point `CORPUS_PG_DUMP` and
`CORPUS_PG_RESTORE` at `/opt/homebrew/opt/postgresql@18/bin`.

## Run a release

Checkpoints need `pg_dump` 18 or newer (`brew install postgresql@18`).

Always run the worker from a dedicated checkout pinned to the commit used to
build its binary: `git worktree add --detach <path> <commit>`. Never run the
worker from the main checkout, which the coordinator pulls during releases. In a
separate terminal, start the built binary with `corpus worker` from the pinned
checkout.

Every path in the worker's environment is absolute (`CORPUS_ARTIFACTS`,
`CORPUS_CHECKPOINT_DIR`, `CORPUS_DATABASE_DISK_PATH`, `CORPUS_FILE_CACHE`,
`CORPUS_OCR_STORE`, `CORPUS_PHAPDIEN_PACKAGE`, the `pg_dump` and `pg_restore`
paths): a relative path resolves against the pinned checkout, where `work/` does
not exist. Check them before `corpus start`:

```sh
env | grep '^CORPUS_' | grep -v URL | grep -v '=/'
```

prints nothing when all are absolute.

Install Poppler with `brew install poppler` for `corpus ocr check`, frameworks
OCR preparation, snapshot capture and PDF parsing. Check the
[current version](../../internal/pdftext/exec.go) with `pdftoppm -v`. The worker
reads stored OCR text. Set `CORPUS_OCR_STORE` to the OCR store directory for the
`corpus ocr` commands and for a worker that should read checked OCR text.
Replace `DATA_CHECKOUT` below with the absolute checkout path that holds those
retained inputs, independently of the pinned worker checkout.

```sh
set -a; . ./.env; set +a
DATA_CHECKOUT=/absolute/path/to/data-checkout
export CORPUS_DATABASE_URL="postgres://pipeline:${PIPELINE_PASSWORD}@127.0.0.1:25433/workshop"
export CORPUS_ARTIFACTS="$DATA_CHECKOUT/work/artifacts"
export CORPUS_CHECKPOINT_DIR="$DATA_CHECKOUT/work/checkpoints"
export CORPUS_PG_DUMP=/opt/homebrew/opt/postgresql@18/bin/pg_dump
export CORPUS_PG_RESTORE=/opt/homebrew/opt/postgresql@18/bin/pg_restore
export CORPUS_BUILDER_DATABASE_URL="postgres://corpus_builder:${BUILDER_PASSWORD}@127.0.0.1:25433/postgres"
export CORPUS_DATABASE_DISK_PATH="$DATA_CHECKOUT/work"
export CORPUS_PHAPDIEN_PACKAGE="$DATA_CHECKOUT/work/phapdien/BoPhapDienDienTu.zip"
export CORPUS_OCR_STORE="$DATA_CHECKOUT/work/ocr"
export CORPUS_FILE_CACHE="$DATA_CHECKOUT/work/cache/vn"
go run ./apps/corpus/cmd/corpus migrate
go run ./apps/corpus/cmd/corpus start vn 20261109 --until relate --no-previous-report --no-classification-set
go run ./apps/corpus/cmd/corpus status vn 20261109
```

The builder URL carries its own non-empty password. While
`CORPUS_BUILDER_DATABASE_URL` is set, every `corpus` command refuses, before any
work, a URL without one and a shell that sets any `PG*` variable other than
`PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE` and `PGSSLMODE`, such
as `PGPASSFILE` or `PGSERVICE`
([frameworks build](../design/frameworks-build.md)); unset them first.

`work/cache/vn` holds Vietnam source files (`files/`), OCR text (`ocr/`) and old
database dumps (`dumps/`). The legacy archive in `trachuan-vn` uses
`<country>/{files,ocr,dumps}` and `manifests/<country>.json` for sizes and MD5.
Use the project owner account to back up Vietnam files only.

```sh
gcloud storage rsync -r work/cache/vn gs://trachuan-source-cache/vn
```

Never pass `--delete-unmatched-destination-objects` towards the bucket. For the
[Singapore cache](../design/sg-cache.md), start from SSO. Do not restore the
legacy SG archive into the data checkout or sync the new cache to that archive.
Keep the Vietnam settings above unchanged.

Creating a run takes exactly one of `--previous-report <report.json>` and
`--no-previous-report`, and exactly one of `--classification-set SHA256` and
`--no-classification-set`. A run started with `--no-previous-report` is compared
with nothing and cannot publish. A run meant for release follows
[release a corpus](release-restore.md#release-a-corpus). Restart the worker on
code that has these flags before the first such start. Later starts of the same
run do not repeat the flag.

The worker refuses to start unless `CORPUS_OCR_STORE` and `CORPUS_FILE_CACHE`
name existing directories; without them a run silently loses checked OCR text
and cached source files.

Fetch the Pháp điển package with `scripts/phapdien-fetch.sh` once; the worker
reads `taxonomy/` and refuses to start when the package is missing or its hash
differs from `taxonomy/mapping.yaml`.

Apply workshop migrations with `go run ./apps/corpus/cmd/corpus migrate` after
pulling new code and before restarting the worker; a missing table fails stage
commits with `relation "chunk" does not exist`. Start `make queryembed-run` and
`make docembed-run` in separate terminals before extending a paused run.
`make queryembed-run` builds the query service with the Go version pinned to its
recipe (`GOTOOLCHAIN`), whatever `go` is on PATH; a service started another way
with a different Go version reports a different recipe hash and build and search
refuse it. Both use the model bundle in `EMBEDDER_MODEL_DIR`. Provision it with
`uv run python scripts/make_bundle.py <dir> --model AITeamVN/Vietnamese_Embedding_v2 --revision 18b44161e041bf1d3a333ab5144b5b7b93f914d2`
in `apps/docembed`; it writes the INT8 query model `onnx/model_int8.onnx` from
`onnx/model.onnx` (about 12 seconds and 9.5 GB peak memory) before the manifest.
Set `CORPUS_EVAL_FIXTURES` to an adjudicated fixture directory before starting a
run when the embedded inventory does not match it. For a run paused by an older
worker before the index stages were registered, set the fixture directory before
extending the run. Restart the worker with the same settings and extend the run:

```sh
go run ./apps/corpus/cmd/corpus start vn 20261109
go run ./apps/corpus/cmd/corpus status vn 20261109
go run ./apps/corpus/cmd/corpus eval vn 20261109 --out work/eval
```

Add `--previous <report.json>` to compare a previous report or
`--require-floors` to return exit status 2 when a floor fails or is unavailable.
`corpus eval` is a diagnostic: its report cannot publish, except on the older
path for `vn/20261118_2`.

`corpus cancel`, `corpus gaps`, `corpus accept-gaps --kind <kind> --note <text>`
and `corpus export-history` take the same country and release. Run every command
from the repository root: `start` reads `sources/<cc>.yaml` there and artifacts
default to `work/artifacts`.

Run `corpus corrections check vn <rel>` against the release corpus database and
require it to pass before merging a corrections PR. The command uses
`CORPUS_BUILDER_DATABASE_URL` and reads `sources/vn-corrections.yaml` from the
current checkout. The build pins the parsed entries at planning. Review
`validity-review.json` in the build artifact for unresolved validity and
proposed corrections before accepting the release.

## Replay the Singapore cache offline

Use two absolute directories of sanitized local HTML snapshots. Keep the same
filename for a page across snapshots. Use printable ASCII names up to 200 bytes
without a leading dot or backslash. Use regular `.html` files in a flat
directory without links or other entries. Resolve symlinks in directory paths
first. Use a private temporary directory with space for both snapshots. See
[trial limits](../design/budgets.md#pipeline).

```sh
go run ./apps/corpus/cmd/corpus sg-cache replay \
  --before /absolute/path/to/a --after /absolute/path/to/b --workers 4
```

The command creates temporary trial stores and leaves the source directories
alone. It needs no database, cloud account or network access. Check
`offline:true`. Compare `cold_a` with `warm_a` and `incremental_b` with
`clean_b`. Each pair must have equal content digests. Expect zero source reads
in the warm phase. Inventory and verification read local files outside the phase
timers. Read counts and bytes cover source reads and explicit cache reads for
materialization. They exclude the scans and internal checks during `Put`. The
timers include those internal checks. See
[measurement rules](../design/sg-collection.md#samples-and-acceptance) for live
trials. This command cannot publish or populate the production cache.

## Repair embedding cache pointers

If embed logs show `artifact missing or verification failed` after old bundles
are removed, run `corpus embed-index` between runs with the workshop database
and artifact root used by the worker. It checks retained embedding bundles for
the current recipe and repairs cache entries for which a verified copy exists.
It does not fetch documents, call the embedder or change a release. A key
without any verified copy remains a miss if requested again. Do not clear
`embed_row` or skip artifact verification to turn a miss into a hit.

## Source settings and pauses

The secondary source defaults to
`CORPUS_CHINHPHU_URL=https://vanban.chinhphu.vn` and
`CORPUS_CHINHPHU_FILE_URL=https://datafiles.chinhphu.vn`. Its request rate and
concurrency default to 1, set by `CORPUS_CHINHPHU_RPS` and
`CORPUS_CHINHPHU_IN_FLIGHT`. `CORPUS_CHINHPHU_LOOPBACK_HTTP=true` permits
127.0.0.1 HTTP endpoints for tests and proofs only.

`corpus status <cc> <rel>` lists paused sources and their reasons. A pause
survives worker restarts and blocks the run. After resolving the cause and
ensuring no workflow is open, clear the pause on an unreleased run:

```sh
corpus source-resume <cc> <rel> --source <name> --note <reason>
corpus start <cc> <rel>
```

Resume records the note and prints the previous pause reason. It does not start
work. An already active source needs no change.

## Classification commands

`corpus classify` (dry runs included), `corpus submissions` and `corpus cancel`
need `corpus migrate` applied, absolute disjoint `CORPUS_OCR_STORE` and
`CORPUS_SUBMISSIONS_DIR`, and an absolute `CORPUS_CHECKPOINT_DIR`; otherwise
they stop with
`batch response guard_missing: CORPUS_OCR_STORE must be an absolute path`,
`batch response guard_missing: store roots must be disjoint` or
`batch response guard_missing: the batch response guard catalog is incomplete`.
Dry runs and the plain listing take no workshop lock and write nothing.
`batch response gate_missing` means a store marker exists without the gate
([restore](corpus-batch-contract.md#restore)); `batch response marker_missing`
and `batch response marker_invalid` mean a marker is absent or unsafe under the
gate ([marker repair](corpus-batch-contract.md#marker-repair)).

## Restore from a checkpoint

Stop the corpus worker. Choose a completed checkpoint directory under
`$CORPUS_CHECKPOINT_DIR/<cc>-<rel>/<generation>-<stage>/`, identified by its
`checkpoint.json`. Temporal persistence is not included in the checkpoint.

For a rebuilt workshop that needs a successor release, choose a completed
checkpoint whose `workshop.dump` contains the evaluated or released predecessor
run and its done evidence item, and whose shared `artifacts/` tree contains that
evidence artifact. Do not recover or resume the completed predecessor. Never
fabricate a predecessor run row. If no checkpoint contains the run and verified
evidence, stop the release and treat this as a missing-backup blocker: recover
from an authoritative backup or escalate for a separately reviewed recovery
plan.

Set `CHECKPOINT` to the selected checkpoint directory. Create a fresh `workshop`
database using the local PostgreSQL administration connection, then restore the
selected dump into it:

```sh
createdb workshop
pg_restore --dbname workshop "$CHECKPOINT/workshop.dump"
```

Use the local PostgreSQL connection settings and credentials for both commands.
Then, before any other command, run `corpus migrate`, the batch contract record
command and `corpus submissions --rebuild` as
[restore](corpus-batch-contract.md#restore) describes. The checkpoint does not
hold the OCR store.

Copy the checkpoint's shared `artifacts/` tree back under `CORPUS_ARTIFACTS`,
preserving the stage and artifact directory names:

```sh
mkdir -p "$CORPUS_ARTIFACTS"
cp -R "$CORPUS_CHECKPOINT_DIR/artifacts/." "$CORPUS_ARTIFACTS/"
```

For a completed predecessor restored to support a successor, start the worker
and create the successor with the
[release procedure](release-restore.md#release-a-corpus), adding `--until build`
to its initial `corpus start` command. The build planner runs the same
predecessor resolver used by the evidence stage against the restored run and
evidence artifact. Wait until the successor's build stage is done, then check
`corpus status <cc> <successor rel>` and require
`Run.Snapshot.locked_predecessor.release` and
`Run.Snapshot.locked_predecessor.report_sha256` to match the expected
predecessor release and frozen report. Their presence confirms the resolver
verified the evidence artifact and bindings. Continue that same successor with
the release procedure's `corpus start` command without `--until` only after the
check passes. If resolution fails or the lock is absent or mismatched, stop and
investigate.

For an interrupted, unfinished run that must be resumed, start the worker,
recover the restored run, and resume it:

```sh
corpus recover <cc> <rel> [--terminate]
corpus start <cc> <rel>
```

Use `--terminate` when an open Temporal workflow for that run must be
terminated.

## Query service

Run `make queryembed-native` to install the pinned native libraries, then run
`make queryembed-run` with the bundle at `EMBEDDER_MODEL_DIR` (default
`work/models/vi_v2-bundle`). The service listens on `127.0.0.1:8091`.

The binary accepts `--model-dir DIR`, `--ort-lib FILE`, and `--listen ADDR`. The
first two flags are required; `--listen` defaults to `127.0.0.1:8091`.

## OCR commands

Fresh OCR, the OCR cross-check pass and the guard every `corpus ocr check` opens
are in [local OCR commands](corpus-ocr.md). Recording the batch response gate,
its restore and marker repair are in
[batch response contract](corpus-batch-contract.md).
