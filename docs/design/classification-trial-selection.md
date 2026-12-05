# Select unrecorded classification articles

Proposed companion to [trial reuse](classification-trial-reuse.md). Add
`--select unrecorded:I/N --reuse-root DIR --round ID` to
`corpus classify trial-openai`. First apply the
[taxonomy identity split](classification-taxonomy-identity.md). Keep
`labels:FILE` and `unseeded:I/N` for their existing purposes; every newly
prepared paid trial still uses the same request deduplication guard.

## Selection

Use the existing `VisitEligibleArticles` rule in one repeatable-read, read-only
source transaction. Load country, release, build input and build recipe hashes,
full taxonomy version, separate tree/override hashes, ordered active menu and
article triples `(document key, anchor, taxonomy.OwnTextSHA256(text))`.
Eligibility excludes fragments and seeded, inherited or manual articles,
including manual exclusions. Assignment rows marked `llm` do not themselves
prove paid coverage.

Resolve the target model/effort recipe and policy, then read the verified reuse
index. Only production article records with the same country, proven tree
identity and normalized classification policy may exclude a triple. Do not
exclude by key/anchor alone, successful code count, file name, current LLM
assignment or label membership. Recorded failures and local skips count under
the table in the reuse note. Reference records stay out of this coverage union,
even though their exact request bodies may be replayed by the request guard.

Two equal triples with equal validated outcomes and document dependencies
collapse with all provenance retained. The same triple with conflicting outcomes
or incompatible document evidence under one policy stops selection. Different
own-text hashes are distinct historical versions, not a conflict. Inactive
taxonomy codes fail verification; a different tree/policy is not coverage for
this run. An overrides-only edit preserves tree identity and replay
compatibility when the menu is unchanged, while target eligibility reflects the
edit. A changed model requires evidence under that model. A key with
incompatible semantic reuse gets a non-submitting `reuse_incompatible` gap; an
unresolved paid key gets `unknown`. These do not abort unrelated requests or
count as recorded coverage.

Compute `remaining = eligible - recorded`. Then apply the existing document-key
hash partition to `remaining`: one document stays in one of at most 64 parts,
with no renumbering after exclusions. Sort by document key and anchor. Keep the
base eligible count, recorded count and remaining count for the part, including
skipped outcomes by reason. These counts describe coverage, not evaluation.

Build document requests only for documents with at least one remaining article.
Build the same full document request shape as today; never remove context merely
because most articles are already recorded. Look up the exact encoded body
before token counting or admission. A verified document-only archive can supply
its families. A changed document body receives a new key; a changed release or
partition with identical body receives no new call.

Build article requests only for remaining articles, using the replayed or newly
verified family result and existing chapter/group/split rules. Filter before
packing groups, but preserve original planned item indices after request-level
replay. Request reuse requires identical body bytes and the exact same ordered
anchor set; do not add subset-anchor matching or synthesize provider responses.
Changed text is new coverage; truncation that accidentally leaves identical
request bytes still triggers request replay and the current source-triple
binding, not another payment.

## Frozen selection

Before any count call, persist canonical `selection.json` in each new trial.
Version 1 contains country, release, source build hashes, full taxonomy version,
`taxonomy_tree_sha256`, `taxonomy_overrides_sha256`, normalized policy hash,
round id, selector mode and part, the base eligible triples for that part,
excluded triples with recorded outcome/provenance references, and selected
triples. Include the sorted distinct document keys and counts, the immutable
reuse-index digest, referenced set/archive digests, and the selection algorithm
identifier `unrecorded/1`. Store no raw text in this file.

`selection_sha256` hashes these exact canonical bytes. `state.json` version 3
and `plan.json` bind that hash. New family/article outputs bind it through their
selection metadata. Keep `labels_sha256` for actual label pins in label mode; do
not overload it with the new filtered identity. Legacy state versions retain
their old `UnseededBuildHash` definition and never gain retroactive evidence.
The article stage requires the document stage's exact selection hash, model,
effort and verified family output hash.

