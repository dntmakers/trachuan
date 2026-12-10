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

When the invocation selects version 2, every non-dry-run check, including
`--reconcile` and `--abandon`, verifies and replays captures before selecting
documents, checking renderer availability, marking stale attempts, reading spend
or making a provider call. Dry runs verify without applying or contacting the
batch endpoints. Entry, release and checker flags restrict new work and result
collection, never capture discovery. With an empty gate the command refuses only
version-2 evidence, with `gate_missing`, in every mode including dry runs: any
row in `ocr_check_batch_replay` or `ocr_check_batch_call`, found with one
existence query, or any capture file whose top-level object carries a
`format_version` key with any value, found by a streaming read that stops at
that key and applies neither the private-file nor the strict-shape rules. A
capture file that cannot be read or parsed and shows no such key, or that is not
private or not a regular file, is listed by capture id on stderr and the run
continues as the old binary would; the hard stop on such files belongs to the
scan under a gate and to the pre-enable scan. The full discovery scan and replay
run only when a gate exists.

Locks follow the selected contract. With an empty gate the command keeps the
per-checker database lock, and only writers hold the root's `check.lock`. When
the invocation selects version 2, every caller, dry runs included, holds
`check.lock`, and writers take one workshop-wide OCR advisory lock instead of
the per-checker lock, in this order: `check.lock`, the invocation lock, then the
workshop lock, each held for the whole invocation. A lost workshop lock stops
the invocation as `lock_lost`. The file guard also excludes another database
using the same root. Concurrent direct requests inside one invocation keep their
existing bound. Dry runs open an existing `check.lock` without creating files;
an uninitialized root needs initialization by a writer first. Construct the
provider client lazily after replay, so retained captures can recover without a
key or renderer.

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
owns receipt validity. The OCR creation window starts at the earliest member's
`created_at`. Fresh and restarted application use the same reducer; neither
trusts an SDK object that bypassed the stored capture.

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
format-2 Create that establishes no receipt leaves its members `preparing`,
where the old path marked them `uncertain` at once; the ten-minute stale rule
then makes them `uncertain`. A published unusable Create is marked `unusable`
with its digest and safe reason; its attempts remain unresolved. A 2xx Create
body with contradictory identities is `unusable` with reason
`ambiguous_identity` and is resolved by `--reconcile` binding. Neither
disposition grants another Create. Existing age and operator rules still apply
where no captured 2xx forbids them. A Create whose envelope exceeds the
[capture bound](batch-submissions.md#response-captures) is `interrupted` with
reason `capture_too_large`, since `unusable` needs a published file; it blocks
abandonment and automatic replacement like a captured 2xx, and only candidate
binding resolves it. A Get over the bound is `interrupted` with that reason too.
Replay re-reads each pending capture with `batchapi.ReadResponseCapture` and
refuses it when its digest differs from the digest the discovery scan recorded.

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
error for that invocation. An unusable Get found on restart is drained without
stopping the new run. A later invocation may issue a new Get after draining the
old slot. A call still pending with no published file after acquiring both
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
missing captures. It never creates another batch. Binding runs only in a
version-2 invocation. After enabling, an ordinary run that meets an older
submitted batch with no replay row blocks all new work until `--reconcile`, as
an uncertain submission does. Each version-2 transaction that attaches a batch
id, the binding claim check and the Create reducer's member attachment, first
takes one transaction-level advisory lock keyed on that batch id and refuses a
batch another submission already claims with an operator-reconciliation error,
leaving the call unmarked. Choose a candidate from a recorded id, a capture hint
or provider discovery; persist `candidate_job_id` with `binding_pending`. Keep
frozen membership and every existing account fingerprint unchanged. Only a
legacy submission with no recorded account may pin the candidate key once under
explicit reconciliation. A different key or competing candidate stops binding.

After closing the Create slot and draining earlier Get slots, capture each
candidate Get through the same ordered journal. Only reconciliation may poll an
unbound candidate. A nonterminal snapshot becomes `unusable` with reason
`binding_pending` and advances only the processed cursor so a later Get can
observe completion. An ended Get awaits a complete results download with exactly
the frozen custom ids, no duplicates or unknown ids, and no competing candidate.
The binding reducer trusts the result custom ids its caller downloaded and
compares them with the frozen custom ids. While that proof is incomplete, leave
its call pending; restart reuses the capture and retries verification without
allocating a later Get or releasing reserves.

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
need no journal backfill. Under a gate, a document refused before any request
may leave a terminal batch-mode attempt with no replay row; the scan accepts
such terminal submissions without a journal.

On a submission with a replay row, the two-way match between call rows and
captures covers version-2 captures only. An unversioned Get naming it with the
batch id recorded on its attempts comes from an older binary's free poll: keep
it as historical evidence, never apply it, and never let it advance a cursor. An
unversioned Create on a submission that binding adopted, with no Create call of
its own, is historical evidence when its custom ids, and its account where it
carries one, match the frozen membership. Any other unversioned capture naming a
journaled submission, a Create or a Get with another batch id, is mixed-version
corruption and stops the invocation.

Files do not rebuild OCR attempts or spending after database loss. Restore the
matching workshop checkpoint and captures together. Missing intent or call
allocations stop recovery; timestamps and directory order cannot restore them.
Captures and call marks stay private, out of Git, corpus artifacts and logs.
Diagnostics name ids, operations, sequences and safe reason codes only. Retain
captures and marks together without automatic pruning.

## Contract rollout

[Batch response guard](batch-response-guard.md#rollout-and-compatibility) owns
the order; [enabling](batch-response-enabling.md) owns the gate. The bridge
reads old and version-2 envelopes and the new workshop tables, with dormant
serializers and replay reducers. Until the gate is recorded, production writes
the exact old envelopes and uses the old paths; the gate then enables the
version-2 writer, ordered journal and common live/replay reducer together.
Install only additive database structures; do not backfill completeness,
sequences or applied marks.

Checkpoint restore rechecks the gate and mutation guard before any command may
resume. Prove interruptions before file publication, after publication, before
application commit and after commit; include bridge recovery, the record command
and the bridge binary after enabling. Recovery with an empty gate refuses
version-2 evidence. The proofs also cover the current binary against a gate a
test records directly; the record command proves its own interruptions. New
tables and captures must survive recovery together. No corpus schema or checker
version changes.

## Implementation slices

[OCR batch replay slices](ocr-check-replay-slices.md) owns the delivery order,
file ownership and first tests for this note and the batch response contract.
