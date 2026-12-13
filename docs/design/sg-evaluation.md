# Singapore evaluation and recipe contracts

Proposed for [country evaluation](countries.md#evaluation) and
[SG signing](countries-release.md#signing-and-verification). Require the
[ADR 0019](../adr/0019-singapore-second-country.md) approvals before activation.
Use trusted dispatch country and a closed registry in both Go and Python. Reject
unknown, repeated, missing, case-varied, mistyped or extra members and
non-finite numbers. Booleans are never numbers. Permit null only where stated.

## Serialized recipes

The only SG tuple is country `sg`, report `5`, scorer `agent-eval/6`,
`retrieval_recipe_version:6`, retrieval `6`, lexical `3`, chunk `4` and the
[shared dense pair](countries.md#english-retrieval). These numbers identify
proposed SG policies exclusively. Keep
[VN pairings](retrieval-recipe-serialized.md), legacy readers, activation
conditions and byte hashes unchanged. Neither the VN recipe 5 proposal nor SG
extends any VN allowlist implicitly. Match the whole tuple even where individual
versions are recognized. No version ranges.

Serialize each object in the field order below with compact UTF-8 Go
`encoding/json` struct encoding, no final newline. Each line within an object
continues the same field list. Literal numbers without a decimal point are JSON
integers. Braces denote nested objects. The names `T` and `H` stand for the
[calibration](calibration.md) threshold as a finite binary64 number in `[-1,2]`
and its artifact SHA-256 as a lowercase 64-hex string. Verify both against the
SG calibration bytes for that build. Only the draft policy omits `threshold` and
`calibration_sha256`. Pin the status before computing its hash.

**Retrieval** uses exactly these fields and values in order.

- `version:6`, `dense_depth:50`, `lexical_depth:50`.
- `ann:{pool_min:400,pool_multiplier:24,ef_max:1000,iterative_scan:"strict_order",plan_cache_mode:"force_custom_plan",max_scan_tuples:20000,scan_mem_multiplier:1,fallback:"exact"}`.
- `rrf:{k:60,dense_weight:1,lexical_weight:0.5,routed_lexical_weight:1}`.
- `ties:"score-id"`, `routing:"sg-instrument/1"`, `group:"edition-anchor/1"`,
  `reducer:"max"`, `hydrate_multiplier:8`, `document_cap:5`,
  `non_current_tail:2`, `backfill:"demoted-order"`,
  `family_collapse:"sg-family-cap/1"`.
- `context_scope:"sg-edition-pools/1"`, `validity:"sg-version-dates/1"`,
  `default_in_force_only:true`, `query_gate:"sg-latin-or-reference/1"`,
  `evidence:"sg-ordered-spans/1"`, `evidence_rune_cap:14000`, `relation_cap:20`,
  `relation_evidence_rune_cap:1000`.
- `abstention:{statistic:"first-group-best-member-cosine",threshold:T,status:"old-product+development",calibration_sha256:H}`.

Omit `sibling_merge`. Apply `document_cap` to the instrument family across
editions. Use [SG pools](countries.md#sg-candidate-pools) and
[dated selection](sg-provisions.md#dated-selection) before ranking. The
retrieval object's `non_current_tail` is a policy field. Research overrides on
report records remain forbidden.

**Lexical** uses `version:3`, `algorithm:"bm25-sg-en/1"`,
`input:"content-space-prefix"`, `normalization:"nfc-lower/1"`,
`tokenizer:"unicode-letter-digit/1"`, `hash:"fnv1a32"`, `dimensions:1048576`,
`k1:1.2`, `b:0.75`, `query:"hashed-presence"`, `collision:"sum-document"`. Use
the [English normalization](countries.md#english-retrieval) for both sides.

**Chunk** uses `version:4`, `rough_count:"max(1,runes/2)"`, `body_limit:512`,
`minimum_runes:1`, `traversal:"sg-edition-preorder/1"`,
`parent_lead:"sg-ordered-context/1"`,
`sharding:"sg-run-sentence-word-character/1"`, `dedup:"edition-anchor-span/1"`,
`outside_articles:"own-text"`,
`prefix_fields:"sg-title-code-labels-ancestors-term-headers/1"`,
`prefix_field_limit:220`, `prefix_number_limit:128`,
`date_normalizer:"sg-civil-date/1"`, `listing_only_doc_types:[]`. The SG minimum
preserves short substantive [items](sg-provisions.md#storage-and-chunking).
Review this country-specific exception to the VN minimum in
[budgets](budgets.md#indexing) before enabling the writer. Never truncate text
at a prefix or token limit.

Hash exact serialized bytes using SHA-256 for `recipe_hash_inputs` entries
`retrieval`, `lexical` and `chunk`. Re-encode SG chunk fields in order after
JSONB storage. The separate workshop [chunk stage hash](chunk.md) uses the
NUL-separated components `chunk`, `sg-provision/4`, compact chunk JSON. Keep
`query` and `document` compact inputs and hashes unchanged. Require exactly
these five names in the input map and report `recipes`. Check raw strings,
strictly decoded objects, digests, release row, build, calibration, report and
signed manifest against each other. Never trust only a report hash or object
comparison. Use shared golden bytes including threshold number encoding.

Select by country in Go constructors, stage planning, `release-row`, engine
open, calibration, `evaluation/run.go`, current and previous report readers and
`previous_pairing.go`. Replace VN-only version switches on the SG path. Apply
the same registry to `deploy/github/corpus_recipes.py`, `corpus_comparison.py`
including `versions` and `same_recipes`, manifest checks, previous report
binding, host verification and probes. Only after validating both complete
tuples may comparison ignore the calibration digest under the existing tolerance
rule. Never ignore policy, status or threshold differences.

## Fixture storage

Keep question text and free-form notes out of Git, reports and evidence. Under
private `work/eval/sg/` store `legacy.json`, `development.json`,
`warning-cases.json` and `development-previous/<private_sha256>.json`. Check
private arrays with the [case grammar](evaluation-fixtures.md) and
[warning rules](evaluation-warning-cases.md) before scoring. In the trusted
`apps/corpus/internal/evaluation/testdata/sg/` tree mirror these paths under
`projections/` with exactly one closed projection per private file. Retain the
prior development projection under its private digest in the revising commit.
Use the existing first-appearance and revision-order rules on trusted main.

Each projection has exactly `version:1`, `country:"sg"`, `kind` (file stem,
`development` for history), `private_sha256` and ordered `cases`. Use the
compact encoding above for generated bytes. Hash original private bytes and
exact projection bytes independently. All digests are lowercase SHA-256 hex.

- Legacy and development rows contain exactly `id`, `tags` (empty for legacy),
  `expected_citations`, `expect_abstain`, `expect_fail`, `question_sha256` and
  `comparable_sha256`. Hash the exact UTF-8 question without normalization. Keep
  citation order and use the six fields of `corpus_fixture_history.content` in
  its order, as a JSON array per citation. Missing strings, arrays and booleans
  become `""`, `[]` and `false`. Hash the compact ordered JSON array
  `[question,expected_citations,expect_abstain]` for comparability. Compare this
  digest, also checking equality of question digests, targets and abstention
  independently. Reject disagreement. Tags still select cohorts.
- Warning rows contain exactly `entry_id`, `question_sha256`, `target`, `acting`
  and `relation_kind`. Preserve the handle checks and ordering. An authorized
  empty private array projects to `cases:[]` in the same envelope.

For `Legacy`, `Development` and `Warnings`, `report.fixture_hashes` binds
private bytes. Add the closed `report.projection_hashes` with those exact three
keys for Git blob content hashes. The signed report covers both. `fixtures.json`
binds private legacy and development digests and counts. Warnings stay
eval-only. At authoring, evaluation and local upload regenerate projections from
verified private bytes and require exact agreement with reviewed bytes. At
signing use only projections from the trusted commit and verified history. Bind
each report hash pair to its file, verify all counts, rows and revision
comparisons, and reject a changed digest for an unchanged private input. Never
apply the VN raw question loader to these files. Test changed questions, altered
citations, cohort moves, swapped digests, forged historical projections and
missing rows.

## Old product roster

Pin private `legacy.json` to the original authored `deploy/eval/golden_sg.json`
bytes. Require all 76 distinct IDs, their original order and expectations, 77
citations and three abstentions. The reviewed roster records source decisions.

The exact `sg/old-product.json` object has `version:1`, `country:"sg"`,
`legacy_sha256` (bare lowercase SHA-256 of the original bytes), `scored_ids` (an
ordered nonempty array of legacy IDs) and `excluded` (an ordered array of
objects with exactly `id` and `reason`). Both arrays preserve relative legacy
order, use exact nonblank IDs, contain no duplicates, are disjoint and together
cover all 76 once. There is no `rejection_ids` field or fixed exclusion count.

Before retrieval adjudicate every target including alternatives against source
identity. Include every citation-bearing case whose entire target set belongs to
SSO, including missing documents and `expect_fail`. Exclude other positive cases
with `reason:"regulator"` for solely non-SSO targets or `reason:"mixed"` for
both. Unresolved source identity blocks roster approval. Exclude the three
no-target cases with `reason:"legacy_negative"`. Re-adjudicate them for the
wider scope in development under new IDs. Keep all original cases in the ungated
diagnostic. Later MAS, PDPC and CSA cases enter development only.

Freeze the approved bytes and partition permanently before calibration. Pin
`fixture_hashes.Legacy` and `fixture_hashes.OldProduct` to exact file SHA-256s
at first signing and throughout predecessor history. Check trusted digests,
source decisions and membership in Go and Python `corpus_old_product.py`,
`corpus_period.py`, fixture history, calibration, upload and signing. Require
`rejections:[]` and zero `rejection_count` everywhere. Recompute each cohort's
case, positive, negative and expected citation counts. Require exactly one row
per member, mode (`exact`, `ann`), arm (`hybrid`, `dense`, `lexical`) and limit
(8, 20), including misses. Check `expected`, ranks, denominators and case IDs.
No roster revision or VN rejection exception applies. Only development follows
[revision rules](evaluation-fixtures.md#revisions).

Old product has positives only. Report its positive answer rate and unavailable
negative rate and balanced accuracy. Never fabricate negatives. Require both
classes in gated development and fit on the combined product and development
cases including period cases under the shared rule. A threshold-only promotion
requiring unavailable old-product balanced accuracy stays blocked pending an ADR
decision. Precision, recall and MRR still apply separately to each product
cohort.

## Initial report

Freeze a distinct SG `initial` choice at run creation, mutually exclusive with
previous inputs and `--no-previous-report`. Bind it into the snapshot, eval and
evidence input hashes and `run.previous_mode:"initial"` in the release row.
Extend the [typed gap proof](gap-predecessor-verification.md) with state
`initial` for this choice only, country `sg` and the same absent predecessor
fields as `no_previous`. Preserve that distinction on resume. Require
`previous_report_sha256:"none"` and the selected report's actual SHA-256. Only
the [pinned first admission](countries-release.md#first-admission-and-rollback)
can publish it. An ordinary no-previous run keeps its reason-only diff and
cannot publish, even with identical scores.

For release A require `version:5`, `country:"sg"`, `status:"complete"`,
`quality_pass:true`, `release_eligible:false` and exactly
`previous_diff:{"kind":"initial","previous":null,"cases":[]}`. No comparison
label, reason or prior identity. Select this branch before dereferencing
`previous` or requiring a remote predecessor. Never infer it from missing data.
Recompute every quality gate, fixture check and evidence binding. Only
comparison with an earlier release is absent.

Require exactly `legacy`, `old_product`, `development` and `development_period`
in `cohorts`. Omit `non_regression` in `legacy`. For each product cohort require
exactly six ordered `non_regression` rows. For `exact` then `ann`, emit `recall`
at 20, `mrr` at 8, then `abstention_balanced_accuracy` at 8. Top-level
`non_regression` equals the entire ordered `old_product` array.

- Each row has exactly `mode`, `arms:"hybrid"`, `limit`, `name`, `value`,
  `previous_value`, `gating`, `status`, `non_current_tail:null`,
  `not_yet_eligible:false`, `cap_override:null`, plus the MRR fields below only
  for gating MRR. No revision, override, reason or count extensions.
- For recall and MRR require `gating:true`, `status:"baseline"` and
  `previous_value:value`. These seed values represent A itself. Recompute finite
  `value` in `[0,1]` from complete ranks with positive denominators. Recall uses
  matched citations divided by expected citations. MRR averages reciprocal first
  ranks over positive cases, with zero for misses. For MRR require finite
  `previous:value`, `high_water:value`, `tolerance:0`, `within_tolerance:false`
  and `losses:[]`. A missing, null or fabricated watermark blocks signing.
- Balanced accuracy has `gating:false`, `previous_value:null`. For development
  require `status:"reported"` and the finite mean of both class rates. For old
  product require `status:"unavailable"`, `value:null` and verify zero
  negatives.
- A populated period cohort uses the same base keys, `gating:false`,
  `status:"reported"`, `previous_value:null` and the matching metric value for
  recall at 20, recall at 8 and MRR at 8, in each mode in that order. No MRR
  extensions. Preserve [empty-period rules](evaluation-period-cases.md).

Only the verified initial branch accepts `baseline` in place of comparison
`pass`. Keep both 0.99 precision floors per product cohort and all other
[quality gates](countries.md#evaluation). Reject overrides recursively outside
the validated policy object. Never set quality from baseline status alone.

## Successor validation

Release B freezes the [signed predecessor](gap-predecessor-verification.md) with
`run.previous_mode:"signed"`. Require the ordinary `previous_diff` with exactly
`label:"corpus changes are coverage changes"`, `previous` containing only
`country:"sg"`, A's `rel` and `report_sha256`, and `cases` recomputed by
[case comparison](../../apps/corpus/internal/evaluation/previous_diff.go).
Require A earlier than B and its report hash equal to the frozen hash and signed
manifest binding. Validate
[initial ancestry](countries-release.md#initial-ancestry) and A's complete
report, recipes, pinned roster, ranks, metric values and seed records again
before using any previous value. No live initial pin is needed.

Use ordinary report 5 comparisons for B. Require the same product row
identities, mode order and gating flags, with the same unavailable old-product
diagnostic. No `baseline` status in B. Recompute prior and current values and
require `previous_value` equal to the actual prior metric for unchanged cohorts.
Check recall strictly. For MRR start with A's verified score as both `previous`
and `high_water`. Recompute case losses, preserved alternatives and
[tolerance](evaluation-mrr-tolerance.md) in each mode. Allow 0.005 only when all
eligibility conditions hold, otherwise zero. Require `within_tolerance` exactly
for a passing decline. Apply the shared development revision calculation instead
for revised cases. Require every gated status to be `pass`. Later successors
carry the verified watermark under the same rules.

Run identical Go and Python vectors from initial evaluation through signing and
signed predecessor consumption. Reject a no-previous substitution, forged null
ancestry, changed roster with the same count, missing case, wrong recipe pair,
extra field, altered hash input, non-finite seed, invented headroom, missing
evidence or stale pin. Prove A to B and retained rollback with the pin removed,
plus byte-identical VN acceptance and rejection fixtures.
