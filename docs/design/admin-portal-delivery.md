# Admin portal: implementation slices

[Release order](admin-portal-release.md) controls deployment; slices below
control file ownership. Each file has one slice owner across all release passes,
including tests and generated output. Living design/runbook updates remain with
the coordinator outside worker ownership. All paths below are exact
checkout-relative paths.

The policy slice is the sole lane exception: the coordinator assembles disjoint
devops and backend briefs and lands each policy update as one commit because the
two policy copies must remain byte-identical. Every other slice stays in one
AGENTS lane. A slice can span the compatibility/floor/connector passes while
retaining ownership; that does not combine their separately signed releases.

## Landing sequence

Land in this order: 1, 2, 3, 4, 5, 6, 8, 7, 9, 10, 11, 13, 12, 14, 15. Slice 8's
renderer/mount support precedes policy expansion in 7. Slice 13 must start
`adminportalfixture` and export `E2E_ADMIN_URL` before browser specs in 12. The
table identifiers remain stable; its rows are an ownership catalog.

Preflight is done in PR 718 (`deploy/cloudflare/admin_portal_check.py` and
`deploy/cloudflare/admin_portal_check_test.py`); its current CLI requires
`--access-team`. Vault IAM is done in PR 723 for owner email/tunnel token. Slice
7 retains the same IAM files for the later named portal DB password grant and
matching test; prove that grant before release step 4 creates the new password
secret.

## Owned files

