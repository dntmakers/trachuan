# Control frameworks: OCR review and waivers

Review structural findings against the exact registered PDF. Keep machine
findings and the review queue in the checked OCR work directory. Repair a real
discrepancy through a [corrected reading](frameworks-ocr-corrections.md) and its
own check. Keep earlier evidence and snapshots for replay.

Preparation writes the review queue for each check manifest to
`FRAMEWORKS_WORK_DIR/ocr/review/<check manifest SHA-256>.json` (mode `0600`):
canonical JSON with the edition code, version, PDF SHA-256 and check manifest
digest, and one entry per blocking finding with its finding digest, page and
kind, sorted by page and digest. Its canonical JSON object has, in order,
`schema_version` (integer `1`), `code`, `version`, `pdf_sha256`,
`check_manifest_sha256` and `findings`; each `findings` entry has, in order,
`finding_sha256`, `page` (integer) and `kind`, the names the waiver file uses.
An empty list is `[]`. It holds no provider text beyond the validated finding
fields, and it is the input for writing waivers.

## File and finding identity

The optional file is `FRAMEWORKS_SOURCE_DIR/trachuan/ocr-waivers.yaml`. The
owner versions it in the private source repository. Capture its exact bytes at
the same relative path, `trachuan/ocr-waivers.yaml`, in the snapshot when
present, like the other private inputs. Absence means no waivers. Follow the
[licensed material rules](frameworks-access.md#licensed-material-and-where-it-may-be).

Read a single UTF-8 YAML document with a closed mapping at every level. Reject
aliases, anchors, merge keys, custom tags, duplicate keys, unknown fields, wrong
types and nulls. All fields below are required. An empty list uses `[]`.

| Mapping | Fields                                                                                                     |
| ------- | ---------------------------------------------------------------------------------------------------------- |
| Root    | `schema_version` (integer `1`), `waivers` (list of edition mappings).                                      |
| Edition | `code`, `version`, `pdf_sha256`, `check_manifest_sha256` (strings), `findings` (list of finding mappings). |
| Finding | `finding_sha256`, `page_reading`, `rationale` (strings).                                                   |

The edition identity is exact registry `code` and `version`. Its binding is that
identity plus the registered PDF SHA-256 and the frozen check manifest SHA-256.
Both digest fields in the edition mapping are 64 lowercase hex characters.

A finding digest is SHA-256 over one canonical UTF-8 JSON object with no
trailing newline. Its ordered fields are `page` (integer), `kind`, `ocr`, `pdf`,
`note`, `affects_structure` (strings), from the stored validated check. Use the
[canonical byte rules](frameworks-ocr-freeze.md#canonical-bytes-and-recipes). Do
not trim or normalize the fields for this digest. Reject duplicate identical
canonical findings in the checker bundle before any waiver evaluation.

Blocking findings are `article_label`, `document_number`, and `missing_text` or
`extra_text` with `affects_structure` equal to `yes` or `uncertain`. A reviewer
records the page reading and explains why the finding cannot change an
identifier, citation or required boundary. The reading may differ from the OCR
text. It serves as review evidence only.

## Validation and effect

The
[corrected reading selector](frameworks-ocr-corrections.md#re-check-selection-and-replay)
uses these checks in candidate order. Only the chosen check's exact waiver can
trigger the coverage error below.

1. Validate the entire file's shape, the existence of every named edition in the
   registry, and uniqueness by `(code, version)` even across different digests.
   Any failure is a step error. Do this even if no entry can apply. The file is
   at most 16 MiB; a larger file is a step error at snapshot capture and at
   every gate that reads it.
2. Ignore coverage for known editions outside the gate scope. The build scope is
   the release. [OCR acceptance](frameworks-ocr-acceptance.md) scopes coverage
   to its requested edition. Within scope, ignore coverage when the PDF or check
   manifest digest differs or there is no verified check manifest.
3. For an exact current binding, require a nonempty blocking finding set and
   exactly one entry per blocking finding. Reject missing, extra, duplicate or
   malformed digests and `page_reading` or `rationale` that is blank after
   trimming Unicode whitespace. Any failure is a `parse` step error. Apply the
   entry as a whole only after these checks pass.
4. Only an otherwise usable complete check can pass the OCR gate with a waiver.
   A rejected, missing or incomplete check stays blocked. A valid waiver leaves
   the check flagged and resolves its blocking findings for the OCR gate. For a
   corrected reading, bind its own check, never the source check. The
   [approval gate](frameworks-ocr-approvals.md#parser-input) governs parser
   input.
