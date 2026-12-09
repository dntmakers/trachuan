# Ingress recovery alias ownership and discharge

This note owns which unresolved work may change the same file, when a retained
work root counts as accounted for, the check every `discharge` passes, when the
updater discharges, operator repair of a root whose alias or gate no longer
proves, and the rule for writers outside the ledger. The
[executor](ingress-recovery-executor.md) owns the alias table and the replay
outcomes; [replay](ingress-recovery-replay.md) owns `live_refs` and the secret
replay protocol; [authority](ingress-recovery-authority.md#event-rules) owns the
event table.

## One unresolved mutation per alias

A mutation is a `file` effect, on its `target` alias, or a `secrets` effect, on
alias `<partition>-secrets`. `unit` and `install` effects mutate no alias, and
neither does a quarantine root: its inventory members are opaque retained bytes
that never run. The alias groups of a ledger are, per alias, the distinct
mutations (equal effect values count once) of every work root that `live_refs`
reaches: `state.roots`, WAL step roots, `retain.roots` and discharge roots.

Each alias group holds one mutation, or has one of these two shapes:

| Shape         | Alias                                                   | Members                                                                                                                              | Only member that may run                                                                                          | Accounted for when the alias reads |
| ------------- | ------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| Mode pair     | `deploy-mode`                                           | The effects of the fixed forward and inverse roots of [compensation](ingress-recovery-compensation.md#aborted-activate-compensation) | Forward only as `transfer.route=activate`; inverse only under `repair(action: "reconcile")` while forward is live | `verify\n`                         |
| Secrets chain | `public-secrets`, `portal-secrets`, `connector-secrets` | Two or more `secrets` effects in one order in which each effect's `before` equals the previous effect's `pending`                    | The head, the last effect of that order                                                                           | The head's `after`                 |

A secrets chain is the
[secret supersession](ingress-recovery-replay.md#secret-effect-replay). It forms
only while an older effect's partition reads that effect's `pending` snapshot
after its approval changed, the one state that neither replay nor accounting can
finish for it. An older effect left at `before` or `after` is accounted for, so
it is discharged before the newer effect is staged and never joins a chain.
Every other change of an alias waits for the
[discharge](#when-the-updater-discharges) of the alias's current mutation: a
journal transfer whose source still keeps an older `state` root is refused until
that root is discharged.

The rule exists because accounting reads live bytes. Once a newer mutation of an
alias lands, an older mutation's `before` and `after` are no longer observable,
so the older root could never be discharged and would keep one of the eight root
slots until operator repair.

Executable checks:

- `live_refs` builds the alias groups after its traversal and returns
  `Invalid("<alias> has more than one unresolved mutation")` for any other
  group. Every caller therefore sees it: intent publication refuses the intent,
  a pending intent with such a closure takes the
  [invalid-closure fence](ingress-recovery-replay.md#intent-publication-and-commit-checks)
  at replay, and GC and release pruning abort.
- A chain order is valid only when it is unique: each member has at most one
  predecessor and one successor, exactly one member has no predecessor and one
  has no successor, and following successors from the first reaches every
  member. A branch or a cycle is the same `Invalid`.
- `authorize` refuses a `work` step that names a chain member other than the
  head with `Refused("only the newest secrets effect of a partition runs")`. The
  forward and inverse rules for the mode pair are unchanged.

## Accounting for a retained root

For a `discharge`, the executor reads every alias that a named root mutates
through its alias reader (`Effects.current`: safe descriptors, owner, mode and
size checks) under the deploy and backup locks, and passes
`DischargeChecks(observed, committed)` to the reducer:

- `observed` maps each alias to the `Ref` of its current bytes, or to null for
  true absence. An alias that cannot be read safely is left out, and no root
  that mutates it can be discharged.
- `committed` is the exact pending ledger bytes whose journal commit produced
  the discharge source, when the same process has just made that commit, and
  null otherwise. The reducer requires `commit(committed)` to equal the source
  bytes. A root is completed by that commit when every effect index of the root
  is a `work` step of its WAL.

A root is accounted for when each of its effects is:

| Effect                     | Accounted for when                                                                                                                                                                                                                                                                                                                                              |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `file`, alone on its alias | `observed` is its `after`, or its `before` (absence when `before` is null). A write is one atomic rename, so the effect either completed or never applied.                                                                                                                                                                                                      |
| `secrets`, alone           | `observed` is its `after`, or its `before` (absence when null). `pending` is reconciliation in flight: the root is replayed under `repair(action: "reconcile")`, or, when its approval changed, a chain head is staged.                                                                                                                                         |
| Mode pair, secrets chain   | The group's row above; every member is discharged in the same `discharge`.                                                                                                                                                                                                                                                                                      |
| `unit`, `install`          | Its root is completed by `committed`; or the same `discharge` names a root completed by `committed` from a `repair(action: "signed-install")` WAL whose effects are exactly `install`, `unit(reload-manager)` and `unit(reset-caddy)` with one gate, since that install rewrites every file and manager state an older `unit` or `install` effect could change. |

At publication, a `discharge` needs every named root in the source's
`state.roots`, every member of each alias group a named root touches named too,
and every named root accounted for; otherwise
`Refused("discharge names a root that is not accounted for")`. `DischargeChecks`
replaces `CompensationChecks`: the mode pair reads `observed["deploy-mode"]`. A
quarantine root is accounted for only by
[`ingress reconcile-quarantine`](ingress-recovery-bootstrap.md#closed-recovery-of-a-corrupt-ledger).

## When the updater discharges

1. Right after the executor commits a WAL with `work` steps, in the same process
   and before it returns, it publishes and commits one `discharge` of every root
   then accounted for, with `committed` set. No writer of an alias runs in
   between, because the updater runs every writer in one process under the
   deploy lock.
2. Every updater run, after WAL replay and before hold reconciliation
   ([run order](ingress-recovery-closure.md#updater-run-order)), discharges
   every root that `observed` alone accounts for.

A crash between a commit and step 1 leaves `unit` and `install` roots that only
`committed` accounts for: the next run that owns the ledger re-executes such a
root under `repair(action: "reconcile")`, whose effects are idempotent and
within the [replay bound](ingress-recovery-executor.md#replay-bound), then
applies step 1. A root that stays unaccounted for (a secrets partition at
`pending`, an alias in no accepted state) keeps its slot until replay, a chain
head or [evidence root repair](#evidence-root-repair) accounts for it.

## Evidence root repair

Replay under `repair(action: "reconcile")` follows the ordinary replay table, so
an alias that matches no accepted state, or a gate that no longer proves, would
fail again. Two explicit root actions, under deploy, backup and holds locks
while the ledger is `blocked: "evidence"`, account for such an effect; neither
grants an opening, and the
[evidence blocker exit](ingress-recovery-bootstrap.md#blocker-exits) (phase one,
takeover and resume) still follows.

- Alias:
  `trachuan-deploy ingress repair-alias <root> <effect> --expect-observation <sha256>`
  for a `file` or `secrets` effect of a root in `state.roots` whose alias is in
  no accepted state. The observation is the SHA-256 of the entry's lstat type,
  owner, mode and size plus its bytes up to the alias limit. It renames the
  entry to the root-only sibling `.<name>.evidence-<sha256>`, kept for
  inspection and never read again, and syncs the directory. Then it writes
  itself, from true absence with no-replace and from the retained objects, the
  alias's restore payload: `verify\n` for `deploy-mode`; for a `secrets` effect
  the `pending` snapshot of its alias's newest `secrets` effect (the chain head
  when a chain exists), so that effect's own replay finishes the reconciliation;
  for any other `file` effect its `before`, or nothing when `before` is null.
  This is the one write to an owned alias outside the executor
  ([writers outside the ledger](#writers-outside-the-ledger)). A rerun that
  finds the sibling with the observed digest and the alias absent or holding the
  restore payload continues from there. A `file` effect is then
  [accounted for](#accounting-for-a-retained-root) and discharged; the newest
  `secrets` effect is replayed under `repair(action: "reconcile")` and its alias
  group discharged at its `after`.
- Gate: a `unit` or `install` effect whose gate fails is accounted for by a
  later committed `repair(action: "signed-install")` whose own gate proves
  against current evidence and whose root runs `install`, then
  `unit(reload-manager)`, then `unit(reset-caddy)`. That install rewrites every
  file and manager state the old effect could have changed, so one `discharge`
  removes the old root as safely superseded together with the completed
  signed-install root.

## Writers outside the ledger

While a ledger exists, every writer of an alias file outside the executor first
reads the ledger under the holds lock and computes
`owned_aliases(ledger, resolver)`, the aliases of every alias group of its
`live_refs`. When its alias is owned it writes nothing and fails with the fixed
reason `ingress work owns <alias>`; an unreadable ledger, unknown ledger
presence or an invalid closure owns every alias. These writers are the
`state.json` saves (activation journal steps, `Activator.recover`, bootstrap),
`Contracts.sync`, the three secret-state writers and the bootstrap deploy-mode
write. Without the check an ordinary write would turn an accounted-for root into
an alias in no accepted state, and so into `blocked: "evidence"`. The restore
write of [evidence root repair](#evidence-root-repair) is the one exception.
With no ledger nothing is owned, so a host before enablement runs unchanged.

## Proofs

- Two `state` mutations, a third `deploy-mode` effect beside the mode pair, two
  secrets effects linked through `before` or `after`, a branch and a cycle each
  make `live_refs` invalid: publication refuses, and replay of such an intent on
  disk fences.
- A chain linked through `pending` publishes; a step on a member other than the
  head is refused; after the head commits its `after`, one `discharge` of the
  whole chain commits.
- A journal transfer over an older `state` root is refused before that root's
  discharge and publishes after it.
- Each accounting row accepts its accounted-for states and refuses the others; a
  `discharge` that splits an alias group, names a root whose alias was not read,
  or carries `committed` bytes that do not commit to the source is refused.
- A `unit` root completed in the WAL just committed is discharged at once; after
  a crash before that discharge it stays until it is re-executed; a completed
  `signed-install` root discharges an older `unit` or `install` root with it.
- Each writer outside the ledger refuses an owned alias and writes nothing, and
  writes as before when no ledger exists.
