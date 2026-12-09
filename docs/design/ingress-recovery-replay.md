# Ingress recovery replay

This completes the [version-1 wire format](ingress-recovery-wire.md). It owns
the single live-reference closure, policy exceptions, replay decisions and
commit checks; [election](ingress-recovery-election.md) owns capability
election. The [core machine](ingress-recovery-ownership.md) and
[operator procedure](ingress-recovery-bootstrap.md) still own admission
authority.

## One total reference closure

`live_refs(ledger, resolver)` is the one deterministic function used by intent
publication, supersession, discharge, object/pin GC and release-store retention.
It returns a validated `Live` set or a closed `Invalid` result; failure never
means empty membership. Traverse in sorted typed-key order, deduplicate before
counting, and reject conflicting size/identity/type bindings for the same key.

`Live` separates active objects by hash and role, active pins by ID, work roots
by hash, quarantined objects/pins by inventory nonce plus hash/ID, and external
release artifacts by manifest/bundle hash. Metadata references are followed only
with their declared role. Payload bytes are retained as leaves, validated by
their owning schema before use, never scanned for arbitrary JSON references.
Transfer source/target are deployment-state snapshots, not nested wire states;
they contribute payloads and their required release artifacts, not hidden roots.

The complete traversal is the following fixed edge table. It does not depend on
phase, cursor, whether an effect has already run, or whether WAL is null.

| Source                    | Live edges                                                                                                                                                       |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Successor `state`         | All `roots`; every pin in `holds`; verification and refusal objects. This includes target roots already installed in state while intent is pending.              |
| Any WAL                   | All retain roots/typed objects/pins; every step, including entries before and after `next`; detail verification/source/target refs and discharge roots.          |
| Hold step                 | Both before and after pins when present.                                                                                                                         |
| Work or quarantine step   | Its root, even when absent from state.roots/retain.                                                                                                              |
| Work root                 | Every effect: file before/after; secrets before/pending/after; unit/install Gate receipt and signed artifacts. No effect is pruned by cursor.                    |
| Verification              | State, Gate receipt, all secret snapshots, provisioning, refusal, journal; manifest/bundle artifacts.                                                            |
| Refusal                   | Bytes Input values and secret snapshots; unreadable fingerprints are not references.                                                                             |
| Provisioning              | Secret snapshot and candidate artifact. Input byte hashes do not become arbitrary paths.                                                                         |
| Quarantine root/inventory | Inventory object; raw ledger, every opaque raw object and pin under that nonce. Older inventories are flattened members, never executed or followed as new work. |
| Deployment snapshots      | Required active/retained/open-journal artifacts through the existing state contract. Never treat all failed/accepted hashes as runnable retained images.         |

The fixed durable selection projection separately pins its authenticated support
manifest, helper and updater version tree until superseded; join that input to
release-store retention. Runtime election/permit files and historical CAS/hold
fingerprints create no object-store roots. Release-store pruning is disabled
while WAL or unresolved work/quarantine exists, conservatively protecting opaque
before/target snapshots. After accounting, join the authoritative current
deployment-state retention set; a malformed source aborts pruning, never yields
an empty set.

Compute and validate the full closure of the current record and proposed intent
before any workflow effect. Enforce eight unique work roots, eight unique active
admission pins, each record/list bound and descriptor/size/digest validity.
Repeated references/effects do not consume extra root slots, but are still
validated for consistent roles/bytes. Missing/corrupt metadata aborts GC and
ordinary publication before mutation.

Supersession takes all still-unresolved roots from this exact closure, not a
handwritten union of selected fields. Preserve necessary metadata/pins through
its typed retain set until successor closure and accounting commit. Removed
proofs are not silently dropped merely because their owner was superseded.
Prepared held witnesses may be reused for a new generation: the generation must
change even when bytes/inodes do not. Do not allocate another pin set just to
reassert an already pinned held object. Completed negative closure may retire
old admission-only witnesses; unresolved work payloads stay reachable. Pins the
executor creates for a superseding close, for an observed foreign entry or a
fresh held witness, die with an unpublished close only when a re-read of the
ledger under the holds lock still equals the bytes read before the call, so no
published record can name them. A failed or different re-read keeps them, and GC
removes them later only when `live_refs` no longer reaches them. A superseding
close adds at most one pin per path when the live entry reads `held\n` or is
absent: the observed entry is pinned and is itself the held witness, or one
fresh witness is linked. Only other bytes need both, and no writer produces them
under a ledger. Eight pins cover the worst single supersession, a pending
clear's three plus four for two such entries; a larger closure fences.

