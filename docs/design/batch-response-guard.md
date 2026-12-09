# Batch response guard and rollout

Proposed. This note owns the tables the batch response mutation guard covers,
the store roots and markers, the invocation guard every guarded command opens,
the threats the switch to format 2 answers and its rollout.
[Batch response enabling](batch-response-enabling.md) owns the signed
authorization, the gate row, the record command and the recording-binary check.

## Mutation guard scope

Migration `00022_batch_response_guard.sql`, owned by
[slice 2](ocr-check-replay-slices.md#slices), creates the
[gate table](batch-response-enabling.md#gate-record), its two functions and
thirteen triggers. One function, `batch_response_guard()`, guards all rows of
five tables, both OCR modes and both classification providers:
`ocr_check_attempt`, `ocr_check_batch_replay`, `ocr_check_batch_call`,
`submission` and `classification_attempt`. Each table gets
`<table>_batch_response_guard`,
`BEFORE INSERT OR UPDATE OR DELETE ... FOR EACH ROW` with no `WHEN` clause, and
`<table>_batch_response_truncate`, `BEFORE TRUNCATE ... FOR EACH STATEMENT`, the
only level PostgreSQL allows for truncate
([CREATE TRIGGER](https://www.postgresql.org/docs/18/sql-createtrigger.html)).
One rule on whole tables avoids deciding per row what counts as a batch attempt.

The setting `trachuan.batch_response_contract` is transaction-local, set with
`set_config(name, '2', true)`
([configuration functions](https://www.postgresql.org/docs/18/functions-admin.html#FUNCTIONS-ADMIN-SET)).
It states the contract the transaction's code selected, not a row's format.
`SET LOCAL` outside a transaction has no effect
([SET](https://www.postgresql.org/docs/18/sql-set.html)), so an autocommit write
cannot pass once the gate exists. The function's first statement is
`LOCK TABLE public.batch_response_contract IN SHARE MODE`; it then reads the row
and `current_setting(name, true)`, treating NULL and the empty string as unset,
and raises `batch response <code>` or returns `OLD` for delete, `NEW` for insert
and update, NULL for truncate:

| Gate row           | Setting         | Result                     |
| ------------------ | --------------- | -------------------------- |
| absent             | unset           | allowed: legacy writers    |
| absent             | `2`             | refused: `gate_missing`    |
| `format_version` 2 | `2`             | allowed                    |
| `format_version` 2 | unset           | refused: `writer_stale`    |
| any                | any other value | refused: `setting_unknown` |

SHARE mode is compatible with itself, so concurrent writers never wait for each
other, and conflicts with the record command's EXCLUSIVE lock
([explicit locking](https://www.postgresql.org/docs/18/explicit-locking.html)):
a write transaction sees one gate state, and the record waits for writers that
started first. The second function, `batch_response_contract_write()`, backs
`batch_response_contract_insert`, `BEFORE INSERT ... FOR EACH ROW`, which raises
`writer_stale` when the setting is unset and `setting_unknown` when it is not
`2`, and `batch_response_contract_immutable`,
`BEFORE UPDATE OR DELETE ... FOR EACH ROW`, plus
`batch_response_contract_truncate`, `BEFORE TRUNCATE ... FOR EACH STATEMENT`,
which always raise `gate_immutable`. All objects live in schema `public`; both
functions name `public` tables explicitly and are created with
`SET search_path = pg_catalog`. The down migration refuses while the gate row
exists.

Excluded: `ocr_check`, because every check commits in the guarded `Finish`
transaction of its attempt, direct or batch; `ocr_text`, which the banhmi import
and Vision OCR write; `run_ocr_selection` and every other workshop table.

Classification moves with OCR: the gate is shared, so the record that enables
OCR's writer also switches classification's Anthropic Create and Get captures to
version 2; [slice 4](ocr-check-replay-slices.md#slices) owns that writer. OpenAI
classification submissions share `submission` and are guarded too: a stale
binary cannot change them, while their evidence keeps its own format.

The guard fences stale code; it is not access control. The table owner can
disable a trigger and a role with the `SET` privilege can choose replica mode.
The catalog check below catches a persistent change, not a session that makes
one itself. A later change of writer semantics needs a new contract name and
baseline, a migration that widens the gate's `format_version` and its insert
rule, and a new setting value, as
[missing advertisements](release-contracts.md#missing-advertisements-and-rollback)
requires a new baseline for host contracts.

## Store roots and markers

One resolver in `batchapi`, owned by slice 2, serves the guard and the record
command. It requires `CORPUS_OCR_STORE`, `CORPUS_SUBMISSIONS_DIR` and
`CORPUS_CHECKPOINT_DIR` as absolute paths, reads `CORPUS_ARTIFACTS` with its
`config` default, and resolves symlinks. The submissions root keeps
classification's existing rule, outside the checkpoint and artifact trees, and
replaces `submissionDirectory` in `cli/classify_run.go`. The two roots must be
disjoint, neither equal nor nested, or the resolver refuses `guard_missing`.

Each root holds one marker, `batch-response-contract.json`, whose bytes are
exactly
`{"baseline_sequence":<reader_baseline_sequence>,"contract":"batch_response_v2"}`
and a newline, at most 1 KiB. Read and write it with the retained
authorization's file checks: opened without following symlinks, a regular file
with one link, owned by the account, mode 0600, no ACL for another account,
directly inside the resolved root. The record command writes a private temporary
file, syncs it, links it into place without replacement and syncs the directory;
on `EEXIST` it accepts only an existing marker that passes those checks with the
exact bytes, and refuses `marker_invalid` otherwise. A marker is never removed.
The ACL check exists only on macOS, so on another system no marker passes it and
a guarded command refuses once any marker exists. Slice 4 makes classification's
`readStore` admit this regular file at the top of the submissions root.

## Invocation guard

One opener in `batchapi` serves every command that writes a guarded table:
`corpus ocr check` in every mode and every classification command built on
`openSubmissionRunner`. Before its first read of batch state it:

1. checks the catalog: the thirteen triggers on the named `public` tables exist
   with `tgenabled = 'O'` and call the named functions, `pg_db_role_setting`
   holds no default for the setting, the setting is unset outside a transaction,
   which also catches `postgresql.conf`, `ALTER SYSTEM`, `PGOPTIONS` and
   connection parameters, and `session_replication_role` is `origin`, since
   replica mode skips ordinary triggers
   ([client defaults](https://www.postgresql.org/docs/18/runtime-config-client.html));
   any gap refuses `guard_missing`;
2. resolves both roots and reads both markers without creating anything: only
   `ENOENT` for a root or a marker means absent, and any other error refuses
   `marker_invalid`. With an empty gate any marker entry, valid or not, refuses
   `gate_missing`. With a gate, an absent marker refuses `marker_missing` and
   one that fails the checks or names another baseline refuses `marker_invalid`;
3. opens a dedicated direct connection, outside the pool, and takes
   `pg_try_advisory_lock_shared(-8039503068947233327)` on it, the first 8 bytes
   of SHA-256 of `trachuan/batch-response/invocation` as a big-endian integer,
   distinct from classification's ledger key 861785302 and from every OCR check
   key; a failure refuses `workshop_busy`;
4. selects the contract once: version 2 with a gate, the old format without.

Dry runs and read-only listings do steps 1, 2 and 4 and take no lock; the
opener's caller says which mode it runs. Read-only mode permits token counting
and refuses every other provider call and every write transaction with
`read_only`. The opener returns a close function that closes the lock
connection; callers run it before closing their pool. The lock connection never
reconnects. Before each provider call other than token counting and inside each
opener transaction, a round trip on that exact connection with an unchanged
backend process id proves the session and its lock are alive; a failure refuses
`lock_lost`. A mutex serializes those round trips, since concurrent workers of
one command share the connection. Classification's `providerError` and OCR's
`safeError` pass `lock_lost` and `read_only` through unchanged. That bounds a
dead session to one in-flight call, whose capture keeps the format the run
selected and so matches its own submission.

Each guarded write then runs in an explicit transaction that starts with the
opener: it takes the same SHARE lock, refuses `guard_missing` if the setting is
already set, reads the gate, refuses `gate_changed` when the gate differs from
the selection, and sets the setting when the selection is version 2. No
transaction spans a provider call, so the long Create and Get requests run
outside any transaction while the invocation lock still excludes the record
command. Today classification's `PGRepository.Save` outside admission and OCR's
`Submitted`, `Uncertain` and `Abandon` write in autocommit; each becomes an
explicit transaction. Classification keeps releasing its ledger lock during
polls; the invocation lock, not that lock or the intent-store lock, excludes the
record command, so `classify/store_lock.go` and `classify/screen.go` do not
change.

The markers close the restore window. The classification marker survives any
checkpoint restore, and the OCR marker survives unless the OCR root is restored
with the checkpoint, so a database restored from before the gate leaves at least
one marker, and every guarded command refuses until the record command restores
the gate. If both markers are gone, the classification store was lost and the
OCR root predates the gate, so no version-2 record remains for an old-format
write to mix with. The guard does not read the retained directory: it is per OS
account and would block every fresh workshop, including test databases.

## Threats

- Rolled-back host: not applicable, because no host process reads or writes this
  data ([host floor](batch-response-enabling.md#host-floor)).
- Forged authorization: Cosign under the tag release identity, the offline
  managed root, the bundle hash and strict parsing refuse it.
- Stale authorization: a release without the entry refuses; baselines must match
  retained copies, markers and the gate; the contract has no disable.
- Database restored from before the gate: markers make every bridge-or-later
  command refuse until the record command restores the gate, and an older
  classification binary refuses the unknown marker file in its store. An older
  `corpus ocr check` reads no marker and passes the empty gate; rollout step 2,
  which removes older binaries, and running the record command right after
  `corpus migrate` cover it.
- Binary older than the bridge: it never sets the setting, so its first guarded
  write after enabling refuses; classification readers refuse version-2
  envelopes; a running OCR check holds `check.lock`, which the record command
  requires. A classification run between polls holds nothing the record command
  can see; once the gate exists its next write refuses, and the next current run
  attaches a batch it created in that window from its historical Create capture,
  as [historical receipts](batch-submissions.md#response-captures) allow. Its
  free Get leaves an unversioned capture that
  [OCR replay keeps as historical](ocr-check-replay.md#historical-captures-and-loss).
- Mixed-version writer: one opener and one setting; the invocation lock and the
  gate lock serialize the switch; `gate_changed` stops a command whose selection
  became stale; a version-2 writer without a gate refuses.

## Rollout and compatibility

1. The bridge ships every [slice](ocr-check-replay-slices.md) with writers
   dormant; its migration creates the empty gate table and the guards. Binaries
   older than the bridge keep working, because an absent gate allows writes
   without the setting.
2. The operator rebuilds every MacBook `corpus` at the bridge or later, removes
   older binaries and pinned worktrees, and sets `CORPUS_CHECKPOINT_DIR` and
   both store roots for every guarded command. No release is needed for this
   step.
3. A reviewed commit adds `deploy/host/workshop-contracts.json` with the
   bridge's actual sequence as both floors, the name in `enable` and the test
   that pins them; its tag publishes the enabling release.
4. The operator fetches that release, builds `corpus` from its commit, stops
   every OCR check and classification command and runs the record command. The
   worker writes no guarded table and may keep running.

A checkpoint restore runs `corpus migrate`, then the record command, before any
other command. Nothing deployed today changes: no host code, host contract
selection, policy key or policy copy. The floor-setting release of the replay
rollout is not needed for this contract.
