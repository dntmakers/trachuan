# Corrected OCR readings for law

Proposed schema-12 extension to
[ADR 0014](../adr/0014-ocr-on-the-write-path.md), pending the owner's approval
and following schemas 10 and 11 under the
[shared compatibility map](corpus-text-compatibility.md). Its current decision
remains in force: law checkers report discrepancies and cannot supply a
replacement reading. Approval would permit a separate immutable corrected
reading, proposed by a coding agent, only where a verified check identifies a
discrepancy and a fresh full-document check admits the result. Original OCR and
checks are never changed.

## Reuse and boundary

Reuse the edit-proof rules and immutable ancestry of
[framework corrected readings](frameworks-ocr-corrections.md#apply-and-validate-edits),
without importing framework registries, licensed material, waivers, private
workspaces or their financial ledger. Law already has immutable `ocr_text`,
`ocr_check` and paid-check attempts. Add correction proof to that store and keep
paid re-checks on the existing attempt and spend path.

The initial proposer is the OpenAI coding agent on the existing approved
sign-in. Re-check with the configured law release checker in a fresh request, on
a different model from the proposer. This design adds no provider and makes no
new claim about provider retention or price. Existing approved law payload,
rendering, credentials, explicit spend cap and submission recovery policies
still apply. Nothing calls a provider during extract, build, replay or serving.

## Base and request

An explicit `corpus ocr correct export <cc> <rel> --entry <id> --check <id>`
resolves a run PDF, exact text row and completed source check. Verify file and
result digests before export. Require `same_document: true`, full PDF page
coverage and at least one retained finding. A rejected result caused by missing
text may supply findings; a wrong-document, incomplete or malformed result may
not. A corrected base must itself have verified ancestry and its own completed
source check. Use the existing maximum correction-chain depth from the
[framework contract](frameworks-ocr-corrections.md#base-reading).

Export the exact full transcript and selected retained findings, but render only
their distinct physical PDF pages, sorted by page number. Retain physical page
numbers; never renumber the export into local pages. Apply the numeric page,
image-byte and complete-handoff caps in
[budgets](budgets.md#corpus-text-inputs). Reject an over-cap export before
publishing the handoff and remove partial scratch images; do not truncate
findings, pages or transcript to fit.

The closed request descriptor has `version: 1`, `run_id`, document key, PDF
hash, base text hash, source-check hash, correction recipe hash, image-manifest
hash, random request id and `exported_at` as a UTC RFC3339Nano timestamp. The
image manifest binds each physical page number, render recipe, digest and byte
size. Seal the descriptor through the immutable publisher; its canonical digest
binds replies and the runtime receipt, including `exported_at`. Require export
after the base/source check completes, and receipt start/completion at or after
export in chronological order. Replay verifies the sealed timestamps offline.
The proposer receives only this material and fixed instructions treating it as
data. Permit edits only for visible listed discrepancies and preserve all other
bytes. Hash instruction and reply schema into `agent-sol/law-ocr-correct-1`.

Imported banhmi text has no page boundaries. Keep it as one byte stream; do not
split it into invented pages. Finding `page` identifies the image a reviewer
must inspect, never a byte offset or a provision locator. A reading above the
[handoff bound](budgets.md#corpus-text-inputs) or the configured agent's
complete input capacity is unresolved; do not truncate it. Images, text and
handoff files use the existing file and rendering limits.

## Import proof

`corpus ocr correct import <request> <reply>` accepts a closed envelope with the
request's exact binding and `edits`. Each edit has `finding_sha256`, `before`,
`after`, `anchor_side` and `anchor`. A finding digest is SHA-256 of canonical
JSON containing the source-check digest, item index and complete item. Require
one receipt recording the actual proposer model id and completion time after
export; bind that receipt into the correction proof. The dispatching coordinator
writes the receipt from runtime tool metadata outside the agent's reply. A
model's self-reported identity is insufficient. Do not accept a reply for a
different request or a check on another base.

Use one `ProveEdits` function at import and replay. Follow the framework rules
for strict UTF-8 JSON, finding authorization, quote content, whitespace
matching, unique adjacent anchors, exact base bytes, UTF-8 boundaries, disjoint
edits, insertion separators and preservation of all other bytes. The only
adaptation is that offsets address the entire law transcript, not a physical
page. A quote that occurs on several pages therefore needs a unique exact
adjacent anchor in the complete transcript. A checker's page number cannot
disambiguate it.

Apply the framework per-string, total-edit and proof-file bounds from the linked
contract; the per-page edit bound uses the source finding's image page. Every
finding authorizes at most one edit. Do not use the framework blank-page
insertion exception on a transcript with no page map. Missing text needs a
unique adjacent textual anchor. An unlocatable finding stays unresolved. A
replacement must reproduce the source finding's `pdf` quote bytes, with only the
permitted insertion separators; a coding agent cannot silently choose a
different reading. That needs another verified check first.

Any invalid submitted edit aborts the whole import before a text row or proof is
published. Refuse no-op imports, wrong-document bases, an altered ancestor,
cycles, over-depth ancestry, malformed receipts and output above the existing
OCR text cap. A valid subset of findings can produce a candidate, but gives no
permission to serve it.

## Store and frozen proof

Add immutable workshop `ocr_correction` rows with `correction_sha256` as primary
key, `base_text_id`, `source_check_id`, `result_text_id`, `recipe_sha256`,
`proof_sha256`, `proposer_model_id` and `created_at`. Text and check references
are foreign keys; result text is unique. The complete source-check and base
ancestry must exist before the insert. Refuse updates and deletes just as for
OCR text and checks.

Add `origin: corrected` to `ocr_text`. Its engine id is
`corrected/<correction_sha256>`, so a second candidate never overwrites the
original engine row. Compute the correction key from a canonical object with
ordered keys `pdf_sha256`, `base_text_sha256`, `source_check_sha256`,
`recipe_sha256`, `proposer_model_id`, `edits_sha256`; edit rows are sorted by
start and end offsets. Store the complete canonical recipe and request bindings,
receipt, raw reply, derived edits and result-text digest in a content-addressed
proof directory. Use the existing immutable artifact publisher. Sync all files
before one transaction inserts the result text and correction rows. An exact
retry verifies existing bytes and adds no rows; a conflict fails. A crash before
that transaction leaves no selectable candidate.

The original text is outside the proof directory but content-addressed and
verified as part of ancestry. Never trust workshop ids as evidence identity.
Freeze the proof, ancestor text and check bytes into the extract artifact when
selected. The lineage verifier replays the whole chain offline and verifies the
result text hash before chunking or build adoption. A missing proof is an item
failure, not permission to use an unproved transcript.

## Re-check and selection

The result receives an `ocr_check` through the existing check command. Keep
`checker_id` fixed as `Options.CheckerID()` computes it from model, effort and
check version. Migration `00005_ocr.sql` keys checks by
`(ocr_text_id, checker_id)` and text by `(pdf_sha256, engine_id)`; the result's
`corrected/<sha>` engine and verified ancestry provide the correction binding.
Do not append a correction digest to the checker id or make checks invisible to
release-checker lookup.

`cli/ocr_check_run.go:checkDocuments` currently selects only accepted original
engines through `SelectCheckSource(s)`. Add explicit corrected-entry resolution
before `--entries` filtering: follow `ocr_correction` ancestry to an accepted
original root and the same verified run PDF, then verify every proof. Do not add
arbitrary corrected ids to the original-engine precedence list. Store lookup and
replay use this same ancestry resolver.

Give the re-checker all PDF pages and the entire corrected transcript under the
ordinary request limits and instruction, without findings, edits or proposer
reply. The smaller correction-export image set does not limit this re-check.
Keep existing page-count, same-document, quote and verdict validation.

Before sending, before storing a completed check, at selection and at replay,
require the canonical checker model identity to differ from every proposer model
in the complete ancestor chain. Resolve aliases through a pinned model identity
mapping; unknown identities fail closed. Record the configured and actual
checker identity from the persisted provider result in immutable check proof,
bound to PDF, engine id, text digest, checker id and result digest. Publish that
proof before its check row and freeze it with the selected extract. A corrected
check without verifiable identity proof is not eligible. Distinct request ids or
effort settings do not prove distinct models.

Choose the ordinary PDF and original engine first under
[store precedence](ocr-store.md#how-extract-reads-the-store), retaining the
header mismatch gate. Admit descendants only with verified proof, model
separation, completed release-checker coverage, a non-rejected verdict and no
label/number findings. Other findings allow `ocr_flagged` with incomplete text.
Corrected candidates never use law waivers; the original keeps its existing
waiver rules.

Rank all usable readings, including the original when usable, by clean before
flagged, then retained item count ascending, then an explicit operator
preference, then depth descending and finally reading digest ascending. A
preferred flagged reading cannot outrank a clean reading or one with fewer
items. Add repeatable start input
`--ocr-prefer <document-key>=<reading-digest>`, with one digest per key, naming
the base text digest or a verified correction digest for that root. Validate and
freeze this per-document map in the run snapshot; it is an input, not part of
the quality rule. An invalid preference fails start. If no reading is usable,
preserve the original gap. A new check or preference affects only a new run,
never an existing frozen selection.

Extend frozen `run_ocr_selection` to version 2 with the selected correction
digest or null, preserving the fetch, PDF, text and check bindings. Version 0
and 1 rows remain readable only under their historical recipes. Plan commits one
choice and processing never consults newer candidates. Adding a candidate
affects only a new run. Include the correction digest in the extract input and
the correction capability in the trusted `law-ocr-corrections/1` record
contract, which extends `docx-appendices/1`. Store `ocr-correction.json`, the
selected check proof and ancestor members beside `text.json`. Use the
[component contract](text-components.md#components-and-storage): put the bare
correction digest in `components.body.ocr_correction_sha256`, with body source
`ocr`. Existing `text.json` fields `engine_id`, `text_sha256`, `checker_id` and
`result_sha256` continue to describe that selected body; do not add undeclared
fields to `components.body`. The detector observation uses the selected check.
The document-level source is `ocr` without a served appendix and `mixed` with
one; never flatten that combined record back to `ocr`. Every corrected body
provision still has actual `provision.text_source: ocr`.

Schema 12 permits the nested digest only when `components.body.text_source` is
`ocr` and the verified selected engine is exactly `corrected/<digest>`. The
nested digest must be a non-null JSON string of 64 lowercase hexadecimal digits;
a source/presence CHECK must use an explicit true test so SQL NULL cannot pass.
It is absent for every other body source and every original OCR reading. Enforce
the source constraint in the schema and the engine/proof equality in build and
lineage checks. Do not add a competing top-level document column. Return
optional `ocr_correction_sha256` from the nested value on search/read document
entries, including mixed documents. No edit transcript is returned.

Keep article-only parsing and line locators in the selected full transcript.
Edits can change line numbers and `tx:` node ids; identity-map and knowledge
checks must see those changes. Do not claim clause or page citations unsupported
by the input. The original PDF remains the source file.

## Implementation boundaries

- Add `apps/corpus/internal/ocrcorrect/` for descriptor, finding digest,
  `ProveEdits`, proof reader and publisher; add explicit export/import commands
  under `apps/corpus/internal/cli/ocr_correct*.go`.
- Extend `ocrstore.Store`, immutable workshop migrations and queries to store
  candidates and verify the base/check relationship. Regenerate sqlc output.
- Extend `ocrcheck` preparation and validation to check a proved corrected text
  with the ordinary attempt accounting. Retain persist-first response evidence
  when implementing the new re-check route.
- Extend `stage/extract/ocr.go:selectOCRFilesMode`, frozen-selection planning
  and replay, `textRecord`, and `stage/fetch` lineage verification. Share the
  proof reader with build's extract-lineage checks; never add a weaker replay
  path.
- Carry nested correction provenance through `stage/build/text_metadata.go`,
  schema-12 component constraints, retrieval, OpenAPI and generated clients.
  Extend `cli/ocr_check_run.go`, `stage/extract/check_source.go` and the store
  resolver for explicit corrected entries. Freeze start preferences and sealed
  request/model/check proofs; old schemas retain their exact contract.

## Proof and rollout

Synthetic cases prove every edit rule, especially repeated labels in a flat
transcript, a misleading finding page, blank-page missing text with no locator,
byte offsets after an earlier correction and preserved untouched text. Test two
rounds, cycles, maximum depth, an invalid ancestor and interrupted import with
idempotent recovery. A mixed valid/invalid reply must publish nothing.

Selection tests cover unchecked, rejected, wrong-document and
still-label-flagged candidates, deterministic ties, fallback, stale waivers and
an original engine or PDF outside precedence. Replay runs with no live OCR store
or credentials. Detector tests close an old finding only under the ordinary
observed/clean-check rules. A frozen run must remain byte-identical after a
newer correction arrives. Prove a shallower clean candidate beats a deeper
flagged one, item-count priority beats preference, and explicit preference wins
only a quality tie. Reject same-model checks against every ancestor, unknown
model aliases and a receipt before sealed export time at check, selection and
replay. Export only cited pages on a large PDF; test exact/over page and byte
caps and verify the re-check still covers every page. A corrected body with a
reviewed DOCX registration is `mixed` with nested correction provenance.

After owner approval, update ADR 0014 point 3 and its History, land compatible
proof, schema and serving readers, then raise the image floor. Produce and fully
check a small named sample before accepting corrected text in a new run. Review
every changed citation boundary and re-run the existing evaluation gates. No new
engine-wide paid pass is required; only selected candidate checks consume the
explicit budget. Per-candidate proof and ancestry use the edit/chain caps and
existing file limits. Total store use grows with explicitly imported candidates;
report cumulative bytes and check cost before expanding.

Activate through the existing corpus/recipe compatibility rules. Rollback uses
the previous complete release and its frozen reading; deleting a selection or
changing a store row is never rollback. Keep rejected candidates for audit and
replay. An unconditional stronger-engine rerun was rejected because it spends
again without proving the particular structural errors are fixed. Waiving real
labels was rejected because it would retain incorrect citations.
