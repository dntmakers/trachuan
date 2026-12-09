# Ingress recovery packaging and rollout

This note owns where ingress code is installed, who writes and reads each
projection file, how installed support is bound to the election, and the order
of publication. [Wire format](ingress-recovery-wire.md) owns record fields
except the two
[election records](ingress-recovery-election.md#election-records);
[election](ingress-recovery-election.md) owns those, election semantics and the
receipt barrier; [ownership](ingress-recovery-ownership.md) owns the state
machine. The owner approved the names, literals and bridge choice below on
2026-12-06.

## Root mutations live in the updater

Every root hold mutation runs in the privileged updater behind a verified
`/usr/local/libexec/trachuan/trachuan-deploy`: generic `set`, `clear` and
`reconcile`, private secret marker set/clear, emergency closure, ledger/WAL
writes, the reducer, permit issue/revocation and `elect-ingress`. The code lives
in versioned `updaters/<version>/updater/deploy_ingress_*.py` modules. The
updater never compiles, executes or imports `ingress-hold.py` bytes; the
in-process `deploy_io.load_holds` path is removed.

Root CLI entry points:

- `trachuan-deploy hold set operator|restore|deploy`
- `trachuan-deploy hold clear operator|restore|deploy`
- `trachuan-deploy hold reconcile`
- `trachuan-deploy ingress-support` (support refresh, below)
- `trachuan-deploy elect-ingress [--installer]` (existing election initializer;
  only `install-updater.sh` passes `--installer`)

`install.sh` and operator runbooks call these instead of the helper. Each
command runs under the lock order and fail-closed rules already owned by
[admin portal host controls](admin-portal-host.md#hold-files-and-locks) and the
ownership note. Under dormant `ingress_recovery_v1` they keep the exact legacy
marker and canonical formats.

## Gate-only helper

`/usr/local/libexec/trachuan/ingress-hold.py`, root:root `0755`, is the only
unprivileged gate. It imports only the Python standard library: no sibling,
updater or codec import, no write, lock or private-file access, and zero
`Ledger`, `WAL`, `Verification`, `Refusal`, `Provisioning`, `Inventory`, `Pin`
or `live_refs` decoding. It stays within the 400-line code limit.

| Unit                   | Exact unit line                                                                       | Loaded entry (from `systemctl --user show -p ExecCondition`)                                           |
| ---------------------- | ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `trachuan-cloudflared` | `ExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check` | `path=/usr/bin/python3 ; argv[]=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check` |
| `trachuan-caddy`       | `ExecCondition=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy` | `path=/usr/bin/python3 ; argv[]=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy` |

Both lines name `/usr/bin/python3`: systemd 252 resolves a bare name through a
[fixed search path](https://www.freedesktop.org/software/systemd/man/252/systemd.service.html#Command%20lines)
but the loaded unit keeps `path=python3` (OL9.8), which no fixed entry matches.
[One gate command](../../deploy/host/updater/deploy_ingress_gate_units.py) feeds
the template, loaded and held connector checks. Both run as `trachuan` with
[`-I`](https://docs.python.org/3/using/cmdline.html#cmdoption-I), so the script
directory is not added to `sys.path` and `PYTHON*` variables are ignored. Any
other argv, including extra arguments, exits 255.

The `caddy` action evaluates in this fixed order and stops at the first result:

1. Validate `/run/trachuan-ingress` (root:root `0755`, non-symlink). ENOENT is
   75: no initializer or updater created it this boot, since
   `RuntimeDirectoryPreserve=yes` keeps it after a failed or stopped
   initializer. Unsafe or unreadable is 255.
2. Open `election.json`; ENOENT is 75. This covers every closed initializer
   outcome, including a host before bootstrap and a lost projection, so a
   missing election never marks the unit failed.
3. Read `/srv/trachuan/state/ingress-capability.json`. With an election present,
   ENOENT, unsafe, unreadable or malformed is 255.
4. Check projection hash, boot, mode and own helper digest; a mismatch is 75.
5. In `legacy` mode, check the legacy holds below and stop.
6. In `enabled` mode, read `caddy-permit.json`: ENOENT is 75 and unsafe or
   malformed is 255. Then check the holds of its `binding.scope` below, then the
   binding itself. The permit comes first because its scope selects the holds.

Hold scope is fixed by mode and permit, never by the caller:

| Case                                                 | Holds that deny (75)                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `check` (connector)                                  | Any entry under `/srv/trachuan/state/holds/`.                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `caddy`, legacy mode                                 | Canonical `/srv/trachuan/state/deploy-hold` exists (the exact old rule for deploy-hold), or canonical `/srv/trachuan/state/restore-hold` or marker `holds/restore-hold` exists, so `hold set restore` keeps Caddy closed across reboot as the admin-portal docs require, even when cut between its marker-first writes. `main` never writes either restore file, so every state `main` can produce replays as before. The deploy marker, `admin-hold` and private markers are not read. |
| `caddy`, enabled, `Permit.binding.scope` `public`    | Canonical `deploy-hold` or `restore-hold`, or marker `holds/deploy-hold` or `holds/restore-hold`. Operator and private secret markers do not close public Caddy.                                                                                                                                                                                                                                                                                                                        |
| `caddy`, enabled, `Permit.binding.scope` `all-clear` | Any canonical hold (`deploy-hold`, `restore-hold`, `admin-hold`) or any entry under `holds/`.                                                                                                                                                                                                                                                                                                                                                                                           |

This applies the scope rule in
[wire admission](ingress-recovery-wire.md#evidence-objects-and-runtime-admission)
and the consumer rule in
[secret identities](ingress-recovery-ownership.md#secret-identities-and-candidate-consumption).
In legacy mode a marker left by an older in-flight updater (`main`'s
`clear_hold` removes only the canonical file) cannot close Caddy; it holds only
the connector until the updater's next `hold reconcile` or clear.

| Exit | Meaning                                                                                                                                                                                                                      |
| ---- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 0    | Start allowed: no denying hold for the case above; for `caddy`, also a valid projection and current-boot election, plus the bound permit checks in enabled mode.                                                             |
| 75   | Verified denial from safe readable input: a denying hold, absent election, blocked mode, permit absent by ENOENT, or a mismatch of boot, projection, helper digest, invocation, gate or controller process, or expiry.       |
| 255  | Unsafe, unreadable, oversized or malformed input (owner, mode, symlink, type, `EACCES`, `EIO`, closed-schema violation), a missing projection while an election exists, unsafe runtime directory, bad argv or any exception. |

The gate emits no other code. A top-level handler maps every exception to 255,
because Python's default uncaught-exception status 1 would be a silent skip.
Exit codes 1-254 skip and 255 fails under
[systemd 252 ExecCondition](https://www.freedesktop.org/software/systemd/man/252/systemd.service.html#ExecCondition=).
An interpreter that cannot start also denies through a nonzero condition. Exit
75 leaves the unit unfailed; 255 marks it failed. Whether a failed
`ExecCondition` triggers `Restart=on-failure` is not stated in the systemd 252
page, so the design avoids 255 for every expected closed state.

The `caddy` action reads its own boot ID, `INVOCATION_ID` (systemd passes the
same ID to every process of the unit,
[systemd.exec 252](https://www.freedesktop.org/software/systemd/man/252/systemd.exec.html)),
its own PID and `start_ticks`, the controller's `/proc` start time and the
current-boot monotonic clock, then applies the
[startup gate](ingress-recovery-ownership.md#current-boot-startup-gate).

## Unit dependencies

The `user@<uid>.service` drop-in carries only Wants= and After= on the
initializer; `trachuan-caddy.service`, a user unit, carries the unconditional
`caddy` `ExecCondition` gate, which is the only fail-closed barrier for Caddy;
`trachuan-cloudflared.service` carries the `check` gate; PostgreSQL and other
user units carry no ingress dependency. A user unit cannot name the system
initializer as a dependency, so Caddy's denial never depends on manager ordering
(inferred from the separate managers; not stated on one first-party page).

## Projection producers and consumers

| File                                                                  | Only producer (root)                                                                                                                                                                                                   | Consumers                                                                                         |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| `/srv/trachuan/state/ingress-capability.json` (`CapabilitySelection`) | `trachuan-deploy ingress-support` after installation, and the updater's receipt-barrier steps in election                                                                                                              | `trachuan-deploy elect-ingress`; `caddy` gate                                                     |
| `/run/trachuan-ingress/election.json` (`BootElection`)                | `trachuan-deploy elect-ingress`; withdrawn by the updater and by `install-updater.sh`                                                                                                                                  | `caddy` gate                                                                                      |
| `/run/trachuan-ingress/caddy-permit.json` (bound `Permit`)            | Updater after the bind WAL commits; revoked by the updater and by `install-updater.sh`                                                                                                                                 | `caddy` gate                                                                                      |
| `/run/trachuan-ingress/caddy-start-owed` (owed legacy start)          | Every legacy election `elect-ingress` publishes except with `--installer` ([barrier resume](ingress-recovery-cutover.md#barrier-resume)); removed by a start decision that discharges it and first by every withdrawal | Updater only                                                                                      |
| `/srv/trachuan/state/holds/*` markers and canonical holds             | Updater (`trachuan-deploy hold` and internal callers)                                                                                                                                                                  | `check` reads markers; `caddy` reads the scoped holds above; the server reads its read-only mount |
| Ledger, WAL, objects, pins, receipts, journals                        | Updater                                                                                                                                                                                                                | Updater only                                                                                      |

## Installed support binding

`CapabilitySelection.helper` is SHA256 of the installed `ingress-hold.py` bytes.
`CapabilitySelection.updater` is the existing version-tree identity from
[`install-updater.sh`](../../deploy/host/updater/install-updater.sh): SHA256 of
the concatenation, for each path `p` in this fixed order, of
`hex(SHA256(bytes of p))`, two spaces, `p` and LF:

1. `__init__.py`
2. every `deploy_*.py`, ascending by byte order of the name
3. `main.py`, `proof.py`, `publish.py`
4. `fixtures/proof-manifest.json`

This equals `sha256sum <list> | sha256sum` and the `updaters/<version>`
directory name. Bash sorts glob results by `LC_COLLATE`
([Bash variables](https://www.gnu.org/software/bash/manual/html_node/Bash-Variables.html)),
so the installer sets `LC_ALL=C` before computing it. The installed
`updaters/<version>/updater/` set is closed: exactly those regular files plus
the `fixtures` directory, nothing else (no extra `.py`, no `__pycache__`;
`main.py` already sets `sys.dont_write_bytecode`). A version directory named
under another collation no longer matches and denies until reinstalled.

Before publishing `BootElection`, `elect-ingress` opens `/`,
`/usr/local/libexec/trachuan`, the resolved `updaters/<version>/updater` tree
and `ingress-hold.py` through no-follow directory descriptors. All are root:root
and non-symlink. `/usr/local/libexec/trachuan` and every directory under it are
exactly `0755`; the ancestors `/`, `/usr`, `/usr/local` and `/usr/local/libexec`
need only no group or other write, since RHEL-family `/` is often `0555`. Tree
files are root:root `0644` regular and the helper root:root `0755` regular.

One ancestor rule covers both paths, the helper path and `/srv/trachuan/state`
with its `holds/` directory, on both sides, the root commands and the
unprivileged gate: every directory from `/` down is a non-symlink directory
owned by uid 0 and gid 0 with no group or other write bit in `st_mode`. With
POSIX ACLs those group bits show the ACL mask, so a mask granting write fails
closed, and named entries without mask write cannot write. The gate and every
walk run as the service user open each ancestor with a search-only descriptor
(`O_PATH` on Linux), because `install.sh` grants that user only search on
`/srv/trachuan/state` through an ACL. It recomputes both digests from descriptor
reads, requires the tree digest to equal both the version name and
`CapabilitySelection.updater`, and the helper digest to equal
`CapabilitySelection.helper`. Any mismatch publishes no election.

The `caddy` gate opens its own fixed path the same way, requires root:root
`0755` regular, hashes those descriptor bytes and compares them with
`CapabilitySelection.helper`, in addition to `BootElection.projection` and
`BootElection.boot`. The gate cannot read the updater tree, so the root election
carries that binding. A helper replaced after the interpreter read it is denied
through the withdrawn election below. `BootElection` and bound `Permit` shapes
are unchanged.

## Withdrawal-first installation

`install.sh` has already run the candidate's read-only
`publish.py support-check` before its first host change, so a bundle
`ingress-support` would refuse for a deterministic reason never reaches step 1
([install-time commands](ingress-recovery-rollout.md#install-time-commands)).
`install-updater.sh` checks its inputs read-only first (same section), then
publishes support in this order, failing closed at any step:

1. Under the [deploy lock](deploy-lock.md) and `/run/trachuan-holds.lock`,
   unlink `election.json` and `caddy-permit.json` (ENOENT allowed) through the
   candidate's fixed `publish.py ingress-withdraw` action; it takes no path
   argument and decodes nothing.
2. Publish and fsync `updaters/<version>/updater/` and its parent.
3. Publish `ingress-hold.py`.
4. Replace the `updater` pointer, then `trachuan-deploy` and `proof.sh`.
5. Run the new `trachuan-deploy ingress-support` (branches below).
6. Run `trachuan-deploy elect-ingress --installer`.
7. Prune old `updaters/*` versions.

A crash at any step leaves no election, so the `caddy` gate denies until a later
run completes steps 5 and 6. Caddy is already stopped under the existing hold.

Install-time locks, `ingress-support` branches, bootstrap seeding and bridges
are in [install and rollout](ingress-recovery-rollout.md).

The `trachuan-deploy` launcher resolves `/usr/local/libexec/trachuan/updater`
once to `/usr/local/libexec/trachuan/updaters/<64 hex>/updater` and passes that
path to `main.py`. Before any other work, `main.py` checks that its own resolved
path equals it, validates ancestor and tree ownership and modes as above, and
eagerly imports every `deploy_ingress_*` module from that immutable path. It
never imports lazily through the pointer or from an unpacked bundle, so a later
install or prune cannot change the code of a running process.

These launcher checks detect accidents and half-finished installs; they are not
authentication. `main.py` imports `updater/__init__`, the launch module and the
tree module before the tree is validated, so a hostile root-writable tree runs
its code first. Integrity rests on the signed bundle verification and on root
alone writing `/usr/local/libexec/trachuan`.

## Closed installer

The WAL `install` effect runs `install-closed.sh`, a separate entry point in the
signed host bundle, never `install.sh`. A closed mode flag inside `install.sh`
is rejected: every step outside the allowlist would stay one missed condition
away from running, while a separate entry point runs only its allowlist and
fails closed by omission. Steps both scripts perform come from one sourced file
in the bundle, so each installed file list has one home.

The executor runs it only after the adapter proves the effect's
[gate](ingress-recovery-wire.md#evidence-objects-and-runtime-admission) against
the retained release the gate names, with the inherited deploy lock descriptor
checked exactly as `install.sh`'s `acquire_deploy_lock` checks it; without that
descriptor it refuses. It may only:

1. Write, by atomic replacement with the owner and mode `install.sh` uses, the
   signed host files the user units read under `/srv/trachuan/host/`: the host
   scripts, `backup*.py`, `Caddyfile`, `client-address-check.caddy` and the
   `quadlet/` and `systemd/` templates; and `images.env`, `server.env` and
   `web.env` from the gate's release, as `Host.configure` writes them.
2. Run that bundle's `render-units.sh`, which renders the Quadlet and user
   units, reloads the user manager and stops the connector only when it removes
   a connector unit the release no longer ships.

It never runs `trachuan-deploy hold` in any form, so it cannot finish a started
clear of any hold; never changes a hold file, marker, pin, ledger, permit,
election or projection; never runs `install-updater.sh` or replaces the updater,
launcher, gate helper or provisioning inputs, which change only through an
ordinary install; never starts, restarts, enables or disables a unit or timer
beyond `render-units.sh`'s reload and connector stop; never installs packages or
tools, creates users or subordinate IDs, or changes sysctl, firewall, linger,
SELinux contexts, tmpfiles, logrotate, the deploy policy or root unit files; and
never touches secrets, PostgreSQL, migrations or images, or writes `state.json`
or `contracts.json`, which change only through `file` effects.

The effect is idempotent. Both scripts exit 65 for a deterministic refusal of
local input: an incomplete bundle, an unsafe template or target descriptor, or a
deploy policy that does not admit the release; the executor classes that as
[evidence](ingress-recovery-executor.md#outcomes-when-live-state-disagrees). Any
other failure leaves the WAL pending, and replay reruns it from the start within
the [replay bound](ingress-recovery-executor.md#replay-bound). It proves nothing
about loaded units; the WAL's following `unit(reload-manager)` effect and the
held checks in
[bootstrap](ingress-recovery-bootstrap.md#failed-units-and-signed-closed-repair)
compare the loaded manager.

## Parser parity

One shared corpus, `deploy/host/updater/fixtures/ingress/projection.json`, holds
positive and negative vectors for `CapabilitySelection`, `BootElection` and
bound `Permit`: closed fields, types, byte bounds, duplicate keys, depth,
encoding and each discriminant. The same vectors run against the root validator
in the `deploy_ingress_*` modules and against the helper in a fresh `python3 -I`
process that loads only `ingress-hold.py`. Both must agree on every
accept/reject and on decoded values. A drift fails CI.

## Proofs

Check every hold-scope row for both actions. Interrupt each installation step
and reboot; assert no election, gate 75 or 255 as tabled, and recovery on the
next run. Cover a pointer flip without `CapabilitySelection` update, a
helper-only and an updater-only change, a stray file or `__pycache__` in the
tree, a symlinked or group-writable ancestor, a prune during an in-flight run.
On a host with `state.json`, a bundle that matches no retained release, or that
`ingress-support` would refuse for another deterministic reason, is refused by
`install.sh`'s support check before any package, file, unit, tool, election,
pointer, helper or projection change. Verify both loaded `ExecCondition` argv
values and the status the
[held connector confirmation](admin-portal-host.md#held-connector-confirmation)
reads. Run the closed installer over a host with a `clearing` operator and
restore marker, disabled timers and an older updater: the markers, timers,
updater, election and projection stay unchanged, and no package, user or
firewall command runs.
