# Ingress recovery executor

This note owns how the root executor applies a valid WAL to the host: the file
alias table, the outcomes when live state or a bound process disagrees with a
valid intent, and the adapter boundary to systemd, Podman and secrets.
[Wire](ingress-recovery-wire.md#wal-and-effect-unions) owns the step and effect
shapes; [replay](ingress-recovery-replay.md) owns commit checks and the secret
table; [discharge](ingress-recovery-discharge.md) owns alias ownership and
accounting.

## File effect aliases

| Alias               | Path                                                    | Owner, mode      | Owning design                                                         |
| ------------------- | ------------------------------------------------------- | ---------------- | --------------------------------------------------------------------- |
| `state`             | `/var/lib/trachuan-deploy/state.json`                   | root:root `0600` | [pull deployment](pull-deployment.md#host-policy-and-state)           |
| `contracts`         | `/var/lib/trachuan-deploy/contracts.json`               | root:root `0600` | [release contracts](release-contracts.md)                             |
| `public-secrets`    | `/var/lib/trachuan-deploy/secrets-state.json`           | root:root `0600` | [secret state](backups-encryption-runtime.md#reconciled-secret-state) |
| `portal-secrets`    | `/var/lib/trachuan-deploy/portal-secrets-state.json`    | root:root `0600` | [portal secrets](admin-portal-secrets.md#state-and-retries)           |
| `connector-secrets` | `/var/lib/trachuan-deploy/connector-secrets-state.json` | root:root `0600` | [portal secrets](admin-portal-secrets.md#state-and-retries)           |
| `deploy-mode`       | `/etc/trachuan/deploy-mode`                             | root:root `0644` | [pull deployment](pull-deployment.md#host-policy-and-state)           |

Every write uses root temp files, atomic rename and parent sync; the owning
designs keep the schemas.

## Outcomes when live state disagrees

Every step that does not complete ends in exactly one of four classes. The class
follows what disagrees, never the error text; an error that no row names is
pending. Every close below over a pending activate also stages the
[inverse root](ingress-recovery-compensation.md#aborted-activate-compensation);
its owner, release and exits are the
[aborted activate close](ingress-recovery-authority.md#pending-policy-and-aborted-closes).
Every commit that lands `held` or `blocked` stops edges through the
[enforcement point](ingress-recovery-closure.md#enforcement-point).

| Class         | Cases                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Decision                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Pending       | A read, command, D-Bus, Vault, registry, Podman or PostgreSQL failure, including a Vault fetch error; Caddy `ActiveState` `activating`, `deactivating`, `reloading` or `maintenance` after `reset-failed` (the settling states of the [systemd 252 table](https://www.freedesktop.org/software/systemd/man/252/org.freedesktop.systemd1.html)); `NeedDaemonReload` still true after `daemon-reload`; a secret live check `incomplete` after a full reconciliation, so a consumer, provisioning, connector or loopback proof failed; a closed installer exit other than 0 or 65                                                                                                                                       | No close. The WAL stays pending and the next replay repeats the same step from its live state, within the [replay bound](#replay-bound); for secrets that reruns the whole [replay protocol](ingress-recovery-replay.md#secret-effect-replay). These are the transient failures the [evidence entry guard](ingress-recovery-bootstrap.md#blocker-exits) keeps out of `evidence`.                                                                                                                                                                                                                               |
| Superseded    | An activate transfer is due to commit but its bound invocation no longer runs; changed secret approval, which `secrets_approved` reports before the first write, reconciliation reports before any Podman write and `verify_secrets` reports as `blocked`: Vault returns another version for a pending or after name, a fetched value cannot produce its derived secrets (bytes that are not valid UTF-8, for example; the close reason names the partition, never the value), a name left the deploy policy's secret set, or the installed signed consumer or portal provisioning inputs differ; Caddy `active`, `failed`, nonzero `MainPID` or an `ActiveState` outside the systemd 252 table after `reset-failed` | Ordinary supersession: a `close` with cause `failure` into `held`, or keeping the source's blocked reason, the full closure retained. The intent is valid; the live service, process or approval moved, so no local evidence is broken and the next run plans afresh, staging nothing for a Vault version whose value cannot be derived. Closes follow the `close` row of the [event rules](ingress-recovery-authority.md#event-rules).                                                                                                                                                                        |
| Failed intent | A staged payload fails its owning schema: a `file` payload for its alias, or a secret snapshot for the legacy schema or the before, pending and after relation of the [snapshot rules](ingress-recovery-replay.md#secret-effect-replay). Intent publication refuses the same payloads.                                                                                                                                                                                                                                                                                                                                                                                                                               | The intent itself is invalid: the [failed pending intent](ingress-recovery-replay.md#intent-publication-and-commit-checks) rule applies.                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Evidence      | A step's live file or hold matches none of the states its replay accepts (`before`, `after` and, for `secrets`, `pending`); an alias directory is missing or unsafe; an alias file is not regular, has the wrong owner or mode or is oversize; alias bytes change between two reads under the job locks or do not read back after a write; a live hold lost its pin link; the [gate](ingress-recovery-wire.md#evidence-objects-and-runtime-admission) does not match, or its retained release is missing or fails its hash or signature check; Caddy `LoadState` is not `loaded` after one `daemon-reload`; the closed installer exits 65                                                                            | A deterministic local mismatch with valid `live_refs` meets the [evidence entry guard](ingress-recovery-bootstrap.md#blocker-exits). The executor publishes a superseding `close` with cause `failure` into `blocked: "evidence"`: owner kept, release the effective policy (the stricter of `prior_release` and intended), the full closure retained, including the pending WAL's roots. An unattended run then only ensures closure; the evidence blocker exit, with [evidence root repair](ingress-recovery-discharge.md#evidence-root-repair) where replay cannot fix the alias or gate, is operator work. |

`reset-caddy` reads `LoadState` first; any value but `loaded` gets one
`systemctl --user daemon-reload`, since the user manager reruns the Quadlet
generator only at boot and at a reload
([systemd.generator 252](https://www.freedesktop.org/software/systemd/man/252/systemd.generator.html)),
and a second read decides.

A `quarantine` step does no I/O. The closed repair stages every
`quarantine/<nonce>/objects/<sha256>` and `quarantine/<nonce>/pins/<id>` alias
before publication, and the closure check in intent rules, run before each step,
resolves each member with its declared identity. A missing or mismatched member
makes the closure invalid, so the executor applies the emergency fence.

When `hold set` cannot revoke the permit while a ledger exists, it writes the
hold anyway, then exits nonzero. The bound gate also requires canonical absence,
so the hold closes admission even while the permit lingers for its five seconds
at most. Every deploy-hold set outside a WAL, `hold set deploy` and the
updater's internal sets included, follows the
[hold commands](ingress-recovery-closure.md#hold-commands).

## Caddy start job

After [admission](ingress-recovery-ownership.md#current-boot-startup-gate)
submits `StartUnit`, `manager_job` is one `ListJobs` call plus Caddy's
`InvocationID` and `ControlPID` properties and returns
`{job,unit,type,state,invocation,control_pid}`: a job no longer listed returns
`state: "absent"` with every other field but `job` null, and a job of another
unit returns null `invocation` and `control_pid`. Neither binds. The reads are
separate calls, so a stale InvocationID only yields a permit the gate denies.

Root polls it every 100 ms until the job is `running` with a nonzero ControlPID
whose `/proc/<pid>/cmdline` is the gate argv, and binds that. A job that is
`absent`, or not bound within 210 seconds (the legacy Caddy start budget, which
covers a job waiting on `trachuan-web` and its volumes), spends the attempt:
stop edges and close. That ControlPID names the running `ExecCondition` process
is a host proof.

## Replay bound

A replay that ran a side effect (a secret reconciliation, the closed installer,
`reset-failed` or `daemon-reload`) and still ended pending spends one attempt.
The count is in root-only `/var/lib/trachuan-deploy/ingress-replay.json`
(`{version:1,wal:H,next:N,attempts:N}`, root `0600`), written and synced before
the effect runs. It is a bound, not ledger authority, so the two-writer ledger
invariant is unchanged: a record naming another `wal.id` or `next` restarts at
one, an unreadable, unsafe or malformed record counts as spent, and a commit or
close deletes it. A failed delete after a commit leaves the commit standing and
returns the committed result with the reason `replay record not removed`; a
superseding close appends that reason to its own, `forget` removes an empty
directory at the record path with `rmdir`, and a non-empty directory leaves the
record and the reason. The run logs that reason as one deploy-log warning with
step `holds`; the next replay's stale-record discard removes a record naming
another WAL, and such a record never counts against a new WAL. When a fourth
side-effecting replay at the same cursor would start, the executor instead
publishes a superseding `close` with cause `failure` into `blocked: "budget"`,
owner kept, `episode.attempts` set to 3 and the full closure retained; the
[budget exits](ingress-recovery-bootstrap.md#blocker-exits) leave it. A replay
that ends pending before any side effect, such as a Vault, registry or D-Bus
read failure, spends nothing, so an outage retries every timer run without
restarting consumers.

## Adapter boundary

The executor reaches the host only through these adapters, so a later slice can
implement them against real systemd and Podman:

| Adapter                                                   | Use                                                                                                                                                                                                                                                                                                                                                                       |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `stop_edges()`                                            | Stop Caddy and the connector                                                                                                                                                                                                                                                                                                                                              |
| `unit(action, gate)`                                      | `reset-caddy` and `reload-manager` unit effects, after the gate check                                                                                                                                                                                                                                                                                                     |
| `install(gate)`                                           | The [closed installer](ingress-recovery-packaging.md#closed-installer), after the gate check                                                                                                                                                                                                                                                                              |
| `secrets_approved`, `reconcile_secrets`, `verify_secrets` | The [secret replay table and snapshot rules](ingress-recovery-replay.md#secret-effect-replay); reconciliation runs the shared sequence in `deploy_secrets_work.py` without its intent records, deploy-hold sets, private markers, reopening and, for portal work, connector stop and verification, since the WAL owns the hold and the connector stays held by its marker |
| `running(boot, invocation)`                               | Checked before an activate transfer commits                                                                                                                                                                                                                                                                                                                               |
| `submit_start`, `manager_job`                             | The admission slice's [`StartUnit`](ingress-recovery-ownership.md#current-boot-startup-gate) and the [start job query](#caddy-start-job)                                                                                                                                                                                                                                  |

Returned statuses are deterministic, so the same live state gives the same
decision.

## Proofs

- Each case row lands in its class: an unexpected file or hold state with a
  valid intent becomes `blocked: "evidence"` with owner kept and the full
  closure; a transient read or an `incomplete` live check after reconciliation
  leaves the WAL pending and the next replay repeats the step.
- A Vault rotation, a changed policy secret set, a value that cannot be derived
  or changed signed inputs during pending secret work supersede into `held`
  without touching Podman; a staged non-legacy snapshot or a `file` payload that
  fails its schema fails the intent.
- Caddy running, failed or holding a PID after `reset-failed` closes into `held`
  and stops edges; a settling state leaves the WAL pending; a unit not loaded
  after one `daemon-reload` becomes `evidence`.
- A gate whose release, floor or contracts bytes differ becomes `evidence`
  before any unit or install command runs; a closed installer exit 65 becomes
  `evidence` and any other failure stays pending.
- Three side-effecting pending replays at one cursor, then a fourth attempt,
  close into owned `blocked: "budget"` with attempts 3; a read failure spends
  nothing; a corrupt count closes at once.
- An activate whose invocation stopped closes into `held` with the forward and
  inverse roots and never commits automatic policy; an evidence or failed intent
  close of an activate also stages the inverse root.
- A quarantine step creates no file and reads nothing itself. The closure check
  in intent rules, run before each step, refuses a missing member, and the
  executor fences.
- A failed permit revocation still leaves the hold written and exits nonzero.
- The fence never replaces an existing marker or canonical file.
- Each alias resolves to the tabled path, owner and mode.