| Slice | Slice / lane                                  | Status / size             | Exact owned files                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ----- | --------------------------------------------- | ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1     | Store / backend                               | Done baseline, PR 722 / M | `apps/server/sql/framework_entitlement_portal.sql`; `apps/server/internal/store/framework_entitlement_portal.go`; generated `apps/server/internal/store/framework_entitlement_portal.sql.go`; generated `apps/server/internal/store/querier.go`; `apps/server/internal/store/framework_entitlement_portal_integration_test.go`; `apps/server/internal/store/framework_entitlement_portal_filter_integration_test.go`; `apps/server/internal/store/framework_entitlement_portal_race_integration_test.go`; new `apps/server/internal/store/framework_entitlement_portal_pages_integration_test.go`; new `apps/server/internal/store/framework_entitlement_portal_role_integration_test.go`; new `apps/server/internal/store/testdata/admin_portal_role.sql`                                                                                                             |
| 2     | Form-token authority / backend                | Done, PR 726 / S          | `apps/server/internal/adminform/token.go`; `apps/server/internal/adminform/token_test.go`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| 3     | Key cache / backend                           | Done, PR 728 / S          | `apps/server/internal/adminjwks/cache.go`; `apps/server/internal/adminjwks/cache_test.go`; `apps/server/internal/adminjwks/concurrency_test.go`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| 4     | Transport and verification / backend          | Done, PR 811 / M          | `apps/server/internal/adminportal/portal.go`; `apps/server/internal/adminportal/listener.go`; `apps/server/internal/adminportal/middleware.go`; `apps/server/internal/adminportal/jwt.go`; `apps/server/internal/adminportal/holds.go`; `apps/server/internal/adminportal/health.go`; `apps/server/internal/adminportal/metrics.go`; `apps/server/internal/adminportal/errors.go`; `apps/server/internal/adminportal/portal_test.go`; `apps/server/internal/adminportal/listener_test.go`; `apps/server/internal/adminportal/jwt_test.go`; `apps/server/internal/adminportal/holds_test.go`; `apps/server/internal/adminportal/health_test.go`; `apps/server/internal/adminportal/metrics_test.go`                                                                                                                                                                     |
| 5     | Pages and form payload / backend              | Done, PR 817 / M          | `apps/server/internal/adminportal/routes.go`; `apps/server/internal/adminportal/forms.go`; `apps/server/internal/adminportal/form_state.go`; `apps/server/internal/adminportal/assets.go`; `apps/server/internal/adminportal/templates/shell.html`; `apps/server/internal/adminportal/templates/allowlist.html`; `apps/server/internal/adminportal/templates/confirm.html`; `apps/server/internal/adminportal/templates/history.html`; `apps/server/internal/adminportal/static/admin.css`; `apps/server/internal/adminportal/routes_test.go`; `apps/server/internal/adminportal/forms_test.go`; `apps/server/internal/adminportal/form_state_test.go`; `apps/server/internal/adminportal/templates_test.go`                                                                                                                                                           |
| 6     | Application wiring and test bridge / backend  | Done, PR 825 / M          | `apps/server/internal/app/admin_portal_config.go`; `apps/server/internal/app/admin_portal.go`; `apps/server/internal/app/app.go`; `apps/server/internal/app/admin_portal_config_test.go`; `apps/server/internal/app/admin_portal_integration_test.go`; `apps/server/cmd/adminportalfixture/main.go`; `apps/server/cmd/adminportalfixture/internal/fixture/fixture.go`; `apps/server/cmd/adminportalfixture/internal/fixture/bridge.go`; `apps/server/cmd/adminportalfixture/internal/fixture/jwks.go`; `apps/server/cmd/adminportalfixture/internal/fixture/fixture_test.go`; `apps/server/cmd/adminportalfixture/internal/fixture/fixture_integration_test.go`                                                                                                                                                                                                        |
| 7     | Policy and state contracts / coordinator      | Pending / M               | Devops: `deploy/host/deploy-policy.json`; `deploy/host/updater/deploy_verify.py`; `deploy/host/updater/deploy_bundle.py`; `deploy/host/updater/deploy_secrets_state.py`; `deploy/host/updater/deploy_vault.py`; `deploy/oci/iam.tf`; `deploy/oci/iam_test.py`; `deploy/host/updater/verification_test.py`; `deploy/host/updater/vault_test.py`; `deploy/host/updater/admin_secrets_state_test.py`; `deploy/host/bundle_test.py`; `deploy/host/updater/repositories_test.py`. Backend: `internal/releaseverify/deploy-policy.json`; `internal/releaseverify/policy.go`; `internal/releaseverify/policy_test.go`                                                                                                                                                                                                                                                         |
| 8     | Trusted host installation and holds / devops  | Done, PR 822 / M          | `deploy/host/ingress-hold.py`; `deploy/host/tmpfiles/trachuan-admin.conf`; `deploy/host/install.sh`; `deploy/host/updater/install-updater.sh`; `deploy/host/render-units.sh`; `deploy/host/render-units-test.sh`; `deploy/host/check-mounts.py`; `deploy/host/admin_holds_test.py`; `deploy/host/admin_install_test.py`; `deploy/host/updater/install_test.py`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| 9     | Provisioning and recovery / devops            | Pending / M               | `deploy/host/provision-admin-portal.sql`; `deploy/host/provision-admin-portal.sh`; `deploy/host/admin-portal-pg_hba.conf`; `deploy/host/check-postgres-auth.sh`; `deploy/host/repair-postgres-auth.sh`; `deploy/host/bootstrap.sh`; `deploy/host/updater/deploy_secrets.py`; `deploy/host/updater/deploy_run.py`; `deploy/host/updater/deploy_host.py`; `deploy/host/updater/deploy_activate.py`; `deploy/host/updater/deploy_store.py`; `deploy/host/updater/deploy_io.py`; `deploy/host/updater/secrets_test.py`; `deploy/host/updater/secrets_run_test.py`; `deploy/host/updater/hold_test.py`; `deploy/host/updater/provision_test.py`; `deploy/host/updater/recovery_test.py`; `deploy/host/updater/io_test.py`; `deploy/host/updater/run_test.py`; `deploy/host/updater/deploy_user.py`; `deploy/host/updater/user_test.py`; `deploy/host/postgres_auth_test.py` |
| 10    | Signing compatibility / devops                | Done, PR 821 / S          | `deploy/github/manifest.py`; `deploy/github/manifest_test.py`; `.github/workflows/images.yml`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| 11    | Admin-health observation / devops             | Done, PR 812 / S          | `deploy/host/watch/observations.py`; `deploy/host/watch/signals.py`; `deploy/host/watch/messages.py`; `deploy/host/watch/storage.py`; `deploy/host/watch/observations_test.py`; `deploy/host/watch/signals_test.py`; `deploy/host/watch/frameworks_release_test.py`; `deploy/host/updater/run_test.py`; `deploy/host/watch/admin_health_test.py`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| 12    | Browser and element parity / frontend         | Done, PR 829 / M          | `apps/web/tests/admin-portal-tokens.test.ts`; `apps/web/e2e-stack/admin-portal.spec.ts`; `apps/web/e2e-stack/playwright.config.ts`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| 13    | E2E orchestration / devops                    | Done, PR 828 / S          | `scripts/e2e.sh`; `scripts/e2e-admin.sh`; `.github/workflows/ci.yml`; `deploy/github/admin_e2e_test.py`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| 14    | Disabled connector and server mounts / devops | Pending / M               | `deploy/host/quadlet/trachuan-cloudflared.container`; `deploy/host/quadlet/trachuan-server.container`; `deploy/host/images.env`; `deploy/oci/network.tf`; `deploy/host/admin_connector_test.py`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| 15    | Host configuration and enablement / devops    | Pending / S               | `deploy/host/server.env`; `deploy/host/admin_config_test.py`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |

