# Control frameworks: build

A frameworks release is built on the MacBook by one offline command,
`corpus frameworks build <rel>`, not by the Temporal stages of
[pipeline](pipeline.md) and not in the workshop database. The kind is small (a
few thousand controls) and its inputs are local files. The decision is in
[ADR 0016](../adr/0016-control-frameworks-corpus.md); the corpus kind is in
[control frameworks](frameworks.md); every file and database here is licensed
material and stays in the places of
[licensed material](frameworks-access.md#licensed-material-and-where-it-may-be).

## OCR provenance

Parse 7 adds required `text_source` to each per-edition `catalogs.jsonl` row in
ordered keys `code`, `version`, `text_source`, `nodes`. Use
`ocr_agent_corrected` for a selected and admitted corrected reading, `ocr` for
Vision or a blocked OCR edition, and the selected source representation for
other editions. At load, require one catalog per release edition and compare its
provenance to the sealed selection and OCR gate, or the selected source role and
format for other editions. Reject a mismatch before loading. Write that value on
the selected `source_file` row. Readers keep the older catalog shapes for their
own parse recipes.

The build applies the [release schema](frameworks.md#data-model) regardless of
the input text sources. Its `source_file.text_source` constraint admits
corrected readings, and it stores
[mapping evidence provenance](frameworks-links.md#mapping-evidence-provenance).
Bind the version and DDL digest in the build recipe and the version in the
release row. Refuse a mismatch before signing. Synthetic acceptance builds,
signs, restores and reads a release with corrected provenance.

## Steps

| Step       | Reads                     | Writes                                                                           |
| ---------- | ------------------------- | -------------------------------------------------------------------------------- |
| `snapshot` | inputs below              | a frozen copy of every input, hash-verified                                      |
| `parse`    | snapshot                  | controls per version (JSON Lines)                                                |
| `relate`   | snapshot, parse           | admitted edges and classified evidence (JSON Lines), reviewed link outcomes      |
| `chunk`    | parse                     | body chunks and public-field records (JSON Lines)                                |
| `embed`    | chunk                     | vectors (float32, the law artifact format) and token counts                      |
| `build`    | snapshot through `embed`  | release database and dump, gaps, build manifest, downstream identity and changes |
| `evaluate` | build, frozen predecessor | `report.json`, independently verified downstream files                           |

**Inputs.** `snapshot` copies into the run, and hashes, everything later steps
consume: the registry, the source files of the versions in the release (through
the hash-checking reader), our paraphrased titles, the
[OCR selection and verified evidence](frameworks-ocr-freeze.md#capture-and-replay),
[OCR parser approvals](frameworks-ocr-approvals.md#snapshot-and-rollout), the
golden cases with their review file, the public floors
(`sources/frameworks-floors.yaml`) and the private floors
([evaluation](frameworks-evaluation.md)) and the gap kind table. It also freezes
the [admitted edge inputs](frameworks-links.md#public-edge-inputs),
[reviewed law inputs](frameworks-links.md#reviewed-control-to-law-entries) and
[downstream predecessor](frameworks-downstream.md#build-signing-and-command).
Later steps and retries read only those frozen inputs and their derived
artifacts.

Add one `--law-release '<cc>/<rel>=<dir>'` to `corpus frameworks build <rel>`
for each country whose `sources/<cc>-knowledge.yaml` has a `control_law_link`.
Select a concrete signed law release for each country. Initially only `vn` is
supported. Refuse a missing or extra selection, duplicate country, unsupported
country or release, or mismatch between the selection and the verified input. An
empty set requires no signed law input. Use the same prepared directories as
[review](frameworks-links.md#reviewed-control-to-law-entries).

Under the run lock, apply the
[signed input verifier and restore](signed-release-inputs.md#restore-a-law-input)
and write the [snapshot manifest](#snapshot-manifest). `relate` derives its law
basis and evidence only from the frozen inputs.

The versions in a release are the registry versions that name a parser. Our
titles are one CSV, `FRAMEWORKS_SOURCE_DIR/trachuan/titles.csv` (`code`,
`version`, `citation`, `title`), outside Git like the waivers. A control of a
`free` version without a row takes the publisher's title as ours, since that
text is public. A control of a `licensed` version without a row has no title and
records a `title_missing` gap; its public-field record then carries citation and
kind only.

**Parse** applies the
[OCR gate](frameworks-ocr-freeze.md#parse-gate-and-gap-propagation) where
enabled, then runs the admitted parsers. Parse errors, a control-count mismatch,
an invalid or duplicate citation and an invalid lineage fail the step.

See [licensed parsers](frameworks-parsers.md) for selection, extraction and
title rules, and [parser profiles](frameworks-parser-profiles.md) for edition
boundaries and citation rules.

**Relate** derives the public key set, classifies evidence and writes all three
edge kinds under [framework links](frameworks-links.md). Same-edition links use
the exact edition. For cross-edition direct sources, a target resolves through
registry codes and aliases. Its version token, without a `v`, `Rev` or
`Revision` prefix, names the registered version equal to it, else the registered
version that is its major number (`Rev 5.2.0` names `r5`, `v8.0` names `v8`). A
valid named key with a missing catalog or citation stays unresolved. Count
malformed public mapping keys and missing registry codes as `mapping_dropped`.
Count only admitted public inputs and keep private evidence rejections out of
public gaps. Reviewed law links use exact identities and record validation
outcomes separately.

**Chunk** applies the law split rule (size limits and cut points) to each
control body as one unit. That rule is extracted from the law chunk package into
one exported function both callers use; it is not copied. The extraction is its
own pull request, reviewed by the owner of the law chunk package, with a test
that law chunk output is byte-identical before and after and a test that the law
chunk recipe hash is unchanged, and merged only after the law corpus release in
progress at the time is signed. Until then the frameworks chunk step is written
against that function's intended signature, so nothing else waits. The legal
parts of [chunk](chunk.md) do not apply: no provision tree, node kinds,
minimum-length omission or cross-provision deduplication. A body chunk's context
prefix is framework, version, citation path and our title, never
`title_original`. Every control also gets exactly one public-field record
(citation, kind, our title), never cut.

Record schemas, named in each manifest and versioned with its recipe:

- `controls/1`: `code`, `version`, `citation`, `citation_norm`, `kind`, `parent`
  (citation or null), `ordinal`, `status`, `title` (ours), `title_original`,
  `body`, `notes[]`, `tables[]`, `supersedes`, `amends`.
- `edges/1`, `edges/2` and `edges/3`: edge records. Choose the closed decoder
  from the sealed artifact recipe. See the
  [relate recipe and provenance rules](frameworks-links.md#mapping-evidence-provenance).
- `chunks/1`: `index` (`body` or `public`), `document_key`, `ordinal`,
  `citation`, `chunk_index`, `context_prefix`, `content`.

Embedding uses the law artifact unchanged, one per document key: per framework
version, the body index has `document_key` `fw:<code>:<version>` and the
public-field index `fwp:<code>:<version>`, with `ordinal` strictly increasing
over that version's chunks in control order, then chunk order. `chunks/1` maps
each ordinal back to its control. The `embed` step directory holds one law
artifact per document key and a manifest listing them.

**Embed** reuses the law embedding client and artifact format with the law dense
recipe, through the document embedder ([embedder](embedder.md)).

**Databases.** The build and evaluation databases are `frameworks_<rel>` and
`frameworks_<rel>_eval` on the MacBook's PostgreSQL. Every step that touches
them holds a PostgreSQL advisory lock keyed by the database name for its whole
duration, so two runs with different work directories cannot touch the same
database. Each database carries an ownership marker as its PostgreSQL comment
(`COMMENT ON DATABASE`: the work directory's real path, `<rel>` and the run id),
outside the schema; the dump uses the law dump's `--no-comments` option, so the
marker is in neither the dump nor the ordered export; a step drops and recreates
a database only when the marker names this work directory and `<rel>`, and stops
otherwise.

**Build** recreates `frameworks_<rel>`, applies the release schema, loads
versions, seals them ([data model](frameworks.md#data-model)), loads controls,
text, chunks, vectors, lexical postings (the law [lexical](lexical.md)
encoding), edges, evidence and gaps, creates indexes, calibrates the abstention
threshold ([evaluation](frameworks-evaluation.md#the-measured-recipe)), writes
the `release` row, then dumps the database. The dump in the build directory is
the release.

**Evaluate** verifies the dump's hash, restores it into a freshly recreated
`frameworks_<rel>_eval`, checks the restore completed, runs on that copy only,
and writes the report the release manifest names. It never evaluates the build
database.

## Artifacts and provenance

Each step writes `FRAMEWORKS_WORK_DIR/<rel>/<step>/` on a local disk of the
MacBook, outside every sync folder: its outputs and a `manifest.json` with the
step's recipe (name, version, parameters), the SHA-256 of each input (snapshot
files or earlier manifests) and of each output. JSON Lines rows are serialized
canonically in a total order per schema: `controls/1` by (code, version order,
`citation_norm`) and edge records by the
[typed edge key](frameworks-links.md#kinds-and-identity), `chunks/1` by
(`document_key`, `ordinal`).

The `release` row inside the dump records the recipes and input hashes of
`snapshot` through `embed`. The build manifest (dump SHA-256 and size, build
recipe) and the evaluation report live beside the dump as immutable sidecars,
and the [signed manifest](frameworks.md#release-and-deployment) binds them, so
nothing written after the dump is recorded inside it.

**Determinism.** `snapshot`, `parse`, `relate` and `chunk` outputs are
byte-identical for the same inputs and recipes. `embed` vectors are too, as the
document embedder is deterministic per input. `build` reproduces the database
contents (compared by an ordered export), not the dump's bytes, which carry
`built_at`; the released identity is the exact dump that was evaluated.
`evaluate` reproduces its metrics, not its timings.

## Snapshot manifest

[Snapshot manifest](frameworks-snapshot.md) owns snapshot 4's keys, including
the law and predecessor inputs.

## Runs, resume and failure

The command refuses a `FRAMEWORKS_SOURCE_DIR` or `FRAMEWORKS_WORK_DIR` whose
real path lies under a third-party sync folder. The
[shared output rule](frameworks-ocr-output.md) governs whether errors may be
printed. The refused prefixes include `~/Library/Mobile Documents/` (iCloud
Drive), `~/Library/CloudStorage/` (Dropbox, Google Drive, OneDrive and other
File Provider services), `~/Dropbox/`, `~/Google Drive/`, `~/OneDrive` and its
variants, and `~/Desktop/` and `~/Documents/` (synced when iCloud Desktop and
Documents is on). The prefixes are a first guard; the command also refuses a
path under any sync root the installed clients report (the `path` entries of
`~/.dropbox/info.json`) and a path with an ancestor directory holding a
`.dropbox` marker, which covers sync roots on external drives. The real path is
resolved from the value as given, symlinks before any `..`, and the check
applies to every directory the command reads or writes (source, work, `<rel>`,
step and temporary directories), each checked when first used; all reads and
writes then go through the checked real path, never the original value.

One command runs per `<rel>`: it holds an exclusive lock file
`FRAMEWORKS_WORK_DIR/<rel>/.lock` for the whole run. `<rel>` is a real directory
owned by the user with mode 0700, never a link, and `.lock` a regular 0600 file
opened without following links. Under the lock it first removes leftover
`.tmp-*` directories in that `<rel>` directory. A step writes into
`FRAMEWORKS_WORK_DIR/<rel>/.tmp-<step>-<run id>` on the same filesystem, syncs
its files and the directory, then renames it to `<step>`. A step directory is
therefore whole or absent, and never modified afterwards.

A rerun validates and skips each existing step directory. It checks its
manifest, output hashes and recorded inputs against the sealed recipes. Older
artifacts remain readable for resume validation. Build and evaluation require
amended snapshot 4 and [schema 2](frameworks.md#data-model). Follow the
[signing rollout](frameworks-release.md#signing-workflow) for older unsigned
runs. For other step failures, remove the failed directory and every later one,
or start a new `<rel>`. A step that fails before publication leaves only its
temporary directory, removed on the next run.

Once `snapshot` exists, verify each frozen law manifest and bundle through the
shared verifier and check the hashes of the frozen inputs. A retry may omit
`--law-release` and use those inputs. If supplied, the full set of selections
and the verified manifest and bundle bytes must match the frozen inputs. A
re-signing under the same law `rel` changes the manifest digest. A retry uses
the frozen projection without restoring or fetching again. To select a different
binding, start a new frameworks `rel` or rebuild from `snapshot` under the
existing step removal rule.

A run is ordinary or a local retrieval 4 trial. Under the lock, before
`snapshot`, the run records its mode in the `<rel>` directory, and every later
step, retry and resume must name the same mode; a mismatch in either direction
is refused at every step, so trial inputs never become a signable build. A trial
snapshot also binds the mode record as a hashed input, so a changed record
cannot convert frozen trial inputs; ordinary snapshot bytes are unchanged. The
mode record is published like a step directory. Before `snapshot` is sealed the
`<rel>` directory holds only the lock, the mode record and staged files, which a
retry removes, so no trial state reaches an ordinary run. State without a mode
record from an older binary is accepted only for an ordinary resume of a sealed,
verified retrieval 2 build; any other unmarked state is refused and needs a new
`<rel>`. Release-row export takes the existing lock without creating it and
checks only sealed state, never a live tool or signature: an absent or ordinary
mode record, snapshot files matching the snapshot manifest with no mode binding,
the row's `parse_input_hash` recomputed from that manifest, and the ordinary
retrieval recipe version. It changes nothing under the work root.

A run reads each manifest (the snapshot's and each step's) once and keeps it for
the whole run. Every file a step consumes is checked against that manifest and
handed over as the checked bytes. A tool that must open a path itself
(`pg_restore`) gets the checked file, and the run checks its SHA-256 again after
the tool exits and fails on any difference. This guards against accidental
change and stale files within a locked run; a hostile process running as the
same user is out of scope, since it could equally change the binary.

Temporary files of every process go under `FRAMEWORKS_WORK_DIR` (`TMPDIR` is set
there). The command disables core dumps for itself and its children and sets the
process umask to `0077` before any work, so private files and directories are
created `0600` and `0700` whatever the caller's umask.

## Gaps and signing

There is no gap acceptance. Steps record gaps; `build` writes them as
`quality_gap` rows. The first component of `detail` is the count. `evaluate`
sums that component. Every kind is in one table, with its class
([results](frameworks-results.md#diagnostics-and-counts)) and whether it blocks
signing; a kind not in the table fails `build`. Changing the table is a recipe
change.

| Kind                                                         | Class    | Blocks                                     |
| ------------------------------------------------------------ | -------- | ------------------------------------------ |
| `mapping_unresolved`                                         | `public` | no                                         |
| `mapping_dropped`                                            | `public` | no                                         |
| `knowledge_stale`                                            | `public` | no                                         |
| `title_missing`                                              | `public` | yes for a `licensed` version, no otherwise |
| `ocr_blocked`                                                | `text`   | yes                                        |
| `ocr_flagged`                                                | `text`   | no                                         |
| `text_incomplete`                                            | `text`   | no                                         |
| `chunk_omission`                                             | `text`   | no                                         |
| `embedding_input_too_long`, `embedding_input_bytes_exceeded` | `text`   | no                                         |

`report.json` names the release id, the dump SHA-256, the build manifest
SHA-256, the recipe hashes of `snapshot` through `embed`, of `build` and of
`evaluate` and, from the second release on, the previous signed report
(`previous: {rel, report_sha256}`) with a `previous_diff` of every gating
comparison. It carries `quality_pass`, true only when: the evaluated copy came
from that dump; no blocking gap exists; the retrieval recipe status is
`measured`; the invariant suite and downstream comparison passed; the
golden-case floors, once set, are met; and from the second release every gating
comparison against the previous report passed. The uploader and signing workflow
refuse a frameworks release unless `quality_pass` is true, the dump, build
manifest and report hashes match the files, the report's release id and its
`snapshot` through `embed` recipes equal the release row's, its `build` and
`evaluate` recipes equal those in the build and evaluation manifests. The
uploader also requires the previous report to be the active frameworks
release's; the signing workflow requires a signed frameworks release or none, so
retries and rollbacks can be signed, and the host decides activation
([release](frameworks-release.md)). They read no workshop state.
