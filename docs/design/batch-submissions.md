# External batch submissions

This note owns how pipeline stages submit work to external batch services.
[Pipeline](pipeline.md) owns the stages and their items.

The Batch API has no idempotency key and its list endpoint returns no request
metadata (first-party docs read 2026-11-08), so the design does not rely on
either. Before calling it, the activity writes a `submission` row with a new
128-bit `id` (32 hex characters) in state `preparing`, holding the ordered item
list and its hash, and appends the same record as `submissions/<id>.json` to the
intent log on OCI Object Storage (or the external disk), which is never part of
a checkpoint and is never deleted. Every `custom_id` is
`<id>-<item index, six digits>`, 39 characters from the provider's allowed set
`[a-zA-Z0-9_-]`; the index maps to the item key through the ordered list in the
intent record. The activity creates the batch and writes the batch id to the row
and to `submissions/<id>.batch` (`submitted`) before anything else. After
storage loss, `corpus submissions --rebuild` reconstructs rows from the intent
log: a record with a `.batch` file resumes polling; a record without one is
`uncertain`. The rebuild refuses the entire transaction if a retained intent's
country or release differs from its run row, or the run is newer than the
intent. The intent time is the workshop's clock and the run time is
PostgreSQL's; the check assumes they share one system clock, as they do when the
database is local, and the run row is written before its submissions.
Configuration does not enforce a local database. Under that assumption a newer
run means its id was reused or the clock stepped backwards between writes. With
a remote database, one ahead of the workshop can refuse an original run and one
behind it can admit a replacement. Both stop recovery, because an operator stop
is safer than silently attaching a paid batch to the wrong run. Timestamps
establish order, not identity, so rebuild before any command that creates a run.
A `preparing` row older than ten minutes with no batch id, found by any later
activity start, becomes `uncertain`; so does a create call that fails without a
response. Uncertain rows stop the stage. `corpus submissions` shows them with
request count and time window; the owner lists batches in that window and, for
each candidate that has ended, downloads its results and checks the `custom_id`
prefix. A match attaches the batch id; no match after the provider's 24-hour
processing window marks the row `abandoned`, which allows exactly one new
submission. Polling runs every five minutes until the provider reports an end
state or `deadline_at` (26 hours after submission) passes, which marks the row
`failed`. `corpus cancel` calls the cancel endpoint for in-flight batches and
marks their rows `cancelling`; the provider may still finish some requests after
acknowledging. Polling continues until the provider reports the end state, then
results are downloaded and every item outcome and the cost are recorded before
the row becomes `cancelled`. If the end state does not arrive by `deadline_at`,
the row becomes `failed` with a message for operator review. A new run for the
same release does not submit while any earlier submission is non-terminal
(`preparing`, `submitted`, `uncertain`, `cancelling`). Result download and
per-item application are idempotent on `custom_id`; malformed results become
`failed` items with at most two retries, then gaps. Cost per batch is recorded
on the row.

## Response captures

