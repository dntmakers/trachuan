# Ingress edge closure

This note owns the one rule that stops the public edges whenever a hold, the
ledger or a run's own closer says closed, the one function that enforces it, the
hold commands' ledger rules and the order of the updater's startup steps. The
[gate](ingress-recovery-packaging.md#gate-only-helper) denies a start; this rule
covers edges that are already running, which a start gate never sees.

## Edge closure invariant

Caddy may keep running only while all of these hold:

1. The capability projection reads as `legacy` or `enabled`.
2. No public hold exists: canonical `/srv/trachuan/state/deploy-hold` or
   `restore-hold`, marker `holds/restore-hold`, and outside `legacy` also marker
   `holds/deploy-hold`. This is the gate's public scope; operator and private
   holds never stop Caddy.
3. With `enabled`, or with a ledger present or of unknown presence, the ledger
   reads and decodes and its `state.phase` is `open`. A pending WAL counts by
   its intended state, so a pending `close` already says closed.

When any condition fails or cannot be read, both edges stop. Otherwise, when the
connector's `check` gate would deny (any entry under `holds/`, or an unreadable
holds directory), the connector alone stops.

## Enforcement point

One function, `ensure_edges_closed(forced)`, enforces the invariant. It reads
the holds directory, projection and ledger without taking a lock, adds the
`forced` edges, and stops each required edge with one bounded verified stop (the
interrupted-install stop today): stop with job cancellation, then require
`ActiveState` `inactive` or `failed`, `MainPID` 0, `ControlPID` 0 and no running
container, a `LoadState` of `not-found` being already stopped. One predicate
(`unit_stopped`) is the proof. The running check before the stop reads only
`ActiveState` against the same `STOPPED_STATES`, because it decides only whether
to log `edges stopped`; the stop and the proof run either way. A unit that ends
`failed` after the stop, as the updater's own 10-second stop can leave Caddy
when `podman rm -f` kills it, is stopped; an `activating` unit (an automatic
restart) is not. An unproven stop raises `EdgeStopUnproven`. It never starts an
edge, writes a hold or changes the ledger, so it needs no lock and any caller
may repeat it. When it stops an edge that was running, the updater appends one
warning with step `holds` and message `edges stopped:` followed by `hold`,
`ledger`, `projection` or `unreadable`.

