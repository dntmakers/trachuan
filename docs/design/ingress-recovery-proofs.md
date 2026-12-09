# Owned ingress recovery proofs

Proposed acceptance for the [core state machine](ingress-recovery-ownership.md)
and [held bootstrap/operator repair](ingress-recovery-bootstrap.md). These are
required fixtures and host proofs, not claims that tests ran or production
changed.

## Invariants and harness

Every fixture asserts exact ledger generation/owner, live work-root set,
physical hold identities, evidence/nonce, mode, episode/attempt count, permit,
commands and legacy results. Assert each invariant before and after every
injected boundary:

- A clear/start belongs to the current exact capability; absence/text never
  substitutes for it. Unrelated holds survive.
- Every new failure/assertion revokes prior permits; an unchanged recorded
  refusal observation performs no new assertion or ownership change.
- Every unresolved effect remains reachable through every successor until proved
  discharged. Old owners cannot clean up, clear or re-hold a successor.
- A startup has fresh current-boot evidence and a durably spent attempt. A prior
  admission, rootless request, restarted service or changed boot supplies none.
- Bootstrap retains valid state/history; corrupted state is not absent state.
  Total-loss baseline is explicit, reports missing history and stays held.
- Secret identity comparison follows the selected contract. V2 is OCID plus
  version everywhere; legacy unknown identity cannot be upgraded by inference.

Use synthetic secrets/data, event-driven fake commands/clocks and fresh
processes. Interrupt before and after each stage write, intent fsync, external
effect, directory fsync, successor save, permit publication and GC deletion.
Repeat each recovery twice. Delay an old process's in-flight state/secret write
until after several emergency supersessions, then release it. A return code
alone is not proof: inspect durable bytes and exact command ordering.

## Exact failure and steady-state outcomes

