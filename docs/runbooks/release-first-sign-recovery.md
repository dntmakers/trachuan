# Recover a failed first sign

For the corpus release job in `.github/workflows/corpus-release.yml`; see also
[restore and select a corpus release](release-restore.md).

The first-sign job pushes `<cc>-<rel>`, then checks the pushed manifest digest
and layers and that `<cc>-<rel>` still names that digest, then moves
`<cc>-production` by that digest. The re-sign job publishes the same way. A
failure after the push leaves the release tag published and production unmoved.
When the tag check fails, the job ends with `release tag moved after push`, and
the same recovery applies. The job log shows the failing tool's stderr tail,
each line prefixed with the tool name. Do not rerun the same dispatch: a
dispatch with a release pin refuses a release whose tag exists. Run
`resign-check` for the release, as below, and run the dispatch it prints, which
has an empty release pin. That re-sign moves production when its sequence is
higher, because the pushed manifest's `previous` names production.

When the layer check failed, the published layers are wrong, and every later run
refuses at verification until the operator deletes that release tag. Run this
first, with the release id and `REPOSITORY` set as in
[restore and select a corpus release](release-restore.md):

```sh
CHANNEL="ghcr.io/${REPOSITORY%%/*}/trachuan-corpus-release"
python3 deploy/github/corpus_production.py resign-check vn <rel> --repository "$REPOSITORY"
```

Exit 0 means the registry manifest verifies under the signing identity: do not
delete; run the printed dispatch. Delete only when the error is the verification
refusal itself: Cosign `verify-blob` failing, `invalid corpus artifact layers`
or `invalid corpus artifact type`. Any other error (registry 5xx or 401, no
`oras login`, a missing verifier binary, a network drop) says nothing about the
layers: fix the cause and run the check again.

Also confirm `oras resolve "$CHANNEL:vn-production"` differs from
`oras resolve "$CHANNEL:vn-<rel>"`; the job never moves production before its
layer check, so equal digests mean stop and ask the owner. Then delete the
`vn-<rel>` tag version of the `trachuan-corpus-release` package in GitHub
Packages, confirm `oras resolve "$CHANNEL:vn-<rel>"` reports no such tag, and
dispatch the release again with the same pins.
