# Evaluation fixtures and identity adjudication

This note owns the authored case fixtures and the identity map that
[evaluation](evaluation.md) scores; it was split from that note.
[Reviewed warning cases](evaluation-warning-cases.md) use a separate fixture.

Commit the authored banhmi `deploy/eval/golden.json` data unchanged to
`apps/corpus/internal/evaluation/testdata/vn/legacy.json`. Retain all 92 IDs,
questions, expectations, alternate numbers, notes and flags. The fixture is
public authored evaluation data, not captured user questions. Copy no matcher
implementation. `fixtures.json` records its source path, source commit if
available, byte hash, authoring origin and case count. `old-product.json`
references the legacy fixture hash and the three IDs excluded from product
scoring, rather than duplicating questions or rewriting expectations.
`development.json` holds the development cases in the legacy case format plus a
required `tags` list; `fixtures.json` records its hash, authoring origin and
case count, an empty array is valid, and case IDs are unique across legacy and
development. Its identity entries live in `identity-map.json` beside the old
product entries.

Legacy case format is the existing JSON array:
`{id,question, expected_citations:[{doc_number,article?,clause?,point?,relation_ok?, alt_doc_numbers?}],expect_abstain?,expect_fail?,notes?}`.
Missing booleans mean false. `expect_fail` never removes a case from scoring.
Validate IDs, explicit expectations and contradictory abstention labels before
any model call.

`identity-map.json` is `{version:3,legacy_sha256,entries:[...]}`. Each entry
contains `case_id`, zero-based `citation_index`, `state` (`resolved` or
`absent`), `expected_number`, `reason`, `reviewed_at`,
`evidence:[{source_url,fetch_sha256,document_key,document_number,anchor,quoted_span}]`,
and `alternatives`. Each alternative is
`{country,document_key,document_number,anchor:null|string,kind}`; kind is
`document`, `provision`, or `relation`. A relation additionally requires
`source_key,source_number,target_key,target_number,relation_kind,evidence_sha256`.
Every number field tied to a document key is required and stores its normalized
number under [build normalization](normalization.md). Evidence is identified by
`(document_key,anchor,quoted_span)`, never by a node id: node ids of
transcription and OCR text hash their text, so a text change would orphan them.
`anchor` is null for document-level evidence and otherwise an exact provision
anchor of that document. With an anchor, `quoted_span` is verbatim text of that
provision; with a null anchor it is the reviewed title line, held as review
evidence and covered by the number check. Document and document-level relation
anchors are null; provision anchors are exact. Use official legal text and
stored evidence, never retrieval rank, to adjudicate.