| Case                                                                                           | Expected durable state and behavior                                                                                                                                                                                     |
| ---------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Clear paths, valid ordinary operation                                                          | New owned held generation and WAL before mutations; no early permit.                                                                                                                                                    |
| Canonical-only, marker-only or pre-existing unrelated deploy hold                              | Complete closure; remain unowned; reconciliation may finish but cannot clear/open.                                                                                                                                      |
| Legacy clearing marker without matching ledger intent                                          | Finish closure as unowned, not clear/unlink/admission; no auto-owned generation is inferred.                                                                                                                            |
| Generic clear leaves paths absent but an unowned/manual ledger blocker                         | No automatic reacquisition or startup; absence cannot launder release policy.                                                                                                                                           |
| New failure during an unresolved episode with same kind/message                                | New generation, inherited complete work roots/release policy/budget; old ticket revoked.                                                                                                                                |
| Exact unchanged contract-refusal observation during/after operator takeover                    | No generic set, generation/pin replacement or lost nonce; timer preserves takeover and waits.                                                                                                                           |
| Expected bootstrap receipt/state WAL intermediate                                              | Replay its recorded before/after case while closed before ordinary contract checks; do not invent another refusal.                                                                                                      |
| Genuinely changed receipt/state/target/secret identity or new failed attempt                   | Supersede, invalidate old verification/start authority, preserve all obligations and stay held.                                                                                                                         |
| Consumer proof before secret commit                                                            | Pending target remains; no clear/start; retry matching selected identities.                                                                                                                                             |
| Secret commit durable, ledger successor missing                                                | WAL proves the exact complete commit and advances verified on retry; no changed Vault version needed.                                                                                                                   |
| Partial/different secret commit                                                                | Remain held; reconcile exact approved targets rather than promote a flag.                                                                                                                                               |
| Clearing marker, canonical unlink, marker unlink or tombstone save interrupted                 | Complete only the pinned allowed transition; absent files never grant ticket.                                                                                                                                           |
| Attempt reserved then crash before StartUnit                                                   | Reservation is spent; no ticket exists; next verified attempt increments the same episode.                                                                                                                              |
| Boot changed with stable admitted open in activate mode                                        | Default.target is denied; timer verifies current signed target/consumers, all holds clear and no work, then new steady episode/owned hold, attempt 1, ticket, edge proof and provisional open.                          |
| Caddy stopped/failed after stable open in same boot, activate mode                             | No inherited permit; diagnose/reset if needed under hold, perform full current-target verification, then one reserved steady recovery attempt.                                                                          |
| Provisional open crashes/flaps or reboots before stability                                     | Carry episode and spent attempts; next start uses count plus one, never zero.                                                                                                                                           |
| Same boot/invocation remains healthy                                                           | No start or attempt spent; two healthy timer observations at least five minutes apart mark stable and end the episode.                                                                                                  |
| Third spent attempt fails/crashes; further timer/no-op/force/reboot/same-target transfer       | Persist blocked and public failure; no fourth start or implicit reset.                                                                                                                                                  |
| Conditional root retry with stale generation                                                   | Refuse; preserve budget, owner and release policy. Fresh valid retry resets only the budget after checks.                                                                                                               |
| Verify-mode bootstrap verified/open with Caddy stopped or boot changed                         | No automatic reservation/ticket/start. Preserve operator release policy and budget; fresh explicit resume is required.                                                                                                  |
| Verify-mode bootstrap is superseded by new secret work or a different owner kind               | Operator-only policy is inherited; finishing secret work cannot auto-open. Only completed admission plus explicit activate-mode selection can enter automatic steady maintenance.                                       |
| Activate superseded before its null-WAL commit, compensation and discharge committed           | `steady`/`operator` held with mode `verify`; timer runs never reserve, clear or start; `ingress resume` and `ingress activate` refuse; phase one, takeover and resume reopen it, then `ingress activate` may run again. |
| Activate-mode steady restart with operator/restore/private marker or other pending work        | No ticket; preserve every hold/work root and do not spend an opening attempt until prerequisites pass.                                                                                                                  |
| Normal public-secret recovery under unrelated private/operator hold                            | Keep its documented public scope; never clear private/operator markers; connector remains denied.                                                                                                                       |
| Same-target recovery/rollback/fix-forward transfer, any source, including a stopped activation | Validate signed target, original baseline, floor/receipt/authorization; WAL binds old/new journals, stays held, preserves history/roots/budget/operator policy and only successor may release.                          |
| Target-changing recovery/rollback/fix-forward from owned exhausted budget, known history       | Serving target changes; new episode with attempts 0; effective release kept; reopens unattended after verification. A to B to A cannot repeat: failed hashes, higher sequence and consumed authorizations.              |
| A has pending work; B then C and many more closures supersede before reconcile                 | Every successor retains A's same unresolved roots transitively; no immediate-parent-only loss or growing parent chain.                                                                                                  |
| Old A finishes external write after C holds                                                    | A performs no ledger/hold/start/cleanup action; current owner checks A's exact pre/post effect and discharges only when accounted for.                                                                                  |
| All eight work slots occupied                                                                  | New mutation blocked; emergency re-hold still succeeds while preserving all eight; no dropping oldest work.                                                                                                             |
| New owner closes physically; older external obligations remain                                 | Old admission pins may retire only after that closure is recorded; live external payload refs remain until discharge.                                                                                                   |
| GC interrupted or stale generation attempts cleanup                                            | No live payload/pin/root removed; next root GC repeats safely from committed reachability.                                                                                                                              |

## Bootstrap, diagnosis and repair outcomes

