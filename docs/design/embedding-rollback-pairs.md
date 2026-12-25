# Embedding rollback pairs

The exact pair of each image that predates the
[registry](embedding-recipe-files.md#registry), for the
[rollback gate](embedding-recipe-readers.md#image-preflight-and-rollback). Not
implemented yet. The list is closed: a target without a registry and without an
entry is refused.

## Format

`deploy/host/embedding-rollback-pairs.json` ships inside the signed host bundle.
`deploy/github/embedding-rollback-pairs.json` is its byte-identical copy. The
[parsing rules](embedding-recipe-files.md) of the registry apply.

| Object | Field             | Type and rule                                                    |
| ------ | ----------------- | ---------------------------------------------------------------- |
| Root   | `version`         | Integer 1                                                        |
| Root   | `targets`         | Array of Target objects sorted by `manifest_sha256`, maybe empty |
| Target | `manifest_sha256` | Unique digest of the verified signed image manifest              |
| Target | `sequence`        | Positive integer, the sequence in that manifest                  |
| Target | `pair`            | ID in the registry's `pairs`; today always the reference         |

List only images that the host retains or runs, at or above the
[release floor](release-floor.md), whose host bundle has no registry. The bridge
lists the image it replaces, because recovery from a failed bridge returns to
that image.

## Changes and review

Only the primary changes the list, with both copies in one commit. An
independent review with the adversarial pass of a deploy change checks, for each
entry:

- the verified manifest, its sequence and its digest
- the host's retained set and stored floor
- the recipe reported by that image's own queryembed, equal to the pair's query
- the absence of a registry in its verified host bundle

CI refuses different copies, an unlisted pair and a sequence below
`release_floor` in `deploy/host/deploy-policy.json`. Raising the floor therefore
removes the entries below it in the same commit.

## Lookup and refusal

Look the target up by the digest of its verified image manifest, never by tag,
sequence or image name. `deploy/github/manifest.py:rollback` reads the
`deploy/github` copy. `deploy_run.py:Updater.apply_rollback` reads the copy in
the installed bundle. Treat the target as a registry whose `service_pair` is the
mapped pair and whose `classes` is empty, so every active pair must equal that
pair exactly. The other rollback checks stay unchanged.

Each reader refuses a missing entry, an entry whose sequence differs from the
manifest and an entry for a bundle that has a registry. GitHub then signs
nothing. The host refuses before it consumes authority, installs or stops a
service, and the
[refused authorization](../runbooks/rollback.md#a-refused-authorization) blocks
later runs until a newer one replaces it.

Failure recovery to an image without a registry uses the same lookup. Without an
entry it stays stopped under the existing hold.
