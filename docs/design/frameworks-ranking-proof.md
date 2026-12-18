# Local proof for framework ranking

Proposed MacBook commands for the
[ranking gates](frameworks-ranking.md#proof-before-adoption). A pass covers the
frozen pools only.
[Capacity and adoption](frameworks-ranking.md#held-out-growth-and-capacity)
remain separate. Keep `SIGNABLE_PAIRS`, ordinary release formats and signed
predecessor rules unchanged. Never upload, sign or promote any proof run. Any
report version change needs owner approval.

## Commands and custody

Build `corpus` with `-tags frameworksproof` for these `corpus frameworks proof`
commands. Ordinary binaries expose none of them.

```text
snapshot <rel> [--trial-retrieval-4] [--law-release <selection>]...
freeze <id> --pool <name>=<two>,<four> ...
run <id>
holdout <id>
check <id>
```

`W` is `FRAMEWORKS_WORK_DIR`. Use a fresh 32 lowercase hex `id` under
`W/proof/<id>/`. Paths below are relative to that directory unless qualified.
Use the
[build path, process, lock and atomic step rules](frameworks-build.md#runs-resume-and-failure).
For commands with an ID lock the proof first, then all referenced releases in
sorted order. Reuse held locks inside build. Reject links, nonregular files and
unsafe paths. Use 0700 directories and 0600 files. Keep all inputs, outputs,
digests, traces, counts, metrics and timings on the MacBook under the
[access rules](frameworks-access.md#licensed-material-and-where-it-may-be).
Never copy publisher text or questions into proof results. Apply the
[private dispatch rules](frameworks-ranking-proof-cases.md#command-dispatch)
before parsing any argument.

Every command maps failures to fixed codes before formatting or logging. Discard
raw causes, including
[case errors](../../internal/frameworks/evaluate/types.go), panic details and
subprocess output. Write only an allowlisted verb (or `unknown`) and code to
[private diagnostics](frameworks-ocr-output.md#shared-output) after checking the
work root. Otherwise discard them. Use `usage`, `unsafe_path`, `locked`,
`input_changed`, `binding`, `runtime`, `restore`, `cleanup`, `io`, `cancelled`
or `internal` throughout, `snapshot` for capture, `freeze` for invalid
selections, `build` for step failure, `evidence` for incomplete records and the
gate codes below and in [case checks](frameworks-ranking-proof-cases.md).
Unknown failures use `internal`.

## Proof records

Publish `freeze`, `run`, `holdout` and `check` once each as
[committed](frameworks-ranking-proof-cases.md#stage-commit) directories with
`manifest.json` containing `version: 1`, `id`, `stage`, `inputs` and `outputs`.
Snapshot retains its own [manifest](frameworks-snapshot.md). Use slash-separated
map keys relative to `W`. Allow only these paths for the current proof and its
declared inputs.

- `proof/<id>/` for private inputs and stage records
- `<rel>/` for selected release artifacts
- `release-inputs/frameworks-<rel>/` for the active signed pair
- `proof/spent/<id>.json` for this proof's holdout claim

Reject absolute paths, empty components, dot segments and aliases. Bind
`{size, sha256}` per member including consumed manifests. Exclude the stage's
own manifest from outputs. Key embedded fixtures separately relative to their
fixture directory.

Use closed JSON and ordered JSON Lines. Require exact keys, versions, types,
finite numbers, unique identities, complete expected rosters and no trailing
data. Apply the
[one reader and verified bytes rule](recipe-numbers.md#comparing-two-artifacts)
to every record. Check lengths and hashes before use, stream large members in
bounded records and discard staged work on any mismatch. Never take a fresh hash
from a reopened manifest as authority.

## Freeze before scoring

For each pool prepare the usual [build inputs](frameworks-build.md#steps). Run
`snapshot` twice under distinct fresh `W/<rel>/` directories. The default
selects proof baseline 2. `--trial-retrieval-4` selects trial 4. Run only mode
capture and snapshot. Require identical snapshot inputs and outputs except the
mode binding. Refuse later steps at freeze. Only `run` builds a proof release
past `snapshot`. The mode fence refuses `proof-retrieval-2` at every ordinary
step and resume. A trial 4 snapshot keeps the ordinary trial resume rules, but
`freeze` and `run` refuse a release holding any later step.

Extend the [mode fence](../../internal/frameworks/build/run_mode.go) with
`proof-retrieval-2` for baseline 2. Bind and verify `.run-mode` through snapshot
just as for `trial-retrieval-4`. Neither mode can resume as ordinary or use the
unmarked legacy exception. Reject both at
[release-row export](../../apps/corpus/internal/cli/frameworks_release_row.go)
under the release lock, checking the snapshot binding even if the marker was
removed or replaced.

A directory check alone cannot identify copied objects. In proof baseline 2
only, require `proof_mode: "proof-retrieval-2"` in `build.json`, whose exact
bytes the report binds. Extend the single build reader to check presence and
value against the frozen mode and forbid the key elsewhere. Match each mode by
digest and recipe version, replacing the current
[presence test](../../internal/frameworks/build/build_reader.go). Require
[validate_release](../../deploy/github/frameworks_release.py) to reject the key
on upload and signing even with a passing report. Removing it breaks the report
hash binding. Test direct export, copies, mode edits and unchanged ordinary 2.

Stage these private inputs before `freeze`. Repeat `--pool` once per pool, with
the baseline release first and trial release second.

- `input/baseline.json` holds `active` (`rel`, `sequence`, `manifest_sha256`)
  from an independent check of [production](frameworks-release.md#upload) and
  `recorded` mapping `two` and `eight` to the original local recipe 2 trial
  releases. In each original run, including active, require
  `build/frameworks.dump`, `build/build.json`, `evaluate/report.json`,
  `evaluate/identity.jsonl` and `snapshot/trachuan/golden.csv` there. Never
  infer active status from a signature.
- The coordinator supplies
  [free examples](frameworks-ranking-proof-cases.md#growth-fixtures).
- The owner supplies
  [the holdout](frameworks-ranking-proof-cases.md#owner-holdout). Bind the
  opaque file by size and digest so no scoring input can import its cases.

`freeze` writes `freeze/manifest.json` with these additional fields. Bind them
before measuring to prevent choosing pools, rules or cases from results.

- `pools` lists names, releases, modes, snapshot digests and sorted
  `(code, version)` sets from parser-enabled registry rows. Require `base` equal
  to the signed membership, `two` and `eight` equal to the respective recorded
  pools with exactly those numbers of additions. Require `base` strictly inside
  `two` strictly inside `eight`. Any further pools must extend that strict
  chain. Order by set inclusion of keys, never counts or argument order. Use
  lowercase ASCII letters for names. Reject duplicate names, sets or reused
  release IDs.
- `baseline` binds the staged selection,
  [verified pair](signed-release-inputs.md#trust-and-verification), signed
  report, identity and dump, and original trial manifests through evaluation.
  Require each snapshot's [predecessor](frameworks-snapshot.md) to match the
  same signed bytes. Bind each pool's golden CSV, review, mapped labels and
  targets, titles, law inputs and both unchanged floor files through its
  snapshot. Verify mappings again against restored controls.
- `recipes` binds each pool's build and retrieval drafts including families,
  calibration policy and step recipes. `runtime` binds the executable digest,
  complete document and query [runtime recipes](embedder.md#recipe-report) and
  hashes, plus predecessor and recorded pairs separately. `fixtures` binds the
  complete growth corpus and expectations. `holdout` binds the owner input.
  `rules` fixes this protocol's version, callers, modes, limit, comparisons and
  required gates. Derive these from the binary, with no override flags.

Each subsequent command verifies the freeze against those sources and the
compiled policy before reading results. Recheck runtime identities when using
services. Refuse drift with `input_changed`. Start a fresh proof on revision.
The offline proof is relative to the selected active digest. The coordinator
must confirm it still matches production before relying on `check`.

## Restore and replay

`run` starts only from the frozen snapshots. Refuse later steps even on retry so
no measurements can predate the shared vector cache. A partial build needs fresh
release IDs. Build and evaluate exactly one 2 and one 4 per pool. Reuse that
pair's sealed dumps, reports and replay observations across every comparison.
Never rebuild per edge. Restore and replay signed and recorded 2 separately.
Apply the
[resume checks](frameworks-release-row.md#trusting-stored-artifacts-on-resume)
on each run. Pin the exact step manifests, dump, measured recipe, calibrations,
report and trial abstention sidecar in `run/manifest.json`. Read historical runs
only for verification. Never resume one under a different runtime.

Verify signed report and build hashes, quality, release and dump size and hash
against the signed manifest. Reuse
[checked restore](../../apps/corpus/internal/cli/frameworks_evaluate.go) with
dump checks before and after. The ordinary `_eval` database persists. For proofs
use
[WithTemporaryDatabase](../../apps/corpus/internal/stage/build/offline_restore.go)
for build, base restore, replay, fixtures, holdout and mutation copies. Use
isolated proof names and exact ownership markers binding work root, proof,
release and attempt. Never replace a live, ordinary build or evaluation
database.

Record each intended database and marker in a private atomic `cleanup/` journal
before creation. Use `frameworks_proof_<id>_<n>` with a unique integer slot per
database. Close engines and pools, then drop owned databases under their
advisory locks on success, error and cancellation. Verify owner and exact
marker. On restart drain outstanding entries under the proof lock before
validating stages, even for an abandoned run via `check`. Reconstruct allowed
names and markers from the proof identity and refuse any other cleanup target.
Missing databases clear their entries. Foreign or unmarked databases stay
untouched and block completion. Fail `cleanup` on outstanding work. Compare
[the restored row](frameworks-release-row.md#one-release-row-reader), schema,
counts, recipes and regenerated identity against the signed projection or the
validated local build. Fail `binding`, `restore` or `cleanup` on error.

Write `run/pools.jsonl` per release with bindings, membership, runtime deltas
and ordered hashes by stable key. Compare signed to base, recorded to rebuilt,
within pool and across every inclusion, every corpus table without database IDs:
version metadata, source files, quality gaps, access and relative order
(`membership`); controls by exact handle with text, hierarchy and order, and
mappings with evidence and law bases (`control`); chunks by handle, index and
within-control ordinal (public zero), content, input hash, token count and raw
postings (`chunk`); every stored float32 vector bit (`vector`), under the
[pool rules](frameworks-ranking-proof-cases.md#pool-comparison). A runtime
change never excuses vector drift. Rebuild with the frozen pair.

Use only complete pairs accepted by
[DecodeDense](../../internal/frameworks/steprecipe/index.go). Today this means
exactly `steprecipe.Dense()` for every dump. Use `CORPUS_QUERY_EMBEDDER_URL` as
in build. A second loopback endpoint `FRAMEWORKS_PROOF_PREVIOUS_QUERY_URL` is
permitted only after owner approval and delivery of the paired runtime reader.
Under that proposal `SupportedRecipePair` admits Python 3.14.11 with Go 1.27.5
for new builds and Python 3.14.10 with Go 1.27.3 only for historical
verification. Check full recipes and hashes including both runtimes. Never mix
pairs, relabel vectors or override validation. Refuse missing services or
unsupported pairs (`runtime`).

[Evaluation](../../apps/corpus/internal/cli/frameworks_evaluate.go) creates a
[query cache](../../internal/frameworks/evaluate/query_cache.go) per call.
[Calibration](../../apps/corpus/internal/cli/frameworks_calibration.go) opens a
separate uncached client. For proof inject one cache instance per verified query
runtime into both openers and every replay arm across all pools. Key it by exact
query bytes. The cache copies vectors but does not validate them. Wrap its
source with
[serve's vector validator](../../internal/frameworks/serve/search.go) before
pinning. Require matching recipe hash, token bounds, dimension, finite
components and unit norm within serving tolerance before any use. Keep failures
sticky. A failed required embedding blocks proof even if cache preparation
returned nil.

Write `run/vectors.jsonl` with release, case ID, recipe hash, token count and
SHA-256 of little-endian float32 bytes for each used vector. Require matching
hashes across uses of each key. Replay cannot establish historical query bytes.

Use [Go search](../../internal/frameworks/serve/search.go) on each recipe's own
dump and [case scoring](../../internal/frameworks/evaluate/cases.go). Record
`run/outcomes.jsonl` by release and case with both caller results, case sets and
filters. Require the complete
[evaluation grid](frameworks-evaluation.md#case-sets-and-callers) and exact
recorded outcomes for every gated case, including rank or miss, near hits,
errors and abstention. Reconcile rebuilt 2 against signed base and recorded
expansions on unchanged cases. Fail `replay_mismatch`. Keep unverified rows
diagnostic only. Require
[free-only parity](frameworks-ranking.md#which-ranking-applies) between
same-pool recipes including public calibration observations and threshold. Fail
`free_only_parity` on any difference.

Run the
[traces, diagnostic replays and growth fixtures](frameworks-ranking-proof-cases.md)
in the same process. The owner holdout runs separately.

## Comparison matrix

`run/comparisons.jsonl` holds one row per directed pair.

1. Signed 2 to every 4, including base. Recompute and require equality with each
   candidate's `previous`, `previous_diff` and private paired sidecar.
2. Every smaller 4 to every larger 4, including `base` to `eight` and `two` to
   `eight`. Derive all strict inclusions from frozen membership.
3. Each local 2 to its own 4.

Only the signed path uses
[parsePreviousReport](../../internal/frameworks/build/evaluate_previous.go),
which still requires `quality_pass: true`. Add a local comparison entry
accepting two validated evaluation reports from the resume reader. Preserve each
recomputed `quality_pass`, even false for a measured 2 baseline. A failed 2 gate
is recorded as failed. It neither passes that baseline nor disqualifies complete
outcomes from local pairing. Invalid evidence always blocks. Never replace
`previous`, manufacture a passing predecessor or rewrite a report.

Local rows reuse the paired scoring functions over both sides' frozen CSVs,
verified cases and counts. In every row store kind, ordered release IDs, recipe,
dump, CSV and report digests for both sides, both quality verdicts, the
`previous_diff` structure,
[paired abstention](frameworks-evaluation.md#proposed-paired-abstention-check)
evidence, membership, label, target and question changes by ID, pass and fixed
reason. Enforce the shared-ID question check before scoring. Separate rows
prevent a gain from cancelling a loss.

Require both paired gates per set, both positive modes and no filter loss on the
candidate. Fail `paired_rank`, `paired_abstention` or `filter`. Run
[retention](../../internal/frameworks/evaluate/invariant_four.go) with the
actual grants on each unmutated candidate. Record target, mode, caller and rank
in `run/retention.jsonl`. Require the full invariant roster and fail errors or
lost free hits (`retention`).

## Aggregate verdict

`snapshot` and `freeze` return zero on completion. `run` and `holdout` publish
complete evidence even on gate failure and return zero only for their own pass.
Only `check` decides the set. Revalidate every binding and rederive the matrix
and verdicts from checked evidence. Reject missing or duplicate rows even if
every supplied row passes. Require all
[candidate gates](frameworks-ranking.md#proof-before-adoption) individually,
including both calibrations, floors, restored edges, downstream, invariant and
`quality_pass`, plus `free_only_parity` per pool, replay, trace coverage,
comparisons, retention, growth and holdout. Missing, extra, unavailable,
inconsistent or failed required evidence blocks the whole set. Build exit zero
only means the steps completed.

Publish `check/verdict.json` with freeze, run and holdout manifest hashes,
required gate keys by pool or pair, individual pass and reason, and their
conjunction. Recheck before reuse. Exit zero only for a complete pass. Return
nonzero on any failure. On incomplete stages publish no verdict. No verdict
authorizes publication.
