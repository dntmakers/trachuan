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
  names that record; any other state is refused. Init honours cancellation until
  it publishes its bound lock; from then it runs to the published pointer, a
  short bounded sequence. A crash inside it can leave a bound lock without a
  ledger; that state is damaged, never resumed, because it looks the same as a
  ledger lost after use, and only the operator clears it.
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
  SHA-256, with `vision_requests`, `checker_usd` and `approved_on`. An existing
  `claude_usd` record is the legacy shape. Reject both cap fields in one record.
  A raise requires a reviewed registry change with the owner's approval date.
  `--max-pages` and `--max-usd` can lower their respective caps. Count all
  checker charges and active reservations together across providers, recipes and
  terms. The TCVN 14423:2025 checker cap is USD 4.64 total, approved 2026-11-29.
- A Vision debit reserves one billable unit. Vision bills each feature applied
  to an image as one unit. The account's monthly tier and free units determine
  the price. [Vision overview](https://cloud.google.com/vision).
- Reserve a conservative upper bound at the pinned rates. Claude reserves USD
  4.64. Compute the
  [OpenAI reserve](frameworks-ocr-openai.md#input-count-and-reserve) from the
  admitted input bound. Reconcile the full actual charge when final usage can be
  priced. `unpriced` keeps the reserve and supplies no bundle result.
- Before each debit, check that its Vision or shared checker cap has room for
  the new reservation. Refuse an unavailable charge bound or any variable-length
  recovery field without a finite byte bound. Reserve ledger space for the
  largest permitted sequence of remaining audit and terminal records, with JSON
  escaping and line framing. Keep enough space through `uncertain` for a later
  `abandon` or other terminal record. Include existing reservations in the
  admission check, reconstruct them from the chain on open, and keep other
  appends out of reserved space. Release unused space at a terminal outcome.
- A priced charge above its reservation ends as `overrun`. Record the full
  charge and invalidate the result. An
  [OpenAI input breach](frameworks-ocr-openai.md#evidence-and-usage) also
  disables the recipe, even when `unpriced`. Either event stops checker sends
  for that edition and PDF across providers. Vision admission uses its own cap.
  Cap admission counts the actual charge or the full unpriced reserve.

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
  `vision_requests`, `checker_usd`, in that order. Use `claude_usd` as the last
  key for legacy records. Preserve the integer `vision_requests` and decimal
  string for the cap. Reject mixed shapes. `cap_sha256` hashes the exact bytes.
  Preserve prior approvals and charges across the migration.

Under the ledger lock, require the approval only for a checker debit in the
stopped edition and PDF. Match the latest stop's attempt, edition, PDF and
current cap digest. Bind `overrun_approval_sha256` to that debit. A new stop or
cap change requires a new approval. Vision debits omit the approval. An approved
edition can use a reviewed recipe. The disabled recipe still needs review. Keep
old approval and cap bytes immutable. Replay verifies each bound approval
against the preceding stop and its edition, PDF and cap digest.
[Capture](frameworks-ocr-freeze.md#capture-and-replay) seals the bound files.

## Sends

- Before `Do`, sync a `send` intent for every HTTP request, including
  preflights, token counts and Google OAuth exchanges. HTTP/1.1 writes headers
  before reading the body. The intent records the send ID and scope. It does not
  prove body approval or delivery. Use fixed HTTPS origins, methods, paths and
  features with a dedicated direct HTTP/1.1 transport. Reject redirects,
  endpoint overrides and hidden retries. OAuth sends no source content and needs
  no terms decision. [Go HTTP transport](https://pkg.go.dev/net/http#Transport).
- A paid debit begins after request preparation and its OAuth or checker
  preflight. Check the terms of the provider and operation about to send. At the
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
  be delivered to a terms endpoint. OAuth and bodyless GET intents have none.
- A live run may record `not_sent` when the counting body reader handed no byte
  to the transport and the request can no longer replay. On recovery, hold the
  exclusive lock and check for a bound result first. Infer `not_sent` only for
  an open body-bearing terms intent whose process is gone and whose intact chain
  has no body approval, result record or anchor, and no bound result file.
  Exclude OAuth and bodyless GETs. A GET without `preflight_ok` cannot prove
  identity or authorize a later send. Retry it with a fresh preflight. Bind the
  send ID as `parent` and paid attempt ID as `id`, when applicable. Only durable
  proof that the paid request was unsent releases its debit. Claude counts and
  OAuth have zero cost.
  [Token counting](https://platform.claude.com/docs/en/build-with-claude/token-counting#pricing-and-rate-limits).

Every record carries a run ID, 32 lower-case hex chosen fresh per invocation.
Hold the lock while a request can still release body bytes. Replay refuses a
paid send without its debit or a Vision debit without an earlier OAuth exchange
in its run. A valid OAuth token can serve multiple Vision debits in that run.

### Checker preflight

Each content-bearing `count` or `checker` requires a fresh preflight for that
provider. Claude sends only the fixed instruction to `/v1/messages/count_tokens`
and matches `anthropic-organization-id` and `anthropic-workspace-id` against the
approved profile. OpenAI uses its
[bodyless identity lookup](frameworks-ocr-openai.md#identity-preflight). Bind
the receipt to the checker key, input digest, terms ID and digest, and exact
credentials. Compare credential identity and profile at the body gate. Keep
credentials in memory only.
[Claude response headers](https://platform.claude.com/docs/en/api/overview).

The `count` intent consumes its preflight. The paid checker obtains a fresh
preflight before its debit. That debit reserves it for the one subsequent
`checker` intent, which consumes it. A refusal or connection failure does not
free a preflight for reuse. Record the successful account match as
`kind=preflight_ok` with `parent` equal to the audited preflight intent ID and
UTC `at`. Require body approval first for the Claude preflight. The parent
supplies the run, terms, checker key and input digest. Bind the preflight intent
ID as `preflight_id` in the count intent or the checker debit and its send
intent. Replay checks these bindings, forbids cross-run use and duplicate
consumption, and requires the success record before either content-bearing
intent or the paid checker debit.

### Billing refusals

Switch only on a complete, bounded billing refusal from the approved identity
preflight or count endpoint. The operation must generate nothing and have zero
cost established by provider documentation or a recorded content-free fixture.
The [OpenAI count route](frameworks-ocr-openai.md#input-count-and-reserve) also
requires first-party price evidence before it can run. Use these matches:

- Claude HTTP 400, `error.type=invalid_request_error`, and exact `error.message`
  from the recorded content-free fixture:
  `Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.`
  Enable the matcher only with that preflight fixture.
- OpenAI HTTP 429 with `error.code` of `credit_balance_exhausted`,
  `organization_spend_limit_exceeded`, `project_spend_limit_exceeded` or
  `organization_usage_limit_exceeded`. `error.type=insufficient_quota` alone
  does not prove the cause.
  [OpenAI errors](https://developers.openai.com/api/docs/guides/error-codes#api-errors),
  read 2026-11-29.

Sync `not_sent` on the free send with `parent` equal to its send ID and `reason`
equal to `claude_credit_balance` or the exact approved OpenAI code. Keep any
body approval. Omit the paid attempt `id`. Allow one refusal per free send. This
closes only that send. Record no raw error prose. Exclude that provider for the
run. Before any request to the next pair, bind `switched_after_sha256` to the
refusal record's digest. Carry that binding on the alternate preflights, count,
checker debit and checker send. Admission and replay require an earlier valid
refusal in the same run, for the same edition, PDF and Vision input, from the
other provider. Require the same reference throughout and fresh preflight,
terms, retry and cap admission. Refuse an alternate provider send or debit
without the binding.

A generating call's billing refusal stops the run. A complete reply settles
under the normal priced or `unpriced` rules. A lost or byte-incomplete HTTP
reply keeps the debit as `uncertain`. Any new check requires explicit retry.
Missing credentials, identity mismatches, invalid results and exhausted local
caps also stop the run.

## Attempt states

Each attempt belongs to one check bundle key (Vision manifest, checker recipe
and checker terms digests) or one Vision page key (bundle key, physical page
number, image SHA-256).

| State       | When it applies                                                                              | Vision charge       | Checker charge                                        |
| ----------- | -------------------------------------------------------------------------------------------- | ------------------- | ----------------------------------------------------- |
| `in_flight` | From the durable debit until a durable outcome, including the wait for the response.         | One unit reserved.  | Full reservation.                                     |
| `uncertain` | Lost or byte-incomplete HTTP response.                                                       | One unit.           | Full reservation.                                     |
| `not_sent`  | Paid request proven unsent. A [billing refusal](#billing-refusals) can close a free intent.  | Released if unsent. | Released if unsent.                                   |
| `abandoned` | Explicitly closed in-flight or uncertain attempt.                                            | One unit.           | Full reservation.                                     |
| `failed`    | Delivered request with a durable definitive failure.                                         | One unit.           | Actual priced usage.                                  |
| `unpriced`  | Final usage cannot be priced.                                                                | Inapplicable.       | Full reservation.                                     |
| `overrun`   | Priced charge exceeds reservation, or a priced OpenAI bound breach or long-context billing.  | Inapplicable.       | Full actual charge.                                   |
| `succeeded` | Verified result published and completion recorded.                                           | One unit.           | Actual priced usage.                                  |
| `damaged`   | Identifiable attempt with corrupt bound evidence or lost evidence after recorded completion. | Original charge.    | Recorded charge, or full reservation if unreconciled. |

Before a checker debit, look up every earlier attempt for the same edition, PDF
hash and Vision page-pair input digest, including keys removed from the
registry. A Vision page uses its own key. Resolve `in_flight` and `uncertain`
attempts first. Reuse an unsuperseded verified success for a registered pair. A
prior `failed`, `abandoned`, `unpriced`, `overrun` or `damaged` paid attempt
requires `--retry-failed` before any new debit, even for a different provider. A
checker stop also needs [private approval](#private-overrun-approval). Consume
retry permission when the debit syncs. A durable `not_sent` needs no retry
permission. Abandon a lost attempt only after the connection is gone and record
UTC time, attempt ID and OS account name.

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
store no provider payload. A lost or byte-incomplete HTTP response is
`uncertain` and keeps one unit.

For the checker, reuse the `evidence` anchor and `complete` reconciliation. The
closed file contains the validated result or failure and billing evidence. Keep
Claude v1 and use the closed
[OpenAI v2 evidence and terminal records](frameworks-ocr-openai.md#evidence-and-usage).
Publish after the anchor, then append the terminal record. Replay reconciles
priced ledger records without opening the evidence file. A verified result still
requires intact evidence.

On open, adopt any uniquely bound, verified Vision page or checker result whose
file is published but whose terminal record is missing. Ignore superseded
attempts during adoption. Reconcile the charge before admitting abandon or
retry. A ledger anchor without a published file or terminal record stays
`in_flight` until it is resolved or abandoned. Use `uncertain` only when a full
HTTP response is lost or never arrives. A corrupt published file, or loss after
recorded completion, is `damaged` for the bound attempt. A file with no
identifiable owning attempt is ledger damage. Abandon refuses an adopted result,
a published record or a damaged attempt. A resumed preparation reuses a valid
result without another paid send.

## Agent checks

The [agent checker](frameworks-ocr-agent.md#import-and-proof) adds `agent_ready`
and `agent_check` to the chain. A ready reserves the largest encoded completion
record including LF. On admission count the ready, all active reservations and
its new reservation, crediting any superseded reservation only with the new
ready's durable append. A bound completion releases the reservation. Rebuild
these reservations on open and replay. The records carry no debit or send.
