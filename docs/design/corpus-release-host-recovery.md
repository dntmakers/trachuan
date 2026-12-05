# Corpus recovery on the host

Proposed. This note owns host execution of the
[signed law recovery instruction](corpus-release-recovery.md#explicit-recovery-authorization),
loss of database identity evidence and replacement of a blocked operation.
[Activation record](activation-record.md) owns ordinary steps and drop guards.
The invariant below applies to both kinds; the signed predecessor exception
applies only to law.

## Recovery invariant

A recovery step never requires evidence it cannot prove now. If any binding
needed to continue or finish is lost or changed, every protection the operation
touches becomes `unbound`: protected, never reusable and never automatically
deleted. Close the operation without reconstructing evidence or dropping a
database. Progress then requires a newer verified manifest restoring to a new
name. Protection clocks start at the confirmed event, never before it; a crash
may lengthen protection, never shorten it.

Implement this once in `Activation.unbind_and_close`. In one atomic host-record
write, protect the target, expected source, prior active entry and every planned
retirement; clear their reusable active/retired bindings and record `aborted`.
Then mark the operation's manifest failed and clear the operation, preserving
accepted sequences and floors. A crash repeats this closure idempotently. It
needs neither a dump, an old signature, a predecessor's current OID nor an auth
journal write. Publish the journal closure when auth becomes available; a stale
auth row cannot restore authority. Never retry the old operation after closure.

## Lost identity means protection without reuse

A signed dump hash identifies archive bytes, not the contents of a same-named
database. Name, owner, release row, catalog shape and smoke success cannot
recover a lost hash/OID binding. Apply the [invariant](#recovery-invariant) to
missing evidence rather than pairing an old digest with a new catalog OID.

Use activation-record version 2 with the existing fields plus
`unbound: ["corpus_vn_20990101_1"]`. Names are unique, sorted and valid for the
kind. They assert no OID, dump digest or retirement age and never expire. Remove
an unbound name only after owner-managed cleanup and a successful catalog read
prove that database absent; an owner or OID change cannot remove protection. No
adoption or retained reuse is permitted for an unbound name.

On missing or unreadable record, set `active:null`, `retired:[]` and
`operation:null`. Protect existing same-kind catalog names and names from
verified host manifests or tables as unbound. Table values add protection only.
Failed catalog/protection reads stop all cleanup, never produce an empty set.
Reconcile both kinds before a shared-owner sweep, including a disabled kind.
This also applies to first seeding. A lost operation cannot resume from auth.
Lost host state as a whole still needs
[bootstrap](pull-deployment-bootstrap.md#bootstrap).

Migrate a valid version 1 record only with no legacy operation open in either
kind, as [release order](#release-order-and-rollback) requires. Copy intact
OIDs, digests and retirement timestamps without refreshing them. State changes
with no matching recorded binding follow the invariant, as do OID or owner
changes. `Records.follow_state` must never repopulate bindings from name and
owner. New bindings come only from a completed verified restore or intact proven
reuse.

## Bound source and target

Verify and accept the signed manifest under ordinary sequence rules. Keep both
locks and all role, catalog, resource, recipe, restore, projection and smoke
checks. For law recovery, bind `operation.expected` to the signed
`recovery.expected_active_database` and require the pointer to match it. Only
the evaluated-predecessor equality may be waived.

Frameworks keeps its ordinary `previous` check. With no reusable host active
entry, `Activation.choose` requires only that `previous` name the actual
pointer, plus a free new target. Thus both kinds can restore to a fresh name
after the invariant closes an operation. The replacement's verified baseline
must name the actual serving release; never adopt an unbound database or add a
frameworks recovery envelope. Align signed production with an already signed
source before building its successor when necessary; that tag change alone
grants no adoption.

Choose `retained` only with an intact, unexpired digest/OID/owner binding.
Otherwise restore the signed dump to a name free after guarded cleanup. Never
reuse an unbound, serving, conflicting or protected target. Keep operation modes
`new` and `retained`. On resume, verify the stored manifest and all required
bindings; apply the invariant if they cannot be proved. Without a matching
operation, a pointer already at a recovery target cannot authorize adoption.
Ordinary adoption requires an intact binding and every existing read-only check.
A pointer changed outside the operation also follows the invariant; no auth row
or public response authorizes changing it back.

## Retirement identities and confirmed clocks

Version 2 adds `operation.retirements`, at most two distinct identity records
`{database,oid,dump_sha256}`, and `operation.retired_at`, initially null. OID
and digest are either an intact host binding matching the catalog, or both null
for a source never claimed to be bound. Before `swapping`, freeze identities for
the actual expected source and a different prior host active entry, excluding
the target. Do not freeze a time or fill a digest from auth or a manual
database.

Persist those identities with `swapping` before the pointer transaction. The
drop guard protects the expected source and all planned identities throughout
the open operation, regardless of expired prior retention or edited auth rows.
Recheck required bindings at each step under the
[invariant](#recovery-invariant).

The pointer transaction performs the compare-and-swap and writes its activated
journal row. It does not start retirement clocks. After commit is confirmed by
the command result, or by rechecking the target pointer and required bindings on
resume, write `operation.retired_at` once using the host confirmation time.
Persist that timestamp before publishing any retirement row. A lost commit
acknowledgment may delay confirmation and lengthen protection; it cannot reuse a
pre-swap timestamp. Do not derive confirmation time from an auth row.

Next, publish both retirement rows in one idempotent metadata transaction, using
the stored time and `retain_until = retired_at + seven days`. Introduce
`finish_retirements` separately from the pointer transaction's existing
activated-journal guard: that guard must not skip unfinished retirement
publication. Repeated publication writes the same values, never `now()`. In one
following atomic file write, `Record.activate` applies both retirements, adds a
deliberately unbound source to `unbound`, sets the new active binding and
records `activated`; only then settle state and clear the operation.

With active A, expired R serving and target T, both bound predecessors receive
seven days from confirmed swap. Editing auth cannot shorten host protection. The
open operation protects both through a pause longer than seven days before
commit. Loss of either predecessor binding, even with T intact and already
serving, invokes the invariant instead of leaving finish waiting forever. A
crash after the timestamp write reuses it; a crash before it confirms again.
Preserve integrity alerts until their normal expiry.

## Fetch before resuming a blocked operation

An old download, compatibility check, smoke test or resume cannot prevent
replacement discovery. On every phase with an open operation, `Corpus.run` first
fetches and verifies the newest channel manifest, or uses a previously verified
cached newer pending manifest. Bound fetches by the existing deadline. A
registry failure grants no supersession; old work may resume only with proven
evidence. Stop requests propagate. Missing required bytes or bindings invoke the
[invariant](#recovery-invariant), not an endless retry of old work.

Persist the verified pair before accepting its sequence. A replacement must be
strictly newer than the closed or open operation and pass normal acceptance,
compatibility, predecessor/source and target-protection checks under both locks.
Equal, older, failed or unverifiable manifests cannot cancel proven work. The
replacement does not need the old dump or old compatibility.

Use one `Corpus.supersede_pending` routine. The invariant takes precedence over
every row in this table; all bindings needed by a row must be provable now.

| Old state                                         | Pointer                              | Rule                                                                                                              |
| ------------------------------------------------- | ------------------------------------ | ----------------------------------------------------------------------------------------------------------------- |
| Any state with a required binding lost or changed | any                                  | Apply the invariant; only a newer verified fresh-name restore may proceed.                                        |
| Before `swapping`                                 | expected                             | Abort proven old work without resuming it, then start the verified replacement.                                   |
| `swapping`                                        | expected                             | Abandon the uncommitted retirement identities and close as above.                                                 |
| `swapping`                                        | target, all required bindings intact | Confirm swap, finish retirement metadata and settle state before replacement; no old dump or compatibility check. |
| `activated`                                       | target, all required bindings intact | Settle recorded state, then process replacement.                                                                  |

Closing proven work for supersession records `aborted`, marks its manifest
failed and clears the operation only after the replacement is durably pending.
Invariant closure does not wait for a replacement. An aborted operation never
re-enters download or validation. Preserve accepted sequence bindings and
floors; following stale state cannot repopulate an unbound active entry.
Discovery of newer manifests continues after either closure.

Cleanup is separate from closure and uses every OID, owner and both-kind drop
guard. It never drops a serving, retained or unbound database, an open source or
a planned retirement. Invariant closure grants no deletion right. A retained
abort never drops its target. A failed protection read stops cleanup. Verify
mode may discover and accept manifests, but neither closes nor starts an
operation; it reports that the invariant or supersession is required.

## Implementation and proof

Change these functions under `deploy/host/updater/` together:

- `deploy_activation_record.py`: version 2 validation, closed-record migration,
  confirmation timestamp, both retirements and unbound protection.
- `deploy_activation_reconcile.py`: remove reconstruction in `Records.rebuilt`,
  `described`, `active_entry` and `follow_state`; use the invariant in recovery
  and mismatch handling. Preserve unbound names and open-operation protections
  in `other_data`, `prune_entries` and `names`, even for a disabled kind.
- `deploy_corpus_activate.py`: one `Activation.unbind_and_close` for every
  evidence-loss path, bound target selection/adoption, identity-only planning,
  confirmation and `finish_retirements`. Both law and frameworks SQL writers
  publish the fixed confirmation time separately from pointer commit.
- `deploy_run.py:Updater.images` and `verified`: verify the candidate bundle and
  run the closed-legacy-operation preflight before `state.accept` for a version
  2 writer. Recheck the gate before record migration. A deferred writer must
  still allow the existing legacy corpus phases to run, rather than return early
  from the whole updater.
- `deploy_corpus.py`: discover before resume in `Corpus.run`; implement
  `supersede_pending` without old resume. `Corpus.load`, finish and state
  settlement use the invariant rather than wait on missing bindings. Split files
  by concern to keep the code length limit.

Use synthetic 2099 releases for both kinds in unit and PostgreSQL proofs:

- Lose a record after same-name/same-owner OID change and after retention
  expiry. No reuse, time refresh or drop is allowed, even after auth edits and
  when the other kind is disabled. Failed reads must never yield empty
  protection.
- Pause more than seven days after `swapping` and before commit. Both source
  clocks start at confirmed swap, remain protected for seven days afterward and
  survive auth edits and prune. Crash before/after confirmation and each
  metadata write; repeat finish without shortening or restarting a stored clock.
- Keep target intact after commit, then remove a predecessor or change its OID.
  Every touched protection becomes unbound; the operation closes without waiting
  for that predecessor, grants no drop/adoption, and a newer fresh restore
  works.
- Supersede with old local/object dumps missing or old recipes incompatible.
  Exercise every decision-table row, signature loss, source/target OID changes,
  failed discovery, wrong baseline, older sequence and closure crashes. No old
  operation may restart after invariant closure.
- Reject version 2 writer acceptance with a legacy operation open in either
  kind, including a disabled kind. Finish or reverse it with the version 1 path,
  then prove closed-record migration and a fresh ordinary successor for law and
  frameworks. Exercise `Activation.choose` with the actual pointer as `previous`
  and no reusable active entry; no frameworks envelope or unbound adoption.

## Release order and rollback

First ship compatibility code reading versions 1 and 2, still writing version 1,
and supporting replacement discovery and the cutover preflight. Before the
version 2 writer release is accepted, require both kinds' legacy operations
closed and their pointer/state/catalog bindings reconciled. Finish or reverse
open work through the existing version 1 recovery before retrying cutover. Defer
image acceptance without skipping those legacy phases. Do not disable a kind
until its operation is closed; an already disabled kind needs its prior
configuration to finish or reverse before cutover. Never translate an open
legacy operation into a version 2 abort, retirement plan or adoption. An
unavailable read or unresolved operation refuses the writer and leaves the
version 1 updater available; it cannot leave a partly migrated frameworks
operation. Check again under the locks before migrating.

Map both policy readers and both kinds' complete v2 paths to
`activation_record_v2` in the
[shared registry](release-contracts.md#contract-registry). The policy-reader
slice accepts optional `activation_record_version`, with an in-memory legacy
default 1, without publishing it. After the confirmed floor, the enabling target
explicitly selects that contract and publishes `activation_record_version:2` in
both byte-identical policy copies. Missing or contradictory version input on
that target refuses cutover.

The writer checks the shared selection and closed-operation gate before changing
either record. Migrate both records idempotently before any new phase starts;
interrupted migration permits no new operation until both are v2. With a durable
v2 receipt, an eligible retained bridge's omitted policy field cannot downgrade
records: its dormant v2 writer preserves the selected version. Ordinary corpus
settlement, reconciliation and bootstrap use that same selection, never the
policy default. Enable signed recovery publication only after these gates,
matching manifest readers and proofs. Keep role-map cutover rules unchanged.

Rollback may reach only compatible code honoring version 2, the invariant and
confirmation clocks. Never downgrade or discard records. Disable new recovery
requests to stop rollout; resolve blocked work through verified replacement, not
state edits or unguarded cleanup. Extend the host proof and restore runbooks.
