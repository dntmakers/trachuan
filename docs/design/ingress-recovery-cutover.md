# Ingress recovery cutover crash windows

This lists every durable step of the three cutovers with the state a crash
leaves, what a Caddy start returns and the one recovery. It completes
[install and rollout](ingress-recovery-rollout.md),
[packaging](ingress-recovery-packaging.md) and the
[receipt barrier](ingress-recovery-election.md#durable-capability-election).
"Next run" is the timer's next updater run, unattended; an operator may force it
with `sudo systemctl start trachuan-deploy.service`.

## Barrier resume

Election step 3 says a crash "needs replay". The updater's next run, under
deploy/backup locks, runs steps 1 and 2 before `Contracts.for_run`, so a receipt
synced ahead of state cannot fail the run first, and step 3 after every closer,
at the places the
[updater run order](ingress-recovery-closure.md#updater-run-order) fixes:

1. If the projection is `blocked`, load the retained verified candidate named by
   `CapabilitySelection.manifest`, which step 2 bound, and recompute the
   prospective selection digest from it, receipt history and confirmed
   baselines. If it equals `selection`, resume at step 3: each receipt or
   state/journal write compares exact bytes and is skipped only when equal; then
   run step 4. Otherwise stay `blocked` with a fixed failure; the operator path
   is `trachuan-deploy bootstrap` with covering `--contracts`
   ([bootstrap seeding](ingress-recovery-rollout.md#bootstrap-seeding)).
2. If `state.json` exists, the projection is `legacy` or `enabled`, and
   `election.json` is absent or is not a valid `BootElection` for the current
   boot naming the exact current projection bytes and its mode, call
   `elect-ingress` itself; a stale or corrupt file is replaced, never trusted.
   This is how a host whose boot initializer lost the deploy lock race gets its
   election. With a `legacy` election, the run first records an owed start:
   under the holds lock, after the runtime directory exists and before the
   election is renamed into place, it writes and syncs
   `/run/trachuan-ingress/caddy-start-owed`, root `0600`, exactly the lowercase
   hex SHA-256 of the `election.json` bytes about to be published and LF (65
   bytes).
3. At the run order's step 7, a run that finds an owed start naming the current
   `election.json` bytes, whose hold reconciliation succeeded, in which neither
   the closers (`enforce_stopped`, `Contracts.for_run`, `secret_pending`) nor
   `Activator.recover` closed ingress, and for which the
   [closure invariant](ingress-recovery-closure.md#edge-closure-invariant),
   evaluated again at that point, leaves Caddy open, asks the user manager once
   to start `trachuan-caddy.service` (start, never restart, so a Caddy that kept
   running is not bounced), then reads its `ActiveState`. This need not be the
   run that published the election. A run that took the interrupted-install
   branch, or any branch that did not reconcile holds, never requests the start:
   a hold write that failed outside reconciliation must not leave Caddy started
   with no hold. The Caddy gate then rechecks election, projection, helper
   digest and the reconciled holds. Anything but `active`, a timeout or a
   command error is a warning, never a run failure; an interruption still stops
   the run. The start does not mark ingress unverified: Caddy serves the active
   release exactly as a boot start would.

`elect-ingress` run by its unit or by hand records the owed start the same way
for a `legacy` election. The unit's 30-second job timeout can let the user
manager run Caddy's gate before a slow initializer publishes, and only the owed
start reaches Caddy after that; when the manager already started Caddy, the owed
start is a no-op. Only `install-updater.sh` passes `--installer`, which records
nothing: an install's activation, or the operator who ran `install.sh`, owns
Caddy. Bootstrap records nothing; it starts Caddy itself.

A run discharges the owed start at step 7 after reading `active`, and after a
skip only while the deploy hold exists; a skip under any other closure keeps the
record. After a failed start (any other `ActiveState`, a timeout or a command
error) it keeps the record, so the next run that reaches step 7 tries once more
and logs its warning again. An interruption before the decision keeps it. A
record or `election.json` that cannot be read because of an I/O or permission
error is undecided: the run fails and keeps the record. A record that is
malformed, unsafe or names other bytes than the current `election.json` owes
nothing and is removed at step 7. The discharge removes the record only while it
still owes nothing or still names the election the run acted on; a record a
later same-boot election wrote stays for the next run. Every election withdrawal
(`Projections.withdraw`, which `publish.py ingress-withdraw` also uses) removes
it first, before the election and the permit, so a crash inside a withdrawal
never leaves an owed start beside an election that a later same-boot
`elect-ingress` could republish with the same bytes. A reboot empties `/run`.

Each barrier warning is one
[deploy-log warning](ingress-recovery-closure.md#enforcement-point) with step
`election` and one fixed message: `ingress election closed: <reason>` for a
closed election, `caddy start skipped: holds not reconciled` or
`caddy start skipped: ingress closed` for the skip rules above, and
`caddy start failed:` followed by the `ActiveState` read, `timeout` or
`command error`.

Because step 3 runs after every closer and after `Activator.recover` in the same
run and rechecks the closure invariant, it never starts a Caddy that the same
run would close. The run ends as if the boot election had won. No permit is
involved: the legacy gate reads none, and an `enabled` election gets no start,
because enabled Caddy opens only through owned admission with a bound permit.
`blocked` never reverts to `legacy`, no barrier step issues a permit, and among
the barrier steps only step 3 starts Caddy. Activation, the
[claimed-hold rollback](ingress-recovery-enablement.md#forward-progress-and-enabler-failure)
and owned admission start Caddy under their own designs. A legacy updater reopen
or activation records the same owed start before it clears the deploy hold and
discharges it once the edge probe verifies Caddy; an updater-recorded start
found later is finished by the verified reopen path
([the owed start](ingress-reopen-record.md)).

An owed start survives the `active-job` early return, a failed run, a failed
start and a crash. A later run that finds an election with no owed start never
starts Caddy, so an operator stop after a discharge is not undone. An operator
who stops Caddy by hand while a start is still owed, including during the first
runs after a boot, may see the next run start it. A deploy hold closes Caddy
only until the updater next proves readiness: the
[deploy hold's owner](admin-portal-host.md#hold-files-and-locks) is the updater,
and `Activator.recover` clears it for a terminal or absent journal. To keep
Caddy closed until reopening by hand, follow
[keep Caddy closed](../runbooks/deploy.md#keep-caddy-closed). A start that keeps
failing leaves Caddy down until it succeeds, the next activation or an
[operator start](../runbooks/deploy.md#when-the-updater-stops); this is
availability only, never an opening without the gate. After a reboot the boot
initializer elects and owes a start before the user manager starts Caddy; if it
lost the deploy-lock race, the first timer run, two minutes after boot
(`OnBootSec=2min` in `trachuan-deploy.timer`), runs this barrier. A reboot so
bounds the outage at about two minutes, plus one five-minute interval
(`OnUnitActiveSec=5min`) for each run that exits because the deploy or backup
lock is busy, ends at `active-job` or fails its start.

## Bridge B install

Run by the in-flight `main` updater in forward `Activator.apply`, which keeps
Caddy running under `main`'s ungated unit until its `stop` step. A caught
exception runs `secure_ingress`: canonical `deployment held\n` and Caddy
stopped. The next run's `Activator.recover`, by whichever updater the pointer
names, marks bridge B failed and restores `journal.previous` (`main`); it does
not reinstall bridge B. Every row below has that recovery until the last.

| Durable step                                                              | State after an uncaught crash                                                 | Caddy                                                       |
| ------------------------------------------------------------------------- | ----------------------------------------------------------------------------- | ----------------------------------------------------------- |
| `installed_bundle` null saved                                             | Old updater and units                                                         | Running (`main` unit)                                       |
| `install-updater.sh` steps 1-3 (withdraw, tree, helper)                   | Old pointer; gate-only helper on disk                                         | Running                                                     |
| Step 4 (pointer, launcher)                                                | Bridge B updater active                                                       | Running                                                     |
| Steps 5-6 (legacy seed, election)                                         | Projection `legacy`; election in `/run`                                       | Running                                                     |
| Step 7, `install.sh` (`hold reconcile` with the stale-marker rule, units) | Residue cleared per the [rule](ingress-recovery-rollout.md#stale-marker-rule) | Running                                                     |
| `installed_bundle` saved; `configure` renders the gated unit              | Journal `started`                                                             | Running; gated from its next start                          |
| `stop` step and services                                                  | Caddy stopped                                                                 | Next start 0 with the legacy election and no canonical hold |
| `clear_hold`, Caddy start, edge probe, state activated                    | Bridge B active                                                               | 0; after reboot the initializer elects; no recovery needed  |

## First v1 enablement

Election barrier steps, run by the updater with the enabler release. From
sub-step 1e on Caddy is stopped under deploy-hold, so no later row has legacy
Caddy serving. From 3b the journal stays at `journal.step: preparing` until the
enablement close commits, so no crash row enters `Activator.recover` and none
needs operator access. Every deterministic check precedes step 1's stop, so no
row is a refusal
([forward progress](ingress-recovery-enablement.md#forward-progress-and-enabler-failure)).

| Durable step                                                 | State after a crash                                                             | Caddy start                                    | Recovery                                                                                            |
| ------------------------------------------------------------ | ------------------------------------------------------------------------------- | ---------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| 1. Claim, pins, links, stop, verify, revoke                  | Per [step 1 cuts](ingress-recovery-enablement.md#next-run-after-a-step-1-crash) | Legacy running before 1e; 75 from 1e           | Next run: legacy claimed-hold rollback before `Updater.images`, then step 1 fresh if still eligible |
| 2a. Enablement attempt record synced                         | Projection `legacy`; record present                                             | 75 (step 1 hold)                               | Next run deletes the record and repeats step 1                                                      |
| 2b. Projection `blocked`, `manifest` = candidate             | Old receipt and state                                                           | 75, also after reboot                          | Next run (barrier resume)                                                                           |
| Projection lost between 2b and 4a                            | Record present; projection absent                                               | 75                                             | `ingress-support` or the next run rebuilds `blocked` from the record; barrier resume                |
| 3a. Covering receipt synced                                  | Receipt ahead of state                                                          | 75                                             | Next run (barrier resume before `Contracts.for_run`)                                                |
| 3b. Matching state and `preparing` journal synced            | Receipt and state agree; projection `blocked`; claim valid                      | 75                                             | Next run (barrier resume; preparation resumes the same candidate)                                   |
| 4a. Projection `enabled`                                     | No election; journal `preparing`                                                | 75; after reboot the initializer elects        | Next run (calls `elect-ingress`, resumes preparation)                                               |
| 4b. Enabled election published                               | No ledger; claim valid; journal `preparing`                                     | 75                                             | Next run (commits step 5 before any model staging)                                                  |
| 5. Enablement close committed right after 4b, claim consumed | Activation-owned `held` ledger; journal `preparing`                             | 75 until owned admission issues a bound permit | Next run (advances the journal to `install`)                                                        |

## Fresh-host bootstrap

[Runbook](../runbooks/deploy.md#bootstrap) steps 2 to 4. Rows from the bootstrap
election on describe the legacy path only; on the selected-v1 path bootstrap
never starts Caddy and the gate returns 75 without a bound permit.

| Durable step                                        | State after a crash                        | Caddy start                                        | Recovery                    |
| --------------------------------------------------- | ------------------------------------------ | -------------------------------------------------- | --------------------------- |
| `install.sh` (support, `hold reconcile`, units)     | No `state.json`; no projection             | 75 (no election)                                   | Rerun `install.sh`          |
| Runbook step 3 starts services                      | Same                                       | 75                                                 | Continue to bootstrap       |
| Bootstrap step 1 (withdraw, validate, receipt sync) | Possibly `contracts.json`; no `state.json` | 75                                                 | Rerun bootstrap             |
| Step 2 (legacy projection seeded)                   | Projection, no `state.json`                | 75; after reboot the initializer publishes nothing | Rerun bootstrap (rebinds)   |
| Step 3 (bootstrap election), legacy path            | Election in `/run` until reboot            | 0 if started by hand before verification           | Rerun bootstrap (withdraws) |
| Step 4 (single Caddy start), legacy path            | Caddy running, unverified                  | Running                                            | Rerun bootstrap             |
| Verification writes state and mode, legacy path     | Bootstrapped                               | 0                                                  | None                        |

The two rows after the bootstrap election have no closed state until rerun or
reboot: a crashed bootstrap cannot withdraw its election or stop Caddy. This is
the same exposure as the legacy fresh-host procedure, which started Caddy before
bootstrap, and a reboot closes it; reviewed and accepted. The operator reruns
bootstrap, or stops `trachuan-caddy.service` if abandoning. A crash between
`state.json` and mode follows the existing bootstrap rerun. A failure, not a
crash, after verification keeps the election and the verified Caddy
([bootstrap seeding](ingress-recovery-rollout.md#bootstrap-seeding)).
