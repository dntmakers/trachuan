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

## Remote execution

After cutover the deploy SSH key is removed from `opc` and `trachuan`; the
owner's key and the OCI serial console remain for break-glass. The Compute
Instance Run Command plugin is disabled because no job uses it.
