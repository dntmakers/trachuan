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
