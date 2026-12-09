# Ingress recovery host proofs

This note owns the live OL9.8 proofs for the ingress bridge: what systemd 252,
SELinux, Python 3.9 and the host must show before the bridge merges, before it
reaches production and before the enabler. Fixture proofs stay in
[proofs](ingress-recovery-proofs.md),
[packaging](ingress-recovery-packaging.md#proofs),
[rollout](ingress-recovery-rollout.md#proofs) and
[closure](ingress-recovery-closure.md#proofs). Documentation and model checks
are not host evidence. Record each result (command output, exit status, pass or
fail) in the pull request, never secret values.

## Throwaway instance

Use a new OCI A1 instance in a scratch compartment with OL 9.8 aarch64, a block
volume mounted at `/srv/trachuan/data` as in
[data volume](../runbooks/data-volume.md), no production DNS, Vault grant or
secret. Run as `opc`; lines marked `(t)` run in `sudo -iu trachuan` after
`export XDG_RUNTIME_DIR=/run/user/$(id -u)`. Set `U=$(id -u trachuan)` once the
user exists. Delete the instance afterwards.

```sh
grep -E '^(ID|VERSION_ID)=' /etc/os-release; uname -m; getenforce
systemctl --version | head -1; python3 --version; rpm -q glibc
```

Expected: `ol`, `9.8`, `aarch64`, `Enforcing`, `systemd 252`, `Python 3.9.x` and
a `glibc-2.34` package. Record the exact versions.

Setup, in order:

1. Copy `deploy/host/` from a `main` checkout to `/tmp/main-host`, put the
   current production `images.env` in it, and run
   `sudo bash /tmp/main-host/install.sh /tmp/main-host`.
2. Create every Podman secret `trachuan-postgres.container` mounts, with
   throwaway values, and start PostgreSQL as in
   [first start](../runbooks/host.md#first-start-and-database-authentication).
   The cluster now has `main`'s initdb HBA. If the pgBackRest entrypoint refuses
   throwaway backup values, give it a throwaway bucket (unverified).
3. Copy the branch's `deploy/host/` to `/tmp/branch-host` with the same
   `images.env` and run
   `sudo bash /tmp/branch-host/install.sh /tmp/branch-host`. With no
   `state.json` the support check passes and `elect-ingress` completes closed.

## Before merge

Every item must pass. They need no signed release.

H1. Units load as designed:

```sh
sudo systemd-analyze verify /etc/systemd/system/trachuan-ingress-election.service
systemctl cat trachuan-ingress-election.service | grep RuntimeDirectoryPreserve
systemctl show -p Wants -p After "user@$U.service" | grep -o 'trachuan-ingress-election.service' | sort | uniq -c
(t) systemctl --user show -p ExecCondition trachuan-caddy
```

Expected: no verify output, `RuntimeDirectoryPreserve=yes`, a count of 2, and
`path=/usr/bin/python3 ; argv[]=/usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy`.

H2. Boot ordering. Run `sudo reboot`, then:

```sh
systemctl show -p ActiveState -p Result -p ActiveEnterTimestampMonotonic trachuan-ingress-election
systemctl show -p ActiveState -p ExecMainStartTimestampMonotonic "user@$U.service"
ls -ldZ /run/trachuan-ingress
(t) systemctl --user is-active trachuan-postgres
```

Expected: the election unit `active`, `Result=success`, its
`ActiveEnterTimestampMonotonic` below the user manager's
`ExecMainStartTimestampMonotonic`; the directory root:root `0755` (record its
SELinux label); PostgreSQL `active`.

H3. Gate exits in the user manager's SELinux context. With no election
(`/run/trachuan-ingress` empty after H2):

```sh
(t) systemd-run --user --unit=gate-75 -p RemainAfterExit=yes /usr/bin/python3 -I /usr/local/libexec/trachuan/ingress-hold.py caddy
(t) sleep 2; systemctl --user show -p ExecMainStatus gate-75
```

Expected `ExecMainStatus=75`. Then publish a test projection and election with
the branch codec (names as on this branch), as root. `-B` keeps Python from
writing `__pycache__` into the installed tree, which the launcher then refuses
(`updater tree invalid: unsafe support file __pycache__`):

```sh
sudo python3 -I -B - <<'PY'
import hashlib, os, sys
tree = os.path.realpath('/usr/local/libexec/trachuan/updater')
sys.path.insert(0, os.path.dirname(tree))
from updater.deploy_ingress_codec import build
from updater.deploy_ingress_elect import boot_id
helper = hashlib.sha256(open('/usr/local/libexec/trachuan/ingress-hold.py', 'rb').read()).hexdigest()
cap = build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode='legacy',
            selection='0' * 64, manifest='0' * 64, helper=helper,
            updater=os.path.basename(os.path.dirname(tree)), floor='0'))
vote = build('BootElection', dict(version=1, boot=boot_id('/'), projection=cap.sha256, mode='legacy'))
for path, raw in (('/srv/trachuan/state/ingress-capability.json', cap.raw),
                  ('/run/trachuan-ingress/election.json', vote.raw)):
    with open(path, 'wb') as out:
        out.write(raw)
    os.chmod(path, 0o644)
PY
```

Rerun the transient unit as `gate-0` and expect `ExecMainStatus=0`. Then:

| Change (as root)                                                       | Expected `ExecMainStatus` |
| ---------------------------------------------------------------------- | ------------------------- |
| `trachuan-deploy hold set deploy`                                      | 75                        |
| `hold clear deploy`, then `hold set restore`                           | 75                        |
| `hold clear restore`, then only marker `holds/restore-hold` (`held\n`) | 75                        |
| Remove that marker; replace `election.json` with `{}`                  | 255                       |
| Rerun the snippet; then remove the projection                          | 255                       |

`trachuan-deploy` is `/usr/local/libexec/trachuan/trachuan-deploy`. After each
row, `sudo ausearch --input-logs -m AVC -ts recent` must print `<no matches>`.
Reset each transient unit with `systemctl --user stop` and `reset-failed`.

H4. Caddy unit under the gate. With the H3 projection and election in place and
a canonical deploy hold set (the throwaway cannot run `trachuan-web`, which
Caddy `Requires=`, so the start ignores requirements):

```sh
(t) systemctl --user start --job-mode=ignore-requirements trachuan-caddy; echo $?
(t) systemctl --user show -p ActiveState -p Result -p NRestarts trachuan-caddy
```

Expected exit 0, `ActiveState=inactive`, `NRestarts=0`, and a journal line that
the start was skipped by its `ExecCondition`. Repeat with the corrupt election
from H3 (exit 255) and read the same properties after 60 seconds: `Result` must
not be `start-limit-hit`; record whether `NRestarts` grows. This answers whether
a failed `ExecCondition` triggers `Restart=on-failure`
([systemd.service 252](https://www.freedesktop.org/software/systemd/man/252/systemd.service.html#ExecCondition=)
lists only other commands). On OL 9.8 it does: `NRestarts=1`,
`Result=exit-code`. With `RestartSec=5` and the default start limit of 5 starts
in 10 seconds, the gate reruns every 5 seconds and never reaches
`start-limit-hit`, so Caddy starts on its own once the state is readable and
open.

H5. A busy initializer keeps the runtime directory:

```sh
sudo install -o root -g root -m 0600 /dev/null /run/trachuan-deploy.lock
sudo flock -n /run/trachuan-deploy.lock sleep 120 &
sudo touch /run/trachuan-ingress/preserve-proof
sudo systemctl restart trachuan-ingress-election; echo $?
systemctl show -p ActiveState -p Result trachuan-ingress-election
ls -l /run/trachuan-ingress/preserve-proof
```

Skip the `install` line when the lock file exists. Expected: nonzero exit,
`ActiveState=failed`, `Result=exit-code`, and the file still present. Clean up
with `sudo rm /run/trachuan-ingress/preserve-proof` and
`sudo systemctl reset-failed trachuan-ingress-election`.

H6. A hung initializer does not hold the user manager. Add
`/etc/systemd/system/trachuan-ingress-election.service.d/hang.conf` with
`[Service]`, `ExecStart=` and `ExecStart=/usr/bin/sleep 90`, run
`sudo systemctl daemon-reload` and `sudo reboot`. After boot, read the H2
properties and `journalctl -b -u trachuan-ingress-election`. Expected: the user
manager and PostgreSQL `active` within about 35 seconds of the election start
job, the start job logged as timed out, the election unit later
`Result=timeout`. Remove the drop-in and reload.

H7. Pre-floor rollback shape. Repeat H6 with `ExecStart=/usr/bin/false`.
Expected: the user manager and PostgreSQL `active`, the election unit `failed`,
`/run/trachuan-ingress` present and empty, gate exit 75. Remove the drop-in.

H8. Migrate pre-check on `main`'s HBA (`postgres-admin.sh` as in
[first start](../runbooks/host.md#first-start-and-database-authentication)):

```sh
(t) /srv/trachuan/host/check-postgres-auth.sh; echo $?
(t) podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh psql -X -h 127.0.0.1 -U postgres -d postgres -c 'CREATE ROLE auth_admin_portal LOGIN'
(t) /srv/trachuan/host/check-postgres-auth.sh; echo $?
```

Expected: 0, then 1 with `postgres-auth: portal role was not rejected by HBA`.
Then `ALTER ROLE auth_admin_portal NOLOGIN` and check: 0. Then
`ALTER ROLE auth_admin_portal LOGIN`, stream the current repair script as in
[HBA repair](../runbooks/host.md#repair-an-initialized-cluster)
(`podman exec -i --user 999:999 trachuan-postgres bash -s </srv/trachuan/host/repair-postgres-auth.sh`)
and check: 0. Finish with `DROP ROLE auth_admin_portal`.

H9. Inherited deploy lock and collation:

```sh
test -e /run/trachuan-deploy.lock || sudo install -o root -g root -m 0600 /dev/null /run/trachuan-deploy.lock
sudo bash -c 'exec 9>>/run/trachuan-deploy.lock; flock -x 9; TRACHUAN_DEPLOY_LOCK_FD=9 /usr/local/libexec/trachuan/trachuan-deploy hold reconcile'; echo $?
sudo bash -c 'exec 9>>/run/trachuan-deploy.lock; flock -x 9; /usr/local/libexec/trachuan/trachuan-deploy hold reconcile'; echo $?
cd /tmp/branch-host/updater && for l in C "$LANG"; do LC_ALL=$l bash -c 'sha256sum __init__.py deploy_*.py main.py proof.py publish.py fixtures/proof-manifest.json | sha256sum'; done; ls /usr/local/libexec/trachuan/updaters
```

Expected: 0, then nonzero (busy); the `C` digest equals the installed version
directory name (record whether the host locale differs). Never let `>>` create
the lock: a `0644` lock makes every command refuse `unsafe deploy lock`. The
glob expands in the inner shell, so each digest uses its own collation.

H10. Python 3.9 path `chmod`, recorded only, since the design uses `fchmod`
([election](ingress-recovery-election.md#selection-digest-and-runtime-files)):

```sh
sudo python3 -I -c 'import os; d = os.open("/run", os.O_RDONLY | os.O_DIRECTORY); os.mkdir("chmod-proof", 0o700, dir_fd=d); os.chmod("chmod-proof", 0o755, dir_fd=d, follow_symlinks=False); print(oct(os.stat("/run/chmod-proof").st_mode & 0o777)); os.rmdir("chmod-proof", dir_fd=d)'
```

Record `0o755` or the exception.

H11. Ancestors and ACLs: record
`stat -c '%n %a %U %G' / /usr /usr/local /usr/local/libexec /srv /srv/trachuan /srv/trachuan/state`
and `getfacl -p /srv/trachuan/state`. H3 passing proves the gate's search-only
walk under them.

H12. The updater creates the runtime directory. With the H3 projection in place
and no hold:

```sh
sudo systemctl stop trachuan-ingress-election
sudo rm -rf /run/trachuan-ingress
sudo python3 -I -B - <<'PY'
import hashlib, os, sys
tree = os.path.realpath('/usr/local/libexec/trachuan/updater')
sys.path.insert(0, os.path.dirname(tree))
from updater.deploy_ingress_codec import build
from updater.deploy_ingress_elect import boot_id
from updater.deploy_ingress_lock import acquire
from updater.deploy_ingress_projection import Projections
raw = open('/srv/trachuan/state/ingress-capability.json', 'rb').read()
vote = build('BootElection', dict(version=1, boot=boot_id('/'), projection=hashlib.sha256(raw).hexdigest(),
                                  mode='legacy'))
root = os.open('/', os.O_RDONLY | os.O_DIRECTORY)
store = Projections(root)
with acquire(root, 0, timeout=30) as lock:
    store.elect(vote, lock)
PY
ls -ldZ /run/trachuan-ingress
```

Expected: no exception, root:root `0755` with the H2 type `var_run_t` (the
SELinux user is the sudo session's), and the H3 gate unit returns 0. Then remove
the test projection and election and reboot.

## Before the bridge reaches production

These need the signed bridge release and the production host; a throwaway cannot
pass the edge probe (`trachuan.vn` TLS) or readiness (`/readyz` needs an active
corpus). In a maintenance window:

- Before tagging, record whether production carries an unbacked deploy marker:
  `sudo ls -l /srv/trachuan/state/deploy-hold /srv/trachuan/state/holds/`
  ([stale-marker rule](ingress-recovery-rollout.md#stale-marker-rule)).
- After the first activation: `trachuan-deploy status` shows `ok` and journal
  `activated`; `(t) systemctl --user show -p Result trachuan-migrate` is
  `Result=success`; the projection mode is `legacy`; `election.json` exists; no
  `caddy-start-owed` remains after the next run; Caddy `active`.
- Reboot once: the H2 properties hold, Caddy `active` within two minutes, and
  the first run logs no `caddy start failed`.

## Before the enabler

Live gates for selected v1, not needed while `ingress_recovery_v1` stays
dormant: `INVOCATION_ID` present in the `ExecCondition` process, equal to the
controller's and new on an automatic restart; `/proc/<root pid>/stat` readable
by the service user (no `hidepid`); `CLOCK_MONOTONIC` agreement between the root
permit issuer and the gate; the five-second `StartUnit` permit handshake; and
the `busctl --user --json=short` shapes the adapter decodes, which
[busctl 252](https://www.freedesktop.org/software/systemd/man/252/busctl.html)
does not document beyond embedding type information: `call` of `StartUnit ss` as
`{"type":"o","data":["/org/freedesktop/systemd1/job/<n>"]}`, `call` of
`ListJobs` as
`{"type":"a(usssoo)","data":[[[id,unit,type,state,job path,unit path],...]]}`
and `get-property` of `InvocationID` as `{"type":"ay","data":[...]}` with 0 or
16 bytes.
