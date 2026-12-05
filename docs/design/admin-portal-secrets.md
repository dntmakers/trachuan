# Admin portal: secret reconciliation and provisioning

The [host controls](admin-portal-host.md) own holds and socket isolation. This
note owns secret scope, activation admission and live-cluster role provisioning.
The [release order](admin-portal.md#release-order-and-rollback) seeds operator
hold before the compatible release can run.

## One ingress rule

One `ingress_scope` function classifies each secret and its derived dependencies
against the currently rendered, verified Quadlet consumers. Only consumption by
a public unit permits `secure_ingress` to set public deploy hold or stop Caddy.
Public units are postgres, migrate, queryembed, server, web and caddy;
cloudflared is not public. Unknown/unreadable private state cannot escalate its
scope.

An unconsumed `auth_admin_portal_db_password`, its derived
`auth_admin_portal_database_url`, and `server_admin_owner_email` are
portal-only. They set `portal-secret-hold` and cannot close Caddy while no
rendered public unit declares them. After the server unit consumes the
URL/email, replacement follows the public-consumer rule because that unit needs
recreation. Compute scope from actual declarations and dependency closure, never
just from a secret name or a pending flag. Candidate-only requirements may
withhold activation before mutations; they do not turn an unconsumed secret into
a current consumer.

Use the classifier in normal reconciliation, exceptions, interrupted commands,
corrupt-state handling, `Secrets.secure_ingress`, `Updater.secret_pending` and
`Updater.failure`. A private failure cannot call the public recovery path. Tests
assert no public service command for an unconsumed portal or connector secret,
even when initial provisioning fails or state cannot be decoded.

## State and retries

Keep ordinary public records in `/var/lib/trachuan-deploy/secrets-state.json`,
portal credential records in `portal-secrets-state.json`, and the tunnel token
in `connector-secrets-state.json`. Each has bounded `versions`, `pending`,
`held` and `last_success_at`, with strict secret membership. Portal storage
membership stays stable when the URL becomes consumed; the classifier decides
ingress and restart effects separately. Legacy records remain decodable. Private
pending records never make the global updater infer a public hold without a
public consumer. Mixed work runs each scope independently.

`ingress-hold.py` applies the shared `held`/`clearing` state machine to private
markers and pending intent. Set the marker first, record pending version before
replacement, then update Podman. A crash before recording intent stays held
until a valid version is fetched and recorded. Commit the reconciled versions;
clear writes `clearing` before removing pending state and unlinks the marker
last under both locks. Marker-only state never silently authorizes admission.

For connector-only work, stop only cloudflared, replace its mounted token and
verify its installed unit/image. Another hold keeps it stopped; do not defeat a
hold for a probe. Otherwise clear its marker and start/probe. Failure restores
held/pending state and stops connector. If the signed installed bundle has no
connector, reconcile only the token secret/version and prove unit/container
absence; no image or restart is required. Container absence alone does not prove
that a connector bundle is absent.

`Secrets.missing(candidate.files)` excludes `cloudflared_tunnel_token` from its
blocking public requirement set. Record a missing token in the connector
partition, set its marker before unit startup and keep connector stopped; do not
reject an image, retained rollback, corpus or frameworks activation for it. A
candidate public unit's missing required URL/other secret still withholds that
candidate before public service changes.

`Secrets.run` returns `proceed=true` after portal-only/connector-only failures
when public requirements remain usable, including forced calls before each
phase. It records private failure in `deploy/secrets.json` and the corresponding
partition, with fixed scope/reason and no values. Public phases continue to a
repair/removal release. With no independent public failure, `deploy/result.json`
keeps the public outcome (`ok`, `current`, `verified` or `skipped`) and the
updater exits successfully; do not turn a private `secrets_failed` into
`deploy_failed`. Existing public failures/stopped journals remain failures.
Admin health and the secret alarm report private availability without a false
deploy alarm.

Update `deploy_secrets_state.py`, `deploy_secrets.py` and `deploy_run.py`
together. Cancellation permits exact bounded connector/combined-edge stop
commands in `deploy_io.py`; no raw exception or credential enters output.

## Trusted provisioning inputs

Source files are `deploy/host/provision-admin-portal.sql`,
`provision-admin-portal.sh` and `admin-portal-pg_hba.conf`. Install them
root:root under `/usr/local/libexec/trachuan/`. `install-updater.sh` receives
`$bundle/updater`, so resolves these three regular, non-symlink sibling files
from its parent. Before the provisioning slice lands, all three may be absent
only on an installation with no existing provisioning support. A partial set is
invalid. Once the wrapper is installed, every later compatible bundle must
supply the complete set; never fall back to stale installed inputs. Install the
shell wrapper `0755` and SQL/HBA `0644`, using atomic replacement.

The root updater calls `Host.provision_admin_portal` from every `Secrets.run`
when the password's Podman secret is available, including unchanged versions and
no-op images, under deploy/backup locks. Initial provisioning and privilege
changes require the pre-seeded operator hold; an absent hold fails portal work
only when the URL remains unconsumed. Later idempotent checks do not set
operator hold. Changed-password provisioning completes before clearing pending
or recreating dependent consumers, using the classifier's ingress scope.

The old updater's first activation installs support; the next new-updater run
fetches/reconciles the secret and provisions before URL injection. No manual
provisioning command or changed image is required. The
[role contract](database-roles.md#auth-grants) remains authoritative.

## Live HBA before LOGIN

Create a new `auth_admin_portal` as NOLOGIN, set its SCRAM password and narrow
grants, and keep it NOLOGIN until the live cluster's HBA is proved. For a policy
change to an existing role, disable its login under operator hold before
replacement. An unchanged, already-proved policy does not toggle login on each
check. Refuse unexpected catalog ownership or excessive grants.

`Host.provision_admin_portal` reads the signed root-owned
`admin-portal-pg_hba.conf` and streams its bytes over `podman exec -i` into a
fixed installer in the live `trachuan-postgres` container as its PostgreSQL OS
user. Resolve and verify `SHOW hba_file` against the expected live PGDATA path;
reject symlinks or another target. Atomically install mode `0600` with the
PostgreSQL owner and issue `pg_ctl reload` before enabling LOGIN. Bootstrap or a
changed host-side script alone does not repair an already-running cluster.

The signed replacement retains the approved active role map and preserves
existing client routes. Before broad legacy rules it permits the portal role
only in auth on local/127.0.0.1/::1 with SCRAM, then rejects that role on every
other database/address. Verify `pg_hba_file_rules` has no parse errors and the
expected first-match order; that view describes the file, not loaded state.
Fresh outside-auth probes must be rejected by HBA before password exchange while
the role is NOLOGIN. Only then enable LOGIN, prove auth success, repeat
cross-database denials and check PUBLIC TEMP, note, account-table, Goose and
direct-sequence denials. No new URL is injected before those proofs. Failure
keeps portal held and the new role NOLOGIN.
[HBA reload and first-match rules](https://www.postgresql.org/docs/18/auth-pg-hba-conf.html),
[HBA inspection](https://www.postgresql.org/docs/18/view-pg-hba-file-rules.html).

Do not execute the in-container single-file bind mount of
`repair-postgres-auth.sh`: atomic host replacement can leave that mount attached
to its old inode until container recreation. Manual repair streams the current
host copy over stdin, as the
[host runbook](../runbooks/host.md#repair-an-initialized-cluster) shows.
Automatic provisioning always uses the root-owned libexec input and reloads the
live cluster, even when PostgreSQL did not restart.

## Password delivery

Follow `Host.provision_activator` for the rootless Podman context and
`podman exec -i trachuan-postgres /usr/local/bin/postgres-admin.sh`. Capture
`auth_admin_portal_db_password` from the host Podman store into bounded updater
memory. Stdin carries one base64 password line followed by signed SQL. A fixed
in-container reader decodes `ADMIN_PORTAL_DB_PASSWORD`, exports it and feeds the
remaining SQL to bounded `psql -X` as postgres on auth. SQL uses `\getenv` and
`format(... %L ...)`, with statement/error logging disabled and tracing off.
Unset the variable afterward. Values never enter arguments, other files or
output. Add no postgres Quadlet `Secret=` mount for the portal password.

Idempotent SQL enforces role attributes and password on every run. Derived URL
sets `require_auth=scram-sha-256`; the portal pool enforces it independently.
Host schema/catalog checks use postgres; portal readiness uses only granted
zero-row projections. Revoke PUBLIC database rights including TEMP, schema
creation and application routine execution only after explicit grants preserve
existing clients. Keep `auth_owner` ownership and only the supporting
`account_email(text)` execution grant. This does not apply the wider corpus-role
cutover. Compatible rollback preserves roles, HBA, PUBLIC restrictions and
holds.

## Proofs

Exercise crashes through each marker/canonical transition, private-state
corruption, missing tokens, first provisioning before any URL consumer exists,
current-consumer promotion and forced secret checks before every public phase.
Assert Caddy remains untouched for unconsumed portal/connector failures and only
secret/admin alerts fire. Test malformed/partial installer siblings before and
after provisioning support becomes required.

Use an existing PostgreSQL container whose mounted repair script still has the
old inode: stream the new root-owned HBA without restarting, prove reload and
denials before LOGIN, then verify manual stdin repair preserves them. Check
stdin password secrecy, role idempotence, delayed new-updater provisioning and
candidate admission. Tests use synthetic secrets/data and enforcing host gates;
no production action is claimed by this design.