Done means the component was delivered in its named PR; merge and final
integration acceptance remain release gates. Store baseline follow-through stays
with the same owner: zero-row readiness, last-page/latest-event helpers, bounded
overlap and wildcard precheck described in the access note must pass before that
component is accepted for launch. Its test-role SQL is self-contained synthetic
setup, so it does not require the production host provisioning script. Do not
reassign its generated querier to another slice.

## Backend seams

Transport defines `New(Config, Dependencies) (*Portal, error)` in `portal.go`.
Dependencies contain `Pages http.Handler`, `Stylesheet []byte`, a key-provider
interface compatible with `adminjwks.Cache`, readiness callback, clock and
metrics observer. Nil pages/stylesheet yield fixed 503, so this package compiles
and tests before handlers exist. The pages slice exports `NewPages` from
`routes.go` and `Stylesheet` from `assets.go`; the final application wiring
constructs them and passes both to transport. No handler-registration edit to a
transport-owned file is needed. Verified identity reaches pages through the
transport context accessor, never through client headers.

Reuse `adminform.New`, `StageForm` and `StageConfirm`; handler state owns
bounded canonical payloads and navigation anchors. Derive the team origin from
the validated hostname before `adminjwks.New`. Config exposes `HoldsDir`,
defaulting to `/srv/trachuan/state/holds`; unit tests inject a private
directory. Application pool wiring forces SCRAM before ParseConfig and verifies
parsed RequireAuth. Readiness uses the granted zero-row projection rather than
Goose metadata.

Health publication does not depend on a constructed `Portal`. `health.go`
exports `NewHealth(path, clock)`; its `Run(ctx, evaluate)` calls `evaluate`
every 5 seconds and writes the file atomically when status or reason differs
from the last write, otherwise every 30 seconds. `evaluate` reads holds, the
readiness callback and key usability itself, so no component needs change
notifications and a hold set by another process shows within 5 seconds. When
`SERVER_ADMIN_ENABLED=true`, wiring creates it at the fixed path
`/run/trachuan-admin/health.json` (tests inject a path) before calling `New`. A
failed `New` runs it with a constant `failed`/`configuration` evaluator, a
socket that cannot be bound with `failed`/`socket`, and otherwise with the
portal's evaluator. Public serving continues in every case.