Every ingress warning is a deploy-log line, never a `result.json` entry: the
result writer's `append` writes one canonical JSON line
`{level:"warning",message,step,timestamp}` to `/var/log/trachuan/deploy.log`
([results and alarms](pull-deployment.md#results-and-alarms)) and syncs it.
`result.json` holds only the run's final outcome, which metrics and
[host watch](host-watch.md#signals) read, so a warning changes no deploy status,
metric or alert; the external uptime check
([observability](deployment.md#observability)) covers a Caddy left down.

| Caller                                                    | When                                                                                                                                                                                                  | `forced`                                         |
| --------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ |
| Updater run                                               | Step 2 of the [run order](#updater-run-order), before any other step can return early                                                                                                                 | None                                             |
| `trachuan-deploy hold set <name>`                         | After the short lock is released, whether the set succeeded or failed                                                                                                                                 | `deploy`, `restore`: both; `operator`: connector |
| `trachuan-deploy hold clear deploy` with a ledger present | After the manual clear commits                                                                                                                                                                        | None                                             |
| Executor, as its `stop_edges()` adapter                   | After a commit that lands `held` or `blocked`, and after the emergency fence                                                                                                                          | Both                                             |
| `trachuan-deploy bootstrap` on failure                    | After the election withdraws, only for a failure before verification completes and only if its single start opened Caddy; every hold stays ([rollout](ingress-recovery-rollout.md#bootstrap-seeding)) | `caddy`                                          |

A raised stop fails its caller: the updater run fails with step `holds` and
reason `edge stop unproven`, a failing bootstrap appends `; edge stop unproven`
(and `; election withdraw failed` for a failed withdrawal) to its own failure
reason, and a hold command exits nonzero after naming whether the hold itself
was written. Because every updater run repeats the check, a crash between a
commit or hold write and its stop leaves an edge running at most until the next
run: two minutes after boot (`OnBootSec=2min`), then one five-minute interval
(`OnUnitActiveSec=5min`) plus one interval for each run that finds the deploy or
backup lock busy. Meanwhile the Go server already answers 503 for any marker
([hold files](admin-portal-host.md#hold-files-and-locks)).

## Hold commands

Ledger presence is one no-follow lstat of
`/var/lib/trachuan-deploy/deploy-hold-ownership.json` through validated
root-owned ancestors: ENOENT is absent, any existing entry is present, and every
other result (an unsafe ancestor, `EACCES`, `EIO`) is unknown.

`hold set deploy` takes only the short lock, as an emergency path. With no
ledger the locked set replaces any other live deploy entry (a `clearing\n`
marker, legacy canonical bytes) with `held\n`, since neither is ever a pin; with
a ledger present or unknown it replaces nothing: it is the
[emergency fence](ingress-recovery-replay.md#one-total-reference-closure), after
revoking the permit, so a pin keeps its inode. When the locked set cannot run
(busy or unsafe lock, unsafe directory, I/O error), the command creates
canonical `held\n` outside the lock, only when absent and with no-replace,
whatever the ledger presence, then fails. A no-replace create never replaces a
pin. If it lands between an executor's hold steps, that step finds a foreign
entry and closes (a superseding close or `blocked: "evidence"`); it never opens,
and
[steady recovery](ingress-recovery-ownership.md#steady-open-reboot-and-retry-budget)
refuses any foreign hold. A later timer run therefore cannot reopen a host whose
emergency hold failed. Every set, of any name, then calls the enforcement point
with its `forced` edges and exits 0 only when both the set and the stop
succeeded. An interruption that is not an `Exception` (`KeyboardInterrupt`,
`SystemExit`) during the set still runs the no-replace fallback for `deploy` and
then one attempt of the enforcement point before the command re-raises it; an
interruption of that stop is re-raised as is.

`hold clear` with no ledger, and `hold clear operator|restore` always, is the
raw clear in [hold files](admin-portal-host.md#hold-files-and-locks): the ledger
owns neither of those holds. `hold clear deploy` with a ledger present runs the
`clear(kind: "manual")` WAL instead, under deploy, backup and holds locks: it
replays a pending WAL first, refuses while one stays pending or the ledger is
blocked other than `manual`
([event rules](ingress-recovery-authority.md#event-rules)), pins any live entry
it does not know as a superseding close does, and lands unowned/forbidden
`blocked: "manual"`, whose only exit is
[leaving blocked manual](ingress-recovery-bootstrap.md#leaving-blocked-manual).
With ledger presence unknown it refuses and writes nothing. No clear starts an
edge.

## Updater run order

Every updater run, under deploy and backup locks, starts in this order:

1. An interrupted install runs `secure_ingress`. Otherwise, when a ledger
   exists, the executor replays a pending WAL in full, with work effects outside
   the holds lock, then
   [discharges](ingress-recovery-discharge.md#when-the-updater-discharges)
   accounted-for roots; hold reconciliation then runs with the executor's
   reconcile hook, which only finishes hold steps, and the executor's deferred
   edge stop runs last. Unknown ledger presence or a refusal of any of these
   secures ingress and fails the run. With no ledger, hold reconciliation runs
   alone.
2. `edges_closed`: close the edges by the closure invariant and, for an
   updater-broken public closure or an unfinished updater reopen, set the deploy
   hold first ([closing](ingress-reopen.md#closing)); in `enabled` mode it sets
   no hold.
3. [Barrier resume](ingress-recovery-cutover.md#barrier-resume) steps 1 and 2:
   resume a blocked selection and publish a missing election, recording an owed
   start with a legacy one; never a start.
4. The closers that only write a hold and stop edges: `enforce_stopped` for a
   stopped journal, `Contracts.for_run`, whose refusal holds and fails the run,
   and `secret_pending`, which holds for public pending secrets.
5. `backup_pending`: while `active-job` exists the run ends `skipped`.
6. `Activator.recover`, which restarts services and so waits for step 5.
7. Barrier resume step 3, the legacy Caddy start, only when an owed start names
   the current election, step 1 reconciled holds, steps 4 and 6 closed nothing,
   and the closure invariant, evaluated again here, leaves Caddy open. This
   covers a hold that step 2 enforced or that appeared later in the run. An owed
   start that an updater reopen recorded (its
   [intent record](ingress-reopen-record.md)) is finished by the verified reopen
   path instead, which step 2 and `Activator.recover` already ran; only a
   boot-time owed start takes this bare start.
8. Read `/etc/trachuan/deploy-mode`, then run the phases. A missing, unreadable,
   untrusted or invalid mode file fails the run here with step `configuration`
   and reason `configuration or state invalid; bootstrap may be required`, so it
   never skips steps 1 to 7.

Step 4 precedes step 5 because a hold write and an edge stop never touch a
backup job, so a pending backup no longer keeps a boot-started Caddy serving
past a refusal, a stopped journal or public pending secrets. Step 7 follows
every closer and step 6, so the barrier never starts Caddy where the same run
would close it. An owed start outlives step 5's early return, a failed run and a
crash, so the next run that reaches step 7 makes it instead of leaving Caddy
down until reboot.

## Proofs

- A running Caddy stops at the next run for each failed condition: a canonical
  or public marker hold, a non-`open` or pending-close ledger, an unreadable
  ledger, an `enabled` projection with no ledger and an unreadable projection;
  an operator or private marker stops only the connector.
- A crash after a close commits and before its stop, or after a hold set writes
  and before its stop, leaves an edge running only until the next run.
- `hold set deploy|restore` stops both edges and `hold set operator` the
  connector, after success and after failure; a failed locked set under a ledger
  leaves canonical `held\n` and a later activate-mode run refuses steady
  recovery.
- `hold clear deploy` under a ledger lands `blocked: "manual"` and stops both
  edges; with presence unknown it changes nothing.
- With `active-job` present, a contract refusal, stopped journal or public
  pending secret still holds and stops Caddy; the barrier start never runs
  before step 7 or after a closer acted, and a run that skips it appends its
  fixed deploy-log warning and leaves `result.json` without it.
- A legacy election published by a run that then ends at `active-job`, fails or
  crashes before step 7 gets its one Caddy start from the next run that reaches
  step 7; a run that finds an election with no owed start never starts Caddy.
- A canonical or public marker hold present at step 7 skips the owed start with
  `caddy start skipped: ingress closed` and discharges it only when the deploy
  hold exists; a failed start keeps it, and the next run that reaches step 7
  starts Caddy once the cause is gone.
- A bootstrap that fails after verification keeps a verified Caddy; one that
  fails before keeps a Caddy that was already `active` before its start.
- An invalid or unreadable `/etc/trachuan/deploy-mode` still runs steps 1 to 7,
  including the closure check, before the run fails.
- A `KeyboardInterrupt` during `hold set` still writes the `deploy` fallback and
  attempts the edge stop before it propagates.
- With a pending WAL on disk, the run replays it and discharges accounted-for
  roots before hold reconciliation, and with no ledger it builds no executor.
