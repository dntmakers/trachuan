# Pull deployment bootstrap

How the host enters [pull deployment](pull-deployment.md) at cutover, and what
remote access remains afterwards.

## Bootstrap

The leader's last planned SSH session installs the bundle containing the updater
and runs `trachuan-deploy bootstrap <manifest-sha256>`, which pins that manifest
as active and its sequence as the acceptance floor (not the release floor) after
full verification and writes `/etc/trachuan/deploy-mode` as `verify`. Bootstrap
sets the release floor to the highest of a stored floor, the installed policy's
`release_floor` and a value the owner passes with `--release-floor`, and refuses
a manifest below it; after state loss the owner must pass the last known floor,
since an installed policy may lack it. After the host proofs pass, the same
session sets mode `activate` locally, runs one updater run, and confirms its
result before the deploy SSH key is removed. Later policy changes ship in
releases.

[Held bootstrap and operator repair](ingress-recovery-bootstrap.md) defines the
proposed contract-refusal recovery: phase-one signed installed/loaded Caddy
verification under an unowned hold precedes explicit verified takeover, then
separate resume with a current-boot ticket. Repair preserves valid surviving
anti-replay history; malformed state is not absence. Genuine total loss keeps
the documented explicit new baseline with independent contracts/floor, reports
unrecovered host history and stays held for operator release. No new archive is
required. An unchanged recorded refusal must not invalidate a valid takeover.
The companion also defines safe failed-unit diagnosis and closed corrupt-ledger
repair. Compatible signed support must ship before these paths.

From the ingress bridge on, bootstrap first seeds or rebinds the ingress
selection projection from its `--contracts` input and runs `elect-ingress`. On
the legacy path it then starts Caddy once and verifies; on the selected-v1 path
it never starts Caddy and runs held phase one. A failure before verification
completes leaves Caddy gated and names the failing step. The order and the
difference between the two paths are in
[install and rollout](ingress-recovery-rollout.md#bootstrap-seeding).

### Active corpus bindings

Before the [proposed bridge](embedding-runtime-upgrades.md#release-order), check
the active pointers against existing state, verified manifests and activation
records. If they agree, skip bootstrap, leave deploy mode unchanged and proceed
through ordinary preflight. A missing or conflicting binding fails preflight.
Never repair it as part of an image deploy.

For lost state, extend `trachuan-deploy bootstrap <manifest-sha256>` with
`--law-manifest <cc>=<manifest-sha256>@sha256:<artifact-hex>` once per active
law country and `--frameworks-manifest <manifest-sha256>@sha256:<artifact-hex>`
for an active frameworks release. Both hashes are 64 lowercase hex digits.
Supply pins from the last confirmed off-host release inventory. Preserve the
existing `--release-floor` and `--contracts` recovery requirements.

`Updater.bootstrap_locked` calls one `seed_active_corpora` function before
publishing bootstrap state or opening ingress. Under the deploy, backup and
activation locks, require one input for each live pointer regardless of serving
flags. Reject duplicate, extra or missing selections. Only proven pointer
absence permits omission.

Fetch each signed manifest and signature bundle off-host by OCI digest with
`Registry.fetch_digest` under the installed kind's repository policy. Run the
same `deploy_corpus_verify.py:verify` or `deploy_frameworks_verify.py:verify` as
activation, including `cosign verify-blob`, workflow identity and issuer.
Require the exact supplied manifest SHA-256 and matching kind and country. Only
these verified manifests supply release identities, sequences, recipes and dump
digests. Never seed from a table, local file or mutable tag.

Cross-check live pointers, release rows, database names, catalog OIDs, owners
and surviving restore evidence against those inputs. Follow
[activation record protection](activation-record.md) for unbound databases.
Missing proof or conflicting records fail bootstrap. Preserve valid sequence,
retirement and anti-replay history.

Check every seeded active pair against the bootstrap image's registry with the
[one pair rule](embedding-runtime-upgrades.md#identity); a pair that image
cannot serve fails bootstrap. Validate both kinds before writing. Persist the
verified manifests and seed both activation records, then recheck pointers and
publish the corresponding active manifest bindings in the same bootstrap state
write. A partial seed cannot authorize preflight. On interruption, reverify both
kinds and resume idempotently before enabling deployment. An ordinary image
preflight never repairs a missing binding.

## Remote execution

After cutover the deploy SSH key is removed from `opc` and `trachuan`; the
owner's key and the OCI serial console remain for break-glass. The Compute
Instance Run Command plugin is disabled because no job uses it.
