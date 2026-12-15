# Serving-bundle readiness

The updater verifies the actual server process's opened resolvers before
releasing the ingress hold. A successful helper smoke proves candidate code can
read a database; it does not prove the serving process has opened that database.
This gate serves ordinary image activation, paired activation and recovery.

## Internal probe

Add `GET /internal/serving-bundle` on the server's existing loopback listener.
Require the connection's direct peer address to be loopback, without trusting
forwarded headers. Add an explicit `/internal/*` deny in `deploy/host/Caddyfile`
and prove the route is unavailable through the public origin, including encoded
path forms. Do not add a public API/OpenAPI route, new listener or
authentication credential. The probe has no query parameters or request body,
returns `Cache-Control: no-store`, and never exposes credentials, text,
controls, queries or corpus counts.

Version 1 returns this exact field set, with HTTP 200 when all required serving
resolvers and dependencies are ready, otherwise HTTP 503 with the same schema:

```json
{
  "version": 1,
  "status": "ready",
  "auth_ready": true,
  "query": { "ready": true, "recipe_hash": "<64 lowercase hex>" },
  "resolvers": {
    "law": {
      "mode": "serving",
      "ready": true,
      "database": "corpus_vn_20261205_1",
      "oid": 41001,
      "rel": "20261205_1",
      "query_hash": "<64 lowercase hex>"
    },
    "frameworks": {
      "mode": "serving",
      "ready": true,
      "database": "frameworks_20261205_1",
      "oid": 42001,
      "rel": "20261205_1",
      "query_hash": "<64 lowercase hex>"
    }
  }
}
```

`status` is `ready` or `waiting`. Both kind keys are always present. Law mode is
always `serving`; frameworks mode is `serving`, `disabled` or `absent`. For
`serving`, `ready` is boolean: true only after the resolver returns a lease for
the selected database's fully initialized engine. Identity comes from that
opened entry and engine, not merely an auth pointer read. Capture database name,
OID, release identity and the engine's live query hash when opening its reader
pool. Return one consistent lease generation. Under the
[proposed patch rule](embedding-recipe-readers.md#server-and-retrieval), the
release's stored query hash may differ and must never replace that live hash. A
pointer change during observation returns waiting until the new selected engine
is ready. Pending/open-failed entries have `ready:false` and null identity
fields; a previously ready old engine must not masquerade as the new selection.

The probe pings auth and reads the live embedder's recipe without embedding
text. `query.ready` requires a valid recipe response and the exact query hash
required by every serving engine. If unavailable, use false and a null
`recipe_hash`; do not echo native, database or network errors. The host compares
all returned identities and hashes with its verified expected bundle. Image
digest and model mount remain separate host container-inspection checks; the
server cannot attest its own image digest.

## Frameworks off or absent

When the frameworks product flag is off, no serving frameworks resolver is
created. Return `mode:disabled`, `ready:null` and null identity fields. The
updater checks that this agrees with the target image's installed flag, and
still runs target-image compatibility and smoke against any active or targeted
frameworks corpus before activation. A disabled entry does not establish that
corpus's compatibility and is never accepted in place of those checks.

With frameworks enabled, an auth read proving no selected frameworks database
returns `mode:absent`, `ready:null` and null identity fields. This is acceptable
only when the host's verified serving association also has no frameworks
release. If the host expects one, it waits regardless of HTTP status. An
unreadable pointer is waiting, not absent. In `entitled` or full serving mode
with an active pointer, the background frameworks worker must finish opening the
selected engine before the probe reports serving readiness. A helper's success,
a loaded old engine or an entitled account is not a substitute.

## Host acceptance

When the shared selector requires
[`serving_bundle_v1`](release-contracts.md#contract-registry),
`Host.probe_bundle(expected)` fetches bounded JSON through loopback. It strictly
checks version, fields, types, kind-specific database names, positive OIDs,
release identities and lowercase hashes. Required keys with null values are
still present. Reject unknown fields, duplicate keys, malformed mode/value
combinations, truncated/oversized responses, HTTP errors and any identity
mismatch. Use the [host probe budget](budgets-host.md#serving-readiness);
timeout leaves Caddy held. Repeat until every expected serving resolver is
ready, without a status-only fallback after that gate.

Run it after pointer changes and before starting Caddy, on terminal recovery
before resuming ingress, and for bootstrap confirmation. Pair activation also
checks unchanged active kinds. A 200 response alone never authorizes a release:
compare the host's exact expected association, live query hash and catalog OIDs.
Preserve the existing public edge probe after starting Caddy and stop it again
on failure. The existing `/readyz` can retain its small health-check contract;
it is not the bundle-activation gate.

## Implementation and tests

Add `apps/server/internal/app/serving_readiness.go` and
`apps/server/internal/release/readiness.go`. Wire the handler in `app.go` and
change `configureFrameworks` to return its existing resolver with its closer,
including nil when disabled. Reuse those actual serving resolver instances; do
not create a second reader or background worker for the probe. Extend
`release.cacheEntry`/lease identity capture and the law/frameworks open paths,
including `frameworks_background.go`, to expose a consistent ready snapshot. Add
`Host.probe_bundle` in `deploy_host.py` and use it in `deploy_activate.py`, pair
orchestration and `Updater.bootstrap_locked`.

Add server unit/integration tests for delayed frameworks opening, old ready
engine while a new pointer opens, pointer changes during observation, engine
failure, law failure, auth/recipe failure, disabled frameworks with an active
incompatible corpus, enabled-but-absent frameworks and both enabled serving
modes. Prove disabled mode does not instantiate a resolver or require its
serving cursor key, and does not skip the updater's compatibility/smoke tests.
Test exact JSON and host mismatch rejection, response limits, timeout and
public-route exclusion. Pair proofs must fail to open Caddy while a required
serving engine still returns unavailable.

Advertise the strict consumer's reader baseline and the endpoint's producer
baseline under `serving_bundle_v1` in the
[shared mapping](release-contracts.md#authenticated-advertisement). The bridge
server provides the endpoint alongside `/readyz`; its updater retains previous
gates for ordinary activation, bootstrap and recovery until selection enables
this contract. No endpoint discovery or successful HTTP response enables it.
After the confirmed floor and host proof, the installing bridge selects the new
gate before target installation. A durable selection also requires it on a
restored bridge, using the journal's expected association, with no `/readyz`
fallback. Ordinary corpus completion uses the committed selection for its
bundle-readiness check. Apply the central first-bridge proof, including recovery
to a server without the endpoint before enablement. No extra permanent process,
inference or corpus copy is introduced.
