# Reuse recorded classification trials

Proposed. A trial replays exact recorded requests and excludes recorded article
triples before spending. Keep the paid trial archives outside the workshop
ledger, as [publication](classification-publish.md) requires. This note owns
reuse evidence and request admission;
[trial selection](classification-trial-selection.md) owns filtering, resume and
packing the combined result.

## Two kinds of evidence

A published `classification-set/<digest>/classification.json`, read through
`ReadClassificationSet`, proves verified article triples and validated outcomes
under its country, proven taxonomy tree and classification policy. The
[taxonomy identity bridge](classification-taxonomy-identity.md) verifies legacy
set identities before comparison. Its `Source` and `Baseline` identify the
builds checked during pack. Reference predictions remain reference evidence and
do not become production coverage merely because they are in `References`.

A set contains no exact request or response bytes. `families.json`,
`articles.json`, a score report, an assignment row and `cost.json` alone prove
neither a paid request identity nor a replayable result. Never reconstruct a
supposed old request from today's serializer, source text or model output.

The original document and article trial directories provide those bytes:

| Retained input                            | What it proves after verification                                                                       |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `state.json`, `plan.json`, `input.jsonl`  | Stage, recipe, selection, project, key fingerprint, submitted item indices and exact JSONL `body` bytes |
| Upload/create captures and receipts       | Input-file and submission identity, accepted batch or uncertain dispatch                                |
| Bound terminal retrieve capture           | Batch identity, endpoint, request counts and output/error file ids                                      |
| Bound output/error captures and raw lines | Per-`custom_id` response bytes, status and usage                                                        |
| `cost.json` and state                     | Settlement only after recomputation from the preceding evidence                                         |
| `MANIFEST.sha256` and output artifact     | Validated outcomes only after replay agrees with their bytes                                            |

Use the bounded, no-symlink readers and capture validators from
`openai_pack_read.go`, `openai_pack_capture.go` and `openai_pack_verify.go`.
Split `packDir.verifyTrial` into `VerifyTrialArchive` for integrity and replay,
and a separate pack qualification check. The first accepts any registered model
with its historical recipe/price decoder and has explicit settled or incomplete
inspection modes. Incomplete mode verifies every available binding and records
missing outcomes/claims; it never promotes them to settled coverage. The second
retains pack's selected-model, complete settlement, normalized policy and pinned
reference requirements. Do not weaken it when generalizing archive inspection. A
document directory may verify independently, including a settled document batch
whose article stage never ran. Invalid or conflicting evidence fails
verification in both modes.

