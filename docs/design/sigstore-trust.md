# Sigstore trust distribution

Verification uses an authenticated local `trusted_root.json`; a deployment or
MacBook upload never refreshes TUF as a side effect. Signing still contacts the
Sigstore services. This separates service-key rotation from routine artifact
verification and removes TUF availability from the host's five-minute loop.

Cosign v3.1.4's
[`SetTrustedMaterial`](https://github.com/sigstore/cosign/blob/v3.1.4/cmd/cosign/cli/verify/common.go)
loads an explicit `--trusted-root` path and returns before its TUF fallback. The
same version's
[verification flags](https://github.com/sigstore/cosign/blob/v3.1.4/cmd/cosign/cli/options/verify.go)
say `--offline` alone can still fetch service keys. Use current Sigstore bundles
with included transparency evidence, retain certificate/SCT/log checks and pass
`--trusted-root` on every verification call. Never use an insecure-ignore flag,
accept an unknown key or fall back to live TUF after a local-root failure.

## Host root

Add the authenticated public-good root snapshot at
`deploy/host/sigstore/trusted_root.json` and the following policy entry. A
target requesting [`sigstore_root_v1`](release-contracts.md#contract-registry)
requires both; the shared selector enforces its reader/producer floor:

```json
"sigstore_root": {"sha256":"<64 lowercase hex>"}
```

The existing `sigstore_trust_root: "cosign-v3.1.4"` continues to pin the Cosign
version. Do not overload that field with root bytes or a path. The snapshot uses
Sigstore's `application/vnd.dev.sigstore.trustedroot+json;version=0.1` format;
its exact bytes match `sigstore_root.sha256`. Unknown policy fields, duplicate
JSON keys, malformed root JSON, unsupported media type, empty trust material or
an incorrect hash fail closed. Root and policy sizes are bounded by
[host budgets](budgets-host.md#sigstore-trust).

For such a target, `deploy_bundle.contents` requires and checks this file before
installation. `install.sh` publishes it as root 0644 at
`/etc/trachuan/sigstore/roots/<sha256>.json`, under root-owned 0755 directories,
with no symlink ancestors or writable-by-other entries. It syncs a fresh file
before installing the policy that proposes it. Existing hash files must already
match; never overwrite them with different bytes. Installation and rollback
stage snapshots and policy only; neither changes committed trust. A candidate's
root never verifies the artifact that introduces it.

An eligible retained bridge may predate the policy entry. With a latched
`sigstore_root_v1` receipt, its absent root proposal means keep the committed
root, or the pinned baseline root during precommit recovery. It never selects
legacy live trust or clears persisted root fields. Verify that bridge under the
selected root and preserve the root file through installation. An explicitly
enabling target missing the descriptor/file is invalid; a missing committed or
journal root always stops. This is the only legacy-input exception.

After that gate, store the committed root hash as
`state.json.verification_root`, exactly 64 lowercase hex. Every new image
journal pins the baseline hash in `journal.verification_root` before
installation. Retain and sync that hash file before journaling it; pruning
protects the committed root and every root an open journal references, including
`stopped` recovery. A missing, changed or unsafe root fails closed without using
a different root or live TUF.

Add `deploy_trust.py.Trust.for_run(state)` after state is loaded in
`Updater.locked`, before creating the signature verifiers. Policy parsing still
validates the proposed root descriptor, but installed policy is not the commit
record. With an uncommitted image journal, verification and recovery use the
journal's pinned baseline root even if installation changed policy on disk. With
no open journal or an atomic committed journal, use only
`state.verification_root`. Check hash, format, ownership and path safety and
stage immutable private bytes for the verification lifetime defined
[below](#verification-after-a-trust-commit).

`State.activate` saves the selected bundle's proposed root with active image,
serving association, journal outcome and the effective
[release floor](release-floor.md) in one atomic write. That rule derives the
trust-cutover floor from the signed manifest; no policy needs to predict its own
workflow run number. Pairs require the proposed root to equal committed trust
and preserve their stored floor; ship trust rotation separately.
`State.commit_pair` writes that same root with its other active state. Bootstrap
seeds the verified installed root with its initial image and association in one
state write. Recovery before commit restores the baseline root; after the
activation cutover, the baseline root is never a fallback, even if the old hash
file or journal remains. A crash between policy installation and state commit
therefore recovers with old trust; a crash after commit obeys new trust and its
revocation floor.

Add one `trust_flags` helper in `deploy_verify.py` for `verify_blob`,
`Verifier.attestation`, corpus and frameworks verification. It always appends
`--trusted-root <checked-copy>` and requires current bundle format. The registry
may still be used to fetch image attestation bundles; only trust acquisition and
transparency-proof validation are offline. Legacy attestations without included
proofs fail. Prove the pinned GitHub referrer bundles with the actual Cosign
before rollout; do not silently drop the option when a registry format differs.

The committed installed root verifies a candidate release and its images before
its bundle/root can be staged. A retained bundle and its proposed root are
verified under committed trust before rollback; only the successful atomic
rollback commit changes trust. Before accepting new-key artifacts, enforce the
[overlap floor](#rotation-and-failure) so every eligible rollback root contains
the next key. Keep roots referenced by active, retained or journal-protected
bundles; root pruning uses `Store.prune`'s keep set.

## Verification after a trust commit

Every verification after a trust commit uses the committed root. A run ends
immediately after a trust-changing atomic commit, before corpus, frameworks or
any further verification step. Only fixed result publication and handle cleanup
may follow; defer pruning, post-commit probes and any artifact loads to the next
run. No cached verifier, root copy or previous verification result crosses this
boundary.

`Activator.activate`, recovery and bootstrap report whether committed trust
changed. Bootstrap enables its timer before the atomic state write, while the
existing deploy lock prevents a concurrent run from entering. `Updater.locked`
handles the outcome before continuing its phase loop or calling housekeeping;
`Updater.run` also suppresses phase cleanup in its `finally` block for that
outcome and defers it to the next invocation. The next timer invocation reads
committed state and constructs fresh verifiers; it re-verifies retained or
pending artifacts under that root. Same-root operations follow the normal flow.
MacBook verification loads the managed root for each invocation; an explicit
trust-refresh command returns after publishing the root and supplies no cached
verification result.

The proof queues otherwise-valid law and frameworks artifacts signed by the key
a trust-changing image commit removes. Assert the would-be remaining phases do
not run, and any attempted verification past the commit uses the new root and
refuses those artifacts. The next timer run must also refuse them. Cover forward
activation, rollback, recovery and bootstrap, including a previously cached
successful verification with the removed key.

## MacBook and signing runner

Reuse the checked managed root and private cache owned by
[the shared Go verifier](signed-release-inputs.md#trust-and-verification). Do
not add another uploader cache or trust files under a checkout. Add:

```sh
corpus release-input verify <cc> <rel> --manifest <file> --bundle <file>
corpus release-input verify frameworks <rel> --manifest <file> --bundle <file>
corpus release-input trust-refresh
```

`verify` reads bounded manifest/bundle buffers once, invokes
`internal/releaseverify.Verify` with the explicit kind and identity, and writes
only the returned exact verified manifest bytes to stdout. It neither fetches a
dump nor refreshes trust. Use the existing executable checksum, private staging,
managed-root ownership/ACL and symlink checks. Its exit status alone is not a
manifest: the Python caller parses stdout, checks the expected hash and refuses
output that differs from the bytes it supplied. Refuse a missing, malformed or
unusable managed root with a message naming `trust-refresh`.

`trust-refresh` calls `releaseverify.Refresh` with its existing fixed mirror,
private cache, lock and atomic replacement. It is the explicit online rotation
operation. `release-input fetch` retains its documented online refresh behavior;
offline verification, upload and re-sign checks do not invoke it. This does not
change the trust model of existing offline review, snapshot or export commands.

Inject a verifier callable through `corpus_registry.signed_artifact` and its
production/predecessor callers. `corpus_upload.upload`, frameworks upload and
MacBook `resign-check` pass a local adapter that invokes the installed trusted
`corpus` binary at an absolute `CORPUS_BIN` path outside worktrees, installed
from a trusted `main` commit as the existing verifier setup requires. The
adapter refuses a symlink, a non-executable/non-regular file or a checkout
ancestor, and never resolves this binary through the caller's working directory
or `PATH`. `CORPUS_BIN` is an explicit local trust choice; input manifests
cannot supply it. Do not select verification mode from `CI`, OS name or caller
TUF variables.

Signing workflows instead pass `signing.verify` an explicit root from the
reviewed commit's `deploy/host/sigstore/trusted_root.json`. They verify its hash
against that commit's policy before using it. `signing.sign` calls this same
pinned verifier after signing. Extend image/rollback and both corpus workflows,
including previous/current artifact reads, so no verifier in the shared release
helpers accidentally takes the live TUF branch. This adds public trust bytes to
the existing signed host bundle, not OCI credentials to GitHub.

## Rotation and failure

An authorized maintainer generates a candidate with checksum-pinned Cosign:

```sh
cosign trusted-root create --with-default-services --out <staged-root>
```

Use a clean private TUF cache and the fixed public-good mirror, as the Go
refresh path does. TUF authenticates the fetched service keys; HTTPS alone and a
hash copied from the same unauthenticated download do not authorize them. Commit
the resulting root and policy hash through the normal reviewed PR and
exact-commit CI. Record the root hash and upstream key-validity change in the
PR; trust roots are public data, not credentials.

Normal rotation has three stages:

1. While the old keys remain usable, publish an ordinary image release with an
   overlapping authenticated root containing the next keys and required
   historical keys. The computed trust-cutover floor is this image's signed
   sequence, so root and overlap floor commit together with no intermediate
   acceptance window. Verify candidate and active/retained artifacts; test
   rotation with two synthetic roots, plus an upstream next-key signed fixture
   when published. Never add test keys to production trust.
2. Confirm the committed root and `deploy_release_floor >= overlap_sequence`
   before accepting any artifact that depends on the next key. Inspect every
   still-valid retained/rollback target's root and require the next service
   identifiers and public keys; refuse a rollback or candidate root that would
   discard them. Run explicit MacBook `trust-refresh` and verify the first
   new-key artifact through host, CI and Go. Sigstore controls its rollout; if a
   key arrives before this gate completes, fail closed and finish trust
   preparation through an old-trusted path.
3. Remove an obsolete key in an ordinary image release. Its computed
   trust-cutover floor rises to that release's signed sequence in the same
   atomic commit, excluding every older bundle that could reinstall the old
   root. Sign it with a key the installed overlap root trusts and test every
   remaining allowed artifact against the reduced root. A failure before commit
   restores the overlap bundle; the revocation cutover has not completed.

Ordinary key/certificate expiry is evaluated at the authenticated signing time
from the bundle, not by rejecting all old signatures at today's wall clock. Do
not delete historical keys just because their signing validity ended. The
Sigstore
[trusted-root format](https://github.com/sigstore/protobuf-specs/blob/main/protos/sigstore_trustroot.proto)
records validity intervals, and Cosign owns their cryptographic interpretation.
No local root-age cutoff or automatic network refresh is introduced.

A new unknown signing key fails verification and leaves services as they were;
rotate trust through an old-trusted release before requiring the new key. If no
old-trusted signing path remains or a key is compromised, stop automatic
activation and follow owner break-glass bootstrap with an independently
TUF-authenticated root and the last known release floor. Never install trust
from the failed artifact or disable verification to make progress. A rollback
cannot cross a revocation floor. Restoring an older root for an ordinary failed
release is allowed only when its bundle passes current policy and that floor.

## Implementation and proof

Change `deploy_verify.py`, `deploy_bundle.py`, `deploy_store.py`,
`deploy_run.py`, `deploy_state.py`, `deploy_activate.py`, `install.sh` and the
bootstrap/recovery paths; add `deploy_trust.py`. Change
`deploy/host/deploy-policy.json` and the byte-identical embedded policy in
`internal/releaseverify/`. Update both policy parsers and their shared fixtures
in the same slice. Change `deploy/github/signing.py`, registry callers and
MacBook upload/re-sign entry points; add the three CLI operations in
`apps/corpus/internal/cli/release_input.go`. Update the release and host
runbooks with setup, normal rotation and break-glass instructions.

Advertise `sigstore_root_v1` in the
[shared mapping](release-contracts.md#authenticated-advertisement). Its baseline
covers both policy readers, dormant host/root/journal writers, every signing and
verification caller, and the trust-changing run exit. The bridge accepts the
formats but emits exact old output and keeps legacy trust behavior; it neither
seeds fields nor requires a local snapshot. CI uses the reviewed descriptor's
selection; host verification and all ordinary/corpus/bootstrap paths use the
shared durable selection.

Only after its confirmed floor and actual trust proof may the enabling release
retain an independently TUF-authenticated snapshot of current trust and pin it
in the first new-format journal before installing proposed trust. This one-time
acquisition is not a fallback after local-root failure. Required missing roots
fail. Every eligible recovery target must honor the fields and
[trust commit boundary](#verification-after-a-trust-commit), including the
legacy bridge case above. Root installation alone never enables this contract.

Test actual Cosign with synthetic current bundles and two roots, no verification
network access, wrong/missing/root-hash mismatch, unsafe root paths, unsupported
or legacy bundles, missing inclusion proof, wrong signer/issuer/ref/SHA,
attestation subject mismatch, in-flight install and interruption during root or
policy publication. Kill after a reduced root is installed but before activation
commit, then recover the old-signed baseline offline with the journal root. Kill
after the atomic commit and require old-root rejection with the new floor. Check
computed floors use the signed image sequence without changing bundle bytes,
remain unchanged before commit, and add no cutover floor for an unchanged root;
pairs refuse root rotation. Test old/overlap/new rotation, a pre-overlap
rollback refused after the overlap floor, every allowed rollback root retaining
the next key, retained artifact checks, removal floors and local caller
TUF/Sigstore overrides. Add an invocation audit asserting every release
verification has `--trusted-root` and no skip flags. No live root bytes, tests
or host proof are produced by this design draft.
