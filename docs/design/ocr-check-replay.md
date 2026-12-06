# OCR batch capture replay

Proposed. This note owns restart recovery of law OCR batch Create and Get
captures. [OCR cross-check](ocr-check.md#running-checks) owns attempts, budgets
and operator recovery.
[Batch submissions](batch-submissions.md#response-captures) owns the shared
response format and receipt verifier. No checker instruction, answer schema or
checker id changes. Result downloads and direct requests keep their existing
paths; replay here restores batch identity and polling state.

Share classification's receipt verifier to preserve one evidence rule. A
separate OCR verifier would duplicate it; moving OCR into the full
classification intent store would also change budget and database-loss contracts
beyond this work. Replay itself costs no provider calls. Retention grows by one
metadata envelope per response; cache each submission lookup during the linear
capture scan and index attempt lookup by `(submission_id, id)`.

## Discovery and locking

Every non-dry-run check, including `--reconcile` and `--abandon`, verifies and
replays captures before selecting documents, checking renderer availability,
marking stale attempts, reading spend or making a provider call. Dry runs verify
without applying or contacting the batch endpoints. Entry, release and checker
flags restrict new work and result collection, never capture discovery.

Reuse `cli.lockOCRStore` and its root `check.lock`; move that guard into the
repository boundary so every caller, including dry runs, holds it. Replace the
checker-only database lock with one workshop-wide OCR advisory lock, acquired
after the file guard for the whole invocation. All OCR check writers use both; a
lost database lock stops the invocation. The file guard also excludes another
database using the same root. Concurrent direct requests inside one invocation
keep their existing bound. Dry runs open an existing `check.lock` without
creating files; an uninitialized root needs initialization by a writer first.
Construct the provider client lazily after replay, so retained captures can
recover without a key or renderer.

Scan every published file in `ocr-check-batch-responses`, including historical
captures. `ListOCRCheckSubmissionAttempts(submission_id)` returns every member
in attempt-id order, without a checker or state filter. It includes `preparing`,
`submitted`, `uncertain`, `abandoned`, `complete` and `failed`. Build a
catalogue before applying any capture; a submission must have one checker, batch
mode, distinct entry ids and one consistent batch identity. The ordered custom
ids come from those members using the existing OCR custom-id encoding.

Every capture must name an existing submission. Check both directions between
new call rows and captures, and ensure one provider batch belongs to only one
submission in this root, including terminal submissions. An orphan, mixed
membership, changed immutable member identity, conflicting receipt or unknown
record version stops the whole invocation before writes or spending. Preserve
all evidence and reservations. Never reconstruct missing attempts from a body.

## Persisted records

The shared version-2 envelope replaces the unversioned OCR envelope for new
responses. `intent_id` is the OCR submission id. Create `requests` contains the
ordered custom ids of all members; OCR omits request hashes. Get has the
expected `provider_job_id` and a required positive `get_sequence`. The envelope
does not carry checker results. Its random `capture_id` is allocated before
dispatch and is the basename of its immutable file.

Add two OCR workshop tables, separate from `usage`; the shared writer gate lives
in `batch_response_contract` as specified by the response contract:

- `ocr_check_batch_replay`: `submission_id` primary key, immutable ordered
  `attempt_ids`, `account_fingerprint`, nullable `provider_job_id`,
  `provider_created_at`, `create_capture_id`, `candidate_job_id` and
  `processing_status`, plus `last_processed_get_sequence` and
  `last_applied_get_sequence`, initially zero, and `binding_pending`, true until
  a verified receipt is recorded.
- `ocr_check_batch_call`: `capture_id` primary key, `submission_id` foreign key,
  `operation`, nullable `get_sequence`, `disposition` (`pending`, `applied`,
  `unusable`, `interrupted`), nullable `capture_sha256`, `applied_at` and a safe
  `reason`. The digest covers the exact capture file. `applied_at` exists only
  for `applied`; `capture_sha256` exists for `applied` and `unusable`.

A batch `Begin` transaction creates the replay row and all attempt members.
Freeze each member's entry, checker, mode and submission identity; catalogue
lookup must return exactly `attempt_ids`, with no added or missing member.
Before its one Create call, persist the call row with no sequence. Get
allocation locks the replay row and inserts the next sequence, starting at one.
Enforce one Create call per submission and unique
`(submission_id, get_sequence)` for Get. Only one call may be pending for a
submission. A captured response is published under its allocated id before that
call changes disposition. No second Create is permitted for the same submission,
including after a crash before dispatch.

The account fingerprint uses classification's existing definition. It is frozen
before Create, never inferred from the key present at restart. Applying retained
evidence needs no active API key. A fresh provider call requires a matching key;
a different key cannot poll or reconcile this submission.

## Verified reads and Create application

Use `batchapi.ReadResponseCapture` and the shared response contract's complete
read and file-verification rules before live or restarted application. Verify
the OCR envelope against its frozen membership, allocated call and stored file
digest. An incomplete body never establishes a receipt or polling snapshot.

Pass every Create capture, recorded receipt and exact ordered membership to
shared `batchapi.VerifyReceipt` through the OCR adapter. The shared contract
owns receipt validity. Fresh and restarted application use the same reducer;
neither trusts an SDK object that bypassed the stored capture.

In one database transaction, compare current member states and batch identities,
attach the receipt to `preparing` and `uncertain` members, preserve
reservations, set those members to `submitted`, save the receipt on the replay
row with its initial processing status, clear `binding_pending` and mark the
Create call `applied` with its file digest and timestamp. Already submitted or
finished members must carry that same batch id and are left unchanged. A
confirmed receipt conflicting with `abandoned`, or with a later replacement
attempt for a member, stops for operator reconciliation; never reopen a terminal
attempt or overwrite a check. An existing matching receipt is an idempotent
application, including when every member is already terminal.

A complete Create rejection may use the existing OCR rejection rule only when
its captured status, request id and strictly decoded provider error envelope
prove that rule. Record every affected failure and the call's applied mark in
one transaction. A partial, malformed, missing or ambiguous response cannot
release a reservation. A captured 2xx always blocks abandonment and automatic
replacement until reconciliation, even if no receipt can be decoded.

If the process died before publishing its Create capture, mark the call
`interrupted` and retain uncertain attempts and their full reservation. A
published unusable Create is marked `unusable` with its digest and safe reason;
its attempts remain unresolved. Neither disposition grants another Create.
Existing age and operator rules still apply where no captured 2xx forbids them.

## Ordered Get application

`get_sequence` orders calls, not filenames, filesystem times, provider times or
map iteration. Before a fresh Get, drain every earlier allocated slot. Apply
only `last_processed_get_sequence + 1`; a gap or duplicate sequence stops
replay. The processed cursor equals the highest contiguous non-pending Get slot;
the applied cursor equals the highest applied Get slot, or zero when none
exists. Validate both against the call rows at startup. Ordinary Get requires an
established matching receipt and account identity; candidate binding below is
its only exception and uses the same journal. Decode its complete 2xx body with
shared `batchapi.DecodeBatch`, requiring the expected provider id and a
recognized processing status. Allocate sequences without gaps or integer wrap.

In one transaction, lock the replay and call rows, check the stored capture
digest, update `processing_status`, mark the call `applied`, and advance both
sequence cursors. `in_progress` may advance to `canceling` or `ended`;
`canceling` may advance only to itself or `ended`; `ended` cannot regress.
Repeated equal snapshots are allowed as distinct sequenced calls. A duplicate
capture id with identical bytes is a reread of one call; a second file for that
id or sequence, even with equal bytes, is corruption and stops replay.

An already applied call is verified against its digest and skipped. A crash
before commit leaves both the status and applied mark unchanged; replay applies
them together. A crash after commit cannot apply the same call twice. A failed
transaction never leaves an advanced cursor. A call marked applied without its
capture, digest or consistent cursors stops the invocation.

For a well-formed capture of a partial, malformed or non-2xx Get, record
`unusable`, its digest and safe reason, advance only the processed cursor, and
leave the last applied snapshot and all reservations unchanged. Return a safe
error for that invocation. A later invocation may issue a new Get after draining
the old slot. A call still pending with no published file after acquiring both
guards becomes `interrupted`; it advances only the processed cursor and permits
a later Get because Get spends nothing. A file appearing for an interrupted call
is a conflict. Temporary unpublished files are never replayed or promoted;
remove them only under the guards after confirming their writer is absent.

An applied `ended` snapshot resumes the existing result-download path without
another Get. It does not finish an attempt, write a check, release reserves or
prove complete result coverage. A crash after this mark still downloads results
on restart. Existing per-item result transactions remain responsible for usage
and checks. Terminal attempts are never applied a second time. A retained
nonterminal snapshot permits a fresh Get only after all earlier slots have been
processed. Foreign checker snapshots are recovered without using the current
checker's model, validator, documents or summary counters.

## Candidate binding

`--reconcile` uses one binding reducer for every unresolved submission,
including legacy submitted batches and version-2 Creates with unusable or
missing captures. It never creates another batch. Choose a candidate from a
recorded id, a capture hint or provider discovery; persist `candidate_job_id`
with `binding_pending`. Keep frozen membership and every existing account
fingerprint unchanged. Only a legacy submission with no recorded account may pin
the candidate key once under explicit reconciliation. A different key or
competing candidate stops binding.

After closing the Create slot and draining earlier Get slots, capture each
candidate Get through the same ordered journal. Only reconciliation may poll an
unbound candidate. A nonterminal snapshot becomes `unusable` with reason
`binding_pending` and advances only the processed cursor so a later Get can
observe completion. An ended Get awaits a complete results download with exactly
the frozen custom ids, no duplicates or unknown ids, and no competing candidate.
While that proof is incomplete, leave its call pending; restart reuses the
capture and retries verification without allocating a later Get or releasing
reserves.

After verification, one transaction records the verified receipt, attaches it
under the existing member-state rules, clears `binding_pending` and
`candidate_job_id`, applies the ended Get and advances both cursors. The
original unusable Create remains evidence, not a newly applied receipt. Prefix
matching alone never attaches a batch or bypasses this reducer. Before binding,
ordinary replay cannot apply a candidate or admit replacement work.

## Historical captures and loss

Unversioned OCR captures remain immutable. They lack read completeness, account
identity and Get ordering; readers classify them as historical evidence, never
manufacture those fields and never replay their bodies. Resolve their submission
membership across all states as above. A historical 2xx Create still blocks
abandonment; any observed batch id is only a reconciliation hint. Unresolved
historical submissions use candidate binding; consistent terminal submissions
need no journal backfill.

Files do not rebuild OCR attempts or spending after database loss. Restore the
matching workshop checkpoint and captures together. Missing intent or call
allocations stop recovery; timestamps and directory order cannot restore them.
Captures and call marks stay private, out of Git, corpus artifacts and logs.
Diagnostics name ids, operations, sequences and safe reason codes only. Retain
captures and marks together without automatic pruning.

## Contract rollout

Follow [release floor](release-floor.md#contract-rollout); the shared response
contract names the reader baseline and authenticated gate recovery.

1. The bridge reads old and version-2 envelopes and the new workshop tables,
   with dormant serializers and replay reducers. Production still writes the
   exact old envelopes and uses the old paths. Install only additive database
   structures; do not backfill completeness, sequences or applied marks.
2. Raise and confirm the stored image floor at the reviewed bridge baseline,
   including all recovery targets. Quiesce and pin MacBook corpus commands and
   restore tools to that baseline; the image floor does not fence operator
   binaries. The floor-setting release still writes the old formats.
3. A later enabling release verifies that floor before its first new write.
   Enable the version-2 writer, ordered journal and common live/replay reducer
   together with the shared contract tuple. Its mutation guard requires
   transaction-local `trachuan.batch_response_contract = 2` for every
   batch-attempt insert or update; old corpus binaries then fail before Create
   and cannot advance polling state. Missing floor or operator baseline keeps
   the new writer disabled.

Checkpoint restore rechecks the floor and mutation guard before any command may
resume. Prove interruptions before file publication, after publication, before
application commit and after commit; include both bridge and floor-setting
recovery and the oldest eligible target after enabling. New tables and captures
must survive recovery together. No corpus schema or checker version changes.

## Implementation slices

Paths below are relative to `apps/corpus/internal/` unless stated otherwise; a
directory prefix scopes only its listed files. Run slices sequentially in number
order. Each file has one owner, including its test siblings; later slices use
its interfaces without editing it. Keep each non-test file under 400 lines. All
new writer paths stay dormant through the bridge. Regenerate sqlc output with
`make generate`; observe each named test fail before its implementation.

Use synthetic fixtures without paid calls. Run offline tests for `batchapi`,
`classify`, `ocrcheck` and `cli`, then `make test-integration`,
`make test-proof` and `make pre-push` before enabling.

1. Transport and decoding, about 250 non-test lines. Own `batchapi/` files
   `raw_response.go`, `sdk.go` and new `batch_decode.go`. First test: complete
   JSON followed by a read error reports incomplete transport. Add richer raw
   methods behind compatible old return adapters and the one shared decoder.
2. Catalogue, journal and gate storage, about 350 lines excluding generated
   files. Own `apps/corpus/migrations/00019_ocr_batch_replay.sql`,
   `apps/corpus/sql/ocr_batch_replay.sql`, generated `store/` files and new
   `ocrcheck/batch_replay_repository.go`. First test: submission lookup includes
   another checker's terminal members. Install every guard here, dormant while
   the contract row is empty; cutover changes that row, not this migration.
3. Shared capture and receipt helpers, about 350 lines. Own new `batchapi/`
   files `response_capture.go`, `response_capture_read.go` and `receipt.go`.
   First test: missing version-2 completeness or conflicting Create ids cannot
   establish a receipt; complete retained evidence works without a client.
4. Classification adapters and authenticated gate recovery, about 350 lines. Own
   `classify/` files `provider_batch.go`, `receipt_verification.go`,
   `retained_intents.go`, `retained_required.go`, `retained_json.go` and new
   `provider_contract.go`, plus new `batchapi/response_contract.go`. First test:
   database loss restores a version-2 gate only with authenticated enabling
   authorization. Cover old-format rebuild without a new floor, refusal before
   enabling, conflicting gates and preservation of request hashes and charges.
5. Create reducer, about 300 lines. Own `ocrcheck/batch_capture.go` and new
   `ocrcheck/` files `batch_receipt.go` and `batch_replay_create.go`. First
   test: published Create restores a receipt before stale marking, with no
   Create call. Cover rejection, all member states and applied-mark rollback.
6. Get and candidate binding reducers, about 350 lines. Own new `ocrcheck/`
   files `batch_replay_get.go` and `batch_replay_binding.go`. First test:
   incomplete version-2 2xx Create reconciles through sequenced Get without
   another Create. Cover the identical legacy route, frozen accounts, incomplete
   membership proof, duplicate application and atomic receipt/Get commit.
7. Guards and discovery, about 250 lines. Own `cli/ocr_check_run.go`,
   `ocrcheck/lock.go` and new `ocrcheck/batch_capture_scan.go`. First test: an
   orphan from another checker blocks admission. Cover shared-root exclusion,
   lock loss and a read-only scan under both guards.
8. Runtime wiring and cutover, about 350 lines. Own `cli/ocr_check.go` and
   `ocrcheck/` files `sdk.go`, `batch.go`, `runner.go`, `recovery.go`,
   `repository.go` and new `batch_replay_contract.go`. First test: restart
   applies a saved Get once before the next sequence or client construction.
   Cover dry runs, ended-download restart, old-writer refusal and the rollout
   interruption matrix. Activate the existing guards by recording the verified
   contract tuple; do not edit files owned by earlier slices.
