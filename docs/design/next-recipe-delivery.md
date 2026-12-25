# Next recipe delivery

Proposed slices for one law image/corpus pair. Owning notes define behavior;
this file defines exclusive ownership, dependencies, rollout and checks. No
implementation or passing result is claimed.

## Shared release order

Start from the
[activated embedding pair](embedding-runtime-upgrades.md#release-order). Keep
that pair fixed throughout this delivery.

Let `B` be the signed image sequence of the first bridge containing every new
reader and probe producer below, with pair recovery already enabled under
[corpus release changes](corpus-release-changes.md#implementation-and-release-order).
Record its exact commit, sequence and green CI before setting the floor.

1. Ship `B` as an ordinary image. Readers accept old and new contracts,
   including chunk artifact 2, independent inheritance gate records and
   report-5/retrieval-5 pairing. Writers retain old recipes, labels and exact
   key sets. New probe invocation and writer paths remain dormant. Legacy probe
   responses stay exact.
2. Ship a separate ordinary floor-setting release, still with old writers and
   probes before commit. Confirm stored `release_floor >= B`, its result and
   `deploy_release_floor` from the MacBook. Prove interrupted recovery before
   and after installation and before the floor commit under
   [release floor](release-floor.md#contract-rollout).
3. Only a later enabling release checks that confirmed floor, then requires the
   [version-2 capability probe](recipe-compatibility-probe.md) and permits new
   writers for new runs. All eligible recovery targets, including `B`, provide
   that probe. No missing-probe fallback is allowed after enablement.
4. Run relate, chunk, embed, build, eval, evidence, signing, then pair
   activation in that order. Complete local measurement and staged gates before
   signing. Bind the immutable corpus descriptor in the later image's tagged
   commit and pass exact-commit CI. The pair cannot raise the floor, migrate
   auth or rotate trust; smoke the unchanged active frameworks corpus too.
5. Verify image, law pointer, resolver recipes and results off-host. Preserve
   the old signed bundle, database and model. Authorized rollback follows
   [paired recovery](paired-activation-recovery.md), including re-signing and
   new sequences when required.

The target is chunk 3, lexical 2, retrieval 5, `document-number/3`, relate
`vn-targets/6`, independent inheritance admission and truthful calibration
status. The corpus schema, dense recipe and inheritance matcher stay the same. A
failed table measurement blocks this combined candidate; changing scope needs a
revised reviewed delivery note.

## Exclusive implementation ownership

Each touched file has one owner. Whole-directory rows exclude the narrower paths
assigned to another row. Tests stay with their subject except shared integration
tests, which belong to integration. Unlisted paths require a brief update before
an author edits them. These are slice owners, not Git owners.

| Owner               | Owned files                                                                                                                                                                                                                                                                                                                                                    |
| ------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Number              | `internal/retrieval/numbers*.go`, `apps/corpus/internal/stage/build/normalize*.go`, `apps/corpus/internal/stage/{discover,fetch,membership}/` number-rule changes and tests                                                                                                                                                                                    |
| Table               | `apps/corpus/internal/stage/chunk/` except `recipe*.go`; `apps/corpus/internal/stage/embed/`; `internal/retrieval/lexical/`; `internal/retrieval/sparse_postings*.go`; `apps/corpus/internal/stage/build/lexical*.go`                                                                                                                                          |
| Inheritance         | `apps/corpus/internal/stage/build/inheritance*.go`, `taxonomy_input*.go`, `taxonomy_load*.go`, `taxonomy_validate*.go` in that build directory; `apps/corpus/internal/taxonomy/inheritance*.go`; `apps/corpus/internal/stage/eval/inheritance*.go`; synthetic fixtures under `apps/corpus/internal/taxonomy/testdata/inheritance/`                             |
| Relation            | `apps/corpus/internal/stage/relate/`, including recipe hashing and scoped/final target resolution                                                                                                                                                                                                                                                              |
| Calibration         | `apps/corpus/internal/evaluation/calibrat*.go` and their unit fixtures                                                                                                                                                                                                                                                                                         |
| Integration backend | Remaining touched files in `internal/retrieval/`, `apps/corpus/internal/stage/{build,eval}/` and `apps/corpus/internal/evaluation/`; `apps/corpus/internal/stage/chunk/recipe*.go`; `apps/server/internal/releasecheck/`; `apps/server/internal/app/release_check*.go`; shared wiring in `apps/corpus/internal/{worker,config,cli}/` and server resolver tests |
| Integration devops  | Changed signing readers/tests under `deploy/github/`, probe consumers/callers/tests under `deploy/host/updater/`, `deploy/host/deploy-policy.json` and `internal/releaseverify/deploy-policy.json`                                                                                                                                                             |

The first five owners implement bounded algorithms and reader support with
production writers disabled. Relation takes Number's versioned normalizer as a
dependency; Table takes that interface for metadata but does not edit shared
recipe files. Integration is one coordinated slice with separate backend and
devops briefs to preserve lane boundaries. Integration backend starts after all
five algorithm interfaces and checks pass. Integration devops then consumes its
fixed probe and report contracts; it owns no backend file. Complete both halves
and cross-language contract tests before `B` ships. Only integration changes
`build/recipe.go`, `build/process.go`, `build/record.go`, shared recipe
factories, probe advertisement, report emission and production writer selection.

## Number whitespace

Decision: collapse inner Unicode whitespace, preserving one space away from
separators. [Normalization](normalization.md) and
[data](data.md#official-number-normalization-proposed-extension) own the rule.

- Slice: Number implements old/new functions and number-dependent discovery and
  source identity bindings. Integration wires chunk 3, retrieval 5 and frozen
  run dispatch without changing the old function's semantics.
- Rollout: readers and dormant implementations in `B`; new matching and
  `number_norm` writes after the floor, then the paired corpus.
- Checks: ASCII spaces, tabs, non-breaking spaces, separator padding,
  idempotence, display lookup, leading zeros, significant single spaces and
  retained-recipe lookup. New equal-number candidates retain date/issuer and
  ambiguity guards; never merge keys or rewrite signed dumps.

## Neutral tables in lexical search

Decision: omit proven neutral table spans from lexical input, retaining dense
input and readable text. [Lexical](lexical.md#neutral-table-input) owns
acceptance; [chunk](chunk.md#recipe-3-lexical-projection) owns provenance and
artifact 2.

- Slice: Table implements exclusions, lexical training/encoding and embed
  admission for chunk artifacts 1 and 2. It owns `embed/embed.go`, shared
  decoder admission and cache tests. Integration alone wires factories and the
  trusted diagnostic all-content configuration; that build cannot publish as
  this target.
- Rollout: v1/v2 chunk and embed readers precede the v2 writer in `B`; chunk 3
  and lexical 2 writers enable only after the floor and local acceptance.
- Checks: exact mapping, missing/malformed provenance, mixed and table-only
  chunks, prefix suppression, nested/layout tables, unchanged reads and dense
  input, zero-token statistics and SQL/postings parity. Prove metadata changes
  preserve `InputSHA256(prefix,content)`, `dense/1`, token counts and reused
  vector bytes, while prefix/content changes miss the cache. Publish a new embed
  artifact bound to the new chunk manifest without rewriting the old binding.

## Consolidation inheritance

Decision: keep the matcher, implement independent reference admission.
[Taxonomy](taxonomy.md#evaluation-gate) owns its frozen input and floors. The
current seed-agreement gate does not satisfy that contract.

- Slice: Inheritance loads and validates frozen `taxonomy-inheritance.json`,
  scores candidates against independent labels and makes insertion depend on
  that result. It updates gate verification and staged eval propagation.
  Integration binds the reference hash or empty absence into build identity,
  records `inheritance_admission:"frozen-reference/1"` and gates serialization
  of `reference_sha256`. No paid reference creation belongs to this slice.
- Rollout: readers admit legacy and new records in `B`, emitting old key sets.
  After the floor, new builds use independent admission; missing reference means
  zero inherited rows. Old seed-gated artifacts remain historical contracts.
- Checks: 100 seeded articles with passing seed agreement but no reference still
  insert zero rows; fewer than 100 distinct reference articles, unavailable or
  failed reference rows also insert zero. Pinned-byte changes fail. Cover a
  valid passing reference, mismatched text/codes, denominator preservation,
  input-hash changes and build/eval digest agreement. Keep matcher parity for
  heading normalization, empty headings, numeric anchors, direct edges,
  seed-only inheritance and multi-source unions. Do not lower floors or
  duplicate draws.

## Distinct relation targets

Decision: count distinct non-empty target ids with one resolver for scoped leads
and final emission. [Relations from text](relations-text.md#target-identity)
owns selection and representative spelling.

- Slice: Relation implements and freezes `vn-targets/6` plus the number-version
  binding. Integration owns shared build/evidence integration tests.
- Rollout: frozen old runs keep their rules. New runs proceed through relate,
  chunk, embed, build, eval, evidence, signing and pair activation after the
  floor.
- Checks: repeated id across kinds succeeds; two ids remain ambiguous despite
  membership differences; empty ids give no link; representative choice is
  deterministic. Review newly emitted rows and observed ambiguity/finding
  deltas; preserve issuer/date, incomplete-source and anchor checks.

## Calibration provenance

Decision: status names the actual frozen calibration membership.
[Calibration](calibration.md#label-consistency-and-rollout) owns the rule.

- Slice: Calibration implements selection before draft hashing and result
  consistency. Integration alone wires shared retrieval status validation, build
  finalization and record verification; its devops half owns signing/host
  readers.
- Rollout: both status readers first in `B`, confirmed ordinary floor second,
  truthful writers third in the later enabling release and pair.
- Checks: old-only and combined suites; allowed/unknown labels; draft/final hash
  agreement; status/hash/threshold mismatch rejection for new builds; retry
  reuse; retained historical mismatches. A label-only change preserves scores,
  threshold and citations.

## Shared integration contracts

The [capability probe](recipe-compatibility-probe.md) defines the producer,
consumer, legacy response and post-floor gate. Integration owns its complete
ordinary/pair/recovery call graph, not just the describe serializer. Test exact
lexical-set membership and preservation of old invocations during bridge and
floor-setting recovery.

[Evaluation](evaluation.md#cache-and-report-format) permits report 5 with scorer
`agent-eval/6` and retrieval 4 or 5. Integration backend owns
`evaluation/previous_pairing.go`, current validation and `run.go` report
emission; integration devops owns `deploy/github/corpus_comparison.py` and
signing callers. The
[pairing rules](retrieval-recipe-serialized.md#recipe-5-and-compatible-readers)
name transition checks and invalid triples. Both validators ship in `B` before
recipe-5 reports are written. Membership/rejection and fixture guards stay in
force. No scorer or report version bump is needed.

## Local measurement

The primary runs this on the MacBook after implementation with PostgreSQL and
its matching local query embedder. No paid model or long job runs while
drafting.

Prepare two frozen builds from identical verified source, extract, chunk-3 and
embedding inputs, fixtures, identity map, taxonomy, relations, calibration
policy and evaluation date. Use different release suffixes on the same civil
date. The diagnostic baseline uses lexical 1; the candidate uses lexical 2.
Train statistics independently; never reuse arm caches across lexical/statistics
hashes.

With the normal local corpus environment loaded, set `BASELINE_REL`,
`CANDIDATE_REL` and a fresh absolute `MEASURE_OUT` outside the checkout. From
the repository root run:

```sh
(
  set -eu
  unset HTTPS_PROXY https_proxy HTTP_PROXY http_proxy
  export GOMAXPROCS=4
  go run ./apps/corpus/cmd/corpus eval vn "$BASELINE_REL" \
    --out "$MEASURE_OUT/baseline"
  go run ./apps/corpus/cmd/corpus eval vn "$CANDIDATE_REL" \
    --out "$MEASURE_OUT/candidate" \
    --previous "$MEASURE_OUT/baseline/report.json" --require-floors
)
```

The CLI evaluates development and old product, including controls; it has no
development-only flag. Retain reports, caches, build records and bounded ranks
and lexical occupancy for both named cases. Apply the full
[lexical acceptance rule](lexical.md#neutral-table-input), including net
citation gain and both case improvements; zero exit alone is insufficient. These
reports cannot authorize upload. The target's staged eval must also compare the
complete change with the production report frozen at `corpus start`, without
overrides.

## Verification and open decisions

Run touched Go package tests per round. Before push the primary runs
`make test`, `make test-integration`, `make test-proof` and `make pre-push` on
the MacBook, with proxies unset and one heavy job at a time. For release reader
changes run:

```sh
python3 -m unittest discover -s deploy/github -p '*test.py'
python3 -m unittest discover -s deploy/host/updater -p '*test.py'
```

Format changed Markdown and run `bash scripts/check-lengths.sh`. Before enabling
production, prove old/new compatibility, floor refusal and interrupted ordinary
and paired recovery to the oldest eligible producer using synthetic 2099
corpora. Existing pair proofs remain prerequisites. The primary records evidence
paths and concrete `B` in implementation briefs and the release record.

No owner policy decision is required: quality floors remain unchanged.
Independent review confirmation, local measurement, bridge sequence and
confirmed host floor remain unverified prerequisites; an absent inheritance
reference keeps that layer disabled rather than blocking other layers or
authorizing a paid draw.
