# The owed start and the reopen record

Part of [ingress reopen](ingress-reopen.md). It owns the owed Caddy start, the
reopen intent record and the state table.

Clearing the deploy hold and starting Caddy are two steps, so a crash between
them leaves no hold and a stopped Caddy. `open_ingress` records the existing
owed Caddy start (`caddy-start-owed`, as
[barrier resume](ingress-recovery-cutover.md#barrier-resume) defines it) under
the holds lock for the current `legacy` election, and discharges it once the
edge probe verifies Caddy. An `enabled` election records nothing. After a
`verified` record, a discharge that fails leaves a warning and never closes the
verified Caddy; a failed `verified` write together with a failed discharge fails
the reopen (below). An interrupt propagates.

## The intent record

The owed record lives under `/run`, which a reboot empties, and has one format
with no provenance. So the updater marks its own reopen with an intent record:
one logical record kept in two copies, `/var/lib/trachuan-deploy/reopen-intent`
and `/run/trachuan-ingress/reopen-intent`. Each copy is reached only through
directory descriptors and must be a regular file, not a link, owned by the
trusted owner, mode `0600`, holding one line,
`updater reopen intent v1 <opening|verified> boot=<32 hex>` and LF, bound to the
boot identity only (`-` when unreadable at the time). A missing directory, or a
missing `/var/lib/trachuan-deploy` or `/run` component on the way to it, means
no copy there; an unsafe directory or file makes that copy `unsafe`. An unsafe
`/run/trachuan-ingress` therefore holds and stops the edges on every run until
it is fixed or the host reboots; the Caddy gate refuses a start then anyway.

A read merges the copies: any `unsafe` copy reads `unsafe`, else any `opening`
reads `opening`, else `verified`. When the copies in the winning state name
different boots, the boot reads `-`, which is never this boot. A write replaces
the file atomically through the directory descriptor and fsyncs the directory.
It goes to `/var/lib/trachuan-deploy` first and, when that fails or is missing,
to `/run/trachuan-ingress`. A directory squatting on the record name is removed
through descriptors first, at most four levels deep; a deeper one makes that
copy `unsafe`, and the write or removal fails. The write then removes the other
copy and succeeds only when the merged read equals the state written (and, for
`verified`, this boot); otherwise it fails (`RecordContradicted` when no write
failed). A `verified` write with an unreadable boot identity fails before it
writes, so the reopen takes the failed-`verified`-write path below. Removing the
record tries both copies and, after trying both, fails with the first error.

Every writer and remover of the record holds the deploy lock: an updater run,
bootstrap and `hold clear deploy`. The holds lock that a write to `/run` also
takes only orders the creation and repair of the runtime directory. Bootstrap
removes any reopen record at step `finalize`, after verification and its last
closing step (`confirm` and the second `plan_state`), before it writes
`state.json`; a failure before then keeps the `opening` record, and a removal
that fails reports `finalize` with `reopen record unremovable` and keeps the
election and Caddy.

There are two states. `opening` is written before the owed start and the clear
and always means a reopen that was never verified, from this boot or an earlier
one, whatever the election is now: it is finished through the verified path
(hold first, which is acceptable because readiness was never proven). `verified`
is written after the edge probe and removed after the discharge. A `verified`
record from this boot means Caddy was verified here; from another boot, or with
an unreadable boot on either side, it proves nothing and is only removed, and
the owed start (the boot design's) proceeds. No file timestamp and no election
digest is compared anywhere.

## Failed writes and discharges

If the `verified` write fails (a full disk) after a verified Caddy start, the
reopen tries the discharge, and once more if it fails. When the discharge
succeeds it then removes the record, which needs no space, and logs a warning;
the next run does nothing and Caddy is not stopped. When the discharge still
fails, the reopen reports `failed` and keeps the record and the owed start, so
no bare start follows. After a `verified` write, a failed discharge only logs a
warning that names the kept owed start and record. A directory or a link at the
record's path is replaced or removed without following a link; a removal that
fails is reported (`holds`, exit 1) and never raised out of `edges_closed`. A
manual `elect-ingress` or `install-updater.sh` that changes the election in the
same boot leaves a record as it is, because it no longer depends on the
election. In `enabled` mode the legacy path does not apply: `edges_closed`
removes any record and sets no hold.

A failed reopen sets the hold and stops the edges. When the hold is then set, it
discharges the owed start and, only after that discharge succeeds, removes the
record, since a set hold is always reopened. When the hold could not be set, or
the discharge fails, both stay.

## The state table

`edges_closed` handles an unfinished reopen with the other closers, before the
backup check, so an unverified Caddy never serves through a backup. Every
combination of record, hold, owed start and Caddy activity has exactly one row;
`StateTableTest` runs all 40 of them, including a `verified` record from another
boot, and asserts which runs stop Caddy and its final state. The state of Caddy
never changes the action: a reopen issues its start whether or not Caddy runs.

| Record                         | Deploy hold | Owed start | The run does                                                                                         |
| ------------------------------ | ----------- | ---------- | ---------------------------------------------------------------------------------------------------- |
| none                           | no          | no         | Nothing; an operator stop is kept.                                                                   |
| none                           | no          | yes        | The boot start: one bare start, no probes; discharge; a failed start keeps the owed start.           |
| none                           | yes         | any        | The recovery reopen (below).                                                                         |
| `opening` (any boot) or unsafe | no          | any        | Set the hold, then the reopen: probes, start, verify, connector; a failed start is `failed`, exit 1. |
| `opening` (any boot) or unsafe | yes         | any        | The recovery reopen.                                                                                 |
| `verified` from this boot      | no          | any        | Discharge the owed start if it is there, remove the record, start nothing.                           |
| `verified` from this boot      | yes         | any        | The recovery reopen, which rewrites and removes the record.                                          |
| `verified` from another boot   | any         | any        | Remove the record, then the row for no record applies.                                               |

An unsafe record is wrong owner, mode or content, a link, a directory or an
error reading it. A remembered unsettled reopen skips the start; any skip
discharges the owed start only when the deploy hold exists, so a hold lost after
a failed reopen or a transient `unreadable` closure never strands a stopped
Caddy.

An operator stop includes the ones `client-address-log.sh` makes so that no
Caddy runs with the client-address proof configuration: after a failed restart
while Caddy is active or its state cannot be read, and when the proof snippet
cannot be removed. The script runs as `trachuan`, which cannot write a hold or a
reopen record, so it writes neither, says so and leaves the start to the
operator
([when enable or disable fails](../runbooks/client-address.md#when-enable-or-disable-fails)).
