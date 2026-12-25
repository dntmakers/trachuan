# Embedding runtime upgrades

A proven language patch can ship as an ordinary image deploy with both corpora,
vectors and evaluations unchanged. The owner approved this rule on 2026-12-25 in
[ADR 0009](../adr/0009-dense-embedding-recipe.md#history),
[ADR 0010](../adr/0010-retrieval-evaluation-for-agents.md#history) and
[ADR 0011](../adr/0011-embedder-services.md#history). It is not implemented yet:
until its readers ship and a pair is admitted, exact matching and the existing
rebuild rules apply. This note records no admission or rollout.

## Identity

Keep `language` in the [recipe hash](embedder.md#recipe-report). Each report
identifies its producer. The [registry](embedding-recipe-files.md#registry)
selects two complete pairs independently. `service_pair` binds the deployed
image and its live query service. `writer_pair` binds new builds, evaluation,
calibration, upload and signing. A service patch never advances the writer.

A stored pair is compatible if it equals the image's service pair or both belong
to one approved class in that image's registry. Use both hashes even when the
query hash alone is unchanged. This same rule defines dense equality for
[MRR comparisons](evaluation-mrr-tolerance.md#when-the-tolerance-applies)
between reports. Keep all recorded hashes, request checks, cache keys, signed
bytes and artifact identities exact. The
[reader inventory](embedding-recipe-readers.md) owns validation and failure
handling.

| Pair under review | Document       | Query     |
| ----------------- | -------------- | --------- |
| Reference         | Python 3.14.10 | Go 1.27.3 |
| Candidate         | Python 3.14.11 | Go 1.27.5 |

Keep both exact pairs readable. Neither intermediate combination is authorized.
Registry membership is the only list of readable pairs; no code hard-codes a
second pair. Preserve every recipe needed by a signed or retained release,
image, proof or build record. Never rewrite historical reports.

Each class permits only patch numbers to vary within the same language and
major/minor line per side. Compare every other field and all loaded model,
tokenizer, config and native library bytes within each platform. Hold inference
code, build options, dependencies, thread settings and input construction fixed.
Prove every new member directly against its class reference. Never infer a pair
from separately accepted halves or a chain of adjacent upgrades.

### Alternatives rejected

- Excluding `language` from a compatibility hash admits unmeasured patches by
  default. An allowlist to prevent that would still require the same review.
- Matching only the query ignores document producer changes. A Python patch
  needs the same evidence even with an unchanged query service.
- A hand-kept Go pin for queryembed outside the registry can drift from the
  reviewed pair and leaves an outdated runtime in the production image.
  [Builds](embedding-runtime-builds.md#toolchain-selection) follow
  `service_pair` instead.

## Proof before admission

Use the
[public fixture and proof files](embedding-recipe-files.md#public-fixture).
Author public Vietnamese and English text from scratch. Cover composed and
combining accents, unaccented text, punctuation, numbers, whitespace, short
inputs, both caps and one token above each. Exercise one query per request and
the same document alone and padded in a mixed-length batch.

After HTTP decoding, require the same ordered indices, unpadded token counts
including special tokens, decisions and byte-identical little-endian float32
vectors, including signed zero. Reject incorrect dimensions, invalid norms and
nonfinite values first. Check `/v1/tokenize` against `/v1/embed`. Include a
mixed document batch with an over-cap input after a valid input. Compare every
token count and the whole request's status, error code, offending count and
index. Reject partial vectors. Repeat from cold starts. Never round, apply
cosine tolerance or retry until success. Compare within each platform.
[PyTorch's reproducibility notes](https://docs.pytorch.org/docs/2.15/notes/randomness.html)
explain why platform matters.

Compare each side's exact recipe digest to the class reference. An unchanged
side has the same producer identity and requires no public or private replay.
For each changed side run every applicable platform and private check below,
even when library versions look unchanged. Both sides change for this candidate.

1. Freeze historical outputs with verified provenance before testing a new
   member. Install measurement toolchains side by side. Use isolated build
   environments with identical inference source. Select each exact version per
   process with [GOTOOLCHAIN](https://go.dev/doc/toolchain) and the
   [interpreter path rule](embedding-runtime-builds.md#writer-script), with
   frozen dependencies and the
   [shared module minimum](embedding-runtime-builds.md#toolchain-selection).
   Never lower a project pin, replace installed tools or derive expected results
   from the candidate. Verify loaded versions from service reports.
2. Replay the real bundle on `darwin-arm64` for MPS FP16 documents and CPU INT8
   queries. On native `linux-arm64`, build both production images from
   `deploy/images/queryembed.Containerfile` at their respective revisions and
   replay the same public queries. This candidate requires Go 1.27.3 versus Go
   1.27.5. An ARM64
   [Podman machine](https://docs.podman.io/en/latest/markdown/podman-machine.1.html)
   on Apple silicon qualifies. Verify guest and image architecture and native
   execution. No emulation or CPU document fallback.
3. CI checks the required proofs (three for this candidate) against the frozen
   reference and the reviewed fixture. Run Linux native bindings in `queryembed`
   with the tiny model's own public cases. CI checks real-model outputs as data.
   It has neither production weights nor MPS. The primary reruns the actual
   services before a pair is admitted. Extend a fixture only after freezing the
   new reference results separately.
4. Privately inventory signed active and retained law and frameworks releases.
   This candidate requires a full Python 3.14.11 MPS replay against the signed
   law release's document vectors in addition to the frameworks replay. Use
   verified artifacts to reproduce every exact input. Replay both runtimes
   uncached, matching `stage/embed/rows.go:buildCached` per document. Pack
   ordinally, at most 16 inputs per request and 1 MiB of encoded JSON, with
   `requestSize` accounting for the envelope. Preserve oversize gaps, tokenize
   before filtering over-cap rows and embed survivors in order. Compare both
   passes and stored output by release, document, ordinal and input digest.
   Check counts and bytes for every occurrence and decisions for all gaps.
   Reject missing or extra rows in either direction and conflicting duplicates.
   Stream by batch. Equality on common inputs alone is insufficient.
5. On the MacBook replay both query services on one frozen private set covering
   both corpora's evaluation, calibration and effective retrieval inputs,
   licensed examples and edge cases. Never collect user queries. Keep private
   inputs, inventories and results in `FRAMEWORKS_WORK_DIR` under
   [frameworks access](frameworks-access.md#licensed-material-and-where-it-may-be).
   Produce a private receipt containing only counts, runtime versions and file
   hashes for the compared artifacts, builds and outputs. Include coverage,
   omission and mismatch counts. Copy only that receipt to the gitignored review
   bundle for reviewers. Delete the copy after review. No text, questions or
   per-input identifiers in the receipt. No private evidence in Git, CI or PR
   text.

Every admission costs one complete comparison without a second production
service, replacement dump or persistent duplicate index. Finite query samples
cannot establish identity on every future input. Any missing evidence, unstable
result or difference blocks admission.

## Release order

1. **Before A**, ship and confirm the ordinary image
   [preflight gate](embedding-recipe-readers.md#image-preflight-and-rollback) in
   a separate bridge with the reference service and writer and the
   [bridge registry](embedding-recipe-files.md#bridge-registry). Keep the
   existing verified query image and model. Check
   [active bindings](pull-deployment-bootstrap.md#active-corpus-bindings).
   Matching hosts need no bootstrap or deploy mode change. Before pushing the
   bridge tag, the operator
   [checks](../runbooks/rollback.md#before-the-embedding-bridge) that the host's
   active image manifest digest is in the bridge bundle's
   [rollback pairs](embedding-rollback-pairs.md) and that no other image tag is
   in flight. Without that entry an interrupted bridge deploy leaves Caddy down
   until a fix-forward release. A later rollback to a listed target reopens this
   step. Confirm the installed updater can read a target registry and test
   interruption, legacy recovery and rollback. The updater installing A must
   already enforce the gate. A bundled copy installed during A cannot do that
   job.
2. Freeze fresh signing and drain pending activations. Verify the proof
   inventory against signed active and retained releases and their frozen build
   contracts. Stop on drift. After proof and review of the exact pairs, ship
   ordinary image A with `corpus_release: null`, the candidate `service_pair`
   and the reference `writer_pair`. Check every active pointer before stopping
   any service. Smoke both kinds with the live service, even if frameworks
   serving is disabled. Confirm live hash, image digests and unchanged pointers.
   Prove interruption and authorized rollback to the bridge with the original
   releases. Keep the floor and trust root unchanged. Unfreeze the reference
   writer only. The [writer script](embedding-runtime-builds.md#writer-script)
   selects its exact runtimes until the writer advances. Never publish a
   candidate trial as a reference build.
3. **A completes a service-only patch.** While the writer remains on the
   reference, retain the eligible pre-A bridge, model and releases. To advance
   the writer, first ship ordinary image B with A's two selections and raise the
   [release floor](release-floor.md#contract-rollout) to A's sequence. Confirm
   the stored floor and all eligible readers, including recovery. Test rollback
   to A. Pre-A targets are now ineligible. Never lower the floor.
4. Only after that confirmation may a later reviewed registry revision set
   `writer_pair` to the candidate. Require the primary's verified floor evidence
   before merging the writer change. New builds use that pair's exact reports,
   recalibrate, evaluate and sign normally. Either corpus may move first. Test
   both orders and retained corpus rollback. Repeat the reader and floor gates
   for each new writer pair.

### Loss of equivalence

On a counterexample stop publication. If continuing would serve a known
mismatch, hold traffic until a compatible bundle is available. Before deploying
an image that removes an admission, check **every** active corpus against the
target registry after removal. Each pair must equal the target `service_pair` or
share a surviving class with it. Move incompatible corpora first or use
coordinated recovery. Keep the revoked pair
[listed](embedding-registry-rules.md#files) with its reports for historical
verification. Never rely on the withdrawn relation to reopen traffic.

For unproven upgrades and changes to model, weights, tokenizer, runtime
libraries, precision or inputs, retain the ADR rebuild and evaluation gates.
Recompute affected document vectors. A query-only change can reuse unchanged
exact document artifacts. Use
[paired activation and recovery](corpus-release-changes.md#implementation-and-release-order)
for the incompatible image and affected releases. Until that path exists, keep
the previous compatible bundle. No ordinary deploy may bypass the block.
