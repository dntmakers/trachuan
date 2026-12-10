# Admin portal: host controls

The [portal boundary](admin-portal.md) owns identity and exposure. This note
owns socket lifecycle, holds, optional-unit removal and held-unit verification.
[Secret reconciliation and provisioning](admin-portal-secrets.md) owns consumer
scope and live HBA installation. Ship compatible controls before the connector.

## Socket directory and restart

`deploy/host/install.sh` installs `/etc/tmpfiles.d/trachuan-admin.conf` with a
`d` rule creating `/run/trachuan-admin`, mode `0770`, owned by the mapped server
UID and shared mapped GID, plus the
[health observation ACLs](host-watch.md#admin-health). Resolve host IDs from the
rootless mapping; do not assume host UID 65532. Run `systemd-tmpfiles --create`
during install and prove recreation before rootless services after reboot. Keep
the directory when either unit stops.
[tmpfiles](https://www.freedesktop.org/software/systemd/man/latest/tmpfiles.d.html)

Both server and connector set `User=65532:65532`. Their Podman mounted secrets
use `uid=65532,gid=65532,mode=0400`; the connector mounts only its own token.
Socket mode is `0660` and uses that shared mapped GID. Install a persistent
SELinux fcontext for the directory/descendants as shared `container_file_t:s0`
(registered as `/var/run/trachuan-admin(/.*)?`: OL9 policy declares `/run` an
[equivalent](https://man7.org/linux/man-pages/man8/semanage-fcontext.8.html) of
`/var/run`, and on OL9.8 `semanage fcontext -a` refuses the `/run/...` spec with
`conflicts with equivalency rule '/run /var/run'`), restore it at creation and
use shared `:z`, never private `:Z`. Server mounts writable; connector mounts
read-only unless the pinned-host test proves connect requires a writable mount.
Keep SELinux enforcing and prove connectivity plus denial from Caddy/web.
[Shared labels](https://docs.podman.io/en/latest/markdown/podman-run.1.html)

Before binding, Go takes an exclusive nonblocking listener lock in that
directory. An existing `admin.sock` must lstat as a socket owned by the server's
mapped identity, never a symlink or another inode. Refuse a live listener.
Unlink only a stale socket whose connect returns connection refused; other
errors fail closed. Missing socket is normal. Bind/chmod, keep the lock for the
listener lifetime and remove only its own socket on shutdown. `serve` closes
admission and drains both HTTP listeners within the existing shutdown budget
before closing pools/workers. Close overdue requests before activation changes
data.

## Hold files and locks

Keep canonical deploy/restore paths and owners. The root-owned
`/srv/trachuan/state/holds` directory is `0755`, mounted read-only into server.
Markers are root `0644`, fixed text with no identity.

| Marker under `holds/`   | Canonical state                    | Who clears                    |
| ----------------------- | ---------------------------------- | ----------------------------- |
| `deploy-hold`           | `/srv/trachuan/state/deploy-hold`  | updater after readiness       |
| `restore-hold`          | `/srv/trachuan/state/restore-hold` | restore operator only         |
| `operator-hold`         | `/srv/trachuan/state/admin-hold`   | operator only                 |
| `portal-secret-hold`    | portal pending secret state        | portal reconciliation only    |
| `connector-secret-hold` | connector pending secret state     | connector reconciliation only |

Set the operator hold with `hold set operator` in
[release step 4](admin-portal-release.md), on a host whose updater installed the
helper (step 2), before the portal's secrets exist. Production restore hold
remains a host-side operator action from [backups](backups-restore-hold.md);
isolated `restore-auth.sh` does not create or clear it.

The root updater's `deploy_ingress_*` modules own idempotent set/clear. Root
callers use `trachuan-deploy hold set operator|restore|deploy`,
`hold clear operator|restore|deploy` and `hold reconcile`; the updater never
executes or imports helper bytes. `updater/install-updater.sh` installs the
gate-only `deploy/host/ingress-hold.py` root:root `0755` at
`/usr/local/libexec/trachuan/ingress-hold.py`, outside the trachuan-owned host
bundle directory; unprivileged callers use only its gate actions. Private secret
markers are managed by reconciliation functions with their pending state.
[Packaging](ingress-recovery-packaging.md) owns the code split and its bridge.

Mutations take root-only `/run/trachuan-holds.lock` only across file operations.
Set writes/fsyncs both files in the
[bridge-era order](ingress-recovery-rollout.md#stale-marker-rule): the deploy
hold writes canonical first in the plain legacy state unless the existing marker
is `clearing\n`, and marker first otherwise; operator, restore and private holds
always write the marker first. Each set reads the projection and writes both
files under one holds-lock hold. A host whose holds directory does not exist yet
(its last install predates it) sets and clears only the canonical file, as
`main` did, until install creates the directory; a run that cannot reconcile
holds records a fixed refusal reason and stays held.

A deploy-hold set never replaces a live entry that already reads `held\n`, so an
[enablement claim](ingress-recovery-enablement.md#claim-record-and-witnesses) or
ledger pin keeps its inode; it creates a missing entry as `held\n` by a
no-replace link of a synced temporary file.

How a deploy-hold set and clear depend on the ledger, the fallback when the
locked set cannot run, and the edge stop after every set are in
[edge closure](ingress-recovery-closure.md#hold-commands). A raw clear replaces
the marker with `clearing\n`, removes/syncs canonical, then unlinks/syncs the
marker. Repetition completes the same intent. Emergency operations never wait
for long job locks; no holder of the short lock may then acquire one.

Install/updater reconcile takes deploy lock then holds lock. For the operator,
restore and private holds, and for the deploy hold outside the plain legacy
state, a canonical hold without a marker creates `held`; `held` finishes set,
recreating a missing canonical hold; only `clearing` authorizes completing
clear/unlink. In the plain legacy state the deploy hold follows the
[stale-marker rule](ingress-recovery-rollout.md#stale-marker-rule) instead.
Unknown content/inodes fail closed. Private pending state uses this same state
machine. No network call, restart or job runs under the short lock.

Go treats any marker as 503. Connector `[Service] ExecCondition=` executes
`/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py check`
locklessly as `trachuan`, reading only the `0755`/`0644` holds directory, never
root locks or private updater state. Return 0 when clear, 75 for verified
held/clearing and 255 for missing/unreadable/invalid state, as in the
[gate exit table](ingress-recovery-packaging.md#gate-only-helper). In systemd
252, condition exit 1-254 skips startup without failure; 255 fails. Quadlet
passes Service keys through. Prove the generated unit and a held reboot have no
restart loop.
[systemd 252](https://www.freedesktop.org/software/systemd/man/252/systemd.service.html#ExecCondition=),
[Quadlet pass-through](https://docs.podman.io/en/v5.8.2/markdown/podman-systemd.unit.5.html).

Connector mounts only the socket directory. CSS remains the request-boundary
exception. Keep operator hold from step 4 until controlled opening in step 6;
failed opening restores it, and deploy/rotation cannot clear it.
`Activator.apply` sets deploy hold before changes, stops both ingresses and
stops/drains serve. Recovery, rollback and `Host.cancel_edge` close both edges.
Readiness clears only deploy hold; another marker keeps connector stopped.
Restore hold fences all restored credentials/writes after reboot.
[Deploy lifecycle](pull-deployment.md#failure-and-recovery).

## Secret failure isolation

The [secret contract](admin-portal-secrets.md#one-ingress-rule) owns consumer
classification, public/portal/connector state, missing-secret admission and
public deployment outcomes. Only a secret consumed by a currently rendered
public unit may trigger public ingress closure.

## Portal role provisioning

The [provisioning contract](admin-portal-secrets.md#live-hba-before-login)
installs and reloads the signed HBA on the live cluster and proves denials
before LOGIN. It also defines root-owned installer siblings, every-run
invocation and stdin-only password delivery. An unconsumed portal URL cannot
close Caddy.

## Optional connector removal

Both `install.sh` and `render-units.sh` stop cloudflared and remove
`trachuan-cloudflared.container` from `/srv/trachuan/host/quadlet/` and
`/home/trachuan/.config/containers/systemd/` when the signed active bundle omits
it. Prune before template expansion, then reload the user manager. Absence is
normal; other failures fail closed. Never expand a retained cloudflared
placeholder with a caddy-only manifest. Preserve operator hold and secret
records. Prove compatible rollback, later reinstall and removal after reboot
without interrupting public recovery.

## Held connector confirmation

`Host.confirm` cannot require a held/never-started connector container: Quadlet
uses `podman run --rm` and removes it on stop.
[Quadlet source](https://github.com/containers/podman/blob/main/pkg/systemd/quadlet/quadlet.go)

For cloudflared under a verified hold, compare rendered Quadlet bytes to the
signed template/digest, checking exact socket mount, token Secret and hold
condition. Require successful generator dry-run, `LoadState=loaded`, expected
`SourcePath`, `ActiveState=inactive` and `MainPID=0`. For
`Result=exec-condition`, read the named signed command's `status=75` from
`systemctl --user show`'s `ExecCondition` property. `ExecMainStatus` stays zero
after a skipped condition and cannot establish that result. An intentionally
stopped/never-started unit may have `Result=success`. Failed/activating state or
condition exit 255 fails.

`podman image inspect` must show the manifest reference in RepoDigests. Do not
start a held unit or require a container to exist. Use `podman container exists`
to distinguish absence from inspection failure; if present it must not run.
Public loopback/edge and all non-connector checks still apply. Without a hold,
require exact running image and container as before.
[Generator verification](https://docs.podman.io/en/latest/markdown/podman-systemd.unit.5.html)

## Proofs

Use fake files/commands/clocks to interrupt every marker/canonical transition
and repeat it. Race emergency holds against reconcile with correct lock order; a
long deploy cannot delay an emergency hold. A deploy set keeps a live claim or
ledger pin's inode and link count 2, replaces nothing under a ledger, and after
a failed locked set writes canonical `held\n` only when absent, whatever the
ledger presence, never `deployment held\n`
([hold commands](ingress-recovery-closure.md#hold-commands)). Cover
missing/unreadable state, private secret failure continuation, a launch hold set
before the secrets and scoped ingress.

Test held confirmation with absent, removed, stopped and unexpectedly running
containers; wrong digest/unit/SourcePath; condition status versus main status;
and failed generator output. Reboot with operator/restore/private holds. Prove
directory labels/IDs, stale socket cleanup, health ACLs, rootless condition
startup refusal and both-listener drain. The secret companion owns role/HBA,
installer-sibling and partition failure proofs. Keep route closed until gates
pass.
