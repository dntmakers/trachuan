# Launch and hold the admin portal

Follow the
[release order](../design/admin-portal.md#release-order-and-rollback). The
coordinator owns tags, host configuration, private identity input and acceptance
evidence. Keep the Access route closed until the staged checks below pass.

## Before the compatibility tag

Complete the reviewed OCI plan, including named secret access. Keep owner email
and tunnel token in Vault; portal DB credentials follow the
[role contract](../design/database-roles.md#auth-grants). Team hostname and AUD
are nonsecret values in `deploy/host/server.env`, supplied by the coordinator
with host/socket settings. Never put an owner email in Git or a command
argument.

In release step 1, seed canonical operator hold on the host as root before
creating the step-2 tag. The new helper is not installed yet. Write atomically
and sync both file and parent:

```sh
sudo python3 -I - <<'PY'
import os
from pathlib import Path
import tempfile

path = Path('/srv/trachuan/state/admin-hold')
fd, staged = tempfile.mkstemp(prefix='.admin-hold.', dir=path.parent)
try:
    with os.fdopen(fd, 'wb') as output:
        os.fchmod(output.fileno(), 0o644)
        output.write(b'held\n')
        output.flush()
        os.fsync(output.fileno())
    os.replace(staged, path)
    parent = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(parent)
    finally:
        os.close(parent)
finally:
    Path(staged).unlink(missing_ok=True)
PY
```

Confirm the root-owned canonical file exists before tagging. Step 2 immediately
mirrors it as `holds/operator-hold`; an updater timer tick cannot outrun initial
hold creation. Keep it through the compatible, floor-only and disabled connector
releases. Portal-only credential failure with no public consumer keeps Caddy
running.

## Preflight from the MacBook

After Access/tunnel/DNS configuration, run the delivered checker from the
checkout with proxies unset. Replace the two placeholders with the reserved host
address and the exact hostname committed as `SERVER_ADMIN_ACCESS_TEAM_DOMAIN`:

```sh
HOST_ADDRESS='<reserved-host-ip>'
ACCESS_TEAM='<team>.cloudflareaccess.com'
env -u HTTPS_PROXY -u https_proxy -u HTTP_PROXY -u http_proxy \
  python3 -I deploy/cloudflare/admin_portal_check.py \
  --apex trachuan.vn \
  --www www.trachuan.vn \
  --admin admin.trachuan.vn \
  --host-address "$HOST_ADDRESS" \
  --access-team "$ACCESS_TEAM"
```

All five options are required; `--access-team` is the bare team hostname, not an
issuer URL. The checker emits PASS/FAIL lines and exits zero only when every
check passes. Capture its exit status before filtering output. It needs no owner
email, Access cookie or tunnel token. It checks public DNS/CAA, direct public
origin, admin Access redirect/TLS and HTTP behavior; it does not prove MFA,
origin JWT checks, database privileges or connector isolation.

## Complete the release gates

Use the [delivery map](../design/admin-portal-delivery.md) for order and owned
paths. Confirm the compatible installer copied trusted helper/provisioning files
under root-owned libexec and mirrored the seeded operator hold. The new updater
must provision the live HBA and prove denials before enabling the portal role's
LOGIN, even without a PostgreSQL restart. A single-file bind-mounted old repair
script is not proof that the new policy ran.

Verify the floor-only release committed its stored floor before the separate
connector release. Connector and server use container UID/GID 65532; mounted
secrets match, and only the connector token enters cloudflared. Keep the portal
disabled until the coordinator supplies exact settings and host network/memory
proofs. Missing connector credentials hold connector without failing a public
deploy or blocking its repair release.

Before opening, run host/socket/SELinux, shared-label, transport-denial,
role/HBA, secret-scope, restore-fence and browser fixture proofs. Configure
Access MFA with origin closed and hold set, inspect authenticators, revoke
sessions and require a fresh independent challenge. Run preflight again after
DNS/TLS changes.

In step 5, enable the signed `server.env` setting under hold. Publish route and
clear only operator hold for controlled Access/browser and read-only acceptance:

```sh
sudo /usr/local/libexec/trachuan/trachuan-deploy hold clear operator
sudo -iu trachuan
export XDG_RUNTIME_DIR="/run/user/$(id -u)"
systemctl --user start trachuan-cloudflared.service
systemctl --user is-active trachuan-cloudflared.service
```

Clearing the hold does not start the connector, which earlier releases leave
stopped, so start it and require `active`. If it does not become active, set
operator hold again and stop it as in
[close admission](#close-admission-and-recover). Verify admin health, anonymous
denial, current JWT validation, expired POST, logout, stylesheet/error states
and read-only list/history. Mutation proofs use scratch data. Any failed opening
restores operator hold and closes the route. Do not clear deploy, restore or
private-secret holds to force a launch.

## Close admission and recover

Set the root-owned hold before closing the edge route, then stop connector from
the trachuan user manager:

```sh
sudo /usr/local/libexec/trachuan/trachuan-deploy hold set operator
sudo -iu trachuan
export XDG_RUNTIME_DIR="/run/user/$(id -u)"
systemctl --user stop trachuan-cloudflared.service
```

Use the CLI for access administration while the portal is held. A secret failure
is diagnosed from fixed secret/admin-health outcomes, not raw records or values.
A suspected tunnel compromise also revokes Access sessions, rotates the token,
force-disconnects replicas and verifies only the trusted replica remains before
reopening; follow
[incident controls](../design/admin-portal.md#threats-and-release-tests).

For manual HBA repair, stream the current signed host copy as documented in
[host repair](host.md#repair-an-initialized-cluster). Never execute the
potentially stale `/usr/local/bin/repair-postgres-auth.sh` bind mount.
Production restore hold is a host-side operator action using
`trachuan-deploy hold set|clear restore` and
[restore procedure](../design/backups.md#restore-ingress-hold); isolated monthly
`restore-auth.sh` remains unchanged.
