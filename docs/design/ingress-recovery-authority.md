# Committed ingress authority and cancellation

This completes [wire encoding](ingress-recovery-wire.md) and
[replay](ingress-recovery-replay.md) and
[election](ingress-recovery-election.md). Retained bytes, intended state and
committed admission authority are different facts. No pending effect grants
permission merely because its payload or proposed policy is reachable.
[Activate compensation](ingress-recovery-compensation.md) owns how a superseded
activate is undone.

## Pending WAL authority

Every WAL records `prior_release: enum(automatic,operator,forbidden)`. For a
stable predecessor it is that predecessor's release. For a non-null WAL
predecessor it remains that WAL's prior_release, not its intended state.release.
This carries the last committed frontier through arbitrary nested supersession.
The `before` digest cannot replace this value: it contains no predecessor bytes.
First independently authorized initialization uses forbidden as the conservative
frontier because no committed ledger exists; null before never grants
initialization on its own. Exact replay may finish that intent; supersession
inherits forbidden.

### Episode per event

Kept preserves `(id, attempts, known)` exactly. A new episode has a fresh id,
`attempts: 0` and `known: true` unless stated. `stability` is null in every
phase other than `open`, so an ended episode is visible only on the `open`
predecessor of the event that leaves it.

| WAL kind and detail                                                                                                                  | Episode                                                                                                            |
| ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------ |
| First initialization (`before` null, ordinary or `enablement`)                                                                       | New episode when history is validated; `attempts: 3`, `known: false` when it is not                                |
| `close` (assertion, failure, steady) and `clear(kind: "manual")`                                                                     | Kept, unless the predecessor's stability was `stable` (episode ended), then new; the successor's stability is null |
| `verify`, `clear(kind: "owned")`, `launch`, `bind`, `admit`, `discharge`                                                             | Kept                                                                                                               |
| `reserve`                                                                                                                            | Kept except `attempts` increases by one                                                                            |
| `health`                                                                                                                             | Kept; stability recorded; `stable` ends the episode for the next `close` or manual `clear`                         |
| `retry`                                                                                                                              | New episode: fresh id with `attempts: 0` and `known: true`                                                         |
| `transfer` takeover, and recovery, rollback or fix-forward with `known: false` or an unchanged serving target                        | Kept; stability null                                                                                               |
| `transfer` recovery, rollback or fix-forward with `known: true` and `serving_target(detail.target) != serving_target(detail.source)` | New episode (fresh id, attempts 0, known true); stability null                                                     |
| `transfer.route=activate`                                                                                                            | Kept; stability preserved                                                                                          |
| `repair(action: "quarantine")`                                                                                                       | New episode, `attempts: 3`, `known: false`                                                                         |
| `repair` (reconcile, diagnose, signed-install)                                                                                       | Kept                                                                                                               |

### Event rules

