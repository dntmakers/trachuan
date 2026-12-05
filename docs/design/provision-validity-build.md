# Reviewed provision validity and release changes

Proposed schema-10 writer for `provision_validity` and release change projection
3, shipped before DOCX appendices and proposed law OCR corrections under the
[shared compatibility map](corpus-text-compatibility.md). Add an explicit dated
knowledge kind. Existing `provision_effect` entries remain undated warnings
under [ADR 0017](../adr/0017-findings-and-reviewed-knowledge.md); relations
never acquire dates or affect eligibility through this writer.

## Claim and evidence

Use `sources/<cc>-knowledge.yaml` and its shared validator. Add closed kind
`provision_validity`:

- `id`, `target: {key, anchor}` and `reviewed` use existing knowledge forms.
- `claim` requires `status_class` from the corpus vocabulary and optional
  non-null ISO civil dates `eff_from` and `eff_to`. At least one is present.
  Start is inclusive, end exclusive, and when both exist `eff_from < eff_to`.
  Omission is unknown, not proof of unlimited validity.
- `evidence` is a nonempty list of `{key, anchor, fields, quote, dates}`.
  Sources are in-corpus provisions. `fields` assigns each claim field exactly
  once; `quote` uses the existing own-text quote bounds. `dates` maps each date
  assigned to that source to its exact quoted date token, with no other keys.
