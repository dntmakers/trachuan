# Control frameworks: freeze OCR evidence

Capture verified OCR before parsing under the
[build safety rules](frameworks-build.md#runs-resume-and-failure). Replay uses
only sealed bytes. This note defines the Vision path.
[Corrected readings](frameworks-ocr-corrections.md) extend the registry,
selection, proof and parse provenance.

## Registry and scan eligibility

`frameworks[].ocr` is optional. Legacy version 1 has this closed map:

| Field            | Value                                                                                             |
| ---------------- | ------------------------------------------------------------------------------------------------- |
| `schema_version` | Integer `1`.                                                                                      |
| `source`         | Exact `files[].path` of the registered PDF in the same edition.                                   |
| `vision_recipe`  | `vision-ocr/builtin-latest/framework-ocr-vision-1`.                                               |
| `checker_recipe` | `claude-opus-5-5/high/framework-ocr-check-1`.                                                     |
| `vision_terms`   | Registry terms ID for `google-vision`. The first send client supports `google-vision-2026-11-28`. |
| `checker_terms`  | Registry terms ID for `claude`. The first send client supports `claude-commercial-2026-11-28`.    |

Version 2 replaces `checker_recipe` and `checker_terms` with `checkers`, an
ordered array of one to three closed `{checker_recipe, checker_terms}` maps with
known pairs and distinct providers. TCVN 14423:2025 lists the legacy Claude pair
first, the [OpenAI API pair](frameworks-ocr-openai.md) second and the
[agent pair](frameworks-ocr-agent.md#recipe) third. Version 1 reads as one pair.

With no `parser`, `ocr.source` selects a `guide`/`pdf` or `text`/`pdf` for
preparation only. A parser declares the `ocr_pages` input capability to take
ordered OCR text pages. This capability is exclusive with layout and
bounding-box extraction. Require `frameworks[].ocr` for an `ocr_pages` parser
and refuse it for every other enabled parser. Require a `text`/`pdf` and exact
equality of `ocr.source` and `parse_source` for an `ocr_pages` parser. Use the
[shared source selector and reader](frameworks-parsers.md#inputs-and-extraction)
for exact membership, size and SHA-256 checks. Only editions with a parser enter
release inventory, as required by
[ADR 0016](../adr/0016-control-frameworks-corpus.md) decision 10. Use synthetic
parser-enabled editions to exercise `ocr_blocked` in tests.

Pass the verified PDF bytes to the pinned sandboxed `pdftotext -layout` adapter
in [licensed parsers](frameworks-parsers.md#inputs-and-extraction). Match its
physical page sequence to the local PDF page count. A PDF is eligible only if
the adapter succeeds, returns exactly one valid UTF-8 text per physical page in
order, and each page is empty after trimming Unicode whitespace. Non-whitespace
text, malformed extraction output, wrong page count or an extraction failure
from an established runtime makes the OCR input ineligible and its Vision bundle
`invalid` at capture. Failure to establish the pinned runtime or sandbox,
cancellation or checked storage I/O failure fails capture. Neither outcome
permits a send. A later parser failure cannot trigger OCR.

## Canonical bytes and recipes

The schemas below list JSON keys in wire order. Use compact UTF-8 JSON with Go
`encoding/json.Marshal` struct escaping, including its default HTML escaping.
Preserve string code points, reject invalid UTF-8 and unpaired surrogates, and
use decimal integers for integer fields. Reject duplicate keys, unknown or
missing fields, wrong types, unsupported versions and noncanonical bytes. Reject
`null` except where explicit. JSON has no trailing LF. JSON Lines has exactly
one canonical object followed by LF on every line. Digests are SHA-256 of the
specified bytes, encoded as 64 lowercase hex characters. File digests include
any LF bytes. Ledger record digests use the existing framing and exclude the
line's LF. Sizes count bytes. Physical page numbers start at 1.

Each bundle has its own `recipe.json`. Its digest identifies the full recipe.
Accept the known recipes for each registry version. A pinned setting change
requires a new recipe ID, even for a reread with the same provider selector.

Vision recipe keys in order:

| Keys                                                             | Values                                                                                                                                                                                                                                                                         |
| ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `schema_version`, `id`                                           | `1`, registry Vision recipe ID.                                                                                                                                                                                                                                                |
| `renderer`, `renderer_version`                                   | `pdftoppm`, `26.11.0`.                                                                                                                                                                                                                                                         |
| `metadata_tool`, `metadata_args`                                 | `pdfinfo` from the same Poppler version, `["-f","1","-l","500","-box","input.pdf"]`.                                                                                                                                                                                           |
| `renderer_args`                                                  | `["-jpeg","-jpegopt","quality=90","-gray","-f","{first}","-l","{last}","-r","{dpi}","-cropbox","-scale-to","{cap}","input.pdf","page"]`. Use the 200 dpi target and the [existing JPEG adapter](../../apps/corpus/internal/ocrcheck/jpeg.go) to resolve the four placeholders. |
| `endpoint`, `request_mode`, `feature`, `model`, `language_hints` | `https://vision.googleapis.com/v1/images:annotate`, `direct-inline-jpeg`, `DOCUMENT_TEXT_DETECTION`, `builtin/latest`, `["vi"]`.                                                                                                                                               |
| `request_version`, `result_version`, `validator_version`         | `1`, `1`, `1`.                                                                                                                                                                                                                                                                 |

Claude checker recipe v1 keys in order. The
[OpenAI checker](frameworks-ocr-openai.md#recipe-and-request) defines its v2
values and additional fields.

| Keys                                                                                                 | Values                                                                                                                                            |
| ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| `schema_version`, `id`                                                                               | `1`, registry checker recipe ID.                                                                                                                  |
| `endpoint`, `count_endpoint`, `api_version`, `request_mode`                                          | `https://api.anthropic.com/v1/messages`, `https://api.anthropic.com/v1/messages/count_tokens`, `2023-06-01`, `direct-inline-page-pairs`.          |
| `model`, `effort`, `thinking`, `context_tokens`, `max_output_tokens`                                 | `claude-opus-5-5`, `high`, `adaptive`, `1000000`, `32000` (the last two are integers).                                                            |
| `request_version`, `instruction_version`, `instruction_sha256`, `schema_version_id`, `schema_sha256` | `1`, `framework-ocr-instruction-1`, SHA-256 of the exact instruction bytes, `framework-ocr-schema-2`, SHA-256 of the exact provider schema bytes. |
| `result_version`, `validator_version`                                                                | `1`, `1`. The checker inherits the renderer through the bound Vision manifest and uses that bundle's JPEGs.                                       |

The pinned instruction and schema bytes are in
[`recipe.go`](../../internal/frameworks/ocr/recipe.go). The Vision bundle key is
the hash of the canonical object with ordered keys `code`, `version`,
`pdf_sha256`, `recipe_sha256`, `terms_sha256`. The existing checker key stays
the hash of the canonical object with ordered keys `vision_manifest`, `recipe`,
`terms`, holding the Vision manifest, checker recipe and checker terms digests.
The pair changes the checker key. All pairs reuse the published Vision bundle.

Keep the existing terms digest. Hash the bytes produced by marshaling the
[`OCRTerms`](../../internal/frameworks/registry/ocr_terms.go) struct as JSON.
Its keys are `Provider`, `Operations`, `AccountProfile`, `Payload`,
`TrainingUse`, `Retention`, `Exceptions`, `TermsURLs`, `ReadOn`, `ApprovedOn`,
`ReviewUntil`, in that order. Each operation has `Origin`, `Method`, `Path` in
that order. Preserve array order. Hash the record alone, without its terms ID or
an LF. Resolve the ID and approval from the registry frozen in the snapshot.

## Bundle files and ledger proof

Live paths are relative to `FRAMEWORKS_WORK_DIR/ocr/`. Vision uses
`vision/<Vision key>/` and API checks use `check/<checker key>/`. The
[agent publisher](frameworks-ocr-agent.md#publish-agent-results) owns agent
paths. Bundles hold `manifest.json`, `recipe.json` and the members below.
Publish each directory whole, with exclusive sync-and-rename under the
preparation lock. Use checked `0700` directories and `0600` files. Refuse links
and extra entries. A file reference is an object with `sha256`, `size`, in that
order.

Stage a directory under the lock in its parent, named with a fixed prefix and 32
lowercase hex. A failed publication removes its stage before it releases the
lock; preparation removes a leftover stage under the lock before it publishes.
Read members by streaming: compare the size with the file reference before
reading and hash while reading. Bounds: `manifest.json` and `recipe.json` at
most 1 MiB each; at most 500 images of at most 7,000,000 bytes each (the Vision
request page bound); one page text at most 1,000,000 UTF-8 bytes, so a
`pages.jsonl` row is at most 6,001,024 bytes; `check.json` within the bound of
its ledger evidence file. The Vision response validator and the checker input
use the same page text bound, so every accepted reading fits its bundle.

Vision `manifest.json` has ordered keys `schema_version` (integer `1`), `code`,
`version`, `pdf_sha256`, `recipe` (file reference), `terms_id`, `terms_sha256`,
`ledger` (prefix reference), `pages` (file reference for `pages.jsonl`),
`images` (array of file references for `images/1.jpg` through `images/N.jpg`,
with unpadded decimal numbers). The image array length is the page count.
`pages.jsonl` has one row per image in physical order, with keys `page`, `text`,
`image_sha256`. Keep blank pages and the exact Vision text. Require at least one
nonempty reading. The `image_sha256` must match the image reference.

Check `manifest.json` has ordered keys `schema_version` (`1` for API checks),
`code`, `version`, `pdf_sha256`, `vision_manifest_sha256`, `recipe` (file
reference), `terms_id`, `terms_sha256`, `ledger` (prefix reference), `evidence`
(file reference for `check.json`). API `check.json` is the reconciled
[closed checker evidence](frameworks-ocr-ledger.md#durable-evidence-and-recovery)
from `calls/<attempt ID>.json`. The
[agent bundle](frameworks-ocr-agent.md#import-and-proof) adds its own manifest
version and proof. Choose the reader by recipe.

A prefix reference has ordered keys `ledger_id` (32 lowercase hex), `sequence`
(nonnegative integer), `sha256` (ledger record digest at that sequence). Read
and validate the live ledger and checkpoint under the OCR lock. Bind each
bundle's prefix through the last record needed for its proof. The proof uses all
attempt and paid-send records for the bundle key within that prefix, including
retries. Check that the live chain extends the bound prefix and has no later
attempt, paid send or supersession for that key before accepting it. Unrelated
attempt records in the chain carry no authority for the bundle. If capture finds
corrupt bundle members but the paid evidence still verifies, preparation retires
the directory by exclusive rename under the lock to
`retired/<32 lower-case hex>` relative to the live OCR root. It republishes from
the verified evidence without a debit. Use the same retirement path for bundles
invalidated by supersession. Only a damaged paid attempt qualifies for
`supersede`. Existing snapshots retain their original evidence.

- Vision proof requires exactly one unsuperseded verified success per page. The
  parent attempt, send and reading must bind the edition, PDF, bundle key, page
  number, image hash and terms using the existing ledger rules. Construct the
  per-page record using ordered keys `bundle`, `page`, `image_sha256`,
  `attempt`, `text` from the key, page row and ledger attempt. Its canonical
  hash must match that attempt's terminal `page` record and its anchor.
- API check proof requires exactly one unsuperseded success for the key, with
  matching input and evidence digests. Verify the paid `checker` send's parent,
  provider, preflight and pinned usage rates. Recompute `input_sha256` with the
  step-2 framing. Write the page count as an unsigned 64-bit big-endian integer.
  In physical order write each JPEG length (same integer format), JPEG bytes,
  text UTF-8 byte length (same format), then text bytes. Hash the concatenation.
  Revalidate the closed result against those pages.
- Require [body approval](frameworks-ocr-ledger.md#sends) for all paid intents
  except those proven unsent. Include superseded attempts. Verify any
  [switch binding](frameworks-ocr-ledger.md#billing-refusals) in the chain. A
  debit with no intent supplies no result. Match the decision to the send ID and
  terms digest. Match the intent's operation, edition, PDF, terms ID and digest
  to the attempt, manifest and approved registry record. A result without its
  gate record, or a missing, unapproved, altered or out-of-window terms binding,
  invalidates the bundle. The window runs from `approved_on` at 00:00 UTC
  inclusive to the day after `review_until` at 00:00 UTC exclusive. Later expiry
  leaves an in-window decision valid.

## Capture and replay

For each OCR-enabled release edition, capture hashes the registered PDF and
validates the expected live bundles against their keys, members and proof.
Before accepting a Vision bundle, recheck scan eligibility. Verify every Vision
JPEG hash and byte-compare every image with a rerender of the verified PDF using
the pinned renderer. A byte difference invalidates the bundle. Keep the exact
JPEG bytes that were sent. Capture makes no provider calls.

Write private `snapshot/ocr/selection.jsonl`, sorted by `(code, version)` in
byte order, with one row per OCR-enabled release edition. Write an empty file
when the release has none. The row has ordered keys `schema_version` (integer
`1`), `code`, `version`, `pdf_sha256`, `vision`, `checker`. Each of the last two
is an object with ordered keys `status`, `manifest_sha256`. Status is
`verified`, `missing` or `invalid`; the digest is null for `missing` or
`invalid`. Record each independently. Use the identity-validated Vision manifest
digest to find checker candidates in registry order. Select the first verified
check regardless of verdict. Keep Vision when no check verifies. If any
candidate is invalid and none verifies, record `invalid`. Otherwise record
`missing`, including when the Vision manifest is unidentified. A check with
mismatched Vision input members is invalid. Operational errors fail capture.
Preparation and the local gate share this selector.

Copy verified bundles to `ocr/vision/<manifest SHA-256>/` and
`ocr/check/<manifest SHA-256>/` in the snapshot, preserving their file names.
For a checker-only verified selection, also seal the identity-validated Vision
`manifest.json`, `pages.jsonl` and `images/1.jpg` through `images/N.jpg` under
`ocr/check-input/<vision_manifest_sha256>/`. These files prove the checker input
independently of Vision readiness.

When any bundle is verified, freeze the exact ledger JSON Lines prefix under
`ocr/ledger.jsonl`, through the largest sequence named by a verified manifest.
Verify and seal the
[private overrun approval files](frameworks-ocr-ledger.md#private-overrun-approval)
referenced by any record in the frozen prefix, so the sealed chain validates
whole, at the same relative `ocr/overrun-approvals/` paths. Seal the
[OpenAI API activation records](frameworks-ocr-openai.md#activation-record-and-replay)
named in the prefix at their original relative paths. Replay uses them for
admission and reserve checks. Bind every frozen file in the snapshot manifest,
including the registry, PDF, selection and [waivers](frameworks-ocr-waivers.md).
Replay checks the hashes and file references and resolves every verified
selection to its manifest and proof. For every verified checker, verify the
bound Vision manifest, page rows and JPEG bytes from the verified Vision bundle
or `ocr/check-input/`. Recompute `input_sha256` and revalidate the closed result
against those inputs. Use the sealed selection and registry. Ignore current
terms expiry and live order.

### Recipe rollout

Read old runs with snapshot 2 and parse 5 or snapshot 3 and parse 6. Validate
both pairs against their closed shapes. Snapshot 3 adds
`parameters.ocr_selection: 1` to snapshot 2. Parse 6 adds
`parameters.ocr_gate: 1` and `parameters.ocr_waivers: 1`. Each
`parameters.parsers` binding requires a boolean `ocr_pages`, true only for that
capability, with `layout` and `bbox` false. Require `pdf_runtime_sha256` exactly
when a binding needs the PDF runtime.

Deploy the [new pair's readers](frameworks-build.md#snapshot-manifest) before
publishing a release or registering new checker recipes. Rebuild from `snapshot`
or use a new release ID for new evidence, checker order or waivers. Capture and
replay snapshot 4 in a synthetic run without an OCR page parser. Check that the
snapshot seals an empty OCR selection and replay succeeds with parse 7.

### Capture failures

A missing, unreadable or mismatched registered PDF, malformed registry or
operational I/O failure fails `snapshot`. After registry shape validation,
resolve each selected terms ID and check its record separately. An absent or
unapproved record makes that bundle `invalid`. With valid terms, an absent
expected bundle directory is `missing`. An existing bundle with a missing
member, bad bytes, missing or broken ledger proof, or an ineligible scan is
`invalid`. Capture opens the ledger read-only under the lock. A ledger that
needs paid evidence recovery or a checkpoint advance fails capture. Ignore
unreferenced agent files. With valid terms and no OCR root, bundles are
`missing`. Unsafe paths, lock failures, other read failures and write failures
are step errors. Missing or mismatched bytes in the sealed snapshot, or a
verified selection that fails its frozen proof, are integrity errors.

## Parse gate and gap propagation

`parse` checks the frozen statuses and proof before opening a parser. The local
diagnostics, edges and title commands use the same readiness gate and selector
on verified local inputs. The
[correction extension](frameworks-ocr-corrections.md#re-check-selection-and-replay)
selects a corrected reading when eligible. Otherwise require verified Vision and
one verified check from the selector. A complete `rejected` check, or a
structural finding without an exact applicable
[waiver](frameworks-ocr-waivers.md), also blocks the gate. The
[private approval check](frameworks-ocr-approvals.md#parser-input) gates parse 7
and local OCR parser input. An OCR-only edition needs no extraction at replay.
For a reading admitted to the parser, a flagged check, including a valid waiver,
yields one version-level `ocr_flagged` text gap with null citation and count 1.
Use `text_source=ocr` on the selected source row. Only a complete parse with a
`clean` check sets `text_complete=true`.

For a blocked version, emit exactly one parse gap with keys `kind`, `code`,
`version`, `citation`, `count`. Use `kind="ocr_blocked"`, `citation=null`,
`count=1` and the exact registry edition. Keep the version and selected source
row, with `text_source=ocr` and `text_complete=false`. Emit no controls, chunks
or citations for that version. Build loads this gap when downstream steps can
complete. Keep the private parse gap available when a later step fails.

Build checks CSV syntax and edition identities globally. Only build defers
citation membership and title coverage, and only for a version with
`ocr_blocked`. Independently admitted mapping keys for that version stay
unresolved under the existing [relate rules](frameworks-build.md#steps).
`check-titles` fails if any requested edition cannot be verified.
`import-titles` fails before replacement and keeps the existing file when an
edition it must verify cannot pass the gate. A parser error after admission,
including an invalid citation, count or lineage, fails the step.

## Shared output and signing

The rules for every shared output channel and the signing boundary are in
[framework OCR output and signing](frameworks-ocr-output.md).
