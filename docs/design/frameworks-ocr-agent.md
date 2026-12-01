# Framework OCR agent checker

The `agent` checker cross-checks a registered scan's verified Vision bundle with
the owner's coding agents on the MacBook instead of a paid API. The primary
Claude Code session dispatches the user-level `sol` subagent (OpenAI Sol through
the owner's ChatGPT sign-in), one fresh subagent per batch. A blind synthetic
pilot on 2026-11-30 read two A4 pages at 200 dpi, found the four planted
discrepancies and reported none on the clean page; its JSON passed the existing
validator unchanged. The route needs no API credit and charges no OCR ledger
debit. [Corrected readings](frameworks-ocr-corrections.md) reuse this batch
route for proposing edits and checking the corrected text. This note defines the
shared flow and its original Vision input.

## Recipe

`agent-sol/framework-ocr-check-agent-1` uses `coding-agents-2026-11-30`. Its
recipe has ordered keys `schema_version` (`3`), `id`, `request_mode`
(`coding-agent-batches`), `agent` (`sol`), `batch_pages` (`8`),
`max_reply_bytes` (`262144`), `brief_sha256`, `instruction_version`,
`instruction_sha256`, `schema_version_id`, `schema_sha256`, `result_version` and
`validator_version`, with the pinned instruction, schema, result and validator
fields of the first recipe and the
[canonical encoding](frameworks-ocr-freeze.md#canonical-bytes-and-recipes).
`brief_sha256` hashes the fixed batch brief below as UTF-8 with LF line endings
and no trailing LF. A brief or batch size change is a new recipe.

The import binds the runtime model ID the subagents report. A check from a
different model ID is a new store entry under a new key, as
[ADR 0014](../adr/0014-ocr-on-the-write-path.md) requires: the agent checker key
hashes the canonical object with ordered keys `vision_manifest`, `recipe`,
`terms`, `model_id`.

## Export

`corpus frameworks ocr agent-export <code> <version>` takes the
[ledger lock](frameworks-ocr-ledger.md), verifies the registered edition, PDF,
Vision bundle and proof with the live capture checks, requires the registered
agent pair and an open terms window, and prints a fresh run ID (32 lowercase
hex).

It publishes `ocr/agent/<run ID>/` under `FRAMEWORKS_WORK_DIR` by exclusive
sync-and-rename under the
[checked storage](frameworks-build.md#runs-resume-and-failure) rules:
directories `0700`, single-link regular files `0600`. It holds `instruction.txt`
and `schema.json` (the exact pinned bytes), `edition.json` (canonical, ordered
keys `code`, `version`), `batches.json` and one directory per batch,
`batches/<batch>/`, numbered in unpadded decimal from 1. Each batch holds
`1.jpg`, `1.txt`, `2.jpg`, ... for its pages in physical order, with local page
numbers restarting at 1. Every batch holds eight pages except the last. Each
JPEG and text is the exact Vision bundle member, including empty texts. Each
batch has an initially empty `reply.json`. See the
[private handoff](frameworks-ocr-correction-dispatch.md#private-handoff).

`batches.json` is canonical with ordered keys `schema_version` (`1`), `run_id`,
`code`, `version`, `pdf_sha256`, `vision_manifest_sha256`, `input_sha256` (the
existing framed digest), `recipe_sha256`, `terms_id`, `terms_sha256` and
`batches`. Each `batches` item has `batch` and `pages`, a list of objects with
`physical_page`, `image` and `text` file references (SHA-256 and byte size);
list position is the local page number. At most 1 MiB. The import recomputes it
from the Vision bundle and compares the exact bytes.

## Batch dispatch

Use this brief for one fresh `sol` subagent per batch. Substitute only the
absolute batch directory and page count. Check the approved terms window and the
operator's confirmation before dispatch.

```text
Act as the OCR checker for one batch. Read only the files in {dir} and {dir}/../../instruction.txt, {dir}/../../schema.json and {dir}/../../edition.json. Open each of 1.jpg through {count}.jpg with an image-reading tool so its pixels reach your model, and pair it with the same-numbered .txt file. edition.json names the edition the pages must belong to. Follow instruction.txt exactly and return JSON that matches schema.json, numbering pages 1 through {count}. Write the raw JSON bytes, and nothing else, to {dir}/reply.json. Do not use OCR tools or read any other file. Reply to me with exactly three lines: your runtime model ID, the SHA-256 of reply.json, and its byte length. If you cannot view every image, write nothing and reply with one line: cannot view images.
```

The primary writes one receipt per batch without reading replies. The private
`receipts.jsonl` has canonical rows with ordered keys `batch`, `model_id`,
`sha256`, `size` and `dispatched_at` (UTC, taken before dispatch). A receipt
binds the raw reply by hash and size and must be within the terms window. If any
batch fails or does not reply, discard the run and export a new one.

## Import and proof

`corpus frameworks ocr agent-import <code> <version> --run-id <id>` takes the
lock and rechecks the edition, Vision bundle and export, including recomputed
`batches.json` and every member's size and hash. Every `agent-import` keeps both
shared streams empty, even on an early error or before the run type is known.
The exit code and
[private handoff](frameworks-ocr-correction-dispatch.md#private-handoff) replace
the original Vision import's printed result.

Verify the receipt and raw reply by recipe. Every batch has one receipt, all
receipts share one runtime model ID and each reply is nonempty and at most
`max_reply_bytes`. Validate each checker payload with `validateCheckPayload`
against that batch's exact texts in local order. An invalid batch fails the
whole run. Record the failed batch privately. Map local pages to physical pages
with `batches.json` and require every physical page once. Merge coverage in
physical order and findings in batch then original order, including rows the
validator drops as equal. Set `wrong_document` when any batch reports it. Run
the same validator on the merged payload against all pages. Its findings,
`dropped_equal` and verdict are the check result. The missing-text threshold
applies to the whole edition.

The evidence contains `batches.json`, `replies/<batch>.json` (exact selected
reply bytes) and `check.json` (canonical, ordered keys `schema_version` (`1` for
the original format, `2` for bound replies), `run_id`, `check_key`,
`input_sha256`, `model_id`, `batches_sha256`, `receipts` (the ordered receipt
objects), `replies` (ordered file references) and `result`). The canonical
`check.json` must fit the existing 16 MiB evidence bound, checked on the final
bytes before publication and again by the proof. The publisher appends one
`agent_check` with common chain fields, `agent_run_id`, `check_key`, `model_id`,
for a corrected re-check `corrected_manifest_sha256`, then `terms_id`,
`terms_digest`, `evidence_sha256` (the `check.json` digest) and UTC `at`. The
Vision check manifest uses the existing ordered check manifest keys, then
`batches` and `replies` (file references). Recipe 1 uses manifest version `2`.
Include the [review queue](frameworks-ocr-waivers.md) for the check manifest.
Capture seals `batches.json`, the raw selected replies and their receipts with
the bundle.

The proof checks the recipe and terms from the registry, the `agent_check`
record and its chain position, receipts under their recipe's rules, and every
bundle and evidence member hash. It recomputes `batches.json` and the merged
result from the Vision bytes and raw replies with the same validator, comparing
the `check.json` bytes. Capture seals the bundle and its ledger prefix under the
[normal rules](frameworks-ocr-freeze.md#capture-and-replay); replay needs no
agent, network or account. The selector shared by prepare, capture and the local
gate keeps
[registry order](frameworks-ocr-freeze.md#registry-and-scan-eligibility) across
pairs; within the agent pair it takes the `agent_check` records for that pair
and Vision manifest in ledger sequence order and selects the first whose
evidence verifies, whatever its verdict.

## Publish agent results

Use one publisher for Vision checks, corrections and corrected re-checks:

1. Take the OCR lock. Refuse a run ID or `(operation, key)` that already has a
   completion record. The operations are `vision_check`, `correction` and
   `corrected_check`.
2. Validate the entire import and stage its evidence in a checked private
   directory. Compute the exact next ledger record under the lock and check that
   it fits. Stage the complete bundle with that record’s prefix reference.
3. Exclusively sync and rename the evidence into `ocr/agent-results/<run ID>/`
   for checks or `ocr/correction-results/<run ID>/` for corrections. Publish the
   bundle the same way at `ocr/agent-bundles/<operation>/<key>/<run ID>/`. The
   run ID gives another run for the same uncommitted key its own path.
4. Append and sync the prepared ledger record as the last publication step. This
   append is the commit point. Publish the review queue and successful handoff
   after the commit.

Read agent results only through their completion records. An interrupted run
without a completion leaves unreferenced files. Discard the run and start a new
one. Readers, selection, capture and replay ignore unreferenced files. On the
next import of the edition, the publisher may remove unreferenced staged or
final evidence and bundle directories under the lock after verifying their
edition and checking the complete ledger. Missing or corrupt evidence named by a
completion record invalidates that reading. Completed Vision checks in the
existing `ocr/check/<key>/` layout still verify against their original record.
For a Vision completion, use that layout only if the run-specific bundle path is
absent and the old bundle proves that exact record.

## Rollout and tests

Keep the Vision recipe and its TCVN registry pair. Land the readers and
publisher before adding the corrected reading registry fields. Synthetic tests
cover a short final batch, blank pages, repeated local page numbers, the
edition-wide missing-text threshold, wrong-document propagation, duplicate,
missing or out-of-batch pages, malformed or oversized replies, mismatched OCR
quotes, tampered members or records, and offline capture and replay.

For each operation, interrupt after publishing files but before appending.
Verify it has no visible result and a new run with the same key can publish.
Also interrupt after the append and verify the result is visible exactly once.
Refuse duplicate completion by run ID or operation and key. Verify corrupt or
missing committed evidence is invalid and old committed Vision evidence works.
