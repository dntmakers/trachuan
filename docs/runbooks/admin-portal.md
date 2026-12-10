# Launch and hold the admin portal

Follow the [release order](../design/admin-portal-release.md). The coordinator
owns tags, host configuration, private identity input and acceptance evidence.
Keep the Access route closed until the staged checks below pass.

## Turn the portal's secrets on

This is release step 4. Until it runs, the portal and connector partitions are
[not configured](../design/admin-portal-unconfigured.md): the updater skips them
with no marker and no alarm. `sudo cat /srv/trachuan/state/deploy/secrets.json`
shows status `current`, the message
`Vault secrets reconciled; portal: not configured; connector: not configured`
and `"unconfigured":["portal","connector"]`, and the metric
`secrets_unconfigured` is 1 for both scopes. Run it on a host whose installed
updater is the compatible one or later (step 2), before the connector release
(step 5), in this order:

1. Confirm the reviewed OCI plan from step 1 grants Vault reads of
   `auth_admin_portal_db_password`, `server_admin_owner_email` and
   `cloudflared_tunnel_token`: `tofu plan -detailed-exitcode` in `deploy/oci`
   exits 0. Team hostname and AUD are nonsecret values in
   `deploy/host/server.env`, supplied by the coordinator with host/socket
   settings.
2. Set the operator hold and confirm both `/srv/trachuan/state/admin-hold` and
   `/srv/trachuan/state/holds/operator-hold` exist. The first provisioning of
   the portal role needs it:

   ```sh
   sudo /usr/local/libexec/trachuan/trachuan-deploy hold set operator
   ```

3. Create the three Vault secrets one after another, in the OCI Console; Vault
   cannot create them as one set. Keep owner email and tunnel token in Vault;
   portal DB credentials follow the
   [role contract](../design/database-roles.md#auth-grants). Never put an owner
   email in Git or a command argument. If a run reads a partition while only
   some of its names exist, `secrets.json` reports that partition `failed`
   without a marker for a few minutes; every later run checks again, and the
   failure clears once all of them exist.
4. Wait for the next run that reads the public secrets. No command forces it; it
   comes at most an hour after the last one. `secrets.json` then reads
   `current`, `Vault secrets reconciled` with no `not configured` clause and
   `"unconfigured":[]`, `secrets_unconfigured` is 0 for both scopes, and
   `/var/lib/trachuan-deploy/` holds `portal-secrets-state.json` and
   `connector-secrets-state.json`. Keep the hold until controlled opening in
   step 6.

If a scope stays in `unconfigured` after such a run (`last_success_at` later
than the creation), the host cannot read that partition's names. Check from the
MacBook that each name exists with the metadata-only `oci vault secret list`
call of the
[runtime pre-tag checks](../design/database-roles-rollout.md#pre-tag-checks),
with that name, and that the plan grants it. Do not tag step 5 until the
`unconfigured` list is empty: the release's declared consumers then refuse it or
mark the partition. Status `failed` with
`portal: provisioning: OperatorHoldRequired` means the secrets came before the
hold; set it, and the next run clears the failure.
`portal: trace check failed: PostgreSQL role` means the role check could not
reach PostgreSQL; it clears on the first run after PostgreSQL is back.
Portal-only credential failure with no public consumer keeps Caddy running.
Deleting the secrets again after a partition is configured is not supported: it
fails until they exist again.

A partition that fails with `<scope>: <name>: NotAuthorizedOrNotFound` while it
was never configured has a marker left by a candidate that did not end active
(an activation deferred, interrupted or rolled back, or a bootstrap that failed
after its marker step): `ls /srv/trachuan/state/holds/` shows
`portal-secret-hold` or `connector-secret-hold`, and `/var/lib/trachuan-deploy/`
has no `<scope>-secrets-state.json`. Every run fails that partition, and
`secrets_failed` alarms after 30 minutes. No command removes a private marker.
The one supported remedy is to turn the partition on: set the hold and create
its names as in steps 2 and 3 above; the first run that reads every value clears
the marker. Keeping the partition off instead is retirement, which no procedure
covers ([markers](../design/admin-portal-unconfigured.md#markers)).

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
under root-owned libexec and that the operator hold is set. The new updater must
provision the live HBA and prove denials before enabling the portal role's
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

In step 6, enable the signed `server.env` setting under hold. Publish route and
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
[restore procedure](../design/backups-restore-hold.md); isolated monthly
`restore-auth.sh` remains unchanged.
