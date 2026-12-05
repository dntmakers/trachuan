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
`uncertain`. A `preparing` row older than ten minutes with no batch id, found by
any later activity start, becomes `uncertain`; so does a create call that fails
without a response. Uncertain rows stop the stage. `corpus submissions` shows
them with request count and time window; the owner lists batches in that window
and, for each candidate that has ended, downloads its results and checks the
`custom_id` prefix. A match attaches the batch id; no match after the provider's
24-hour processing window marks the row `abandoned`, which allows exactly one
new submission. Polling runs every five minutes until the provider reports an
end state or `deadline_at` (26 hours after submission) passes, which marks the
row `failed`. `corpus cancel` calls the cancel endpoint for in-flight batches
and marks their rows `cancelling`; the provider may still finish some requests
after acknowledging. Polling continues until the provider reports the end state,
then results are downloaded and every item outcome and the cost are recorded
before the row becomes `cancelled`. If the end state does not arrive by
`deadline_at`, the row becomes `failed` with a message for operator review. A
new run for the same release does not submit while any earlier submission is
non-terminal (`preparing`, `submitted`, `uncertain`, `cancelling`). Result
download and per-item application are idempotent on `custom_id`; malformed
results become `failed` items with at most two retries, then gaps. Cost per
batch is recorded on the row.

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
never prove completeness.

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

Historical unversioned envelopes remain readable and immutable. They cannot
prove transport completeness and cannot newly establish a receipt from their
body. Existing saved receipts, priced attempts and settlements remain valid
under their original verification rules. Never backfill `read_complete: true`
from valid JSON or a current provider response. Missing receipt evidence stays
reserved until reconciliation. New fields and serializers remain dormant until
the reader baseline and floor are confirmed, in the order specified by
[OCR replay rollout](ocr-check-replay.md#contract-rollout).

Persist the shared writer gate in the workshop's single-row
`batch_response_contract` table: `format_version`, `reader_baseline_sequence`,
`confirmed_floor_sequence`, `enabling_release_sequence` and
`enabling_authorization_sha256`. The bridge leaves it empty. Initial creation
and recovery require an authenticated enabling authorization retained with the
operator's release evidence, independently of workshop checkpoints. That signed
authorization explicitly permits format 2 and names the reviewed reader baseline
and the later enabling release. Verify it through the trusted release
verification policy; reader compatibility or a confirmed floor alone never
authorizes cutover. The enabling release must follow the floor-setting release,
and the running binary must be that enabling release or a compatible later one.

The enabling transaction records version 2 only after verifying that
authorization, an authenticated current host-floor read and the pinned operator
binaries. Writers require the complete gate tuple before choosing version 2.
Without a gate, old writers remain selected only while no version-2 records
exist. Version-2 evidence with a missing or inconsistent gate stops ordinary
admission and recovery, except for authenticated classification gate recovery
below. The gate cannot raise or replace the host's floor. The reviewed baseline
covers every `corpus` OCR and classification reader, recovery command,
checkpoint restore tool, shared batch wrapper and standalone capture probe.

Classification `corpus submissions --rebuild` first inspects retained record
formats under the workshop and retained-store guards without applying evidence.
A fully verified old-format store with no gate rebuilds under its historical
contract, leaves the gate absent and needs no new floor or enabling
authorization. This remains true in the bridge and floor-setting releases;
rebuild itself never opts an old-format store into version 2. Unknown versions,
mixed or malformed records cannot be treated as an old-format store.

If retained version-2 evidence needs a missing gate restored, apply the
reader-baseline migrations and authenticate the retained enabling authorization
before reinitializing it. Verify its release identities and baseline against the
trusted release policy, authenticate a fresh stored-floor read, and verify the
running binary and recovery tools meet the enabling and reader baselines. Then
persist the complete gate tuple in one transaction before whole-store
verification and ledger rebuild. A pre-enabling checkpoint with retained
version-2 evidence uses this same path. Missing enabling authorization or
trusted floor evidence stops that recovery. Never infer enabling authority from
an intent, capture, reader compatibility or floor value, overwrite a conflicting
gate, lower a baseline, or make a paid call during reinitialization.

Gate recovery restores only contract permission, never an intent, receipt,
charge or OCR call row. Classification still rebuilds from its complete retained
intent store under its existing verification rules. OCR still requires the
matching workshop checkpoint and captures; a restored gate cannot replace
missing OCR membership, call allocations or application marks.
