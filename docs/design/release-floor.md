# Release floor

This note owns the image release floor of [pull deployment](pull-deployment.md):
how the host stores it and what it refuses.

The policy may set `release_floor`, an image sequence. Every release at or above
the first floor-aware release reads an optional `release_floor` key in
`state.json`; the key is written only once a floor is in force, so older
updaters still read their state before then, and once it is set no older updater
can run again. The key is saved in the same atomic write that journals
`activated`, as the maximum of its previous value and the floor in the activated
bundle's policy and the [trust-cutover floor](sigstore-trust.md#host-root); it
never falls, and lower or missing policy values leave it unchanged. An ordinary
image operation that changes the committed verification-root hash contributes
its signed target image sequence as the trust-cutover floor. Without a root
change, that contribution is zero. A pair requires the same committed root,
accepts a target sequence at or above the stored floor with policy floor at or
below it, and keeps that stored floor. With a floor in force:

- verification rejects a candidate whose sequence is below the floor its own
  bundle declares, before installation;
- acceptance refuses an image manifest below the stored floor;
- a rollback authorization whose target is below it is refused and not consumed;
- failure recovery never reactivates a retained manifest below it: the journal
  reads `stopped`, the result names the release floor, and the hold keeps Caddy
  down whichever phase runs next.

Losing `state.json` is the existing lost-state case: the updater changes nothing
until bootstrap, so the serving image stays. Corpus manifests are unaffected.
The result file carries `release_floor` and the metrics timer publishes
`deploy_release_floor`. Because a rollback installs the target's own updater,
the floor must be at least the sequence of the first floor-aware release: that
release ships with no floor and the next sets `release_floor` to its sequence. A
feature that depends on the floor ships in a later release, after the floor is
confirmed active ([accounts](accounts.md)).

## Rollback authorizations

Under the
[image rollback gate](embedding-recipe-readers.md#image-preflight-and-rollback),
not implemented yet, `manifest.py:rollback` also checks the current and target
service pairs from both verified host bundles. A target bundle without a
registry takes its pair from the [rollback pairs](embedding-rollback-pairs.md)
in the current bundle or is refused. Image-only rollback requires exact equality
or a shared class in the current registry. The host separately checks every
active corpus against the target registry. Neither check overrides the floor.

The rollback workflow cannot read the stored floor. Before signing, it reads
`release_floor` from `deploy/host/deploy-policy.json` in the host bundle of the
authorization's `current` release, fetched from the verified release artifact
whose signed manifest pins the bundle's hash, and refuses a target below it with
`rollback target sequence <target> is below release floor <floor> of the current release`.
A bundle or policy it cannot read refuses the authorization with
`current release policy unreadable`; a policy without the key has no floor. The
current release's floor can be lower than the stored floor: after a rollback
from a release with a higher floor, after a trust-cutover floor, or after a
bootstrap with `--release-floor`. The host's refusal stays the final check, and
the [rollback runbook](../runbooks/rollback.md) owns the recovery from a refused
authorization.

## Contract rollout

Every new persisted field, record version or required probe follows this order,
for ordinary image deploys, pairs, corpus settlement, bootstrap and recovery.
[Release contract selection](release-contracts.md) owns the exact authenticated
baseline advertisement, durable receipts, selector and missing-value rules. This
proposed mechanism must have readers before any feature enables.

1. Ship all readers and standalone probe producers in a bridge release. Keep
   production writers on the previous exact key sets and versions, including
   omission of new nullable keys. Keep new probe gates disabled and preserve the
   previous probes for old recovery targets. Existing response shapes stay
   unchanged unless the caller explicitly requests the new contract.
2. Raise and confirm the stored floor to exclude every image that cannot read
   the new data or provide the new probe, including failure-recovery targets,
   not only authorized rollback targets. The floor-setting release still writes
   the previous formats and uses previous probe gates until its own commit.
3. Only a later enabling release may write new fields/versions or require the
   new probe. Before its first such write or gate, it checks the confirmed
   stored floor against the reviewed reader/producer baseline sequence. Every
   still-eligible ordinary or paired recovery target must support that contract.

The [contract registry](release-contracts.md#contract-registry) names each
reader/producer baseline and the data or gate it enables. The shared selector
runs in the installing process and preserves enabled contracts through recovery;
replacing Python modules is not enablement. Reader defaults remain in memory.
Writer gates cover every save, journal, corpus settlement and bootstrap path.
Missing floor never authorizes new output. Lost-state bootstrap also requires
the [explicit recovery inputs](release-contracts.md#bootstrap-and-publication)
for contracts already in use.

The required proof interrupts the first bridge release before and after bundle
installation and before activation commit. The new updater must read the old
state, recover the old bundle with old-format state/journals and previous
probes, and leave no new field that the old parser rejects. Also interrupt the
floor-setting release before commit and prove the same recovery. After the
confirmed floor and enabling release, exercise recovery to the oldest eligible
target with every new field, record version and required probe present. Run this
matrix for ordinary deploys and pair-aware code before the first pair is
emitted.
