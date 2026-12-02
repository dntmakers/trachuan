# Framework OCR agent dispatch

[Corrections](frameworks-ocr-corrections.md) and corrected re-checks reuse the
[Vision batch flow](frameworks-ocr-agent.md#export) and carry an echoed reply
binding. All agent imports use the private handoff. For corrections and
re-checks, use the approved
[agent terms](frameworks-ocr-terms.md#coding-agent-corrections-and-re-checks).

## Private handoff

Run `correction-export <code> <version> --handoff <id>` or
`agent-export <code> <version> --handoff <id>` under `corpus frameworks ocr`.
The latter starts a corrected re-check. `agent-export` without that option
exports a Vision check. Imports take `code`, `version` and `--run-id <id>`.

The operator places a canonical request file at `ocr/handoff/<id>.json` under
the checked work root. Its ordered keys are `schema_version` (`1`), `code`,
`version`, `operation` (`correction` or `corrected_check`) and
`input_manifest_sha256`. For `correction` it names the source check. Resolve the
exact digest with the existing Vision check lookup, then among committed
`agent_check` records that carry `corrected_manifest_sha256`. Consider each
completion once. A committed candidate whose bundle is missing or unreadable is
not a match and invalidates only itself. Refuse a missing or ambiguous match.
Its manifest version and reading binding identify the
[base](frameworks-ocr-corrections.md#base-reading). For `corrected_check` it
names the corrected reading, resolved among committed `ocr_correction` records
under the same candidate rule. Require the request identity and operation to
match the command and verify the referenced evidence under the OCR lock. IDs are
32 lowercase hex. Manifest digests travel only in checked private files.

Publish a private `handoff.json` inside each run directory before reporting the
run. Write the import outcome under `ocr/handoff-results/<run ID>.json`. Its
ordered fields are `schema_version` (`1`), `run_id`, `operation`
(`vision_check`, `corrected_check` or `correction`), `code`, `version`,
`batch_page_counts` (ordered integers), `input_manifest_sha256`, `output_key`,
`output_manifest_sha256`, `verdict`, `finding_count`, `dropped_equal` and
`failed_batches` (sorted batch numbers). The page-count array gives the batch
count and total pages. The output key and manifest digest are lowercase SHA-256
values. Use null for unavailable outputs and `[]` when no batch failed. Publish
updates by durable rename under the lock. The operator can use an output
manifest digest in a later private request.

Follow the [shared output rules](frameworks-ocr-output.md#shared-output).
Successful correction and corrected re-check exports write only the run ID and
LF on stdout. Every import keeps stdout and stderr empty from parent process
entry, before arguments or run kind are known, through exit. The exit code is
the shared result. Write verdicts, digests and failed batches to the handoff. If
a broken run cannot be bound to a checked handoff, apply the shared output rules
for private diagnostics. Source content stays in the checked batch and evidence
files. Handoff files are single-link regular files with mode `0600`, at most 1
MiB, in checked `0700` directories. Validate their canonical shapes and
permissions before use.

## Reply binding and receipts

Keep the existing export directories and file safety. A correction uses
`ocr/correction/<run ID>/` and includes only pages with retained source
findings, in physical order, in batches of eight. Each batch also holds
`findings.json`, a canonical array sorted by local page and finding digest.
Entries have ordered keys `finding_sha256`, `page` (local), `kind`, `ocr`,
`pdf`, `note`, `affects_structure`. Compute each digest from the
[physical-page finding](frameworks-ocr-waivers.md#file-and-finding-identity).
Correction `batches.json` uses the Vision checker shape with schema version `2`,
inserts `source_check_manifest_sha256` after `vision_manifest_sha256` and
appends a `findings` file reference to each batch item. The Vision digest names
the root and the source check digest binds the base. Its `input_sha256` is the
framed digest of all base page pairs. Use the root JPEGs and the exact base text
in each pair. A correction of Vision keeps the existing descriptor bytes. The
corrected checker uses the
[corrected reading descriptor](frameworks-ocr-corrections.md#re-check-selection-and-replay).

Each batch has a `binding.json` and an initially empty `reply.json`. The
canonical binding has ordered keys `run_id`, `operation`, `batch_input_sha256`.
The batch digest hashes canonical JSON with ordered keys `batches_sha256`
(digest of the full verified `batches.json`) and `batch` (integer). The batch
descriptor binds the recipe, terms, edition, input manifest and exact file
references. Recompute the descriptor and binding from verified inputs.

Check the terms window and the operator's confirmation before dispatch. Each
fresh subagent receives one batch and writes a closed reply with `binding`
followed by `edits` for a correction or `result` for a corrected re-check.
Verify all three echoed fields before passing the payload to the edit proof or
findings validator. Use the
[Vision receipt shape](frameworks-ocr-agent.md#batch-dispatch). The primary
records one receipt per batch without reading replies. Import verifies the
receipt's hash and size against that batch's reply and requires one runtime
model ID across the run. A failed or missing batch fails the run. Start a new
export with a fresh run ID.

For each receipt require an in-window `dispatched_at` between input evidence
completion and the import record's `at`, inclusive. For corrections, input
completion is the latest terminal time of the Vision and source check proofs
when Vision is the base. For a corrected base use the UTC `at` of the verified
source re-check's `agent_check` record. For corrected re-checks, use the
correction completion time. Seal each receipt with the exact raw reply in batch
order. Replay checks the same bindings and times from the sealed evidence.

## Pinned briefs

Pin the correction brief under the existing agent byte convention. Substitute
only the absolute batch directory and page count.

```text
Act as the OCR corrector for one batch. Read only the input files in {dir}, including binding.json, and {dir}/../../instruction.txt, {dir}/../../schema.json and {dir}/../../edition.json. Open each of 1.jpg through {count}.jpg with an image-reading tool so its pixels reach your model. Pair each image with the same-numbered .txt file and its entries in findings.json. Follow instruction.txt exactly. Copy binding.json's object into the binding field. Write the raw JSON matching schema.json, and nothing else, to {dir}/reply.json. Number pages 1 through {count}. Do not use OCR tools or read any other file. Reply to me with exactly three lines: your runtime model ID, the SHA-256 of your reply.json, and its byte length. If you cannot view every image, write nothing and reply with one line: cannot view images.
```

The corrected checker uses the fixed Vision instruction and findings schema
inside its reply envelope. Pin the following brief with the same substitutions:

```text
Act as the OCR checker for one batch. Read only the input files in {dir}, including binding.json, and {dir}/../../instruction.txt, {dir}/../../schema.json and {dir}/../../edition.json. Open each of 1.jpg through {count}.jpg with an image-reading tool so its pixels reach your model. Pair each image with the same-numbered .txt file. edition.json names the edition the pages must belong to. Follow instruction.txt exactly for the result field. Copy binding.json's object into the binding field. Write the raw JSON matching schema.json, and nothing else, to {dir}/reply.json. Number pages 1 through {count}. Do not use OCR tools or read any other file. Reply to me with exactly three lines: your runtime model ID, the SHA-256 of your reply.json, and its byte length. If you cannot view every image, write nothing and reply with one line: cannot view images.
```

## Synthetic acceptance

Run the CLI through its parent process for Vision, corrected and broken
`agent-import` runs. Assert empty stdout and stderr for success and failure,
including an undecodable run and arguments that fail before classification.
Verify the exit code and private handoff for known runs. Verify that correction
and corrected re-check exports return only the run ID.

For corrections and corrected re-checks, swap replies across batches, operations
and runs, even with updated receipt hashes and sizes. Refuse each mismatch at
import and replay. Refuse receipts dated before input completion or after the
import record. A missing or invalid reply fails the whole run.
