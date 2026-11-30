# Framework OCR agent checker

The `agent` checker cross-checks a registered scan's verified Vision bundle with
the owner's coding agents on the MacBook instead of a paid API. The primary
Claude Code session dispatches the user-level `sol` subagent (OpenAI Sol through
the owner's ChatGPT sign-in), one fresh subagent per batch. A blind synthetic
pilot on 2026-11-30 read two A4 pages at 200 dpi, found the four planted
discrepancies and reported none on the clean page; its JSON passed the existing
validator unchanged. The route needs no API credit and charges no OCR ledger
debit.

## Recipe

Register `agent-sol/framework-ocr-check-agent-1` with terms
`coding-agents-2026-11-30`. The recipe has ordered keys `schema_version` (`3`),
`id`, `request_mode` (`coding-agent-batches`), `agent` (`sol`), `batch_pages`
(`8`), `max_reply_bytes` (`262144`), `brief_sha256`, `instruction_version`,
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
numbers restarting at 1, and an empty `reply.json`. Every batch holds eight
pages except the last. Each JPEG and text is the exact Vision bundle member,
including empty texts.

`batches.json` is canonical with ordered keys `schema_version` (`1`), `run_id`,
`code`, `version`, `pdf_sha256`, `vision_manifest_sha256`, `input_sha256` (the
existing framed digest), `recipe_sha256`, `terms_id`, `terms_sha256` and
`batches`. Each `batches` item has `batch` and `pages`, a list of objects with
`physical_page`, `image` and `text` file references (SHA-256 and byte size);
list position is the local page number. At most 1 MiB. The import recomputes it
from the Vision bundle and compares the exact bytes.

## Batch dispatch

The primary session dispatches one fresh `sol` subagent per batch with this
brief, substituting only the absolute batch directory and the batch's page
count:

```text
Act as the OCR checker for one batch. Read only the files in {dir} and {dir}/../../instruction.txt, {dir}/../../schema.json and {dir}/../../edition.json. Open each of 1.jpg through {count}.jpg with an image-reading tool so its pixels reach your model, and pair it with the same-numbered .txt file. edition.json names the edition the pages must belong to. Follow instruction.txt exactly and return JSON that matches schema.json, numbering pages 1 through {count}. Write the raw JSON bytes, and nothing else, to {dir}/reply.json. Do not use OCR tools or read any other file. Reply to me with exactly three lines: your runtime model ID, the SHA-256 of reply.json, and its byte length. If you cannot view every image, write nothing and reply with one line: cannot view images.
```

Before every dispatch, retries included, the primary checks that the
[terms](frameworks-ocr-terms.md) window is open and the operator has confirmed
its conditions for this run. The primary does not read `reply.json`; only the
import command reads replies. For each batch whose subagent reports a model ID,
digest and length, the primary appends one line to the run's private
`receipts.jsonl` in the run directory: canonical JSON with ordered keys `batch`,
`model_id`, `sha256`, `size` and `dispatched_at` (UTC, taken before dispatch). A
batch whose subagent cannot view the images, writes nothing or reports a digest
that does not match the file is dispatched again to a fresh subagent, and its
receipt is replaced.

## Import and proof

`corpus frameworks ocr agent-import <code> <version> --run-id <id>` takes the
lock. If the ledger already holds an `agent_check` for this run, or
`ocr/agent-results/<run ID>/` already exists, it takes the recovery path below.
Otherwise it rechecks the edition, Vision bundle and export (recomputed
`batches.json`, every member's size and hash) and requires exactly one receipt
per batch whose `sha256` and `size` match that batch's `reply.json`, every
`dispatched_at` inside the terms window, and one model ID shared by all
receipts; that ID is the check's model ID. Every reply is nonempty and at most
`max_reply_bytes`. A completed check for the same key from another run refuses
the import before any evidence is written. It validates each reply with
`validateCheckPayload` against that batch's exact texts in local order; one
invalid batch fails the import and names the batch to dispatch again. It maps
local pages to physical pages with `batches.json`, requires every physical page
covered once, and merges coverage in physical order, findings in batch then
original order (including rows the validator drops as equal), and
`wrong_document` true when any batch reports it. It runs the same validator on
the merged payload against the full Vision page list; that result's findings,
`dropped_equal` and verdict are the check result, so the missing-text threshold
applies to the whole edition.

On success it publishes `ocr/agent-results/<run ID>/` with `batches.json`,
`replies/<batch>.json` (exact reply bytes) and `check.json` (canonical, ordered
keys `schema_version` (`1`), `run_id`, `check_key`, `input_sha256`, `model_id`,
`batches_sha256`, `receipts` (the ordered receipt objects), `replies` (ordered
file references) and `result`). The canonical `check.json` must fit the existing
16 MiB evidence bound, checked on the final bytes before publication and again
by the proof. It then appends one `agent_check` ledger record with the common
chain fields, `agent_run_id`, `check_key`, `model_id`, `terms_id`,
`terms_digest`, `evidence_sha256` (the `check.json` digest) and UTC `at`, and
publishes the check bundle and the [review queue](frameworks-ocr-waivers.md) for
its manifest. The agent bundle manifest has `schema_version` `2`: the existing
ordered keys, then `batches` and `replies` (file references). The bundle holds
`batches.json` and `replies/<batch>.json`, so capture seals the raw replies with
the bundle.

The recovery path needs no export or open terms window. Under the lock, when
published evidence exists without a record, it verifies that evidence for this
run (run ID, key, receipts, replies and the recomputed result) and appends the
one `agent_check` record for it. When the record exists, it finds it by
`agent_run_id`, key and evidence digest and verifies the published evidence
against it. Either way it keeps the bundle's ledger prefix ending at that record
and its recorded `at`, and publishes or verifies the bundle and review queue. A
second completion for the same key is refused. The export directory is removed
after the bundle and queue are published. Tests interrupt between evidence
publication and the record append, and between the append and the bundle.

The proof checks the recipe and terms from the registry, the `agent_check`
record and its chain position, every sealed receipt's `dispatched_at` inside the
terms window (the same rule as import; `at` is only the completion time), every
bundle and evidence member hash, and recomputes `batches.json` and the merged
result from the Vision bytes and the raw replies with the same validator,
comparing the `check.json` bytes. Capture seals the bundle and its ledger prefix
under the [normal rules](frameworks-ocr-freeze.md#capture-and-replay); replay
needs no agent, network or account. The selector shared by prepare, capture and
the local gate keeps
[registry order](frameworks-ocr-freeze.md#registry-and-scan-eligibility) across
pairs; within the agent pair it takes the `agent_check` records for that pair
and Vision manifest in ledger sequence order and selects the first whose
evidence verifies, whatever its verdict.

## Rollout and tests

Capture and replay must accept registry version 2 before the agent pair is
registered. Land the readers for the recipe, manifest, record and proof, then
the export and import commands, then register the pair and terms. Synthetic
tests cover a short final batch, blank pages, local page numbers repeated across
batches, the edition-wide missing-text threshold, wrong-document propagation,
duplicate, missing or out-of-batch pages, malformed or oversized replies,
mismatched OCR quotes, tampered members, replies or records, interrupted and
repeated imports, a second completion, and capture and replay with no agent or
network.
