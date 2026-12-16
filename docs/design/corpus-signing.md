# Corpus signing

The upload that precedes this and host activation are in
[corpus release](corpus-release.md).

## Signing workflow

`.github/workflows/corpus-release.yml`: `workflow_dispatch` from `main` with
inputs `country`, `rel`, `report_sha256` and `release_sha256`, environment
`corpus-release`, which holds the `trachuan-release-verify` read-only customer
secret key. That key is the law workflow's only OCI credential; it reads one
bucket of public legal text and cannot write
([frameworks](frameworks-release.md#bucket-and-keys) has its own).

The uploader dispatches with the SHA-256 of the report and of `release.json`
that it validated and uploaded. The job fetches those two first and refuses
either with another hash before it fetches anything else. `release.json` binds
`MANIFEST.sha256` (and through it the dump and `build.json`) and, for a release
with a decision, the report and the three evidence files; the report is pinned
itself, so a holder of the upload key cannot swap any object between upload and
signing. Signing a released `rel` again, for a retry or a rollback, passes
`report.sha256` from that `rel`'s signed manifest and no `release_sha256`. The
[re-signing contract](corpus-release-recovery.md#re-sign-from-the-signed-manifest)
copies the verified manifest and skips bucket reconstruction and report
recomputation. That note also owns the explicit recovery inputs and the only
fields that may change. A first signing needs a release pin, refuses a `rel`
whose tag exists and keeps the checks below. The pins rest on who may dispatch:
someone with repository write access and the upload key chooses them, and only
the job's own checks remain. `scripts/corpus-upload.sh` is the only upload
entry: it holds the local lock and the empty-prefix check. Object publication
uses `If-None-Match: *` for create-only writes, verified against OCI on
2026-12-06; Oracle does not document this behavior. The
[manifest-only branch](corpus-release-recovery.md#re-sign-from-the-signed-manifest)
is reachable without storage, report or observation validators, and its
reachability proofs must keep passing before the
[new first-sign profile](gap-observation-contract.md#compatibility-and-rollout)
is enabled. Signed-field equality alone does not prove that reachability. The
first-signing job:

1. HEADs each selected object before downloading under the
   [release proof limits](budgets.md#release-proof-inputs), including the
   knowledge report selected by the verified build profile. Their total must fit
   the runner's free-disk reserve. Each download requests a
   [byte range](https://docs.aws.amazon.com/cli/latest/reference/s3api/get-object.html)
   of exactly `bytes=0-<HEAD size minus 1>`, with `--if-match` set to HEAD's
   ETag, and must have that size. The GET response must repeat HEAD's ETag and
   report `ContentRange` as `bytes 0-<HEAD size minus 1>/<HEAD size>`. Response
   checks reject growth or replacement even when the endpoint ignores
   `--if-match` and the downloaded prefix is unchanged.
2. Requires SHA-256 of `MANIFEST.sha256` to equal the report's
   `build_artifact_sha256`, the manifest's `corpus.dump` line and the report's
   `dump_sha256` to equal the downloaded dump's SHA-256, and records its size.
3. Requires the report's `country` and `rel` to equal the inputs, `status`
   completed, `quality_pass: true`, no research override, a `previous_diff`
   naming the release it was compared with, the complete required
   `non_regression` gate set in each product cohort with cases and the top-level
   comparison, with `gating:true` and status `pass` (`not_run` fails), and its
   `recipes` to equal the recipes in `release.json`.
4. Repeats the previous-report checks of upload and applies the
   [selected report checks](release-evidence.md#upload-and-signing) and the
   [gate](release-evidence.md#gate). Opted-in runs select their observation
   inputs from the verified build profile, authenticate the report through its
   manifest line, and apply the
   [detector/consumer matrix](gap-observation-contract.md#consumer-verification-and-trust).
   Only `knowledge_stale` is replayed from delivered observations. Fetch the
   predecessor findings by its signed hash for lineage checks. Write canonical
   JSON and sign it with `cosign sign-blob --bundle`, keyless, like the image
   manifest.
5. Pushes `manifest.json` and `manifest.sigstore.json` to
   `ghcr.io/dntmakers/trachuan-corpus-release`, tagged `<cc>-<rel>` and
   `<cc>-production`.

A first signing also reads the release table from the downloaded dump. It must
hold exactly one row, with one `singleton` column whose value is `t`. From that
row the job takes the projection that released updaters compare with the
manifest after a restore (`country`, `rel`, `schema_version` and the dense,
chunk, lexical and retrieval recipes), as canonical JSON bytes, and requires the
manifest to carry exactly that projection. Every recipe number in the row, the
manifest, `release.json` and the report must be in the
[first-signing spelling](recipe-numbers.md#spelling-at-first-signing); the job
writes no prepared manifest without these bindings. Agreement checks between
artifacts still compare
[numbers by value](recipe-numbers.md#comparing-two-artifacts). Manifest-only
re-signing does not read the dump: it copies recipe and projection bytes from
the verified manifest, so they stay those of the first signing. Manifests first
signed before this check keep their status.

`release_eligible` in the report stays false; the signed corpus manifest is the
release authorization. A failed manifest is never retried by the host;
dispatching `corpus-release.yml` again for the same `rel` signs a new manifest
with a new sequence, which is how a failed activation is retried. Signing an
older `rel` again gives it a new sequence, which is how a corpus rollback is
requested. No MacBook signing key exists.

### Corpus manifest

```json
{
  "kind": "trachuan.corpus-release", "version": 1,
  "repository": "dntmakers/trachuan", "commit": "<workflow commit>",
  "country": "vn", "rel": "20261114_3", "database": "corpus_vn_20261114_3",
  "sequence": 57, "previous": "20261112_2",
  "dump": {"object": "vn/20261114_3/corpus.dump", "sha256": "<64 hex>",
           "size": 1234567890},
  "report": {"sha256": "<64 hex>", "quality_pass": true},
  "build_artifact_sha256": "<64 hex>",
  "schema_version": 8,
  "extensions": {"vector": "<version>", "ltree": "<version>"},
  "recipes": {"dense": {...}, "chunk": {...}, "lexical": {...},
              "retrieval": {...}},
  "heading_evidence": {"projection": 1, "scan_sha256": "<64 hex>",
                       "exclusions_sha256": "<64 hex>"},
  "heading_review": {"projection": 1, "scan_sha256": "<64 hex>",
                     "exclusions_sha256": "<64 hex>", "reviewer": "<role>",
                     "date": "2026-11-16"}
}
```

`sequence` is `github.run_number` of `corpus-release.yml`. `previous` is
`previous_diff.previous.rel`. Manifest readers require both `rel` and `previous`
to begin with a valid Gregorian date in `YYYYMMDD` form, with a four-digit year
from `0001` to `9999`. Either field may end there or take an underscore and a
positive decimal integer with no leading zero. This preserves historical names
already accepted by the host. New signing inputs keep their own naming checks.
The four recipe objects must each be nonempty, and `recipes.dense.query_hash`
must be exactly 64 lowercase hexadecimal digits. The OCI artifact type is
`application/vnd.trachuan.corpus-release.v1`. Publication moves
`<cc>-production` only above the current verified sequence. `extensions` comes
from `release.json`, where `corpus release-row` records the build database's
`pg_extension` names and versions; the host requires exactly the names `vector`
and `ltree` and logs the versions, and the smoke check in
[activation step 3](corpus-release.md#activation-steps) proves the restored data
works with the image's versions. The certificate identity is
`https://github.com/dntmakers/trachuan/.github/workflows/corpus-release.yml@refs/heads/main`.
`heading_review` is present only when `sources/vn-heading-reviews.yaml` has an
entry for the release; signing copies it unchanged. `heading_evidence` is copied
by signing from the build record `build.json`, which the upload directory holds
beside the dump and whose SHA-256 must equal its line in `MANIFEST.sha256`; it
is required on schema 8 manifests and absent below 8. The build input hash
covers `sources/vn-heading-exclusions.yaml` like the corrections
([public document summaries](web-public-documents.md)).

A release with a [decision](release-evidence.md#selected-report) also carries
`evidence: {findings_sha256, identity_sha256, changes_sha256}`.

`schema_version` comes from a verified source before any file or check is
chosen. A first signing and an upload take it from the build record: the report
binds `MANIFEST.sha256`, which must name `build.json`; they check its line, read
it, and use its schema version. A first signing without `build.json` is refused.
`release.json` must state the same version, and a version outside the supported
list is refused. Only then do they choose which files and checks apply, such as
`heading_evidence` from schema 8 and `changes_projection` from schema 9, so no
unsigned file can change the schema of a release. The re-sign path keeps the
verified signed schema and does not read `build.json`.

An explicit
[recovery authorization](corpus-release-recovery.md#explicit-recovery-authorization)
adds the optional `recovery` member. Ship its readers and host behavior before
signing it. Its presence changes activation intent, never the evaluated
predecessor or content identity.