New plans record, for each item, exactly one disposition: submitted, replayed
with an immutable evidence reference, local skip with its reason, or a
non-submitting blocked gap (`reuse_incompatible` or `unknown`) with the exact
key claim or opaque history reference that prevented submission. Selected
anchors must be covered exactly once across those dispositions. The uploaded
JSONL contains only submitted items. Version the plan and offline verifier
together, including local-only document and article plans with no dummy request.
Freeze enough source selection metadata to verify new archives without the old
source database; retain the original build identity and input manifests that
were verified at selection time.

On resume, re-read the frozen selection and its bound evidence. Recomputed
selection is permitted only before the plan is admitted. Once admitted, verify
the named build identity if the source is accessed, never select against the
newest release or silently subtract new history. New records added to the reuse
root do not change this trial's selected set. The root admission guard still
checks new keys under lock before their first dispatch; a newly found duplicate
before admission requires replanning, while an existing durable claim owns the
admitted request. A changed part, target build, policy, supplied frozen index
digest or selection bytes refuses resume. Growth of the root's current index is
allowed; the admitted plan continues to name its original immutable index.
Collection of already-dispatched work continues without a source database, as
today.

An empty selection is successful. Write the frozen selection, empty plan,
manifest-bound empty output and zero-new-cost settled state. Do not require a
nonempty document selection or item zero, and never make count, upload or Create
calls. Preserve the exclusion proof so pack can distinguish complete reuse from
missing work. Dry-run prints the same selection/counts and a zero reserve.

## Publish the union

Filtering alone is insufficient: the resulting classification set must carry
both retained outcomes and the newly recorded delta. Add
`corpus classify pack CC TARGET_REL --selections DIR --reuse-root DIR --baseline DIR`
for union packing. It accepts frozen selection manifests instead of requiring a
paid directory pair for every formerly nonempty unseeded part. Resolve their
recorded set/index references through the same verified reuse root, not
arbitrary caller-supplied outcome files. Verify all parts, including empty
parts, against the target build and the same eligibility/partition function.
Require an exact, disjoint union of retained triples and selected
outcomes/dispositions. A missing required reference or a selected anchor with no
explicit disposition fails pack. A verified v1-set reference does not require
its old paid archive. Explicit `unknown`/`reuse_incompatible` dispositions
become unassigned gaps, never inferred empty responses; retain their request
locks and do not count them as coverage on the next selection. Discard
historical records outside the target eligible set from the new set, but retain
their source archives and earlier sets.

Use classification-set version 2 for this combined provenance. Keep top-level
`target_build` with country, release, build input/recipe hashes and full
taxonomy version. Add the tree/override hashes, normalized policy and
qualification inputs, a sorted source-build list, document outcomes keyed by
evidence digest, and article records that each name `document_evidence_sha256`.

Provenance is a closed tagged union. Archive evidence uses `kind: trial_archive`
with index/archive digests, original recipe, request/attempt ids and result
binding; a local skip instead uses `kind: local_plan` with its verified plan and
disposition. Retained v1 outcomes use `kind: set_v1_sha256`, the published set's
digest, document key and, for an article, its exact triple. Resolve that digest
with the v1 reader, validate its canonical bytes and policy/tree bridge, then
require equality with the referenced packed document/article outcome. This
variant proves pack-verified outcomes only, not raw attempts or charges, and
requires neither old archives nor an invented local plan. Copy the verified
source set into `references/sets/<digest>.json` in the v2 artifact; the main
record binds that digest, and the reader verifies those exact bytes before
conversion. Build needs no live reuse root. This variant references v1 only,
with no recursive v2 references. Apply the existing per-set size bound to every
member and the aggregate copied members. Read only the named variant fields;
mixing variants fails.

