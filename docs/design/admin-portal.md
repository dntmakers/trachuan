# Framework entitlement admin portal

Approved by the owner on 2026-12-05 under
[ADR 0016](../adr/0016-control-frameworks-corpus.md), decisions 4, 9 and 10, and
not built yet. The owner can list live entitlements, allow and revoke a scope,
and read the audit history. The [framework access note](frameworks-access.md)
owns entitlement meaning, the restore rule and the places for licensed material.

## Approved choices

- `admin.trachuan.vn` is the sole Cloudflare proxy exception in
  [ADR 0006](../adr/0006-single-host-oci-podman.md), including Universal SSL and
  the resulting zone-wide CAA additions. Cloudflare processes the operator
  identity and entitlement and audit metadata on that hostname.
- One explicit owner identity through a single IdP with independent Access MFA
  at each login and a 15-minute application session. Use the same canonical
  email as the sole grant recipient while the licence review is pending. Supply
  the identity through Vault; nonsecret Access settings live in Git.
- The server-rendered interface and an estimated 128 MiB of host memory for one
  connector. Verify plan features and actual memory headroom before enabling the
  portal. A paid plan or larger host needs separate approval.

## Hostname and listener

`https://admin.trachuan.vn` goes through Access and a dedicated remotely managed
Cloudflare Tunnel to `unix:/run/trachuan-admin/admin.sock`. The existing `serve`
process creates a second listener with its own mux. Mount the socket directory
only in server and connector, writable in server and read-only in connector.
Limit access to their mapped identities, socket mode `0660`, and keep SELinux
enforcing. [Host controls](admin-portal-host.md#socket-directory-and-restart)
define boot-time tmpfiles creation, shared labeling and safe stale-socket
unlink. The pinned host test decides whether the read-only mount permits
connect; change that mount only if the test proves it necessary. No TCP port is
published. Caddy, Nuxt, the public Go mux and MCP have no portal route or proxy.
The admin mux checks the exact configured `Host` before authentication and
ignores forwarded host and scheme headers.
[Tunnel service types](https://developers.cloudflare.com/tunnel/concepts/routing/#supported-protocols)

`SERVER_ADMIN_ENABLED=false` by default. When enabled, require
`SERVER_ADMIN_HOST`, `SERVER_ADMIN_SOCKET`, `SERVER_ADMIN_ACCESS_TEAM_DOMAIN`,
`SERVER_ADMIN_ACCESS_AUD`, `SERVER_ADMIN_AUTH_DATABASE_URL` and canonical owner
email from `/run/secrets/server_admin_owner_email`. `SERVER_ADMIN_HOLDS_DIR`
defaults to `/srv/trachuan/state/holds`; tests supply a private directory. The
separate admin pool has at most four connections and uses `auth_admin_portal`.
Before `pgxpool.ParseConfig`, force URL `require_auth=scram-sha-256`; verify
parsed `ConnConfig.RequireAuth` and use `NewWithConfig`, never a public/owner
pool. [Database grants](database-roles.md#auth-grants) own its secret and
privileges; [portal queries](frameworks-access.md#portal-store) own the SQL.
`SERVER_ADMIN_ALLOW_ANY_EMAIL=false` keeps recipients restricted to that owner;
turning it on waits for the licence review. `SERVER_ADMIN_ACCESS_TEAM_DOMAIN` is
a lowercase ASCII hostname ending in `.cloudflareaccess.com`, without scheme,
port, user info, path, query or fragment. Derive the issuer origin as `https://`
plus that validated host, then derive the fixed certs URL; never accept a
supplied URL as this setting.

Add `loadAdminConfig` in `apps/server/internal/app/admin_portal_config.go` and
wire `startAdminPortal` from `serve` in `app.go`. New
`apps/server/internal/adminportal/` owns transport, JWT verification, holds and
pages; reuse `adminform` for tokens and `adminjwks` for keys. The
[delivery seams](admin-portal-delivery.md#backend-seams) let transport compile
before pages. Admin configuration, pool, schema, socket or key failures keep
admin unavailable without stopping public serving. Publish the
[admin-health signal](host-watch.md#admin-health), gated on
`SERVER_ADMIN_ENABLED=true`. Admin readiness uses `PortalReady`, a zero-row
projection over granted portal columns, usable keys and readable, clear holds;
it never reads `goose_db_version`. It is separate from public `/readyz` and
Caddy readiness. `serve` shutdown drains both listeners before pools and workers
close. An unbound socket is unavailable at connector, not a public startup
failure.

## Access JWT verification

At the origin require exactly one `Cf-Access-Jwt-Assertion` header containing
one compact JWT. The browser's `CF_Authorization` cookie belongs to the edge;
cookies, `Authorization`, email headers and forwarded identities confer no Go
admin authority.
[JWT validation](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/)

- Use the existing Go JOSE library, only `RS256`, and the RSA key with matching
  `kid`. Require `iss` equal to the configured canonical
  `https://<team>.cloudflareaccess.com`, configured application AUD in `aud`,
  `type=app`, nonempty `sub`, and signed `email` parsed by `accountemail.Parse`
  equal to the configured canonical owner. Reject service and global tokens.
- Require `iat` and `exp`, `exp > iat`, and enforce `nbf` when present. Reject
  expired or future assertions with at most 30 seconds of clock skew. Cap
  `exp - iat` at 15 minutes plus 60 seconds of issuance tolerance. Every POST
  verifies its own assertion; form tokens have an independent five-minute life.
  [Application token](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/application-token/)
- Fetch only `https://<team>.cloudflareaccess.com/cdn-cgi/access/certs` over
  verified HTTPS. Accept a canonical team origin without port, path, user info,
  query or fragment. No redirects or token/request-derived key locations. Use
  only the `keys` array; reject ambiguous key IDs. Fetch asynchronously at
  startup and every five minutes. Unknown `kid` schedules one coalesced refresh
  with a 30-second floor between attempts; requests never wait for network I/O.
  Bound each fetch to 5 seconds and 64 KiB. Replace the entire set on success. A
  failed fetch may use a matching cached key for at most 15 minutes since the
  last success. Until a usable set loads, or for an unknown/stale key, return
  503 on the socket. Public startup never waits for keys. Access normally
  rotates every six weeks and retains old keys for seven days.
  [Signing keys](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/#access-signing-keys)

Check JWTs before every data-bearing route, redirects, POST and errors; only
`GET /static/admin.css` bypasses them as specified below. Missing or invalid
assertions yield a fixed 403; unavailable verification yields a fixed 503.
Neither response carries portal data or chrome. Persist the actor as
`access:<team-host>/<sub>` from verified claims and configuration. The subject
is unique per email per Zero Trust organization and may change after removal and
re-enrollment; preserve old actors in history.
[Identity claims](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/application-token/#identity-based-authentication)

## Request boundary

The Vietnamese-only [UI contract](admin-portal-ui.md) owns routes, forms,
tokens, copy, response states and accessibility. Only POST mutates. Require one
exact same-origin `Origin`, form encoding, a bound single-use token and strict
fields. Use four concurrent admin requests, a 64 KiB body limit and existing
[request and database deadlines](budgets.md#request-limits), independently of
public admission. Take an admission slot before JWT verification and hold reads,
so at most four verifications run at once and unauthenticated traffic cannot
spend unbounded CPU next to public serving. Full admission returns 503. Never
retry a mutation transparently; an uncertain outcome requires checking list and
history.

All portal responses send `Cache-Control: no-store`,
`Referrer-Policy: same-origin`, `X-Content-Type-Options: nosniff`,
`X-Robots-Tag: noindex` and CSP
`default-src 'none'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`.
No CORS, scripts, third-party assets, telemetry, product login or public
navigation link. Same-origin referrer policy preserves Origin on same-origin
POST and hides cross-origin referrers. Log only closed-set route, outcome and
latency, never queries, headers, forms, row data or credentials; metrics use no
identity labels.
[Fetch Origin](https://fetch.spec.whatwg.org/#append-a-request-origin-header)

Dispatch `GET /static/admin.css` after exact Host validation and these headers,
before JWT, hold and admission checks. It is compiled, contains no data and
Access still fronts the hostname. This keeps fixed 403/503 pages styled; no
other static or data route gains the exception.

An expired edge session can intercept POST before Go. Show the verified sign-in
expiry and the “Kiểm tra phiên đăng nhập” GET link on authenticated pages;
[footer copy](admin-portal-visual.md#shell) explains that reload does not extend
an unexpired session. Browser acceptance with actual Access decides whether
`form-action` also needs the exact configured team origin; add only that origin
if proved necessary, never a wildcard. Do not replay a form automatically after
sign-in. Redirect behavior stays unverified until this test passes.
[CSP specification](https://www.w3.org/TR/CSP3/#directive-form-action)

## Cloudflare and OCI

Create a self-hosted Access application covering the entire hostname. Allow one
exact email through the approved IdP, independent Access MFA at each login and
15-minute application session. Exclude overlapping policy grants, path
exceptions, Bypass and Service Auth. Commit team hostname and AUD in
`deploy/host/server.env`; bypass admin-host caching.
[Self-hosted application](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/self-hosted-public-app/)
[Access MFA](https://developers.cloudflare.com/cloudflare-one/access-controls/policies/mfa-requirements/#configure-independent-mfa-for-an-application)
[Session durations](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/#session-durations)

Access permits first-authenticator enrollment without an existing factor. Before
initial enrollment or MFA reset, set the operator hold and close the route.
Inspect enrolled authenticators, revoke application sessions, then require a
fresh independent challenge with the origin still closed before reopening.
[First enrollment](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/independent-mfa/#mfa-verification-for-authenticator-changes)
[Session revocation](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/#per-application)

Use one dedicated tunnel, the socket route and a 404 catch-all. Enable Protect
with Access for the same team and AUD, retaining Go verification. Publish the
proxied admin CNAME to `<tunnel-id>.cfargotunnel.com` under existing DNS
ownership; the route workflow may create it. Apex and `www` stay DNS-only.
Enable Universal SSL, verify issuance, effective CAA and Caddy's continued Let's
Encrypt renewal eligibility before opening. Cloudflare adds CAA permissions when
Universal SSL and existing CAA coexist.
[Routing](https://developers.cloudflare.com/tunnel/concepts/routing/#published-applications)
[Protect with Access](https://developers.cloudflare.com/tunnel/reference/origin-parameters/#access)
[Universal SSL](https://developers.cloudflare.com/ssl/edge-certificates/universal-ssl/enable-universal-ssl/)
[CAA](https://developers.cloudflare.com/ssl/edge-certificates/caa-records/#caa-records-added-by-cloudflare)

Review `deploy/oci/network.tf`, `vault.tf` and `iam.tf`: no inbound rule, public
IP, instance or Cloudflare provider. Permit documented connector endpoints on
7844 and verifier key HTTPS. Limit Vault reads to the needed secrets. The owner
applies the reviewed plan and supplies secret values outside OpenTofu state.
[Tunnel firewall](https://developers.cloudflare.com/tunnel/configuration/#firewall-rules)

Add a dedicated rootless `trachuan-cloudflared.container`, pinning the arm64
image digest as signed-manifest upstream. Use `--token-file` with its own
mounted Podman secret and `--no-autoupdate`; require cloudflared at least
2025.4.0. Set `ReadOnly=true`, `DropCapability=ALL`, `NoNewPrivileges=true`,
`MemorySwapMax=0` and `LimitCORE=0`. Share only the socket directory. Use pasta
without gateway mapping; deny connector transport to host loopback, application
networks, metadata and host control sockets. `--no-map-gw` alone is
insufficient: Podman can map `host.containers.internal` through
`--map-guest-addr`. A probe on the pinned Podman/pasta version decides the
configuration, including transport denies, before launch. No database secret
enters connector. A token-only change recreates only connector, never caddy,
web, server, migrate or queryembed; `Secrets.reconcile`, `recreate` and failure
handling must all preserve this rule. The
[secret recovery contract](admin-portal-host.md#secret-failure-isolation) splits
public and connector-only pending state and defines its connector-only hold.
[Podman network](https://docs.podman.io/en/latest/markdown/podman-run.1.html#network-mode-net)
[Connector flags](https://developers.cloudflare.com/tunnel/reference/run-parameters/)

Verify the [plan](https://www.cloudflare.com/plans/zero-trust-services/) covers
all settings, and measure connector startup, idle and reconnect memory under
serving load. Record limits in [budgets](budgets.md) and
[host budgets](budgets-host.md) before enabling. Plan coverage, memory, socket
mount behavior and network isolation remain host acceptance gates.

## Ingress holds

The [host hold contract](admin-portal-host.md#hold-files-and-locks) owns
markers, canonical paths, idempotent operations and the short
`/run/trachuan-holds.lock`. Go and connector startup fail closed on any marker
or missing/unreadable marker directory. Seed canonical operator hold in step 1
and mirror it in step 2, keeping it through step 5. Activation sets deploy hold,
closes both edges and drains both listeners; readiness clears only deploy hold.
Connector-only secret failures never touch Caddy or the public hold. For a held
connector, [Host.confirm](admin-portal-host.md#held-connector-confirmation)
verifies the installed signed unit and image without requiring a container to
exist.

## Threats and release tests

| Attacker                                 | Boundary to prove                                                                                                                                                                                                                                                                                                                                      |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Anonymous visitor                        | Access denies. Public origins and muxes never dispatch admin, even with admin Host and a valid test assertion. Socket denies missing/forged assertions before store access.                                                                                                                                                                            |
| Signed-in user targeting another account | Product credentials, another Access identity and cross-origin POST fail. Recipient gate is enforced in Go; actor always comes from JWT. Revoke targets its token-bound row.                                                                                                                                                                            |
| Hostile MCP client or CIMD               | No admin route in MCP/discovery; client data cannot become a key URL. Preserve CIMD private-address rejection.                                                                                                                                                                                                                                         |
| Stolen Access token                      | It can act until edge revocation or expiry; Go alone cannot see edge revocation. Hold admission, close route, revoke sessions and inspect history. [Revocation](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/#revoke-user-sessions)                                                             |
| Network position                         | Browser HTTPS and encrypted Tunnel protect transport; final hop is the socket. Prove certificate and HTTP denial. Cloudflare is trusted with admin metadata. [Tunnel encryption](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/configure-tunnels/#secure-your-tunnel)                                         |
| Compromised container                    | Caddy/web lack socket and DB secrets. Connector can replay assertions; leaked tunnel token can create a remote replica. A compromised serve process can use the portal pool to change grants and append false events, but cannot rewrite existing events or disable their trigger after role cutover. [DB boundary](database-roles.md#attacker-traces) |
| Leaked backup                            | It exposes recipient/audit metadata, not Access or connector authority. Restore fencing revokes all restored grants with events while both ingresses stay held.                                                                                                                                                                                        |

Use local signed JWTs and fake JWKS for middleware order, issuer/AUD/algorithm,
claims, duplicate headers, timing tolerance, async startup, rotation,
throttling, stale keys and restart. Cover escaping, strict
forms/filters/cursors, token replay, pool eviction, assertion reissue with
unchanged identity, request caps and fixed errors. PostgreSQL tests use the real
portal role and synthetic data for atomic audit, event failure rollback,
concurrent writes, re-allow/stale revoke, revoked-anchor paging, overlap and
filtered restore history; CLI keeps notes. Prove revocation through web API and
MCP. UI tests are in the companion note.

On the host prove read-only socket connectivity with SELinux, deny connector
loopback/database/metadata access, test token-only rotation and held bootstrap.
Reboot and interrupt activation between database readiness and restore fence;
both ingresses remain closed, including after lock release. Exercise actual
Access login/MFA, anonymous denial and independent Go JWT rejection.

For tunnel compromise hold Go, stop local connector and close the route. Revoke
Access sessions, rotate the token and force-disconnect all connections; rotation
alone leaves connections active. Reconcile and restart trusted connector with
the route closed, compare its ID with active replicas and reopen only when it is
the sole replica. Inspect audit history.
[Token rotation](https://developers.cloudflare.com/tunnel/reference/tunnel-tokens/#rotate-a-token)
[Replicas](https://developers.cloudflare.com/tunnel/configuration/#replicas-and-high-availability)

## Release order and rollback

1. Keep ADR 0006 and [deployment](deployment.md#domain-and-dns) approval and
   entitled-only serving. Configure Access/tunnel with route closed; apply the
   reviewed OCI plan. Create `cloudflared_tunnel_token`,
   `server_admin_owner_email` and portal DB secret; do not provision/inject yet.
   Write/fsync canonical `/srv/trachuan/state/admin-hold` and its parent before
   tagging step 2; the [launch runbook](../runbooks/admin-portal.md) owns the
   command.
2. Ship the signed compatibility release: only caddy upstream, no new Quadlet
   `Secret=` lines. Install the root-owned hold helper, mirror the seeded hold
   and keep it until step 5. Ship role SQL/HBA/PUBLIC restrictions; the new
   updater provisions idempotently after secret reconciliation, including no-op
   images. Update `render-units.sh`, `install.sh`, `updater/install-updater.sh`,
   `deploy_secrets_state.py`, `deploy_secrets.py`, `deploy_run.py`,
   `deploy_host.py`, `deploy_activate.py`, `deploy/github/manifest.py`,
   `deploy/host/updater/deploy_verify.py`, `deploy/host/updater/deploy_io.py`,
   Vault allowlists and Go verification. Prove optional-unit pruning, held
   confirmation and connector-only failure continuation before the next release.
3. Publish a separate signed floor release setting `release_floor` to the
   compatible sequence. Keep portal disabled and no connector/secret
   declarations; confirm the stored floor is committed before step 4. Rehearse
   signed rollback and below-floor refusal on isolated state, preserving holds,
   roles and audit.
4. Publish the signed connector release with caddy plus pinned cloudflared. Add
   server Quadlet `Secret=server_admin_owner_email` and
   `Secret=auth_admin_portal_database_url`, socket/holds mounts and disabled
   portal settings. Verify role proofs before URL injection; operator hold
   stays. Connector removal on compatible rollback must prune both unit copies
   before template expansion. Run `make pre-push`, `make test`,
   `make test-integration`, `make e2e` and deploy Python checks; require green
   CI on each exact commit.
5. Enable with `SERVER_ADMIN_ENABLED=true` in `deploy/host/server.env` under
   operator hold. Pass plan, memory, TLS, HTTPS redirect, socket, network, JWT,
   MFA and fixture-browser gates. Publish route; clear hold for controlled
   Access/browser and read-only acceptance. Failure restores hold and closes
   route. Prove writes on scratch data and keep corpus releases separate.
   Disable with hold and route closure; recover via CLI.

The [implementation slices](admin-portal-delivery.md) name disjoint owned paths,
dependencies, sizes and checks. [Host controls](admin-portal-host.md) own the
secret-state split, short hold lock, socket lifecycle and held-unit proofs.
