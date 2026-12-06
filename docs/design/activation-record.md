# Activation record

The server can write every table in `auth`
([the updater and `auth`](corpus-release-activation.md#the-updater-and-auth)),
so the host keeps its own account of what it activated and what it is doing.
Commands are built from this record and the manifest verified on the host, never
from a table row.

## The file

One file per kind, `/var/lib/trachuan-deploy/<kind>-activation.json`, beside
`state.json` and root-only like it, written atomically as canonical JSON. It is
a separate file because older updaters refuse unknown keys in `state.json`,
which stays the authority for each manifest's status. An open
[paired activation](paired-activation-recovery.md#durable-record) additionally
records both kinds in the image journal; the pair coordinator owns their record
recovery and settlement until the pair is terminal. New record versions, fields
and seeding writers follow
[contract rollout](release-floor.md#contract-rollout); a bridge may read the new
shape but must not create it before its writer gate.

```json
{
  "version": 1,
  "active": {
    "database": "corpus_vn_20261118_1",
    "oid": 41001,
    "manifest_hash": "<64 hex>",
    "dump_sha256": "<64 hex>"
  },
  "retired": [
    {
      "database": "corpus_vn_20261114_1",
      "oid": 39000,
      "dump_sha256": "<64 hex>",
      "retired_at": "2026-11-18T01:00:00Z"
    }
  ],
  "operation": {
    "id": "<32 hex>",
    "mode": "new",
    "database": "corpus_vn_20261120_1",
    "manifest_hash": "<64 hex>",
    "dump_sha256": "<64 hex>",
    "expected": "corpus_vn_20261118_1",
    "oid": null,
    "step": "started"
  },
  "alerts": { "pointer_changed": "2026-11-18T01:05:00Z" }
}
```

`active` and `operation` may be null. `step` is one of `started`, `creating`,
`created`, `restoring`, `restored`, `validated`, `checked`, `swapping`,
`activated` and `aborted`. The file is unreadable when it fails to parse, has
another version or key set, or holds a value of the wrong type or a database
name invalid for the kind. It replaces the `<kind>-targets/` files, which the
updater deletes.

The proposed [host recovery contract](corpus-release-host-recovery.md) adds
version 2 with unbound-name protection, retirement identities and confirmed
clocks. Its invariant, migration and release-floor gates supersede the
reconstruction and recovery rules below where stated.

The order for each change is: record, then tables, then `state.json`. The step
moves in the record before the matching table write, and `swapping` is written
before the pointer transaction. `swapping` has no journal row, because older
updaters refuse unknown steps; its table write is the `activated` row.

## Reconciling

At the start of each phase, under the run's `/run/trachuan-deploy.lock` and
before it takes the `activation` lock, the updater brings the file into line
with `state.json` and the catalog, read from database `postgres`. These reads
cannot be forged by the server, and reconciling writes only the file, so an
alert raised later in the run is recorded even when the `activation` lock is
unavailable.

1. Under the proposed
   [identity-loss rule](corpus-release-host-recovery.md#lost-identity-means-protection-without-reuse),
   a missing or unreadable file creates protection without reuse. Never pair the
   current catalog OID with an old manifest digest or refresh retention while
   rebuilding. Existing names become unbound; activation uses a fresh name.
2. When `state.json` names another active manifest, because an older updater
   activated one during a rollback, preserve intact existing bindings only. A
   name with no matching recorded OID/digest becomes unbound, not a rebuilt
   active entry. This rule does not apply while the operation is at `activated`,
   when the file is one write ahead of `state.json`.
3. An operation whose manifest is no longer pending is closed and never resumed.
4. A `retired` entry is removed when it is the file's `active`, or the database
   is proven absent. OID or owner disagreement invalidates reuse and preserves
   the existing name as unbound. An intact expired entry stays for guarded
   prune.
5. An `active` whose database is gone, has another OID or is not owned by
   `activator` becomes null, with an alarm. Preserve an existing name as
   unbound; the replacement uses a fresh release name rather than re-signing to
   invent identity evidence. `active` stays null until a verified restore or
   reuse of an intact matching binding sets it.

New retirement times come from the proposed
[confirmed-event rule](corpus-release-host-recovery.md#retirement-identities-and-confirmed-clocks).
In `verify` mode the updater reconciles the file and raises [alerts](#alerts)
but starts, resumes, adopts and finishes nothing. Reconcile both kinds before
any drop; a missing file for the other kind never means empty protection. The
missing file is replaced for the decision by the catalog: every database whose
name follows the other kind's rule, whatever its owner, is protected as an
unbound name. Nothing is written and no manifest is consulted, so the decision
never waits on the other kind's phase.

Losing all of `/var/lib/trachuan-deploy` is the
[lost-state case](pull-deployment-bootstrap.md#bootstrap): nothing changes until
bootstrap.

## Mode

`retained` needs a `retired` entry younger than seven days with the manifest's
database and dump digest, and that OID in the catalog; the operation starts with
that OID. Otherwise the operation is `new`. It requires `previous` to equal the
pointer and, when `active` exists, `active` too, and it needs a target that is
neither `active` nor in `retired`. When these do not hold the phase waits and
spends nothing, because a forged pointer can cause them. A `retired` entry for
the manifest's database with another dump digest is host data, so the manifest
is refused and failed. A rollback to a database with no entry, such as one
restored by hand, cannot use ordinary retained activation. The proposed
[signed recovery path](corpus-release-recovery.md#host-transition) changes only
the predecessor check and keeps these protection rules. It also owns the
retirement of both the actual pointer and a different prior host active entry.
Only the newest accepted manifest starts an operation.

## Recovery

The target is _as recorded_ when it exists with the recorded OID, or when no OID
is recorded yet, since a `new` operation records it after creating the database
and re-creates whatever it finds before that. A row with an operation applies
while its manifest is pending; the `none` rows apply to the newest pending
manifest. The proposed
[recovery invariant](corpus-release-host-recovery.md#recovery-invariant) takes
precedence over this table whenever any required binding cannot be proved now:

| Step              | Target             | Pointer        | What the updater does                                          |
| ----------------- | ------------------ | -------------- | -------------------------------------------------------------- |
| before `swapping` | as recorded        | not the target | resumes from the step                                          |
| before `swapping` | missing, other OID | any            | applies the recovery invariant                                 |
| before `swapping` | any                | the target     | adopts, below                                                  |
| `swapping`        | as recorded        | the target     | finishes                                                       |
| `swapping`        | as recorded        | `expected`     | runs the swap again, then finishes                             |
| `swapping`        | missing, other OID | any            | applies the recovery invariant                                 |
| `swapping`        | any                | anything else  | applies the recovery invariant                                 |
| `aborted`         | any                | any            | drops its target if allowed, marks the manifest failed, closes |
| `activated`       | any                | any            | settles `state.json`, closes                                   |
| none              | any                | not the target | starts a new operation                                         |
| none              | any                | the target     | adopts, below                                                  |

A lost record therefore needs a fresh restore name under the proposed identity
rule. No row re-creates a database the pointer names, adopts an unbound target
or spends the manifest on what a table says.

**Finishing** is one idempotent routine. The proposed
[retirement protocol](corpus-release-host-recovery.md#retirement-identities-and-confirmed-clocks)
freezes identities before swap, confirms commit and stores the retirement time
once, publishes both retirement rows, then updates the host active record and
state. Repeated metadata publication keeps the confirmed timestamp. Required
binding loss at any step follows the invariant, even after commit; finish must
not wait for a missing predecessor or manufacture its OID.

**Adopting** covers a pointer that reached the target without completed state,
including a re-signed active release or a forgery. The database must have an
intact host OID/digest binding, exist with that OID, belong to `activator`, and
pass the release row, catalog and smoke checks, all read-only. It is recorded as
a `retained` operation and then finishes. An unbound name cannot be adopted;
binding loss during an open operation invokes the recovery invariant. Read-only
checks cannot recreate lost identity evidence.

**Leaving a wait.** Compatibility or resource waits with intact evidence can
resume. The proposed
[verified replacement path](corpus-release-host-recovery.md#fetch-before-resuming-a-blocked-operation)
fetches before resume, so a missing dump or compatibility wait cannot prevent a
newer authorization from replacing blocked work. Its state table uses the
recovery invariant before any finish or supersession decision. Every drop guard
still applies. A manual swap to an adoptable pipeline release can settle through
ordinary re-signing; an unbound database needs a fresh-name successor. Use the
proposed [explicit law recovery](corpus-release-recovery.md) when the
predecessor exception is needed; frameworks keeps its ordinary predecessor rule.

## Drops

A database is dropped only when all of these hold:

- every read below succeeded;
- it is not the host's active database or in `retired`, for either kind, whether
  or not the policy has a `frameworks` block, except that prune may drop an
  entry older than seven days;
- it is not an unbound name, the source of an open operation or a name in its
  frozen retirement plan;
- it is not the pointer's database or otherwise protected by the tables;
- it is not the target of an open operation, except that an operation may drop
  its own target to re-create it or after aborting.

The leftover sweep applies this to `activator`-owned databases, whatever their
names. Prune handles only `retired` entries older than seven days, and drops a
database only when its OID and `activator` ownership still match, so no
`postgres` session takes part and a forged row cannot hand it a database. An
entry whose database is gone is just finished; one with another OID or owner
becomes unbound without a drop. Prune keeps no operation: it journals `pruning`,
drops the database, deletes the table row, journals `pruned` and removes the
entry last, so repeating it after a crash is harmless. A database retired with
no host entry is left to the owner.

## Alerts

A wait here may be a compromise, so these do not use the 24-hour release-waiting
alarm. Each code is recorded in `alerts` with the time it was last seen and
stays in the kind's result file, as the list `integrity`, for 24 hours after
that, so a one-off event cannot be missed between runs.

| Code                    | Raised when                                                                                        |
| ----------------------- | -------------------------------------------------------------------------------------------------- |
| `pointer_changed`       | on any run the pointer differs from a non-null `active`, other than by a `swapping` operation      |
| `serving_database_gone` | the database `active` or the pointer's target names is missing or has another OID while it serves  |
| `active_cleared`        | reconciling rule 5 cleared `active`                                                                |
| `adoption_failed`       | a database failed an adoption check                                                                |
| `record_rebuilt`        | an unreadable file was rebuilt; seeding a missing file raises nothing                              |
| `journal_row_refused`   | a journal row failed its shape check, or `RETURNING` differed from the insert                      |
| `lock_unavailable`      | a role other than `activator` holds the `activation` lock, or `activator` cannot connect to `auth` |

A release table whose
[catalog shape](corpus-release-activation.md#the-updater-and-auth) changed
raises no code yet: an older updater refuses a record with an unknown code, so a
new code needs a [contract rollout](release-floor.md#contract-rollout). Until
then the run waits with a fixed cause and the ordinary release-waiting alarm.

The metrics timer publishes `release_integrity` with the `kind` dimension, 1
while the list is not empty. The OCI alarm `release_integrity[1m].max() > 0` is
critical, pends one minute and repeats every four hours. The Telegram watch has
signals `release_integrity` and `frameworks_integrity`, which fire on first
sight and carry only the codes. With the five-minute updater timer, both reach
the owner within about ten minutes. Ordinary waits, such as a recipe the server
does not support yet, keep the 24-hour alarm. After a rollback an older watch
discards state holding the new signals and starts fresh. The response is in the
[alarms runbook](../runbooks/alarms.md#release-integrity-alarm).

## The journal

`release_journal` is a published copy for operators and older updaters. The
updater appends the row for each step and any row the record is ahead of. An
open row with no matching operation is closed with `aborted`, by a table-only
statement, before any re-creation, because it would otherwise protect the
target. No row resumes, finishes or aborts an operation, names a database or
spends a manifest; an `activated` row that matches every field of this
operation's finish only lets a repeated finish skip its writes. An older updater
running after a rollback trusts the journal as it always did; the release floor
ends that window.

An operation open without identity evidence is closed without resuming it; its
existing target stays unbound and the release needs a fresh restore name under
the proposed recovery contract.
