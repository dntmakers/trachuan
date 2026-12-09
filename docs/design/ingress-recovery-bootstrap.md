# Held bootstrap and operator repair

Proposed companion to the
[owned recovery machine](ingress-recovery-ownership.md). It owns positive held
verification, legacy takeover and corrupt-ledger repair. The shared ledger, WAL,
generation/obligation rules, startup gate and three-start budget apply
throughout. No command below exists by implication or authorizes a production
action before the compatibility rollout.

## History and independent evidence

Bootstrap repairs receipt disagreement without replacing valid anti-replay
state. A parse/read failure is not file absence. Preserve independently verified
surviving bindings; never fill unknown fields with empty defaults.

| Available evidence                       | Rule                                                                                                                                                                                                                                                                                            |
| ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Valid state or authenticated restoration | Preserve each kind's accepted bindings, failed/retained hashes, consumed authorizations, schemas, serving associations, journals and monotone contracts/floor. Confirm the recorded active installed target; changes use journal-bound activation. Do not call fresh `State.bootstrap` over it. |
| Genuine total state loss                 | Keep the accepted CLI's explicit owner-selected new baseline with independent effective contracts/known floor and signed installed-target proofs. Retain any independently validated recovered bindings. Report unrecovered host history and stay held for explicit operator release.           |
| Signed published manifests               | Prove publication/sequence, not this host's acceptance, failure or rollback consumption.                                                                                                                                                                                                        |
| Effective contract receipt/history       | Proves attempted enables, not missing local anti-replay bindings.                                                                                                                                                                                                                               |
| Malformed/unreadable/partial state       | Repair from validated evidence or refuse; do not silently choose the total-loss path.                                                                                                                                                                                                           |

