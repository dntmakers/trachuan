# Ingress recovery enablement claim

This note owns the durable claim that lets the first `ingress_recovery_v1`
initialization own the one deploy-hold that enablement step 1 itself set, step
1's write order and what happens to that hold when the enabler fails.
[Election](ingress-recovery-election.md#durable-capability-election) owns the
barrier steps;
[committed authority](ingress-recovery-authority.md#enablement-owned-first-initialization)
owns the exception this claim feeds; [cutover](ingress-recovery-cutover.md)
lists crash outcomes.

## Claim record and witnesses

`EnableClaim={version:1,nonce:H,manifest:H,marker:Pin,canonical:Pin}` is root
`0600`, at most 4096 bytes, at
`/var/lib/trachuan-deploy/ingress-enable-claim.json`, with safe ancestors,
atomic replacement and file/parent sync, decoded with the
[wire rules](ingress-recovery-wire.md#encoding-and-primitive-types). `nonce` is
fresh random; `manifest` is the enabler candidate hash that step 2 also binds.
Each `Pin` names a fresh random pin file under
`/srv/trachuan/state/.deploy-hold-ownership/` holding `held\n`, root `0644`.

The live `holds/deploy-hold` and `/srv/trachuan/state/deploy-hold` are hard
links of those two pins, the same witness model as wire `Pin`. For the rollback
and void decisions a claim is valid while every live deploy-hold path that
exists opens, through validated descriptors, as the same device and inode as its
pin, with exactly `held\n` and `st_nlink` exactly 2, and at least one of them
exists; this covers the canonical-only 1d cut. Only consumption by the
[enablement close](ingress-recovery-authority.md#enablement-owned-first-initialization)
requires both paths. While a pin lives, its inode cannot be freed and reused by
another writer. Anything unreadable, malformed or mismatched is no claim: the
hold is unowned.

Pin-store garbage collection skips the two claimed pins only while a valid claim
exists and no ledger exists. In every exit the deciding run removes them under
the holds lock: consumption keeps them as ledger pins; a void or stale claim
unlinks the claim file and syncs its parent, then unlinks both pin entries and
syncs the pin directory, so a live path still linked to a pin becomes an
ordinary unowned hold with `st_nlink` 1; a claimed hold cleared on rollback
removes the live links, then the claim, then the pins. No exit unlinks a pin
that the ledger on disk references, pending or committed: after a crash between
publishing the enablement close and deleting the claim, the claim file goes and
the pins stay as ledger pins. The store reads the claim and the ledger itself
for these decisions; it takes neither from a caller's flag.

Removing a claimed hold opens the live entry with no-follow, compares it with
the held pin's descriptor, renames only that claimed inode aside into the
private pin directory, re-checks it and unlinks it; a foreign entry is never
renamed. Store facts:

- Every writer of `holds/` and of the canonical hold takes the holds lock.
- The aside name lives in the pin directory, never under `holds/`.
- The sweep removes an aside whose inode matches a pin entry or the live name,
  regardless of the claim; a non-regular aside fails closed.
- `holds/`, `/srv/trachuan/state/` and the pin directory are on one filesystem,
  checked when the store is constructed.
- Resume returns "kept" for an inert claim outside the legacy state.
- The caller passes the projection from the validated election source and never
  passes "absent" for a projection lost after step 2.

Accepted limitation: between the descriptor check and the rename, a root writer
that breaks the lock rule could swap a foreign entry into `holds/`. It is moved
aside, found foreign, and linked back at once with no-replace; for those two
system calls the gate sees no marker, and a crash there leaves it aside until
the next sweep links it back. Every writer in `ingress-hold.py` and the updater
takes the lock, so only an out-of-contract writer can reach this window.

Two store rules bound every exit. The witness exits (resume, rollback, void) act
only in the legacy state: the
[plain legacy state](ingress-recovery-rollout.md#stale-marker-rule) and no open
journal; pre-barrier startup checks the record first. Outside it the store voids
only a stale claim, whose `manifest` equals neither
`CapabilitySelection.manifest` nor the open journal's `target`; any other claim
is inert there (the exception needs no ledger) until consumption or replay
deletes it, except that whenever a decoded committed ledger or a non-enablement
pending ledger exists, the store deletes any claim and every claim pin not in
that ledger's `live_refs`; pins the ledger references stay. A transient error
reading the ledger or the claim (`io`, `denied`, lock not held) aborts the run
with nothing changed. A permanently unreadable ledger (`corrupt`, `oversize`,
`unsafe`) removes the claim file and keeps every pin as evidence for the
[corrupt-ledger repair](ingress-recovery-bootstrap.md#closed-recovery-of-a-corrupt-ledger).

## Enablement attempt record

`EnableAttempt={version:1,manifest:H,selection:H}` is root `0600`, at most 4096
bytes, at `/var/lib/trachuan-deploy/ingress-enable-attempt.json`, written and
synced (file and parent) by election step 2 before the `blocked` projection, and
deleted only after step 4 commits the `enabled` projection. It is the durable
trace that history is no longer never-enabled between step 2 and the covering
receipt, whether or not step 1 wrote a claim.

The record is checked first, before any legacy-state decision, in
`ingress-support`, bootstrap and pre-barrier startup. Those readers take the
receipt fact from a plain validated read of `contracts.json` (absent means no
contract enabled), not from `Contracts.for_run`. "Covering" below means the
receipt digest equals `record.selection`; "never-enabled" means the receipt does
not enable `ingress_recovery_v1`. An unreadable or malformed record counts as no
valid record, except that it still blocks a legacy seed while the projection is
absent. `ingress-support` never rewrites an existing `blocked` projection's
`manifest`. An unreadable or absent record beside a `legacy` projection whose
receipt enables v1 writes nothing and exits nonzero until bootstrap.
`elect-ingress` keeps using `Contracts.for_run` while startup and
`ingress-support` use the plain read; they can disagree only toward closed.

| State                                                                                                     | `ingress-support` and the next run                                                                                                                                                  |
| --------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Valid record, projection `legacy`, receipt never-enabled (crash before the `blocked` write)               | Delete the record; the enablement starts again from step 1                                                                                                                          |
| Valid record, projection `legacy`, receipt enables v1                                                     | The legacy projection is stale: rebuild `blocked` from the record when covering, else the mismatch row                                                                              |
| Valid record, projection `blocked` with the same `manifest`                                               | Barrier resume as usual                                                                                                                                                             |
| Valid record, projection `blocked` with another `manifest`                                                | Barrier resume refuses with a fixed failure; bootstrap with covering `--contracts` repairs                                                                                          |
| Valid record, projection absent, `state.json` present, receipt covering or never-enabled                  | Rebuild `blocked` (record `manifest` and `selection`, the installed helper and updater digests as they are, floor from `state.json`); never seed `legacy`; barrier resume continues |
| Valid record, projection absent, `state.json` absent                                                      | Write nothing, exit nonzero, never seed `legacy`; bootstrap repairs                                                                                                                 |
| The mismatch row: valid record, projection absent or `legacy`, receipt neither covering nor never-enabled | Write nothing, exit nonzero; bootstrap with covering `--contracts` repairs                                                                                                          |
| Valid record, projection `enabled` (crash after step 4)                                                   | Delete the record                                                                                                                                                                   |
| Unreadable or malformed record, projection absent                                                         | Write nothing, exit nonzero, never seed `legacy`; the operator path is `trachuan-deploy bootstrap` with covering `--contracts`                                                      |
| Unreadable or malformed record, projection `enabled`                                                      | Delete it                                                                                                                                                                           |
| Unreadable or malformed record, projection `legacy`, receipt never-enabled                                | Delete it; the legacy state then holds and the claimed-hold rollback is reachable                                                                                                   |
| Unreadable or malformed record, projection `blocked`                                                      | Leave it; the commit-enabled step deletes whatever is at the path                                                                                                                   |
| No record, projection absent, receipt enables v1                                                          | Existing rule: write nothing and exit nonzero; bootstrap repairs                                                                                                                    |

A rebuilt `blocked` projection skips the retained-bundle byte check, because its
`manifest` is the not-yet-installed candidate and `blocked` only denies; the
check applies again when the barrier commits `enabled`. `store.prune` never
drops the manifest or bundle named by a present attempt record or a `blocked`
projection. Bootstrap treats a record as blocked history (it refuses a legacy
seed) and completes the barrier through the same commit-enabled step that
deletes the record.

## Step 1 write order

Under deploy/backup locks, then `/run/trachuan-holds.lock` for 1a to 1d:

1. **1a.** Check that neither deploy-hold path exists. If either does, write no
   claim: the hold is pre-existing and stays unowned/forbidden; continue at 1e.
2. **1b.** Create the pin directory (root `0700`, same filesystem) if absent;
   write and fsync both pin files and sync the directory. Pins never sit under
   `holds/`, so the connector gate, the server and `main`'s reconcile never see
   them.
3. **1c.** Write and fsync the claim naming both pins, then sync its parent.
4. **1d.** Publish the canonical as a no-replace hard link of its pin and sync
   its directory; then the marker the same way and sync `holds/`, the
   [canonical-first order](ingress-recovery-rollout.md#stale-marker-rule) of the
   legacy projection. A link never replaces an existing name.
5. **1e.** Release the short lock; stop Caddy; verify zero running Caddy
   container and PID.
6. **1f.** Revoke the election and permit. Step 2 follows.

Operator and restore holds are never read or written here.

## Next run after a step 1 crash

The claim, not the journal, tells "hold set by this enablement, step 1
incomplete" apart from "hold with no journal". Every step 1 cut is mode `legacy`
with no ledger and no open journal. At pre-barrier startup, under the same locks
and before `Updater.images`, the next run handles it as below, so a registry
outage or a later pre-step-1 failure cannot keep Caddy stopped. If the enabler
is still eligible, step 1 then runs fresh.

| Cut                                                                                                                    | Disk state                                | Legacy Caddy gate / connector gate | Next run                                                                                                                               |
| ---------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- | ---------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Before 1c                                                                                                              | Unclaimed pin files; no claim; no hold    | Unchanged                          | Remove the unclaimed pins                                                                                                              |
| After 1c, before 1d                                                                                                    | Claim; no hold at either path             | Unchanged                          | Claim without hold: delete claim and pins                                                                                              |
| 1d, canonical linked, marker not                                                                                       | Valid claim; canonical is its pin         | 75 at the next start / not held    | Legacy claimed-hold rollback on `state.active` (below)                                                                                 |
| 1d complete, or after 1e or 1f                                                                                         | Valid claim; both live paths are its pins | 75 / 75                            | Legacy claimed-hold rollback on `state.active`                                                                                         |
| A live deploy-hold path that is not its pin's inode                                                                    | Claim void                                | Per that foreign hold              | Delete the claim and both pins; the live entries stay as an unowned hold                                                               |
| Hold present, no valid matching claim                                                                                  | Hold with no journal (`main`'s meaning)   | 75 / per markers                   | Unowned: enablement continues and never clears it; the legacy [readiness rule](admin-portal-secrets.md#who-reopens-ingress) reopens it |
| Outside the legacy state, claim whose manifest is neither `CapabilitySelection.manifest` nor the open journal's target | Stale claim                               | Unchanged                          | Void, handled as above; any hold stays unowned                                                                                         |

Reconcile never mirrors or recreates a live entry that is a valid claim pin, so
the canonical-only cut stays a claimed hold until the rollback removes it.

A crash before 1e leaves legacy Caddy running exactly as before enablement; a
crash from 1e on leaves it stopped under the hold (75).

## Forward progress and enabler failure

From barrier step 3b the enabler's journal stays at `journal.step: preparing`
([preparation](release-contracts.md#preparation-before-installation)). Step 5,
the enablement close, commits right after 4b and before any `preparing`
model-staging work, so a crash at 3b, 4a or 4b resumes the same candidate, never
enters `Activator.recover` and never voids the claim. The journal advances to
`install` only after that close. Under
[Rule B](ingress-recovery-election.md#durable-capability-election) no
deterministic refusal exists while `blocked`.

When the enabler fails, the claim's pins decide whose hold step 1 left. Rollback
that restores `journal.previous` without running `install.sh` (its
`installed_bundle` still matches) runs `ingress-support` and `elect-ingress`
itself, rebinding `CapabilitySelection.manifest` to `journal.previous`. It runs
them only after the journal is `recovering`: while it is `started`,
`ingress-support` binds `journal.target`
([install-time binding](ingress-recovery-rollout.md#install-time-commands)),
whose updater bytes are not installed, and would fail.

| Projection when it fails                        | Claimed hold (valid claim)                                                                                                                                                                                                                                                                                                                                                                                                                       | Unclaimed or pre-existing hold                                                                                    |
| ----------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------- |
| `legacy` (failed before step 2)                 | Legacy claimed-hold rollback: clear the claimed hold per the witness exit, call `elect-ingress`, start `trachuan-caddy.service` and run the edge probe; on failure re-hold. As `main`'s `recover` clears its own activation hold.                                                                                                                                                                                                                | Never cleared by the enabler; the legacy [readiness rule](admin-portal-secrets.md#who-reopens-ingress) reopens it |
| `blocked`                                       | Only I/O failure or crash is possible; barrier resume continues the same candidate                                                                                                                                                                                                                                                                                                                                                               | Same                                                                                                              |
| `enabled`, no ledger (failure between 4a and 5) | Recovery case of the [exception](ingress-recovery-authority.md#enablement-owned-first-initialization): commit the enablement close first, consuming the claim; then a `transfer(route: "recovery")` marks the target failed and moves the journal to `recovering`; then run `ingress-support` and `elect-ingress` to rebind to `journal.previous`; close the journal on `journal.previous`; reopen it through full v1 verification and admission | Unowned/forbidden first initialization; operator acts                                                             |
| `enabled`, ledger exists (close committed)      | Activation-owned hold; ordinary journal-bound rollback under its committed policy, with `ingress-support` and `elect-ingress` when `install.sh` does not run                                                                                                                                                                                                                                                                                     | Unchanged ownership rules                                                                                         |

## Consumption

The first v1 initialization consumes the claim once, through the
[named exception](ingress-recovery-authority.md#enablement-owned-first-initialization).
Its WAL is `close` with detail `{cause:"enablement",claim:H}` naming the claim's
nonce, with owner and release fixed by the exception from deploy-mode; its held
witnesses are exactly the claim's two `Pin`s, and it deletes the claim file as
its last effect before commit. Replay after that deletion matches the committed
WAL detail, never a new claim. A claim found while a ledger exists grants
nothing and follows the store rules above.

When 1a found a pre-existing deploy-hold, or the claim is void, the ledger
initializes under the ordinary forbidden frontier as unowned, and Caddy stays
closed until operator
[phase one, takeover and resume](ingress-recovery-bootstrap.md#explicit-verified-takeover-and-phase-two).