| Case                                                                                           | Expected durable state and behavior                                                                                                                                                                     |
| ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Intact state, damaged/missing receipt with covering independent input                          | Preserve all valid accepted/failed/consumed/schema/serving/journal history; repair receipt monotonically while held.                                                                                    |
| Malformed/unreadable/partial state                                                             | No fresh-state fallback; validated repair or fixed refusal while closed.                                                                                                                                |
| True state absence                                                                             | Existing explicit baseline uses covering contract history and last known floor; report unrecovered local history, bind the newly verified state digest and stay held; no mandatory new archive.         |
| Missing/stale/conflicting contract history, insufficient confirmed floor or invalid signature  | Refuse before selected use/admission; installed policy or a target's proposed floor cannot fill missing authority.                                                                                      |
| Phase one under unowned legacy hold before takeover                                            | Complete signed installed/loaded-unit/config/consumer proof and state/receipt WAL; publish verification nonce bound to exact state/manifest/receipt/floor and observed generation/pins; remain unowned. |
| Takeover requested before phase one, wrong verification nonce or changed state/generation      | Refuse without clear or ownership adoption.                                                                                                                                                             |
| Total-loss phase one then verified takeover                                                    | Proof binds the new baseline's exact state digest and observed unowned generation; transfer continuously held to operator-only owner with proof rebound to successor generation.                        |
| Takeover interrupted at any intent/replacement/successor point                                 | Same command resumes only exact before/after objects; no absent-canonical window; changed observation demands new verification.                                                                         |
| Timer sees unchanged refusal after verified takeover                                           | Current nonce, proof, ownership and pins survive; no generic failure re-hold.                                                                                                                           |
| Explicit phase-two resume with another hold, pending credential, unresolved root or journal    | Refuse and preserve each blocker; no ticket or implicit release of unrelated state.                                                                                                                     |
| Caddy is failed because a hold/start guard refused                                             | Prove signed config/actual loaded unit/image and no process/container; WAL diagnostic reset-failed, require inactive/zero PID, then repeat full positive checks before verification.                    |
| Failed unit has wrong config/image, running container, unknown/activating state or failed stop | Refuse positive proof; reset-failed alone is insufficient.                                                                                                                                              |
| Rendered Quadlet or manager-loaded unit diverges                                               | Refuse, or repair exact signed bytes under hold via WAL and daemon-reload; compare actual loaded properties afterward; disk-only evidence cannot pass.                                                  |
| Caddyfile/import, SourcePath/FragmentPath/drop-in/security/gate/image mismatch                 | Refuse; absent container or generator success alone cannot establish installed identity.                                                                                                                |
| Receipt synced but later check/state/verified save fails                                       | Keep effective receipt and hold; exact WAL intermediate is retried, never rolled back to an older contract.                                                                                             |
| Corrupt ledger blocks normal installer reconcile                                               | Root closed repair revokes permits, proves stopped edges, safely quarantines all bytes/pins/work and publishes unowned blocked ledger with quarantine obligation and exhausted/unknown budget.          |
| Corrupt-ledger repair interrupted before/after quarantine or new ledger save                   | Exact inventory/source/destination evidence resumes; no zero-work/zero-budget fresh initialization or lost quarantined obligations.                                                                     |
| Valid blocked repaired ledger plus signed compatible installer                                 | Closed-only helper/unit repair is allowed; no secret replacement, migration, consumer activation, clear or start; no validation bypass.                                                                 |
| Quarantine reconciliation lacks authoritative evidence for one effect                          | Remain blocked with that root reachable; cannot GC or advance to verified takeover.                                                                                                                     |
| Every quarantined effect is accounted for                                                      | Sync discharge, then GC; fresh phase one/takeover/resume still required. No ownership/admission granted by ledger repair.                                                                               |
| V2 OCID changes with same name/version/value                                                   | Replacement and pending/proof binding use the new OCID/version; old evidence cannot commit or open.                                                                                                     |
| Legacy record under selected v2 contract                                                       | Unknown OCID is not inferred; mandated refetch/replace and consumer proofs precede commit/admission.                                                                                                    |
| First candidate portal consumption with pending versions/identity, stale URL or provisioning   | Reconcile and prove signed role/HBA before injection/start; private refusal causes no public service command before candidate mutations.                                                                |

## Required producer and compatibility proof

Prove the gate with both a synthetic manager and actual systemd 252:
InvocationID is queried after activation starts while ExecCondition waits, never
predicted. Exercise returned Job/ControlPID matching, five-second timeout,
controller death, coalesced same job, different job, stale
boot/invocation/permit, default.target, Restart=on-failure and reboot at every
clearing/opening boundary. Only the root's one reserved current-boot job can
pass; no rootless writable authority or free restart loop. The permitted
post-start HTTPS failure must re-hold/stop and carry the spent attempt.

