# Framework OCR ledger

The attempt ledger of [framework OCR](frameworks-ocr.md): its files, the
checkpoint that refuses a restored older copy, caps and operator actions.

- `corpus frameworks ocr init --work-root <dir>` creates the ledger, the
  checkpoint and the pointer once, in that order, each synced before the next.
  The ledger's genesis record carries a new `ledger_id` (32 lower-case hex) and
  the absolute work root. The pointer `work-root.json` is canonical JSON
  `{"version": 1, "work_root": <absolute path>, "ledger_id": <id>, "created_at": <UTC>}`,
  mode `0600`, published last by sync-and-rename. Init refuses an existing
  pointer. Without a pointer it resumes under the lock only when the ledger
  holds the genesis record alone, for the same work root, and any checkpoint
  names that record; any other state is refused.
- Each ledger record carries its sequence number and the SHA-256 of the previous
  record. The checkpoint `ledger-checkpoint.json` (mode `0600`) holds the
  `ledger_id`, the last sequence number and that record's SHA-256; under the
  lock, a run syncs a record to the ledger, then advances the checkpoint by
  sync-and-rename. Every open validates the whole chain and requires the
  pointer, the ledger and the checkpoint to carry the same `ledger_id`. A ledger
  whose chain ends at the checkpoint, or extends it with valid records after a
  crash, is accepted and the checkpoint advanced; a ledger behind the checkpoint
  (a restored older copy), a missing ledger or a broken chain is damaged state,
  never a first use, and nothing recreates it.
- Caps live in the registry next to the terms records, per edition and source
  SHA-256: `vision_requests`, `claude_usd` and `approved_on`. The first record
  holds 48 and USD 4.64 (2026-11-28). A raise is a reviewed registry change
  carrying the owner's approval date; `--max-usd` may lower the Claude cap,
  never raise it.
- A Vision debit is billable units: each feature applied to an image is one unit
  ([Vision overview](https://cloud.google.com/vision)), so a request with one
  page image and the one pinned feature is one unit. The USD price depends on
  the account's monthly tier and free units, so the ledger records units, and
  the Vision cap counts them; Claude debits are in USD from usage.
- A durable `not_sent` record, written when the send gate refused before any
  body byte left (no retry or body replay can resend it), is the attempt's
  result and releases its debit for either provider; without it, including after
  a crash, the debit stays.
- A Claude attempt whose response is lost keeps its full reservation, becomes
  `uncertain` after ten minutes and is never resent automatically, as in
  [OCR check v3](ocr-check-v3.md). `--abandon <attempt-id>` may run at once,
  since a direct attempt's connection is gone, and frees the entry and appends a
  ledger record with the UTC time, attempt ID and OS account name; the reserved
  charge stays counted.
- Every HTTP send, including preflights, token counts and the Google OAuth token
  exchange, gets a ledger record before it leaves. The token exchange carries no
  source content and is not a terms operation; its client is pinned like the
  others (fixed origin, method and path, HTTP/1.1, no proxy). Token counting is
  free
  ([pricing and rate limits](https://platform.claude.com/docs/en/build-with-claude/token-counting#pricing-and-rate-limits)),
  so those records and the token exchange's carry zero cost; the ledger is the
  audit of every send.
- The client validates a received Claude response in memory and builds a closed
  record (the validated result, or the failure kind, plus usage); raw or invalid
  output is never stored. It then syncs a ledger record carrying the closed
  record's SHA-256 (with the checkpoint), publishes the closed record to the
  call evidence, and appends the reconciliation record. Every ledger open first
  reconciles each attempt whose published record matches the SHA-256 in its
  ledger record and has no reconciliation record, from that record's usage
  alone; pages are needed only to publish the check bundle later. `--abandon`
  refuses an attempt with a published record. A resumed run rebuilds the check
  bundle from a stored validated result and never sends a second paid check for
  that attempt. A crash before the record is published leaves the attempt in
  flight with its full reservation; it is never resent automatically, and a new
  check needs `--abandon` of that attempt first.