If capacity or invalid evidence prevents a valid intent, emergency code may only
revoke runtime permission, write the deploy marker then the canonical fence,
each only when absent and with no-replace, and stop edges. No-replace keeps an
existing pinned witness, and the marker also closes the connector gate. It
leaves the old ledger and all references intact, claims no new owned capability
and performs no GC or data mutation. Use closed operator repair for
unaccountable evidence. Emergency closure is never permission to drop a root.

## Exact release-policy exceptions

The [committed-authority rules](ingress-recovery-authority.md) define the
pending WAL frontier, and [compensation](ingress-recovery-compensation.md)
undoes an aborted activate. Ordinary successors inherit the stricter of
WAL.prior_release and intended policy while pending, never an uncommitted
increase. Only the following explicitly verified routes may commit an increase:

| Transition                                       | Required proof and result                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| ------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `transfer.route=takeover`, forbidden to operator | Explicit root takeover; current unowned held source, completed phase-one nonce, exact state/manifest/receipt/floor/identity/generation/pins and observation. Revoke runtime files, rebind proof to fresh successor generation/transaction, keep all live roots and budget. Owner becomes bootstrap/activation; no clear/start.                                                                                                                                       |
| `transfer.route=activate`, operator to automatic | Explicit conditional root `ingress activate <nonce> --expect-generation <generation>` after completed admitted operator state. Current boot/invocation must still run and pass fresh signed target/consumer/provision/loopback/edge checks; no other holds or unresolved work. Source mode/proof is verify; write activate through the fixed mode-file effect, rebind current evidence and owner to steady. Carry attempts/stability; no start, clear or new budget. |

Takeover and activate keep source==target==the source Verification.state.
Activate mints a fresh steady / activate / preserved Verification after
revalidation; the old bootstrap/new-baseline proof remains historical. Only mode
and wire policy/steady binding change. This is no new capability. Its work is
exactly the fixed mode replacement, transiently reachable through the pending
WAL; it cannot execute after supersession. Cancellation retains the forward
accounting root and carries the inverse activate-to-verify obligation through
all nested closes, using prior committed policy until that inverse is
durable/accounted. A stopped/ prior-boot operator admission first needs explicit
resume in verify mode. A timer or raw mode edit never synthesizes this event.

