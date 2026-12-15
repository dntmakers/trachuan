# Control frameworks: evaluation

This note owns how a frameworks release is evaluated: the golden cases and their
adjudication, what counts as a hit, the case sets, the measured retrieval
recipe, the release invariant check, the floors and the report. The steps that
run it are in [build](frameworks-build.md); the gate rules are in
[frameworks](frameworks.md#evaluation); the access rules are in
[framework access](frameworks-access.md).

## Golden cases

The starting case set is compliary's 205 cases (`deploy/eval/golden.csv`: `id`,
`question`, `framework_code`, `version_label`, `citation_norm`,
`expect_abstain`, `expect_fail`, `notes`); `expect_fail` is compliary's
known-failure flag and must be false for an accepted case. The working copy is
`FRAMEWORKS_SOURCE_DIR/trachuan/golden.csv`, outside Git like the titles and
waivers, owned by the coordinator, and a `snapshot` input, so a run reads only
its frozen copy. It adds `adjudication` (`accepted`, `rejected`,
`out_of_release` or `unverified`) and `reason`. `golden-review.yaml` beside it
holds one entry per change: release, reviewer (`coordinator`), date, the CSV's
SHA-256 and the case ids added, rejected or re-targeted. A CSV whose hash has no
entry fails `snapshot`. The file is closed YAML: a `reviews` list whose entries
have exactly `release`, `reviewer`, `date` (`YYYY-MM-DD`), `csv_sha256` (64
lower-case hex), `added`, `rejected` and `retargeted` (lists of case ids) and
`note` (one line).

**Mapping a case to a control.** `framework_code` must be a registry code;
`version_label` names a registered version by the
[relate rule](frameworks-build.md#steps) (exact version, else its major number);
`citation_norm` is normalized by the version's citation scheme (for
`oscal-catalog`, leading zeros of control and enhancement numbers are removed:
`AC-02(03)` is `AC-2(3)`) and must equal one control's `citation_norm` in that
version. The target is that control's handle. A case whose version is not in the
release is `out_of_release`: counted per version, never scored. A case whose
version is in the release but whose citation matches no control fails the step;
it is fixed by a review entry, not skipped.

**Labels come only from permitted inputs.** A negative is a case whose question
names a framework absent from the registry or a topic outside security and
compliance; it is labelled from the question and the registry alone, never by
searching or reading any version's text. So no change to licensed text can turn
a case into or out of the negative set.

