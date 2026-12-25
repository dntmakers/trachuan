# Embedding recipe readers

Implementation contract for [runtime upgrades](embedding-runtime-upgrades.md),
not implemented yet. Use class equality only for serving compatibility and the
dense part of MRR report comparisons. Names below identify the entry points to
update or preserve.

## One registry

Use the
[versioned files](embedding-recipe-files.md#verification-and-distribution) and
one decision function per language, shared by all callers. Build immutable
indexes once per process. Reject invalid registry data at load time. No database
lookup, network request or registry scan per search.

1. Validate the complete dense v1 object, both hashes over the exact
   [report encoding](embedder.md#recipe-report), model, dimensions and shared
   fields. JSON key order in a manifest or database may differ. Never hash a
   sorted manifest subtree as a recipe. Verify database vector dimensions
   separately. Malformed reports, signature failures and digest mismatches are
   errors. Structural verification must accept well-formed future pairs.
2. Resolve the full `(document_hash, query_hash)` tuple against the image's
   authenticated registry. Apply the
   [one pair rule](embedding-runtime-upgrades.md#identity) in serve, smoke, both
   updater probes, preflight, rollback and bootstrap seeding. A matching query
   alone never admits an unknown document patch. An engine refuses an unknown or
   incompatible pair without a usable lease or lexical fallback. Apply the
   operation's failure rule below.
3. For an active service check the live report and digest against the exact
   query of `service_pair`. For a target use its verified registry before
   switching and check the live pin on startup. A mismatched image, service or
   descriptor is an error even within the class. A hash-only probe confirms that
   pin. Obtain the complete image pair from the verified bundle, never by
   looking up a query hash alone.

- **New corpus, current image.** A well-formed unknown or incompatible pair
  waits for a reader. Leave the pointer and authorization untouched.
  `deploy_corpus_result.py:ReleaseResult.write` preserves `waiting_since` for
  the same pending manifest. Both
  `deploy/host/metrics/publish-metrics.py:release` and
  `deploy/host/watch/signals.py:release_signals` retain the normal alarm after
  24 hours for both kinds. Never suppress or reset the age.
- **New ordinary image, active corpora.** An unknown or incompatible active pair
  is an operator error. Report `failed`, trigger the existing deploy alarm and
  keep the current image serving. The image phase must not install, stop
  services, change pointers or consume rollback authority.

When ordinary image preflight fails before opening an activation journal,
`deploy_run.py:Updater.phased` writes `failed` to
`/srv/trachuan/state/deploy/result.json` and remembers that failure. Continue
through `corpus` and `frameworks` in order under the **active** image, policy,
registry and deploy mode. Use their normal locks, checks and separate results. A
pending corpus compatible with the active image can then replace the one
blocking the candidate. Keep the failed image result and return 1 after both
phases, even if they succeed. Retry only through a fresh preflight on a later
run. Do not extend this continuation to verification errors, interrupted runs,
open journals or a failed switch.

## Server and retrieval

- `internal/embedding/client.go:Client.Recipe`, `Query.Recipe`, `Query.Embed`,
  `Client.Tokenize` and `Client.Embed` stay exact. Bind `ExpectedRecipe` and
  `RecipeHash` to the image pin before opening the engine. Send and require that
  hash on every request and echo. A mid-run change fails even within the class.
  Never rewrite a vector's `RecipeHash`.
- Under `apps/server/internal/release`, `cache.go:Resolver.open` stops passing
  the stored query to `EmbedderFor` for real releases. Preserve `recipeAllowed`
  and the exact loopback-only test pair. `frameworks.go:openFrameworks` already
  selects the image pin. Both capture the validated live hash in
  `ServingIdentity.QueryHash` for `readiness.go:ServingReadiness`. Keep
  database, OID, release and lease generation checks.
- Under `internal/retrieval`, `engine.go:openEngine`,
  `release.go:DecodeDenseRecipe`, `validateLawDenseRecipe`,
  `validateDenseRecipe` and `shared.go:ValidateDenseRecipe` apply the decision
  above. Make serving and release smoke opt in explicitly. Keep `OpenDraft`,
  evaluation and other callers exact by default. Preserve the stored release in
  `Engine.Release`. `prepare.go:prepare`, `collect.go:collectWithCandidates` and
  `candidate_cache.go:candidateKey` use the live recipe for vectors, diagnostics
  and cache keys. So do
  `apps/server/internal/app/embedder.go:cachedQuery.Recipe` and
  `apps/server/internal/embedcache/client.go:valid`.
- `internal/frameworks/serve/open.go:Open` defaults to exact matching.
  `Resolver.openFrameworks` and frameworks smoke explicitly pass a serving
  option to accept class members. Calibration, evaluation and builds never pass
  it. `openWithPartitionLimit` applies the selected rule to both columns.
  `embed_step.go:decodeEmbedStep` still checks the sealed embed step against the
  stored document hash. Keep a separate live recipe for `search.go:embed`,
  `validateVector` and `identity.go:QueryRecipeHash`. Never replace `e.dense`
  for calibration.
- Under `apps/server/internal/releasecheck`,
  `database.go:validTargetDenseRecipe` applies the pair rule. `checkDatabase`
  binds `embedding.Query` to the image query pin and explicitly passes the
  serving option to `retrieval.Open` for both legacy and supported smoke.
  `frameworks.go:checkFrameworksDatabaseWith` does the same for `serve.Open`.
  `report.go:Describe`, `supported.go:DescribeSupported`,
  `supported_query.go:DescribeSupportedQuery` and
  `frameworks.go:DescribeFrameworks` verify the exact running or supplied image
  query. Keep `dense_query_hash` equal to that pin, `running_query` the actual
  report and `query_recipe_hash` the actual frameworks service hash. Keep the
  existing response shapes.

## Deployment and signing

- Under `deploy/host/updater`, `deploy_corpus.py:Corpus.check` calls
  `deploy_corpus_kind.py:Law.compatible` or `Frameworks.compatible`.
  `deploy_corpus_verify.py:compatible` and `deploy_corpus_probe.py:compatible`
  require `dense_query_hash` to equal the validated `running_query.recipe_hash`
  and the active image's query pin. `deploy_frameworks_verify.py:compatible`
  checks `query_recipe_hash` against that pin after Go verifies the report. Both
  prefilters apply the complete pair rule with the active image registry,
  including when a previous updater is still running. Preserve schema, lexical,
  retrieval and projection checks. Incompatibility waits. Malformed input fails
  verification. No pointer advances without database smoke.
- `deploy_corpus_verify.py:manifest` and `deploy_frameworks_verify.py:manifest`,
  `deploy/github/corpus_manifest_schema.py:validate_manifest`,
  `deploy/github/frameworks_manifest.py:validate_manifest`,
  `deploy/github/frameworks_recipe_shapes.py:check_recipe_shapes` and
  `deploy/host/updater/deploy_frameworks_recipe_shapes.py:check_recipe_shapes`
  verify the exact stored object and digests.
  `internal/releaseverify/manifest.go:validateLaw` and
  `internal/releaseverify/frameworks.go:frameworkRecipes` do likewise. Signature
  and historical verification do not require the current pin. Keep signed data,
  restore rows and predecessor bindings exact.
- Under `deploy/github`, `corpus_recipes.py:validate_recipes` binds the row,
  hash inputs and report. `frameworks_release.py:validate_release` and
  `check_recipes` bind the row, embed and build parameters, steps and report.
  Require the writer pair for fresh signing. A retry or retained rollback may
  re-sign verified prior content with its original hashes under the existing
  sequence rules. Never upgrade an unsigned historical run by substitution.
- `deploy/github/query_model_upload.py:validate_recipe`,
  `deploy/github/manifest.py:validate_release`,
  `deploy/host/updater/deploy_verify.py:release` and
  `internal/releaseverify/image.go:imageVersion2` keep exact descriptor checks.
  For [signed model distribution](query-model-distribution.md), the descriptor,
  image description and running service must agree exactly even when the model
  bytes stay unchanged. Only the corpus comparison may differ.

## Image preflight and rollback

Ship this gate before the first service patch. Preserve the existing deploy,
backup and pointer locks and signed inputs. Use the registry from the verified
**target** image's host bundle. The installing process enforces the decision
before any installation, stop or ingress change. Even after an admission is
removed, every active pair must equal the target `service_pair` or belong to its
class in the target registry. Never use a removed relation.

- For lost state, `deploy_run.py:Updater.bootstrap_locked` calls one
  [binding function](pull-deployment-bootstrap.md#active-corpus-bindings) for
  both kinds. A missing binding at preflight fails the image.
- Under `deploy/host/updater`, `deploy_run.py:Updater.verified` checks the
  candidate after verifying the images and archive. Under the locks enumerate
  every active law pointer and the frameworks pointer, including when serving is
  off. Match each to its verified signed manifest and database release row,
  checking database identity, OID and full dense tuple. Never treat unreadable
  state or a missing binding as absence.
  `deploy_activate.py:Activator.preflight` rechecks the frozen pointers and
  decision before `apply`. A changed pointer invalidates preflight. Fail the
  image if the locked set cannot be verified.
- In `deploy_activate.py:Activator.apply`, after candidate queryembed starts and
  before ingress opens, run the candidate server's bounded
  `release-check --kind frameworks --database <active_db>` for every active
  frameworks pointer even with `SERVER_FRAMEWORKS=false`. Use the
  [bounded helper](updater-processes.md#cgroup-boundary), verified active
  database and live query service. Require successful smoke in addition to law
  checks and readiness. A timeout or failure keeps ingress closed and invokes
  existing recovery. Apply the same gate before rollback reopens.
- `deploy/github/manifest.py:rollback` verifies both signed manifests and their
  digest-bound host bundles. For image-only rollback resolve each bundle's
  `service_pair` to both hashes. Require equality or membership in one class
  approved by the **current** registry. This permits A to roll back to the
  reference bridge whose registry predates A. Refuse unrelated changes and
  enforce the current policy floor before signing. GitHub cannot establish live
  pointers. `deploy_run.py:Updater.apply_rollback` verifies the authorization,
  retained target and stored floor, repeats the service comparison and checks
  every active pair against the **target** registry before consuming authority
  or stopping services. Keep the signed bridge as the pre-A rollback target.
  Without a registry, require a reviewed exact reference mapping by verified
  image manifest digest in both readers or refuse the target.
- Proposed `deploy_pair.py:PairActivator.preflight` runs the same check before
  shutdown for rollback and every unchanged kind. A forward incompatible pair
  uses its separately authorized replacement releases under
  [paired preflight](corpus-release-changes.md#preflight). Apply the removal
  guard to the original active set before any switch. Interrupted recovery
  rechecks the bundle it would restore before reopening ingress. An unsafe
  recovery stays stopped under the existing hold.

## Builds, reuse and evaluation

`internal/embedding/recipe.go:DocumentRecipe1` and `QueryRecipe1` currently
supply both roles. Split their callers explicitly. Builders, workers,
calibration, evaluation and fresh signers select `writer_pair` even while the
serving image uses a newer `service_pair`. Writer scripts resolve both
`language` versions from `writer_pair` in the same reviewed checkout. No
separate writer source revision is needed. Both builds use identical inference
source, model files and locked dependencies. Only runtime selection differs.

- Until the writer advances, `go.mod` keeps `go 1.27.3` as the minimum and
  `toolchain go1.27.5` as the
  [suggested toolchain](https://go.dev/doc/toolchain). Images, CI and default
  builds select Go 1.27.5 explicitly. Update the `Makefile` and
  `.github/workflows/ci.yml` selectors to read the toolchain instead of deriving
  the service pin from the minimum. Only writer query builds set
  `GOTOOLCHAIN=go1.27.3` per process. Verify both versions build the same
  source. Raise the minimum to 1.27.5 with the writer change.
- For document writes select `uv run --python 3.14.10 --frozen --group document`
  with a separate
  [UV_PROJECT_ENVIRONMENT](https://docs.astral.sh/uv/concepts/projects/config/#project-environment-path)
  per checkout and exact Python version. Keep Python 3.14.11 as the default.
  Advance both writer selections together. Verify the actual service reports and
  refuse missing versions or mismatches. Never fall back to local defaults.

A patch deploy consumes no build artifacts beyond those already active. During
subsequent production builds, keep all provenance and cache keys exact. A new
document hash costs a cold document cache on that next build. Reusing rows
across hashes would misstate which runtime produced them. A query-only upgrade
leaves the document cache intact.

### Law under `apps/corpus/internal`

- `run/snapshot.go:extendSnapshot`, `stage/embed/embed.go:Stage.Recipe` and
  `Plan`, `stage/embed/cache.go:lookupFrom` and `readIndex`,
  `stage/embed/index_cache.go:Rows` and `stage/embed/backfill.go:Backfill`
  require the frozen stage and document recipe.
  `stage/build/chunks.go:loadChunks` and `reconcile.go:reconcileInventory` check
  original input and row identity. Start a new run on a frozen recipe mismatch.
  Never relabel a cache hit.
- `stage/build/process.go:Process` and `recipe.go:recipeForSchemaPair` write the
  exact new document and query hashes.
  `recipe_compatibility.go:matchRecordRecipeDense` enumerates only permitted
  schema, validity, retrieval, classification and exact pair combinations.
  Preserve the historical contract list separately from class membership.
  Require exactly one build hash match and an exact `denseMatchesPair`. Only the
  original schema 8 combination may omit dense.
  `record.go:verifyBuildArtifactContext`,
  `validate_database.go:matchReleaseRecord` and
  `cli/release_row.go:releaseRecipeHashInputs` retain exact recorded bytes.
- `worker/index.go:indexDeps`, `stage/build/calibration.go:calibrate` and
  `stage/eval/eval.go:evaluateBuild` require the build's exact query service.
  `evaluation/calibrate.go:ValidateCalibration` and
  `stage/build/record.go:verifyCalibration` keep the retrieval policy hash and
  calibration file digest separate. `evaluation/cache.go:withReleaseRecipes` and
  `cacheKey` bind the actual pair and query index.
- `evaluation/recipe_comparison.go:sameMRRRecipes` compares the two report
  tuples `recipes.document` and `recipes.query` with the registry rule in
  `evaluation/mrr_tolerance.go:applyMRRComparison` and
  `evaluation/revision_quality.go:applyRevision`. Under `deploy/github`,
  `corpus_comparison.py:same_recipes` serves both `validate_comparisons` and
  `corpus_revision.py:revision_fields`. Carry `high_water` and eligibility for
  [tolerance](evaluation-mrr-tolerance.md#when-the-tolerance-applies) across
  approved pairs in both languages. Unknown or unrelated pairs get the strict
  comparison. Never change the hashes in a report.

### Frameworks under `internal/frameworks`

- `build/run.go:runStep`, `step_read.go:validateStep`,
  `step_recipe.go:stepRecipe`, `embed_validation.go:validateEmbeddings` and
  `database.go:validatedBuildManifest` require exact inputs and step hashes.
  `apps/corpus/internal/cli/frameworks_embed.go:Check` and
  `frameworks_embed_validation.go:Validate` bind the service and rows to the
  document pin. Keep both the document and law stage hashes. Verify historical
  sealed artifacts against their original recipes offline. Never resume them
  with changed pins.
- `build/database.go:databaseRecipe`, `denseRecipe` and
  `database_provenance.go:initializeRelease` bind the new pair and query hash.
  `apps/corpus/internal/cli/frameworks_calibration.go:newFrameworkQueryEmbedder`
  pins that service. `build/calibration.go:CalibrateCases` records its verified
  exact hash and `serve/calibration.go:CalibrationRecipeHash` includes the exact
  stored dense pair. `build/calibration_artifact.go:validateCalibration` checks
  both bindings and the measured threshold and digest.
  `build/evaluate_step.go:evaluateStep` preserves exact recipe hashes. Scope
  `evaluate/query_cache.go:QueryCache` to one verified service per run.

## Acceptance

Exercise both directions, identical pairs, and each mixed law/frameworks order
through open, search, readiness, release checks, activation and rollback. Share
rejection cases between Go and Python for unknown patches, crossed pairs,
changed libraries, invalid reports, duplicate keys, forged digests, stale
registry copies and a service switching between calls. Prove a compatible
service cannot make an altered signed row, old cache key, changed calibration,
wrong image descriptor or ineligible rollback pass. Test a document-only patch
with an identical query hash, both 24-hour wait alarms, failed image preflight,
bootstrap interruption, missing bindings, disabled frameworks smoke, a pre-A
rollback, premature writer advancement and removal with and without surviving
class membership. Assert blocked preflight makes zero stop or install calls.
Prove that both corpus phases still run under the current image, can resolve the
incompatibility, and leave the failed image result and exit code 1 intact.
Compare ordinary and revised Go and Python MRR records across the patch and a
genuine recipe change.
