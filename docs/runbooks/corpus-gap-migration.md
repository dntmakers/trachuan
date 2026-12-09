# Enable migrated gap acceptance

Follow the [named migration](../design/gap-finding-migration.md) for the law
corpus. Ordinary upload and activation use
[release and restore](release-restore.md#release-a-corpus).

Manifest-only re-signing and its
[schema-2/observe reachability proofs](../design/corpus-release-recovery.md#re-sign-reachability-proofs)
are implemented in `deploy/github/corpus_resign.py` and
`deploy/github/corpus_resign_reachability_test.py`. Enable the first-sign
profile only from a `main` where those proofs pass, and keep that branch usable
during rollback without bucket or observation validators. Then deploy all
readers and report transport before creating opted-in runs.

Publish and activate an observe release under legacy gap acceptance. Once its
production manifest, host record and public status agree, convert accepted gaps
with the
[migration procedure](../design/gap-finding-migration.md#convert-existing-acceptances)
and review/merge the resulting ordinary decisions. Keep the default observe.

## Enforce boundary

Record the verified active observe country/rel and report/findings hashes here
before the enforce cutover; the boundary has not yet been selected. Pin the same
identity in both validators, recheck production, finish or abandon pending
observe runs, then enable enforce for new runs. If production changed, rebase
conversion and the boundary on its active observe release. Never use a
date-based bypass.
