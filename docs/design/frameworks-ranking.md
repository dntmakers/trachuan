# Framework ranking as licensed editions grow

Proposed retrieval 3 pins explicit citations and ranks each control against free
controls and its own edition. Keep [recipe 2](frameworks-results.md#search)
until measurement proves the change.

## Why results move

[Postings](../../internal/frameworks/serve/postings.go) already compute body
BM25 statistics separately for each version. Only public records share document
frequencies and mean length. The
[projection](frameworks-access.md#the-invariant) selects one index per version.
A full caller searches no public records, even when the target is free. Changing
public statistics alone cannot explain a change in that caller's ranks.

[Ranking](../../internal/frameworks/serve/rank.go) takes the best chunk per
control independently for cosine and positive BM25. Each arm orders controls
across all versions before its depth cut. An entrant above an old control
reduces its `weight / (k + rank)` contribution or removes it at the cut. Unequal
shifts can reverse two old controls, even siblings in a version with unchanged
vectors and postings. A strong entrant in both arms can also push a surviving
control off the page. The law engine's grouping and document cap play no part
here. See [fusion](retrieval-recipe.md#candidate-sql-and-ranking) and the
[original RRF paper](https://cormack.uwaterloo.ca/cormacksigir09-rrf.pdf).

[Filtering](../../internal/frameworks/serve/rank_filter.go) projects that order
before appending unseen restricted hits. Filtering out the entrant preserves an
inversion. A new first control also changes the cosine used for abstention at a
fixed threshold. [Evaluation](../../internal/frameworks/evaluate/cases.go)
checks the exact handle and the answer decision separately. A page can contain
the target and still abstain.

## Citation precedence

Keep [whole-query lookup](frameworks-results.md#inputs) first, including code
before alias, scheme validation and filter intersection. A case name that
suggests a citation proves nothing about the route. Trace the actual branch in
[search](../../internal/frameworks/serve/search.go). A successful lookup cannot
lose to fusion.

On a miss, look for one explicit reference in prose to pin above ranked hits.

1. Use the [query gate's](../../internal/frameworks/serve/request.go) NFC
   upper-case view. Find literal codes and registered aliases bounded by input
   ends or non-letter, non-digit characters other than `_` and `-`. Resolve
   longest spans first by rune count. Discard contained names, so a longer
   product alias wins over its base. Prefer code over alias on identical spans.
   Reject crossing overlaps, conflicting identities or multiple surviving spans,
   even names without citations. Never retry a shorter name on failure.
2. After the name require ASCII space, skip further ASCII spaces and take the
   next non-whitespace token. Join subsequent tokens across ASCII spaces only
   while either side of the gap touches `.`, `-`, `/` or an opening parenthesis,
   or the next token starts with `)`. Stop after an attached period when the
   next token starts with a letter. Consume the whole chain before resolution.
   Treat `1 . 1` as one reference. Never retry its parent on a miss.
3. Require an ASCII digit in the citation. Try the complete spelling first. If
   unmatched, retry once without a single terminal `.`, `,`, `:`, `;`, `!` or
   `?`. Preserve parentheses and internal punctuation. Strip a period only if
   prose includes a letter before the name or after the citation. This keeps an
   invalid standalone benchmark `fw-alpha 1.` on the search path. Apply the same
   validation and ASCII-space removal as whole-query lookup, including the
   [benchmark grammar](frameworks-cis-benchmarks.md#identity-and-version-changes).
   Serving does not strip OSCAL zero padding. Only
   [case resolution](../../internal/frameworks/relate/resolve.go) applies that
   rule here. Never infer a padded match from a golden target.
4. Resolve one `(code, citation_norm)` against public identities before filters.
   Intersect matching versions with both filters. Ambiguity, invalid syntax,
   bare identifiers, unknown references and empty intersections fall through to
   ordinary search with original query bytes and filters.

Whole-query lookup returns only matching controls newest first without
embedding. Prose pins just the newest matching allowed control first. Run normal
ranking once on the full original question, including the pin in arm ranks when
present. Exclude its handle from heap and restricted fill, reserve one of `K`
positions for it and append ranked hits from any allowed framework. Page this
single sequence. Never repeat the pin. Propagate ranking errors.

Both routes answer without abstention on every page and count as lookups in
calibration. Set `lookup: true` without score only on exact hits. Hydrate those
by [control](../../internal/frameworks/serve/hydrate.go) and ranked hits by
winning chunk with score only, preserving page order. A
[heading](../../internal/frameworks/build/chunk.go) can lack body chunks. Its
pin and answer stay identical across access sets.
[Serialization](../../internal/frameworks/serve/types.go) omits empty snippets.
Reduced hits omit private fields. Never synthesize a zero score.

Test two hierarchy traps. `explain fw-alpha A.5.1.99` with a nonexistent child
runs ordinary search without pinning its parent.
`which steps implement fw-alpha A.5.1?` with a real parent pins it and must keep
the fixture's relevant child and related control on page one at limit 8. Test
spaced numbers, longer aliases, multiple names, padded identifiers and
pagination at limit one.

## Competition on free text and within an edition

Use [exact collection](../../internal/frameworks/serve/collect.go) and the
existing chunk maxima. Sort each arm once by score and its current total tie
order before truncation. Exclude nonpositive lexical matches. Rank equals one
plus the count of preceding controls that are free or in the same version. Count
each control once. Scan with a free counter and one per licensed version. Only
licensed candidates add their local counter. No version gets an automatic place.
Without free versions use global ranks. Test this on synthetic data. Public
calibration still needs positives.

Apply existing depths to these ranks. Keep `k`, `dense_weight`,
`lexical_weight`, absent-arm zero, chunk contribution sums and ordinal ties.
Retain `rrf.routed_lexical_weight` as unused law provenance, including for prose
fill. Only positive fused scores enter ranked results. Order by descending fused
score, best permitted cosine, then best permitted BM25 (zero for no match), all
before truncating the result list. Use the existing code, newest version and
control key only on identical evidence. Apply this comparator to heap selection,
final sorting and restricted fill. Test distinct versions with equal reciprocal
ranks and opposing code and evidence orders.

Let `K` be the sum of arm depths. Rank across the caller's projection. Apply
both filters **before** heap selection. Keep the best `K` controls including any
pin. If filters exclude versions and space remains, append unseen hits from
restricted global arm ranks on the same chunks up to `K`. Use the placing pass's
score and chunk. Page the resulting sequence under
[continuations](frameworks-results.md#continuations). Removing disallowed rows
can only advance an allowed open hit. Fill never precedes one. Only searches
without lookup use the first control's best permitted cosine for abstention.

Fix query bytes, vector, route, existing versions and a nonempty free pool.
Under full access, each added licensed control increments only its own version's
counter. Old controls retain arm ranks, cut membership, scores and chosen chunks
before the final cap. This excludes restricted fill, changed names or free
versions and reduced records with changed public statistics. For every caller,
counters and ties see only the chosen projection. No unreadable body changes a
score, candidate, lookup, threshold, cache partition or timing class. No finite
page can retain every hit against arbitrary stronger entrants. A paired loss
still blocks adoption.

## Alternatives and costs

- Splitting public BM25 statistics by version could reduce drift for reduced
  records. Small editions give noisy frequencies. This cannot fix full access.
  Pooling body statistics across versions breaks isolation.
- Citation precedence alone leaves semantic queries and inversions exposed.
- Reject the absolute blend of cosine and BM25 with a frozen public reference.
  It failed gates even comparing growth under the same rule. Wider global arms
  alone still let insertions change reciprocal weights.
- Per-code caps miss near-duplicates across products. Round-robin can promote
  weak evidence. The proposed ranks avoid fitting a scale but small editions
  face fewer peers. Test crowding explicitly before adding a family policy.

For `N` controls and `V` versions, precompute version order. After chunk
reduction the arm sorts and heap need `O(N log N + N log K)` time and
`O(N + V + K)` space. Bound name matching by the existing query limit and
registry. No second embedding, per-version database scan, new service, paid call
or model. Keep cancellation and the
[search deadline](../../internal/frameworks/serve/search.go).

## Proof before adoption

1. Freeze one candidate, public fixtures, holdouts, pass rules, runtime and
   inputs before measurement. Use only free text, approved public fields and
   invented data for design and parameter choices. Run
   [public calibration](frameworks-evaluation.md#the-measured-recipe)
   independently per build. Only the threshold varies. Full results can veto
   adoption. Never fit coefficients, names or exceptions to them. Freeze golden
   files, reviews, targets, labels and both floor files.
2. On the MacBook restore the signed predecessor and reproduce the two-edition
   and eight-edition trials separately. Verify predecessor binding, membership,
   old controls, chunks, document vectors and runtime differences. Replay both
   recipes on each restored pool through Go serving with pinned query vectors,
   both callers and modes at limit 8, negatives open only. Reconcile recipe 2
   with recorded outcomes. Replay cannot prove historical query bytes.
3. Trace route, maxima, ranks, cuts, winning chunk, fill, first cosine and
   abstention by release, recipe and projection. Cross old and expanded arms,
   isolate public statistics and remove entrants after fusion to distinguish
   displacement from inversions. Routing-only and fusion-only runs diagnose
   effects. Never select variants on full results.
4. Compare every candidate to the active signed report. Also compare candidate
   predecessor to each expansion and smaller to larger nested pools. Use the
   [paired rule](../../internal/frameworks/build/evaluate_previous.go) for every
   comparison, matching accepted positives by ID and unchanged target per case
   set. Require each comparison to pass separately. Never replace the signed
   predecessor. Same-pool comparisons with recipe 2 isolate recipe effects.
5. Pairing skips negatives and abstention. Compare `cases[].case_sets`
   separately for `public` and `licensed` using
   [membership](../../internal/frameworks/build/evaluate_metrics.go) in both
   reports. Require accepted status in both, equal ID, target and label, and
   identical frozen questions. Public excludes licensed positives even when
   free-only outcomes exist. Report status, membership and target changes apart.
   Newly accepted cases enter current gates only. Never require a prior outcome
   for them or pair rejected, out-of-release or unverified rows. For eligible
   pairs fail missing or errored outcomes. Count both flips by class and mode
   (negatives open only). Reject new false abstentions on positives and false
   answers on negatives. A weaker first cosine or higher threshold can cause the
   former, the reverse the latter. Trace route changes separately. Replay the
   old threshold for diagnosis only.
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
retain both. Also test a single-family query where all eight belong. Stop on
crowding. Only if this public trial requires a cap, review and freeze a new
candidate before fresh holdouts. Repeat all gates.

For that test and conditional variant, group all versions by public
[registry](../../internal/frameworks/registry/registry.go) code. Within
`cis-benchmark`, group codes beginning `cisbench` followed by `debian`, `rhel`
or `ubuntu` as Linux. Group `kubernetes`, `gke`, `eks`, `aks`, `oke` and
`openshift` stems as Kubernetes. Other codes retain their own group. Freeze
exact code membership from that rule at build, review new codes and bind the
mapping in the replacement recipe. Never use body similarity or editorial
labels. Project to allowed versions and remove the pin first. In fused order
count only remaining controls. Defer each family's fifth and later hits behind
all families' first four, retaining order within each pass. Use pass then fused
order for heap selection. Carry counts into deduplicated restricted fill, which
stays last. Test filters excluding a family's first four editions. The next four
take their slots. Single-family order survives.

Require an independent, owner-adjudicated private CIS holdout before adoption.
The owner freezes fresh semantic questions, exact handles and clear first-choice
cases across products before seeing rankings. Apply the same new-target tests
above as a separate adoption decision. Keep it outside golden files, release
metrics and calibration. No agent adjudication.
[Unverified positives](frameworks-cis-benchmarks.md#verification-and-limits)
remain diagnostic. Never reuse a spent holdout for a revision.

Measure all 15 existing versions plus all 43 CIS editions locally. Record peak
and retained partition reservations, including temporary posting counts,
statistics, encoded vectors and any new lookup structures. Refuse any load above
256 MiB. Measure actual heap and RSS separately. Run the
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

Only frameworks build 3 with retrieval 3 and retained build 2 with retrieval 2
are valid. Keep retrieval 2's closed fields, changing `version` to bind the new
rules. Preserve `source.recipe_version` as law provenance. Bind the draft to
calibration and build hashes. Check measured recipe, calibration, build, release
row, restored dump, report bindings and signed manifest together. Reject mixed
pairs and unknown versions. Schema, chunk, lexical, evaluation, report and
shared dense formats stay unchanged.

1. Follow the [reader-first order](next-recipe-delivery.md#shared-release-order)
   independently of [law numbering](retrieval-recipe-serialized.md). Ship an
   ordinary bridge reading both versions across build, serving, calibration,
   evaluation, Go verification, Python signing and host verification, restore
   and rollback. Share valid and invalid fixtures. Advertise both versions via
   the unchanged [frameworks probe](frameworks-release.md#host). Keep old
   writers and prove retained results, cursors and calibration unchanged. A
   local measurement may build with writer 3 only through
   `corpus frameworks build <rel> --trial-retrieval-3`; a resumed trial run
   passes the same option. Uploader and signer share one signable set of version
   pairs, 2/2 until the enabling commit adds 3/3, and refuse any other pair in
   the sidecars or the dump's release row, so no trial build is uploaded or
   signed early.
2. Record green commit and signed image sequence. In a separate ordinary release
   [raise and confirm the floor](release-floor.md#contract-rollout) with old
   writers. Prove interrupted recovery and refusal below the floor.
3. The primary confirms the stored floor off-host against the bridge sequence
   before merging the later commit enabling writer 3. The offline build adds no
   host contract entry and makes no runtime host read. Rebuild cleared inputs
   under a fresh ID, calibrate, restore and evaluate against the active signed
   report. Require exact-commit green CI before
   [ordinary frameworks signing and activation](frameworks-release.md#upload).
   The shared embedder stays unchanged, so no image pair is needed. Verify
   pointers and recipes off-host. Preserve the prior permitted release for
   rollback by re-signing at a new sequence. Never rewrite signed artifacts.

**Owner approval.** Approve prose lookup, free comparison pool and private
holdout before adoption. Require
[publication clearance](frameworks-cis-benchmarks.md#publication-boundary) per
edition. Keep the entitlement flag and grants unchanged. Never upload, sign or
promote a trial.
