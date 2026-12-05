# Pull deployment proofs

Acceptance evidence for [pull deployment](pull-deployment.md). These checks use
recorded or synthetic inputs and isolated state where rejection must change
nothing on the host.

Unit tests with recorded fixtures cover each rejection: a dispatch build from
`main`, an unprotected or non-release ref, a wrong commit, a wrong or missing
image digest, an unlisted image, an older sequence, sequence reuse, a replayed
or consumed rollback, a bundle hash mismatch, and lost state; and the no-op for
a seen manifest. On the host in mode `verify`, the owner's proof script takes an
image reference attested by an Images dispatch from `main` and requires its
rejection at the attestation identity check, verifies the proof fixture's server
attestation against the same fixture's web digest and requires a subject
mismatch, and rejects a replayed rollback and an older sequence against isolated
state copies; each rejection records its stage in `deploy.log` without a host or
deployment state change.

The [contract rollout proof](release-floor.md#contract-rollout) applies before
new state/journal writers or probe requirements, including ordinary image,
bootstrap and corpus-settlement paths. The
[trust commit proof](sigstore-trust.md#verification-after-a-trust-commit) covers
cached verifiers and the updater's remaining phases after a trust change.
[Paired recovery](paired-activation-recovery.md#tests-results-and-rollout) owns
the multi-kind pointer and interrupted-pair matrix; its outcomes do not replace
these ordinary deployment proofs.