Use the
[existing covering history/floor inputs](release-contracts.md#bootstrap-and-publication),
including latest attempted enables and independently confirmed state-loss
inputs. The target's proposed policy floor cannot authorize first selected use.
Unknown or conflicting contract history refuses. No new archive prerequisite is
added; a stronger total-loss history-retention guarantee needs a separate owner
decision.

## Phase-one verification before takeover

Run phase one under deploy/backup locks with ingress closed and permits revoked.
A currently exact contract-refusal capability may remain owned. Any hold phase
one acquires, including on a fresh host with no ledger, initializes
unowned/forbidden: ordinary first initialization always uses the forbidden
frontier, and the
[enablement claim](ingress-recovery-authority.md#enablement-owned-first-initialization)
is the only exception. Bootstrap is operator-run and finishes with takeover and
resume in the same session. An existing unowned hold remains unowned. Complete
canonical-only/marker-only closure safely, without claiming its former owner. No
error message, phase-one success or receipt reconstruction grants release.

First verify independent input history, signed target/images/bundle and selected
reader/producer floors. Only then initialize selected ledger metadata if absent;
unreadable metadata uses the closed repair path below. Sync effective
`contracts.json` before any selected check/output; never remove it after later
failure. WAL recognizes expected receipt/state intermediate forms before a timer
could misclassify them as new contract failures.

Positively verify the following while held:

- Installed Caddyfile and every permitted import match authenticated signed
  inputs. Unexpected runtime proof snippets refuse.
- Rendered Quadlet matches the signed template/image substitution. A fresh
  generator output matches actual loaded manager properties: FragmentPath,
  SourcePath, approved DropInPaths, execution/security/dependencies, canonical
  guard, new trusted gate and `NeedDaemonReload=no`. Disk bytes or
  `systemctl cat` alone do not establish loaded state.
- Local image RepoDigests match; Caddy has zero MainPID and no running
  container. An absent container proves neither installation nor identity. A
  present stopped container must match the expected image and mounts.
- Other public services, configuration/schema, loopback and selected
  root/mount/serving-identity probes pass. Connector uses its scoped held proof.
  Secret pending/identity/provisioning checks use their selected format.

### Failed units and signed closed repair

Held Caddy may be `inactive` or `failed` because a prior guard/start refused.
`failed` is not a blanket acceptance or a permanent verification deadlock. Under
hold, capture only bounded allowlisted Result/status/PID/unit identity, verify
signed Caddyfile, rendered/loaded unit and image, and prove process/container
absence. Record a diagnostic/reset WAL intent, run `reset-failed` outside the
short lock, then require loaded/inactive, zero MainPID and repeat positive
checks. Never start to diagnose. Unexpected running, activating or unknown state
refuses until an explicit bounded stop has proved closure; the
[executor outcomes](ingress-recovery-executor.md#outcomes-when-live-state-disagrees)
map each `reset-caddy` result to pending, a superseding close that stops edges,
or `evidence`. Raw logs never enter output.

A held Caddy skipped by its gate ends `inactive` with `Result=exec-condition`.
The held-Caddy verifier checks the condition status only for that result: it
then requires exactly one `ExecCondition` entry, the exact signed
[`caddy` gate command](ingress-recovery-packaging.md#gate-only-helper) and a
recorded status of 75, read from `systemctl --user show`'s `ExecCondition`
property as for the
[held connector](admin-portal-host.md#held-connector-confirmation). `inactive`
with `Result=success` is accepted even if an older recorded `ExecCondition`
status is 255. `ActiveState=failed` with the result systemd records for a failed
condition (status 255) refuses until the reset-failed route above has run. Any
other result or command refuses.

Rendered or loaded divergence fails admission. Repair may instead use the
verified signed bundle's
[closed installer](ingress-recovery-packaging.md#closed-installer) under job
locks: revoke permits, preserve the hold, WAL-stage exact expected bytes, render
and `daemon-reload`, then compare the actual loaded manager again. No ad hoc
unit, Caddyfile edit, stale helper fallback or general `allow_stopped` switch is
allowed. Failure or interruption leaves intent and closure for exact retry.
Merely resetting failure state or reloading cannot substitute for signed checks.

After all proofs, persist mode `verify`, WAL-commit state preserving valid
history or the explicit total-loss baseline, and store phase `verified` in the
same ledger. Its verification object contains a fresh nonce, exact post-write
state digest, signed manifest/bundle/config/unit evidence, effective receipt
digest, known floor, selected secret identities/provisioning inputs, refusal
fingerprint and current hold generation/pins. This applies even after total
state loss: use the newly verified state digest, never an absent-state ownership
claim. Publish this object before timer enable/result. Report verified with
ingress held, not edge success. Missing or partially written proof never
authorizes takeover/opening.

The timer recognizes the exact same recorded contract refusal and the proof's
expected WAL intermediates. If its fingerprint and independent evidence are
unchanged and generation/pins still match, it only ensures closure; it must not
call generic set or replace a valid operator takeover. A different failed
attempt, new evidence/object or explicit assertion is genuinely new and
supersedes while preserving all unresolved roots. Phase-one/takeover code never
hides new failures behind matching reason text.

## Explicit verified takeover and phase two

The proposed root sequence is phase-one `bootstrap <manifest-sha256>` with its
existing independent history/floor arguments, `ingress inspect`, then
`trachuan-deploy ingress takeover <observation-sha256> --transaction <nonce> --verification <verification-nonce> --purpose bootstrap|journal-repair`.
Takeover before positive phase-one verification is refused. For journal repair,
`ingress verify <manifest-sha256> --purpose journal-repair` uses the same closed
proof engine, preserves the open/stopped journal and binds its permitted repair
target instead of seeding a different active image. It still precedes takeover.

Inspection exposes only bounded nonce/generation, proof/journal digests and safe
file fingerprints. Under root job locks and the short holds lock, takeover
requires the exact verification nonce, state/manifest/bundle/receipt/floor,
selected identities, original refusal fingerprint, observation and generation/
pins still current. Preserve unrelated holds; revoke permits. WAL binds the old
verified unowned generation and new bootstrap/activation owner and keeps the
exact held pins, so canonical is never absent. Carry the verified proof forward
bound to the successor generation. This is explicit operator responsibility, not
retroactive proof of the legacy hold's creator.

A crash before intent changes nothing; after intent, `inspect` finds both nonce
and transition, and the same command resumes only matching before/after objects.
A changed observation/evidence refuses and requires renewed phase one. It never
clears to obtain ownership. Operator-only release policy survives journal
transfer, recovery, rollback and fix-forward; spent attempts survive them unless
the [event rules](ingress-recovery-authority.md#event-rules) start a new episode
for a target-changing transfer with known history.

The separate root `trachuan-deploy ingress resume <current-nonce>` is phase two,
after verified bootstrap or terminal journal repair. Recheck every proof against
current state, receipt/floor, exact generation, selected identities/provisioning
and signed loaded unit/config. Any pending secret, unresolved work, invalid
state, open/stopped journal, other canonical hold or marker, including
operator/restore/ private holds, blocks release. Those holds remain their
owners' work.

Only then reserve budget and use the shared clear/ticket/start/edge WAL path.
Keep bootstrap mode `verify` for host proofs; its timer never supplies this
operator authorization, including after reboot or after a completed bootstrap's
Caddy later stops. Explicit resume may recover that case with fresh proof and
budget. A later owner switch to activate mode permits the core's steady recovery
only for a completed admitted state, not an unfinished takeover/verification.
Conditional `ingress retry <nonce> --expect-generation <generation>` changes a
spent budget after fresh checks; it does not replace explicit release policy.

## Leaving blocked manual

A committed manual `clear` leaves `blocked`, `blocked: "manual"`, owner
`unowned`, release `forbidden`, usually with no pins. No timer, failure handler,
supersession or automatic acquisition leaves it: automatic acquisition refuses
an unsatisfied manual blocker, and a close under a forbidden frontier stays
unowned/forbidden. The only exit is the existing operator sequence above, run as
root under deploy/backup locks:

1. Phase-one `bootstrap` closes the ledger into a fresh unowned/forbidden held
   generation (hold links only, never clear/start), then verifies positively and
   records a verification nonce.
2. `ingress takeover ... --purpose bootstrap` makes it operator-owned, the only
   permitted forbidden-to-operator increase.
3. `ingress resume <nonce>` with fresh proofs reserves an attempt and opens.

The episode and spent attempts carry through all three; manual clear and phase
one spend none. An exhausted budget still needs conditional `ingress retry`
after takeover; `activate` stays a separate later step. Generations follow the
[generation rule](ingress-recovery-authority.md#generation-rule).

## Blocker exits

This is the one table of exits from `blocked`. No timer, failure handler or
supersession leaves any of them: a superseding `close` keeps the blocked reason
with `holds.kind` `held`. "Phase one" is the phase-one `bootstrap` close into
unowned/forbidden `held`, then `verify`. Every sequence is run by the root
operator.

| `blocked`         | Sequence                                                                                                                                                                                                                                                      | Event that sets `blocked: null`, landing phase                                                           | Precondition                                                                                                                                                                                                                                                            |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manual`          | Phase one, `ingress takeover`, `ingress resume`                                                                                                                                                                                                               | Phase-one `close`, into unowned `held`                                                                   | Fresh positive phase-one verification; takeover's exact nonce, generation and pins                                                                                                                                                                                      |
| `budget`, owned   | Either `ingress retry <nonce> --expect-generation <generation>`, then the owner's normal reopening; or, unattended, a target-changing `transfer` (recovery, rollback or fix-forward) with `episode.known` true                                                | `retry`, into `held` (attempts 3 to 0); or that `transfer`, into `held` or `verified` with a new episode | For `retry`: current generation matches, fresh checks pass, release unchanged. For the transfer: valid `live_refs` within bounds and `serving_target(detail.target) != serving_target(detail.source)`, per the [event rules](ingress-recovery-authority.md#event-rules) |
| `budget`, unowned | Phase one, `ingress takeover`, then `ingress retry` in owned `held`/`verified` (attempts 3 to 0), then `ingress resume`                                                                                                                                       | Phase-one `close`, into unowned `held`; `retry` then resets attempts                                     | As for `manual`, then as for owned `budget`                                                                                                                                                                                                                             |
| `quarantine`      | `ingress reconcile-quarantine` (`repair(action: "reconcile")`), `discharge` of every quarantined root, phase one, takeover, `retry` when attempts are 3, resume                                                                                               | Phase-one `close`, into unowned `held`                                                                   | Every preserved effect accounted for and the discharge committed                                                                                                                                                                                                        |
| `evidence`        | `repair(action: "reconcile")`, `signed-install` or [evidence root repair](ingress-recovery-discharge.md#evidence-root-repair) on existing roots; committed `discharge` until `state.roots` is empty; phase one, takeover, `retry` when attempts are 3, resume | Phase-one `close`, into unowned `held`                                                                   | Valid `live_refs`; `state.roots` empty and closure within bounds; valid local `state.json`, `contracts.json`, deploy-mode and secret files                                                                                                                              |
| `capacity`        | Same as `evidence`                                                                                                                                                                                                                                            | Phase-one `close`, into unowned `held`                                                                   | Same as `evidence`                                                                                                                                                                                                                                                      |

Invalid `live_refs` in any row routes to `ingress repair-ledger` and the
quarantine row. Entry guards: only local deterministic file corruption, an
unsafe descriptor or unexpected bytes, with valid `live_refs`, may enter
`blocked: "evidence"`; transient Vault, registry, PostgreSQL or probe failures
stay `held`. `budget` is entered when the episode's attempts are spent or a
step's [replay bound](ingress-recovery-executor.md#replay-bound) is spent.
Unattended runs
[discharge](ingress-recovery-discharge.md#when-the-updater-discharges)
accounted-for roots before staging new ones, so recoverable roots drain without
entering `blocked: "capacity"`.

## Closed recovery of a corrupt ledger

Corruption must block admission without preventing installation of trusted
repair code. The proposed root
`trachuan-deploy ingress repair-ledger <observation-sha256> --manifest <hash>`
uses the existing independent contracts/floor inputs. It does not accept a user
supplied replacement ledger or arbitrary file path.

Under job locks, revoke runtime permits, establish root-owned canonical closure,
stop edges with bounded trusted commands and prove no running process/container.
Under the short lock match the corrupt-ledger observation and safely inspect
owners/types/paths. Preserve raw corrupt bytes, all staged work, old pins and
existing quarantines in one complete root-only immutable inventory; sync before
replacing anything. Repeated repair never retains only the latest corrupt owner.
If safe bounded inventory/closure cannot be proved, refuse with a fixed reason.

Install a valid fresh unowned `blocked` ledger whose unresolved quarantine root
binds that entire preserved inventory and raw-ledger digest. It carries unknown
prior attempts as exhausted, never zero. Unknown work/history is not discharged.
Interrupted quarantine/publication resumes from exact observed
source/destination objects; missing originals plus an uncommitted quarantine is
not a fresh install. No GC can remove any part of this quarantine.

A compatible ordinary `install.sh` may now reconcile physical closure and
install only verified signed repair helpers or signed unit/config bytes while
blocked; a WAL `install` effect is the narrower
[closed installer](ingress-recovery-packaging.md#closed-installer), which
installs no helper. Installer reconcile cannot clear/adopt the hold or require
complete ledger work discharge merely to install this repair support. It cannot
proceed to secret replacement, migration, consumer activation or admission. This
closed-only operation uses independent signature/floor/history verification, not
the corrupt ledger or a general validation bypass.

The root `ingress reconcile-quarantine <nonce> --expect-inventory <digest>` uses
verified repair code and authoritative state/journal/contract/secret evidence to
account for every preserved effect. It restores or completes pending work under
new WAL intent without opening, or remains blocked if evidence is missing. For
unknown credential identity, follow the selected contract's refetch/replace and
consumer proof rules; never invent reconciled versions/OCIDs. For state loss,
the established explicit bootstrap baseline remains distinct from corruption.
Discharge quarantined roots only after each effect is accounted for and ledger
sync records that fact; GC follows discharge. Then rerun phase one, verified
takeover and explicit resume. Repairing the ledger itself grants no ownership,
release, retry-budget reset or permission to forget unknown history.

## Acceptance

Use the shared [fault matrix](ingress-recovery-proofs.md) with separate valid,
malformed/unreadable and absent-state fixtures, and corruption at every ledger/
quarantine/state/receipt boundary. Positive failed-unit reset, signed divergence
repair, total-loss nonce binding, unchanged-refusal polling and interrupted
operator takeover must pass before publishing compatibility support. No host
proof or successful production recovery is claimed here.