This is the one per-event table, column for column with the reducer's transition
table. Anything it does not allow is refused. "kept" is byte-equal to the
source; "cap" is the effective policy, never higher; "links" means the WAL's
hold steps set the pins; "proof" says whether a fresh verification proof is
required (`always`) or only for a `verified` target (`verified`).
`serving_target` is defined in
[pull deployment](pull-deployment.md#failure-and-recovery).

Sources and target phases:

| Event                                          | Source                                                                                                                                                                                                                                                                                       | Target phase                                                                                                                            |
| ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| First initialization                           | No ledger                                                                                                                                                                                                                                                                                    | Unowned/forbidden `held`, or `blocked: "evidence"` under the evidence entry guard; never `budget`, `capacity`, `manual` or `quarantine` |
| Enablement close                               | No ledger, the exception below                                                                                                                                                                                                                                                               | Activation `held`                                                                                                                       |
| `repair(quarantine)`                           | Raw corrupt bytes                                                                                                                                                                                                                                                                            | Unowned/forbidden `blocked: "quarantine"`                                                                                               |
| `close`                                        | Committed or pending, any phase or blocker                                                                                                                                                                                                                                                   | `held`, or `blocked`                                                                                                                    |
| `clear(manual)`                                | Committed, no blocker or `blocked: "manual"`                                                                                                                                                                                                                                                 | `blocked: "manual"`                                                                                                                     |
| `verify`                                       | `held` or `verified`, no admission                                                                                                                                                                                                                                                           | `verified`                                                                                                                              |
| `reserve`                                      | `verified`, no admission                                                                                                                                                                                                                                                                     | `verified`                                                                                                                              |
| `clear(owned)`                                 | `verified`, reserved                                                                                                                                                                                                                                                                         | `open-pending`                                                                                                                          |
| `launch`                                       | `open-pending`, reserved                                                                                                                                                                                                                                                                     | `opening`                                                                                                                               |
| `bind`                                         | `opening`, reserved                                                                                                                                                                                                                                                                          | `opening`                                                                                                                               |
| `admit`                                        | `opening`, bound                                                                                                                                                                                                                                                                             | `open`                                                                                                                                  |
| `health`                                       | `open`                                                                                                                                                                                                                                                                                       | `open`                                                                                                                                  |
| `retry`                                        | Owned; `held` or `verified` without a reservation, or `blocked: "budget"`; attempts exactly 3                                                                                                                                                                                                | Same phase, or `held` from `blocked`                                                                                                    |
| `discharge`                                    | Any phase or blocker                                                                                                                                                                                                                                                                         | Same                                                                                                                                    |
| `repair` (reconcile, diagnose, signed-install) | `held` or `blocked`                                                                                                                                                                                                                                                                          | Same                                                                                                                                    |
| `transfer` takeover                            | Unowned `verified`                                                                                                                                                                                                                                                                           | `verified`                                                                                                                              |
| `transfer` activate                            | `open`                                                                                                                                                                                                                                                                                       | `open`                                                                                                                                  |
| `transfer` recovery, rollback, fix-forward     | Non-blocked `held` or `verified`; or owned `blocked: "budget"` with `episode.known` true, valid `live_refs` within bounds and `serving_target(detail.target) != serving_target(detail.source)`; and the executor's `JournalTransferChecks(route, state_matches_source, route_accepted)` pass | `held` or `verified`                                                                                                                    |

Fields per event:

| Event                                          | generation | owner                                                                                                                                                                | release                                                                                 | blocked                                                                                                                                                                                                          | episode                                                                                                                             | stability                                                                   | proof                                             | holds                           | verification                                     | refusal                                                                   | admission | roots                                                         |
| ---------------------------------------------- | ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- | ------------------------------------------------- | ------------------------------- | ------------------------------------------------ | ------------------------------------------------------------------------- | --------- | ------------------------------------------------------------- |
| First initialization                           | mint       | unowned                                                                                                                                                              | forbidden                                                                               | null, or `evidence` by guard                                                                                                                                                                                     | new (attempts 3, known false if history unknown)                                                                                    | null                                                                        | -                                                 | links                           | null                                             | null                                                                      | null      | empty                                                         |
| Enablement close                               | mint       | activation                                                                                                                                                           | per exception                                                                           | null                                                                                                                                                                                                             | new                                                                                                                                 | null                                                                        | -                                                 | links (claim pins)              | null                                             | null                                                                      | null      | empty                                                         |
| `repair(quarantine)`                           | mint       | unowned                                                                                                                                                              | forbidden                                                                               | `quarantine`                                                                                                                                                                                                     | new, attempts 3, known false                                                                                                        | null                                                                        | -                                                 | `none`                          | null                                             | null                                                                      | null      | exactly the quarantine step roots                             |
| `close`                                        | mint       | kept, or set to `unowned`, `steady` (only with cause `steady` from an `open` source), `public-secret` or `contract-refusal`; never newly `bootstrap` or `activation` | cap                                                                                     | keeps the source reason, or sets `budget`, `evidence`, `capacity` (entry guards) or `manual` (commit failure); null only as the phase-one close of a [blocker exit](ingress-recovery-bootstrap.md#blocker-exits) | kept, new after a `stable` predecessor; attempts 3 when the [replay bound](ingress-recovery-executor.md#replay-bound) sets `budget` | null                                                                        | -                                                 | links                           | null                                             | null, kept, or a new ref only when the target owner is `contract-refusal` | null      | full closure, plus the inverse root after an aborted activate |
| `clear(manual)`                                | mint       | unowned                                                                                                                                                              | cap                                                                                     | `manual`                                                                                                                                                                                                         | kept, new after a `stable` predecessor                                                                                              | null                                                                        | -                                                 | WAL steps (to `none`)           | null                                             | kept                                                                      | null      | full closure                                                  |
| `verify`                                       | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | always                                            | kept                            | set                                              | kept                                                                      | null      | source roots plus the WAL step roots                          |
| `reserve`                                      | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | attempts +1                                                                                                                         | null                                                                        | always                                            | kept                            | kept                                             | kept                                                                      | reserved  | kept                                                          |
| `clear(owned)`                                 | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | always                                            | WAL steps (cleared)             | kept                                             | kept                                                                      | kept      | kept                                                          |
| `launch`                                       | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | always                                            | kept                            | kept                                             | kept                                                                      | kept      | kept                                                          |
| `bind`                                         | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | always                                            | kept                            | kept                                             | kept                                                                      | bound     | kept                                                          |
| `admit`                                        | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | always                                            | kept or `none`                  | kept                                             | kept                                                                      | admitted  | kept                                                          |
| `health`                                       | kept       | kept                                                                                                                                                                 | cap                                                                                     | null                                                                                                                                                                                                             | kept                                                                                                                                | none to observed, or observed to stable (same boot, invocation, `first_ms`) | always                                            | kept or `none`                  | kept                                             | kept                                                                      | kept      | kept                                                          |
| `retry`                                        | kept       | kept (owned)                                                                                                                                                         | kept                                                                                    | null                                                                                                                                                                                                             | new                                                                                                                                 | null                                                                        | fresh whenever a proof is present, in `held` too  | kept                            | kept                                             | kept                                                                      | null      | kept                                                          |
| `discharge`                                    | kept       | kept                                                                                                                                                                 | cap                                                                                     | kept                                                                                                                                                                                                             | kept                                                                                                                                | kept                                                                        | -                                                 | kept                            | kept                                             | kept                                                                      | kept      | source minus discharged                                       |
| `repair` (reconcile, diagnose, signed-install) | kept       | kept                                                                                                                                                                 | cap                                                                                     | kept                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | -                                                 | kept                            | kept                                             | kept                                                                      | null      | exactly source roots plus the WAL step roots                  |
| `transfer` takeover                            | mint       | per route                                                                                                                                                            | per route                                                                               | null                                                                                                                                                                                                             | kept                                                                                                                                | null                                                                        | always                                            | kept (the exact phase-one pins) | rebound                                          | kept                                                                      | null      | kept                                                          |
| `transfer` activate                            | kept       | per route                                                                                                                                                            | per route                                                                               | null                                                                                                                                                                                                             | kept                                                                                                                                | kept                                                                        | always                                            | kept                            | per route: fresh steady/activate/preserved proof | kept                                                                      | kept      | kept                                                          |
| `transfer` recovery, rollback, fix-forward     | mint       | kept; `steady` becomes `activation` when the target journal is `started` and the source journal is absent or terminal                                                | target-changing: kept effective release; every same-target transfer: capped at operator | null                                                                                                                                                                                                             | new when known and target-changing, else kept                                                                                       | null                                                                        | present: fresh whenever the landing is `verified` | links                           | rebound, or null when landing `held`             | kept                                                                      | null      | full closure plus journal roots                               |

Notes on the strict readings. First initialization, the enablement close and
`repair(quarantine)` start with null refusal, and the first two with no roots:
Rule B leaves no pending secret or journal work before the enablement close, and
journal roots arrive later by transfer. Only a `close` to a `contract-refusal`
owner records a new refusal. Bootstrap and activation ownership come only from
takeover, the enablement close and a journal transfer from `steady`, never from
a `close`. Every landing in `verified`, for every event, needs a fresh proof.

`JournalTransferChecks(route, state_matches_source, route_accepted)` is what the
executor asserts and the reducer cannot see: the live `state.json` digest equals
`detail.source`, and the route's
[anti-replay acceptance](pull-deployment.md#failure-and-recovery) holds
(recovery: `journal.target` recorded in failed; fix-forward: a newly accepted
higher sequence not in failed; rollback: a newly accepted rollback authorization
consumed). Together with the wire binding of `detail.source` and `detail.target`
to the one `state` file effect, a flapping release cannot name another target to
reset its budget without changing `state.json`. A stale reservation (for example
a prior-boot reserved admission) is never re-verified or retried in place: a
`close` re-holds it and the next attempt starts from `verify`. While stable, the
timer's health observations write nothing. A blocked ledger other than `manual`
cannot take a manual clear; it leaves only through the blocker exits. A
target-changing recovery, rollback or fix-forward leaves an owned exhausted
budget unattended; a same-target transfer or `known: false` still needs
`ingress retry`.

### Reserve release by authority

A `reserve` checks its `Authority` against the effective release, the stricter
of `prior_release` and intended `state.release` while its WAL is pending.
Anything the table does not allow is refused. Scope is derived separately by the
[commit-time scope rule](ingress-recovery-replay.md#intent-publication-and-commit-checks).

| `Authority.kind` | Effective release that may reserve | Effective release that refuses |
| ---------------- | ---------------------------------- | ------------------------------ |
| `automatic`      | `automatic`                        | `operator`, `forbidden`        |
| `resume`         | `operator`, `automatic`            | `forbidden`                    |

### Enablement-owned first initialization

This is the one exception to the forbidden first-initialization frontier. Exact
precondition, all required: no ledger exists (ENOENT under validated ancestors);
`CapabilitySelection.mode` is `enabled`; a valid
[enablement claim](ingress-recovery-enablement.md#claim-record-and-witnesses)
exists, both live deploy-hold paths are its pins' inodes with `st_nlink` 2; and
the claim's pin bytes were never written in place; and either
`CapabilitySelection.manifest` equals the claim's `manifest` and the activation
candidate (forward case, committed right after election step 4), or
`CapabilitySelection.manifest == claim.manifest == journal.target` with
`journal.status` `started` and `journal.step` `preparing` while that journal's
refusal path restores `journal.previous` (recovery case). Then the first
initialization `close` (detail cause `enablement`) uses owner `activation` and
the release an ordinary activation of that candidate gets under the current
`/etc/trachuan/deploy-mode` read at first initialization (automatic, or operator
while in verify mode), never higher; an unreadable or unknown deploy-mode means
operator. It consumes the claim and creates `held` only. Opening still needs
fresh verification, a reserved attempt from the episode budget and the normal
admission; the claim grants no release by itself. It covers only that
deploy-hold: operator, restore and private holds and any pre-existing
deploy-hold stay unowned/forbidden. Every other path, including fresh-host
bootstrap, and any unprovable claim uses the forbidden frontier above.

### Pending policy and aborted closes

While WAL exists, the effective inherited policy is the stricter of
`prior_release` and intended `state.release`, with
`forbidden < operator < automatic`. This rejects uncommitted increases while
honoring immediate conservative withdrawal. No pending record is a stable
verification/admission grant. All timer, failure, supersession and replay paths
use the same effective-policy function; none copies raw state.release as prior
authority. When WAL commits null, state.release becomes the committed frontier.

A close over a pending ledger keeps that state's owner, the only one the reducer
sees, or is `unowned` when its capped release is `forbidden`: an aborted
takeover closes unowned/forbidden, an aborted activate `steady`/`operator`.
Operator/automatic closure retains only its conditional negative-hold ownership
and effective policy, clears proposed verification/admission grants and
preserves the complete live closure and spent attempts. It cannot finish a
superseded takeover on behalf of the old request. A newer stricter assertion
remains stricter through another pending close.

After [compensation](ingress-recovery-compensation.md) restores `verify\n`, an
aborted activate leaves `steady` owner, `operator` release and verify mode, a
combination no other path produces. It has no unattended exit: steady recovery
needs activate mode and an admitted `open` source, and an automatic reservation
needs `automatic` release ([reserve table](#reserve-release-by-authority)), so
no timer run reserves, clears or starts for it. `ingress resume` refuses it,
since the close leaves no current verification nonce, and `ingress activate`
refuses it, since it is not an admitted `open` source. Its one exit is the
operator sequence of the
[manual blocker](ingress-recovery-bootstrap.md#leaving-blocked-manual): phase
one closes it into unowned/forbidden `held`, then `ingress takeover` and
`ingress resume` reopen it, and only from that new admitted `open` may the
operator run `ingress activate` again. When the source had spent its attempts,
the close lands in owned `blocked: "budget"` instead; `ingress retry` first
moves it to owned `held` with a new budget, and the same sequence follows.

## Generation rule

This is the one home for generation changes. Source-dependent checks of this
rule run once, at intent publication
([commit checks](ingress-recovery-replay.md#intent-publication-and-commit-checks)).
A fresh `generation` and `transaction` are minted only by: first initialization,
every `close` (new failure/assertion, steady-recovery acquisition, emergency
supersession), a manual `clear` (so an in-flight job's post-effect generation
check fails), the `transfer` routes takeover, recovery, rollback and
fix-forward, and `repair(action: "quarantine")`, whose corrupt predecessor has
no valid state. `verify`, `reserve`, owned `clear`, `launch`, `bind`, `admit`,
`health`, `retry`, `discharge`, the other `repair` actions and
`transfer.route=activate` keep it; an unchanged refusal observation writes
nothing. A `Verification` or permit counts only while its `generation` equals
the ledger's. Only takeover and journal transfer carry a proof forward,
rebinding it to the successor generation. An owned clear changes holds, not
generation: the proof keeps its held `holds` fingerprint, required to equal
`D(state.holds)` only in `held` and `verified`, while cleared holds keep the
same marker/canonical pins through admission. Activate requires
`state.verification.generation == state.generation`; any minting event in
between ends that admitted operator source, and activate refuses until a new
verify, resume and admission.

## Exact policy increases

Ordinary successors keep the effective policy or tighten it after withdrawing
runtime permission. Only these committed increases exist:

| Route    | Exact source, proof and successor                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| takeover | Explicit root request; stable verified unowned/forbidden source with phase-one nonce, exact observation/state/manifest/receipt/floor/identities/generation/pins. Rebind to fresh generation/transaction and bootstrap/activation operator-only owner; keep budget/live refs. The exact phase-one held pins are kept; never clear/start. Pending WAL still inherits forbidden on interruption.                                                                          |
| activate | Explicit conditional root `ingress activate <nonce> --expect-generation <generation>` from stable admitted operator source. Same current boot/invocation still runs; fresh signed target/consumer/provision/loopback/edge proofs, all other holds clear and no unresolved work. Source mode is verify. The one authorized mode-file effect writes activate; owner becomes steady/automatic without another start or budget reset. Pending WAL still inherits operator. |

Both routes have `detail.source == detail.target == detail.verification.state`:
phase one already committed deployment state, so neither route changes that
file. For takeover, the successor proof rebinds generation/hold ownership while
retaining its verified bootstrap/journal inputs. Activate mints a fresh
Verification nonce with `purpose=steady`, `mode=activate`, `history=preserved`
and the same unchanged deployment-state Ref. It revalidates every independent
input and current admission, and its source proof must match the current
generation under the [generation rule](#generation-rule).

A source proof with history=new-baseline stays historical evidence of how that
state was created. It remains operator-only before admitted activate; it does
not force the fresh steady proof to keep new-baseline forever. Unowned sources
remain forbidden until takeover. No ordinary rebind changes purpose/history to
bypass these rules. Source and fresh successor proofs remain live through
commit/abort.

Stopped/prior-boot operator admission first needs explicit resume in verify
mode. Timers and raw mode-file edits never synthesize activate. Duplicate
committed requests may return a read-only match only when current
identifiers/evidence prove completion; otherwise report stale, never rerun a
policy increase.

## Retention is not an execution queue

`live_refs` protects every referenced root/payload/pin, including all steps
around the cursor. `state.roots` is a retained unresolved-obligation set, not
permission to iterate and execute all effects. Only steps in the current
authorized WAL may run, after that event's guards and identity checks. A
retained old WAL, proof or root cannot authorize its former effect after
supersession.

Pending activate may have intended `phase=open,state.roots=[]` while its mode
root is reachable only through WAL steps/retain. This is the sole transient mode
work for that proposed open; non-null WAL still grants no stable automatic
policy. It does not violate stable open's empty-work invariant. The mode root
must contain exactly one file effect for deploy-mode with exact bytes `verify\n`
to `activate\n`. No other event may execute a file effect writing activate under
selected v1.