The one other increase is the `before: null`
[enablement close](ingress-recovery-authority.md#enablement-owned-first-initialization),
whose `close(cause:"enablement", claim)` moves `prior_release: forbidden` to the
deploy-mode release at its `wal:null` commit. All other
forbidden-to-operator/automatic or operator-to-automatic changes reject before
intent. A duplicate committed takeover/activate request is a read-only match
only for the same nonce, before/after identifiers and evidence. Changed proof or
[generation](ingress-recovery-authority.md#generation-rule) is a new request,
not permission to relax inherited policy.

## Secret effect replay

Before comparing current state, open every staged before/pending/after snapshot
through safe descriptors, check declared size/hash, selected schema and complete
approved identities. V2 means OCID plus version everywhere. Pending preserves
the old reconciled entries and records exact targets; after is their permitted
commit, not an unrelated snapshot. Re-read current desired references and the
installed signed consumer/provisioning inputs; changed approval supersedes this
work into `held`
([executor outcomes](ingress-recovery-executor.md#outcomes-when-live-state-disagrees)).

The version-1 executor replays only the legacy partition schema (`versions`,
`pending`, `last_success_at`, `held`), the only one any partition selects today.
Intent publication refuses a `secrets` effect whose snapshots are not legacy or
break the snapshot relation below, and replay treats one as a failed intent.
Selecting [version 2](backups-encryption-runtime.md#reconciled-secret-state) for
a partition first needs a reviewed v2 replay. Reading an absent before as empty
`versions` and `pending`:

- Pending keeps before's `versions` exactly, has a nonempty `pending`, and keeps
  every name still pending in before that is still in the deploy policy's secret
  set. A name that left the set is dropped from pending, so a retired name never
  blocks new work.
- After's `versions` equal pending's `versions` overlaid with pending's
  `pending`; after's `pending` is empty, `held` is false and `last_success_at`
  is set. Pending's `held` is never read: the ledger, not that boolean, owns
  holds.
- Approval holds when every pending name, and at verification every after name,
  is in the deploy policy's secret set and Vault returns exactly the recorded
  version for it, its value produces its derived secrets, and the installed
  signed consumer and portal provisioning inputs equal the installed release's
  bytes. A legacy fetch by name returns the newest version, so a rotation since
  planning is changed approval.
- Live proof: Podman holds each target and its derived secrets with the fetched
  values; portal work with the password in its set reruns provisioning;
  connector work runs the connector verification; public and portal work run the
  loopback readiness probe `http://127.0.0.1:8080/readyz` that ordinary
  reconciliation uses. Portal work in a WAL is public work, since only a secret
  a public unit consumes closes Caddy, so a connector defect cannot keep it
  pending; the WAL's deploy-hold marker keeps the connector stopped until
  admission. Connector work has no loopback probe, since its hold keeps the
  connector stopped.

A retained `secrets` effect whose approval changed while its partition reads its
`pending` snapshot is finished by the next `secrets` effect on the same
partition, whose `before` is that snapshot; when the newer effect commits its
`after`, one `discharge` removes both roots. An older effect left at `before` or
`after` is already accounted for and is discharged first. Only secrets form this
[chain](ingress-recovery-discharge.md#one-unresolved-mutation-per-alias),
because every `secrets` effect rederives Podman state from Vault and the deploy
policy instead of replaying stored bytes, and the newer `pending` keeps the
older pending names the deploy policy still lists.

Classify exact current bytes with priority after, pending, before; equal digests
are allowed, but equality never bypasses live checks. Null before matches only
true absence under validated ancestors. Bad permissions/corruption are other.

| Current state                                        | Required replay before cursor advances                                                                                                                                                                                                                                                                                                        |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| before or permitted true absence                     | Persist/fsync pending before secret mutation. Reconcile those exact targets, derived secrets, signed role/HBA provisioning and every affected consumer. Prove loopback, then persist/fsync after; reread/check exact after and live inputs.                                                                                                   |
| pending                                              | Complete/repeat reconciliation for the exact pending identities while held, then all provisioning/consumer/loopback proofs and after commit. Secret existence alone cannot complete it.                                                                                                                                                       |
| after, including before==after or a duplicate effect | Revalidate approved identities, actual Podman/derived credentials, provisioning, affected consumers and loopback now. Only success permits skipping writes and advancing. If permitted reconciliation is incomplete, persist pending and run the same complete protocol before restoring after. Changed approval supersedes the work instead. |
| other                                                | No overwrite or cursor advance. The [evidence close](ingress-recovery-executor.md#outcomes-when-live-state-disagrees) keeps the complete closure for [evidence root repair](ingress-recovery-discharge.md#evidence-root-repair).                                                                                                              |

Even when `next` was persisted past an effect, admission rechecks its live
prerequisites. A duplicate effect has the same checks at its own cursor; it is
not a free metadata-only skip. Check ownership before each mutation and after
external effects. A stale process stops advancing and never clears/re-holds the
successor. Unknown/changed policy or inputs are not repaired from stale staged
bytes merely because the expected after bytes already exist.

## Empty raw evidence

A ledger ENOENT is absence; a present zero-byte regular ledger is corrupt.
Quarantine preserves its exact raw bytes with
`RawRef(bytes=0,sha256=SHA256(empty))`. Only the inventory's raw ledger/raw
opaque members use RawRef. Normal Ref, JSON records, snapshots and Pin byte
bindings remain nonempty. Raw refs retain the same finite byte bound,
digest/size checks and private descriptor protections. They are never decoded as
metadata or used as successful initialization proof. Unreadable/unsafe sources
remain invalid; no zero-length sentinel means absent.

## Intent publication and commit checks

The ledger is atomically replaced when an intent is published, and `before` is
not a parent artifact, so after a crash between intent and commit the
predecessor no longer exists. Checks therefore split in two:

| Phase                               | Checks                                                                                                                                                                                                                                                                                                                                                           |
| ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Intent publication, once            | Every source-dependent rule: `wal.before == D(source)`, `prior_release`, the [generation rule](ingress-recovery-authority.md#generation-rule), root retention, policy routes, plus every intent-local rule. The source is the committed ledger read under the holds lock; the journal's compare-and-swap proves it is still current when the intent replaces it. |
| Commit, and replay of a pending WAL | Intent-local rules only: structure and closure, authorization of every step, all steps complete, proof freshness against the intent's own state, and the ledger on disk byte-identical to the pending intent being committed (journal CAS).                                                                                                                      |

Invariant: the journal writes a ledger with non-null WAL in exactly two
holds-locked CAS modes: publishing a new intent through the one publication
function, and a checkpoint that raises `wal.next` by one with every other byte
of the record identical. A pending intent on disk is trusted to have passed
publication checks for that reason alone.

A publication source is one of: a decoded committed ledger; a decoded pending
ledger it supersedes; `before: null` first initialization, which checks absence
and its initialization authority instead of a source; or the raw corrupt bytes
quarantined by `repair(action: "quarantine")`, where `wal.before` is SHA256 of
those bytes and nothing is decoded.

Commit-time admission rules, checked from the intent alone:

| Rule          | Exact check                                                                                                                                                             |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Cleared holds | The cleared marker and canonical pins equal those of the proof's held fingerprint                                                                                       |
| Boot          | `admission.boot` equals the proof's boot                                                                                                                                |
| Scope         | Derived: authority `resume` or owner `steady` gives `all-clear`; automatic `activation`, `public-secret` or `contract-refusal` gives `public`; anything else is refused |
| `reserve`     | Fixes kind, attempt, authority, scope and boot; only `controller` is free                                                                                               |
| `bind`        | Carries boot, attempt, authority, controller and scope; `job`, `invocation`, `gate` and the issue/expiry times are free within the wire bound                           |
| `admit`       | Carries boot, attempt, authority, invocation and scope                                                                                                                  |

The scope mapping follows
[ownership](ingress-recovery-ownership.md#secret-identities-and-candidate-consumption)
and the wire `Scope` rule: steady and explicit resume reopening use all-clear;
automatic activation and secret release use the public deploy/restore gates. A
`contract-refusal` owner reopening automatically reopens a deploy-level fence,
so public is right; reopening it by resume is all-clear because `resume` wins.

A pending intent that fails an intent-local rule at commit or replay is never
committed or repaired from stale bytes. If its `live_refs` closure is valid,
emergency closure re-holds and a superseding unowned/forbidden blocked manual
ledger keeps that complete closure. If the closure itself is invalid, apply the
emergency fence above: revoke permits, keep or write the physical canonical
fence, stop edges and leave the broken ledger on disk for
`ingress repair-ledger`. The wire schema does not change; see
[proofs](#intent-publication-proofs).

## Intent publication proofs

For the [commit checks](#intent-publication-and-commit-checks):

- Enumerate every ledger writer in code; only the publication function and the
  `wal.next` +1 checkpoint, both under the holds lock and journal CAS, write a
  ledger with non-null WAL. A checkpoint that changes any other byte fails.
- A pending intent failing an intent-local rule with a valid closure is
  superseded by an unowned/forbidden blocked manual ledger keeping that closure.
- A pending intent with an invalid closure leaves the broken ledger in place
  under the physical fence, permits revoked and edges stopped.
- Each source kind publishes correctly: committed, pending (supersession),
  `before: null` initialization and quarantine of raw corrupt bytes with
  `wal.before` equal to their SHA256.
- A crash between publication and commit replays using only intent-local rules,
  with the predecessor gone; a stale source fails the CAS and publishes nothing.

## Concrete crash vectors

| Vector                                                                                | Required outcome                                                                                                                  |
| ------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| WAL null with live held pins                                                          | Shared closure keeps them; GC cannot delete current witnesses.                                                                    |
| A root only in an earlier/later work/quarantine step or retain/discharge detail       | Same closure protects all before/pending/after payloads and roots, including after cursor advancement.                            |
| A to B to C supersession and duplicated effects                                       | All still-live roots survive; deduplication is deterministic; no parent chain or cursor-based pruning.                            |
| Proposed closure exceeds a bound                                                      | No workflow effect; emergency fence preserves old record/artifacts rather than truncating.                                        |
| Valid takeover or activate, interrupted before/after mode/ledger writes               | Only exact permitted policy increase; retry matches same proof/identifiers; no extra start/budget.                                |
| Current secret bytes already after, but role/consumer/loopback fails                  | No cursor advance; pending reconcile under exact approval, or a superseding close when approval changed; never a successful skip. |
| Two equal secret effects; crash after after-write but before cursor                   | Both replay positions require live proof; committed bytes alone cannot finish either.                                             |
| Present empty ledger                                                                  | Corrupt raw evidence is retained with empty digest/size zero; never absent/default.                                               |
| Reboot before runtime election                                                        | No legacy/enabled startup until the root initializer publishes a matching current-boot election.                                  |
| Crash before blocked projection directory sync                                        | Only fully prior durable state may survive; no selected writer has run.                                                           |
| Reboot after blocked sync, receipt/state/projection publication or before re-election | Blocked/mismatched selection never opens; a rebuilt enabled election still requires a fresh owned permit.                         |
| Oldest bridge rollback with enabled, missing or corrupt projection                    | Respect enabled fence or deny; never legacy fallback.                                                                             |
| Updater pointer or helper replaced, crash before projection update                    | Election stays withdrawn; digest mismatch publishes none; gates deny until install completes.                                     |

Pure shape fixtures are separate from the executed simulated crash/replay model.
Neither substitutes for actual descriptor, filesystem crash or systemd 252 host
proofs. Review and publish this correction through the same compatibility gate.
