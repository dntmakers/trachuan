# Country releases and permission withdrawal

Proposed for [law by country](countries.md). Keep the Vietnam deployment and its
old signed bytes readable. Singapore adds a distinct law channel and activation
record on the same host. [Rollout](countries-rollout.md) owns the capacity
proofs and patch order.

## Signing and verification

Keep `deploy/host/deploy-policy.json` and
`internal/releaseverify/deploy-policy.json` byte-identical. Add the closed
policy field `law_countries` only after its reader gate. The ordinary value is
`{"vn":{"initial":null},"sg":{"initial":null}}`. Membership permits channel
processing. Only for first admission replace SG's null with
`{"rel":"R","dump_sha256":"H","report_sha256":"H"}` from the reviewed build. A
legacy policy permits VN only. No policy opens public access by itself.

Keep repository, workflow identity, issuer, bucket and extensions pinned. Use
`<cc>/<rel>/corpus.dump`, `<cc>-<rel>` and `<cc>-production`. Bind country,
database, sequence, dump size and digest, recipes, schema, projection, source
inventory, evidence, report and predecessor through [upload](corpus-release.md),
[signing](corpus-signing.md) and
[offline verification](signed-release-inputs.md). Run shared acceptance and
rejection fixtures in `internal/releasefetch`, `internal/releaseverify`, GitHub
Python validators, image verification, updater, restore and
`server release-check`. Check every nested country, key, sidecar, profile and
digest against the selected channel before use.

