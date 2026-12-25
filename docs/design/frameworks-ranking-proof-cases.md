# Framework ranking traces, growth fixtures and owner holdout

Proposed evidence for the [local proof](frameworks-ranking-proof.md). Its
commands, paths, isolation, readers, temporary databases and failure rules apply
throughout. Only the owner may supply or adjudicate the private holdout.

## Command dispatch

Recognize `frameworks proof` at
[process entry](../../apps/corpus/cmd/corpus/main.go) and protect both streams
before parsing any flags, including malformed invocations. Reserve `proof`
before the
[two-argument local gate](../../apps/corpus/internal/cli/frameworks.go).
Untagged builds refuse it. Tagged builds dispatch only through the
[isolated child](frameworks-ocr-output.md#shared-output). Reject malformed calls
there without falling through. Return exit status only. Suppress usage, logs,
child output and metrics. No private values in arguments, Git, test names,
errors or logs.

## Proof databases

Record each intended database, marker and cluster identity in a private atomic
`cleanup/` journal before creation, and sync its directory on every open. Use
`frameworks_proof_<id>_<n>` with a unique integer slot per database. Create and
drop each name under its advisory lock, held from the check through creation and
marking or through the drop. Close engines and pools, then drop owned databases
on success, error, cancellation and callback panic. Verify cluster, owner and
exact marker on every connection and before and after each external tool. On
restart drain outstanding entries under the proof lock before validating stages,
even for an abandoned run via `check`. Reconstruct allowed names and markers
from the proof identity and entry and refuse other targets. Missing databases
clear their entries. Foreign or unmarked databases stay untouched and block
completion. Fail `cleanup` on outstanding work. If closing fails, keep the proof
lock until the process exits.

Connect only through one loopback IP literal or one socket directory, with an
explicit port. Refuse host lists, `hostaddr`, `target_session_attrs`, `service`
and `servicefile` (`binding`). The build's final rename is the only database
rename in the repository, and its names never match proof names. A test enforces
this over every Go, SQL, shell, Makefile and CI or deploy YAML source, reading
Go string literals and literal-only concatenations as compiled and SQL comments
as spaces. It is lexical and catches mistakes; repository authors are trusted.

These checks guard against misconfiguration, concurrent proofs, crashes and
stale journals. The OS user running the proof and the cluster's administrators
are trusted. An external tool such as `pg_restore` opens its own connection, so
an endpoint they retarget during a call is caught only by the check after it,
which fails the run (`binding`).

## Stage commit

A positive record commits a stage; nothing is committed by the absence of a
file. Write and sync every member and `manifest.json` in a temporary directory,
sync it, rename it to the stage name and sync `proof/<id>/`. Then write
`.committed-<stage>` holding the SHA-256 of the stage's `manifest.json`, and
sync the record and the directory. That record is the commit point. A reader
holding the proof lock accepts a stage only when the record is a private regular
file naming that hash, and syncs the record and the directory before using the
stage. A stage directory without a valid record is uncommitted: readers refuse
it, and the next publisher, under the same lock, withdraws it with a checked
sync before publishing. A failure at any step leaves the stage uncommitted and
returns the error.

Freeze bounds every custody member before its first byte with the consuming
reader's own limit, such as the OCR reader's per-artifact limits, and sets a
limit of its own only where no reader has one; a member with neither is refused.

## Trace boundary

Put the trace adapter in package `serve` under `internal/frameworks/serve/` with
the `frameworksproof` build constraint. Only this package can see the unexported
projection, collection and ranking state. Factor shared operations out of
[search](../../internal/frameworks/serve/search.go) where necessary so the
adapter invokes the same operations on the same projected data. Give the proof
runner typed observations without exposing internal structures to callers. No
proof flag, hook, trace buffer or conditional in ordinary serving. Compare
traced results with ordinary `Search` on identical inputs, including errors,
pages, scores, handles, snippets in memory and decisions. Reject disagreement.

Require these checks with the tag's introduction.

- [Pre-push](../../scripts/pre-push.sh) adds `frameworksproof` only to tagged
  lint and vet. Keep it static under the
  [testing rules](../../instructions/testing.md).
- [Make test](../../Makefile) keeps the untagged suite and adds
  `go test -tags frameworksproof -count=1` on the corpus command, CLI,
  `./apps/corpus/internal/proofdb` and `./internal/frameworks/...`, including
  invented trace parity. Build `./apps/corpus/cmd/corpus` with the same tag into
  a temporary directory and remove it on exit. The
  [static CI job](../../.github/workflows/ci.yml) runs `make test`.
- In the integration job with PostgreSQL run
  `make test-frameworks-proof-integration` using the same integration
  environment as `make test-integration` and `go test -count=1` on those
  packages with `-tags integration,frameworksproof`. Use synthetic inputs only.
- `TestServer_ExcludesFrameworksProof` and `TestCorpus_ExcludesFrameworksProof`
  run untagged in `make test` and CI. Inspect `go list -deps -json` on
  `./apps/server/cmd/server` and `./apps/corpus/cmd/corpus` respectively. Fail
  if either selects the proof package or any proof implementation file,
  including the adapter in `serve`. Check the
  [server build](../../deploy/images/server.Containerfile) stays untagged. A
  tagged positive control must find the adapter and proof handler in the corpus
  build. Test malformed `proof` calls in both builds without touching the
  framework registry.

## Request observations

`run` writes `run/trace.jsonl` in request order. Trace every scored request and
each growth probe. Keep diagnostic rows for unverified cases outside the
required gate roster.

- Key requests by release, recipe, case ID, caller, mode and page. For fixtures
  include fixture, order and prefix. Record filters, permitted body and reduced
  versions, path, whole lookup, ordered pins or ranked route, SHA-256 of the
  exact query bytes, query vector reference, public statistics scope and scan
  scope. Replays bind their request through that query digest.
- Before cuts record each projected control's handle, winning chunk ordinals and
  maxima for cosine and positive BM25, tie keys, global and effective ranks,
  depths, cut decisions, contributions, base, floor, credit, fused score and
  winning chunk. Keep global and restricted passes separate. Record family
  position, deferral, cap, removal, fill source, final order, first cosine,
  threshold and decision. Never inspect an excluded body.
- Use empty arrays for no pins, no controls or no hits. A whole lookup skips
  embedding and ranking. Pins still run ranking. Both bypass threshold testing.
  Empty ranked results abstain without a leader. Use null for skipped stages,
  missing arm maxima, ranks and chunks, nonexistent leaders and fields absent
  from that recipe. An absent match contributes zero. A gated request error
  always fails. Never use null for missing evidence.
- Reject `trace` on missing rows, inconsistent order, score, chunk or decision,
  or disagreement with the
  [bound and stability rules](frameworks-ranking.md#dense-rank-and-bounded-lexical-credit).
  Exercise ranks on each side of both depths, ties and absent matches in
  fixtures.

## Diagnostic replays

Write `run/diagnostics.jsonl` keyed by source releases, recipe, request and
variant with source trace keys, resulting order, leader, route and decision.
Require one row per expected variant. If an operation cannot apply, record
`not_applicable`, the fixed reason and null result fields. Valid reasons are
`lookup`, `route_changed`, `projection_changed`, `no_shared_statistics` and
`no_common_request`. A missing trace, error or incomplete applicable replay
fails `trace`. Never gate or fit on diagnostic scores.

For every strict pool inclusion within each recipe, hold question, caller,
filters, pins, threshold and old projections fixed. Report route and path
changes separately. For comparable ranked requests use the smaller pool's
threshold and cross old and expanded dense ranks with old and expanded lexical
ranks in all four combinations. Score old handles only, retaining each source's
ranks and cuts. On the old records alone substitute the expanded public document
frequencies, population and mean length when shared public statistics apply.
Also remove entrants from the expanded order after fusion before paging, without
reranking or recomputing family positions. Record old pair reversals, cut losses
and deferrals separately from direct page displacement. Both causes can coexist.

For every paired abstention flip apply the old path's threshold to the new
leader with the new route's lookup and empty rules. Store both routes, leaders,
thresholds and the resulting decision to distinguish recalibration from ranking.

On each pool replay 2 twice. Keep whole lookup first, the recipe 2 threshold and
original query. Use local functions on verified inputs. Never instantiate a
recipe 3 release, reader or serving option. The reference implementation is in
Git at `1b813ac1475c4c5ed3476032495b1c1466ec6da1`.

- Routing only uses
  [the former pin](https://github.com/dntmakers/trachuan/blob/1b813ac1475c4c5ed3476032495b1c1466ec6da1/internal/frameworks/serve/pin.go).
  After a miss find one unambiguous bounded code or alias, prefer the longest
  covering name, and parse the following digit-bearing citation chain against
  public identities. Try the complete spelling before its allowed punctuation
  fallback. Pin only the newest allowed match. Rank with 2, remove that handle
  and prepend the pin as a lookup. Keep ranking errors.
- Fusion only uses
  [the former ranking](https://github.com/dntmakers/trachuan/blob/1b813ac1475c4c5ed3476032495b1c1466ec6da1/internal/frameworks/serve/rank_edition.go)
  without pins. In each arm count preceding free or same-version controls once,
  using global ranks if no free version exists. Apply recipe 2 depths and RRF
  weights to these ranks. Break fused ties by cosine, BM25 and control order.
  Keep allowed positive scores up to the combined depths, filling spare slots
  with unseen restricted hits ranked by global rank within the filter.

## Pool comparison

Each source file, quality gap, mapping and its evidence belongs to one version:
a mapping to its `from` version. The law basis is a binding and matches in every
compared database (`control`). Reject any missing, duplicate or changed old
record or undeclared entrant. Within a pool every row of every table matches by
stable key. Across an inclusion skip rows of declared entrants and match old
rows exactly, except where membership decides them. Match an old version's
mappings to an entrant as a multiset on every column except target citation,
resolution and database IDs; their evidence belongs to the entrant. Instead of
comparing an old version's `mapping_unresolved` gaps, require each database's
gaps to equal those derived from its own unresolved mappings. In every database
a mapping is resolved exactly when both endpoint controls exist. Mappings merged
or split by entrant canonicalization fail closed. Duplicate or ownerless rows
and contradictory gaps fail `pools`; a wrong row shape, an invalid date or a
failed read is an error.

## Growth fixtures

`run` exercises the
[growth and crowding gates](frameworks-ranking.md#held-out-growth-and-capacity)
through the same engine. Keep only invented controls, aliases, chunks, postings,
vectors, queries and expectations in `internal/frameworks/proof/testdata/`.
Embed these fixtures in the proof binary and bind each member's bytes at freeze.
Freeze independent free examples privately in `input/free.json` before ranking.
Use the same fixture shape with ordered editions, insertion orders, disjoint
public calibration cases and labelled probes specifying caller, question,
filters, expected route, exact ordered pins, targets, maximum ranks and
decision.

### Invented inputs

Use `internal/frameworks/proof/testdata/growth.json` for the invented fixture,
including its `free-only` probe expectations. Keep them separate from the
private free examples. Require one expectation per declared probe, prefix and
mode. Follow the
[existing parity test](../../internal/frameworks/serve/retrieval_four_integration_test.go)
by also comparing actual free-only pages with recipe 2 on the same pool. Compare
hits and decisions, following each release's own cursors. Never substitute
measured results for frozen expectations.

Use the
[invented catalog shape](../../internal/frameworks/serve/fixture_database_integration_test.go)
with a clone of `parse.Default()` for ordinary editions. For crowding extend
only the fixture clone with one
[custom benchmark binding](../../internal/frameworks/serve/cis_citation_test.go)
per invented licensed edition. Pin unique parser ID, source digest, revision,
`cis-benchmark` scheme, edition code, version and lineage. Use invented codes
with the [family stems](../../internal/frameworks/steprecipe/retrieval.go) and
check the two expected groups at open. Use the same validated table for build
and restore. Never override a real entry or set a family flag by hand.

Follow the
[fixture embedder](../../internal/frameworks/serve/fixture_embedder_integration_test.go).
Return `embedding.QueryRecipe1()` from `Recipe`, its hash and `TokenCount: 4`
with each query vector, and
`embedding.StageRecipeHash(embedding.DocumentRecipe1())` for document embedding.
Generate finite unit vectors of the frozen dense dimension for every query and
chunk. Use that dimension for both database vector columns. Keep
[engine open](../../internal/frameworks/serve/open.go) and vector checks in
force. Isolate the fixture embedder and synthetic vectors from real pools and
caches. Use the pinned services for free examples. Fit thresholds on fixture
calibration cases alone.

### Growth checks

Start with a common base. Add a new family and a later same-code edition alone
and in both orders. Build each prefix independently, replay both recipes and
apply the [local paired gates](frameworks-ranking-proof.md#comparison-matrix) to
common probes in both classes and sets. Compare full final orders, scores,
chunks and decisions for equal pools. Test 4 against frozen expectations for
exact, ambiguous, wrong-child and semantic routes, excluded additions and
limit-one pages. Require negative abstention and answered new targets at eight
in both modes, including the rank-one winner.

For each crowded family force more than eight near duplicates across codes.
Check both targets together, remove each family's first four by version filter,
check replacements and exercise single-family fill. Write `run/growth.jsonl` per
fixture, order, prefix, recipe, probe, caller and mode with trace reference,
expected result and verdict. Fail omissions, instability, wrong routes, misses
or crowding (`growth`).

## Owner holdout

**Owner approval required.** Before freeze the owner alone sets and adjudicates
`input/holdout.json` with fresh holdout ID, version 1 and cases (unique ID,
semantic question, exact CIS target handle, `first_choice` boolean). Require
multiple products and clear first choices. Only `holdout` decodes it. Never send
its cases into build, calibration, reports, shared traces, agent review or Git.

1. Verify the frozen digest and passing run. Require valid case IDs. Each target
   version `(code, version)` must be absent from `base` and its exact handle
   must exist in at least one expansion. This applies the
   [new-target rule](frameworks-ranking.md#held-out-growth-and-capacity) even to
   later versions of a base code. Reject overlap by ID or question with any
   golden or fixture case. Compare question SHA-256 over UTF-8 NFC after
   trimming surrounding whitespace. Reject empty or duplicate questions. The
   owner checks semantic novelty.
2. Restore and open the required 4 pools. Before spending the holdout check the
   loopback query embedder's [readiness](embedder.md#http-contract) and recipe.
   Require HTTP 200, `ready`, the frozen query hash and full recipe equality.
   Validate one invented warmup query through the same client. Fail `runtime`
   without a claim on error. Never send a holdout query during preflight.
3. Under one exclusive ledger lock read every committed claim in
   `W/proof/spent/`. Require closed valid records and index every prior question
   digest across all proof IDs. Reject a reused holdout ID, file digest or any
   question digest, even under different IDs, ordering or targets. Fail closed
   on unreadable or malformed history. Atomically publish and sync
   `W/proof/spent/<id>.json` with version 1, proof ID, holdout ID, freeze
   digest, file digest and sorted question digests before unlocking or scoring.
   Retain claims through failure, crash or deletion of results. Never retry a
   spent set.
4. Use a separate in-memory cache and measured thresholds. Run full access on
   each restored 4 pool containing the target, open and target-code filtered at
   eight. Require an answer and exact hit in both modes, first for each declared
   first choice. Fail invalid, missing or failed cases (`holdout`).

Write only private `holdout/results.jsonl` by input ordinal, pool and mode with
rank, decision and pass. Bind its digest, expected pools and rank limit per
ordinal, claim digest and overall verdict to the freeze and run in the holdout
manifest. `check` verifies these and ledger membership without decoding the
holdout. The owner decides adoption separately.
