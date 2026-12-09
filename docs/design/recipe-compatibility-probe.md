# Recipe compatibility probe

Proposed versioned capability response for the next recipe pair. The current law
`server release-check` response advertises one `lexical_recipe`; it cannot
express a reader that supports lexical recipes 1 and 2. This note owns the new
probe shape and rollout. [Delivery](next-recipe-delivery.md) owns slice order.

## Explicit response selection

Add `server release-check --supported-recipes` for law. Without this flag,
including legacy describe and database-check invocations, preserve the previous
exact key set and singular lexical recipe 1. New policies appear only in the
explicit response. A legacy database check of lexical 2 fails compatibility; it
cannot label that corpus as lexical 1.

With the flag, return a closed response with required `version:2`,
`schema_versions`, `dense_query_hash`, `running_query`, `lexical_recipes` and
`retrieval_recipes`. Keep the existing types and meanings of the schema and
query fields. Replace singular `lexical_recipe` with `lexical_recipes`, an
ordered array containing the exact supported recipe-1 and recipe-2 objects.
Reject empty arrays, duplicates, unsupported objects and the singular key in
version 2. Every advertised object comes from compiled supported constants,
never the requested corpus or an unchecked manifest.

`retrieval_recipes` contains the exact supported uncalibrated policies for
versions 2 to 5 with both allowed calibration statuses, ordered by version then
status. It omits threshold and calibration hash, retaining status and all other
fields. The array is nonempty and has at most eight distinct policies. Validate
full policies; a version number alone does not establish compatibility.

The flag can accompany `--database` and the existing complete projection flag
set. In that mode, perform the same live database smoke and append the existing
optional `changes_projection` result under its existing inclusion rules. With
`--query-recipe-stdin`, it is describe-only, forbids database/projection flags,
and includes required `auth_schema_version` under
[paired preflight](corpus-release-changes.md#preflight). That mode obtains the
query fields from the bounded validated stdin description, not a live call: the
closed queryembed `--describe-recipe` object of at most 64 KiB, whose `sha256`
must equal its recipe's hash, reported as `running_query` with
`protocol_version:1`. For law, `--query-recipe-stdin` is valid only with
`--supported-recipes`; this note does not define a frameworks stdin mode, and
the server refuses `--kind frameworks` with either new flag. Outside that
explicit mode, omit `auth_schema_version`. The new flag does not alter
frameworks output; `--kind frameworks --supported-recipes` is invalid.
Frameworks keep their own advertised contract and compatibility checks.

## Producers and consumers

The producer is `apps/server/internal/app/release_check.go`, using
`apps/server/internal/releasecheck/report.go`. Its legacy serializer remains
separate from the explicitly selected version-2 serializer. The target server
image produces the response used to check its compatibility; do not reuse the
currently running image's response for a different target.

The consumer is `deploy/host/updater/deploy_corpus_verify.py.compatible`, with
probe invocation in the ordinary corpus, image preflight, pair and recovery
callers. Parse version 2 only when requested. Require the signed corpus's full
lexical object to equal one entry in `lexical_recipes`; compare its retrieval
policy with one advertised policy after removing only threshold and calibration
hash. Preserve schema, dense query, live-runtime and projection checks. A
missing version, wrong shape or failed requested probe blocks the operation;
never retry the same new operation through a legacy comparison.

Signing validators under `deploy/github/` admit the same closed recipe objects
and evaluation pairings before a new corpus is signed. Signing is not a probe
producer and cannot invent capabilities for a host image. No new response field
enters a corpus manifest or root host state.

## Reader, producer and gate order

The bridge sequence `B` includes both serializers, all supported policies, the
version-2 host parser and dormant invocation paths. Ordinary activation and
recovery still request the old response and use the old gate. Builders retain
the old recipes, labels and gate-record key sets. This includes a bridge updater
process still running while it installs another bundle.

A separate ordinary release confirms `release_floor >= B`. Before its atomic
commit, it still uses legacy probes and can recover the old target. Only a later
enabling release may require `--supported-recipes`, first checking the confirmed
stored floor. For that operation, all ordinary and pair preflight, smoke and
recovery calls use version 2, including recovery to the oldest eligible image
`B`. The signed target sequence must be at or above the stored floor. All
eligible producers therefore implement the flag. Pair activation preserves the
floor and cannot be its enabling floor change.

Before the floor check, leave the new gate disabled rather than requesting a new
shape from an old image. After the enabling check, missing version-2 support
fails closed with the hold/recovery behavior of the owning operation; there is
no shape downgrade. This follows
[contract rollout](release-floor.md#contract-rollout), including the running
updater's dormant consumer path and all recovery targets.

## Required checks

- Pin byte shapes for old invocations, both new describe modes and database
  smoke. Lexical 1 and 2 each pass set membership; an unknown recipe, duplicate
  entry, empty array, wrong version or singular field fails version 2.
- Test both calibration labels without discarding status; preserve dense,
  projection, schema and unchanged-framework checks.
- Interrupt bridge and floor-setting releases before and after installation and
  before commit. Prove legacy invocation and old-target recovery leave no new
  mandatory field or gate behind.
- After the confirmed floor, exercise ordinary and paired activation, rollback
  and interrupted recovery to `B` with lexical 2 and retrieval 5 present. An
  unsupported explicit probe cannot fall back to lexical-1 comparison.
