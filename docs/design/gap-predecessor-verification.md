# Verified predecessor for opted-in gap runs

The [gap observation contract](gap-observation-contract.md) requires signed
predecessor findings. This note defines the proposed ingest boundary for runs
with `snapshot.gap_policy`. Historical runs keep their existing paths and bytes.
No predecessor workshop row or database supplies authority for an opted-in run.

## Boundary and supported environment

Add one explicit local input, `corpus start CC REL --previous-release-dir DIR`,
paired with the existing `--previous-report FILE` under the decision matrix
below. `--previous-manifest` remains the unrelated ingest baseline; it cannot
select this predecessor. Preserve existing CLI arguments, messages and decision
replacement rules for non-opted-in runs.

DIR supplies `manifest.json` and `manifest.sigstore.json`, with the exact layout
already written by [`releasefetch`](../../internal/releasefetch/fetch.go). When
the signed manifest has evidence, DIR also supplies `findings.json` and
`identity.jsonl`. The existing report flag supplies the report bytes. The
current law fetcher does not fetch these sidecars or report; stage them
explicitly for the chosen release. A dump in the fetched directory is not an
input to this boundary. There is no implicit download, bucket lookup, production
pointer or `LATEST` resolution.

Select validation before any existing release-name parser or ordering helper:
use the
[current identity and historical predecessor rules](gap-predecessor-publication.md#current-and-historical-release-names).
They define the mandatory current suffix, database-name bound and shared
start/resume/build/release-row/workflow/signer predicate, while preserving
unrelated legacy paths. Recheck frozen names before predecessor comparisons.

At the decision boundary in
[`run.Start`](../../apps/corpus/internal/run/start.go), verify the local pair
with
`releaseverify.Verify(ctx, releaseverify.Law, CC, previousRel, manifest, bundle)`.
Derive previousRel from the checked report, require it below the validated REL,
and compare the verified manifest country and release exactly. An arbitrary
caller digest, filename, artifact manifest or decoded manifest is not a
verification result. Use the existing managed verifier and embedded policy; add
no public-key flag or second signature implementation.

Run this boundary in the operator's macOS `corpus start`, before dispatch.
[`cosign pins`](../../internal/releaseverify/cosign-checksums.json) cover only
Darwin arm64/amd64;
[`non-Darwin ACL checks`](../../internal/releaseverify/acl_other.go) refuse.
[`Verify`](../../internal/releaseverify/verify.go) requires account-managed
state outside a worktree, an installed trust root and pinned `CORPUS_COSIGN`.
Trust refresh/fetch are explicit operator prerequisites outside the transaction.
Missing trust, unsupported platform or verification failure refuses start. Keep
these checks; Linux workers consume pinned inputs without signature checks.

## Start and resume decisions

| Opted-in invocation                                                                       | Required action                                                                                                                                             |
| ----------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| New run, both signed input flags                                                          | Verify, freeze and commit every proof pin.                                                                                                                  |
| New run, only `--no-previous-report`                                                      | Commit `no_previous`; publication remains forbidden.                                                                                                        |
| New run, no decision flags                                                                | Refuse.                                                                                                                                                     |
| Resume, no decision flags                                                                 | Validate committed decision/proof and, when signed, its capsule; no cosign or caller files.                                                                 |
| Resume, both signed input flags                                                           | Reverify on the supported boundary and compare every committed field/member pin, including bundle and artifact hashes; identical input alone is idempotent. |
| Resume, only `--no-previous-report`                                                       | Permit only the identical committed `no_previous` state; publication remains forbidden.                                                                     |
| Either invocation, only one signed input flag or signed flags with `--no-previous-report` | Refuse before reading inputs.                                                                                                                               |

A changed signature bundle with the same report is a different proof and refuses
resume. No flag can replace the committed decision or policy. A resumed opted-in
run missing its proof refuses; do not fall back to the historical resolver.
Non-opted-in runs reject the new directory flag and retain existing behavior.

## Exact binding and absence

The verified manifest's `report.sha256` must equal the hash of the exact frozen
report bytes, `PreviousReport.SHA256` and the report hash in the predecessor
lock. Require the report's complete status, supported version, country, release
and retrieval recipe to match the existing report rules and signed retrieval
recipe. Country must equal the current run's country. Use the manifest returned
by successful verification, never a separately decoded caller copy.

If verified `evidence` exists, both predecessor sidecars are mandatory. Hash
actual findings and identity bytes against `evidence.findings_sha256` and
`evidence.identity_sha256`. Their bindings must name the same predecessor rel,
report hash, signed dump hash and signed build artifact hash. Parse findings
through its schema-2 or schema-3 reader and the
[predecessor wire and occurrence rules](gap-finding-validation.md) before using
any status, fingerprint, carry or occurrence. Stream and validate the full
identity file under the [identity contract](release-evidence.md#identityjsonl),
including header, record order and duplicates. A matching header alone does not
validate the remaining bytes. Predecessor findings' own
`bindings.predecessor_rel` must equal that verified manifest's signed
`previous`; apply the ancestry/occurrence checks without recursively fetching
older releases. Do not require predecessor changes. Return one typed verified
predecessor holding the manifest result, checked report and checked findings or
authenticated absence, with their actual byte hashes. Only this completed value
may enter K/V; plain decoded objects and an assignment to a sidecars dictionary
cannot grant verification.

These two empty cases remain distinct:

- Explicit `--no-previous-report` records `no_previous`: no predecessor rel,
  report, proof or sidecars. It retains the existing rule that the run cannot
  publish. It is not a signed historical release.
- A verified historical manifest with no `evidence` records `signed`, with its
  real country, rel, report and proof pins, but findings/identity hashes `none`.
  That signed absence alone supplies empty findings and baseline changes. Do not
  infer absence from release date, workshop state, a missing file or null field.

Select only manifest-backed members. For signed absence, ingest neither sidecar
even if DIR contains them. Ignore unrelated directory entries, including the
fetched dump and logs; do not scan, hash or reject them. Within the pinned
member set, a promised file that is missing, unreadable, malformed, over budget
or mismatched is fatal. Never substitute `none`, a database copy, an empty
findings list or a newer release.

## Durable freeze and snapshot

Reuse [`freezeChoice`](../../apps/corpus/internal/run/previous_report.go) and
`artifact.Store.PublishContent` under the existing `previous-report/` path. Keep
the non-opted-in recipe `RecipeHash("previous-report", "1")` and its report-only
artifact unchanged. Opted-in signed decisions use
`RecipeHash("previous-report", "2")`, containing exactly `report.json`,
`manifest.json`, `manifest.sigstore.json`, plus both sidecars when signed
`evidence` exists, and the generated `MANIFEST.sha256`. Freeze the same bytes
that were verified; do not reopen caller files for publication.

Add a typed optional `Snapshot.PredecessorProof` serialized as
`predecessor_proof,omitempty`; extending `LockedPredecessor` cannot retain the
proof members, findings pin and artifact pin without changing its existing wire
shape. The new object has exactly `version`, `state`, `country`, `rel`,
`report_sha256`, `manifest_sha256`, `bundle_sha256`, `findings_sha256`,
`identity_sha256`, `artifact_sha256`. Version is 1. Every hash is bare lowercase
SHA-256 or the explicit `none` allowed below. Reject duplicate, unknown,
case-varied, missing, null or ill-typed fields before use.

For `state = "signed"`, require real country/rel/report and both proof-member
hashes. `artifact_sha256` pins the generated artifact manifest; findings and
identity hashes are both real or both `none` according to signed evidence.
`PreviousReport.Path` locates this artifact; store no caller directory and no
second path. `PreviousReport.SHA256` remains the report-file hash, not the
artifact hash. The proof's report/rel/identity values must exactly project to
`LockedPredecessor`'s three fields. Store that lock at this boundary for
opted-in runs; build planning checks it rather than discovering a predecessor
later.

For `state = "no_previous"`, country is real; rel and every hash are `none`.
`PreviousReport.SHA256` and lock fields are `none`, with no report path or empty
artifact. Every opted-in run requires this typed proof. Only an absent gap
policy permits absent proof; null is invalid. Non-opted-in snapshots omit the
field and cannot adopt it to change mode.

Prepare verified inputs before the transaction; under start's run lock recheck
mode/state, then publish and sync the artifact before atomically committing
snapshot decision, proof and lock. Dispatch only after commit. A crash before
commit leaves an unreferenced artifact, reusable only after all adoption checks;
a crash after commit must resume the same pin.

Content addressing proves integrity, not signatures. At first adoption compare
actual published artifact/member hashes derived from successful verification and
checked bytes before committing. Never trust a caller digest, digest-named path
or `verified` boolean, or let it select an older trusted cache while supplied
bytes remain unchecked. A process cache holds only completed verification bound
to exact bytes/identity; durable reuse requires the committed decision/artifact
pin, not a new caller digest.

On resume, recover, worker retry and artifact reuse, recheck the capsule
manifest against the committed artifact hash and every pinned member before
exposing predecessor inputs. Reapply wire/binding checks; do not rerun cosign in
a worker. Missing/corrupt storage refuses; restore only exact committed bytes
without changing pins. A different predecessor or policy requires a new run/rel.
Never upgrade an already-started historical run by adding this field.

## Transport and stage consumers

Read selected regular files through checked descriptors without symlinks or path
substitution; refuse special files. Stage identity while streaming, keeping its
bytes out of memory/Temporal. Bound actual reads before parse, publication,
adoption and retries by the verifier's
[`manifest/bundle ceilings`](../../internal/releaseverify/verify.go) and
[report/findings/identity/line/nesting limits](budgets.md#release-proof-inputs).
Fail at limit plus one; remove failed staging, check selected-member disk space
and retain one bounded capsule. Pass only paths/pins through the snapshot.

Provide one opted-in predecessor reader in `stage/releasechange`, shared by
build planning/projection/verification, eval `stagePrevious`, evidence
Plan/Process/Resolve and release-row. It loads the committed capsule, checks
proof/PreviousReport/lock agreement and returns the typed verified predecessor.
Neither GetRun nor GetBuildInventory of a predecessor may supply or repair its
authority. Keep current-run scheduling/inventory reads and the non-opted-in
resolver unchanged.

For opted-in build and evidence inputs, wrap the otherwise complete input hash
with
`RecipeHash("predecessor-proof-input", "1", input, state, artifact_sha256)`.
This binds exact proof/report/sidecar bytes and the explicit no-previous case
without hashing an output into itself. Check the capsule before any cache hit or
artifact adoption; a matching semantic finding digest alone is insufficient.
Existing compiled opted-in recipe pins remain the
[eligible profiles](gap-profile-verification.md#eligible-recipes-and-pins).
Non-opted-in input preimages, recipes and serialized artifacts stay unchanged.

### Preflight before opening a build cache candidate

For an opted-in build item,
[`stage.RunBatch`](../../apps/corpus/internal/stage/batch.go) must invoke a
build-owned proof preflight before `env.Artifacts.Open`, `OpenRecorded` or any
equivalent candidate verification that can read/hash `corpus.dump`. The hook
checks the committed snapshot/lock and complete bounded capsule through the
shared predecessor reader, including the explicit none state. A missing hook for
this profile refuses. A corrupt capsule is an input failure, not a cache miss or
permission to rebuild. Putting this only in `Process`, post-open `VerifyReuse`
or `Resolve` is too late.

Apply the same ordering to direct build lookup/ensure paths. Preflight uses no
signature lookup, predecessor workshop or build dump. After a candidate opens,
recheck the proof at adoption/`verifyBuildArtifact` and before committing done;
a preflight cache cannot authorize a capsule changed during a long candidate
read. Recompute the wrapped build input as below. Non-opted-in runs retain their
existing `Artifacts.Open`/reuse/Process sequence without this profile hook.

Build projection and its record use the pinned predecessor identity and rel.
`verifyBuildArtifact` must load the committed proof, recompute the complete
opted-in build input including `predecessor-proof-input`, and compare it with
both the build record and recorded item/artifact input hash before reuse.
`validateDatabase`'s record-derived projection lock alone is not that proof. Do
not synthesize trusted snapshot pins from a candidate record or caller digest.
Eval Plan/Process/Resolve and cache reuse recheck the capsule;
[`eval.stagePrevious`](../../apps/corpus/internal/stage/eval/eval.go) returns
the report only after all proof members match, not merely its report-file
digest. Tampering with any member after build fails even if report bytes still
match.

Evidence uses pinned findings for coverage, occurrence and accounting. Compare
selected eval `previous_diff` to exact frozen report/country/rel. Resolve and
release-row repeat these checks against verified done build/evidence artifacts
and the current run snapshot. Its repeatable-read transaction cannot replace the
predecessor. Preserve exported run fields; no proof bytes, snapshot or new
signed-manifest field is uploaded.

## Publication

The [publication boundary](gap-predecessor-publication.md) owns local
validate/dry-run scope, typed Python predecessor consumption, verification in
`corpus_publish.publish()` independently of `create`, and the immutable
sign/verify/push byte handoff. A completed create process cannot authorize a
later publisher process or a preexisting local manifest.

## Tests and enablement

Add shared Go/Python vectors for signed schema 2/3, signed absence and
`no_previous`; wrong country/rel/report/recipe/dump/build, invalid signature or
trust/platform, missing/oversize/malformed pinned members and every decision
matrix row. Reject same-report/different-bundle resume. Ignore unrelated DIR
files. Apply the
[current/predecessor identity matrix](gap-predecessor-publication.md#current-and-historical-release-names)
at new/resumed entry points and all downstream name checks. Golden tests retain
legacy name/CLI/snapshot/lock, report artifact and build/evidence hash behavior.

After build, mutate/remove each committed capsule member while keeping report
bytes intact: build verification/input recomputation, eval `stagePrevious`,
Plan/Process/Resolve/cache reuse and release-row must fail. Delete/change
predecessor workshop rows and prove unchanged pinned results. Cover forged
caller-digest cache adoption, a different valid cached proof, crashes before/
after commit, concurrent start and retry. Worker tests use no cosign/network;
retain schema-2 accepted/carried occurrence vectors.

Warm a real build cache candidate, then corrupt a frozen proof member with its
report unchanged and run the batch cache-hit path. Assert preflight failure and
zero calls to `Artifacts.Open`/dump open/read/hash; checking only a later
refusal is insufficient. Use counters or failing readers, not elapsed-time
assertions. Mutate the capsule at a controlled event between successful
preflight and adoption: reuse must refuse and cannot commit done. Assert the
legacy cache sequence is unchanged and a corrupt capsule never falls through to
rebuilding.

Run the
[publisher-entry negative tests](gap-predecessor-publication.md#signer-entry-tests-and-enablement),
including mutation of the remote findings object the publisher actually GETs;
`create`-only tests cannot prove the signing boundary.

Run unit tests in `apps/corpus/internal/{run,cli}`,
`apps/corpus/internal/stage/{build,eval,evidence,releasechange}` and
`internal/{releaseverify,releasefetch}`, PostgreSQL tests via
`scripts/itest.sh`, the shared fixtures and
`python3 -m unittest discover -s deploy/github -p '*test.py'`, `make test-proof`
and `make pre-push` under existing heavy-slot rules. Exercise managed
verification on the supported Mac; Linux refuses that boundary and consumes
pinned inputs offline. Keep opted-in start/first-sign guards until this seam,
K/V, parity and re-sign reachability proofs pass.
