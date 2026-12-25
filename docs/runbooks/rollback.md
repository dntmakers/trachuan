# Roll back an image release

A rollback is a signed authorization from `rollback.yml` that the host applies
on its next run
([rollback workflow](../design/pull-deployment.md#rollback-workflow)). To move
forward again afterwards, tag a new patch release.

## Dispatch

Dispatch `rollback.yml` from `main` with the current and target manifest hashes.
The host applies the authorization only when `current` is the active release,
the target is retained, its auth schema equals the current one, and its sequence
is at or above the host metric `deploy_release_floor` (namespace
`trachuan_host`). Read the metric before dispatching, and see
[while a floor rises](#while-a-floor-rises) when a release that raises it is
tagged.

Before signing, the workflow refuses a target that is not older than `current`
(`rollback target must have a lower sequence`) and a target below the floor in
the current release's own policy
(`rollback target sequence <target> is below release floor <floor> of the current release`),
and refuses when it cannot read that policy
(`current release policy unreadable`)
([release floor](../design/release-floor.md#rollback-authorizations)). That
floor can be lower than the stored one, so the metric is the bound to check.

After the first rollback publish, confirm the package is public: an anonymous
`oras repo tags ghcr.io/dntmakers/trachuan-rollback` must list its tag. Until
then the host logs `rollback channel unreadable` and withholds rollbacks.

## Before the embedding bridge

For the image that first ships the
[embedding registry](../design/embedding-runtime-upgrades.md#release-order).
Before pushing its tag:

1. On the host, read the active image manifest digest, the `active` value:

   ```sh
   sudo /usr/local/libexec/trachuan/trachuan-deploy status
   ```

2. On the MacBook, list the pairs in the commit to tag:

   ```sh
   git show "${COMMIT}:deploy/host/embedding-rollback-pairs.json"
   ```

3. Require an entry whose `manifest_sha256` is that digest and whose `sequence`
   is that release's. Require no other image tag in flight, and push none until
   the bridge is active.

If the entry is missing or wrong, do not tag; correct the list in a reviewed
commit first. If the bridge was tagged without it and its deploy was
interrupted, recovery stops and Caddy stays down. Fix forward with a new patch
tag ([when the updater stops](deploy.md#when-the-updater-stops)).

After a rollback from the bridge to an image without the registry, ship the
bridge again under a new tag, with this check, and confirm it before any image
that changes the query service's Go version
([why](../design/embedding-rollback-pairs.md#after-a-rollback-to-a-listed-target)).

## While a floor rises

From tagging a release that raises `release_floor` until `deploy_release_floor`
reads the new floor, dispatch no rollback to a release below the new floor. The
host stores the floor only when that release's activation commits, so until then
it still applies such a rollback, and that older updater then activates the
floor-raising release on a path no pinned test covers
([pinned releases](../design/install-order.md#pinned-releases)).

## A refused authorization

The host refuses an authorization whose target is below the stored floor, is not
retained or has another auth schema, and does not consume it. While its
`current` is still the active release it stays the newest rollback tag, so every
later run fails inside the images phase at step `rollback`, the corpus and
frameworks phases do not run, and no newer release deploys. `status` and
`/srv/trachuan/state/deploy/result.json` name the reason, for example
`image sequence 84 is below release floor 86`.

To unblock, dispatch a newer authorization with `current` equal to the active
release and a target that is retained, has the same auth schema and is at or
above `deploy_release_floor`. The host applies that rollback and consumes it;
then tag a new patch release to move forward. Without such a target the updater
stays blocked; leave the rollback tags and the host state as they are.