There is one mapping entry per original expectation, including absent documents.
Resolved entries need at least one unique adjudicated identity; absent entries
have no alternatives and are always misses. An absent entry names every
original/alternate number searched and why no corpus identity is available.
Ambiguous mappings or missing entries are `mapping_incomplete` for that case,
not invented absences. If an absent document becomes present, or a resolved one
stops being present ([presence](scope-adoption.md#presence)), require
re-adjudication, never auto-credit it. A document appears when it has the
searched number; for an expectation naming an article without relation credit, a
document with no provision anchor stays in the reason. Do not invent a document
key or provision anchor from a label.

Validate every recorded identity against the run's present documents: document
key and normalized number, provision anchor, both relation endpoints and their
numbers, and each evidence record: its `quoted_span` is not empty, and a
non-null anchor names a provision of that document whose own text contains
`quoted_span` after NFC and white-space collapse on both sides. Missing records
or missing/changed identities yield `mapping_incomplete` for that case, with
citation index and a detail naming the field, such as
`alternatives[0].source_number` or `evidence[0].document_key`. This includes
version 1 and 2 maps lacking these records until re-adjudication or conversion;
missing records are case defects, not malformed-file errors. Block that case's
credit and score the others. Keep cases and citation denominators; affected
metrics are unavailable, so quality gates cannot pass. A refetch preserving
mapped identities stays valid despite changed artifact hashes. Fetch hashes
record review evidence, not freshness. Relation credit still requires the edge
and evidence hash below.

For a new run, use `corpus inventory <cc> <rel> --out FILE` after relate. It
exports the inventory, not a rewritten map. The adjudicator reviews verified
artifacts and official text, then edits `identity-map.json`; the primary reviews
the evidence before accepting those bytes. Reuse an unchanged valid map. No
build/eval command rewrites or automatically re-adjudicates it. Re-adjudicate
version 1 maps into version 3, removing `identity_inventory_hash` and supplying
every required identity record above. A version 2 map converts to version 3 by
replacing each evidence `node_id` with that node's anchor in the release the map
was adjudicated on (null when it had none); a converted record whose quote is
not found under the rule above stays `mapping_incomplete` until re-adjudicated.
Map bytes are pinned by the [build input hash](index.md#build-stage) and eval
input hash, not a recipe; editing the map requires new build/eval input, not
changed frozen recipes.

## Revisions

The development fixture and its identity entries change only through a reviewed
Git change; build and eval never write them. The legacy and old product fixtures
are never revised. When the development fixture's hash differs from the previous
report's, the gated `development` records are compared over the **comparable
cases** instead of the whole cohort. A case is comparable when it has the same
ID in both fixtures, `question`, `expected_citations` and `expect_abstain` equal
as decoded (other fields are ignored; an absent list equals an empty one), and
the same cohort in both reports, `development` or
[`development_period`](evaluation-period-cases.md). A case is never removed
([ADR 0010](../adr/0010-retrieval-evaluation-for-agents.md), item 3), and an ID
rename is a removal: a revision that removes a case is refused.

A revision is refused if it changes the relative order of comparable cases
across both development cohorts. Added and revised cases may appear anywhere
while the remaining comparable cases keep their order. This preserves fixture
order when summing MRR and carrying the watermark.

- The previous value and the candidate value are both recomputed from the case
  records over the comparable cases, in fixture order, with the metric's own
  definition. Recall@20 compares integer matched counts over the same
  denominator. A value that cannot be recomputed (a missing or duplicate case
  record, a mapping issue, or no comparable case to score) makes the record
  `unavailable`, including when the previous report's cohort metric is null or
  absent. The [revision failure rule](#unavailable-revision-values) admits no
  `no_previous` exception for unavailable comparable values.
- `high_water` is the recomputed previous value plus the
  [tolerance used](evaluation-mrr-tolerance.md#rule) by the previous record. A
  tag-only revision so keeps the watermark exactly, and a revision never resets
  it. The [MRR@8 tolerance](evaluation-mrr-tolerance.md) applies against it.
- The evaluator reads the previous fixture from
  `testdata/vn/development-previous/<sha256>.json` beside the current one: a
  revising change commits the replaced bytes there under their SHA-256. It
  checks the hash and refuses when the file is missing; with equal hashes no
  file is needed. It also refuses a previous report that holds a case in both
  development cohorts, whose case records do not match its fixture (an ID
  missing or extra, or a citation count that differs), or that moves a case
  between cohorts under an unchanged fixture hash.
- A revision record's `previous` and `high_water` hold the comparable values its
  status is judged on, and its `value` stays the value over all its cases. Its
  `revision` is `{cases, value, revised}`: the count of comparable `development`
  cases, the comparable candidate value, and every case of either report's
  `development` cohort outside the comparable set as `{case_id, reason}`, sorted
  by ID, with one reason chosen in the order `added`, `cohort`, `changed`. A
  recall record also states `numerator` and `denominator` over the candidate's
  comparable cases and `previous_numerator` and `previous_denominator` over the
  previous ones; `previous_value` holds the comparable previous value on every
  gated record, while a non-gating record such as abstention keeps the previous
  value over all its cases. `within_tolerance`, `losses` and tolerance condition
  4 use the comparable cases. When the recipes differ under the
  [MRR equality rule](evaluation-mrr-tolerance.md#when-the-tolerance-applies),
  `high_water` is the recomputed previous value alone.
- The uploader and the signing validator take each fixture from the main
  branch's first-parent history: the version of `development.json` whose SHA-256
  equals that report's development fixture hash, refusing when there is none.
  The candidate's version must come at or after the previous report's version in
  that history, comparing the latest commit at which each version appears, so a
  run built from a stale fixture is refused. They recompute the comparable set,
  both values, `high_water`, the tolerance check and the status, and refuse a
  record whose stated fields differ from theirs. They also check that the
  candidate's `development_period` holds exactly the fixture's cases tagged
  `historical` and `development` exactly the others, and that `old_product`
  holds exactly the legacy fixture's cases less the old product fixture's
  `rejection_ids`, both taken from the same history by the report's `Legacy` and
  `OldProduct` hashes. In each of these cohorts every case has a `hybrid` row in
  both modes at limits 8 and 20, with `expected` equal to its citation count. In
  versions 3 and 4, `rejections` names exactly the rejection IDs. Each record
  holds only `case_id`, `reason` and `passed`, with `passed` true and `reason`
  `diacritics_required`. For version 5 apply the rule below. Each `old_product`
  and `development` floor is the evaluator's `current_law_precision` record at
  limit 8, `hybrid`, for `exact` and `ann`, equal to the cohort metric, its
  value equal to its numerator over its denominator and at least the validators'
  own floor of 0.99, with status `pass` (for empty `development`, status
  `not_run`, zero counts, null value, and no matching cohort metric); the
  top-level `floors` equal the `old_product` floors. Through version 4,
  `rejection_count` is 3 in `old_product` and 0 elsewhere. Precision itself is
  taken as stated, since recomputing it needs the validity of every returned
  document, which the report does not carry. Check the previous report's
  `old_product` cohort, `rejections` and floors by its own version. An old
  product fixture whose `legacy_sha256` is not the legacy fixture's hash is
  refused. The `legacy` cohort is not checked, since no gate reads it.
- Version 2 candidates also need three distinct rejection IDs with the same
  passing records, precision floors, and rejection counts, but do not use the
  version 3 fixture partition checks.

Accepted costs: a loss on an added or changed case is not gated in the release
that revises it, and a case moved into `development_period` leaves the gate for
good, which takes an ADR 0010 History line naming it. The tolerance already used
is carried as a difference measured over the previous membership. The guard is
the Git review of the fixture change, and `revised` lists every such case.

## Unavailable revision values

Once a development revision has a previous report and a comparable set, both
gated values must be recomputable.
[`applyRevision`](../../apps/corpus/internal/evaluation/revision_quality.go)
marks a missing or nonfinite recomputed value on either side
`status:"unavailable"`, with `gating:true`; `finishProductQuality` therefore
leaves `quality_pass:false`. A missing stated previous metric cannot select
`no_previous`. Do not substitute the stated whole-cohort metric, zero, a
previous watermark or a smaller comparable set.

Keep the current report shape. `previous_value` and the MRR `previous` and
`high_water` stay null when the previous comparable value is unavailable;
`revision.value` stays null when the candidate comparable value is unavailable.
Available candidate fields and `revision.cases` remain diagnostic. A failed
revision cannot consume tolerance or create a watermark. Empty development still
uses `not_run`, and a run with no previous report keeps its existing baseline
behavior; neither case enters `applyRevision`.

The upload and signing validators already reject missing comparable values in
`deploy/github/corpus_revision.py:revision_fields`. Preserve that refusal,
including when the report falsely states `pass` or `no_previous`. This change
makes evaluator quality agree with those validators. Mapping-incomplete
predecessors remain refused; this design adds no path for releasing one.

Add regressions in `revision_status_test.go` for a previous cohort with its
metrics removed, combined with each of: a duplicate case, a missing case, a
mapping issue and no comparable positive cases. Cover exact and ANN, recall@20
and MRR@8, plus candidate-side defects and a valid previous value whose stated
cohort metric is null. Require `unavailable` and failed quality whenever either
recomputed value is missing; an intact comparable set must keep its existing
score and tolerance. In `corpus_revision_test.py`, feed the same malformed
predecessor shapes through the first-signing validator and require refusal,
including a forged passing record. Keep diagnostics fail closed even when an
earlier structural validator rejects a shape before comparison.

The [eval recipe](../../apps/corpus/internal/stage/eval/eval.go) binds
`revision-values/2`, so the stage cannot reuse an artifact with the old quality
result. Do not change retrieval recipes, report version or scorer: ranking and
valid metric values stay identical. Test the recipe hash change and artifact
selection in the stage package. Completed selected reports and signed releases
stay immutable; a corrected candidate report needs a new run and `rel`.
Historical re-signing uses its
[original signed authorization](corpus-release-recovery.md#re-sign-from-the-signed-manifest)
without executing this newer validator.

Ship the evaluator, stage recipe marker and Go/Python regressions together
before creating new evaluated runs. Run
`go test ./apps/corpus/internal/evaluation ./apps/corpus/internal/stage/eval`
and `python3 -m unittest discover -s deploy/github -p '*_test.py'`, then the
normal release checks. Update the corpus release runbook's distinction between a
completed evaluation and passing quality. Rolling code back cannot authorize an
unavailable comparison: the upload/signing validators remain the gate. Preserve
new immutable artifacts and never relabel a failed report as a baseline.

## Retiring the rejection checks

Old product has 84 positive cases with 93 citations and 5 negatives. The
historical `rejection_ids` in `old-product.json` name
`edge-no-diacritics-infosec`, `edge-no-diacritics-payment` and
`edge-no-diacritics-mangluoi`. Keep the fixture bytes and hash. The IDs stay in
legacy parity and outside all product metrics and calibration. Report version 5
stops running them as rejection checks. Fixed-input
[contract tests](unaccented-queries.md#contract-tests) cover the route. An
optional `corpus eval` diagnostic note can count which of the three were tried,
changed, returned hits or abstained. The signed report and release checks do not
read it.

Version 5 requires retrieval recipe 4. Its `rejections` array is empty,
`rejection_count` is zero in every cohort, and old product's `case_count` counts
only its 89 scored cases. The
[release validators](release-evidence.md#upload-and-signing) recompute this
membership and check `rejections` and every `rejection_count`. An older signed
report keeps its own shape and rejection checks.

For non-regression across the cutover, the evaluator and both validators first
validate each report under its own version. Then compare old product by scored
membership. In this comparison only, subtract the verified older
`rejection_count` from its `case_count` and ignore its verified rejection rows.
Require the same fixture hashes, scored case IDs and fixed denominators for
recall and MRR. Check current-law precision against the floor using each
report's own returned primary hit count. Existing development revision rules
apply. Recall@20 and MRR@8 keep the strict recipe-change comparison. The MRR@8
watermark starts at the previous score under the
[tolerance rule](evaluation-mrr-tolerance.md#rule).
