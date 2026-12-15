# Framework ranking as licensed editions grow

Keep [retrieval 2](frameworks-results.md#search) in service. Test retrieval 4
with unchanged free-only results. Licensed access uses dense rank, bounded
lexical credit, family grouping and priority for exact terminal references.

## Why retrieval 3 failed

With eight editions added, retrieval 2 passed public floors but failed the
licensed comparison. Retrieval 3 failed both public recall floors and the full
trial. Go replay matched 182 of 182 outcomes per recipe over 53 cases. The pin
fired on zero reviewed cases and one unverified case. Keep
[licensed metrics](frameworks-evaluation.md#case-sets-and-callers) private.

[Retrieval 2](../../internal/frameworks/serve/rank.go) takes each control's best
chunk independently in two global lists. Insertions lower `weight / (k + rank)`
or erase it at the cut. See the
[original RRF paper](https://cormack.uwaterloo.ca/cormacksigir09-rrf.pdf).
Retrieval 3 counted only free controls and a control's own edition ahead of it
in **both** lists. Many more controls could earn both contributions. Replay
found recoveries and larger losses from fusion. Even a dense leader outside the
lexical cut could lose to siblings earning a second contribution. Other editions
could crowd the page and change the first cosine enough to flip abstention.
Ties, filter placement and restricted fill explained none of the replayed
losses.

[Postings](../../internal/frameworks/serve/postings.go) already isolate body
BM25 by version. Only public records share document frequencies and mean length.
That can move reduced hits as editions grow. A full caller reads no reduced
records, so shared statistics cannot explain the full losses.

## Which ranking applies

Use the [release projection](frameworks-access.md#the-invariant) before filters
on every page. Ignore grants outside the release. Keep
[whole-query lookup](frameworks-results.md#inputs) first, unchanged.

- Without a readable licensed version use retrieval 2 unchanged. On identical
  inputs require identical ranking, scores, chunks, decisions and threshold.
  Growth can still move public ranks and calibration. Public losses block
  adoption.
- Otherwise use the licensed path even for mixed access and free-only filters.
  Grants can switch paths. Keep release and access bindings on caches and
  cursors. Never select a path from matches, body presence or filters.

Use the [shared loader](lexical.md#framework-postings-at-release-open) and
[exact scan](../../internal/frameworks/serve/collect.go). Search readable bodies
and reduced public vectors only, shared on the first path and local on the
second. No unreadable body may change work, timing class, errors or output.

## Terminal references

After a whole-query miss on the licensed path, try `<name> [<kind>] <citation>`
with optional leading prose. Use the
[gate's](../../internal/frameworks/serve/request.go) NFC uppercase view and one
or more ASCII spaces between fields.

1. Find literal codes and aliases across the release before filters. Require
   input ends or boundaries other than letters, digits, `_` and `-`. Discard
   strictly contained names. Require one span and code. Apply both filters to
   its versions. Never retry a shorter name if excluded.
2. A bare query adds only the optional public kind field. Keep punctuation. Only
   if the prefix contains a letter and ends at the name's left boundary, also
   try removing one final `?`, `.` or `!` from the whole suffix.
3. Match the entire citation by each allowed version's lookup rules. Collect
   `(code, citation_norm)` only from allowed public records. Omitted kind
   accepts any kind across versions. A supplied kind restricts matches to that
   exact public kind. Never retry a parent. Zero or multiple keys mean ranking.
4. Pin every matching version newest first, once per handle. Rank the original
   request normally, remove pinned handles and prepend pins before paging.
   Propagate errors. Hydrate pins as `lookup: true` without scores. With pins,
   answer on every page and count one lookup in calibration.

Test `Alpha Guide A.5.1` with and without `control`, each terminator and none,
bare and after prose `Explain`. Bare `CIS GCP Foundation 1.` must
[miss](frameworks-cis-benchmarks.md#identity-and-version-changes); after
`Explain` it pins an existing `1`. Test kind changes across versions, excluded
longer aliases, wrong kinds, two names, unknown children, conflicting parses,
padding, spacing, reduced hits, ranked fill, limit one and free-only parity.

## Dense rank and bounded lexical credit

On the licensed path intersect both filters before collection. Compute both
ranks and family counts only within those versions. Reduce chunks as in
retrieval 2, breaking maxima ties by lowest ordinal. A control without a
projected chunk stays lookup-only. Sort both arms by descending score, then
code, newest version, control order and citation.

1. Let `d` be the one-based global cosine rank over **all** such controls. A
   small edition gets no separate dense places. Keep the dense tail so passing
   the dense depth never erases a contribution.
2. Sort positive BM25 maxima. Let `l` be one plus the number ahead that are free
   or in the same version, counting each once. Scan with a free counter and one
   per licensed version. Free controls compare only with free controls. Without
   free versions use the control's version alone. This keeps a common reference
   where available and isolates lexical depth even across same-code additions. A
   small edition can still give a weak match a high lexical rank.
3. Keep the
   [inherited fields](../../internal/frameworks/build/retrieval_recipe.go) from
   [law recipe 3](../../internal/retrieval/recipe.go), `k = 60`,
   `dense_weight = 1`, `lexical_weight = 0.5` and both depths at 50.
   `routed_lexical_weight` remains unused law provenance. Compute in float64.

```text
R(r) = dense_weight / (k + r)
base = R(d)
floor = max(base, R(lexical_depth + 1))
credit = lexical_weight * max(0, R(l) - floor)
score = base + credit
```

Missing matches and `l >= d` earn zero credit. In invented ranks `(9, 3)` beats
an unboosted eighth since `(1/69 + 1/63) / 2 > 1/68`. Even `(17, 1)` falls short
since `(1/77 + 1/61) / 2 < 1/68`. Before grouping, `d >= 17` cannot reach the
top eight. Strong term matches with weak dense evidence can fall. Using only the
cut as floor rewards weaker lexical ranks and can displace the dense leader.
Keep the bound so even the best boost closes at most half the gap to first.

## Family order and snippets

Sort by descending score then lower `d`. Count each family's controls in that
order. List the first four from each family before fifth and later hits, keeping
score order within each pass. Keep `K = dense_depth + lexical_depth` across both
passes before pinning. Dense depth contributes only to this cap. Page the final
order under [continuations](frameworks-results.md#continuations). Return the
original score even after deferral. Hydrate the dense-winning chunk. It may omit
a lexical match elsewhere in the control. Reduced hits stay snippet-free.
Without pins use the first hit's best permitted cosine on every page. Empty
results abstain.

Use public [registry](../../internal/frameworks/registry/registry.go) codes.
Within `cis-benchmark`, `cisbench` followed by `debian`, `rhel` or `ubuntu`
starts a Linux code. Use `kubernetes`, `gke`, `eks`, `aks`, `oke` and
`openshift` stems after `cisbench` for Kubernetes. Otherwise group by code.
Review new codes. Bind every released code once in build 4's draft and measured
retrieval `families` array, `[code, group]` pairs sorted by code. Use
`cis:linux`, `cis:kubernetes` or the code itself. Verify against the frozen
registry at build and restored release identities at open. Reject any
difference.

Fix query, vector, route, licensed path and old projections. Added licensed
versions leave old lexical scores, ranks and cuts unchanged. At fixed `d` the
score and snippet stay fixed. New competitors can move `d`, invert hits or
trigger deferral. Excluded additions cannot move filtered ranks. Applying a
filter can reorder hits, so measure losses. Recalibration can move decisions.

Test invented siblings just inside and outside lexical depth, equal maxima,
separate chunk winners and mixed callers. Insert higher BM25 matches from a new
licensed version below them in cosine. Assert identical old scores and chunks,
then move entrants ahead in cosine and verify the bound. Require identical
filtered pages of hits at limit one across excluded additions, even with all
readable licensed versions filtered out. Check deferral after filtering.

## Alternatives and costs

- Scaling global depth moves the cliff and leaves reciprocal ranks exposed.
  Pooling bodies by code couples successive versions. Splitting public
  statistics alone misses full access. Applying the new rule to everyone risks
  the public baseline and loses direct comparability with its calibration.
- Dense alone gives no help to a close term match. Equal local winners across
  editions crowd results. An absolute cosine and BM25 blend with a frozen public
  reference already failed growth gates. The proposed bound uses no fitted
  scale.
- Per-code caps miss duplicates across products. Deferral preserves
  single-family order but can lift a weak hit above a relevant fifth result.

For `N` controls and `V` versions precompute version order. After chunk
reduction allow `O(N log N + V)` time and `O(N + V + K)` space. The second
public encoding costs one more sparse vector per public chunk plus temporary
statistics. No second embedding, per-version database scan, paid call, model or
service. Keep cancellation and the
[deadline](../../internal/frameworks/serve/search.go).

## Proof before adoption

1. Freeze one candidate, public fixtures, holdouts, pass rules, runtime and
   inputs before measurement. Use only free text, approved public fields and
   invented data for design and parameter choices. Run
   [both public calibrations](frameworks-evaluation.md#proposed-retrieval-4-calibration)
   per build. Full results can veto adoption. Never fit coefficients, names or
   exceptions to them. Freeze golden files, reviews, targets, labels and floors.
2. On the MacBook restore the signed predecessor and reproduce the two-edition
   and eight-edition trials separately. Verify predecessor binding, membership,
   old controls, chunks, document vectors and runtime differences. Replay 2 and
   4 on each restored pool through Go serving with pinned query vectors, both
   callers and modes at limit 8, negatives open only. Reconcile recipe 2 with
   recorded outcomes. Replay cannot prove historical query bytes.
3. Trace route, projection, maxima, ranks, cuts, credit, winning chunk, fill,
   first cosine and abstention by release and recipe. Cross old and expanded
   arms, isolate public statistics and remove entrants after fusion to
   distinguish displacement from inversions. Check the bound and both sides of
   each cut. Keep routing-only and fusion-only replays of 3 diagnostic and
   local.
4. Compare every candidate to the active signed report. Also compare candidate
   predecessor to each expansion and smaller to larger nested pools. Use the
   [paired rule](../../internal/frameworks/build/evaluate_previous.go) for every
   comparison, matching accepted positives by ID and unchanged target per case
   set. Require each comparison to pass separately. Never replace the signed
   predecessor. Same-pool comparisons with recipe 2 isolate recipe effects.
5. Require
   [paired balanced accuracy](frameworks-evaluation.md#proposed-paired-abstention-check).
   In each pool and mode require every accepted free target hit at eight by the
   free-only caller to hit at eight for full access and every mixed caller in
   the [invariant suite](frameworks-evaluation.md#release-invariant-check).
   Exercise the actual grants on the unmutated release. Fail errors and losses.
6. Require [all gates](frameworks-evaluation.md#floors) on each candidate. Check
   `floors` for both modes' recall@8 and MRR@8 and open abstention balanced
   accuracy. For both case sets and modes require empty
   `previous_diff.case_sets.*.modes.*.lost_hits`, no paired recall or MRR
   decline and no open hit lost to filtering. Require passing `case_sets` filter
   checks, `invariant`, `restored_edges`, `downstream` and `quality_pass`.
   Missing evidence or unavailable gated metrics block adoption. Keep reports,
   traces and timings
   [private](frameworks-access.md#licensed-material-and-where-it-may-be).

## Held-out growth and capacity

Hold back unseen product families and later editions, including same-code
additions. Add them separately and cumulatively in different orders. Require
identical final rankings for identical pools, the stated score stability and all
paired checks. Use independent free and synthetic fixtures for exact and
ambiguous references, hierarchy traps, negatives and semantic matches. Require
correct routes, negative abstention and answered new targets in the top eight in
both modes, including a clear new best match at rank one.

Run cross-family queries with more than eight near-duplicate editions across
codes in each of two synthetic families modeled on Linux and Kubernetes. Require
each family's declared target in the first eight, including after filters that
retain both. Test filters excluding a family's first four editions. The next
four take their slots. Also test a single-family query where all eight belong.
Stop on crowding. Any revision needs fresh holdouts and all gates again.

Require an independent, owner-adjudicated private CIS holdout before adoption.
The owner freezes fresh semantic questions, exact handles and clear first-choice
cases across products before seeing rankings. Apply the same new-target tests
above as a separate adoption decision. Keep it outside golden files, release
metrics and calibration. No agent adjudication.
[Unverified positives](frameworks-cis-benchmarks.md#verification-and-limits)
remain diagnostic. Never reuse a spent holdout for a revision.

Before adoption measure both recipes locally on 15 existing versions plus 43 CIS
editions and again at 60 or more. Add distinct synthetic licensed codes at least
as large as the largest edition by posting count. Time cold and warm open from
pointer change to readiness. Record peak and retained reservations, including
temporary counts, statistics and both public encodings. Refuse loads above 256
MiB. Measure heap and RSS separately. Run the
[mutation suite](frameworks-results-invariant.md#tests) with page, cache, trace,
error and calibration comparisons and full positive controls. Measure base
restore plus one copy per free-only and mixed caller at
[actual concurrency](../../internal/frameworks/evaluate/invariant.go). Record
per-copy and total time, peak disk including WAL, RAM, connections and cleanup.
Require completion within available resources and existing deadlines. Estimates
or skipped callers cannot pass.

With law active require [host budgets](budgets-host.md#host-memory-estimates)
for activation, disk and search p95 at most 1 s and p99 at most 2 s at two
requests per second for five minutes. Test cold and warm calls, maximum pages
and filters. Use synthetic scale before clearance. Repeat on the cleared release
before exposure.

## Reader-first delivery

Only build/retrieval `2/2` is signable until the writer commit. Reject `3/3`,
diagnostics, mixed pairs and unknown versions everywhere outside local trials.
Keep retrieval 2's closed shape. Version 4 adds only `families` and
`abstention.entitled_threshold` and binds both paths and fixed values. Keep
`source.recipe_version` as law provenance. Bind the draft to calibration and
build hashes. Check both thresholds, family map, measured recipe, calibration,
build, release row, restored dump, report bindings and signed manifest together.
Schema, chunk, lexical, evaluation, report and shared dense formats stay
unchanged.

1. Follow the [reader-first order](next-recipe-delivery.md#shared-release-order)
   independently of [law numbering](retrieval-recipe-serialized.md). Ship an
   ordinary bridge reading both versions across build, serving, calibration,
   evaluation, Go verification, Python signing and host verification, restore
   and rollback. Share valid and invalid fixtures. Advertise only `[2, 4]` for
   retrieval via the unchanged [frameworks probe](frameworks-release.md#host).
   Keep old writers. Test `4/4` reader success and upload and signing refusal.
   Prove retained results, cursors and calibration unchanged.
2. Record green commit and signed image sequence. In a separate ordinary release
   [raise and confirm the floor](release-floor.md#contract-rollout) with old
   writers. Prove interrupted recovery and refusal below the floor.
3. The primary confirms the stored floor off-host against the bridge sequence
   before merging the writer commit. Only that commit enables writer 4 and adds
   `4/4` to the upload and signing allowlist beside `2/2`. The offline build
   adds no host contract entry and makes no runtime host read. Rebuild cleared
   inputs under a fresh ID, calibrate, restore and evaluate against the active
   signed report. Require exact-commit green CI before
   [ordinary frameworks signing and activation](frameworks-release.md#upload).
   The shared embedder stays unchanged, so no image pair is needed. Verify
   pointers and recipes off-host. Preserve the prior permitted release for
   rollback by re-signing at a new sequence. Never rewrite signed artifacts.

**Owner approval.** Approve access-dependent ranking, the wider terminal grammar
and all-version pins, separate calibration, family grouping and deferral, and
the private holdout. Require
[publication clearance](frameworks-cis-benchmarks.md#publication-boundary) per
edition. Keep the entitlement flag and grants unchanged. Never upload, sign or
promote a trial.