**Adjudication.** Every in-release positive is adjudicated against the release
before it is scored. For a `free` version the reviewer reads the target
control's text and marks it `accepted` or `rejected` with a reason. For a
`licensed` version no licensed text is read into any model context: the case
keeps compliary's verdict when an owner attestation binds that verdict to the
same source file (the registry SHA-256 of the version's catalog) and the
version's parse passed its control-count check in this release; otherwise it is
`unverified`. `unverified` cases are run and reported but never gated.

## Hits and metrics

A positive case hits at rank _r_ when the _r_-th hit's handle equals the target
handle. A hit at another version of the same framework, at the target's parent
or at a child does not count; the report counts those as `near_hits` for
diagnosis. A lookup response (citation routing) counts like a ranked list, in
its order.

- **recall@8**: positives with a hit at rank 8 or better, over positives.
- **MRR@8**: the mean of 1/_r_ for a hit at rank _r_ ≤ 8, zero otherwise.
- **current-version rate**: among hits of a framework with more than one version
  in the release, the share at the target version; `not_applicable` while every
  framework has one version.
- **abstention**: for positives, the answer rate; for negatives, the abstention
  rate; balanced accuracy is their mean.

Every metric has its numerator and denominator, overall and per version. A
metric with a zero denominator, or one with an errored case among its gated
cases, is `unavailable`, and an unavailable gated metric fails. `unverified`
cases are diagnostic only: no gate, error, filter or floor counts them.

## Case sets and callers

Each scored case runs through the engine entry points the server uses, at limit
8, on the restored evaluation copy, in two modes:

| Mode       | Filter                                | Cases                |
| ---------- | ------------------------------------- | -------------------- |
| `open`     | none                                  | positives, negatives |
| `filtered` | `frameworks: [target framework code]` | positives            |

The filter gate is per case: every positive that hits in `open` must hit in
`filtered`; any loss fails. Aggregate gains are reported separately.

Two callers run every case: **free-only** (free versions readable, licensed
versions reduced to their public fields) and **full** (every version readable).

| Case set   | Caller    | Cases                                          | Floors live in                   |
| ---------- | --------- | ---------------------------------------------- | -------------------------------- |
| `public`   | free-only | accepted positives on free versions, negatives | `sources/frameworks-floors.yaml` |
| `licensed` | full      | every accepted positive and negative           | `trachuan/floors.yaml`           |

The `public` case set depends only on free text and licensed public fields, so
its metrics and floors may be published. The `licensed` case set's ranking
depends on licensed bodies; its metrics stay in the private report and its
floors in `FRAMEWORKS_SOURCE_DIR/trachuan/floors.yaml`, coordinator-owned, never
in Git.

## The measured recipe

The [ranking proposal](frameworks-ranking.md#proof-before-adoption) adds private
growth comparisons before adoption. Every release still needs the gates here.

Fit only abstention thresholds. Keep law weights, depths and fusion constant
until more than 33 free positives support revisiting them.

`build` calibrates after loading and indexing and before it writes the release
row and the dump, the way the law build does ([calibration](calibration.md)):

- it runs every `public` case set case in `open` mode as the free-only caller on
  the build database, through the engine without the threshold, recording for
  each answered response the top hit's best permitted cosine;
- an empty response is a fixed abstention; a lookup response is not fitted (the
  threshold does not apply to lookups) and is counted; a missing class (no
  positives or no negatives), a non-finite score or an execution error fails the
  step;
- candidate thresholds are the midpoints between consecutive distinct observed
  cosines plus the always-answer and always-abstain sentinels; the chosen one
  maximizes balanced accuracy, ties to the lowest.

The calibration record (threshold, every candidate's TP/FP/TN/FN, the case-file
hash, the engine and query-embedder recipe hashes) is written in the `build`
step directory; its SHA-256 goes into `release.retrieval_recipe`, whose status
becomes `measured`. When the snapshot holds no reviewed case file, `build`
writes the `placeholder` recipe instead and `quality_pass` stays false. A retry
of `build` recomputes the calibration inside the same atomic step; `evaluate`
always runs on the dump that step published. Calibrating on the scored case set
biases its abstention result; the report says so.

### Proposed retrieval 4 calibration

Calibrate both paths on the same open public cases and free-only projection,
even on all-free builds. Only offline calibration may force the
[licensed path](frameworks-ranking.md#which-ranking-applies) without access to
licensed bodies. Keep the first hit's best permitted cosine, lookup and empty
rules, threshold search and ties above. Count pins as lookups. Fail either
error. Reproduce both records exactly in each invariant comparison.

Build, serving and evaluation share one serializer. Keep the
[current compact draft](../../internal/frameworks/serve/calibration.go) field
order, blank both status strings and omit `abstention.calibration_sha256`. For
hashing only, write `abstention.threshold` as JSON null. In retrieval 4 append
`families` to the recipe and write `entitled_threshold` immediately after
`threshold` as null. Retrieval 2 omits it and keeps its exact bytes. Stored
recipes require numbers for every applicable threshold, including placeholders.
Reject missing, null, extra or swapped values.

Set `D` to SHA-256 of those bytes. Retrieval 2 retains its single record and hex
`D`. Retrieval 4 wraps two current records in a closed object with `version: 2`,
`public`, `entitled`. Each `engine_recipe_sha256` is lowercase hex SHA-256 of
ASCII `public` or `entitled` respectively, one byte `0x00`, then 32 raw bytes of
`D`. Verify `threshold` against `public` and `entitled_threshold` against
`entitled`. Report the public threshold and bind the whole file through
`abstention.calibration_sha256`. Share byte fixtures for both versions.

### Proposed paired abstention check

For each [growth comparison](frameworks-ranking.md#proof-before-adoption),
compare `cases[].case_sets` separately for `public` and `licensed` using
[membership](../../internal/frameworks/build/evaluate_metrics.go) in both
reports. Require accepted status, equal ID, target and label, and identical
frozen questions: equal case-file hashes, or equal bytes in the predecessor's
[`previous/golden.csv`](frameworks-snapshot.md), else fail. Exclude licensed
positives from public even when free-only outcomes exist. Report changes apart.
Newly accepted cases enter current gates only. Never pair rejected,
out-of-release or unverified rows. Fail missing or errored outcomes on eligible
pairs. Require open balanced accuracy on paired positives and negatives to hold
or improve in each set. The result feeds `previous_diff.pass` and
`quality_pass`; `report.json` keeps its shape. Write component rates and flips
by ID, class, mode and direction (negatives open only, no text) to
`evaluate/paired-abstention.json`, mode 0600, never uploaded or signed. Diagnose
route, leader and threshold changes by replaying the old threshold. A single
flip has no separate veto. This frameworks gate uses the metric in
[ADR 0010](../adr/0010-retrieval-evaluation-for-agents.md#decision) and keeps
the current floors.

## Release invariant check

The synthetic suite runs in CI. At `evaluate` the release is checked too, once
per comparison caller: free-only, and, when the release has licensed versions of
at least two frameworks, one caller per such framework that can read that
framework's licensed versions only, since entitlements are per framework code
(otherwise mixed coverage is `not_applicable`). For each caller a copy of the
restored database is mutated in every version that caller cannot read:

| Private class    | Mutation                                                            |
| ---------------- | ------------------------------------------------------------------- |
| control text     | body, `title_original`, notes and tables replaced deterministically |
| body index       | chunk content, vectors, postings and their statistics replaced      |
| mapping evidence | each value with that version in its set replaced; one added if none |
| text gaps        | each text-class gap detail changed; one text gap added if none      |
| source files     | text source and completeness of its files changed                   |

Public fields, public chunks and the public fields of edges stay unchanged. The
classes are mutated one at a time on the copy, in the table's order, and the
comparison runs after each one, not only after the last, so leaks in two classes
cannot cancel: a difference at any stage fails. At each stage the caller must
get byte-identical responses on both copies for every case in both modes and
every page of each, a read of every target with all continuations, the mappings
of every target, `corpus_status`, every `quality_gaps` page, each operation
twice (so a cache hit is covered), and a recalibration on the mutated copy must
give the same threshold. A positive control per class shows the mutation took
effect: the full caller sees a difference in each class (read text, search
scores, evidence, text gaps, sources). Any failure, or a class with no observed
difference, sets `quality_pass` false and names the operation, class and case
id, never text.

The callers are checked concurrently: at most half of `GOMAXPROCS` at once,
never fewer than one. Each caller has its own mutated copy and its own
connection, and the report lists the callers in the same order as a serial run,
with the same results.

## Floors

Floors are adopted, not inferred. After the first measured run the coordinator
reviews its numbers and records the baseline: recall@8 and MRR@8 per mode and
the balanced abstention accuracy, each rounded down to the whole percent, for
the `public` case set in `sources/frameworks-floors.yaml` (in Git) and for the
`licensed` case set in `floors.yaml`, each with the report's SHA-256. Until a
baseline is recorded, `quality_pass` is false. The case sets are small (33
free-version positives, 12 licensed, 15 negatives), so one case moves recall by
several points; the report states that next to every metric.

Both floor files are closed YAML with the same shape: a `baselines` list whose
entries have exactly `release`, `report_sha256`, `reviewer`, `date`,
`lower_floor_reason` (empty, or the recorded change that explains a lower floor)
and `floors`, which holds `open` and `filtered`, each with `recall_at_8` and
`mrr_at_8`, and `abstention_balanced_accuracy`, every value a whole percent. The
last entry is in force; `evaluate` reads both files from the snapshot and fails
when an entry lowers a floor below the one before it with an empty
`lower_floor_reason`.

The previous signed report is a `snapshot` input:
`FRAMEWORKS_SOURCE_DIR/trachuan/previous-report.json`, the active frameworks
release's `report.json`, placed by the coordinator. The
[predecessor binding](frameworks-downstream.md#build-signing-and-command) checks
that these bytes belong to the signed release before evaluation uses them. When
the verified report is present, paired non-regression runs and gates
`quality_pass`; on bootstrap the report records `previous: null` and the
comparison as `not_applicable`. The uploader refuses such a report while a
frameworks release is active ([build](frameworks-build.md#gaps-and-signing)).

Later releases:

- every floor is met on the current case set;
- non-regression compares paired cases only: the same id with the same target,
  accepted in both releases; a case that hit at rank 8 or better in the previous
  signed report and misses now fails, and the paired recall and MRR may not
  fall;
- added, rejected or re-targeted cases and newly in-release versions are case
  set changes, reported apart from retrieval changes; they take effect only
  through a review entry made before the build, never to admit a failing
  release. A version is newly in the release when this report counts any of its
  cases as accepted, rejected or `unverified` and the previous report's
  per-version counts have it only as `out_of_release` or not at all; case ids
  play no part;
- a floor never falls below the previous release's floor unless a recorded case
  set change explains it.

## Report

`report.json` carries, besides the fields of
[build](frameworks-build.md#gaps-and-signing): the case file and review hashes;
per-version counts of accepted, rejected, `unverified` and `out_of_release`
cases; every metric per case set, mode and version with numerators, denominators
and the noise statement; `near_hits`; the per-case filter result; the
calibration record's hash and threshold; the invariant check per caller and
class; each floor with its value and result; the paired comparison; the
retrieval recipe status; and, per case, its id, adjudication, target handle, and
per case set and mode its rank or miss and its abstention outcome, so the next
release can pair cases and recompute paired metrics. It holds case ids, handles
and counts, never question text or control text, and stays beside the dump,
never in Git.

## Restored edges and downstream files

The evaluate recipe is version 2. On the restored copy, in one read-only
transaction, evaluate makes two more checks before it writes a report.

It compares every `control_mapping` row, every `mapping_evidence` row and every
`mapping_law_basis` row with the frozen relate artifact and the frozen snapshot:
the same keys in the same order, the same kind, resolution and version
references, the same evidence value and dependency set, one evidence row with an
empty dependency set per `control_law` edge, and a law basis equal to every law
release frozen in the snapshot. The admission marker is not stored; the relate
artifact check covers it.

It projects the restored copy, regenerates the change list against the frozen
predecessor, and requires byte equality with the build step's `identity.jsonl`
and `changes.jsonl` and equality with the `downstream` object in `build.json`,
as [downstream](frameworks-downstream.md#build-signing-and-command) defines. The
checked copies are outputs of the evaluate step.

A difference in either check stops the step with a static message and no report.
The report records both as closed objects: `restored_edges` (`edge_count`,
`evidence_count`, `law_basis_count`, `pass`) and `downstream` (`version`,
`identity_sha256`, `changes_sha256`, `previous`, `pass`). `quality_pass` needs
both. An evaluation that did not inspect the restored copy is refused.
