# OCR batch candidate binding

Proposed. This note owns `--reconcile` of OCR batch submissions under the batch
response gate. [OCR batch capture replay](ocr-check-replay.md) owns discovery,
the call journal and replay; [OCR cross-check](ocr-check.md#running-checks) owns
attempts, budgets and the recovery flags; the
[replay slices](ocr-check-replay-slices.md) own delivery.

## Binding reducer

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

## Reconciliation flow

Under the gate, `--reconcile` handles, in submission id order, every batch
submission of the checker whose members are `uncertain`, or `submitted` with no
receipt. A stop on one submission is recorded and the run continues with the
next; the command returns every stop together, except that a lost lock or a
changed gate ends the run at once. A submission whose frozen account differs
from the current key is refused.

Each run lists the key's provider batches once, newest first as the provider
returns them, over the union of the unresolved submissions' windows, each from
one minute before its earliest member to ten minutes after it, and stops at the
first batch older than that union. It asks for the largest page the provider
documents, 1,000 batches, and reads at most 50 pages, 50,000 batches; any batch
newer than the one before it stops reconciliation, because the early stop relies
on that order and would otherwise drop batches. It loads results only for ended
batches inside some submission's own window, at most 64 MiB of result lines per
batch and 256 MiB per run, and keeps only their custom ids. Exceeding a bound
stops reconciliation with a fixed reason, never a partial match.

Candidates come from the persisted candidate, the members' recorded batch id and
the observed id of a 2xx Create capture, format 2 or historical; more than one
distinct id stops binding for the operator. An ended listed batch in the
submission's window whose results carry the submission's prefix must equal the
frozen custom ids exactly, or binding stops for the operator; with a recorded
candidate, any other such batch, the trace of a double Create, stops binding as
competing. With no recorded candidate, the one exact match becomes the
candidate, and two matches stop binding.

Adopting a replay row freezes the key's account fingerprint, and a persisted
candidate cannot change while binding is pending, so both writes wait for proof
that this key owns the candidate: unless the candidate is already persisted, it
must appear in the key's own listing, and otherwise reconciliation stops with a
fixed wrong-key message and writes nothing. The listing is the proof because a
journaled Get needs the call row of a replay row that only adoption would write.
A nonterminal candidate snapshot leaves the submission pending until a later
`--reconcile`. A persisted candidate whose results fail the membership proof,
for instance after the provider dropped them at the end of its 29-day retention,
cannot be replaced: that submission stops for the operator, its reservation
stays held and abandonment stays refused.

Under the gate the old attach path is closed: `Database.Submitted` refuses, and
a batch id attaches only through the Create reducer and the binding reducer,
both of which take the batch lock and check claims.

## Lock order

Every guarded write transaction takes
`LOCK TABLE batch_response_contract IN SHARE MODE` first, then the replay row
and call row locks of one submission, then the batch advisory lock. It may read
other submissions' rows but never locks them, so no transaction holds a batch
lock and then waits for another submission's rows.