The store slice exposes one portal facade, `store.NewPortalEntitlements(db)`,
where `db` is `DBTX` plus `BeginTx`. Its methods are `Allow`, `Revoke`,
`ListPage(ctx, after)`, `RevokeTarget(ctx, id, after)`, `Events(ctx, filter)`,
`HasLiveWildcard(ctx, email)` and `Ready(ctx)`. `ListPage` and `RevokeTarget`
each run in one read-only repeatable-read snapshot: `ListPage` returns the live
rows, or, for an empty later page, the redirect anchor (0 for the first page),
or, for an empty first page, the latest event; `RevokeTarget` returns the live
entry and up to 51 other scopes, and validates `after`. The pages slice depends
on an interface with exactly these methods, so wiring passes the facade without
an adapter.

`metrics.go` emits `trachuan_admin_requests_total{route,outcome}`,
`trachuan_admin_request_duration_seconds{route,outcome}`,
`trachuan_admin_verifier_total{outcome}` and `trachuan_admin_ready` through the
injected local observer. Route labels name the [route table](admin-portal-ui.md)
pairs: `root` (`GET /`), `allowlist` (`GET /allowlist`), `allow`
(`POST /allowlist/allow`), `revoke_confirm` (`GET /allowlist/revoke`), `revoke`
(`POST /allowlist/revoke`), `history` (`GET /allowlist/history`) and
`stylesheet` (`GET /static/admin.css`). Any other method and path pair is
`other`, with outcome `method` when the path is in the table and `not_found`
otherwise. Request outcomes are
`ok|redirect|bad_input|denied|conflict|unavailable|not_found|method|too_large|media_type`;
verifier outcomes are `accepted|missing|invalid|keys_unavailable|unknown_kid`.
No email, subject, kid, query, raw error or arbitrary path becomes a label.

## Installer and configuration inputs

