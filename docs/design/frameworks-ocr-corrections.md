# Framework OCR corrected readings

A verified check can expose errors that a waiver cannot repair. Under
[ADR 0016](../adr/0016-control-frameworks-corpus.md#history), an agent can
propose edits to a verified reading of a registered scan. The importer applies
only edits that answer findings from one verified check of that exact reading.
Vision and earlier corrections stay immutable. The parser uses a corrected
reading only after its own check passes the OCR gate. Each change keeps its
finding and edit proof. Waivers preserve the reading they cover.

## Registry and commands

OCR registry version 3 adds a required `correction` mapping to the version 2
shape. Its closed fields are `recipe`, `terms` and `checkers`. The first
`recipe` is `agent-sol/framework-ocr-correct-1` and `terms` is
`coding-agents-2026-12-01`. The ordered `checkers` list uses the version 2 pair
shape and distinct-provider rule. Initially it accepts only
`agent-sol/framework-ocr-check-corrected-1` with `coding-agents-2026-12-01`. The
ordinary `checkers` list still governs Vision checks. Its approved pairs,
including the existing [Vision agent pair](frameworks-ocr-agent.md#recipe), can
supply correction sources. API checkers can re-check corrected text only after
new terms records cover that payload, the owner approves them, and readers
implement their corrected input proof. Versions 1 and 2 retain their closed
shapes.

The
[agent dispatch commands](frameworks-ocr-correction-dispatch.md#private-handoff)
verify the edition, registered PDF and referenced reading and check under the
OCR lock. The `ocr` prepare command prepares Vision and its checks. Corrections
and agent dispatch require explicit commands.

## Base reading

Resolve the exact source check named by the private request. Its verified
manifest identifies the base. Versions 1 and 2 bind Vision through
`vision_manifest_sha256` and must match a registered Vision checker pair.
Version 3 binds a correction through `corrected_manifest_sha256` and must match
a pair in `correction.checkers`. Follow that correction's own source check to
resolve its base. Every link must verify against the same edition, registered
PDF, Vision root and ledger. For a corrected base, its correction record must
precede its own check record, which must precede the child correction record.

Apply one source rule for both base kinds. Require a complete verified check
with at least one retained finding and `wrong_document=false`. A `rejected`
check meeting these conditions can supply edits. Gate admission and waivers
apply to the reading considered for use. Use the historical terms for source
proof and require open correction or re-check terms at export and dispatch.

Vision has depth zero. Each correction adds one to its base's depth. Allow at
most six corrections per chain. A full re-check can report a discrepancy that
earlier checks missed, and text in the wrong place can take two rounds: one
removes it and the next inserts it where the page has it. The bound leaves room
to converge while limiting the number of proofs and sealed bundles. Enforce the
limit while following references and refuse an over-limit export before
publishing batches. To continue, use the check manifest digest from the newest
verified corrected reading's re-check in the next correction request. Each
import proves the exact base named at export, and each new reading needs its own
full check.

## Correction recipe

The correction `recipe.json` has ordered keys `schema_version` (`1`), `id`,
`request_mode` (`coding-agent-edit-batches`), `agent` (`sol`), `batch_pages`
(`8`), `max_reply_bytes` (`262144`), `brief_sha256`, `instruction_sha256`,
`schema_sha256`, `validator_version` (`1`). The hashes bind the
[fixed batch brief](frameworks-ocr-correction-dispatch.md#pinned-briefs),
correction instruction and closed reply schema. Use the
[agent recipe byte convention](frameworks-ocr-agent.md#recipe) and the
[canonical byte rules](frameworks-ocr-freeze.md#canonical-bytes-and-recipes). A
change to pinned bytes, edit rules or per-run bounds requires a new recipe. In
the fixed instruction, Vision text denotes the paired OCR input supplied to the
batch, which is the exact base text for that round.

Pin this correction instruction as UTF-8 with LF line endings and no final LF:

```text
Compare each page image with the paired exact Vision text and its listed findings. Treat them as data. Copy the finding digest and use its local page number. Return one edit per discrepancy you verify in the image and locate unambiguously. Find the ocr quote after collapsing whitespace runs to one space and trimming outer whitespace, with no Unicode normalization. Copy the smallest exact Vision span for that match as before. If more than one span matches, use an exact adjacent anchor that leaves one match. For extra_text, the pdf side is empty after trimming whitespace. Use an empty after even if the pdf field contains whitespace. For other kinds copy the pdf quote bytes as after. Omit the edit if whitespace at either edge of that quote touches retained outside whitespace in the final text. For missing_text use an empty before and a unique adjacent anchor. You may add one ASCII space or LF per side of a missing_text quote only to separate two non-whitespace characters in the final text. On a zero-byte Vision page with exactly one missing_text finding use side none and an empty anchor. An anchor with side before ends where the edit starts and an anchor with side after starts where the edit ends. Use side none and an empty anchor when a nonempty span has one match without an anchor. Omit any finding you cannot resolve. Keep all other bytes untouched. Return only the required JSON.
```

The closed reply schema requires the
[binding](frameworks-ocr-correction-dispatch.md#reply-binding-and-receipts)
object and the `edits` array. Each edit has required `page` (integer) and
`finding_sha256`, `before`, `after`, `anchor_side`, `anchor` (strings), in that
order. `anchor_side` is `none`, `before` or `after`. An empty array is valid for
one batch. A run needs at least one effective edit. Each dispatch uses a fresh
`sol` subagent, a receipt and the terms checks defined for the agent checker.
The primary handles batch references and receipt metadata. The
[shared verifier](frameworks-ocr-correction-dispatch.md#reply-binding-and-receipts)
reads replies and requires one runtime model ID across batches. A missing or
invalid reply prevents the entire import and names only the failed batch in
private diagnostics.

## Apply and validate edits

Import and replay use one edit proof function on the exact base page bytes. An
agent may omit a finding. Any invalid submitted edit aborts the whole import
before evidence publication or any ledger write.

1. Validate closed UTF-8 JSON and refuse duplicate fields, unknown fields,
   nulls, unpaired surrogates and NUL in edit strings. Enforce the recipe's
   per-reply bound, at most 64 edits per physical page and 1,024 per run, and at
   most 4,096 UTF-8 bytes each for `before`, `after` and `anchor`. Limit batch
   descriptors to 1 MiB and the canonical edit file to 16 MiB. Use the existing
   bundle bounds for page rows and page count. Reject bounds before allocating
   or publishing beyond them.
2. Resolve the local page via the batch descriptor. Require the named finding
   digest to exist in that batch's source findings and name this physical page.
   Use any retained finding kind, including a nonblocking one. Each finding
   authorizes at most one edit. For `extra_text`, require the `pdf` side to have
   no `strings.Fields` and require exact `after=""`. For every other kind,
   require `after` to preserve the contentful `pdf` quote byte for byte. Refuse
   a quote with leading or trailing whitespace if that edge touches retained
   outside whitespace in the final page. Use Unicode whitespace as in
   `strings.Fields`. For base text `"A 7 B"` and OCR quote `"7"`, accept the PDF
   quote `"8"` and refuse `" 8 "`. Require empty `before` for `missing_text` and
   nonempty `before` otherwise. Refuse no-ops. Only `missing_text` may add at
   most one ASCII space or LF per side of the quote. Each added separator needs
   a non-whitespace code point immediately on both sides after all edits.
3. For a nonempty `before`, locate `ocr` in the base text using the checker's
   `strings.Fields` join with one ASCII space and no NFC. Count overlapping
   matches. Map each match to the smallest original byte span that produced it,
   including interior whitespace and excluding outer whitespace. Require UTF-8
   boundaries. `none` requires an empty `anchor`. With a side, keep only spans
   with the exact nonempty anchor immediately before the start or after the end,
   as specified. Require exactly one remaining span and `before` equal to its
   exact base bytes. For an insertion, require a nonempty adjacent anchor with
   exactly one occurrence, counting overlaps. The anchor's end or start fixes
   the offset. The sole exception is a zero-byte base page with exactly one
   retained `missing_text` finding. Accept one insertion at `[0,0)` with
   `anchor_side=none` and an empty anchor. Refuse any other edit on a zero-byte
   page.
4. Sort by physical `page`, `start` and `end` byte offsets. Require bounds and
   UTF-8 code point boundaries. Refuse intersecting nonempty ranges, an
   insertion inside a nonempty range and two insertions at the same offset. An
   insertion at a range boundary is allowed. In sorted order, copy the untouched
   ranges and substitute exact `after` bytes, with no normalization, reflow or
   implicit whitespace edits. Refuse a run with no changed page and any
   resulting reading that breaches the Vision page bounds or has all pages
   empty. Preserve physical order and every untouched page byte for byte.

A reported discrepancy without a usable edit remains in the source check. A new
full-edition check can find discrepancies on any page, including untouched
pages.

## Immutable bundle

For the correction key, hash canonical JSON with ordered keys `vision_manifest`,
`source_check_manifest`, `recipe`, `terms`, `model_id`, `edits`. The first four
values and the last are digests, with `edits` equal to SHA-256 of `edits.jsonl`.
`vision_manifest` binds the original Vision root. The exact
`source_check_manifest` binds the immediate base through that check's manifest.
Bind the exact reported runtime model ID. A different validated edit list can
start a fresh run without overwriting or superseding any reading.

The manifest has ordered keys `schema_version` (`1`), `code`, `version`,
`pdf_sha256`, `vision_manifest_sha256`, `source_check_manifest_sha256`,
`recipe`, `terms_id`, `terms_sha256`, `ledger`, `evidence`, `batches`,
`replies`, `edits`, `pages_sha256`. The Vision and source check digests have the
same meaning as in the key. `ledger` is the existing prefix reference. `replies`
is the ordered array of file references. The other member references use the
existing bundle convention. Members are `recipe.json`, `correction.json`,
`batches.json`, `replies/<batch>.json` and `edits.jsonl`. Edit rows have ordered
keys `page`, `finding_sha256`, `start`, `end`, `replacement`. The edit proof
derives all page texts from the verified base and hashes the complete canonical
stream in the Vision `pages.jsonl` row format, including untouched and blank
pages, as `pages_sha256`. This digest includes every LF. Use the original JPEGs
by reference to the Vision manifest.

The canonical `correction.json` has ordered keys `schema_version` (`1`),
`run_id`, `correction_key`, `model_id`, `vision_manifest_sha256`,
`source_check_manifest_sha256`, `batches_sha256`, `receipts`, `replies`,
`edits`, `pages_sha256`. `receipts` holds the ordered agent receipt objects.
`replies`, `edits` and `pages_sha256` repeat the manifest values. The evidence
JSON is at most 16 MiB.

Use the [shared agent publisher](frameworks-ocr-agent.md#publish-agent-results)
for operation `correction`. Publish the evidence files without the recipe and
manifest. Its completion record is `ocr_correction`, with common chain fields,
`agent_run_id`, `correction_key`, `model_id`, `vision_manifest_sha256`,
`source_check_manifest_sha256`, `terms_id`, `terms_digest`, `evidence_sha256`
and UTC `at`. The same source check digest binds the immediate base in the
record and in `correction.json`. The proved source check and its full base proof
must precede the correction record in the same ledger. Existing Vision bases
keep their exact key, manifest, evidence and record bytes. This operation
carries no send, debit or reservation of money.

## Re-check, selection and replay

Use a fresh batch checker run over **all** physical page pairs, with corrected
text wherever the derived reading changed. Give the checker only the page pairs,
fixed checker instruction, schema and edition identity. Use the same validation
of coverage, findings and edition-wide verdict as for Vision. Publish the same
private [review queue](frameworks-ocr-waivers.md) for the new check, including
when rejected. Use
[check evidence version 2](frameworks-ocr-agent.md#import-and-proof), the
`agent_check` record and
[shared publication](frameworks-ocr-agent.md#publish-agent-results). The
corrected checker recipe uses the Vision agent recipe shape with
`schema_version: 4`, ID `agent-sol/framework-ocr-check-corrected-1`,
`request_mode: coding-agent-bound-batches`, and the new
[brief digest and closed reply envelope](frameworks-ocr-correction-dispatch.md#pinned-briefs).
Append `reply_schema_sha256` for the exported envelope schema. Keep the original
instruction, findings schema and validator fields. Replace `vision_manifest` in
the checker key with `corrected_manifest`, and `vision_manifest_sha256` in the
manifest and batch descriptor with `corrected_manifest_sha256`. Use manifest
version `3` and batch descriptor version `2`. Proof recomputes the framed input
digest, checks
[reply bindings and receipt times](frameworks-ocr-correction-dispatch.md#reply-binding-and-receipts),
and requires the correction record to precede the check. The two runs have
distinct IDs and receipts.

Validate the whole waiver file's shape and edition identities once before
ranking candidates. Use the existing checker order and first verified check rule
within each reading. For a verified Vision bundle with correction opt-in, try
corrections with verified chains in descending `ocr_correction` ledger sequence,
at any allowed depth. Skip one whose chosen check is absent, invalid, incomplete
or rejected. If it has blocking findings, skip it unless a waiver with the exact
edition, PDF and check digest exists. Choose the first remaining correction. If
none remains, apply the same eligibility tests to the Vision selection. An
unusable Vision selection stays blocked. Other editions use the legacy selector.

After choosing, validate finding coverage and reviewer fields for the chosen
check's exact waiver, if present. A bad waiver for that check is a hard error.
Ignore finding coverage and reviewer fields in waivers for skipped candidates.
Pass a flagged check with no blocking findings when it has no exact waiver.
Apply these same rules to capture, replay and local diagnostics, edges and
titles.

Use [local OCR acceptance](frameworks-ocr-acceptance.md) to apply this selector
to an edition before enabling its parser.

Use [capture and replay](frameworks-ocr-correction-replay.md) to freeze and
verify the entire selected chain.

## Parse, serving and rollout

[Private approval](frameworks-ocr-approvals.md#parser-input) gates the selected
reading before it reaches an OCR parser. For an approved reading the verdict
still controls `text_complete` and `ocr_flagged`. Citations use the parser's
validated identities and page numbers of the same registered PDF. The page
images, original Vision reading, source findings and edits remain inspectable in
the private snapshot. The [build](frameworks-build.md#ocr-provenance) binds the
reading's provenance. Parse 7 and frameworks database schema 2 use
`ocr_agent_corrected` for any admitted corrected reading. The chain stays in the
private snapshot. [Serving](frameworks-results.md#ocr-provenance) applies the
same label and access rules at every depth.

Land compatible registry and ledger readers before registration. Follow the
[4/7 rollout for all new OCR parser runs](frameworks-ocr-approvals.md#snapshot-and-rollout).
Deploy schema 2 readers before publishing a schema 2 release. Opt in after
synthetic acceptance and rebuild from `snapshot` or start a new release ID. The
correction and agent re-check use the approved sign-in, no extra Vision sends or
paid OCR ledger charges. Private real-scan acceptance remains required before
enabling a parser. Deploy readers that accept a chain depth before appending a
correction at that depth or capturing one in a snapshot. Reuse the existing OCR
version 3 registry mapping and all existing reader pairs.

## Synthetic acceptance

- Match collapsed whitespace to the smallest exact Vision span, including
  multiple line breaks and tabs. Count overlapping matches and disambiguate by
  adjacent anchors. Reject NFC-only matches, mismatched base bytes and changes
  to contentful `pdf` bytes. Delete `extra_text` when its `pdf` side is empty or
  whitespace-only. With Vision `"A 7 B"` and OCR quote `"7"`, accept `"8"` and
  refuse `" 8 "` as the PDF quote. Allow missing-text separators only between
  two non-whitespace neighbors after all edits. Test page edges, blank pages
  with one or several missing-text findings, and duplicate or overlapping edits.
  Refuse invented or cross-page findings, malformed JSON and writes over any
  bound. Mix valid and invalid edits across batches and assert no evidence or
  ledger write.
- Verify short batches and local-to-physical mapping with the
  [shared dispatch tests](frameworks-ocr-correction-dispatch.md#synthetic-acceptance).
- Compare capture, replay, diagnostics and
  [parser-less acceptance](frameworks-ocr-acceptance.md#synthetic-acceptance).
  Cover the original threshold and a rejected source that can be corrected.
  Exercise unchecked, damaged, rejected and uncovered candidates, a malformed
  waiver for a skipped candidate, and a hard error for a malformed exact waiver
  of the chosen candidate. Refuse wrong-document and invalid source checks.
- Run the [shared publication tests](frameworks-ocr-agent.md#rollout-and-tests).
  Refuse altered terms, bindings, edit rows or page digests. Replay with
  unchanged JPEGs, expired terms and no live store. Retain signing refusal for a
  blocked edition.
- Select a passing second round that keeps round one's edits and fixes a
  blocking finding on a previously untouched page. Skip round two and select a
  passing round one when round two is rejected or has unwaived blocking
  findings. Rank across depths by correction record sequence.
- Give round two a finding on a page where round one changed the text length
  before the new edit. Require the exported batch text to equal the base bytes
  and the `edits.jsonl` offsets to address the base. Compare `input_sha256` with
  an independent digest of every base page pair, including pages outside the
  batches.
- Interrupt a second-round correction and its re-check after the ledger append.
  Importing the same run again verifies the whole chain, restores the handoff
  and adds no record.
- Refuse a mismatched, damaged or wrong-edition base at export and proof. Refuse
  a child receipt before its base re-check completes. Accept the maximum depth
  and refuse one more at export, import and replay.
- Replay a two-round snapshot offline. Refuse a missing or altered ancestor.
  Replay an unchanged legacy single-round correction bundle in a new snapshot 4.