Proposed shared contract for Create and Get response replay.
[Classification results](classification-results.md#evidence-rule) owns
classification settlement; [OCR replay](ocr-check-replay.md) owns OCR lookup,
call ordering and application. The following helpers live in
`apps/corpus/internal/batchapi`; classification and OCR call them through domain
adapters rather than keeping separate receipt verifiers or response decoders.

- `ReadResponseCapture` checks retained envelopes and returns verified evidence,
  historical evidence or a corruption error. Extract the envelope checks from
  classification's `readProviderResponses` and retained JSON reader. Required,
  null, repeated, unknown and differently cased fields use one strict validator
  for both callers. Paths must be private regular files under the configured
  root, without symlink traversal.
- `VerifyReceipt` is extracted from `classify.verifyReceipt`, including its
  batch-identity conflict checks. Domain adapters supply the intent's ordered
  submitted custom ids, frozen account identity, creation window and saved
  receipt. Classification also verifies each request hash against its intent;
  OCR verifies each member against its full submission catalogue. Verify every
  retained Create, including across terminal states. Register provider ids
  across submissions before applying receipts.
- `DecodeBatch` is the existing shared batch decoder, tightened to use the
  classification checks for processing status and request counts. Classification
  replaces `decodeProviderBatch` with an adapter. Live application and replay
  use this same decoder after verification; neither decodes through a more
  permissive path. Get requires the expected batch id and a recognized status.

New captures use `format_version: 2`. The immutable JSON envelope requires
`intent_id`, `capture_id`, `operation` (`create` or `get`),
`account_fingerprint`, `http_status`, `body` (base64 bytes), `body_bytes`,
`read_complete`, `read_error_class` and `request_id`. Use classification's
existing account-fingerprint definition. `http_status` is zero for no response,
otherwise an integer from 100 to 599. `request_id` matches classification's
`[A-Za-z0-9_-]{1,128}` allowlist or is empty, never a header dump. Create
requires `requests`, the ordered objects with `custom_id` and, for
classification, `request_hash`. Get requires `provider_job_id`; OCR additionally
requires `get_sequence`. Reject operation-inapplicable fields and validate the
caller's required fields. The envelope's capture id must match its file and any
allocated call row. `body_bytes` is the exact decoded byte length, including
zero.

The raw transport returns bytes, HTTP status, request id and explicit read
completeness. Set `read_complete` only when a response body exists, the
transport returned no error and reading reached EOF without a read error. A
successful empty EOF is complete; no response or an absent body is not. Record a
bounded `read_error_class` (`none`, `missing_body`, `read_error` or
`transport_error`), never an error message. It is `none` exactly when
`read_complete` is true. Persist partial bytes and error metadata even when the
partial body is valid JSON. An SDK decoding error cannot erase the transport's
completion record.

Publish once with private permissions, file sync, no-replace installation and
directory sync before returning evidence to a reducer. A write or sync failure
stops application. Read back and verify the published file before first use; any
applied reference binds its exact file digest. A truncated envelope or a missing
applied capture is corruption. Unpublished temporary files are not captures and
never prove completeness. An encoded envelope is at most 64 MiB. The raw
transport and every capture file read stop at that bound and report overflow in
bounded memory, so an oversized body never crashes the process and leaves a call
plainly interrupted. A response whose envelope would exceed the bound is never
published and never counts as absent evidence. OCR marks the call
[`interrupted`](ocr-check-replay.md#verified-reads-and-create-application) with
reason `capture_too_large`. Classification leaves a Create without a receipt, so
the intent turns `uncertain` and reconciles by listing like a Create with no
response; an oversized Get is a poll error, and the submission stays `submitted`
with its receipt. Every reservation stays.

A verified complete 2xx Create may establish a receipt through `VerifyReceipt`.
Require valid batch identity, processing status and provider creation time at
least the intent creation time minus one minute, preserving classification's
existing receipt-time conflict checks. A 2xx status alone, including on a
partial capture, blocks abandonment but cannot establish a receipt. Missing or
partial captures, unknown ids, duplicate membership and conflicting batch ids
release nothing. Identical rereads of one capture are idempotent; conflicting
bytes for its id stop both callers. Separate captures cannot silently replace a
conflicting receipt. Get is batch metadata only; `ended` never substitutes for
complete item results or authorizes settlement.

Historical unversioned envelopes remain readable and immutable and cannot prove
transport completeness. Existing saved receipts, priced attempts and settlements
remain valid under their original verification rules. A historical
classification Create already binds the intent's request hashes and account
fingerprint, so when no receipt was saved it still establishes one under
classification's pre-bridge checks: strict decoding, batch identity, processing
status, the creation window and conflicts across captures. Such an intent arises
only when a run stopped after publishing its Create capture and before writing
`.batch`; it attaches as today, and one that fails those checks stays reserved
for `corpus submissions --reconcile`. A historical OCR capture carries no
account identity and never establishes a receipt. Never backfill
`read_complete: true` from valid JSON or a current provider response. Missing
receipt evidence stays reserved until reconciliation. New fields and serializers
remain dormant until the gate is recorded, in the order specified by
[OCR replay rollout](ocr-check-replay.md#contract-rollout).

The shared writer gate is the workshop's single-row `batch_response_contract`
table. [Batch response enabling](batch-response-enabling.md) owns its columns,
the signed enabling authorization retained independently of workshop checkpoints
and the check on the binary that records the gate;
[the record command](batch-response-record.md), `corpus batch-contract record`,
alone creates or restores the row and the store markers;
[batch response guard](batch-response-guard.md) owns the guarded tables, the
store markers and the invocation guard. Reader compatibility, a host floor or
retained evidence never authorizes cutover. Writers require the complete gate
tuple before choosing version 2. Without a gate, old writers remain selected
only while no version-2 record or store marker exists. Version-2 evidence with a
missing or inconsistent gate stops ordinary admission and recovery until the
record command restores the gate. The reviewed baseline covers every `corpus`
OCR and classification reader, recovery command, checkpoint restore path, shared
batch wrapper and any standalone capture probe.

Classification `corpus submissions --rebuild` first inspects retained record
formats under the workshop and retained-store guards without applying evidence.
A fully verified old-format store with no gate rebuilds under its historical
contract, leaves the gate absent and needs no enabling authorization in every
release; rebuild itself never opts an old-format store into version 2. Unknown
versions, mixed or malformed records cannot be treated as an old-format store.

If retained version-2 evidence needs a missing gate restored, apply the
reader-baseline migrations, then run the
[record command](batch-response-record.md) with a retained or fetched enabling
authorization before whole-store verification and ledger rebuild. A pre-enabling
checkpoint with retained version-2 evidence uses this same path. A missing or
unverifiable authorization stops that recovery. Never infer enabling authority
from an intent, capture, reader compatibility or floor value, overwrite a
conflicting gate, lower a baseline, or make a paid call during reinitialization.

Gate recovery restores only contract permission, never an intent, receipt,
charge or OCR call row. Classification still rebuilds from its complete retained
intent store under its existing verification rules. OCR still requires the
matching workshop checkpoint and captures; a restored gate cannot replace
missing OCR membership, call allocations or application marks.
