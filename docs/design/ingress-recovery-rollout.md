# Ingress recovery install and rollout

This completes [packaging](ingress-recovery-packaging.md): how install-time
commands lock and seed the selection projection, how bootstrap seeds and elects,
which legacy hold residue bridge B must close, and the bridge sequence.
[Held bootstrap](ingress-recovery-bootstrap.md) owns selected-v1 phase one;
[cutover](ingress-recovery-cutover.md) lists crash outcomes per step.

## Install-time commands

`install.sh` runs `trachuan-deploy hold reconcile` after `install-updater.sh`,
which reads the [stale-marker rule](#stale-marker-rule) facts live, and
`install-updater.sh` runs `ingress-support --policy` (the candidate's) and
`elect-ingress`. These three commands need no `/etc/trachuan/deploy-mode`,
`state.json` or backup lock, so they also run on a fresh host before bootstrap.

The [deploy lock](deploy-lock.md) rule covers these commands: the inherited
descriptor, the holds lock and what each does on busy.

Before its first write, the withdrawal, `install-updater.sh` checks read-only
the form of the inherited lock descriptor and every path it reads or writes: a
clean absolute target whose prefixes are real directories, a source argument
without control characters, regular source files, target entries that are absent
or of the expected kind, and an existing `updaters/<version>` tree that matches
the source. The withdrawal itself proves the descriptor is the held deploy lock
before it writes. After these checks only the withdrawal's own deploy-lock,
holds-lock and runtime-directory refusals, a write error, and the
`ingress-support` and `elect-ingress` refusals below can stop the install. On
every exit except SIGKILL, it removes its own `updaters/.staging.*` tree and
`.updater-link.*` folder without the deploy lock and keeps its exit status. A
SIGKILL can leave them; nothing reads them, and the next install removes them
under the deploy lock before it publishes.

`ingress-support` has exactly four branches, checked in this order; every other
state (corrupt input, or a missing projection with blocked/enabled history)
writes nothing and exits nonzero, failing the install closed. The first branch
is independent of receipt state:

| Observed state                                                                                              | Action                                                                                                                                                                                                              |
| ----------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [Enablement attempt record](ingress-recovery-enablement.md#enablement-attempt-record) present or unreadable | Its table decides: rebuild `blocked`, delete the record, or write nothing and exit nonzero; never seed `legacy`                                                                                                     |
| `state.json` ENOENT (fresh host or total state loss)                                                        | Validate installed support descriptors; write nothing; exit 0. A surviving projection keeps its old digests, so no election is published until `trachuan-deploy bootstrap` rebinds support under its history rules. |
| Valid `state.json` and valid `CapabilitySelection`                                                          | Write new `helper`, `updater` and `manifest`, keeping mode, selection and floor.                                                                                                                                    |
| Valid `state.json`, projection ENOENT, never-enabled receipt, no attempt record                             | Seed `mode: "legacy"` from that explicit never-enabled history (election's initial legacy rule) with the support digests.                                                                                           |

"Never-enabled" means `ingress_recovery_v1` is absent from a plain validated
read of `contracts.json` (an absent file enables nothing), whether it is absent
or enables other contracts; `ingress-support` does not use `Contracts.for_run`
for this fact. `elect-ingress` with no valid projection completes closed and
exits 0, as election requires, so a fresh-host install succeeds with Caddy
denied (75). [Bootstrap](#bootstrap-seeding) then seeds or rebinds it.

`manifest` is the release whose bundle is being installed: `journal.target`
while the journal status is `started`, `journal.previous` while `recovering`.
For any other journal status (including `stopped` closed repair) or no journal,
it is the first of `active`, `journal.target`, `journal.previous` whose retained
bundle matches the installed bytes. Before writing, `ingress-support` opens that
manifest's retained signed host bundle and requires its `ingress-hold.py` and
updater files to equal the installed bytes; a mismatch writes nothing and fails.
Absence of the projection after bootstrap never proves legacy.

`ingress-support` decides in one read-only plan: the branch, the record it would
write, the attempt record it would delete, or its refusal. Only then does it
write. After the root, argument and bundle shape checks and before any host
change, `install.sh` runs the candidate's `publish.py support-check`. Under the
deploy lock it runs that same plan with the candidate's own `ingress-hold.py`
and updater files in place of the installed ones, loading retained bundles under
the candidate's `deploy-policy.json`, which `install.sh` later publishes, and it
writes nothing. It refuses with `install: bundle is not a retained release` when
the `manifest` rule finds no match, and with
`install: support check failed: <reason>` for every other refusal or unreadable
input, before packages, files, units, tools, election, pointer, helper or
projection change. With no `state.json` and no attempt record it passes without
loading a bundle, so a fresh host needs only `python3`; with `state.json` it
runs the `cosign` an earlier install placed. Otherwise a manual `install.sh`
from any other bundle would withdraw the election and flip the pointer, then
fail in `ingress-support`, and the next Caddy restart or reboot would stay
closed until a later activation. An operator reinstalls a bootstrapped host from
the [installed bundle](../runbooks/reinstall.md). Failures that are not
deterministic (I/O, a busy lock) can still fail after the withdrawal, as above.
`install.sh` runs `install-tools.sh` before `install-updater.sh`, because
`ingress-support` runs the pinned `cosign`; [install order](install-order.md)
gives the order of the other inputs.

## Bootstrap seeding

`trachuan-deploy bootstrap` runs under deploy/backup locks in this order:

1. Withdraw any election and permit. Validate the `--contracts` input, receipts,
   floor, signed target and images under the existing
   [history rules](ingress-recovery-bootstrap.md#history-and-independent-evidence).
2. Seed or rebind `CapabilitySelection`: legacy only from an explicit
   never-enabled input; enabled only from positive validated history; a
   surviving projection gets new support digests. A surviving `blocked`
   projection with positively validated covering `ingress_recovery_v1` history
   and confirmed floor completes election's barrier: sync the receipt and
   state/journal, then advance to `enabled`. With any other history it stays
   `blocked` and bootstrap refuses with a fixed reason.
3. Elect for this bootstrap. `elect-ingress` publishes nothing while
   `state.json` is absent, so only bootstrap, holding its validated input in
   memory, elects on a fresh or state-loss host; a crash and reboot before
   verification leaves no election.
4. Take the path for the elected mode, below.

| Path                         | Caddy handling                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Legacy (projection `legacy`) | First check the installed release (`deploy_host_admin.installed_release`): `images.env`, the PostgreSQL unit and the env files must match the target, or bootstrap fails before any start. Then start `trachuan-caddy.service` once; the `caddy` gate passes only with a legacy election and no canonical `deploy-hold` or `restore-hold`. Skip the start, cause in parentheses, when the recorded journal is `stopped` (`deploy journal stopped`) or `started` or `recovering` (`deploy journal open`), when the closure check closes the `caddy` edge (`restore hold` or `deploy hold` for a hold, else `ingress closed: <reason>`), or when a public secret is pending (`public secret pending`): the start check binds the bootstrap candidate while it reads pending secrets and classifies them exactly as a normal run, so a pending portal or connector secret does not close, and a pending public secret sets the deploy hold and stops the edges. A skipped start appends the warning `caddy start skipped: ingress closed` and fails bootstrap at `verify` with `caddy start skipped: <cause>; next: <step>`, exit 1, even when Caddy is already active; bootstrap withdraws its election and never stops a Caddy it did not start, except by closing ingress for a pending public secret, which sets the deploy hold and stops the edges. Recorded state means `state.json` and a valid `/etc/trachuan/deploy-mode` both exist; without both, bootstrap names a step that works without them, and causes are checked in the order journal, other closure reason, restore hold, pending public secret, deploy hold. The one exception is a bootstrap with no recorded state and a pending public secret: it completes held, so it closes ingress, confirms every service except Caddy without the edge probe, and checks Caddy without starting it: it verifies the same signed Caddy inputs as the held-bridge verifier (`images.env`, source and rendered unit, volume units, Caddyfile and its imports, `client-address-log.sh`, `wait-healthy.sh`) and also refuses, fail-closed even when empty, every directory Quadlet would merge into `trachuan-caddy.container` (`trachuan-caddy.container.d`, `trachuan-.container.d` and `container.d`, at any depth below `/run/user/<uid>/containers/systemd`, `~/.config/containers/systemd`, `/etc/containers/systemd/users/<uid>`, `/etc/containers/systemd/users`, `/usr/share/containers/systemd/users/<uid>` and `/usr/share/containers/systemd/users`, searched recursively through symlinked directories as Quadlet does, failing closed on an unreadable directory or a symlink loop) and `~/.config/systemd/user/trachuan-caddy.service.d`, because the generator merges Quadlet drop-ins into the generated unit, where systemd's `DropInPaths` cannot show them. The search refuses more than Quadlet merges, failing closed: other users' `users/<uid>` directories under `/etc` and `/usr/share`, a drop-in name inside another `.d` directory, a regular file or a dangling link with one of the three names, an unreadable directory or entry (`caddy drop-in search failed`), a symlink loop (`caddy drop-in search loop`), a directory 32 or more levels below a search directory (`caddy drop-in search too deep`), and more than 1000 entries across the six search directories (`caddy drop-in search too large`); it requires a loaded unit from the rendered source with `NeedDaemonReload` false and only vendor drop-ins, a unit stopped by the shared rule, the local image digest and no running container, so a Caddy container that is gone or stopped passes (Quadlet removes a stopped container); it verifies the connector it just stopped as held, where a held connector counts as stopped when it is inactive or failed with no main or control process and a connector unit or container the signed bundle does not contain fails bootstrap; it keeps its `opening` record when no deploy hold could be written, writes the state, mode `verify` and the timer, and reports `failed` at `verify` with `caddy start skipped: public secret pending; next: trachuan-deploy run`, exit 1, so the first run finishes the replacement and reopens. With recorded state the next step is `trachuan-deploy run`, after [when the updater stops](../runbooks/deploy.md#when-the-updater-stops) for a stopped journal and after clearing a restore hold once the restore is done; with `state.json` but no valid mode file, a journal cause names writing `verify` to `/etc/trachuan/deploy-mode` first, because a run cannot pass `configuration` without it; only for an open journal or a pending public secret, which the updater owns, and only when the named step is exactly `trachuan-deploy run`, does a skip also enable the timer, appending `; timer not enabled` when it cannot, while a skip for a deploy or restore hold leaves the timer alone; otherwise, the hold clear or the fix, then bootstrap again ([skipped bootstrap start](../runbooks/bootstrap-start.md#a-skipped-bootstrap-start)). Then run the existing full verification that the host runs exactly that release. Bootstrap never clears a hold; a held refusal stays held. |
| Selected v1 (`enabled`)      | Never start Caddy. This release refuses this path with the fixed message `selected ingress_recovery_v1 bootstrap needs held phase one, takeover and resume, which this release lacks`, so a selected-v1 host stays held until takeover and resume exist. Once they exist, the path runs [held phase one](ingress-recovery-bootstrap.md#phase-one-verification-before-takeover) with ingress closed and permits revoked. Reopening is route-specific: takeover, resume and a current-boot ticket, never this single start.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |

On any failure before verification completes (through `host.confirm` and the
schema read), bootstrap withdraws the election, stops Caddy only if its single
start opened it (Caddy was not `active` before that start), keeps every hold,
and reports the failing step; later starts are gated (75). A surviving
`state.json` that names another release refuses before the contract sync and the
election; one whose recorded schema differs from the live one refuses after the
schema read and withdraws as above. Before the contract sync, bootstrap also
runs step 3's support, projection, attempt, boot id and runtime directory checks
and the legacy path's installed-release check read-only, without the holds lock,
so a refusal there persists no receipt and a rerun with the right manifest is
not refused for history it never used; the election repeats its checks under the
holds lock and the start repeats the installed-release check. A Caddy that was
already serving before a rerun keeps serving, as under `main`. A failure after
verification (retain, mode file, `state.json`, prune, timer) keeps the election
and the verified Caddy and fails the run with step `finalize`; rerun bootstrap.
Neither path weakens the other: the legacy start needs a legacy election that
only never-enabled history can seed, and the v1 path never inherits that start.
A projection still `blocked` never elects.

## Bridge B hold precondition

`main` leaves legacy residue that bridge B must close. `main`'s updater writes
canonical `/srv/trachuan/state/deploy-hold` (bytes `deployment held\n`) only
from `secure_ingress`, on a caught exception in `Activator.activate` or inside
`Activator.recover`; forward `Activator.apply` writes none and stops Caddy only
after `install.sh` and `configure`
([`deploy_activate.py`](../../deploy/host/updater/deploy_activate.py) on
`main`). When a later install runs while that file exists (the rollback apply in
`recover`), `main`'s `install.sh` helper `reconcile` mirrors it into marker
`holds/deploy-hold` (`held\n`), and `Host.clear_hold` then removes only the
canonical file. The marker survives and keeps the connector held; the next
reconcile recreates the canonical hold. A host may carry this marker now.

Bridge B's `hold clear` and every internal clear remove canonical and marker
together under `/run/trachuan-holds.lock`: write and fsync marker `clearing\n`,
remove the canonical file and sync, unlink the marker and sync. A clear that
finds only one of the two completes the other removal. Bridge B's writers write
canonical bytes `held\n`; only pre-B updaters write `deployment held\n`.

### Stale-marker rule

This is the one statement of the rule and of the bridge-era write order.

The plain legacy state holds when the projection is ENOENT or `legacy`, no valid
[enablement attempt record](ingress-recovery-enablement.md#enablement-attempt-record)
exists, a plain validated read of `contracts.json` does not enable
`ingress_recovery_v1`, and no ledger exists. Every other state, including an
unreadable projection, takes the `blocked`/`enabled` behaviour below. The
[claim exits](ingress-recovery-enablement.md#claim-record-and-witnesses) use the
same predicate plus no open journal.

Write order. For the deploy hold only (`hold set deploy`, internal deploy sets
and enablement step 1d, which links canonical first and then the marker, both
no-replace hard links of the claim pins), a bridge-B-era writer in the plain
legacy state writes canonical first and the marker second when the existing
marker is absent or `held\n`, and marker first when it is `clearing\n`, so an
interrupted clear that still has its canonical file cannot turn an emergency set
into a completed clear. Outside the plain legacy state the deploy hold is marker
first, as [wire](ingress-recovery-wire.md#wal-and-effect-unions) fixes for the
ledger era. Operator, restore and private holds write marker first in every
state, because their marker is what the connector gate reads and `main` leaves
no residue for those names. Each writer reads the projection and writes both
files under one holds-lock hold, and every projection writer writes under that
same lock. So in the plain legacy state no bridge-B-era writer can leave an
unbacked `held\n` deploy marker; one found there is `main`'s residue or an
interrupted `main`-era `ingress-hold.py set deploy`, which exited nonzero to its
operator.

`hold reconcile` takes no start facts. Under the holds lock it evaluates the
state live:

| Live state               | Unbacked deploy marker (`held\n`, canonical ENOENT)                                | Canonical with no marker                                                                                              |
| ------------------------ | ---------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| Plain legacy state       | Unlink the marker; do not recreate canonical                                       | `deployment held\n`: never mirror it, and unlink a `held\n` marker found beside it; `held\n`: mirror it into a marker |
| Any other readable state | Recreate canonical `held\n`                                                        | Mirror as any canonical hold                                                                                          |
| Unreadable projection    | Apply the row above (only closes holds), then exit nonzero so the run fails closed | Same                                                                                                                  |

A canonical `admin-hold` or `restore-hold` with no marker is mirrored in every
row.

Where it runs: `install.sh` runs it after `install-updater.sh`, and every
updater run runs it at pre-barrier startup before `Updater.images`, so a
registry outage cannot lengthen the unheld-connector window. When a ledger
exists the order is fixed: full WAL replay first, with work effects outside the
holds lock; then reconcile, which holds the short lock for its whole run and
whose ledger hook only finishes hold steps. A pending work step makes reconcile
change nothing, and reconcile never recreates a ledger-owned file with a new
inode. While a ledger exists, a legacy deploy `clearing` marker is closed, not
finished ([ownership](ingress-recovery-ownership.md#journal-bound-transfer));
operator and restore `clearing` markers are always finished, because the ledger
does not own those holds and their clear was their owner's explicit action. A
missing `holds/` directory is not a refusal: the host behaves as `main` did
until install creates it. Only an unsafe or unreadable `holds/` directory, or an
unreadable projection, refuses with the fixed reason and stays held.

In every state, a hold whose live entry is a valid
[enablement claim](ingress-recovery-enablement.md#claim-record-and-witnesses)
pin inode is left alone: reconcile never recreates or mirrors it with a new
inode. Under enabled v1 a recreated canonical hold is the
[unowned closure](ingress-recovery-ownership.md#journal-bound-transfer).

An unbacked operator, restore or private marker recreates its canonical file in
every row (fail-closed).

What each gate sees at the cuts of a bridge-era `hold set` (the legacy Caddy
gate reads canonical `deploy-hold` and `restore-hold` and marker `restore-hold`;
the connector gate reads markers):

| Hold kind and state              | Cut            | Legacy Caddy gate            | Connector gate             | Next reconcile                           |
| -------------------------------- | -------------- | ---------------------------- | -------------------------- | ---------------------------------------- |
| `deploy`, plain legacy state     | Canonical only | 75                           | Not held (accepted window) | Mirrors canonical `held\n` into a marker |
| `deploy`, plain legacy state     | Both           | 75                           | 75                         | Nothing to do                            |
| `deploy`, other states           | Marker only    | Unchanged until canonical    | 75                         | Recreates canonical                      |
| `operator` or private, any state | Marker only    | Not read                     | 75                         | Recreates canonical                      |
| `restore`, any state             | Marker only    | 75                           | 75                         | Recreates canonical                      |
| Any kind                         | Both           | 75 for `deploy` or `restore` | 75                         | Nothing to do                            |

The accepted window: a `hold set deploy` cut between canonical and marker closes
Caddy at once, which is that hold's purpose, and leaves the connector unheld
until the next reconcile. The updater run reconciles holds on every run, not
only at install, so the mirror happens at the next timer run; no boot-time
reconcile is added.

One more accepted residual needs two crashes: a `hold clear deploy` killed after
it removed canonical (marker `clearing\n`, no canonical), then an emergency
`hold set deploy` killed after its marker write. The disk then shows an unbacked
`held\n` marker, which the plain-legacy row unlinks; writing canonical first
would instead read as a clear to finish. No order avoids it without more durable
state. The set exits nonzero, so the operator reruns it.

Re-derived cases:

- Fresh host (no `state.json`, projection absent), emergency `hold set deploy`
  cut after canonical: Caddy is closed at once; the next reconcile mirrors the
  marker. The hold is never dropped.
- A bridge install that fails after `ingress-support` seeds `legacy` and before
  `hold reconcile`, then `main` rolls back: the next bridge install's reconcile
  sees `legacy` and unlinks `main`'s residue marker.
- Pre-floor rollback to `main` and back: the projection stays `legacy`, so the
  next bridge install unlinks any residue marker `main` left, and the byte rule
  keeps `main`'s in-flight canonical hold from being mirrored. Operator and
  restore markers otherwise keep the fail-closed rule.

## Rollout bridges

The rollout starts at bridge B. Its precondition: no installed or
rollback-eligible release has an updater that executes `ingress-hold.py`
in-process. Evidence: on `main` at `8344239a` no updater module reads, compiles
or imports the helper; `deploy_io.load_holds` existed only in the unreleased
admin-portal slice, which drops it before release. `ingress_recovery_v1` stays
dormant through every step:

1. **Bridge B**, the oldest eligible ingress bridge: root mutations in
   `deploy_ingress_*` modules behind `trachuan-deploy hold`, gate-only helper,
   `CapabilitySelection` with `helper` and `updater`, election service, Caddy
   `ExecCondition`, withdrawal-first install, eager imports, the parity corpus
   and the legacy projection seed. It also carries the bridge-era write order
   and the live-read stale-marker rule, the enablement attempt record with its
   `ingress-support`, bootstrap and legacy-state rules, and the executor slice
   with the ledger-era hold rules: `hold set` revokes the permit, and reconcile
   refuses to finish a legacy `clearing` marker while a ledger exists
   ([ownership](ingress-recovery-ownership.md#journal-bound-transfer)). They are
   inert until the enabler (no ledger or permit exists before it), but a
   rollback to bridge B after enablement runs them, so the root-command slice
   may defer them only to a later bridge B slice, never past the floor.
2. **Confirmed floor** at or above bridge B, per
   [release floor](release-floor.md#contract-rollout), so no rollback target
   lacks the fence or runs root hold code outside the updater.
3. **Separate enabler** for `ingress_recovery_v1`.

Under that precondition bridge B's installer needs no caller guard: the
in-flight updater that runs its `install.sh` never executes the replaced helper.
A separate bridge A, which moves root mutations into the updater while the
helper keeps its legacy importable `Holds` API and formats, is required only if
a release whose updater loads the helper in-process (as
[`deploy_activate.py`](../../deploy/host/updater/deploy_activate.py) does
through `load_holds` after `install()`) ever ships before bridge B.

## Proofs

Run install-time commands with an inherited `TRACHUAN_DEPLOY_LOCK_FD`, without
it, and with a foreign holder; first bridge seeding; a fresh host before
bootstrap; total state loss with a surviving projection; installs during apply
and during recovery, checking the bound `manifest`. Bootstrap each path and fail
it at every step, asserting a withdrawn election and gated Caddy. Seed the
`main` deploy-marker residue with and without its canonical file, and crash
inside `hold set deploy`, then reconcile and clear. Roll back from bridge B to
`main` before the floor and reboot: the user manager and PostgreSQL start while
the stale initializer fails.