- `depends` has `contract`, `target: <provision>` and `evidence`, an ordered
  list of `<provision>` dependencies aligned with the evidence sources. Accept
  contracts 1 and 2 under their
  [declared source semantics](text-components.md#consumers-and-dependency-contracts).
  An unknown or inapplicable positive contract, or a dependency mismatch, is
  stale rather than a structural error. Non-integer/nonpositive contracts are
  malformed. Old entries are never silently rebound.

Sort evidence sources by their first assigned field in order `status_class`,
`eff_from`, `eff_to`, then key and anchor. Apply the
[dated-claim bounds](budgets.md#corpus-text-inputs). Allow one entry per target
provision with one complete claimed interval. Duplicate targets are structural
errors even if one entry would be stale. Editing/removing the entry changes its
assertion in the next build. Past suspension/resumption histories need another
interval contract. An evidence provision may be in the target's document.

### Literal date proof

For each `dates` value, find exact occurrences in its source quote without
normalization. An occurrence is usable only at Unicode code-point boundaries
with no immediately adjacent Unicode letter, mark or decimal digit, or ASCII
`/`, `-` or `.`. Verify neighbors in the provision's full own text, including
characters immediately outside a quoted excerpt. Only own-text edges supply an
absent neighbor; cutting a quote before the `1` inside `21` cannot manufacture a
boundary. Map a quote occurrence and its token offsets to the source, and
require one occurrence satisfying every assigned token proof. Scan all matches;
embedded occurrences never prove the date. Thus token `1/10/2024` cannot prove
anything in quote `21/10/2024`, nor in excerpt `1/10/2024` cut from that source.

Parse the complete token as numeric `D/M/YYYY` or `ngày D tháng M năm YYYY`. Day
and month independently allow one optional leading zero: `01/7/2024`,
`1/07/2024` and `ngày 01 tháng 7 năm 2024` are valid forms. Require a real civil
date with a four-digit nonzero year and equality to the claim's ISO date. Extra
digits, invalid calendar dates and trailing tokens fail. Exact matching includes
the token's actual spaces; the parser may recognize whitespace between spelled
components but cannot replace quote bytes. Relative signing/gazette dates,
business-day arithmetic and inferred actor commencement are refused.

A reviewer still identifies the legal subject and reads exceptions and
transitional rules. The validator proves identity, unchanged text, a bounded
literal date token and recorded review, not general legal interpretation.

## One validator and stale order

Extend `internal/knowledge.Check` with `checkProvisionValidity`. For each phase
below, inspect the target first, then evidence sources in normalized order;
return the first failure. Use this same order in check, build, rebind and
evidence verification:

1. Document absent, baseline served, named-component text incomplete, anchor
   absent, then ambiguous anchor/ancestor.
2. Contract applicability, then dependency fields `number_norm`, `text_source`,
   `text`, `heading`, `ancestors`, in that order.
3. Missing stored `source_url` on evidence sources only, as stale `source_url`.
4. Exact own-text quote and literal-date proof, which fail as errors after
   dependencies verify. Structural claim/action/interval errors always fail
   independently of source availability.

For a body provision on a component schema, admission reads
`components.body.text_complete` and the source semantics of its contract; an
appendix reads its own component's completeness. An aggregate appendix-only gap
cannot stale an otherwise complete body claim. A stale source produces one
`knowledge_stale` outcome and no validity row. External URLs or fetches are not
admitted. Every source must verify before application.

Check the whole file before inserting anything. Filter previous reviewed
validity rows from baseline copying and reconstruct them only from current valid
claims. Changed/deleted/stale entries cannot leave old rows behind. A relation
with the same actor and target does not make a dated claim redundant. Keep
current human/model review and sampling rules; a data PR carries
`corpus knowledge check` against a named signed release. Never bulk-convert
relations into dates. Validation has no network or model calls.

## Population and reproducibility

Schema 10 uses `knowledge/2` and a new build recipe. The shared map owns the
rules id used by each old/new schema, including `verifyBuildArtifact` and its
input-hash recomputation; do not bump the global id into old verification.
`File.Len()` counts the new dated-claim collection, including a dated-only file.
Structural validation checks all kinds together, including duplicate ids.

Insert verified dated claims after provisions and knowledge validation, before
summaries, projection and dump, in the same transaction. Add a separate validity
result collection; never pass these rows to the relation insertion loop. Assign
ids by target key and anchor in byte order. Store target `provision_id`, claim
class/dates, `method: reviewed` and `observed_at` equal to the reviewed civil
date at `00:00:00Z`, never build time. Enforce one row per target in build.

`evidence` is canonical JSON text with ordered keys `entry_id`,
`knowledge_sha256`, `sources`; each source has ordered keys `key`, `anchor`,
`fields`, `quote`, `dates`, `extract_sha256`, `source_url`. Both stored digest
fields are bare 64 lowercase hexadecimal digits, unlike dependency hashes in
YAML, which retain their existing `sha256:` form. Use normalized source/field
order; date-map keys are `eff_from`, then `eff_to` when present. The row's
`source_url` is the first normalized evidence source's verified URL; all source
URLs remain in `evidence`. Copy knowledge bytes and one outcome per dated claim
into the existing build artifact and bind its full-file hash.

`SummaryProvisions` already reads class, dates and method into each provision's
`validity`. Keep sidecar schema 1 and canonical tuple ordering. Evidence text,
review time and entry id do not enter that comparison tuple, so review-date-only
changes produce no legal-value delta. Date/class/method changes remove the old
tuple and add the new. Extend `compareProvisions` to emit nonempty validity
additions/removals for added/removed anchors in paired documents. Whole-document
arrivals/departures keep their document change record; their identity summary
contains the complete validity inventory.

These are recorded corpus assertions. Search ranking, document stamps, `as_of`,
existing warnings and historical-text disclaimers stay under their current
rules. Do not turn rows into provision eligibility implicitly.

## Projection version 3

Keep published version 2 immutable. Use versioned kinds, counts and table shapes
under the [schema map](corpus-text-compatibility.md#one-schema-map), which
admits projection 2 on schemas 10 through 12 and selects 3 for new writers.
Projection 2 retains its old set/count shape; 3 adds the `provision_validity`
count and row kind. Versions 1 and unknown versions remain refused. A
projection-2 release with dated claims or stored dated rows cannot publish even
if its delta is empty.

Version 3 adds default kind `provision_validity`. Payload fields are exactly
`key`, `anchor`, `added`, `removed`, `provenance`, `ambiguous` and optional
`source_change`. Each validity tuple is
`{status_class, eff_from, eff_to, method}`, both date keys present and null when
absent. Arrays are non-null, sorted by the existing tuple comparator, and cannot
both be empty. Project every validity change even when both flags are false.
Keep sidecar order, dense ordinals and canonical encoding; only the header's
version changes to `v3`.

Attach source context and previous-key filtering as for document validity. A
hand-over remains discoverable by both keys. Actual serving returns a provision
handle only when the current anchor exists and is unambiguous; validity removal
alone does not remove that anchor. Never substitute a document handle for a
missing provision.

### Two-pass removed-anchor rule

Go `projectRecords` and Python `project_stream` use the same two passes over
identical sidecar bytes. In pass one, collect the existing source-context map
and a set of `(key, anchor)` for every `type: provision, change: removed` text
record. Use the record's current key after any hand-over. Do not infer anchor
removal from a validity record with an empty `added` array.

In pass two, project rows in source order. For a provision text/validity item's
size proof, synthesize `key#anchor` only if it is unambiguous, absent from that
removed-anchor set and within the handle-length cap. For provision text, also
require its own change not to be removed. Apply the existing JSON and full-item
byte convention with that eligible handle before enforcing the item cap. An
unchanged anchor with a deleted validity claim therefore reserves handle bytes;
a removed anchor does not. Build the complete set before sizing any row; never
size a validity record in isolation. Keep ordinary sidecar ordering validation:
the two-pass rule does not admit an out-of-order stream. Bound the set by the
existing provision and projection budgets, failing rather than truncating.
Compare complete-stream digests between passes; altered input fails. Live
hydration additionally confirms current-anchor existence under the release
lease.

`counts` includes the new zero-valued key only on version 3. Version-2 kinds and
counts retain their old shape; explicitly asking it for provision validity
returns `invalid_request`. Normalize default kinds and cursor filters using the
active projection version. Add `projection_version` to available/baseline
responses; old cursors remain readable on 2, and new cursor encoding binds the
projection version with the existing release/filter/limit/ordinal fields.
Unavailable comparisons keep their current behavior.

MCP, OpenAPI, generated clients and the website describe both variants. Show a
version-2 unavailable-kind label, recorded-corpus validity wording, dates,
source context and added/removed tuples; link only returned handles. Add `mixed`
to OpenAPI `changeTextSource` before schema 11 produces combined documents. Keep
auth, CSRF, release leases, rate limits and byte/count budgets. Never truncate a
validity record to fit.

## Implementation and proof

Extend `internal/knowledge/{entry,parse,structure,check,reader,sql_reader}.go`,
adding `validity.go` for one claim validator;
`stage/build/{knowledge,record}.go` and baseline copying; and
`stage/releasechange/{summary_sql,changes_provisions,projection,projection_schema}.go`.
Extend `internal/releasechanges`, `internal/corpusdb`, retrieval changes/schema
and cursor code, MCP schema, OpenAPI, generated clients and the web changes UI.
Implement the shared map and old-build verification changes in
[compatibility](corpus-text-compatibility.md#dispatch-and-old-build-verification),
including Python signing/evidence, `releaseverify`, `release-check` and updater
manifest, table-shape and report checks.

Prove contracts 1 and 2, stale rather than error for a mismatched contract, all
stale-precedence phases, bare stored hashes and a dated-only file's `Len()`.
Test `1/10/2024` against `21/10/2024`, a valid separate occurrence beside that
embedded one, an excerpt cut inside the larger date, forbidden letter/mark/digit
and `/-.` neighbors, full-source edges, independent zero padding, invalid dates,
relative dates and altered dependencies. Dump/restore must preserve populated
rows, and stale/deleted baseline claims must disappear. Review-date-only edits
leave the value delta empty.

Go/Python fixtures cover both flags false, null dates, added/removed anchors,
deleted claims on retained anchors, hand-over and both filter keys. Unit
fixtures exercise row sizing against a set collected from all records;
complete-sidecar fixtures still reject out-of-order records. Include
near-item-cap records where the handle bytes decide acceptance, and require
identical rows, counts and digests. Mutate only a stored validity date to fail
evidence comparison; mutate a projection payload to fail both new and retained
activation before the pointer changes. Existing retrieval eligibility must
remain unchanged.

## Release and rollback

Follow the schema-10 reader, floor and producer sequence in
[compatibility](corpus-text-compatibility.md#release-and-proof). This feature
ships first. Compatible images keep prior schema/projection readers for complete
old-dump rollback. No old artifact is migrated or reinterpreted. Measure row and
projection/index bytes, build/evidence time and restore size against existing
budgets. No new service, provider spend, embedding or retrieval recipe is
needed. Review new claims before publication. Rollback restores the previous
complete dump and sidecars, never deletes active rows. Automatic date inference
and converting undated warnings to dates were rejected because they exceed the
reviewed evidence.