Run the shared bridge/floor/enabler interruption matrix and rollback to the
oldest eligible bridge with all selected legacy/v2 inputs, WAL/work/quarantine
states and new gate present. Pair dependencies remain the original six. Verify
all direct/indirect secret-state readers and `metrics/deploy_test.py`: public
failure/exhaustion is failed/stopped; held bootstrap is a fixed held result with
no edge-success update; private-only failure does not raise deploy failure.
Unknown experimental sidecars cannot authorize admission. Faults in mode, UID,
mode bits, symlinks, device, duplicate/unknown fields and missing staged
payloads must fail closed without losing emergency closure or the closed repair
route. Installation, support-digest and parser-parity proofs are in
[packaging](ingress-recovery-packaging.md#proofs) and
[install and rollout](ingress-recovery-rollout.md#proofs).

## Wire fixture coverage

Round trips cover every Kind/detail, Step, Effect, Input, Holds,
Admission/Authority/stability branch and owner/effective phase. Include
reserve→clear→launch→bind→admit→health, steady reboot/flap, verify-mode resume,
unchanged-refusal no-op, all transfer routes, eight-root repeated supersession,
discharge, repair/quarantine and selected legacy/v2 snapshots. Decode→canonical
encode→decode preserves typed values and canonical bytes. Reject missing/extra/
duplicate fields, wrong types/permissions/bounds, hashes, pin identity, actual
absence versus corruption, OCID/version and event order before effects.

Pending takeover/activate at every cut must keep the committed release frontier,
including nested closes and stricter withdrawals. Aborted activate retains
forward accounting but executes only its verify inverse, with a second
supersession at every compensation/discharge cut. Assert no forward write, extra
start or budget. Takeover and activate source/target/proof-state refs are
identical; admitted activate creates fresh steady/activate/preserved evidence
from a new-baseline source without erasing that historical proof.

Producer tests include actual UID-instance dependency ordering, lingering
manager startup and already-active installation, closed initializer success, a
busy-lock exit followed by the run's barrier election and its legacy Caddy
start, one start request per owed record until one reads `active` (none for an
`--installer` or an enabled election), a stale or corrupt election replaced by
the barrier, RuntimeDirectory root:root 0755 traversal, the directory kept after
a failed initializer, and no manager restart for a refresh. Documentation/model
verification is distinct from live OL9.8 evidence.

## Host-proof gates

The live OL9.8 gates, with commands and expected observations for a throwaway
instance, the production bridge window and the enabler, are in
[host proofs](ingress-recovery-host-proofs.md).

## Enablement claim proofs

One proof per [enablement claim](ingress-recovery-enablement.md) rule:

- A deploy-hold present before step 1 gets no claim and initializes
  unowned/forbidden; Caddy stays closed until takeover and resume.
- A claim with no hold at either path is deleted with its pins and step 1
  repeats.
- A hold with no valid claim is unowned and never opens unattended.
- A claim naming a manifest that is neither the current candidate nor the open
  journal's target is void and grants nothing.
- After a crash, operator `hold clear deploy` then `hold set deploy` never
  yields the claimed inode while its pin lives; a live path that is not its
  pin's inode or has `st_nlink` other than 2 voids the claim.
- Resuming 1d with a canonical file someone else wrote voids the claim and
  replaces nothing.
- A crash at 3b, 4a or 4b resumes the same candidate from `preparing` and the
  claim stays valid; a refusal after 4b takes the recovery case and reopens
  `journal.previous` unattended; a legacy-mode failure clears only a claimed
  hold.
- Each deterministic check group fails before step 1 stops Caddy, with nothing
  written; no fault after step 2 is a refusal, and every I/O fault there
  recovers through barrier resume.
- Step 5 commits before any model staging; a legacy claimed-hold rollback
  republishes the election, starts Caddy and passes the edge probe or re-holds;
  every step 1 cut with a valid claim, including canonical-only 1d, is rolled
  back on `state.active` before `Updater.images` even when the registry is down;
  a rollback without `install.sh` rebinds the manifest.
- `stability` is null outside `open`; a manual `clear` or `close` after a
  `stable` episode starts a new episode; no kept event changes `known`.
- A `close` on a blocked ledger keeps its blocked reason; an unowned `budget`
  ledger exits through phase one, takeover, `retry` and resume; `evidence` and
  `capacity` exit only with `state.roots` empty and valid local files, and a
  transient Vault, registry, PostgreSQL or probe failure never enters
  `evidence`.
- Each [blocker exit](ingress-recovery-bootstrap.md#blocker-exits) and each
  [episode rule](ingress-recovery-authority.md#episode-per-event) row is
  exercised, and every unnamed exit is refused.
- Each [event rules](ingress-recovery-authority.md#event-rules) row is exercised
  against the reducer table and every unlisted transition is refused; witness
  exits act only in the legacy state; a transient ledger or claim read error
  changes nothing; a permanently unreadable ledger removes the claim and keeps
  every pin.
- A rollback whose `journal.previous` itself fails three times cannot reset its
  budget (same serving target); an automatic rollback and a fix-forward from an
  exhausted owned budget each reopen without SSH; a recovery transfer from
  `held` with null verification carries `verification: null`.
- With a committed or non-enablement pending ledger present, any claim and every
  claim pin outside its `live_refs` are deleted, and referenced pins stay.
- A journal transfer without exactly one `state` file effect binding source to
  target, with a stale live `state.json`, or without its route's anti-replay
  acceptance is refused; a `close` to `steady` needs cause `steady` from `open`.
- Claimed-hold removal renames only the claimed inode aside into the pin
  directory, never a foreign entry; the sweep removes matching asides, fails
  closed on a non-regular aside and links back a foreign one; a store on two
  filesystems refuses to construct.
- In the plain legacy state, deploy-hold writers write canonical first unless
  the marker is `clearing\n`; an emergency set after an interrupted clear never
  becomes a completed clear; a fresh-host `hold set deploy` cut after canonical
  is mirrored at the next updater run; an unbacked deploy marker there is
  unlinked. Any other state, including an unreadable projection, record present
  or a ledger, is marker first and recreates canonical. Operator, restore and
  private holds are always marker first; canonical admin-hold or restore-hold
  without a marker is mirrored.
- Reconcile runs at pre-barrier startup before `Updater.images` and after WAL
  replay when a ledger exists; a missing holds directory does not refuse, an
  unsafe one or an unreadable projection does.
- The canonical-only 1d cut is a valid claim for rollback and void; only the
  enablement close requires both paths.
- A host without the holds directory sets and clears only the canonical file; a
  run that cannot reconcile holds records its fixed refusal reason and stays
  held; `elect-ingress` on a busy deploy lock exits nonzero and keeps a valid
  election.
- While `blocked` or `enabled`, writes are marker first and an unbacked marker
  recreates canonical; an unreadable projection closes holds and exits nonzero.
- Reconcile leaves a valid claim pin entry alone in every state.
- An install failing between `ingress-support` and `hold reconcile`, then a
  rollback to `main`, lets the next bridge install remove `main`'s residue; a
  pre-floor rollback to `main` and back does the same.
- Losing the projection between election steps 2b and 4a rebuilds `blocked` from
  the enablement attempt record and never seeds `legacy`.
- An unreadable or malformed record blocks a legacy seed when the projection is
  absent, and is deleted beside `enabled` or beside `legacy` with a
  never-enabled receipt; beside `blocked` it stays until the commit-enabled
  step.
- A valid record with no projection and no `state.json` writes nothing and exits
  nonzero.
- A `legacy` projection beside a record whose receipt covers v1 is rebuilt as
  `blocked`; a never-enabled receipt deletes the record instead; an existing
  `blocked` projection's manifest is never rewritten.
- Bootstrap with a record present refuses a legacy seed and completes the
  barrier through the commit that deletes the record.
- A held Caddy with `Result=exec-condition` passes only with exactly one
  `ExecCondition` entry, the exact gate command and status 75; `Result=success`
  passes despite an older recorded 255; `ActiveState=failed` after a 255
  condition refuses until reset-failed; ancestors with group write, a non-root
  group or an ACL mask with write fail closed on both sides.
- After first initialization consumes the claim, a restored or copied claim is
  ignored, and replay matches only the committed WAL detail.
