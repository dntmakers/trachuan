# Framework OCR ledger

The attempt ledger of [framework OCR](frameworks-ocr.md): its files, the
checkpoint that refuses a restored older copy, caps, attempt states and operator
actions.

The fixed OS-account directory
`~/Library/Application Support/trachuan/frameworks-ocr/` holds the lock, pointer
and checkpoint. Hold the lock from root validation through reconciliation. Use
the [checked private directories](frameworks-build.md#runs-resume-and-failure).
Refuse alternate work roots, overrides and resets. The ledger is
`FRAMEWORKS_WORK_DIR/ocr/ledger.jsonl`.

## Files

- `corpus frameworks ocr init --work-root <dir>` creates the ledger, the
  checkpoint and the pointer once, in that order, each synced before the next.
  The ledger's genesis record carries a new `ledger_id` (32 lower-case hex), the
  absolute work root and `protocol: "body_approval_v1"`. Every record uses this
  protocol. Readers refuse a missing or different genesis protocol. The pointer
  `work-root.json` is canonical JSON
  `{"version": 1, "work_root": <absolute path>, "ledger_id": <id>, "created_at": <UTC>}`,
  mode `0600`, published last by sync-and-rename. Init refuses an existing
  pointer. Without a pointer it resumes under the lock only when the ledger
  holds the genesis record alone, for the same work root, and any checkpoint
  names that record; any other state is refused. Init honours cancellation only
  before it starts writing; once it has written anything it runs to the
  published pointer, a short bounded sequence. A crash inside it can leave a
  bound lock without a ledger; that state is damaged, never resumed, because it
  looks the same as a ledger lost after use, and only the operator clears it.
- Each ledger record carries its sequence number and the SHA-256 of the previous
  record. The checkpoint `ledger-checkpoint.json` (mode `0600`) holds the
  `ledger_id`, the last sequence number and that record's SHA-256; under the
  lock, a run syncs a record to the ledger, then advances the checkpoint by
  sync-and-rename. Every open validates the whole chain and requires the
  pointer, the ledger and the checkpoint to carry the same `ledger_id`. A ledger
  whose chain ends at the checkpoint, or extends it with valid records after a
  crash, is accepted and the checkpoint advanced; a ledger behind the checkpoint
  (a restored older copy), a missing ledger or a broken chain is damaged state,
  never a first use, and nothing recreates it. One attempt's content never makes
  an open fail; damage is reported for that attempt and its debit kept.

- Durability: every file sync is `F_FULLFSYNC` on macOS (plain `fsync` can lose
  recent writes on power loss, per Apple's fsync(2) manual page), and every
  rename is followed by a sync of its directory before the next step depends on
  it. Init checks the fixed directory, any checkpoint and the work root before
  it changes anything, refuses the fixed directory itself as the work root,
  prepares `ocr/` with its genesis in a temporary directory and publishes it by
  exclusive rename. The lock file is created only by init and records the work
  root and `ledger_id` durably before the genesis is published; resume continues
  only for that binding, and an initialized state without it is damaged. Cleanup
  removes only its own temporary names (fixed prefix, 32 lower-case hex, one
  link) after the main state is validated. A record that would push the ledger
  past its size limit is refused before it is written.

## Caps and debits

- The registry owns the caps next to the terms records, per edition and source
  SHA-256, with `vision_requests`, `claude_usd` and `approved_on`. A raise is a
  reviewed registry change carrying the owner's approval date. `--max-pages` and
  `--max-usd` can lower their respective caps. Debits count by edition and PDF
  hash across recipes and terms.
- A Vision debit reserves one billable unit. Vision bills each feature applied
  to an image as one unit. The account's monthly tier and free units determine
  the price. [Vision overview](https://cloud.google.com/vision).
- A checker debit reserves a conservative upper bound for the pinned context and
  output ceiling at the approved rates. Token counting estimates fit and cost.
  It cannot enforce the cap. The pinned checker reserves USD 4.64. Reconcile to
  the full actual charge whenever final usage can be priced. Usage the approved
  rates do not price, such as nonzero cache tokens, ends as `unpriced`, keeps
  the full reservation and supplies no bundle result.
- Before each debit, check cumulative Vision units and Claude cost separately
  against their respective caps. Only the new debit's provider needs room for
  its reservation. Refuse an unavailable charge bound or any variable-length
  recovery field without a finite byte bound. Reserve ledger space for the
  largest permitted sequence of remaining audit and terminal records, with JSON
  escaping and line framing. Keep enough space through `uncertain` for a later
  `abandon` or other terminal record. Include existing reservations in the
  admission check, reconstruct them from the chain on open, and keep other
  appends out of reserved space. Release unused space at a terminal outcome.
- A priced charge above its reservation ends as `overrun`. Record the full
  actual charge, invalidate the result, and stop paid sends for that edition and
  PDF across both providers. The stop lifts only through the private approval
  below. Cap admission still counts the full actual charge.

### Private overrun approval

The public registry holds the cap values and approval date. The owner reviews
and installs a private approval file for the latest overrun. Use the checked
`FRAMEWORKS_WORK_DIR/ocr/overrun-approvals/<approval SHA-256>/` directory with
`approval.json` and `cap.json`. Use the
[canonical JSON rules](frameworks-ocr-freeze.md#canonical-bytes-and-recipes).

- `approval.json` has ordered fields `schema_version` (integer `1`), `code`,
  `version`, `pdf_sha256`, `cap_sha256`, `overrun_attempt_id`. The attempt ID is
  32 lower-case hex. Hash the exact approval bytes for the directory name.
- `cap.json` is the exact reviewed registry cap record encoded as canonical JSON
  with keys `code`, `version`, `source_sha256`, `approved_on`,
  `vision_requests`, `claude_usd`, in that order. `vision_requests` is an
  integer. Preserve the registry's decimal string for `claude_usd`. `cap_sha256`
  hashes those bytes.

Under the ledger lock, match the approval to the latest overrun, its edition and
PDF, and the exact digest of the current registry cap record. A missing, invalid
or stale approval leaves the stop in force. Bind the approval in each subsequent
debit with `overrun_approval_sha256`. A new overrun or registry cap change
requires a new approval. Keep previously bound approval and cap bytes immutable
for replay. Replay verifies the approval digest, the cap-file digest and edition
and PDF identity, then matches the approval to the preceding overrun for that
edition and PDF. A [snapshot](frameworks-ocr-freeze.md#capture-and-replay) seals
the bound files needed to replay its proof.

## Sends

- Before `Do`, sync a `send` intent for every HTTP request, including free
  preflights, token counts and Google OAuth exchanges. HTTP/1.1 writes headers
  before reading the body. The intent records the send ID and scope. It does not
  prove body approval or delivery. Use fixed HTTPS origins, methods, paths and
  features with a dedicated direct HTTP/1.1 transport. Reject redirects,
  endpoint overrides, fallbacks and hidden retries. OAuth sends no source
  content and needs no terms decision.
  [Go HTTP transport](https://pkg.go.dev/net/http#Transport).
- A paid attempt's debit begins after local request preparation, OAuth or Claude
  preflight as applicable. Preflight both provider terms before work. At the
  first nonempty body read for a terms operation, check the approved terms and
  current account identity. Before releasing any byte to the transport, sync the
  UTC approval decision with its send ID and terms digest. Check the window
  again after sync, before releasing bytes. Allow no body byte if approval or
  durable recording fails. A paid send and its decision must bind the same terms
  ID and digest as the parent debit. The decision time selects the
  [review window](frameworks-ocr-freeze.md#bundle-files-and-ledger-proof). A
  response may finish after the window closes.
- Record a successful decision as `kind=body_approved`, with `parent` equal to
  the `send` intent's ID, `terms_digest` equal to the intent's digest, and `at`
  the UTC decision time. A terms intent has at most one such record, in the same
  run and after the intent. Exactly one must be durable before any body byte can
  be delivered. OAuth intents have none.
- A live run may record `not_sent` when the counting body reader handed no byte
  to the transport and the request can no longer replay. On recovery, hold the
  exclusive lock and first check for any bound result. For any open terms
  intent, record `not_sent` once its originating process is gone if the intact
  chain has neither a body approval nor a result record or anchor, and there is
  no bound result file. An OAuth intent cannot use this recovery rule. In
  `not_sent`, bind the intent's ID as `parent` when present and the paid
  attempt's ID as `id` when applicable. Only a durable `not_sent` releases the
  debit. Recovery keeps the debit when body approval exists. Token counts and
  OAuth have zero cost.
  [Token counting](https://platform.claude.com/docs/en/build-with-claude/token-counting#pricing-and-rate-limits).

Every record carries a run ID, 32 lower-case hex chosen fresh per invocation.
Hold the lock while a request can still release body bytes. Replay refuses a
paid send without its debit or a Vision debit without an earlier OAuth exchange
in its run. A valid OAuth token can serve multiple Vision debits in that run.

### Checker preflight

Each content-bearing `count` or `checker` request uses one successful token
count preflight carrying only the fixed instruction. Verify the remote account
in its response against the approved profile before allowing any source bytes.
Bind the receipt to the checker key, input digest, terms ID and digest, and the
exact client credentials used for the preflight. Hold credential identity in
memory and compare it at the body gate. Persist no credential material.

The `count` intent consumes its preflight. The paid checker obtains a fresh
preflight before its debit. That debit reserves it for the one subsequent
`checker` intent, which consumes it. A refusal or connection failure does not
free a preflight for reuse. Record the successful account match as
`kind=preflight_ok` with `parent` equal to the audited preflight intent ID and
UTC `at`. Require that intent's body approval first. The parent supplies the
run, terms, checker key and input digest. Bind the preflight intent ID as
`preflight_id` in the count intent or the checker debit and its send intent.
Replay checks these bindings, forbids cross-run use and duplicate consumption,
and requires the success record before either content-bearing intent or the paid
checker debit.

## Attempt states

Each attempt belongs to one check bundle key (Vision manifest, checker recipe
and checker terms digests) or one Vision page key (bundle key, physical page
number, image SHA-256).

| State       | When it applies                                                                              | Vision charge      | Checker charge                                        |
| ----------- | -------------------------------------------------------------------------------------------- | ------------------ | ----------------------------------------------------- |
| `in_flight` | From the durable debit until a durable outcome, including the wait for the response.         | One unit reserved. | Full reservation.                                     |
| `uncertain` | Lost response or an `in_flight` attempt left unresolved for ten minutes.                     | One unit.          | Full reservation.                                     |
| `not_sent`  | Proven unsent under [Sends](#sends).                                                         | Released.          | Released.                                             |
| `abandoned` | Explicitly closed in-flight or uncertain attempt.                                            | One unit.          | Full reservation.                                     |
| `failed`    | Delivered request with a durable definitive failure.                                         | One unit.          | Actual priced usage.                                  |
| `unpriced`  | Final usage cannot be priced.                                                                | Inapplicable.      | Full reservation.                                     |
| `overrun`   | Final priced charge exceeds the reservation.                                                 | Inapplicable.      | Full actual charge.                                   |
| `succeeded` | Verified result published and completion recorded.                                           | One unit.          | Actual priced usage.                                  |
| `damaged`   | Identifiable attempt with corrupt bound evidence or lost evidence after recorded completion. | Original charge.   | Recorded charge, or full reservation if unreconciled. |

A paid attempt may start only when no attempt for the key remains `in_flight` or
`uncertain`, and no unsuperseded verified success exists. `not_sent` permits
another attempt. `failed`, `abandoned`, `unpriced`, `overrun` and `damaged`
require `--retry-failed`; an overrun also requires the resolution in
[Caps and debits](#caps-and-debits). The retry permission is consumed when the
new debit syncs. Lost attempts may be abandoned once the connection is gone. The
abandon record carries UTC time, attempt ID and OS account name.

Before debiting a damage retry, append and sync `kind=supersede` with `id` equal
to the damaged attempt ID and `at` the UTC time. Keep its charge, ledger history
and any evidence. A supersession survives a crash before the new debit. A later
invocation still needs `--retry-failed` to debit the replacement. Superseded
attempts never supply results again, even if their files reappear. Require
exactly one unsuperseded verified success for each Vision page and each checker
key used in a bundle.

## Durable evidence and recovery

For a Vision success, validate the response in memory and sync an anchor with
`kind=page_evidence`, `id` equal to the attempt ID and `reading_sha256` equal to
the hash of the
[bound page record](frameworks-ocr-freeze.md#bundle-files-and-ledger-proof).
Publish the closed page record under its checked path. The existing `page`
record closes the attempt after publication and records one unit.

A definitive Vision failure appends one terminal `kind=vision_failed` record
with `id` equal to the attempt ID, UTC `at`, and `failure` equal to
`provider_error` for a complete response reporting a provider failure, or
`invalid_result` for a complete response whose result fails validation. Require
the bound paid send and body approval before this record. Keep one unit and
store no provider payload. A lost or incomplete response stays `uncertain` and
keeps one unit.

For the checker, reuse the `evidence` anchor and `complete` reconciliation. The
closed file contains the validated result or failure kind and usage as in
[`ledger_evidence.go`](../../internal/frameworks/ocr/ledger_evidence.go).
Publish it after the anchor, then append the terminal record.

On open, adopt any uniquely bound, verified Vision page or checker result whose
file is published but whose terminal record is missing. Ignore superseded
attempts during adoption. Reconcile the charge before admitting abandon or
retry. A ledger anchor without a published file or terminal record stays
`in_flight` until it becomes `uncertain` or is abandoned. A corrupt published
file, or loss after recorded completion, is `damaged` for the bound attempt. A
file with no identifiable owning attempt is ledger damage. Abandon refuses an
adopted result, a published record or a damaged attempt. A resumed preparation
reuses a valid result without another paid send.