Slice 8's installer receives `$bundle/updater` and resolves sibling provisioning
shell/SQL/HBA from its parent. Before slice 9, all may be absent only when no
provisioning wrapper is installed; partial sets fail. After slice 9, the
complete set is required and atomically installed root-owned. The
[trusted-input contract](admin-portal-secrets.md#trusted-provisioning-inputs)
owns exact modes and failure handling. Slice 8 does not modify isolated
`restore-auth.sh`; production restore hold is a host-side operator action.

Slice 14 sets both container `User=65532:65532` values and matching mounted
Secret `uid=65532,gid=65532,mode=0400`, using the socket's shared mapped GID.
The connector receives only its tunnel token. Coordinator-supplied host probes
still decide transport-deny options, mapped host identities and memory limits.
Slice 15 receives `SERVER_ADMIN_HOST`, `SERVER_ADMIN_SOCKET`,
`SERVER_ADMIN_ACCESS_TEAM_DOMAIN` and `SERVER_ADMIN_ACCESS_AUD` from the
coordinator at configuration time. Team hostname/AUD are nonsecret Git values in
`server.env`; owner email/tunnel token remain Vault-fed.

## Policy and release checkpoints

Policy `upstream` retains mandatory `caddy` and allows only optional
`cloudflared`: `caddy` is `docker.io/library/caddy` and `cloudflared` is
`docker.io/cloudflare/cloudflared`, without tags. `manifest.py` reads those
repositories from `deploy/host/deploy-policy.json` via `--policy`; the images
workflow passes that path. A manifest must contain exactly caddy for a bundle
without connector, or caddy plus pinned cloudflared when its signed bundle
contains that unit; no other subset or name is accepted. `deploy_bundle.py`
enforces this unit-to-upstream agreement after signed bundle decoding on both
forward deployment and retained rollback load. Legacy caddy-only policy remains
valid. Publish both expanded secret-name sets and backward-compatible
partition-state decoding before the new updater uses them. Vault resources
themselves remain owner-managed values; no secret resource is added to
`deploy/oci/vault.tf`.

Complete compatible code and proofs, including the
[unconfigured-partition](admin-portal-unconfigured.md) skip, before release step
2, which lists the private names before their secrets exist. The policy owner
then supplies a separate floor-only commit/release for step 3; it contains no
connector or new Quadlet secrets. The operator sets the hold and creates the
secrets in host step 4. Verify the stored floor and an empty `unconfigured` list
before the connector owner's step-5 release adds server Secret lines and mounts.
The configuration owner supplies disabled settings with step 5 and the
`SERVER_ADMIN_ENABLED=true` change in step 6, retaining file ownership across
both passes. Only the coordinator tags, deploys, records measured limits and
writes launch/runbooks.

Before connector enablement, the coordinator supplies the pinned-host probe
record for pasta transport denial and shared socket labels, and measured memory
limits. The connector brief uses its exact accepted network/identity/resource
values; absence or failure of that host evidence keeps the connector disabled.
These are deployment acceptance gates requiring host access, not skipped tests.

## Browser bridge and checks

`bridge.go` is a test-only loopback TCP reverse proxy to the admin Unix socket;
`jwks.go` is its local fake Access key service and signer. It builds the real
transport/pages/store against a synthetic role and a private holds directory,
then forwards browser requests with a signed test assertion and the exact admin
Host/Origin. Rewrite Origin only when it exactly equals the bridge's own browser
origin; preserve missing/foreign origins so negative CSRF tests remain
meaningful. Controlled scenarios omit/change the assertion or change keys, holds
and fixtures without exposing real credentials. Production parsing is not
weakened: inject the test key provider into the fixture, never permit HTTP JWKS
or test issuers through production environment settings. Test commands are not
built into serving images.

`adminportalfixture` flags: `-listen` and `-control` (loopback only, default
`127.0.0.1:0`), `-state-dir` (required private directory for socket, holds and
keys) and `-database-url` (defaults to the integration test database variable).
It creates a per-run synthetic restricted role and drops it on exit. When ready
it prints one stdout line,
`{"url":"http://127.0.0.1:P","control":"http://127.0.0.1:C"}`; logs go to
stderr. The control API takes JSON and answers 204, or 400 for an unknown value:
`POST /assertion` `{"mode":"valid|missing|invalid|unknown_kid|expired"}`,
`POST /keys` `{"action":"rotate|unavailable|available"}`, `POST /holds`
`{"state":"clear|held"}` and `POST /seed` with synthetic allowlist rows.
`POST /restore` with `{}` applies the restore fence to the fixture database.
`POST /clock` advances fixture time by `advance_seconds`, an integer from 1
to 3600. `POST /reset` restores the clock and other controls and clears seeded
data and issued form tokens. SIGTERM or SIGINT stops both listeners, removes the
socket and state, drops the role and exits 0.

The orchestration slice builds/starts/stops this fixture and bridge with owned
ports, exports `E2E_ADMIN_URL`, waits for readiness and cleans every process and
socket. Playwright drives the TCP URL; no browser connects directly to a Unix
socket. The frontend suite verifies mobile roles/error focus and all rendered
light/dark element pairs. If deployed Access requires the team origin in CSP,
the transport owner supplies that bounded change before final enablement.

The primary runs `make pre-push`, `make test`, `make test-integration`,
`make e2e`, `python3 -m unittest discover -s deploy/host -p '*_test.py'`,
`python3 -m unittest discover -s deploy/github -p '*_test.py'` and
`bash deploy/host/render-units-test.sh` on the MacBook. Require green CI on each
exact release commit. Host proofs cover held/clearing crashes, rootless
conditions, optional-unit rollback, continued public phases after connector
failure, stdin provisioning, both-listener drain and restore fencing. Actual
Access POST/logout, TLS/CAA, MFA, network and memory remain launch gates. The
[launch runbook](../runbooks/admin-portal.md) runs the delivered preflight with
all five required arguments, including `--access-team` from the configured team
hostname; it requires no owner email, token or Access credential.
