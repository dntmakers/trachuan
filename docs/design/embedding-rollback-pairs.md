# Embedding rollback pairs

The exact pair of each image that predates the
[registry](embedding-recipe-files.md#registry), for the
[rollback gate](embedding-recipe-readers.md#image-preflight-and-rollback). Not
implemented yet. The list is closed: a target without a registry and without an
entry is refused.

## Format

The list has one copy, `deploy/host/embedding-rollback-pairs.json`, inside the
signed host bundle. The registry's [parsing](embedding-recipe-files.md) and
[value rules](embedding-registry-rules.md#values) apply.

| Object | Field             | Type and rule                                                    |
| ------ | ----------------- | ---------------------------------------------------------------- |
| Root   | `version`         | Integer 1                                                        |
| Root   | `targets`         | Array of Target objects sorted by `manifest_sha256`, maybe empty |
| Target | `manifest_sha256` | Unique digest of the verified signed image manifest              |
| Target | `sequence`        | Positive integer, the sequence in that manifest                  |
| Target | `pair`            | The registry's `service_pair` in the same commit; the reference  |

List only images that the host retains or runs, at or above the
[release floor](release-floor.md), whose host bundle has no registry. The bridge
lists the image it replaces, because recovery from a failed bridge returns to
that image. An image that changes `service_pair` ships an empty `targets`, so
image A rolls back to the bridge and never past it.

## Changes and review

Only the primary changes the list. An independent review with the adversarial
pass of a deploy change checks, for each entry:

- the verified manifest, its sequence and its digest
- the host's retained set and stored floor
- the recipe reported by that image's own queryembed, equal to the pair's query
- the absence of a registry in its verified host bundle

CI refuses an entry whose pair differs from the registry's `service_pair` and a
sequence below `release_floor` in `deploy/host/deploy-policy.json`. Raising the
floor therefore removes the entries below it in the same commit.

## Lookup and refusal

Look the target up by the digest of its verified image manifest, never by tag,
sequence or image name. Both readers use the bytes of the active release.
`deploy/github/manifest.py:rollback` reads the list from the verified host
bundle of the authorization's `current` release, as it reads
[`release_floor`](release-floor.md#rollback-authorizations), never from `main`.
`deploy_run.py:Updater.apply_rollback` reads the installed bundle, which is that
same release. Treat the target as a registry whose `service_pair` is the mapped
pair and whose `classes` is empty, so every active pair must equal that pair
exactly. The other rollback checks stay unchanged.

Each reader refuses a list it cannot read, a missing entry, an entry whose
sequence differs from the manifest, an entry whose pair differs from the current
`service_pair` and an entry for a bundle that has a registry. GitHub then signs
nothing. The host refuses before it consumes authority, installs or stops a
service, and the
[refused authorization](../runbooks/rollback.md#a-refused-authorization) blocks
later runs until a newer one replaces it.

A `current` bundle with neither a registry nor a list predates the bridge. Both
readers then apply the rollback rule as it was before this note, with no dense
check, as [the floor](release-floor.md) does for a policy without its key. From
the bridge on, a bundle with a registry and no list is refused.

Failure recovery to an image without a registry uses the same lookup. Without an
entry it stays stopped under the existing hold with Caddy down, and the exit is
to fix forward with a new patch tag. The
[check before the bridge tag](../runbooks/rollback.md#before-the-embedding-bridge)
prevents this for the bridge.

## After a rollback to a listed target

A listed target installs its own updater, which has no preflight, so the next
image would install without the gate. The rollback therefore reopens
[release order](embedding-runtime-upgrades.md#release-order) step 1. Ship the
bridge again under a new tag, with the active image in its list, and confirm it
before any image changes `service_pair`.
