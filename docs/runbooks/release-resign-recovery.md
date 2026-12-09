# Recover a re-sign refused as ahead of production

For the corpus release job in `.github/workflows/corpus-release.yml`; see also
[restore and select a corpus release](release-restore.md).

A re-sign refuses with
`signed release is ahead of production and its previous is not production` when
`<cc>-<rel>` holds a manifest whose sequence is above production's and whose
`previous` is not the production release. A run that pushed a re-sign of the
production release itself, or of a rollback target, and then failed to move
`<cc>-production` leaves this state. Every later re-sign of that release refuses
the same way until production's sequence passes the stuck manifest's. Never
retag `<cc>-production` by hand.

For a rollback target, sign the production release again first, with the command
`resign-check` prints for it. Its tag is not ahead, so that run moves
`<cc>-production` to a higher sequence without changing the served release. Then
run `resign-check` for the rollback target and its printed dispatch. If the
production release also refuses as ahead, recover it as below first.

For the production release itself, signing it again cannot help, and signing any
other release would change the served release. The owner points `<cc>-<rel>`
back at production's own manifest instead. Log in with `oras login ghcr.io`
using a personal access token (classic) with `write:packages`
([GitHub Container registry](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry#authenticating-with-a-personal-access-token-classic)).
Check that production names `<rel>` before moving the tag, since pointing a
rollback target at production's manifest would break that target's tag:

```sh
CHANNEL="ghcr.io/${REPOSITORY%%/*}/trachuan-corpus-release"
DIGEST=$(oras resolve "$CHANNEL:vn-production") &&
  LAYER=$(oras manifest fetch "$CHANNEL@$DIGEST" | python3 -c 'import json, sys; print(next(l["digest"] for l in json.load(sys.stdin)["layers"] if l["annotations"]["org.opencontainers.image.title"] == "manifest.json"))') &&
  test "$(oras blob fetch --output - "$CHANNEL@$LAYER" | python3 -c 'import json, sys; print(json.load(sys.stdin)["rel"])')" = "<rel>" &&
  oras tag "$CHANNEL@$DIGEST" "vn-<rel>" &&
  python3 deploy/github/corpus_production.py resign-check vn <rel> --repository "$REPOSITORY"
```

Run the printed dispatch. The re-sign verifies the manifest the tag now names,
so a wrong pointer signs nothing: another release's manifest refuses at
verification, and one still ahead of production refuses again.
