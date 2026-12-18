# Index construction

Index construction implements ADRs [0009](../adr/0009-dense-embedding-recipe.md)
and [0010](../adr/0010-retrieval-evaluation-for-agents.md). The sequence is
`chunk`, `embed`, `build`, `eval` after ingest. The contracts are
[chunk](chunk.md), [embedding](embedder.md), [corpus schema](corpus-schema.md),
[lexical encoding](lexical.md), [retrieval recipe](retrieval-recipe.md) and
[evaluation](evaluation.md). Limits have one home in [budgets](budgets.md).

The [build producer](../../apps/corpus/internal/stage/build/recipe.go) selects
the current recipes over document/provision identities. Build loads
[taxonomy inputs](taxonomy.md#inputs) and admitted
[classification sets](classification-publish.md#build-and-match). A build is
local evidence; publication follows [corpus release](corpus-release.md).

## Build stage

`apps/corpus/internal/stage/build/` separates `build.go`, `inventory.go`,
`normalize.go`, `load.go`, `database.go`, `dump.go`, `resolve.go`. Reusable
schema lives in `internal/corpusdb`, retrieval in `internal/retrieval` and
evaluation in `apps/corpus/internal/evaluation`. The stage uses the existing
`Stage` interface; `Rows` does not create workshop vector or corpus tables.

Plan one item keyed `<country>/<rel>`. Refuse planning while any predecessor
item is pending or failed. Gap items are allowed for diagnostic builds and
remain visible; release still requires acceptance. Read one consistent workshop
snapshot to produce the upstream inventory defined in
[scope adoption](scope-adoption.md#inventory): every predecessor item through
`embed`, expected keys, the source-list hash and gaps. Gap acceptance is a
release gate, not a build input, so it is never hashed. `Process` recomputes the
input hash from the inventory and pinned map and fails with non-retryable
`inventory_changed` when it differs from the planned input hash. Do not hash
workshop sequence IDs, mutable paths or generation numbers.

For inventory diagnostics, derive `identity_inventory_hash` from the identity
projection in [scope adoption](scope-adoption.md#inventory). This hash does not
bind the identity map or gate planning. [Evaluation](evaluation-fixtures.md)
owns map production, review and per-case identity validation. Recipe freezing
follows the [pipeline snapshot](pipeline.md#shape); ingest can finish before
index recipes are appended. The reviewed map is input data, not a recipe.

Freeze the evaluation civil date from the first eight digits of `rel`, parsed as
a real calendar date; an invalid date is a configuration failure. The same date
feeds calibration and eval, including retries after midnight.

Build input hash is
`stage.RecipeHash("build-input",label,country,rel, source_manifest_hash,decimal_schema_version,identity_map_sha256)`,
label per inventory version. The final input hash wraps it as
`stage.RecipeHash("build-input","4",inner_hash,development_cases_sha256)`; the
development case bytes also enter the build recipe beside the legacy cases,
because calibration reads both. Pin the reviewed map bytes at planning and
verify their SHA-256 before use. Changing the map changes build input and
invalidates dependent evaluation, without changing a frozen build recipe. Never
read changed map bytes under the planned input hash. Verify all referenced
artifact hashes and safe paths before decoding payloads; check byte sizes where
declared, and before decoding stat each artifact file against the per-file cap
in [budgets](budgets.md#indexing); a file above it fails the item. Artifacts are
immutable, content addressed and written by our own stages, so a file growing
between the size check and the read is outside the threat model; the manifest
hash still guards the bytes decoded. Never use the workshop's latest row for a
document outside this inventory.

The [recipe producer](../../apps/corpus/internal/stage/build/recipe.go) owns the
fixed JSON fields and hashes them with
`stage.RecipeHash("build",version,recipe_json)`. It selects the version for the
schema and classification choice; the
[compatibility reader](../../apps/corpus/internal/stage/build/recipe_compatibility.go)
verifies supported historical records. No identity map hash is a recipe field.
The calibration policy is fixed before build; its numeric threshold is recorded
in the final retrieval recipe. Source-list status codes come from the run
snapshot. Changing any of these requires a new run recipe, not modification of a
frozen run. The date is run-specific input derived from `rel`, not a value read
inside `Recipe(Snapshot)`. Keep fixture bytes and runtime reports pinned by
their recipe hashes; never read a newly edited fixture under an old frozen hash.

## Inclusion and losses

- Include one metadata document per final active member with a done fetch. Class
  and source follow [scope adoption](scope-adoption.md#loading). Include
  expired, suspended, not-yet and unknown statuses so historical retrieval can
  work. Include no-tree documents as metadata with coverage gaps; they have no
  provisions or chunks. Keep all valid extracted provisions even when their
  chunks were omitted or rejected.
- Exclude `withdrawn`, `scope_removed`, `source_replaced` and fetch-gap
  documents from searchable documents. Preserve keys and gap details in
  `coverage_gap`; do not carry stale text from a previous run, except a pinned
  document under [pinned documents](pinned-documents.md). English renditions
  never enter the expected set. References to excluded documents remain
  unresolved.
- Insert only chunks with a matching successful vector and verified input hash.
  Require `chunk count = embedded count + rejected count` before exclusions.
  Require inserted chunk count equals inserted dense vector count, with one
  sparse vector per inserted chunk. No zero-vector placeholder. A document with
  all vectors rejected is `embedding_gap`; one with no emitted chunks is
  `no_chunks`; `no_tree` takes precedence; otherwise `indexed`.
- Project every upstream gap and every chunk omission into coverage metadata.
  Unknown relation endpoints remain in `relation`, including edges whose source
  is excluded. Do not discard a fact merely because the target lacks text.

An extract source gap leaves a metadata-only `no_tree` document. Invalid
ancestry is such a gap: retain the raw artifact for diagnosis, not invalid
provision rows. A chunk source gap leaves valid provisions with `no_chunks`. A
missing done embed artifact is not a vector rejection; preserve its stage gap
and classify the document `embedding_gap`. Reconciliation counts name these
unavailable artifacts separately from per-chunk rejections.

This favors honest coverage over inflated searchable counts. Reports list
excluded keys, missing citation numbers and rejected ordinals. Nothing from the
workshop is deleted when a corpus excludes it.

## Database lifecycle

Final name is `corpus_<cc>_<rel>` using the existing two-lowercase-letter
country and `[0-9]{8}(_[0-9]{1,2})?` release grammar. Temporary name is
`corpus_tmp_<cc>_<first-24-hex-of-build-input-hash>`. Quote identifiers through
pgx identifier handling; never use shell interpolation. The full input/recipe
hashes and run key form a database comment ownership marker. A prefix collision
with a different full marker fails; never adopt it.

The current `pipeline` role lacks CREATEDB. Owner approval (2026-11-28): a local
`corpus_builder` login with CREATEDB, NOSUPERUSER, NOCREATEROLE, owning only
build databases, and no auth/workshop privileges. The worker retains its
separate `pipeline` connection for workshop rows. PostgreSQL CREATEDB is not
name-scoped; therefore keep this credential local and enforce name/ownership
guards in the builder. Local bootstrap provisions a template database with
`vector` and `ltree`; build clones it, never needs superuser to install them. Do
not widen `pipeline` or reuse host activation credentials. Every `corpus`
command makes `CORPUS_BUILDER_DATABASE_URL` canonical when it loads its
configuration, and every builder connection, law or frameworks, parses it
through that one contract, as
[frameworks build](frameworks-build.md#runs-resume-and-failure) states.

Every database mutation (create, load, dump, restore, rename) runs under a
session advisory lock keyed by country and rel on the builder's maintenance
connection. `Process` and `EnsureDatabase` each take it for their own duration
and re-validate database state under it; no lock spans two calls, and a lost
connection releases the lock and fails the operation. Check run generation
before expensive work and before publication. A stale attempt may leave an
orphan database but cannot commit its run item. A retry adopts a valid existing
build artifact first. Without an artifact, recreate only a temporary database
bearing this exact ownership marker and no foreign connections. Only sessions
that belong to a role count (`usesysid` is set): an autovacuum worker has none,
the builder role may not stop it, and PostgreSQL ends it itself when the
database is dropped. The builder cannot see another role's `backend_type`, so
that column is not the test. A mismatched final database is an error, never an
automatic drop.

Populate template tables, normalize, copy rows in stable order, train BM25 in
two streaming passes, build HNSW with `maintenance_work_mem` 2 GiB and
`max_parallel_maintenance_workers=4`, ANALYZE, and validate counts and
constraints. The HNSW graph must fit in `maintenance_work_mem`: for
vn/20261112_2 (221,114 chunks) it needs about 1.05 GB, and at 512 MiB the build
spilled to disk after 111,431 tuples and took 663 s. At 2 GiB it took 249 s
serial and 57 s with four workers; with fewer free workers PostgreSQL builds
with what it can launch, down to the 249 s serial build. Every build draws new
HNSW levels at random, so ANN results hold only for the evaluated index. Use a
transaction-local staging table for chunks until sparse encoding is ready; final
NOT NULL constraints must never require dummy vectors or a weakened shared
schema. Calibrate the provisional threshold using the shared evaluation helper
on this temporary database as specified in [evaluation](calibration.md). The
helper takes explicit recipes and does not require a published release row.
Insert the final release row with that threshold; then prohibit further writes.
Dump before renaming, using subprocess arguments, not a shell:
`pg_dump -Fc -Z zstd:1 --no-owner --no-privileges --no-comments --dbname <temporary-db>`;
the corpus schema carries no comments, and dropping them keeps extension
comments, which a nonsuperuser cannot restore, out of the dump. zstd level 1
replaced the default gzip: for vn/20261112_2 it dumped in 10 s instead of 121 s,
at 1,290 MB instead of 1,343 MB. Database identity never comes from a request
body or a dump's embedded name.

## Build artifact and resolve

Publish `corpus.dump`, `build.json`, `inputs.json`, `calibration.json`,
`validity-review.json` and `MANIFEST.sha256` through the existing immutable
artifact writer. `inputs.json` is the upstream inventory. `build.json` fields:
`version`, `country`, `rel`, `database_name`, `schema_version`,
`build_input_hash`, `build_recipe_hash`, `source_manifest_hash`,
`identity_inventory_hash`, `identity_map_sha256`, `development_cases_sha256`,
all four recipes, `lexical_stats`, `taxonomy_version`, `counts` per table and
exclusion reason, `dump:{sha256,bytes,format:"custom"}`, `postgres_version`,
`pgvector_version`, `ltree_version`, `pg_dump_version`, `worker_version`,
`built_at`, `durations_ms`, `relation_bytes`, `index_bytes`. No credentials,
file system paths, user questions or host signatures. `durations_ms` contains
`total`, `plan`, `prepare`, `load`, `load_documents`, `load_chunks`,
`load_lexical`, `load_relations`, `load_validity`, `indexes`, `analyze`,
`calibrate`, `metrics`, `dump` and `dump_hash`.

`calibration.json` holds the reproducible scores and selected threshold, linked
to fixture hashes. It uses case IDs only, not question text. The dump and build
record must agree on every release field. Dump byte identity, not a later
re-dump, is the future upload candidate. Restore can rebuild ANN index pages, so
eval records and measures the restored database too.

`Resolve` verifies the entire artifact, then calls the exported idempotent
`EnsureDatabase`, which ensures the final database exists: if absent, create the
owned temporary database from `corpus_template` (extensions already installed),
list the dump's table of contents with `pg_restore -l`, drop its `EXTENSION`
entries, refuse any other extension, function or event trigger entry, restore
the rest as `corpus_builder` with
`pg_restore --no-owner --no-privileges --exit-on-error --use-list`, validate
release fields and counts, disconnect builder sessions, and rename it. The eval
stage and `corpus eval` reach it through `EnsureForRun`, which looks up the
run's committed done build artifact and calls `EnsureDatabase` with it.
`EnsureDatabase` itself takes a verified artifact, not a run row, because
`Resolve` runs before the item and its artifact row commit; so a database lost
after evaluation returns through `corpus eval` without rerunning the run.
Integration tests prove dump and restore under a nonsuperuser builder role whose
template is provisioned the same way. After a fresh build, the same resolve path
renames the already validated temporary database. If final exists, require its
ownership marker, release hashes and counts to match. If a crash left no marker
after restore, only the owned temporary database may be recreated. Never rewrite
a final database to repair a mismatch.

No SQL transaction spans CREATE DATABASE, restore or rename. Artifact
publication precedes workshop commit, so recovery after a lost workshop or
database can adopt the dump without re-embedding. `Resolve` returns run gaps
only after this idempotent database step. Check cancellation during copy, index
creation, dump and restore; heartbeats continue throughout. Failed
infrastructure leaves the item failed, not an owner-acceptable data gap.

## Release order and evidence

Update the shared normalizer and schema readers, reuse compatible chunk and
embed artifacts, then build and evaluate with the revised map and validity
contracts. Frozen recipes and published databases stay immutable; use a new run
when an included recipe changes. Retain old artifacts for rollback. Reprocessing
uses the existing budgets and services; measure its time, disk and new coverage
before release.

The implemented stages share schema, lexical encoding, retrieval and calibration
contracts. Required checks include manifest corruption, lost local DB, restored
workshop, crash before/after rename, stale generation, hostile names, missing
endpoints, all-vector-rejected documents, absent taxonomy inputs and counts.

The owner approved the local CREATEDB role and the proposed resource ceilings on
2026-11-28. Accept the baseline's explicit short-text and duplicate-citation
losses, and family collapse remaining off until alignment is evidenced, with the
design. Source-date boundary verification and the host ltree allowlist remain
release blockers, not silent implementation choices. [Deployment](deployment.md)
owns host policy; [taxonomy](taxonomy.md) owns classification, and
[evaluation](evaluation.md) owns cohort and tuning gates. External command
behavior is not verified in this network-disabled design; the primary checks the
pinned tools against
[pg_dump](https://www.postgresql.org/docs/current/app-pgdump.html),
[pg_restore](https://www.postgresql.org/docs/current/app-pgrestore.html) and
[CREATE ROLE](https://www.postgresql.org/docs/current/sql-createrole.html).