SG uses law manifest v2. Keep v1 fields and their constraints except country,
country-derived names, the
[SG schema profile](countries.md#storage-and-identity) and nullable `previous`.
Require the profile's signed `rel_storage` group. Require release evidence and
projection even for the first release. A null predecessor describes evaluation
history only. Never extend VN legacy cutoffs. Require the exact
[SG recipe tuple](sg-evaluation.md#serialized-recipes) at every boundary.

### Initial ancestry

Keep one typed ancestry conversion across Go and Python. At first signing derive
initial origin from the frozen decision,
[initial report](sg-evaluation.md#initial-report), verified pin and channel
absence below. For a signed predecessor require the verified SG v2 signature,
original release and dump/report digests matching the retained first-admission
record, matching initial report and all signed evidence hashes. Keep that
immutable origin tuple off-host after pin retirement, including through
re-signing. It grants no insert right. Never infer origin from a null field, a
missing predecessor file or a retired pin alone.

Only that origin maps manifest `previous:null` to findings and changes
`bindings.predecessor_rel:"none"`. Require `predecessor_findings_sha256:"none"`
in findings and `predecessor_identity_sha256:"none"` in changes. Require no
carried findings, baseline changes with zero rows and the matching empty
[projection ancestry](release-changes-encoding.md). Identity keeps its ordinary
current bindings. Keep all detector, gap policy, counter and signature checks. A
successor names the actual previous SG release and the two signed evidence
hashes with their required prefixes. When reading A for B, apply the conversion
to A's own ancestry only. B still needs A's complete signed proof. Reject mixed
sentinels, a missing signed sidecar or any other null. Apply this rule in
`corpus_manifest.py`, `corpus_evidence.py`, `corpus_previous.py`, gap review,
projection validation and the Go
[proof reader](gap-predecessor-verification.md).

## First admission and rollback

1. Freeze a separate `initial` decision for the pinned SG build in place of a
   [previous report](release-evidence.md#selected-report). It carries no prior
   comparison, `previous_report_sha256:"none"`, baseline changes, all evidence
   and a complete passing first evaluation. Ordinary `--no-previous-report`
   remains unpublishable. A later new build compares with signed SG production
   and the same served country and release from uncached public status. Only the
   reviewed [prelaunch successor](countries-rollout.md#private-launch-proof)
   uses a live private settlement check in place of public status.
2. Under signing serialization verify the initial pin and prove absence of both
   SG tags before first signing. Recheck production absence before promotion.
   Denial, uncertainty or a malformed artifact blocks the operation. After an
   interrupted tag publication, allow only recovery of that same verified pinned
   artifact with proven production absence and a fresh higher sequence. Preserve
   all immutable fields under [re-signing](corpus-release-recovery.md).
3. Under the deploy and activation locks verify signature, channel, sequence and
   digest bindings. Resume an open operation only on identical durable intent.
   Otherwise select **retained first**. Require a matching retired SG name, dump
   digest, OID, live catalog and unexpired confirmed retirement. A fresh signed
   sequence may restore that release even if `previous:null` and the initial pin
   is gone. Re-signing preserves the original predecessor and never needs an
   empty channel. Verify the retained content and compatibility again.
4. With no retained match, an ordinary new restore requires a non-null signed
   predecessor equal to the active SG record and pointer. Never turn a failed
   retained check into initial admission. Expired or unbound targets follow
   [explicit recovery](corpus-release-recovery.md#explicit-recovery-authorization)
   only when supported, otherwise refuse. A null predecessor permits a first
   insert only with the exact live pin, no previous SG binding, operation,
   pointer, retirement, existing target or recovery envelope and the unused
   authorization below. Check emptiness before recording this pending sequence.
5. Before dispatch the primary records the one authorized initial tuple off-host
   as attempted, together with the effective contract history and confirmed
   floor. A new host or a host missing state never infers unused permission. The
   original host atomically binds the pending sequence and consumes its
   first-insert right in durable state before restore. Journal expected absence
   and insert only while absent. After interruption reconcile the exact intent,
   pointer and catalog. No fresh insert after abort. Require explicit recovery
   on conflict. Before a first commit failure can return only to verified
   absence with SG closed. There is no retained release yet.
6. After first settlement remove the pin in a new signed image. Then raise and
   confirm the stored floor to at least that pin-free image's verified sequence.
   Reject reintroduction of the pin on every later publication and install.
   Record confirmation off-host. The floor excludes old images, while SG
   sequence history excludes old corpus manifests. Prove retained rollback to
   the initial digest after a successor retires it.

After total loss require the
[off-host bootstrap inputs](release-contracts.md#bootstrap-and-publication),
latest attempted admission, SG sequence bindings, hold history and verified
active artifacts. Restore the monotone floor and receipts before any operation.
An attempted initial admission, even before pin removal, forbids fresh
bootstrap. Reconcile the verified existing activation or require a reviewed
recovery.
[Lost bindings](corpus-release-host-recovery.md#lost-identity-means-protection-without-reuse)
remain unbound and protected. Neither a database name nor an auth row can
restore a digest or OID. Missing evidence keeps SG closed. Neither an empty
database nor a replayed tag proves a virgin host.

## Ordinary activation

Keep VN locations and scopes unchanged. Serialize all country and frameworks
operations with the shared locks. Verify [restore](corpus-release-activation.md)
allowlists, grants, catalog, metadata, projection, smoke and
[postings](countries-rollout.md#sparse-parity) before the pointer transaction.
Compare and swap only the selected country's expected pointer and publish its
journal together. Confirm the live lease and unchanged members before
settlement. On precommit failure reverse only the changed pointer against exact
journal evidence, then recheck readiness. Keep SG closed on uncertainty. Never
drop an active, pending, retained or unbound database during cleanup or backup
recovery.

## Closed country contracts

The following JSON shapes use `H` for a lowercase SHA-256 hex string, `R` for a
valid release, `C` for the enclosing country, `D` for the exact database name
and `I` for a 32-digit lowercase hex operation ID. Each occurrence denotes its
own bound value. Example OIDs and sequences stand for positive JSON integers.
Named values in quotes below stand for the **JSON value** defined here, never
the literal name or a serialized object string. Reject extra, missing, mistyped
or duplicate keys, wrong countries and nulls outside the cases below. Preserve
each enclosing contract's other fields.

- `Law` is
  `{"country":"C","rel":"R","manifest_sha256":"H","artifact_digest":"sha256:H"}`.
  `FW` is `{"rel":"R","manifest_sha256":"H","artifact_digest":"sha256:H"}`.
- `Hashes` is `{"law":{"vn":"H","sg":"H"},"frameworks":"H"}`. `Targets` is
  `{"law":{"vn":"Law","sg":"Law"},"frameworks":"FW"}`. Both are complete.
  Replace SG or frameworks with JSON null only for proven absence. Rollback
  cannot remove an active corpus or create a first SG pointer.
- `DB` is `{"manifest_hash":"H","database":"D","oid":41001,"dump_sha256":"H"}`.
  `Change` is `{"mode":"new","previous":"DB","target":"DB"}`. Mode can also be
  `retained`. Only a first frameworks activation can have null `previous`. A new
  target OID stays null until creation records it.

### State, pairs and rollback

`serving_state_v2` keeps the root state version. Preserve `accepted.corpus` for
VN and the frameworks section. Add `sg` with the exact shape
`{"accepted":{"S":{"hash":"H","status":"pending"}},"retained":[],"failed":[],"initial":null}`.
Accepted keys are canonical decimal sequence strings. Use the existing corpus
status vocabulary and digest arrays. `initial` becomes the immutable first
manifest hash in the atomic pending write. A verified never-admitted baseline
starts with empty records. Store separate country activation files, staging,
prune markers, results and alarms. Scope all operations by kind and country.

`state.serving_bundles` maps image hashes to `{"version":2,"corpora":"Hashes"}`.
`journal.previous_serving` is one such value. Keep legacy snapshots unchanged.
Interpret their single law hash as VN only and require independent proof of SG
absence before seeding an active v2 snapshot. Never upgrade a live journal.
Update associations at every settlement, including ordinary corpus activation,
recovery, bootstrap and rollback.

`image_v3` inherits the signed model and image fields of v2. For paired builds
`corpus_release` and the reviewed
[pair file](corpus-release-changes.md#signed-inputs) `deploy/release-pair.json`
both contain `{"law":{"vn":"Law","sg":"Law"},"frameworks":"FW"}`. Omit unchanged
countries and unchanged frameworks. Require a nonempty law map. For an ordinary
image the file is absent and `corpus_release` is null. Do not introduce a second
`corpus-pair.json` input.

`pair_v2` writes `journal.pair` as
`{"version":2,"operation_id":"I","action":"forward","outcome":null,"corpora":{"law":{"vn":"Change","sg":"Change"},"frameworks":"Change"}}`.
Use exactly the targeted entries, omitting unchanged members and empty maps.
Preserve
[phase, action, outcome and inverse rules](paired-activation-recovery.md#durable-record),
including `rollback`, `committed` and `reverted`. No pair for ordinary
activation. Lock pointers in `vn`, `sg`, frameworks order. Verify all baselines,
restore sequentially, smoke unchanged members too and swap all targets in one
auth transaction. Protect all active, retained and pending databases. Reverse
only changed pointers as one transaction on precommit failure. Mixed evidence
keeps ingress held.

`rollback_v3` signs the complete authorization
`{"kind":"trachuan.rollback","version":3,"current":"H","target":"H","sequence":1,"current_corpora":"Hashes","target_corpora":"Targets"}`.
Require current image and every active hash to match. Unchanged targets retain
their exact descriptors. Verify changed targets against retained associations,
fresh re-signatures, digest-pinned artifacts and the stored floor before
consuming once. Preserve
[authorization recovery](paired-activation-recovery.md#authorized-rollback-after-commit).
Refuse an older pair or rollback that cannot represent an active country.

### Readiness

`serving_bundle_v2` selects `GET /internal/serving-bundle` with request header
`X-Serving-Bundle-Version: 2`. Keep the old response without the header. Apply
the [loopback and verification rules](serving-bundle-readiness.md) to both. The
complete v2 shape is
`{"version":2,"status":"ready","auth_ready":true,"query":{"ready":true,"recipe_hash":"H"},"resolvers":{"law":{"vn":"Entry","sg":"Entry"},"frameworks":"Entry"}}`.
`Entry` is
`{"mode":"serving","ready":true,"database":"D","oid":41001,"rel":"R","query_hash":"H"}`.
Use v1 boolean, `waiting`, null identity and frameworks rules. VN always serves.
SG may report `absent` only on proven absence, or `disabled` under a verified
hold, both with null readiness and identity. A closed launch gate still allows
internal candidate verification under valid permission. Verify held active
databases separately for compatibility without emitting text.

`/readyz` returns 200 only for healthy auth and live query service, a ready VN
lease and ready leases for every other expected serving member, otherwise 503.
Derive expectations from host activation intent and holds, never from missing
pointers. Require the matching live hashes and SG postings. `Host.probe_bundle`
compares every opened identity with signed intent, even on HTTP 200. Never fall
back to `/readyz` for activation.

## Contract rollout

Extend the [registry](release-contracts.md#contract-registry) with the names
above. `serving_state_v2` requires `serving_state_v1` and
`activation_record_v2`. `serving_bundle_v2` requires that new state and
`serving_bundle_v1`. `image_v3` requires `image_v2` and the new probe. `pair_v2`
requires `image_v3` and `pair_v1`. `rollback_v3` requires `pair_v2`. Keep prior
receipts. New shapes supersede older output only after explicit selection.
Require all five before SG admission. Gate law policy and manifest v2 on that
same selection. For each boundary ship dormant readers and explicit probe
producers, confirm a separate [stored floor](release-floor.md#contract-rollout)
covering all eligible recovery images, then enable writers in a later release.
Test interrupted bridge, floor, first write and three-member rollback. Recheck
state, journal and probe bounds.

## Permission withdrawal

Install a host-owned country gate before any SG output. A local operator can
close it without a build, timer or deployment. Keep one durable, atomically
replaced decision and increasing generation per country outside image state.
Only the host operator can write it. Mount the directory read-only in server and
Nitro. Missing, stale, unreadable or invalid decisions deny access. Restore and
rollback never clear a hold. Reopening needs renewed permission and explicit
operator action with a new generation.

The host command first takes an owned public ingress hold and stops the edge,
including live connections. Persist the country denial before notifying all
workers. Recheck generation before every response write, cache hit, fill and
continuation. Cancel outstanding streams. Acknowledge closure only after durable
denial, cancellation and purge acknowledgments from every serving process. Use
the [host probe deadline](budgets-host.md#serving-readiness) per process as the
purge acknowledgment limit. Stop any unconfirmed process. Reopen only unaffected
traffic after verifying denial across the stack and releasing this operation's
own ingress hold. A crash leaves ingress held until reconciliation. No SG bytes
may leave after acknowledgment. Record elapsed time under load. Data already
delivered cannot be recalled.

- At closure invalidate all SG server responses, candidates, read units,
  document entries, summaries, postings and shared vector cache entries. Purge
  Nitro HTML, payloads, status, sitemap and mixed pages in the same barrier. No
  TTL grace. Discard late fills. Deny law tools, API, links and pages even with
  a valid session or old release pin.
- Filter `control_law` by target country **before** counts, pagination and
  evidence projection in every [framework result](frameworks-links.md). Remove
  associated `mapping_evidence` quotes even with empty licence dependencies.
  Invalidate affected indexes, cursors, caches and exports in the barrier.
  Suppress the whole affected output when provenance cannot separate it.
- From first exposure send `Cache-Control: no-store` on SG and mixed responses,
  including public summary JSON, HTML and framework evidence. No shared or
  browser freshness window, stale replay or 304. Keep MCP `no-transform`. Keep
  the existing VN-only policy. Apply the reviewed retention and deletion
  requirements to artifacts, exports and backups before any reactivation.