Blocked gaps use `kind: blocked_request` with reason, request key when known,
claim/index digest or opaque v1-history reference, and target triple. Validate
the blocking evidence but require no provider result. Hash each canonical
document evidence record, excluding filesystem locators. Each article retains
its exact triple, outcome or gap disposition, and original provenance. A new
outcome for another article in the same document must not overwrite the older
article's family dependency. One document may therefore have several
historically verified outcomes; each article references exactly one.

Update `classification_set.go`, `openai_pack_set.go`, `openai_pack_output.go`
and `openai_pack_verify.go`, and the build's classification matcher together.
Dispatch on wire version first. Verify digest, closed shape, original hashes and
canonical bytes on that version's exact wire type before converting to the
shared in-memory representation; never marshal converted v1 data as v2 for the
canonical check. Historical bytes and digests stay unchanged. Reject
missing/conflicting document references, duplicate current triples and an
article whose family codes fail against its referenced document. The matcher
still matches target articles by exact triple and active tree, then applies
current eligibility. Extend the closed unassigned-reason list with `unknown` and
`reuse_incompatible`; no raw trial file enters build.

The three pinned qualification references and staged quality floors remain
unchanged. A pack cannot use partial production coverage as new qualification
evidence. A different model still needs its own evaluated, independently
qualified policy before its assignments can publish. No serving or host schema
change is needed; build/eval recipes identify use of set version 2.

## Implementation, checks and rollout

After taxonomy identity, reuse verification and round admission slices, deliver:

1. M slice, selector and resume: own `apps/corpus/internal/classify/` selection,
   trial state/plan/article/document builders, and
   `apps/corpus/internal/cli/classify_trial_openai*.go`. Add the filtered mode,
   immutable selection, empty selection and offline replays together.
2. M slice, combined publication: own the classification set/pack files,
   `apps/corpus/internal/stage/build/classification_*.go`, classify/eval gate
   readers, tests and corpus operator documentation. Add version 2 reads before
   producing version 2 sets; retain old set fixtures.

Use synthetic archives and a fake provider. Prove unchanged triples are excluded
for every recorded outcome, changed text is selected, taxonomy/model/policy
changes do not borrow coverage, and identical document bytes cause no call
across releases or parts. Cover two articles of one document bound to different
historic family outcomes; prove union packing retains both correctly. Exercise
partial archives, same-attempt corruption, policy conflicts, changed index
contents, same manifest with relocated archives, concurrent equal requests,
crashes before/after durable claims and an entirely empty selection. Include an
overrides-only edit; a v1 set with no archives or source build; same-model
opaque history that must block resubmission; a forged v1 provenance reference;
and a blocked key beside a request that proceeds. Check top-level target build
and version-specific canonical verification.

Resume must preserve exact selected triples, submitted indices and spend. Assert
failed/missing proof never becomes an empty selection or a new paid call.
Round-trip both set versions through build matching and staged gating. The
current model's stored reference predictions must score identically after reuse.
Run `go test ./apps/corpus/internal/classify ./apps/corpus/internal/cli`,
touched build/eval unit tests, `make test-integration`, `make test-proof` and
`make pre-push`. All provider calls in these tests are fake; the design requires
no paid validation round.

Before the next paid round, index all retained archives and published sets,
recover incomplete evidence or record irreconcilable expiry with per-key locks,
and dry-run the target selection. Back up the reuse root, archives, verified
taxonomy/source bindings and sets together. Report historical charges and
unknown estimates when checking provider credit; only the current round's new
spend and reserves consume its cap. Ship the compatible worker and pack readers
before enabling the new selector and publishing the combined set.

Rollback stops new dispatch and resumes only collection/replay with a compatible
reader. Keep the index, claims and paid evidence. An older writer that ignores
the root is not a safe spending rollback. Existing version 1 sets and previously
signed releases remain usable; rolling serving back never deletes newer paid
results. No owner decision is needed for the technical selection policy; archive
access or funding remains a real operational prerequisite when a run needs it.
