# Corpus release changes

Part of [corpus release](corpus-release.md). The paired path below is a proposed
extension; current image manifests still require `corpus_release: null`.

## Schema version changes

`server release-check` refuses a release whose `schema_version` the serving
image cannot read. A projection change inside one schema version has the same
contract boundary ([version 2](release-changes-encoding.md#version-2)). Apply
[contract rollout](release-floor.md#contract-rollout): the server image is the
reader and corpus signing is the writer. The reader-capable image keeps serving
the current corpus while its floor is established. Sign the new schema or
projection only after its writer gate; the retained previous-version release
must remain readable and stays a corpus rollback for seven days.

## Recipe changes

The [proposed runtime exception](embedding-runtime-upgrades.md) allows an
ordinary image deploy for approved, proven language patches only. The paired
path below applies to incompatible changes.

An image and the releases whose recipes it needs activate as one serving bundle.
Caddy stays stopped between switching runtime and committing the pointers. The
updater's root-owned journal drives both normal failure and interruption
[recovery](paired-activation-recovery.md); the ordinary corpus phase never
settles a member of an open pair on its own.

The query embedder is shared by law and frameworks. Therefore a law-only dense
pair is refused if the active frameworks release cannot use the target query
recipe. A pair can include both kinds and swaps their pointers in one auth
transaction. An unaffected active kind must still pass compatibility and smoke
checks with the target runtime. Disabling a product flag does not waive this
check or change its stored pointer.

### Signed inputs

Image manifest version 2 uses `corpus_release: null` for an ordinary code
deploy, or an object with required `law` and optional `frameworks` entries:

```json
"corpus_release": {
  "law": {
    "country": "vn",
    "rel": "20261205_1",
    "manifest_sha256": "<64 lowercase hex>",
    "artifact_digest": "sha256:<64 lowercase hex>"
  },
  "frameworks": {
    "rel": "20261205_1",
    "manifest_sha256": "<64 lowercase hex>",
    "artifact_digest": "sha256:<64 lowercase hex>"
  }
}
```

Unknown keys or kinds fail. A frameworks entry requires the installed frameworks
policy. Every identity and hash must match the verified corpus manifest. The OCI
artifact digest pins the exact manifest and signature bundle; a tag or a re-sign
of the same `rel` cannot substitute for it. Fetch through
`Registry.fetch_digest` from the installed policy's kind-specific repository,
with the registry's existing type, layer, size and digest checks. A manifest may
choose neither a repository nor a bucket.

A paired release starts from a reviewed `deploy/release-pair.json` in the tagged
commit, with exactly this object shape. `deploy/github/manifest.py.release`
includes it in the image manifest; absence means null. The release job verifies
the referenced signatures and hashes with installed repository policy before
signing, but needs no bucket credential. Corpus signing still enforces all
quality gates and publishes its production tag. An incompatible recipe waits
until the image pair arrives. A re-sign changes the reference and requires a new
image release tag. A failed pair likewise needs new image and affected corpus
sequences; no failed authorization is reused.

`deploy/github/manifest.py.validate_release` and
`deploy/host/updater/deploy_verify.py.release` implement the same closed
versioned shape. Version 1 still forbids pairs. Version 2 also requires
[the query model descriptor](query-model-distribution.md#signed-reference). The
reviewed
[bundle advertisement](release-contracts.md#authenticated-advertisement) must
explicitly enable `pair_v1` before publication or host routing accepts a
non-null pair. A pair reference alone never enables the coordinator.

### Preflight

`deploy/host/updater/deploy_pair.py.PairActivator.preflight` splits read-only
input/baseline checks from model-dependent checks. The latter follow the
[durable preparing barrier](release-contracts.md#preparation-before-installation)
and precede corpus restore, target-specific secret reconciliation and service
changes. Keep the deploy and backup locks throughout the pair. Then:

1. Verify the image, attestations, host bundle and exact pinned corpus artifacts
   and retain verified inputs before preparing intent. Apply each kind's
   existing sequence/hash rule. New target corpus manifests must be pending and
   newest for their kind. Refuse a failed, retained or superseded authorization
   as a fresh forward target.
2. Require a signed active image and signed active corpus for each existing
   kind. Reconcile their host records and compare database OIDs, owners and dump
   digests with the catalog, and pointer metadata with those manifests. Refuse a
   manual or unidentifiable baseline; do not guess rollback evidence from auth
   tables. Wait without spending targets when locks or baseline reads fail.
3. Choose `new` or `retained` for each target using the activation record rules;
   require its predecessor or seven-day retention as appropriate. A frameworks
   first activation follows its existing bootstrap rules. A missing baseline for
   a first frameworks activation means its previous pointer is null.
4. After durable preparing intent, stage the target model and obtain its query
   recipe from queryembed's lightweight description. Add
   `server release-check --query-recipe-stdin` in
   `apps/server/internal/app/release_check.go`: this describe-only mode reads
   one bounded, strictly decoded embedding recipe and supplies it to the
   existing `releasecheck.Describe` or `DescribeFrameworks` logic. It forbids
   `--database` and all smoke/projection flags and makes no embedder call.
   Compare its output with each target and each unchanged active release. Actual
   smoke always uses the running embedder, with no override.
5. Extend the describe report with `auth_schema_version`, the highest embedded
   auth migration version in the target server image. Require it to equal the
   host's journaled schema baseline. Require `target.sequence >= stored_floor`
   and `target.policy_floor <= stored_floor`, treating a missing policy floor as
   zero; the pair preserves `stored_floor`. The target's proposed Sigstore root
   must equal the committed root, so a pair cannot trigger a trust-cutover
   floor. A retained target may carry an older policy floor. Pairs cannot carry
   auth migrations, rotate trust or raise the floor: ship those separately. The
   PostgreSQL major, extension versions and data layout must already support
   both bundles. A new PostgreSQL digest may restart the same cluster; an
   extension or major upgrade precedes the pair. Check free memory and disk for
   all staged dumps/models and restores against [host budgets](budgets-host.md).
6. Require every baseline image, model and baseline/target corpus artifact to be
   retained locally, and protect both bundles and both kinds' databases from
   prune. Recheck the expected active hashes and pointers after taking the
   activation advisory lock. Refuse an incompatible recipe without a pair before
   stopping services.

Compatibility or resource waits leave traffic on the old bundle. Input
verification failures change no serving state. A newer verified corpus sequence
for a targeted kind invalidates the pinned pair before it starts; publish a new
pair rather than activating an older pending release.

### Activation

Keep one coordinator for normal activation, recovery and authorized rollback;
`PairActivator.activate` uses the existing restore and image helpers:

1. Persist the [pair journal](paired-activation-recovery.md#durable-record),
   including baseline snapshots, under the shared preparing barrier. Complete
   model-dependent preflight before target-specific secret reconciliation and
   beginning corpus operations. Run restore and release-row validation while the
   old bundle serves. Refactor `Activation.resume` into `prepare` (through
   `validated`), `check` (prewarm and target-image smoke) and `finish` (pointer
   transaction and host record); the ordinary path calls all three in order. No
   target corpus sequence becomes active during preparation. Persist
   `journal.step: prepared` when preparation finishes. `journal.step` is the
   pair's only phase field; image helpers must not overwrite it with substeps.
2. Persist `journal.step: switching`, write the ingress hold and confirm Caddy
   stopped. Stop web, server, migrate and queryembed before installing or
   rendering the target host bundle, so its installer cannot reload a running
   incompatible service. `Activator.apply` gains explicit service-start and
   ingress stages that the pair coordinator calls without its ordinary
   readiness/commit path.
3. Install and configure the target bundle, exact model and images. If
   PostgreSQL restarts, close the old advisory-lock session first, restart it,
   then provision and reacquire the same lock. Recheck auth schema, both
   baseline and target database OIDs/owners and every expected pointer before
   proceeding. Global deploy and backup locks remain held across the restart.
   Start queryembed, require its actual query hash, run the no-op auth migration
   check, and start server and web behind the hold.
4. Prewarm and smoke each target with the target server image and live embedder,
   including law projection/heading checks and frameworks' invariant checks.
   Also smoke unchanged active kinds. This is the existing evaluation-profile
   search/read check, without candidate caches or sparse postings. A mismatch
   never advances a pointer.
5. Apply the
   [confirmed-retirement protocol](corpus-release-host-recovery.md#retirement-identities-and-confirmed-clocks)
   to each targeted kind, with its frozen plan persisted before `swapping`. In
   one transaction, lock every existing kind's pointer row in fixed
   law-then-frameworks order and compare all expected pointer and summary
   fields, including unchanged kinds. Write the targeted pointers,
   summary/heading fields and checked `activated` journal rows, removing the
   targets' retired rows. A first frameworks activation compares null. The
   protocol's separate `finish_retirements` and host-record updates complete
   before probing; do not call `Corpus.conclude` or settle either kind yet.
6. Persist `journal.step: probing` and require the internal
   [serving-bundle readiness probe](serving-bundle-readiness.md) to match each
   expected resolver identity and the live query hash. Check running image and
   model mounts separately. A disabled frameworks resolver reports disabled; its
   existing corpus still needs compatibility and smoke, not a serving lease.
   Clear the hold, start Caddy and require the host-local HTTPS edge probe. On
   failure, restore the hold and stop Caddy.
7. One atomic `State.commit_pair` write marks the image and all target corpus
   sequences active, records their predecessors as retained, fails lower pending
   sequences, saves their serving association and committed verification root,
   and marks the image journal `activated` with pair outcome `committed`. The
   stored floor stays unchanged. Complete host-record cleanup and write the
   image and each targeted kind's result file. Later phases and pruning obey the
   [trust commit boundary](sigstore-trust.md#verification-after-a-trust-commit).

Caddy restart is the single traffic gate. Requests accepted before the stop may
finish on the old bundle; stopping old server and web drains or terminates those
processes before the pointer transaction. No mixed bundle serves after restart.
The pair incurs a maintenance window for model startup, smoke and cache warmup;
there is no extra always-on process or second full embedder.

## Implementation and release order

The coordinator owns orchestration in `deploy_pair.py`; SQL stays in
`deploy_corpus_sql.py`, `deploy_frameworks_sql.py` and a shared
`deploy_pair_sql.py`. Add `Tables.swap_pair` to issue one transaction through
`Host.release_sql`. Reuse kind-specific pointer/summary/heading/retirement
builders and existing catalog, owner, dump, TOC and projection checks. Do not
create another restore engine or grant a stronger database role. The same
transaction works with the reviewed role contract in
[database roles](database-roles.md); use the role map actually deployed.

Change `Updater.locked`, `Updater.verified`, `Updater.apply_rollback`,
`Activator.recover`, `State.validate`, `State.commit_pair`, corpus operation
stages and record reconciliation as specified in the recovery note. Protect pair
artifacts in `Store.prune`, corpus artifact pruning and model pruning.
`images.yml`, `rollback.yml`, image manifest generation and tests gain the
versioned pair input. Add the server probe and resolver identity tests in
[serving-bundle readiness](serving-bundle-readiness.md#implementation-and-tests).
Existing null-pair deploys keep their current path, with compatibility checks
for every active kind and the same atomic association/trust bookkeeping.

Versioned publication, state/journal writers and probe requirements use
[release contract selection](release-contracts.md), including ordinary image and
corpus operations. The bridge keeps exact previous output and gates, including
[ordinary v1 retirement behavior](corpus-release-activation.md#steps), and emits
no pairs. Legacy `release-check` invocations keep their response shape; only the
explicitly requested describe mode returns `auth_schema_version` during the
bridge.

1. Finish all registered readers, standalone producers and dormant paths, then
   pass the central interruption proof. Deploy that bridge and confirm a
   separate reader/producer floor before any enabling release.
2. Enable the ordinary contracts in registry dependency order after their actual
   host/process/trust proofs. Association writes start with `serving_state_v1`,
   not the first pair. Record-v2 migration uses its separate closed-operation
   gate. Establish and prove an unchanged-recipe ordinary v2 model baseline,
   then confirm the second floor required by `pair_v1`.
3. Prove forward activation, failure and interrupted recovery locally with both
   kinds, then a synthetic 2099 pair on the host behind the hold using explicit
   test selections. Only afterward enable production `pair_v1` in the reviewed
   advertisement and complete pair/rollback publication. Test selections cannot
   enable production writers.
4. Evaluate and sign real corpora, publish the model, commit exact pair/model
   descriptors, pass exact-commit CI and tag. Confirm image/model/pointer/OID,
   association, receipt and result identities off-host.

[Recovery and rollback](paired-activation-recovery.md) owns the failure table,
authorizations and proof matrix. No implemented support or host proof is claimed
here. PostgreSQL's
[transaction rules](https://www.postgresql.org/docs/18/tutorial-transactions.html),
[row locks](https://www.postgresql.org/docs/18/explicit-locking.html#LOCKING-ROWS)
and
[compare-and-swap updates](https://www.postgresql.org/docs/18/sql-update.html)
provide the pointer transaction, not a transaction across files and services;
the root-owned write-ahead journal closes that boundary.