For legacy unseeded directories, recompute the old part's exact triples and
build-bound selection hash from its original source release in a read-only
snapshot, using `LoadOpenAIPackSource`. Legacy label trials require the pinned
label bytes and original build verification. If that source is unavailable, a
verified compact set can still supply recorded production triples, but the
archive cannot invent missing provenance. The union set uses the closed
`set_v1_sha256` provenance described in the selection note, without requiring
lost archives or a local skip plan that the old set never retained. A v1 set's
recorded document request hashes also lock those known request keys, but cannot
supply raw request/result replay. Archive-based reuse still requires restoring
the source build or a previously verified selection snapshot. Never derive
own-text hashes from truncated prompts. New directories carry the self-contained
snapshot specified in
[selection](classification-trial-selection.md#frozen-selection).

## Operator-owned reuse root

Require `--reuse-root DIR --round ID` for every newly prepared paid trial,
including label trials and the unfiltered unseeded mode. Old dispatched
directories may still resume collection without it. The root is one durable
operator store shared by all trial runs for this corpus; do not create another
root to bypass recorded keys. It is separate from the workshop intent store.

Add an offline `corpus classify reuse-index --root DIR --catalog FILE` command.
The closed catalog lists published set digests, historical trial directories and
the source build/label bindings needed to verify them. Include all retained paid
trials, including abandoned partition attempts and document-only runs. Directory
names never imply model, outcome, stage or completion. A catalog is
operator-supplied inventory, not proof that unknown external runs never existed;
record that boundary in the command's output. Do not claim global deduplication
outside this retained inventory and future registered trials.

Publish an immutable content-addressed index with source file digests,
provenance locators, request keys, outcome class and source selection
identities. The root's active index pointer advances atomically only after
verification. Maintain durable claims for newly admitted requests under the same
root. New trials register their directory and request keys before any
paid-create trace, so subsequent indexing cannot omit them. A regenerated index
must include every registered claim and preserve unsettled or unknown work; it
cannot reset the history. Bound readers by the existing per-file and Batch
limits, process archives one at a time, and stream the index rather than loading
raw captures for every archive at once.

Acquire the root directory lock before all admission/index changes. Resolve
trial directories through verified roots, lock them in sorted identity order,
and verify and decode the same bytes. Keep archive content digests separate from
path locators: relocating an intact archive changes no evidence identity. Copy
the verified references into the new trial's frozen plan; never modify an old
plan, receipt, response or settlement. No credentials, account identifiers, raw
prompts or result text enter Git, PRs or public reports.

## Request identity and replay

The request key is the existing version-1 hash of provider `openai`, endpoint
`/v1/responses` and the exact encoded request body. The fresh encoder runs once;
compare its bytes, not decoded JSON equality, with a retained body's bytes.
Model, effort, prompt, schema and ordering changes naturally change the key.
`custom_id`, release, part, output directory and batch metadata are not in it.

Before planning a new request, look up its key across every indexed stage and
policy. A key match always blocks duplicate spending, even when semantic reuse
under the target policy is refused. Semantic reuse additionally requires:

- The same request stage, country, proven taxonomy tree identity and document
  identity or ordered requested article anchors.
- A verified source recipe and the same target classification policy after the
  explicit
  [legacy identity projection](classification-taxonomy-identity.md#legacy-evidence-bridge).
  `ClassificationPolicy.Hash` still binds document recipe, article recipe with
  only `families_sha256` removed, and the ordered document menu.
- Current validation of the retained response against the target menu and
  request. An article request must also bind the verified document outcome and
  allowed subtree. The original full recipe hash remains in provenance; do not
  overwrite it with the target recipe hash.

Different source and target build hashes are allowed: they identify provenance,
not model behavior. Each source build binding must verify, and target selection
binds its own current build. Changed target text cannot borrow an old triple. A
document title or request summary change requires a new request only if the
actual body bytes change. A recipe change that leaves body bytes identical may
require revalidation, but cannot justify another paid call. If its semantic
proof cannot be supplied, record `reuse_incompatible` as a non-submitting gap
for the affected anchors and continue unrelated requests. Preserve the original
claim; this is unresolved coverage, not a new provider attempt.

Reuse retains the original raw result and its original attempt id
`(project, batch_id, custom_id)`. New outputs point to that evidence with its
source digests and replayed outcome; they do not fabricate a local receipt or a
new provider result. Current project/key settings govern new dispatch only.
Offline replay may use fully verified historical evidence from another recorded
project or key fingerprint, retaining those identities. Network recovery still
requires the original project's credentials under
[OpenAI recovery](classification-openai.md#submission-and-recovery).

## Which outcomes count

Distinguish a recorded coverage outcome from a successful classification:

| Evidence                                                                                                      | Selector and request action                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Verified final response, including validated `ok`, no codes, dropped codes, `no_family` or `invalid_response` | Recorded; replay and never submit those identical bytes again                                                                                                  |
| Definitive priced failure, refusal, truncation or schema failure                                              | Recorded attempt; keep its validated failure/gap and never repeat the identical paid request in this trial path                                                |
| Verified local skip, including `too_long` or inherited document failure                                       | Recorded coverage under its exact triple and policy; no paid attempt; retain its reason                                                                        |
| Explicit provider zero-work/zero-billed outcome                                                               | Recorded coverage; default selector excludes it; an explicit new run may retry only after the shared evidence rule proves no paid work and no unresolved claim |
| Missing, partial, unpriced or uncertain evidence                                                              | Not successful coverage; lock the affected keys and emit non-submitting `unknown` gaps while unrelated requests may proceed                                    |
| Conflicting evidence                                                                                          | Refuse the affected evidence/index update; never pick one response or treat its keys as unseen                                                                 |

This trial path is deliberately stricter than the workshop's three-attempt
allowance: a paid failed request remains a gap until its bytes change. This
prevents a directory, partition or selector change from buying the same failure
again. A final response still passes the shared validators on every replay. An
invalid code is not grounds to buy another identical result.

Incomplete archives are never silently skipped. Retain each verified complete
line, unresolved key claim and reserve, and resume the original directory when
recovery remains possible. Unknown keys get non-submitting gap dispositions;
they do not block unrelated requests with valid evidence and available round
budget. Expiry never proves that a call was free or did not run.

Add `corpus classify reuse-unknown --root DIR --trial ID --evidence FILE` for an
operator to record irreconcilable expired results. The closed immutable record
binds the trial identity, verified submitted key list, retained input/receipt
hashes, expiry/recovery evidence digest and `reason: result_expired`. It marks
only missing outcomes `unknown`; complete paid results remain replayable. It
cannot create a settlement, release a reserve, clear a key claim or turn unknown
into zero cost. Missing proof of which keys were submitted refuses this
operation. Later provider evidence may resolve an unknown through normal
recovery while retaining the declaration. No operator note authorizes resending
an unknown key. OpenAI documents separate output and error files, unordered
result lines matched by `custom_id`, and default expiry after 30 days in its
[Batch results guide](https://developers.openai.com/api/docs/guides/batch#5-retrieve-the-results).
Local archives remain the durable evidence.

Deduplicate identical references to the same attempt before accounting.
Identical request bytes with multiple old attempts are an existing duplicate
payment, not permission to repeat it. Retain every charge. Prefer the earliest
verified final by provider batch creation time, then batch id and `custom_id`,
with failed attempts retained as history. Conflicting final decoded outcomes, or
conflicting result bytes for the same attempt identity, refuse the index; never
pick by input path order. Equal replayed outcomes may share provenance.

## Admission, costs and implementation

Under the root lock, rescan durable claims and the current round ledger, look up
every exact key, acquire all new key claims and reserve only the new submitted
items. Persist the frozen plan and claims before upload/create. Keep the
existing directory creator lock through dispatch; release the root lock after
its durable claim transaction. An interrupted claim blocks duplicate work until
evidence proves it never dispatched, using the existing recovery rule. An
unresolved or semantically incompatible key becomes a non-submitting gap;
reserve and submit only the remaining admissible keys. Corrupt identity or
conflicting evidence still fails the index update. Never erase a claim because
an output directory was renamed, a key rotated or a budget changed.

Keep original item indices in new `custom_id` values. Replayed and local items
are absent from `input.jsonl`, submitted counts and new settlement. If the new
submitted set is empty, count/upload/create are not called and the directory
settles with zero new cost. Reuse verified token counts by the same exact key;
conflicting counts fail. Preserve count-call evidence separately.

Replace implicit sibling-wide admission with a durable round record under the
reuse root. `--round ID` binds a mode, cap and registered trial identities; all
parts and both stages of that round share it. Freeze the round on each new
trial, never move an admitted trial to another round, and check registration,
claims and cap atomically. Reopening a round preserves its ledger; starting a
new round does not unlock any request key.

`--cap-usd` covers only that round's new settled spend plus its unresolved
reserves and proposed new reserve. Imported historical costs and reserves are
reported separately and do not consume a new round's cap. Current code fixes
maxima at 40 USD for labels and 175 USD for unseeded in
`openai_trial.go:OpenAITrialMaxCap`; retain those per-round maxima, with
unrecorded using the unseeded maximum. A round cannot mix cap modes. Raising a
round's cap within its mode requires an explicit invocation and durable update,
not a resume side effect. Unknown work charged to this round retains its reserve
and may exhaust that round, but it cannot poison other rounds or unrelated keys
globally. Keep historical cost, new spend, unresolved estimates and count-call
estimates separate; reuse has zero incremental cost. Original costs still count
in model comparisons and provider credit checks.

After the taxonomy identity prerequisite, implementation is an M slice for the
archive verifier/index and an M slice for admission/replay/round budgets, under
`apps/corpus/internal/classify/` and the matching
`apps/corpus/internal/cli/classify_trial_openai*.go` commands and tests. Reuse
`openai_trial_state.go`, `openai_trial_plan.go`, `openai_trial_results.go`,
`openai_trial_count.go`, `openai_trial_budget.go` and the pack readers; split
new index/claim code by concern. Land this before the selector slice. Tests must
cover paid failures, unknown dispatch, independent document reuse, multiple
projects, duplicate attempts, conflicting outcomes, partial captures, root-lock
races, crash points and changed policy with identical request bytes. Include
non-selected registered models in index tests while pack refuses unqualified
models; imported history above both mode maxima; an expired unknown batch with
unrelated work; same-round reserve exhaustion; and invalid round reassignment.
The fake provider must observe exactly zero Create calls for every recorded paid
or unknown key. Rollout and full verification are in the selection note.
