# Query model distribution

The updater downloads query model files from the existing private releases
bucket before changing services. An image manifest authorizes the bytes and the
query recipe; queryembed still reads local files and never downloads a model at
runtime. This replaces manual provisioning under `/srv/trachuan/models`.

## Signed reference

Image manifest version 2 adds this required field and otherwise retains the
[pull deployment](pull-deployment.md#image-manifest) fields:

```json
"query_model": {
  "bundle_sha256": "<64 lowercase hex>",
  "bundle_size": 12345,
  "query_hash": "<64 lowercase hex>"
}
```

`bundle_sha256` hashes the exact `bundle.json` bytes; `bundle_size` is their
positive integer length. `query_hash` hashes the image's complete query recipe
using `internal/embedding` serialization, including runtime library versions.
Version 1 forbids this field and keeps its legacy model path only during the
bridge rollout below. Unknown versions, fields, duplicate keys and noncanonical
image manifests are refused by both image manifest readers.

The metadata keeps the existing `apps/queryembed/internal/bundle.Manifest`
shape: `model`, `revision`, `resolved_revision`, and ordered
`files: [{path,size,sha256}]`. It is a query-only copy: include
`onnx/model_int8.onnx` and exactly the tokenizer files selected by
`bundle.TokenizerFiles`, including `tokenizer.json`. Preserve their original
order and bytes, so selecting them produces the evaluated weights and tokenizer
hashes. Omit document weights. The query model's existing model/revision rules
remain in force; changing them needs its own evaluated recipe and reader change.

The metadata and files live at `models/<bundle_sha256>/bundle.json` and
`models/<bundle_sha256>/<path>` in the policy's `release_bucket` and
`release_namespace`. Neither a manifest nor metadata may choose a bucket,
endpoint, URL or credential. Validate paths as clean relative POSIX paths with
no empty component, `.`, `..`, backslash, control character or absolute path;
refuse duplicate paths and file/directory prefix collisions. Only the query
weights and tokenizer selection above may appear. Bounds belong to
[host budgets](budgets-host.md#model-distribution).

## Upload and publication

Add
`scripts/query-model-upload.sh <bundle-dir> --recipe <describe.json> --out <descriptor.json>`
and `deploy/github/query_model_upload.py`. They use the corpus uploader's
account-wide lock, AWS CLI profile and receipt checks, and upload only the
selected model files and query metadata. Use the existing
`trachuan-release-upload` identity; the host's bucket read grant already covers
the prefix. No new bucket, secret, public model artifact or GitHub OCI
credential is needed.

The uploader checks every selected local file against its metadata before and
while uploading. For a new prefix, upload files first and `bundle.json` last.
For an existing prefix, reuse it only after downloading and checking every
object's length and SHA-256; otherwise refuse instead of overwriting. Use the
same conditional bounded downloads and multipart receipts as
[corpus signing](corpus-signing.md#signing-workflow). An interrupted prefix may
be completed with the same verified bytes; differing bytes never replace it. All
publications use `If-None-Match: *` for create-only writes, verified against OCI
on 2026-12-06; Oracle does not document this behavior.

The descriptor output has exactly the `query_model` shape above. The uploader
reads the target image's complete query recipe from `--recipe` using the closed
`{"recipe":<recipe>,"sha256":"<hash>"}` output of queryembed's
`--describe-recipe` (below) for the same bundle. It recomputes the hash, takes
`query_hash` from it and checks that recipe's weights, tokenizer and model
identity against the selected metadata. It does not authorize a recipe. Commit
the reviewed descriptor as `deploy/query-model.json`; it contains hashes and
sizes only. `deploy/github/manifest.py.release` reads it from the tagged commit,
and `images.yml` signs it with the other image manifest fields. GitHub never
needs access to model objects. A missing object can delay a deploy; the upload
key alone cannot authorize different bytes.

## Host staging and selection

Add `deploy/host/updater/deploy_model.py` with `ModelStore.prepare(manifest)`,
`ModelStore.describe(image, descriptor)` and `ModelStore.prune(state)`. After
manifest, image and bundle verification, `Updater.verified` enters the
[durable preparing phase](release-contracts.md#preparation-before-installation).
Only after its receipt and journal are synced may `ModelStore.prepare` download,
write staging files or publish a model, and `describe` run its helper. Both
precede target-specific secret reconciliation and installation. Pair callers use
the same barrier before model-dependent preflight. Stream downloads through the
OCI SDK instance principal and checked transfer helper; do not buffer weights in
the updater's 1 GiB cgroup. The linked phase owns resume, safe abort and the
transition to installation.

Preparation reads bounded metadata, requires its signed length and SHA-256,
strictly validates its shape, then streams each required file into a fresh
root-only staging directory beside its final directory. Stop at the first byte
past the advertised length. Require signed metadata file lengths and hashes,
conditional GET response checks and sufficient free space on the boot
filesystem, including the retained models and this staging copy. Refuse a short,
replaced or oversized object, links, special files and insufficient space.

Publish by syncing files and directories, setting directories root-owned 0755
and files root-owned 0644, labeling the tree as shared `container_file_t:s0`
through the root installer, then renaming without replacing an existing
directory to `/srv/trachuan/models/<bundle_sha256>/`. Mount it with `:ro` and no
`:z`/`:Z`; rootless Podman must not try to relabel the root-owned immutable
files. All ancestors are root-owned and not writable by `trachuan`. An existing
directory is reused only after rechecking type, owner, mode and every
length/hash; no mutable `current` symlink is used. Discard a partial download
after failure and leave running services alone. A completed unpublished
directory can be reused on retry. Podman documents that mounts without a relabel
suffix keep existing labels; `:z` and `:Z` request shared/private relabeling
([volume labeling](https://docs.podman.io/en/v5.8.2/markdown/podman-run.1.html)).

Queryembed's implemented
[`--describe-recipe` mode](../../apps/queryembed/internal/app/describe.go) loads
metadata and initializes the pinned ONNX Runtime library before computing
`bundle.QueryRecipe` and printing `{"recipe":<recipe>,"sha256":"<hash>"}`.
[`onnx.LibraryVersion(libraryPath)`](../../apps/queryembed/internal/onnx/environment.go)
calls `initialize` and `Version` without `OpenBytes` or a model session. The
non-ORT stub and injected native interface support this boundary. Host model
store integration remains pending. Description mode creates no tokenizer/model
session, reads no weights, opens no listener and embeds no text. Host
integration must run the attested target image with the prepared model mount and
require the output hash to equal the image manifest's `query_hash`. This checks
recipe/runtime identity without starting a second full embedder. Normal startup
continues to verify actual model bytes.

With `image_v2` selected by [release contracts](release-contracts.md),
`Host.configure` writes a root-owned `/srv/trachuan/host/query-model.json` from
the verified v2 image manifest before rendering units. `render-units.sh`
validates that descriptor and substitutes `@QUERY_MODEL_DIR@` in
`quadlet/trachuan-queryembed.container` with the exact hash directory.
`install.sh` preserves this selection; a bundle cannot overwrite it with its own
file. Before the second model floor, an eligible verified v1 target explicitly
selects the retained legacy mount and removes the v2 selection under the locks;
it never invents a v2 descriptor. Without `image_v2`, no selection file is
written. `Host.confirm` checks the manifest-selected descriptor or legacy path
and the running container mount at bootstrap.

After starting queryembed, require its reported recipe hash to equal the
selected descriptor exactly. A runtime or byte mismatch fails activation under
the existing recovery rule. Each corpus must match the service unless the
[proposed patch rule](embedding-recipe-readers.md#one-registry) admits the
stored pair. A proven Go patch changes the signed descriptor's `query_hash` even
when it reuses the same verified bundle directory. Incompatible changes need
[paired activation](corpus-release-changes.md#recipe-changes). Installing model
files alone never changes the serving recipe.

## Retention, failure and rollout

Models referenced by the active image, retained rollback images or an open
image/pair journal are protected. `Store.prune` and `ModelStore.prune` use the
same keep set. Before each download, remove only unreferenced completed/partial
model directories other than the current target, so failed preparations cannot
accumulate outside the disk cap. Repeat pruning after successful activation or
recovery subject to the
[trust commit boundary](sigstore-trust.md#verification-after-a-trust-commit);
keep no additional model history. Retain the corresponding objects in the bucket
for as long as any supported rollback or recovery needs them. Do not use bucket
lifecycle expiry on the model prefix.

The local model store adds disk use but no continuously running service. The
private bucket keeps model files out of public GHCR layers; putting weights in
every image would repeat large layer transfers and change the established image
boundary. One object per file avoids archive extraction and expansion risks.
Only the target model is downloaded; prior versions remain local for rollback.

The shared [contract registry](release-contracts.md#contract-registry) maps
`image_v2` to both manifest readers, immutable model consumers and the
standalone recipe-description producer. The bridge emits exact v1 and keeps the
legacy mount, without new selection, state or journal fields. Its first
interrupted install must recover the old image without requiring
`--describe-recipe`. Publication reads `image_v2` from the reviewed bundle
descriptor; host preparation and configuration use the installing process's
selected contract, not installed module replacement.

After its floor gate and actual host/process/trust proofs, publish the current
model unchanged, check its running query hash and emit an ordinary same-recipe
v2 baseline. Prove activation and rollback, then raise and confirm a separate
floor to that healthy pair-aware v2 sequence. That sequence supplies the
`pair_v1` producer baseline in the shared mapping. Only then may an incompatible
recipe pair activate or the legacy directory be removed under updater locks. No
eligible retained or recovery manifest may still depend on it. A latched
`image_v2` receipt permits v2 handling but does not turn a v1 manifest into v2.

Rollback selects the retained manifest's descriptor and hash directory through
`Host.configure`, never by replacing bytes in another model's directory. A lost
store may be repopulated from verified objects; lost deploy state still requires
bootstrap. Restoring a model does not waive recipe or release checks.

## Implementation and proof

Change `deploy/github/manifest.py` and its tests,
`.github/workflows/images.yml`, `deploy/host/updater/deploy_verify.py`,
`deploy_run.py`, `deploy_store.py`, `deploy_host.py`, `install.sh`,
`render-units.sh`, the queryembed Quadlet, native initialization in
`apps/queryembed/internal/onnx/environment.go` and `stub.go`, command wiring and
queryembed app/bundle/native tests. Prove description can read the real ONNX
Runtime version before any `OpenBytes` call and creates no model session. Add
model upload, transfer and store tests beside those helpers. Update the release
runbook with the reviewed upload and rollback procedure.

Test exact versioned shapes, canonical bytes, query-only recipe equivalence,
wrong runtime/query hash, missing files, path traversal, duplicate and colliding
paths, symlinked ancestors, bad ownership, short/oversized/replaced objects,
insufficient boot space, retry after interruption, existing-object reuse and
protected pruning. Assert no model download/staging/publication or description
helper precedes the durable preparing journal; interrupt each and apply the
shared pre-install recovery proof. Run the real target image on Linux arm64 with
a prepared model, compare its description with its live recipe, and prove
activation and rollback use different immutable mounts. No host proof is claimed
by this note.

Sources: OCI's
[Object Storage SDK](https://docs.oracle.com/en-us/iaas/tools/python/latest/api/object_storage/client/oci.object_storage.ObjectStorageClient.html)
and
[instance principals](https://docs.oracle.com/en-us/iaas/Content/Identity/Tasks/callingservicesfrominstances.htm);
AWS CLI
[conditional GetObject](https://docs.aws.amazon.com/cli/latest/reference/s3api/get-object.html)
and
[multipart upload](https://docs.aws.amazon.com/cli/latest/reference/s3api/complete-multipart-upload.html).
