# Batch contract record command

Proposed. This note owns `corpus batch-contract record`: its input, steps,
locks, the pre-enable scan on first enabling, refusals, output and crash
behavior. [Batch response enabling](batch-response-enabling.md) owns the signed
authorization, its retained copies, the gate row and the recording-binary check;
[batch response guard](batch-response-guard.md) owns the store roots, markers
and invocation guard; [OCR replay](ocr-check-replay.md#discovery-and-locking)
owns the pre-enable scan.

## Command

`corpus batch-contract record --authorization <dir>` is the only writer of the
[gate row](batch-response-enabling.md#gate-record) and the
[store markers](batch-response-guard.md#store-roots-and-markers), for first
enabling, for restoring a gate after database loss or a pre-gate checkpoint, and
for repairing a missing marker. `<dir>` is a release input directory under the
[release directory rules](signed-release-inputs.md#prepare-a-release-directory):
a clean absolute path reached without a symlink through safe ancestors, holding
exactly `manifest.json`, `manifest.sigstore.json` and `host-bundle.tar.gz`, each
a regular file owned by the account, not empty and within its layer limit (1
MiB, 2 MiB and 16 MiB), as `corpus release-input fetch image` writes it or as a
retained copy holds it. Any other directory refuses `authorization_unverified`.
The command needs `CORPUS_DATABASE_URL`, the store-root variables,
`CORPUS_COSIGN` and the managed trust root that a fetch refreshes. It has no dry
run.

It uses one direct database connection, never a pool, for the gate, marker, lock
and insert statements; only the pre-enable scan reads through its own read-only
pool. In order, it:

1. verifies the authorization, steps 1 to 5 of the
   [signed enabling authorization](batch-response-enabling.md#signed-enabling-authorization),
   then each
   [retained sibling](batch-response-enabling.md#retained-authorizations); a
   retained copy under the presented authorization's own name must hold its
   exact bytes;
2. checks its own build
   ([operator binary check](batch-response-enabling.md#operator-binary-check));
3. checks the [guard catalog](batch-response-guard.md#invocation-guard);
4. reads the gate and markers and refuses `gate_conflict` for an incompatible
   row or a marker naming another baseline, and `marker_invalid` for an unsafe
   or malformed marker;
5. takes, without waiting, the OCR root's `check.lock` when that file exists,
   then the exclusive invocation lock, the order OCR checks use; it never
   creates `check.lock` and takes no workshop OCR lock; it then repeats steps 4
   and the sibling checks of step 1 under the locks, and their result decides
   step 6;
6. on first enabling only, when no gate row and no marker in either root exists,
   runs the [pre-enable scan](#pre-enable-scan-on-first-enabling);
7. checks that the session holding the invocation lock is alive, then
   [publishes](#publication) the retained copy and the missing markers;
8. in one transaction with a 10-second `lock_timeout` takes
   `LOCK TABLE batch_response_contract IN EXCLUSIVE MODE` and checks again: a
   compatible row succeeds unchanged, any other row refuses `gate_conflict`, and
   with no row it sets the contract setting and inserts one from the presented
   authorization, `recorded_at` from the database clock.

The locks of step 5 exclude every guarded command, which takes the invocation
lock, and every OCR check that holds `check.lock`. Binaries older than the
invocation guard take no invocation lock: an older classification command is not
excluded at all, and an older OCR check only while `check.lock` exists, which
any writing check creates. Rollout step 2 of the
[guard](batch-response-guard.md#rollout-and-compatibility) removes those
binaries before enabling.

A session holding the invocation lock that ends refuses `lock_lost`; the command
checks it right after step 6 and again immediately before installing the first
marker, so a lost lock never publishes a marker.

## Publication

Step 7 creates a missing store root as classification creates its store, each
missing directory with mode 0700 and its parent synced, and removes stale staged
marker files. It publishes the retained copy, then stages a marker file in every
root that lacks one, so both roots are proven writable before the first marker
exists. It then checks the lock session and installs each staged file by a
rename that never replaces, syncing the file before and the root after. A marker
therefore has one link from its first moment.

A staged marker is a regular file named `.batch-response-contract-` followed by
16 lowercase hex characters, 8 random bytes, directly in a store root. Under its
locks, before staging, the record command removes every such regular file and
refuses `marker_invalid` for any other entry of that exact name. The
classification store reader skips such a regular file as it skips the marker;
anything else at the top of the submissions root still fails closed. No OCR
reader lists the OCR root.

## Pre-enable scan on first enabling

Step 6 runs the function behind `corpus ocr check <cc> <rel> --scan`, the same
function that command runs, through a read-only invocation on a read-only pool
while the locks of step 5 are held. On any finding the command prints the scan's
lines on stderr and refuses `scan_unclean` before any write. The scan reports
capture files that fail the strict file rules, a discovery rule the full scan
refuses, version-2 evidence without a gate and open batch submissions without a
replay row. Refusing that last class keeps enabling from turning a legacy open
batch into a candidate that
[cannot be resolved](ocr-check-binding.md#reconciliation-flow) when its results
fail the membership proof. A scan error keeps its `batch response <code>:` form.

The step is skipped whenever a gate row or any marker exists: a restore after
database loss or from a pre-gate checkpoint, a marker repair, and a rerun after
a crash in step 7. The record command is the only way to restore a gate, and in
that state every guarded command, the scan included, refuses `gate_missing`, so
a refusal there could never be cleared.

Residual: a restore from a pre-gate checkpoint is not checked by this step, and
can admit three states that stop OCR work under the restored gate.

- Open batch submissions without a replay row: they block new OCR work until
  `--reconcile` binds them; one whose results fail the membership proof stays
  stopped for the operator.
- Captures made after the checkpoint: checkpoints hold the workshop dump and
  artifacts, not the OCR store, so captures newer than the dump name submissions
  or calls the database lacks. The full discovery scan refuses them, for
  instance as `orphan_capture`, and every OCR check stops until the OCR store
  matches the restored workshop
  ([historical captures and loss](ocr-check-replay.md#historical-captures-and-loss)).
- Legacy open batches older than the provider's 29-day result retention: no
  membership proof is possible, so they stay stopped for the operator.

Classification needs no settling before enabling: an Anthropic batch created
before the gate attaches later from its historical Create capture
([threats](batch-response-guard.md#threats)). After a restore its ledger is
rebuilt from the intent store with `corpus submissions --rebuild`, after this
command and before any command that creates a run
([batch submissions](batch-submissions.md#response-captures)). A retained intent
naming a run that the restored dump lacks stops the rebuild with a foreign-key
error from `submission_run_id_fkey`; the rebuild writes nothing then, and
classification admission stays blocked until the operator restores a dump that
holds the run or escalates. A run created first could take the missing run's id,
so the rebuild comes before it.

## Refusals, output and crashes

The refusals are `authorization_unverified`, `authorization_not_enabling`,
`authorization_order`, `authorization_conflict`, `binary_identity`,
`guard_missing`, `gate_conflict`, `marker_invalid`, `workshop_busy` (a held
lock, or the lock timeout of step 8), `lock_lost`, `scan_unclean` and
`retention_failed`. `retention_failed` refuses in step 1 when the retained
directory or a copy fails its checks, and in step 7 when publishing the copy
fails. The command makes no provider call and reads captures only through the
scan.

Success exits 0. It prints `published <item>` for each item it wrote,
`retained authorization`, `OCR store marker` or `submissions store marker`, then
`batch response contract recorded: baseline <n>, release sequence <n>, commit <sha>, authorization <sha256>`
with the row's values, `unchanged` instead of `recorded` when a compatible row
already existed. A refusal prints `batch response <code>: <detail>` on stderr,
after the scan's lines for `scan_unclean`, and exits 1; a usage error exits 2.
Error details name no store, lock or retained path.

After any failure once the store roots resolve, including one before the first
database read, the command reads both markers and, when a marker exists, the
gate on a new connection. With a marker and no gate it adds
`store markers exist without a gate: every guarded command refuses until this command completes; run it again`.
When the gate cannot be read, for instance because the database became
unreachable while the commit's outcome was unknown, it adds
`store markers exist and the gate could not be read: if a guarded command stops with batch response gate_missing, run this command again`.

Steps 1 to 6 write nothing. Step 7 first creates missing store roots and removes
stale staged markers; a crash then, or after the retained copy or the staged
markers, leaves no marker, and a rerun removes the staged files and converges.
Installing the first marker is the point of no return: a crash after it and
before commit leaves markers without a gate, every guarded command refuses until
a rerun completes, and the rerun skips the scan and converges. After commit a
rerun changes nothing and prints `unchanged`.

## Decisions

1. The record command runs the pre-enable scan itself on first enabling and
   skips it whenever a gate row or marker exists, because a refusal there could
   not be cleared ([pre-enable scan](#pre-enable-scan-on-first-enabling)).
2. One function serves the record command and `--scan`, with its own read-only
   pool; the record's own statements keep one direct connection
   ([command](#command)).
3. Markers are installed by a rename that never replaces, never by a hard link,
   so a crash cannot leave a marker with two links that the reader refuses
   forever ([publication](#publication)).
