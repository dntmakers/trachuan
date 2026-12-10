# Admin portal: release order

The [portal boundary](admin-portal.md) owns identity and exposure. This note
owns the order of the portal's releases and host steps and their rollback. The
[implementation slices](admin-portal-delivery.md) own file ownership. Steps 2
and 3 list the private secret names before their secrets exist, which the
[unconfigured partition](admin-portal-unconfigured.md) rule allows.

## Steps

1. Keep ADR 0006 and [deployment](deployment.md#domain-and-dns) approval and
   entitled-only serving. Configure Access/tunnel with route closed; apply the
   reviewed OCI plan, including the Vault read grant for each of
   `auth_admin_portal_db_password`, `server_admin_owner_email` and
   `cloudflared_tunnel_token`. No secret value and no hold exist yet.
2. Ship the signed compatibility release: only caddy upstream, no new Quadlet
   `Secret=` lines. Install the root-owned hold helper. Ship role SQL/HBA/PUBLIC
   restrictions; the new updater provisions idempotently after secret
   reconciliation, including no-op images. Update `render-units.sh`,
   `install.sh`, `updater/install-updater.sh`, `deploy_secrets_state.py`,
   `deploy_secrets.py`, `deploy_run.py`, `deploy_host.py`, `deploy_activate.py`,
   `deploy/github/manifest.py`, `deploy/host/updater/deploy_verify.py`,
   `deploy/host/updater/deploy_io.py`, Vault allowlists and Go verification.
   Prove optional-unit pruning, held confirmation and connector-only failure
   continuation before the next release.
3. Publish a separate signed floor release setting `release_floor` to the
   compatible sequence. Keep portal disabled and no connector/secret
   declarations; confirm the stored floor is committed before step 5. Rehearse
   signed rollback and below-floor refusal on isolated state, preserving holds,
   roles and audit.
4. Turn the portal's secrets on. This is a host step, not a release, on a host
   whose installed updater is the compatible one or later (step 2), so
   `trachuan-deploy hold set operator` exists and the private partitions read as
   not configured. Set the operator hold, then create
   `auth_admin_portal_db_password`, `server_admin_owner_email` and
   `cloudflared_tunnel_token` in Vault together. The first probe that reads all
   of a partition's names configures it: for the portal it records the versions,
   creates the Podman secrets and provisions the role under the hold. Step 5
   waits until `deploy/secrets.json` lists no `unconfigured` scope. Keep the
   operator hold until the controlled opening in step 6. The
   [launch runbook](../runbooks/admin-portal.md) owns the commands.
5. Publish the signed connector release with caddy plus pinned cloudflared. Add
   server Quadlet `Secret=server_admin_owner_email` and
   `Secret=auth_admin_portal_database_url`, socket/holds mounts and disabled
   portal settings. Verify role proofs before URL injection; operator hold
   stays. Connector removal on compatible rollback must prune both unit copies
   before template expansion. Run `make pre-push`, `make test`,
   `make test-integration`, `make e2e` and deploy Python checks; require green
   CI on each exact commit.
6. Enable with `SERVER_ADMIN_ENABLED=true` in `deploy/host/server.env` under
   operator hold. Pass plan, memory, TLS, HTTPS redirect, socket, network, JWT,
   MFA and fixture-browser gates. Publish route; clear hold for controlled
   Access/browser and read-only acceptance. Failure restores hold and closes
   route. Prove writes on scratch data and keep corpus releases separate.

## Rollback and disabling

- Steps 2 and 3: once step 3 has committed its floor, no signed rollback goes
  below step 2. Before that, only the floor stored by earlier releases bounds
  it, and a rollback below step 2 reinstalls an updater whose policy does not
  list the private names, so it neither reads nor marks the private partitions.
  Holds, roles and audit stay in both cases.
- Step 4 is a host step and has no release rollback. Once a partition is
  configured, deleting its secrets is a failure, not a rollback.
- Step 5: a compatible rollback prunes both connector unit copies before
  template expansion and keeps the Vault secrets, Podman secrets, role, holds
  and markers of a configured partition, which stays configured. A partition
  that was never configured but got a marker for the step-5 candidate keeps that
  marker as its only trace and fails privately until its names exist
  ([markers](admin-portal-unconfigured.md#markers)).
- Step 6: restore the operator hold and close the route; recover access through
  the CLI.

Returning a configured partition to not configured is not supported, and this
note defines no retirement procedure
([unconfigured partitions](admin-portal-unconfigured.md#transitions)).
