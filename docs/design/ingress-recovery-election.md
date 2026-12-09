# Ingress recovery capability election

This completes [replay](ingress-recovery-replay.md) and the
[version-1 wire format](ingress-recovery-wire.md). It owns the durable
capability projection, the boot election, their record fields, the receipt
barrier for first enablement and bridge rollback of installed code. Election
crash vectors stay in replay's
[crash table](ingress-recovery-replay.md#concrete-crash-vectors).

## Durable capability election

Empty `/run` cannot tell the unprivileged helper whether v1 was enabled. Every
compatible bridge therefore has an unconditional contract-election fence, with
an explicit durable root-owned projection at
`/srv/trachuan/state/ingress-capability.json`, outside the holds marker
directory. It is a projection of validated selection, not another ownership
ledger or a substitute for independent contract history.

Source of trust is the authenticated installed helper, updater version tree and
support manifest, bound as in
[packaging](ingress-recovery-packaging.md#installed-support-binding), and the
root selector's covering effective receipt, committed/open state and confirmed
floor. The selector rules remain in
[release contracts](release-contracts.md#one-selector-and-durable-receipts).
Initial legacy projection requires explicit verified never-enabled history from
the controlled signed bridge/bootstrap context. Projection absence never proves
legacy. Seed/sync that positive legacy projection before the first election and
before any unit carrying the Caddy gate starts; the withdrawal-first install
order keeps the gate denied until then. Ownership-format writers remain dormant
until their separate floor and enabler. Bridge interruption before/after this
fence is a required rollout proof, not a new selected capability.

Create `/run/trachuan-ingress` as root:root `0755`, with election/permit files
root `0644`. A signed root `trachuan-ingress-election.service` uses
`Type=oneshot`, `RemainAfterExit=yes`, `User=root`, `Group=root`,
`RuntimeDirectory=trachuan-ingress`, `RuntimeDirectoryMode=0755`,
`RuntimeDirectoryPreserve=yes`, `JobTimeoutSec=30`, `TimeoutStartSec=60` and
`TimeoutStopSec=10`, with no `Restart=`, and
`ExecStart=/usr/local/libexec/trachuan/trachuan-deploy elect-ingress`. The unit
must never delay the user manager: a job timeout cancels its start job without
failing the unit
([systemd.unit 252](https://www.freedesktop.org/software/systemd/man/252/systemd.unit.html#JobTimeoutSec=)),
and a failed start is not retried; the run's
[barrier election](#selection-digest-and-runtime-files) recovers it. The job
timeout does not bound the process, and a oneshot unit has no start timeout by
default, while `RuntimeMaxSec=` has no effect on it
([systemd.service 252](https://www.freedesktop.org/software/systemd/man/252/systemd.service.html#TimeoutStartSec=)).
`TimeoutStartSec=60`, above the 30-second holds-lock wait
([install-time locks](ingress-recovery-rollout.md#install-time-commands)),
therefore fails a hung `elect-ingress` and terminates it with `SIGTERM`, then
`SIGKILL` after `TimeoutStopSec=10`. Its exit closes the deploy lock descriptor,
which releases the lock
([flock(2)](https://man7.org/linux/man-pages/man2/flock.2.html)), so the first
timer run after boot is not refused as busy. A cancelled job lets
`user@<uid>.service` start before a slow initializer publishes, so Caddy's gate
may skip at boot; the owed start the initializer records then reaches Caddy
([barrier resume](ingress-recovery-cutover.md#barrier-resume)).

With the default `RuntimeDirectoryPreserve=no`, systemd removes the directory
whenever the service stops
([systemd.exec 252](https://www.freedesktop.org/software/systemd/man/252/systemd.exec.html#RuntimeDirectoryPreserve=)).
A failed initializer, such as one that exits nonzero on a busy deploy lock,
would then delete the election, permit and owed start that the lock holder's run
wrote into the same directory. `yes` keeps the directory when the unit stops or
fails; `/run` is tmpfs, so a reboot still empties it. Nothing relies on stopping
the unit to withdraw an election: every withdrawal is explicit. Its mount
dependencies use
`RequiresMountsFor=/var/lib/trachuan-deploy /srv/trachuan/state`. It has no user
manager dependency and performs only local selection/support validation, not
user-manager calls or live Caddy/consumer probes.

Resolve the real host UID at installation and add a system-manager drop-in to
that literal `user@<uid>.service` instance with
`Wants=trachuan-ingress-election.service` and
`After=trachuan-ingress-election.service`. After= makes a lingering user manager
wait until the initializer has finished; Wants= pulls it in without making its
failure stop the user manager, PostgreSQL or diagnostics. Requires= would skip
the user manager whenever the initializer fails, including after a pre-floor
rollback to a release whose `trachuan-deploy` has no `elect-ingress` while the
election unit and drop-in stay on disk
([systemd.unit 252](https://www.freedesktop.org/software/systemd/man/252/systemd.unit.html#Requires=)).
The existing template already orders the instance after its runtime-dir service;
the independent root initializer adds no reverse edge. Do not use
`Before=user@.service` as an instance wildcard or assume ordering against a
system target covers a lingering user manager. Per-unit dependencies are in
[packaging](ingress-recovery-packaging.md#unit-dependencies).

Selection/history denial completes initialization closed: publish no election,
remove permit and report a fixed failure while returning successful closed
initialization so the user manager can run diagnostics/bootstrap. Unsafe runtime
directory setup itself fails the initializer but, through Wants=, not the user
manager. The unconditional Caddy gate stays denied in every case; missing
election or a missing runtime directory is a skip (75), not legacy permission. A
closed or failed initializer therefore causes no restart loop or
receipt-bootstrap deadlock.

An already-running manager has no new start transaction to order. Installer/run
code explicitly withdraws election/permit, stops Caddy under the existing hold,
publishes signed support in the
[withdrawal-first order](ingress-recovery-packaging.md#withdrawal-first-installation)
and signed units, daemon-reloads and invokes the same trusted root initializer
before any controlled start. Do not rely on starting an already-active
RemainAfterExit unit to rerun ExecStart. Invoke `elect-ingress` directly after
repairing source data; do not restart the required unit merely to refresh
election, which could stop/restart the manager. On boot or retry, verify sources
and then atomically publish a current-boot election bound to exact projection
bytes. This grants mode only, never a permit.

These semantics are verified against systemd 252
[lingering](https://www.freedesktop.org/software/systemd/man/252/loginctl.html),
[unit dependencies](https://www.freedesktop.org/software/systemd/man/252/systemd.unit.html),
[RuntimeDirectory](https://www.freedesktop.org/software/systemd/man/252/systemd.exec.html)
and
[oneshot lifetime](https://www.freedesktop.org/software/systemd/man/252/systemd.service.html),
plus the actual
[user manager template](https://github.com/systemd/systemd/blob/v252/units/user@.service.in).
This is the concrete producer contract; live OL9.8 ordering still needs its host
proof.

The unprivileged helper always requires a valid durable projection plus matching
current-boot election, and its own bytes must match
`CapabilitySelection.helper`. Its argv and exit codes are in
[packaging](ingress-recovery-packaging.md#gate-only-helper). For legacy mode it
applies the exact old rule for deploy-hold plus the canonical restore-hold
check. For enabled mode it additionally requires the existing one-job permit.
Blocked, missing, corrupt, mismatched, unreadable or unsupported input denies;
there is no file-absence downgrade branch.

First enablement or a selection change uses this order under the existing locks:

1. Run every deterministic check while Caddy still serves, before step 1 stops
   it: (i) manifest, image and bundle verification; (ii) `Contracts.select`
   (registry, dependency closure, immutable baselines, executing updater
   support, confirmed floor covering target and recovery baselines, feature
   inputs) and early `updater_boundary_v1` checks; (iii) forced `Secrets.run`,
   `Secrets.missing`, unconsumed portal-secret and provisioning checks,
   `state.check_floor`, `host.schema()` with any expected schema, and
   `host.postgres_changed`; (iv) full `Activator.preflight` of both the
   `preparing` and the projected `activated` state within `STATE_LIMIT` and the
   receipt bound, `store.retain` synced, installed helper/updater descriptor
   validation, and in-memory serialization of the exact `CapabilitySelection`,
   `contracts.json` and `preparing` `state.json` buffers. Then claim and set
   deploy-hold, stop Caddy, verify, revoke election/permit
   ([order](ingress-recovery-enablement.md)), and recheck state and support
   under the locks before step 2.
2. Persist/sync the
   [enablement attempt record](ingress-recovery-enablement.md#enablement-attempt-record),
   then projection mode blocked with the prospective selection digest and
   `manifest` = candidate hash, keeping installed helper/updater. This is only
   permission withdrawal; no selected effect precedes the receipt barrier. A
   blocked attempt never reverts to legacy, even if receipt persistence fails.
3. Persist/sync the covering effective receipt and matching state/journal
   through the existing selector protocol. A crash/mismatch stays closed until
   [barrier resume](ingress-recovery-cutover.md#barrier-resume) or bootstrap.
4. Validate current support/history agreement, persist/sync enabled projection,
   then publish its current-boot enabled election. Only now may v1 data writers
   operate. Startup still waits for owned recovery/proofs and a bound permit.
5. Commit the [enablement close](ingress-recovery-enablement.md#consumption)
   immediately, before any `preparing` model-staging work.

Steps 2 to 4 are only local atomic writes of the pre-validated buffers, so no
deterministic refusal exists while the projection is `blocked`; an I/O failure
or crash there recovers through barrier resume. `blocked` stays strictly
monotone.

A mode/selection/helper/updater change invalidates runtime election first. Root
helpers that update the effective receipt share this barrier; another writer
cannot leave a valid legacy election while advancing ingress selection. Once
blocked or enabled, loss of a standalone file never permits legacy
reinitialization. Repair needs independently covering history; a missing
projection may be rebuilt as enabled only from positive validated enabled
history, never inferred legacy. Rebuilding `blocked` from the
[enablement attempt record](ingress-recovery-enablement.md#enablement-attempt-record)
is allowed because it only denies.

The oldest eligible bridge understands this fence and honors enabled/blocked
history despite a target descriptor with no enables. It must not emit legacy or
ignore missing/corrupt projection on rollback. Below-baseline images are
excluded by the confirmed floor after enablement. Pre-baseline rollback before
enrollment still uses only legacy behavior; ignored preparatory projection data
grants no new capability. Helper or updater replacement follows the
withdrawal-first order and re-elects only after the projection binds the new
support.

## Election records

Both records use the
[wire encoding and types](ingress-recovery-wire.md#encoding-and-primitive-types);
the bound `Permit` is in
[wire admission](ingress-recovery-wire.md#evidence-objects-and-runtime-admission).

`CapabilitySelection={version:1,contract:"ingress_recovery_v1",mode:enum(legacy,blocked,enabled),selection:H,manifest:H,helper:H,updater:H,floor:U64}`
is root `0644`, at most 4096 bytes, at
`/srv/trachuan/state/ingress-capability.json`. Selection is `D(receipt)` of the
effective or prospective receipt, normalized as in the
[selection digest](#selection-digest-and-runtime-files). Manifest/helper/updater
bind authenticated installed support, with the digests and descriptor checks in
[packaging](ingress-recovery-packaging.md#installed-support-binding);
blocked/enabled require a positive confirmed floor. Missing data proves no mode.

`BootElection={version:1,boot:I128,projection:H,mode:enum(legacy,enabled)}` is
root `0644`, at most 4096 bytes, at `/run/trachuan-ingress/election.json`.
Projection hashes exact capability-file bytes. Root validates source/history/
support before publishing; blocked never elects. `/run/trachuan-ingress` is
root:root `0755`, with root `0644` files; RuntimeDirectory lifetime, actual
user-instance dependencies and existing-manager retries follow
[durable capability election](#durable-capability-election). Both
records/current boot/hash/mode are required; enabled also needs its permit.
Empty /run or missing/corrupt data denies. Decoder load never performs election.
The gate reaches `/run/trachuan-ingress` from the root with no-follow opens:
`/`, `/run` and the runtime directory must be directories owned by the trusted
owner with no group or other write, with group root when the owner is root, and
the runtime directory must be exactly `0755`. A missing runtime directory gives
75, an unsafe one 255. The updater's projection and mode reads do not depend on
`/run`. The gate's hold check walks `/`, `srv`, `trachuan`, `state` and `holds`
with no-follow opens and applies the updater's rule at each level: owned by the
trusted owner and group, no group or other write, and `holds` exactly `0755`.

## Selection digest and runtime files

The normalized receipt is exactly what the contract selector returns
(`Selection.receipt()`):
`{version:1,enable:[...],baselines:{name:{reader_floor,producer_floor}}}` with
`enable` sorted and `baselines` holding exactly the enabled names, or the
never-enabled form `{"version":1,"baselines":{},"enable":[]}` when nothing is
selected. `selection` is SHA256 of its canonical JSON (sorted keys, no
whitespace, `ensure_ascii=false`, no trailing LF), the wire `D`. A legacy seed
takes `floor` from `state.json` `release_floor` (0 when absent).

`elect-ingress` checks history through `Contracts.for_run`. Legacy mode requires
`ingress_recovery_v1` not enabled and does not compare `selection`: enabling
other contracts grows the receipt, and only an ingress selection change needs
the barrier, so the legacy digest stays as seeded. Enabled mode requires
`ingress_recovery_v1` enabled and `selection` equal to the current digest, so
any later receipt change in enabled mode must pass through the barrier above.

`elect-ingress` creates `/run/trachuan-ingress` `0755` only when it publishes
and the directory is absent. It sets the mode with `fchmod` on the directory's
no-follow descriptor, not with a path `chmod` using `dir_fd` and
`follow_symlinks=False`: Python 3.9 lists that form as unavailable unless the
platform supports it
([os 3.9](https://docs.python.org/3.9/library/os.html#files-and-directories)),
and its Linux build relies on the C library's `fchmodat` with
`AT_SYMLINK_NOFOLLOW`, which glibc gained in 2.32
([fchmodat(2)](https://man7.org/linux/man-pages/man2/fchmodat.2.html)). Only an
opener that holds the holds lock (withdraw, discharge, elect) gives an existing
directory that is owned by root, empty and `0700`, which a crash between that
`mkdir` and its `fchmod` leaves, mode `0755` the same way, so the next run
converges. Readers without the lock (the runtime check that `elect-ingress` and
bootstrap run before deciding, the election read and the owed-start read) accept
such a directory without changing it; the Caddy gate refuses it until a locked
opener repairs it. Any other owner, mode, content or a symlink stays unsafe. A
closed outcome removes a stale `election.json`. A busy or unsafe deploy lock
exits nonzero without withdrawing anything: only a command that holds the deploy
lock withdraws an election. `elect-ingress` holds the deploy lock from its
decision through the publication or withdrawal under the holds lock, so no
bootstrap or updater run changes the projection or election in between. The unit
does not retry: the run that holds the lock publishes the election at its
[barrier resume](ingress-recovery-cutover.md#barrier-resume)
(`barrier_election`). Every other undecidable outcome stays closed and
withdraws. A publication keeps an existing permit only when the existing
election names the same projection hash; otherwise it removes the permit first.
Every writer of the projection (`ingress-support`, bootstrap, the barrier)
withdraws election and permit under the holds lock before writing changed bytes.

## Installed code and bridge rollback

The private v1 decoder and all root mutations live in the updater's versioned
`deploy_ingress_*.py` modules; `ingress-hold.py` is gate-only. Root and gate
share only the three version-1 projection records and hold markers.
[Packaging](ingress-recovery-packaging.md) owns placement, support digests,
publication order, eager imports, parser parity and the bridge sequence. A crash
during installation leaves no election, so both gates deny.

Compatible bridge rollback retains v1 and selected old partition formats; below
baseline rollback is refused after the confirmed floor. Deleting ledger/election
data never restores it. Keep each source file within 400 lines by splitting
modules, never by compressing logic. Any further installed layout or lease
format change needs its own publication/lifetime review.
