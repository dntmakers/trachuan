# Control frameworks: freeze OCR evidence

Capture verified OCR before parsing. Capture checks local inputs under the
[build safety rules](frameworks-build.md#runs-resume-and-failure). Replay uses
only sealed bytes and makes no provider calls. This keeps releases reproducible
after terms expire or a new reading is prepared.

## Registry and scan eligibility

`frameworks[].ocr` is optional. Its closed YAML mapping has exactly these
required fields:

| Field            | Value                                                                                             |
| ---------------- | ------------------------------------------------------------------------------------------------- |
| `schema_version` | Integer `1`.                                                                                      |
| `source`         | Exact `files[].path` of the registered PDF in the same edition.                                   |
| `vision_recipe`  | `vision-ocr/builtin-latest/framework-ocr-vision-1`.                                               |
| `checker_recipe` | `claude-opus-5-5/high/framework-ocr-check-1`.                                                     |
| `vision_terms`   | Registry terms ID for `google-vision`. The first send client supports `google-vision-2026-11-28`. |
| `checker_terms`  | Registry terms ID for `claude`. The first send client supports `claude-commercial-2026-11-28`.    |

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
Only the registry recipe IDs above are supported in version 1. A change to a
pinned setting requires a new recipe ID, even for a deliberate reread with the
same provider selector.

Vision recipe keys in order:

| Keys                                                             | Values                                                                                                                                                                                                                                                                         |
| ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `schema_version`, `id`                                           | `1`, registry Vision recipe ID.                                                                                                                                                                                                                                                |
| `renderer`, `renderer_version`                                   | `pdftoppm`, `26.11.0`.                                                                                                                                                                                                                                                         |
| `metadata_tool`, `metadata_args`                                 | `pdfinfo` from the same Poppler version, `["-f","1","-l","500","-box","input.pdf"]`.                                                                                                                                                                                           |
| `renderer_args`                                                  | `["-jpeg","-jpegopt","quality=90","-gray","-f","{first}","-l","{last}","-r","{dpi}","-cropbox","-scale-to","{cap}","input.pdf","page"]`. Use the 200 dpi target and the [existing JPEG adapter](../../apps/corpus/internal/ocrcheck/jpeg.go) to resolve the four placeholders. |
| `endpoint`, `request_mode`, `feature`, `model`, `language_hints` | `https://vision.googleapis.com/v1/images:annotate`, `direct-inline-jpeg`, `DOCUMENT_TEXT_DETECTION`, `builtin/latest`, `["vi"]`.                                                                                                                                               |
| `request_version`, `result_version`, `validator_version`         | `1`, `1`, `1`.                                                                                                                                                                                                                                                                 |

Checker recipe keys in order:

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

Keep the existing terms digest. Hash the bytes produced by marshaling the
[`OCRTerms`](../../internal/frameworks/registry/ocr_terms.go) struct as JSON.
Its keys are `Provider`, `Operations`, `AccountProfile`, `Payload`,
`TrainingUse`, `Retention`, `Exceptions`, `TermsURLs`, `ReadOn`, `ApprovedOn`,
`ReviewUntil`, in that order. Each operation has `Origin`, `Method`, `Path` in
that order. Preserve array order. Hash the record alone, without its terms ID or
an LF. Resolve the ID and approval from the registry frozen in the snapshot.

## Bundle files and ledger proof

Live paths are relative to `FRAMEWORKS_WORK_DIR/ocr/`. The Vision bundle is
`vision/<Vision key>/`; the checker bundle is `check/<checker key>/`. Each holds
`manifest.json`, `recipe.json` and the members below. Publish each directory
whole, with exclusive sync-and-rename under the preparation lock. Use checked
`0700` directories and `0600` files. Refuse links and extra entries. A file
reference is an object with `sha256`, `size`, in that order.

Vision `manifest.json` has ordered keys `schema_version` (integer `1`), `code`,
`version`, `pdf_sha256`, `recipe` (file reference), `terms_id`, `terms_sha256`,
`ledger` (prefix reference), `pages` (file reference for `pages.jsonl`),
`images` (array of file references for `images/1.jpg` through `images/N.jpg`,
with unpadded decimal numbers). The image array length is the page count.
`pages.jsonl` has one row per image in physical order, with keys `page`, `text`,
`image_sha256`. Keep blank pages and the exact Vision text. Require at least one
nonempty reading. The `image_sha256` must match the image reference.

Check `manifest.json` has ordered keys `schema_version` (integer `1`), `code`,
`version`, `pdf_sha256`, `vision_manifest_sha256`, `recipe` (file reference),
`terms_id`, `terms_sha256`, `ledger` (prefix reference), `evidence` (file
reference for `check.json`). `check.json` is the exact successful, reconciled
[closed checker evidence](frameworks-ocr-ledger.md#durable-evidence-and-recovery)
from `calls/<attempt ID>.json`. Reuse the existing evidence version and
validator in
[`ledger_evidence.go`](../../internal/frameworks/ocr/ledger_evidence.go).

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
- Check proof requires exactly one unsuperseded verified checker success for the
  key, with matching input and evidence digests. Verify the paid `checker`
  send's parent and the existing preflight binding. Recompute `input_sha256`
  with the step-2 framing. Write the page count as an unsigned 64-bit big-endian
  integer. In physical order write each JPEG length (same integer format), JPEG
  bytes, text UTF-8 byte length (same format), then text bytes. Hash the
  concatenation. Revalidate the closed result against those pages.
- Verify the ledger's [body approval](frameworks-ocr-ledger.md#sends) for every
  paid intent under the bundle key that is not closed by a durable `not_sent`.
  Include unsuccessful and superseded attempts. A debit with no intent supplies
  no result. Match the decision to the send ID and terms digest. Match the
  intent's operation, edition, PDF, terms ID and digest to the attempt, manifest
  and approved registry record. A result without its gate record, or a missing,
  unapproved, altered or out-of-window terms binding, invalidates the bundle.
  The window runs from `approved_on` at 00:00 UTC inclusive to the day after
  `review_until` at 00:00 UTC exclusive. Later expiry leaves an in-window
  decision valid.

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
`invalid`. Record each independently. In particular, keep verified Vision when
the check is missing or invalid. Look up the checker using the digest of an
identity-validated Vision manifest. If the Vision manifest cannot be identified,
set the checker status to `missing`. If the checker exists but the Vision page
and image bytes needed to verify it do not match their references, set the
checker status to `invalid`.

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
referenced by debits needed for any verified proof, at the same relative
`ocr/overrun-approvals/` paths. Replay uses those sealed files. Bind every
frozen file in the snapshot manifest, including the registry, PDF, selection and
[waivers](frameworks-ocr-waivers.md). Replay checks the hashes and file
references and resolves every verified selection to its manifest and proof. For
every verified checker, verify the bound Vision manifest, page rows and JPEG
bytes from the verified Vision bundle or `ocr/check-input/`. Recompute
`input_sha256` and revalidate the closed result against those inputs. Replay
uses sealed images and ignores current expiry.

### Recipe rollout

Deploy the readers for `snapshot` 2 with `parse` 5 and for `snapshot` 3 with
`parse` 6 before publishing with the latter pair. Validate each pair against its
own closed shapes; nothing else changes. Snapshot 3 adds
`parameters.ocr_selection: 1` to the version 2 parameters. Parse 6 adds
`parameters.ocr_gate: 1` and `parameters.ocr_waivers: 1`, each
`parameters.parsers` binding gains a required boolean `ocr_pages` (true only for
that capability, with `layout` and `bbox` false), and `pdf_runtime_sha256` is
present exactly when a binding needs the PDF runtime. To adopt OCR in a local
run on snapshot 2, explicitly rebuild from `snapshot` or start a new release ID.
Replay of a sealed run uses its recorded recipes. Use the same rebuild rule to
pick up new evidence or waivers.

### Capture failures

A missing, unreadable or mismatched registered PDF, malformed registry or
operational I/O failure fails `snapshot`. After registry shape validation,
resolve each selected terms ID and check its record separately. An absent or
unapproved record makes that bundle `invalid`. With valid terms, an absent
expected bundle directory is `missing`. An existing bundle with a missing
member, bad bytes, missing or broken ledger proof, or an ineligible scan is
`invalid`. Missing live evidence does not initialize or repair the ledger.
Unsafe paths, lock failures, other read failures and write failures are step
errors. Missing or mismatched bytes in the sealed snapshot, or a verified
selection that fails its frozen proof, are integrity errors.

## Parse gate and gap propagation

`parse` checks the frozen statuses and proof before opening a parser. The local
diagnostics, edges and title commands use the same readiness gate and selector
on verified local inputs. Two verified bundles are required. A complete
`rejected` check, or a structural finding without an exact applicable
[waiver](frameworks-ocr-waivers.md), also blocks the gate. On admission pass one
unchanged Vision text string per physical page in order, including empty
strings. An OCR-only edition requires no PDF extraction runtime at replay. A
flagged check, including a valid waiver, yields one version-level `ocr_flagged`
text gap with null citation and count 1. Use `text_source=ocr` on the selected
source row. Only a complete parse with a `clean` check sets
`text_complete=true`.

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

From CLI entry to exit, hold all shared output until the build can classify its
inputs. On resume, classify from the sealed registry before any progress output.
On a new run, classify the registry to be captured. For licensed inputs or
inputs whose classification cannot be verified, emit exactly the fixed line
`frameworks build started` followed by LF on stdout. Suppress other stdout,
stderr, child streams, logs and metrics. Return the normal command exit status.

OCR prepare, dry run, abandon and retry emit no shared payload or outcome
details. Keep attempt IDs, outcome details and diagnostics in checked private
files. See
[licensed material](frameworks-access.md#licensed-material-and-where-it-may-be)
for the metadata boundary. Apply the same output rule to early setup and
validation errors. Keep command diagnostics in memory until a private work path
has been checked, then write them to
`FRAMEWORKS_WORK_DIR/diagnostics/<UTC time>-<32 lower-case hex>.log` (mode
`0600`, checked like the OCR root); without a checked path they are dropped at
exit.

`ocr --dry-run` verifies local roots, registry metadata, the PDF size and hash,
and scan eligibility only. Make no provider call, including OAuth, identity
preflight and token counting. Create no debit or bundle. Under checked
`ocr/estimates/`, write a private canonical JSON file per invocation, with a
random 32 lowercase hex basename and `.json` suffix. Its keys are
`schema_version` (integer `1`), `code`, `version`, `pdf_sha256`, `page_count`,
`vision_requests` (one per physical page for a fresh reading), and
`checker_reservation_microusd` (the configured recipe's worst-case reservation).
Shared output carries no estimate or path.

Under the [build threat model](frameworks-build.md#runs-resume-and-failure),
which covers accidental changes and trusts processes running under the build
account, an `ocr_blocked` candidate cannot be signed. The evaluator restores the
exact dump and refuses `quality_pass` when any blocking gap exists. The signer
trusts the evaluator report, verifies its binding to the dump SHA-256 and
requires `quality_pass=true`. The signer does not restore the dump. A hostile
same-UID process could forge the report and lies outside this guarantee.
[Signing checks](../../deploy/github/frameworks_release.py).
