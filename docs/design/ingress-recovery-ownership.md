# Owned ingress recovery

Proposed. One ledger owns hold identity, interrupted work and admission. Text,
release flags, terminal journals and absent paths never prove ownership. This
extends the [hold contract](admin-portal-host.md#hold-files-and-locks) and
[secret contract](admin-portal-secrets.md). The companion owns
[held bootstrap and operator repair](ingress-recovery-bootstrap.md); the
[proof matrix](ingress-recovery-proofs.md) owns acceptance. No production action
is authorized.

## Ledger and write-ahead effects

Keep canonical hold paths, root ownership and fixed `held\n`/`clearing\n`
markers. Preserve the selected legacy/version-2 secret format, not an invented
common shape. Write one authority at
`/var/lib/trachuan-deploy/deploy-hold-ownership.json`, root `0600`, closed
schema version 1, bounded to 16 KiB, safe ancestors, atomic replacement and
file/parent sync. No separate secret/bootstrap recovery records exist. The
[wire format](ingress-recovery-wire.md) owns closed field names, typed effects,
serialization and protected-reference membership.

The ledger contains generation/transaction nonces (256 random bits), owner kind,
phase, episode/attempt/stability state, release policy, verified evidence,
current hold transition and a complete bounded set of unresolved work roots.
Kinds are steady, activation, public-secret, contract-refusal, bootstrap and
unowned. Evidence binds manifest/bundle, effective receipt/floor, state/journal,
full selected secret identities and boot/invocation where relevant. No secret
values, emails, raw errors or arbitrary paths enter the ledger.

The [generation rule](ingress-recovery-authority.md#generation-rule) says which
events mint a new generation. Phases are `held`, `verified`, `clearing`,
`open-pending`, `opening`, `open` and `blocked`. One
`Holds.transition(event, expected)` reducer validates every event; entry points
cannot overwrite ledger/hold state independently. `open-pending` is a cleared
tombstone, never admission. An inline WAL transition binds exact
predecessor/successor, fixed effect order, before/after identities or digests
and immutable staged payloads. Stage/sync first, sync the ledger intent, apply
effects, then atomically commit the successor. A crash after an effect may
resume only its exact recorded before/after case.

Hold pins live under `/srv/trachuan/state/.deploy-hold-ownership/`, root `0700`,
on the marker/canonical filesystem. Pin old/new inodes before intent; check
device, inode, owner, mode and bytes. Hard links prevent inode reuse from
validating a replacement. Other staged files have fixed private names and their
existing target limits, including 16 MiB for state. They are immutable WAL data,
not independent authorities. Missing referenced data blocks release.

Take deploy lock, backup lock, then `/run/trachuan-holds.lock`. Emergency
closure takes only the short lock; no holder then acquires job locks. Under it
revoke runtime permits, compare ledger/pins, sync intent and change hold files.
No service command, probe or network work runs under it. Job locks serialize
external state/secret effects; recheck generation before committing their
result. Clear publishes its pinned `clearing` marker, removes only bound
canonical and marker objects, syncs directories, then commits the tombstone.
Absence is valid only within that proven transition.

## Failure identity and transitive obligations

Every new public failure/assertion invalidates the prior generation before
changing files. Resume only the exact transaction/transition and pinned allowed
objects. Root `trachuan-deploy hold` `set`/`clear`/`reconcile`, canonical
fallbacks, interrupted install, secret exceptions and activation/contract
handlers share this rule. Generic `set deploy` creates unowned authority;
explicit generic `clear` revokes old authority and cannot authorize startup.
Corrupt/unreadable metadata can close ingress but cannot clear/open or enable a
capability from unreadable history.

Observing an already recorded refusal is not a new assertion. Its fingerprint
binds fixed failure category, exact state/receipt presence or bytes, target,
floor/selection and relevant input identities. Own WAL before/after states are
recognized before ordinary contract checks. An unchanged fingerprint plus the
current takeover's exact generation/pins/evidence is a read-only ensure-closed
case: timer/failure code neither calls generic set nor invalidates that
takeover. A distinct failed attempt, changed independent evidence, unexpected
object or explicit new assertion supersedes it even if the message/kind is the
same.

Ownership and unresolved work are separate ledger fields. Every successor copies
the entire unresolved set, including roots inherited from all earlier owners,
not just its immediate predecessor. Repeated emergency supersession adds no work
root and cannot drop one. Immutable root manifests identify unresolved external
effects, staged payloads and exact pre/postconditions; they confer no hold-clear
permission. A superseded process performs no hold, clear, start or cleanup. Its
possibly completed in-flight effects remain obligations of the current owner.

Flatten inherited references into at most eight fixed-path work roots; no parent
chain or supersession log grows without bound. Each alias has at most one
unresolved mutation, except the two shapes
[alias ownership](ingress-recovery-discharge.md#one-unresolved-mutation-per-alias)
allows, so a journal transfer adds a `state` root only after the older one is
discharged; capacity exhaustion blocks new work while still allowing emergency
re-hold with the existing complete set. Discharge a root only when its
[accounting](ingress-recovery-discharge.md#accounting-for-a-retained-root)
holds. Commit discharge first.

Admission pins are bounded to current plus the in-progress replacement. Once the
successor is physically held, old admission work is conclusively closed and old
hold pins may retire; unresolved external work retains all its own payload refs.
GC under the short lock removes only safe unreferenced files after ledger sync.
Run it before allocation. Never delete a live root, payload, quarantine or
transition witness. Missing/corrupt references enter the companion's closed
operator repair path, not an installer deadlock or an invented empty work set.

## Journal-bound transfer

Automatic acquisition requires both deploy paths clear under the short lock and
no unresolved work or unsatisfied manual/unowned ledger blocker. Absence after
generic clear is not a new automatic acquisition grant. Legacy/canonical-only/
marker-only holds stay unowned, including a legacy `clearing` marker without its
ledger intent: close it rather than finish that clear. Secret reconciliation may
finish beneath them but receives no release capability.

Activation binds the immutable journal tuple: target, previous, baseline,
restart decision, authorization and receipt. For recovery/rollback validate the
retained signed target, original schema/baseline, floor/contracts and rollback
authorization where required. WAL-transfer binds old generation, old journal and
exact successor state/journal digests before either changes. Publish a fresh
owner continuously held; a crash resumes only those snapshots, never a newly
observed baseline.

A stopped activation may transfer to a verified accepted fix-forward target or
its permitted recovery/authorized rollback target. Preserve failed hashes,
consumed authorizations, all unresolved roots and unrelated holds. Its journal
blocks independent secret reopening, not its own repair. A target-changing
recovery, rollback or fix-forward keeps its effective release (automatic stays
automatic) and, with known history, starts a new episode, so it can reopen
unattended; every same-target transfer, including one from a stopped activation,
carries spent attempts and operator-only release policy
([event rules](ingress-recovery-authority.md#event-rules)). A terminal journal
clears only its bound generation; stale cleanup cannot mutate the successor.
Unowned legacy journals require the companion's explicit verified takeover.

## Current-boot startup gate

Caddy retains its canonical guard and a trusted bounded `ExecCondition` whose
argv and exit codes are in
[packaging](ingress-recovery-packaging.md#gate-only-helper). The bridge's
unconditional election fence requires durable trusted selection plus a matching
current-boot root election, even for legacy mode; empty `/run` chooses no mode.
Once enabled, it also requires the bound one-job permit below. The rootless gate
reads only safe root-owned projections, never private ledger or contract state.
Missing/corrupt selection, clearing/tombstone state and a prior-boot `open` deny
startup. Every re-hold revokes its runtime permit under the short lock before
changing generation/files.

After current-boot signed unit/config, selected consumers/secrets, journal,
receipt/floor and loopback checks, reserve an attempt durably before
clear/start. Clear only the bound hold, commit `opening`, and submit `StartUnit`
asynchronously with mode `fail`, so the request fails instead of changing an
already queued Caddy job
([systemd 252 D-Bus API](https://www.freedesktop.org/software/systemd/man/252/org.freedesktop.systemd1.html)).
The gate waits at most five seconds. Root then binds the returned job through
the [start job query](ingress-recovery-executor.md#caddy-start-job), validating
the waiting gate process and exact unit, and rechecks generation/evidence. It
does not predict InvocationID. Persist boot/attempt/invocation before issuing a
permit with a five-second maximum lifetime, bound to those identities and live
controller PID/start time. The gate checks its own PID/start, invocation/boot,
lifetime, controller, canonical absence and current projection. Rootless input
cannot create authority.

One coalesced request for that same manager job is the deliberately authorized
attempt and spends that reservation. Other/default.target/restart invocations
receive no ticket. Mismatch, timeout or vanished controller skips startup. An
unsolicited restart may wait for the next root run. See
[systemd 252 invocation lifetime](https://github.com/systemd/systemd/blob/v252/man/systemd.exec.xml#L3340-L3346).

After controlled startup, probe HTTPS, recheck all gates and WAL-commit `open`
with current serving evidence; revoke the consumed permit. Failure records a
fresh held generation with the complete work set and spent attempts, revokes
permission and stops edges without overwriting another owner. A crash may leave
the one authorized invocation running until recovery stops/rechecks it. No later
invocation or reboot inherits it. This retains controlled start plus post-start
edge proof/compensating stop, not packet exclusion until that probe. No firewall
or second admission lock is added.

## Steady open, reboot and retry budget

`open` is durable evidence of a completed admission, not permission for
arbitrary future starts. If the same boot/invocation is running and proofs
remain valid, observe health without starting or spending an attempt. Otherwise
distinguish a new boot, stopped/failed Caddy, an interrupted opening and changed
serving state.

In activate mode only, a timer finding previously admitted `open` with Caddy
stopped or boot changed may enter steady recovery: verify the signed recorded
current target and selected consumers/secret identities, state/journal,
receipt/floor, configuration and loopback; require no other canonical hold or
marker and no unresolved work. Under the short lock bind that exact prior
admission, revoke permits, acquire a fresh steady-owned held generation and
continue through verify/reserve/clear/ticket/edge. Never adopt a replacement or
unowned hold. Drift enters held repair or journal-bound transfer, not a ticket.
Verify mode never auto-reopens a completed/staged bootstrap or steady admission;
explicit `ingress resume` with fresh proofs is required. Its bootstrap/takeover
operator-only policy follows every successor, including new secret work or a
changed owner kind. A completed admission may enter automatic steady maintenance
only through the selected v1 explicit activate transfer with all steady proofs;
a raw mode-file value is not policy authority. Before v1 the legacy mode command
is unchanged. Other unfinished scoped secret work follows its release policy; it
cannot consume or replace bootstrap authority.

Permit at most three starts per unresolved episode. Save the increment before
any opening action; interruption after reservation spends it. No-op, forced
checks, handoff, early edge success or reboot before stability cannot reset it.
A successful edge probe records provisional `open`; end the episode only after
two healthy timer observations of the same boot/invocation at least five minutes
apart. A crash/flap before that carries the same episode/count. A later failure
or reboot after proven stability starts a new episode. Exhaustion persists
`blocked` with public failure. Conditional root
`ingress retry <nonce> --expect-generation <generation>` resets budget after
fresh checks, not release policy. Operator-only authority still requires
explicit resume.

## Secret identities and candidate consumption

Only currently rendered verified public consumers use public-secret recovery,
including promoted portal URL/email dependencies. Unconsumed portal/connector
work cannot close Caddy or acquire public ownership. Normal secret recovery
preserves scoped operator/private holds; restore/unrelated deploy holds and
unresolved public work block release. Connector requires every marker clear.
Steady/bootstrap reopening uses the stricter all-holds-clear rule.

Interpret identity through the selected
[secret-state contract](backups-encryption-runtime.md#reconciled-secret-state).
For a partition selected for v2, desired, fetched, pending, reconciled, WAL,
verification and provisioning bindings all use `(secret OCID, version)`. Check
returned `secret_id` and `version_number`; a same-name/version replacement OCID
forces work even if bytes match. Legacy version-only bindings are permitted only
where that owning contract still allows them. Unknown legacy identity under v2
requires its mandated refetch/replacement; never infer OCID or enable v2 here.

Before replacement, ledger intent binds complete target identities, installed
consumer identity and owned/unowned hold; then persist pending targets. After
recreation and loopback proof, WAL verified intent precedes the selected secret
commit. Exact committed identities/bytes permit `verified`; a partial/different
commit repeats closed reconciliation. Process this work before ordinary
`Activator.recover`, even when fetching is not due or versions are unchanged.
`secret_pending` and failure paths include unfinished ledger work.

Before a candidate first consumes portal URL/email, re-read pending/identity
state and verify Podman credentials/derived URL. Reconcile pending targets and
run signed role/HBA provisioning/probes before injection/start, even unchanged.
Bind proof to candidate, full selected credential identities and provisioning
inputs; recheck immediately before consumption. Existing secrets or a prior flag
are insufficient. While unconsumed, refusal withholds the candidate before
public host/service changes. Promotion then uses activation's owned hold.

## Reachable transitions and invariants

| Source/event                                                                                                | Required successor                                                                                 |
| ----------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| Clear paths, new authorized operation                                                                       | Fresh owned `held`; intent precedes mutation.                                                      |
| Existing unowned hold                                                                                       | Verification may finish; only verified operator takeover can own it.                               |
| `held`, complete work/proofs                                                                                | `verified`, exact state/identity evidence.                                                         |
| `verified`, [release allowed](ingress-recovery-authority.md#reserve-release-by-authority), budget available | Reserve attempt, bound `clearing`, then `open-pending`.                                            |
| `open-pending`, current-boot proofs unchanged                                                               | `opening`, exact manager-job ticket, then edge proof.                                              |
| `opening`, edge/gates pass                                                                                  | Provisional `open`; stability closes the episode later.                                            |
| Provisional `open`, crash/flap/reboot                                                                       | Same episode and attempts; held current-boot recovery.                                             |
| Stable `open`, stopped/new boot in activate mode                                                            | New steady episode; verify, own hold and reserve before ticket.                                    |
| `open` or bootstrap `verified`, verify mode                                                                 | No timer ticket; explicit resume only.                                                             |
| Any phase, unchanged recorded refusal observation                                                           | No assertion or generation change; preserve valid operator takeover.                               |
| Any phase, genuinely new failure/assertion                                                                  | Fresh held generation, entire unresolved set and budget inherited.                                 |
| Any phase, superseded owner returns                                                                         | No mutation/cleanup; current owner reconciles all inherited effects.                               |
| Exhausted budget, corrupt/missing evidence or capacity                                                      | `blocked`, no clear/ticket; [blocker exits](ingress-recovery-bootstrap.md#blocker-exits) only.     |
| `blocked` manual after generic clear                                                                        | [Operator phase one, takeover, resume](ingress-recovery-bootstrap.md#leaving-blocked-manual) only. |

Ownership, evidence, budget and work discharge must all match before admission.
No transition can discard an unresolved effect, reset valid anti-replay history,
turn a private failure public, or let an old owner clear a replacement hold. The
[fault matrix](ingress-recovery-proofs.md) gives exact restart outcomes.

## Rollout and existing readers

`ingress_recovery_v1` directly requires `updater_boundary_v1` and
`serving_bundle_v1` plus their existing transitive requirements; `pair_v1` keeps
its original six dependencies. The bridge covers every writer/fallback,
ledger/work parser, operator CLI, installer/closed repair, Caddy handshake,
timer/steady recovery, selected secret formats and result/metrics reader. Its
unconditional election fence is initialized with verified legacy history before
its first election. The [bridge](ingress-recovery-rollout.md#rollout-bridges)
moves root mutations into the updater in the same release that ships the
gate-only helper. Ownership data writers/admission gates remain dormant until
the [confirmed floor and later enabler](release-floor.md#contract-rollout). The
election note's receipt ordering is part of that producer baseline; existing
receipt enablement alone is not the proof. Compatible bridge rollback retains
this whole machine. Actual baseline sequences remain unassigned.

Preserve selected legacy/v2 partitions and existing result schemas. Metrics read
public result files, not ledger contents. Public failure/exhaustion uses
existing failed/stopped statuses; held bootstrap uses bootstrapped with a fixed
held reason and does not advance edge-success time. Private-only failure affects
secret/admin signals, not deploy failure. Unknown experimental recovery sidecars
block opening until validated migration. Never infer ownership from their flags.
