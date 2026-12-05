# Updater processes and secret memory

Drop the updater's child commands to `trachuan` without opening a PAM session.
The host-side Podman client and its ordinary subprocesses then remain within
`trachuan-deploy.service`'s cgroup, so the unit's memory, swap and stop limits
cover secret creation and inspection. Containers and processes started through
the user manager have separate limits as described below.

## Credential switch

Replace `deploy_verify.as_user`'s `runuser` prefix with util-linux `setpriv`:

```text
/usr/bin/setpriv --reuid <trachuan-uid> --regid <trachuan-gid> --init-groups
  --inh-caps=-all --ambient-caps=-all
  /usr/bin/env -i HOME=/home/trachuan USER=trachuan LOGNAME=trachuan
  PATH=/usr/local/libexec/trachuan/bin:/usr/local/bin:/usr/bin:/bin
  XDG_RUNTIME_DIR=/run/user/<uid>
  DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/<uid>/bus
  <absolute-program> <arguments>
```

This is an argument vector, never a shell string. Resolve UID, GID and home from
`pwd`/`grp`; do not hard-code UID 1001. Resolve executables from the fixed path
and refuse an unresolved program. Keep the existing supplementary groups through
`--init-groups`. Clear inherited TUF, proxy, Podman connection, storage and
runtime overrides; explicitly add any necessary nonsecret environment values
from installed host configuration. Do not pass secret values in this vector or
environment. Secret bytes continue through the existing bounded pipes.

Do not set `--no-new-privs` or remove capabilities from the bounding set on this
host wrapper: rootless Podman can need the installed `newuidmap`/`newgidmap`
helpers to establish its subordinate mappings. Container payloads retain their
own existing capability and no-new-privileges restrictions. The wrapper itself
runs as the unprivileged account and grants no new application permission.

