# Multiple evidence sources for one validity correction

Extension to
[manual validity corrections](validity-status.md#manual-corrections). One entry
per target document; evidence for its commencement and expiry may come from
different documents, and the corpus and served decision shapes are unchanged.

## Input

Continue accepting the current `evidence: {key?, anchor?, url?, quote}` mapping
with its existing meaning: that source supports every action in the entry. Add a
sequence form under the same `evidence` key. Each element has exactly `fields`
and the existing evidence-location fields. `fields` is a nonempty list drawn
from `status_class`, `eff_from`, `eff_to`, `eligible` and `hold`.

Every action actually written in the entry must occur in exactly one source's
`fields`. Refuse unsupported names, duplicate fields, fields without an action,
uncovered actions, empty sequences and nulls. `hold` is an action only when
true; an explicit false retains the legacy no-hold meaning. One source may
support several actions. Multiple quotations from the same provision are allowed
when they support different actions. An entry still cannot set the same field
twice or clear a date. The [input bounds](budgets.md#corpus-text-inputs) apply
before YAML decoding and quote matching.

For example, a correction setting `eff_from` and `eff_to` uses a first source
with `fields: [eff_from]` and a second with `fields: [eff_to]`. The existing
commencement source for `21/2024/TT-BTTTT` stays attached to `eff_from`; the
reviewed quote from `48/2026/TT-BCA`, Điều 2 khoản 2, attaches to `eff_to`. The
latter's exact corpus key, anchor, quote and date must be verified against a
named release before the data edit; this note does not assert that evidence has
been checked.

Use the existing two location forms. In-corpus evidence has `anchor`, optional
`key` defaulting to the correction's target, and `quote`; it has no `url`.
External evidence has `url` and `quote` only, remains explicitly unverified and
is never fetched by the validator. Reject a key on external evidence. Reuse
exact substring checks and current anchor/label resolution without introducing a
third quote-matching rule.

## One normalized validator

In `apps/corpus/internal/source/corrections.go`, represent evidence as a tagged
mapping-or-sequence value with one normalization function
`NormalizeCorrectionEvidence`. Expose normalized groups to all consumers rather
than teaching each consumer both YAML forms. Read the YAML node graph before
materializing it: refuse unknown or duplicate fields, aliases, anchors, merge
keys, explicit custom tags and extra documents. Structural checks apply even
when a target or evidence document is unavailable.

Normalize action names in the order listed above. Sort groups by their first
action in that order, then key, anchor, URL and quote as UTF-8 bytes. Sort
fields inside each group. Resolve an omitted evidence key to the target for
lookup only. Keep its stored `actor_key` NULL, as the current `NULLIF` write
does, and preserve the legacy canonical omission. Never fill the public evidence
key merely because lookup needed the target. Refuse duplicate normalized groups
rather than silently merging them.

Keep the canonical JSON bytes for a legacy mapping exactly unchanged in
`stage/build/correction_canonical.go:canonicalCorrections`. A sequence emits an
array of ordered objects `fields`, `key`, `anchor`, `url`, `quote`, omitting
empty optional locations by the legacy rule. Semantically equivalent sequence
orders produce the same hash. Converting a legacy entry to sequence form may
change its hash deliberately; unchanged legacy entries keep their bytes under
this reader.

Give the tagged evidence type deterministic `MarshalJSON` and `UnmarshalJSON`
methods. A legacy value encodes as its existing object with ordered keys `key`,
`anchor`, `url`, `quote` and existing omission rules. A sequence encodes
directly as its normalized array with `fields` first in each object, never as a
tagged wrapper or an object containing an array. Decode by the object/array
token, refusing null, duplicates, unknown fields and trailing values; retain the
variant for re-encoding. Codecs check representation; full action coverage and
quote admission remain in the correction validator, so partial legacy proposals
still round-trip as today. Use the same codec in `canonicalCorrection` and
`reviewArtifactEntry.Proposed`.

`validity_artifact.go:encodeValidityReview` marshals canonical corrections and
decodes them back into the canonical type, so it carries both variants.
`verifyValidityReview` checks only version and non-null entries, not proposed
evidence internals. Test the complete encode, typed decode, re-encode and
artifact-verification path without assuming that envelope check alone proves the
new evidence shape.

`validateCorrections` checks the target and every normalized source, followed by
the final combined interval. `CheckCorrections`, build loading, the corrections
CLI and canonicalization use that normalized result. Load the union of every
referenced key once. A source-unavailable placeholder must not manufacture a
successful quote check: report it explicitly as unavailable and verify every
other present source before deciding the entry's outcome. The
`corpus heading-corrections` command checks each in-corpus source against the
run's switched transcriptions and loads only the fetch bundles that an in-corpus
source names, so an entry whose evidence is all external loads no bundle, not
even its target's.

## Atomic application and history

All source groups are required, and an entry applies whole or not at all. If a
referenced in-corpus document is absent because of the exact existing
source-unavailable exception, the build applies none of the entry and still
checks every present source. It emits one `correction_evidence_unavailable` gap
and review line per missing document, even when several sources cite that
document, because a gap is unique per entry and document. A present target is
marked `validity_conflict` with one `correction_unverified` history record whose
actor is the first missing document in normalized order. When the target itself
is unavailable there is no row to change: the build emits only the target's gap,
and every other source must still be present and verify, or be absent under the
same exception. Every other missing document, stale anchor, bad quote, number
mismatch, entry whose own `eff_to` precedes its own `eff_from`, or invalid final
interval is a build error. An unavailable first source cannot hide a bad second
quote. A remaining valid source never applies half the entry.

Once every source verifies, compute the entry's final values and diagnostics
with the existing precedence. Supply the complete verified correction to the
operative-date pass; it must not use an `eff_from` whose `eff_to` evidence
failed. Then construct one manual history record per source group with at least
one value action, in normalized order. Each record changes that group's explicit
fields and their derived validity values, carries its unchanged explicit actor
key, anchor, quote and extract hash, and takes the prior value state as
`before`. When value groups exist, the last record equals the full precomputed
result. A temporary intermediate interval is history, not a materialized
document value; validate the final interval before writing anything.

A hold-only group writes no decision row, preserving the existing history
invariant. Keep its action and evidence in the pinned correction and review
artifact; apply hold to automatic-rule admission only after every source
verifies. A group with a value action plus hold writes the value decision once.
For each value group, `after.status_basis` is `manual_correction`; setting
`status_class` recomputes `is_current` as membership in `in_force,partial`.
Groups without a class action preserve `is_current`; `eligible` sets
`validity_conflict` to its inverse. These derived values participate in the same
before/after chain. The last value record equals the full final result; there is
no trailing hold no-op. External groups use `external:<url>` and an empty
extract hash and each gets a `correction_external` review item. Emit
redundant/conflict diagnostics once per complete correction.

The decision-history limit of 8 records in
[validity corrections](validity-status.md#review-queue-and-evidence) counts the
per-source records with the automatic and source ones. The build checks each
document's complete history before any database write; a document whose history
would pass 8, such as one with four rule C conflicts and four value groups,
fails the build with an error naming it, and the corpus transaction writes
nothing. It never drops a quote, combines unrelated evidence or applies only the
groups that fit. The existing transaction publishes the final document values
and all history rows together. Retrieval already returns the ordered decision
list, so both evidence sources reach readers without a corpus schema change or a
new field on every hit. A consumer must use the final history record for the
final values, as it does today.

## Implementation and proof

Change `source/corrections.go` and its tests; `stage/build/correction_input.go`,
`correction_canonical.go`, `correction_check.go`, `correction_gaps.go`,
`correction_apply.go`, `corrections.go`, `validity_load.go`, `validity_apply.go`
and correction artifact serialization. Keep `applyCorrection` as the full-entry
calculation; add `correctionHistory` to derive evidence-specific records. Update
CLI correction checks and proposals to preserve the sequence rather than
flattening it. Audit every access to `Correction.Evidence`; none may silently
select its first source. No automatic validity grammar changes.

Test legacy canonical bytes against existing fixtures, both source orders, two
quotes from one document, a source shared by several fields, all five action
names and a hold-only entry. Reject duplicate/uncovered actions, malformed YAML,
extra fields, wrong quotes and over-limit files or history. Test a missing
source together with another invalid source, both sources unavailable, the
operative-date pass and an invalid combined interval whose individual updates
would appear valid. Database tests assert both quotes, correct intermediate and
final history, and no partial row writes. Search and read must expose both
manual records and the final date interval.

Check `actor_key` remains NULL for omitted self-evidence keys and that each
value group's `status_basis`, derived `is_current` and conflict flag are exact.
Hold-only groups add no history row. Round-trip legacy and normalized sequence
JSON through `encodeValidityReview`, typed decode and `verifyValidityReview`,
including external evidence and partial legacy proposals. Reject duplicate JSON
keys and an extra tagged wrapper.

Only a binary with the dual-form reader, the full validator, the history writer
and `validity/5` builds data that holds sequence entries. A new build and
evaluation suffice; fetch, extract and chunk inputs do not change. The build
recipe names `validity/5`, so a run frozen under an older recipe no longer
matches and needs a new release id. A schema 8 recipe keeps `validity/4`, and
the frozen recipe list verifies schema 8 and 9 artifacts built under
`validity/4` beside schema 9 artifacts built under `validity/5`. No network,
model or extra embedding work is added; validation cost scales with the bounded
evidence count.

Rollback activates the previous complete release. Rebuilding with an older
binary requires reverting sequence entries to supported data first; never feed a
new shape to an old reader. Separate duplicate entries were rejected because
entry order would decide the resulting dates. A second evidence table was
rejected because the existing ordered history already preserves each source.
