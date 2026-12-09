# Batch response enabling

Proposed. This note owns the switch of the MacBook workshop to batch response
format 2: the signed enabling authorization, its retained copies, the gate row,
the one command that records it, the check on the binary that runs it, and why
no host floor applies. [Batch response guard](batch-response-guard.md) owns the
guarded tables, store roots and markers, the invocation guard, threats and
rollout; [replay slices](ocr-check-replay-slices.md) own the implementation
order. [Batch submissions](batch-submissions.md#response-captures) owns the
format, its readers and classification rebuild;
[OCR replay](ocr-check-replay.md#contract-rollout) owns the OCR rollout steps
and interruption proofs.

In short: a signed image release whose host bundle enables `batch_response_v2`
authorizes the switch; only a clean build of that release's commit records the
gate and its markers; once any marker exists, no guarded command runs without
the gate; `corpus` reads no host floor, because no host process reads this data.

## A workshop contract

The workshop database, the classification intent store and the OCR capture root
live on the MacBook. Only the `pipeline` role writes the workshop, and it may
not connect to the host ([database roles](system.md#database-roles)). No host
image, updater phase or corpus artifact reads a batch envelope, an attempt row
or the gate. `batch_response_v2` is therefore a workshop contract: the
[host contract registry](release-contracts.md#contract-registry), host receipts
and the [release floor](release-floor.md) neither select nor fence it. Three
fences replace them: a signed authorization proves the switch was reviewed and
released, a check on the recording binary binds the switch to that release, and
a database guard refuses every later write from code that does not select the
contract.

## Signed enabling authorization

The gate is created or restored only from a verified signed image release whose
host bundle enables `batch_response_v2` in
`deploy/host/workshop-contracts.json`. The descriptor reuses the shape, words
and parser rules of the
[host descriptor](release-contracts.md#authenticated-advertisement) with its own
registry, whose only name is `batch_response_v2`:

```json
{
  "version": 1,
  "baselines": {
    "batch_response_v2": { "reader_floor": 101, "producer_floor": 101 }
  },
  "enable": ["batch_response_v2"]
}
```

The numbers illustrate the shape. Both floors are the image sequence of the
first release whose `corpus` contains every reader the response contract lists,
the version-2 writers and the
[guard opener](batch-response-guard.md#mutation-guard-scope): the bridge. For
this name they must be equal. A local binary carries no image sequence and the
guard checks only the setting, so a producer floor above the reader floor could
not fence the binaries between them. Require exactly these fields, positive
integers and a sorted, unique `enable` that names only baseline entries. Bound
the file to 16 KiB before decoding; refuse duplicate keys, unknown names and
unknown fields. A missing file enables nothing. Once a signed release enables
the name, every later descriptor keeps the entry with the same baselines; the
contract has no disable. The enabling commit adds a test that fails when the
file or that exact entry is missing.

This adds no signer, workflow, artifact kind or policy key. The `images.yml`
release job already archives `deploy/host` into `host-bundle.tar.gz` and signs a
manifest that binds its size and SHA-256
([release workflow](pull-deployment.md#release-workflow)); the host's
`deploy_bundle.contents` accepts any regular file under `deploy/host`, and no
host code reads this one. The signer is GitHub Actions OIDC for `images.yml` on
a protected `v*` tag, keyless through Sigstore. The trust root is the managed
`trusted_root.json` and the deploy policy embedded in `corpus`
([trust and verification](signed-release-inputs.md#trust-and-verification)).
`deploy-policy.json`, its embedded copy and both policy parsers keep their keys:
the Go parser already validates `release_identity` and `release_repository` and
now also returns them.

The authorization is the release's three published files, `manifest.json`,
`manifest.sigstore.json` and `host-bundle.tar.gz`. Its identity is the SHA-256
of the exact `manifest.json` bytes.
`corpus release-input fetch image <vX.Y.Z> --out <dir>` fetches any image
release, enabling or not, and refuses `--local-dump`. Like the other fetch kinds
it first refreshes the managed root online through TUF, then resolves the tag
once in `release_repository`, fetches by digest, requires artifact type
`application/vnd.trachuan.release.v1` with exactly those three layer titles and
the host's layer size limits, runs steps 1 to 4 below and publishes with the
[fetch staging rules](signed-release-inputs.md#prepare-a-release-directory).

The record command runs steps 1 to 5 offline against the managed root:

1. Parse the manifest with the host's
   [image manifest](pull-deployment.md#image-manifest) rules for versions 1 and
   2: canonical bytes, exact keys, kind `trachuan.image-release`, target
   `production`, a `refs/tags/v<major>.<minor>.<patch>` ref, `release` equal to
   that tag and, when fetching, to the requested tag, a 40-hex commit, a
   positive sequence and a policy repository.
2. Run Cosign `verify-blob` with `--trusted-root`, the policy's
   `release_identity` for that repository, its issuer, the repository,
   `--certificate-github-workflow-ref <ref>` and
   `--certificate-github-workflow-sha <commit>`, the flags the host passes for
   release manifests.
3. Require the bundle's size and SHA-256 to equal `host_bundle`.
4. Read `deploy/host/workshop-contracts.json` from the gzip tar under the host
   bundle rules: entries only under `deploy/host`, no absolute or `..` paths, no
   duplicates, only directories and regular files, at most 8192 entries and 64
   MiB expanded. A missing file is not an error here.
5. Parse the descriptor; require `batch_response_v2` in `enable`, equal floors
   and floors below the manifest's sequence.

Each failure refuses before any write: `authorization_unverified` for a parse,
Cosign, hash or archive failure, including a manifest sequence or descriptor
floor outside the gate's `bigint` range; `authorization_not_enabling` for a
missing descriptor or an absent name; `authorization_order` for unequal floors
or floors not below the sequence; `authorization_conflict` for a baseline that
differs from a retained authorization's. A gate row or store marker that
disagrees is `gate_conflict`, defined below.

A verified authorization proves only that the release is signed and carries the
descriptor. It does not show that the host would accept the bundle; the host
checks required files, placeholders, upstream agreement and the release floor
when it deploys.

## Retained authorizations

The record command keeps each verified authorization at
`~/Library/Application Support/trachuan/workshop-contracts/batch_response_v2/<manifest-sha256>/`,
outside every workshop store and checkpoint. Apply the managed verifier
directory's checks: account ownership, directories 0700, files 0600, no ACL for
other accounts, no symlinks. A new directory is staged privately and renamed
into place without replacement. An existing directory with that name must hold
exactly the three files, pass those checks and equal the verified bytes; then
retention succeeds unchanged, otherwise it refuses `retention_failed`. Never
prune or replace a retained authorization. Before trusting a sibling directory's
baselines, run steps 1 to 5 on it; a sibling that fails refuses
`authorization_unverified`. Each copy takes at most 19 MiB, the sum of the layer
limits.

The directory is per OS account, not per workshop, and survives a checkpoint
restore, which touches only the database and artifacts. It does not survive a
lost or rebuilt MacBook account; every later release keeps the entry, so the
current production release on GHCR is then a second source.

## Gate record

`batch_response_contract` holds at most one row, every column `NOT NULL`:
`singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton)`;
`format_version integer CHECK (format_version = 2)`;
`reader_baseline_sequence bigint CHECK (reader_baseline_sequence > 0)`;
`enabling_release_sequence bigint CHECK (enabling_release_sequence > reader_baseline_sequence)`;
`enabling_commit text CHECK (enabling_commit ~ '^[0-9a-f]{40}$')`;
`enabling_authorization_sha256 text CHECK (enabling_authorization_sha256 ~ '^[0-9a-f]{64}$')`;
`recorded_at timestamptz`. The bridge migration creates it empty. This tuple
replaces `confirmed_floor_sequence` (see [host floor](#host-floor)); its
triggers are in the [guard](batch-response-guard.md#mutation-guard-scope).

An existing row is compatible with a verified authorization when its
`format_version` is 2 and its `reader_baseline_sequence` equals the
authorization's floor, and, if `enabling_authorization_sha256` equals the
authorization's hash, its sequence and commit equal the manifest's too. Any
other row is `gate_conflict`. A compatible row is never changed, so a newer
release can restore retained copies and markers but cannot move the baseline:
every retained authorization, marker and the row carry one baseline, and nothing
else is writable.

`corpus batch-contract record --authorization <dir>` is the only writer of the
row and the [store markers](batch-response-guard.md#store-roots-and-markers),
for first enabling, for restoring a gate after database loss or a pre-gate
checkpoint, and for repairing a missing marker. It needs `CORPUS_DATABASE_URL`
and the store-root variables, creates a missing store root with that store's own
creation rules, and uses one direct database connection, never a pool, for every
statement. In order, it:

1. verifies the authorization, steps 1 to 5;
2. checks its own build ([operator binary check](#operator-binary-check));
3. checks the [guard catalog](batch-response-guard.md#invocation-guard);
4. reads the gate and markers and refuses `gate_conflict` for an incompatible
   row or a marker naming another baseline, and `marker_invalid` for an unsafe
   or malformed marker;
5. takes, without waiting, the exclusive invocation lock and the OCR root's
   `check.lock` when that file exists, which every OCR check, old or new, holds
   for its whole run; it never creates that file;
6. publishes the retained copy, then each missing marker;
7. in one transaction takes
   `LOCK TABLE batch_response_contract IN EXCLUSIVE MODE` under a lock timeout
   and checks again: a compatible row succeeds unchanged, any other row refuses
   `gate_conflict`, and with no row it sets the contract setting and inserts one
   from the presented authorization.

The command makes no provider call and reads no capture. Its other refusals are
`binary_identity`, `guard_missing`, `workshop_busy` (a held lock or the lock
timeout) and `retention_failed`. A crash before step 6 leaves nothing. A crash
inside or after step 6 but before commit leaves markers without a gate: every
guarded command then refuses until a rerun completes. After commit a rerun
changes nothing.

## Operator binary check

The proof comes from the recording binary itself, bound to the signed release by
commit. No host channel is involved. Read `runtime/debug.ReadBuildInfo` and
require: build information present; main module `danny.vn/trachuan` and package
`danny.vn/trachuan/apps/corpus/cmd/corpus`; `vcs` `git`; `vcs.revision` equal to
the authorization manifest's `commit`; `vcs.modified` `false`. Go stamps version
control information only into builds made inside the repository
([`-buildvcs`](https://pkg.go.dev/cmd/go#hdr-Build_flags)); a `go run` binary
carried none when checked with go1.27.4 on 2026-12-09, so it is refused. Build
in a clean worktree detached at the release commit with
`go build -buildvcs=true -o <absolute path outside the worktree> ./apps/corpus/cmd/corpus`;
an output inside the worktree is an untracked file that marks the next build
modified. `go version -m <path>` prints the stamped values.

To restore a gate offline, build at the commit of the retained authorization's
manifest; the local repository and Go module cache suffice. Online, fetch the
current production release and build at its commit. A binary at any other commit
is refused, so a newer worker binary never records with an older authorization.

This is enough because the threat is an honest but stale or unreviewed binary.
Code running as the operator can already rewrite the workshop directly, and
nothing on the MacBook is a stronger root than that account; build information
is self-reported and does not resist it. A clean build of a signed release
commit runs reviewed code that passed CI. The recording process cannot inspect
other binaries: step 5 excludes every running guarded command and every OCR
check, and the guard refuses later writes. Ordinary invocations check no
identity.

`corpus recover`, `corpus submissions --rebuild` and OCR replay are subcommands
of the same binary. Checkpoints use PostgreSQL 18 `pg_dump` and `pg_restore`,
which place triggers in the post-data section
([pg_dump](https://www.postgresql.org/docs/18/app-pgdump.html)): a restore loads
rows before the guard exists and brings back the gate row and enabled triggers.

Rejected: CI-built signed `corpus` binaries would add an artifact kind and an
install path, yet still could not stop another binary from running. Checking git
ancestry would need a repository at run time.

## Host floor

`corpus` reads no host release floor for this contract. The floor bounds which
host images may run; no host image reads or writes workshop batch evidence, so
its value cannot make a workshop write safer, and a rolled-back host cannot
change workshop evidence. The gate drops `confirmed_floor_sequence` and the
record command makes no floor read.

One authenticated channel exists today. The host's minutely metrics timer
publishes `deploy_release_floor` from `result.json` to OCI Monitoring namespace
`trachuan_host` through the instance principal; `deploy/oci/iam.tf` lets only
dynamic group `trachuan-host` `use metrics` in that namespace
([Monitoring policy reference](https://docs.oracle.com/en-us/iaas/Content/Identity/Reference/monitoringpolicyreference.htm)),
and `install.sh` blocks the `trachuan` user and its containers from the instance
metadata service. Release runbooks already read it from the MacBook before a
floor-dependent step ([frameworks release](../runbooks/frameworks-release.md)).
It is a monitoring datapoint, not a signed statement: it lags the result by up
to a minute and any tenancy administrator may post one. A host-signed floor
statement would need a host signing identity, which does not exist.

Rejected: reading that metric through the OCI API from `corpus` would add OCI
credentials to a MacBook command for no safety gain, and a host attestation
would need the missing signing identity.

## Left out

Disabling or rolling back the contract; protection against hostile local code,
the table owner or a superuser; inspection of binaries other than the recording
one; any host floor read; signed `corpus` binaries; re-verifying the
authorization on ordinary runs; OpenAI evidence formats; pruning retained
authorizations or markers.

## Decisions

1. No host floor applies to this contract or to the replay rollout: no host
   process reads workshop batch data, so the floor fences nothing it writes
   ([host floor](#host-floor)).
2. The authorization travels in the signed `deploy/host/workshop-contracts.json`
   rather than a host registry row, which would make the host latch and
   floor-check a contract it never reads
   ([signed enabling authorization](#signed-enabling-authorization)).
3. Self-reported build information bound to the signed commit proves the
   recording binary; signed `corpus` binaries could not stop another binary from
   running ([operator binary check](#operator-binary-check)).