[runuser's manual](https://man7.org/linux/man-pages/man1/runuser.1.html)
confirms that it opens a PAM session and recommends `setpriv` when no PAM
session is required.
[setpriv](https://man7.org/linux/man-pages/man1/setpriv.1.html) executes without
PAM. systemd documents that
[`PAMName=`](https://www.freedesktop.org/software/systemd/man/252/systemd.exec.html#PAMName=)
can move processes and their children into a session scope. Do not add
`PAMName=` to the updater or substitute `su`, `sudo`, `runuser` or
`systemd-run --user --scope` in this path.

Use one shared implementation in a new `deploy_user.py`; import it from
`deploy_verify.as_user`, `Host.user`, image pulls, helper cleanup and
`deploy_corpus_lock.AdvisoryLock`'s direct process launch. `install.sh` must use
the same credential switch for commands it launches while running inside the
updater. Audit all `subprocess` calls in the host updater and installer, not
only secret operations. Keep unrelated owner-run backup services in their
existing units; this is not a user-wide swap ban.

`deploy_io.py` is part of this change. Represent user commands as an immutable
`deploy_user.UserCommand` containing the program ID and inner argument vector;
`Host.user` passes that structure to `deploy_io.command`. Validate cancellation
against that inner vector before resolving the executable and constructing the
fixed `setpriv` prefix. Never authorize cancellation by suffix-matching the
wrapped argv or by taking an arbitrary executable's basename. Only these exact
inner operations may bypass a stop request:

- `podman ps -a --no-trunc --filter label=trachuan.updater --format {{.ID}}`, or
  the same filter with `=<32 lowercase hex>` for one helper;
- `podman rm --force --time 0 <64 lowercase hex container ID>`;
- `systemctl --user stop trachuan-caddy.service` with its existing timeout.

Container cleanup requires a finite positive remaining deadline no greater than
the shared cleanup budget and forbids stdin/input files. Reject extra flags,
commands, shell wrappers, altered filters, unresolved programs and raw wrapped
argv with `cancel=True`. Execute only the validated program's fixed absolute
path. `deploy_corpus_lock` uses the same argv builder for its direct launch.
Update command runners and test doubles for this structure rather than adding a
second permissive cancellation path.

## Cgroup boundary

`trachuan-deploy.service` keeps `KillMode=control-group`, `LimitCORE=0`,
`MemorySwapMax=0`, its memory cap and existing timeouts. Add an early startup
check of cgroup v2 and the unit's effective `memory.swap.max` and `memory.max`.
A dropped-UID probe launched through the real command prefix reports its
`/proc/self/cgroup` and effective IDs; require the same cgroup as the updater
and the expected user/group before reading Vault or inspecting a secret. A
failed probe records a fixed `process confinement unavailable` result and stops
the run. Do not fall back to the old prefix.

Every launch uses the same tested wrapper. Forked processes inherit cgroup
membership as documented by the
[kernel](https://docs.kernel.org/admin-guide/cgroup-v2.html#processes). The
startup probe is a configuration check, not protection against a compromised
`trachuan` account deliberately moving itself through its user manager. The
account already controls its rootless Podman storage; this change prevents
accidental escape during trusted updater commands. It does not make Podman
secret storage inaccessible to its owner.

`podman run` payloads and conmon may live in the user manager's own scopes.
`systemctl --user` deliberately starts persistent Quadlet units there. Do not
switch Podman's cgroup manager or assign the whole user slice to the updater;
PostgreSQL's accepted swap policy and independent service memory caps remain.
`podman exec` payloads run in the destination container, so PostgreSQL sessions
keep the existing database swap exception, SQL timeouts and backend cleanup. A
CLI memory limit cannot change a target container's memory policy.

All transient updater `podman run` helpers, including law/frameworks smoke and
model description, go through `deploy_smoke_container.run` and get explicit
`--memory` and equal `--memory-swap` values from
[host budgets](budgets-host.md#updater-helper-containers). On cgroup v2 the
runtime maps equal memory/combined-swap limits to `memory.swap.max=0`;
[the pinned cgroup implementation](https://github.com/containers/podman/blob/v5.8.2/vendor/github.com/opencontainers/cgroups/fs2/memory.go)
shows that conversion. Prove the actual host Podman behavior before enabling
these helpers; CLI flag acceptance alone is insufficient. Payloads keep
`--read-only`, dropped capabilities, no-new-privileges and their existing secret
mounts. Only the full persistent queryembed container uses its separate measured
model memory budget; description mode does not load model weights.

## Stop and recovery

`deploy_io.command` keeps its new process session, dedicated stop exception,
process-group termination and bounded reap. Replacing PAM does not replace
cooperative cleanup. `SIGTERM` interrupts the command loop, which kills the
host-side process group and removes labeled helper containers under the shared
[stop budget](budgets-host.md#updater-stop-budget). `KillMode=control-group`
provides the final kill for host-side descendants on timeout or unit stop.

A service SIGKILL cannot execute Python cleanup, and a separate helper container
can survive it. Reserve the label key `trachuan.updater` exclusively for updater
helpers, with each new helper's value a fresh 32-hex operation ID. No marker
file is needed. At startup, before secret/image/corpus mutations and before any
new helper, `Updater.locked` lists the entire reserved label namespace with
bounded output, validates unique full IDs, removes every matching container
under the shared deadline, then lists again and requires an empty result. Repeat
this pre-helper check before each new `podman run`, so a crash between container
creation and its reply cannot hide it.

Reuse one cleanup routine in `deploy_smoke_container.py` for the startup sweep,
pre-helper sweep and per-operation teardown. Bounds belong to
[host budgets](budgets-host.md#updater-helper-containers). A timeout, too many
IDs, malformed output, failed removal or nonempty confirmation holds ingress and
blocks new helpers and mutations. Do not remove any container outside that
reserved label namespace. Pair recovery runs only after the startup sweep
confirms absence; it cannot open a helper while the sweep is incomplete.

The host's global core-dump prohibition and per-unit `LimitCORE=0` continue.
Podman's default secret driver still stores secrets on disk; this design covers
additional swap copies, not that accepted storage or PostgreSQL's documented
exception. Root or a compromised release remains able to change host policy.

## Implementation, proof and rollout

Change `deploy_verify.py`, `deploy_host.py`, `deploy_io.py`,
`deploy_corpus_lock.py`, `deploy_smoke_container.py`, `deploy_run.py`,
`install.sh` and `systemd/trachuan-deploy.service`; add `deploy_user.py` and
confinement/namespace-cleanup fixtures. `install-packages.sh` verifies the
required util-linux `setpriv` options on Oracle Linux 9.8. Add root-only host
proof commands to the existing updater proof harness and host runbook, using
invented secret bytes only.

Unit tests assert exact argv, environment clearing, numeric ID lookup, refusal
without `setpriv`, no PAM fallback, startup-check refusal, bounded secret pipes,
helper caps and reserved-namespace cleanup. Test cancellation with real
generated `setpriv` argv and absolute `/usr/bin/podman` and `/usr/bin/systemctl`
paths: valid cleanup and Caddy stop succeed; extra flags, fake paths, raw
wrapped argv, stdin and invalid deadlines fail. Test
multiple/malformed/oversized sweep results, stop during a sweep and a required
empty confirmation before the next helper. On an Oracle Linux 9.8 cgroup v2
host, prove real `podman pull`, `secret create`, `secret inspect --showsecret`,
image inspect, `exec`, advisory lock and installer paths. Inspect both host CLI
and payload cgroups while they are alive; require CLI swap limits and every
helper's `memory.swap.max=0`. Use a synthetic pipe so no test logs a real
secret.

In the same proof, terminate the unit during pull and secret inspection,
exercise both timeout paths, and require no host-side orphan. SIGKILL a helper
run, then require the next run to remove only that helper and block changes
until its absence is confirmed. Confirm persistent PostgreSQL and other Quadlet
units keep their expected separate cgroups and remain healthy. The installed
Podman/SELinux/PAM behavior is unverified until this proof; a different outcome
blocks rollout rather than weakening the boundary.

The shared [contract registry](release-contracts.md#contract-registry) maps
`updater_boundary_v1` to confinement, reserved-namespace sweeps and helper caps.
Its reader/producer baseline includes every launch path, probe and cleanup
consumer above. The PAM-free wrapper and typed cancellation ship in the bridge;
new required checks, sweep/cap paths and changed result fields remain dormant,
with exact previous output and required probes.

After the confirmed floor and actual OL9.8 proof, the shared selector enables
that boundary before target-specific secret reconciliation or a new helper.
`Updater.locked` applies a committed or open-journal selection before Vault,
secret inspection and recovery; a newly verified target must pass the same
checks before continuing. Reinstalling a bundle cannot disable the receipt or
reintroduce PAM. Ordinary, bootstrap, corpus and pair/recovery paths use this
same selection. Include the central first-bridge interruption proof. A required
confinement or sweep failure holds ingress without fallback. This adds no cloud
service or user-wide limit.
