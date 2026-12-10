# Deploy a release

Releases deploy themselves: a protected `v*` tag with green CI on its commit
publishes a signed release, and the root `trachuan-deploy` timer on the
[production host](host.md) verifies and activates it
([pull deployment](../design/pull-deployment.md)). This page covers the one-time
bootstrap, the host proofs, and what to do when the updater stops.

## Release

For Release B of a [repository move](../design/repository-move.md#sequence):

- Before tagging, both copied channel packages must be public, linked to the new
  repository and grant it Actions Write access. Resolve every copied tag
  anonymously and require the same digest as the original.
- After B publishes to the new channel, copy its version tag to the old channel.
  Move the old channel's `production` only after its B version tag resolves to
  the same digest as B in the new channel.

Merge to `main`, wait for green CI, then tag the merge commit:

```sh
git tag v0.1.2 <commit>
git push origin v0.1.2
```

After tagging, copy that commit's `deploy/host/deploy-policy.json` to
`deploy/testdata/policies/released/<tag>.json` when it differs from the newest
file there ([install order](../design/install-order.md)). Before tagging a
release that changes a contract its previous updater uses, `git archive` that
tag's non-test `deploy/host` files (its `install.sh` and what it installs) into
`deploy/testdata/updaters/released/<tag>/`
([previous updater](../design/install-order.md#what-the-previous-updater-runs-after-install)).

The `Images` run builds, attests, waits for `ci`, signs and publishes
`ghcr.io/dntmakers/trachuan-release:v0.1.2` and moves `production`. The host
activates it within about five minutes. Watch `deploy_failed` and the custom log
`trachuan-host-jobs`.

## Bootstrap

The last planned SSH session. It needs a release whose images, env files and
units the host already runs.

1. Tag the release and wait for its `Images` run. On the MacBook, read the
   manifest hash:

   ```sh
   oras pull -o /tmp/rel ghcr.io/dntmakers/trachuan-release:<version>
   shasum -a 256 /tmp/rel/manifest.json
   ```

2. Copy `/tmp/rel/host-bundle.tar.gz` to the host, unpack it to
   `/tmp/trachuan-host`, and run
   `sudo bash /tmp/trachuan-host/deploy/host/install.sh /tmp/trachuan-host/deploy/host`.
   The timer stays disabled because `/etc/trachuan/deploy-mode` does not exist.
3. Install the bundle's `server.env` and `web.env` over the host copies, write
   `/srv/trachuan/host/images.env` from the manifest's `images` and `upstream`
   (one `NAME_IMAGE=reference@sha256:<hex>` line per image), and deploy as in
   [Deploy a new digest](deploy-digest.md), which gives the file's rule. From
   the ingress bridge on, the Caddy start in that procedure is skipped by its
   gate (condition status 75, unit not failed) because no election exists yet;
   leave it to step 4.
4. Bootstrap. Without `/var/lib/trachuan-deploy/state.json` it needs
   `--contracts` with the effective contract receipt history. On a new host, or
   when no contract was ever enabled and
   `/var/lib/trachuan-deploy/contracts.json` does not exist, pass the explicit
   empty input:

   ```sh
   printf '%s\n' '{"version":1,"baselines":{},"enable":[]}' | sudo tee /root/contracts.json >/dev/null
   sudo /usr/local/libexec/trachuan/trachuan-deploy bootstrap <manifest-sha256> --contracts /root/contracts.json
   ```

   From the ingress bridge on, bootstrap seeds the ingress selection from this
   input, elects itself inside the bootstrap command, starts Caddy once and then
   verifies. A skipped start fails at `verify` with
   `caddy start skipped: <cause>; next: <step>`; run that step
   ([causes](bootstrap-start.md#a-skipped-bootstrap-start)). Any other failure
   before verification names its step and leaves Caddy gated; fix it and rerun
   bootstrap, or stop `trachuan-caddy.service` if abandoning after an
   uncatchable interruption; never clear a hold for a failure not among those
   causes. A failure after verification, including `reopen record unremovable`,
   reports `finalize` and keeps the verified Caddy serving; fix the cause and
   rerun bootstrap.
   [Install and rollout](../design/ingress-recovery-rollout.md#bootstrap-seeding)
   owns the order and the separate selected-v1 path, which this release refuses
   with a fixed message until takeover and resume exist. Once they exist, on
   that path after a state loss with `ingress_recovery_v1` enabled, finish in
   the same session with `ingress takeover` and `ingress resume`
   ([held bootstrap](../design/ingress-recovery-bootstrap.md#explicit-verified-takeover-and-phase-two));
   the timer never reopens it.

   After state loss on a host that enabled contracts, pass the latest effective
   receipt archived off-host instead
   ([contract selection](../design/release-contracts.md#bootstrap-and-publication));
   an input that does not cover `contracts.json` or surviving state is refused.
   With an intact `state.json`, omit `--contracts`; bootstrap keeps the recorded
   contracts. The exception is a `contracts.json` that is missing or lacks a
   contract baseline recorded in `state.json` or its open journal: bootstrap
   then holds ingress and refuses until `--contracts` names independently
   confirmed history, the latest effective receipt archived off-host, never a
   receipt rebuilt from the damaged host. Once a release floor is in force, add
   `--release-floor <floor>` with the last value from `result.json` or the
   `deploy_release_floor` metric: after state loss the installed policy may not
   carry it. It verifies the release and every image, confirms the host runs
   exactly that release, writes mode `verify` and enables the timer.

A contract refusal can leave Caddy held and stopped while legacy bootstrap
requires it running. The proposed
[held-bootstrap procedure](../design/ingress-recovery-bootstrap.md) separates
verified state repair from controlled reopening and needs the signed
`ingress_recovery_v1` compatibility rollout. Until then, stop at the held
refusal; do not clear a hold, reset valid state or bypass verification to force
bootstrap. Preserve all valid surviving accepted sequences, failed hashes and
consumed rollback history; malformed/unreadable state is not absence. Genuine
total loss retains the existing explicit new-baseline bootstrap with independent
contracts/floor, reports unrecovered host history and stays held for separate
operator release. Signed publication alone cannot reconstruct host acceptance or
rollback consumption; no new archive prerequisite is added.

After that rollout, first run phase-one bootstrap while the legacy hold remains
unowned. It verifies signed installed/loaded units and config, persists mode
`verify`/state, and returns a verification nonce bound to exact state, target,
receipt/floor and generation. Then use root `ingress inspect` and conditional
`ingress takeover <observation-sha256> --transaction <nonce> --verification <verification-nonce> --purpose bootstrap`
for that verified legacy hold. Takeover before phase one refuses. Its handoff
stays continuously held and resumable; changed evidence requires new
verification, while the unchanged recorded refusal must not erase valid takeover
authority.

Only separate `ingress resume <nonce>` may authorize phase two after fresh
proofs and no other pending work or holds. Verify-mode timers cannot reopen
bootstrap, even after reboot or a completed admission's Caddy later stops. In
activate mode, steady recovery re-verifies the signed current target and
consumers before a new owned hold/attempt/ticket. Crash/flap/reboot before
proven stability carries the same three-attempt budget. Exhaustion requires
conditional root `ingress retry`; it resets no release policy.
Default.target/restart cannot bypass the gate. Operator, restore and private
holds remain their owners' work.

For failed Caddy, use the companion's signed diagnosis/reset path; reset-failed
alone is not verification. For corrupt ledger, use its continuously closed root
repair/quarantine path so trusted repair support can install without losing
unresolved effects or admitting traffic. These paths grant no clear/start by
themselves.

## Host proofs

In mode `verify`, run the proofs with an image built by an `Images` dispatch
from `main`:

```sh
sudo /usr/local/libexec/trachuan/proof.sh ghcr.io/dntmakers/trachuan-server@sha256:<digest>
```

Each case (dispatch-build identity, wrong digest, replayed rollback, older
sequence) must be rejected at its named stage, with no state change, in
`/var/log/trachuan/deploy.log`.

## Activate

Before `ingress_recovery_v1` enablement, use the legacy commands below. After
its rollout, an admitted operator-owned state uses the proposed conditional root
`trachuan-deploy ingress activate <nonce> --expect-generation <generation>`
transfer in
[replay/election](../design/ingress-recovery-replay.md#exact-release-policy-exceptions).
It revalidates current admission and writes mode without another start/budget. A
raw mode-file edit cannot relax that selected contract's operator policy.

```sh
printf 'activate\n' | sudo tee /etc/trachuan/deploy-mode >/dev/null
sudo systemctl start trachuan-deploy.service
sudo /usr/local/libexec/trachuan/trachuan-deploy status
```

Confirm the result, then remove the deploy SSH key from `opc` and `trachuan` and
disable the Run Command plugin
([remote execution](../design/pull-deployment-bootstrap.md#remote-execution)).

## When the updater stops

`status` and `/srv/trachuan/state/deploy/result.json` name the step and reason.
A `stopped` journal keeps `/srv/trachuan/state/deploy-hold`, so Caddy stays down
even after a reboot. Fix forward: merge the fix and tag a new patch release; the
updater accepts any higher sequence. To return to an older release, dispatch
`rollback.yml` from `main` with the current and target manifest hashes; it
applies only when the auth schema is unchanged. After the first rollback
publish, confirm the package is public: an anonymous
`oras repo tags ghcr.io/dntmakers/trachuan-rollback` must list its tag. Until
then the host logs `rollback channel unreadable` and withholds rollbacks.

If the journal shows one of these lines, the updater could not store its own
result or log, and exits 1:

- `deploy: result not written: <reason>: <path>`
- `deploy: result written but not synced: <reason>: <path>`
- `deploy: log not written: <reason>: <path>`
- `deploy: log written but not synced: <reason>: <path>`

The next line is the last result the run tried to write: `failed` at the step of
the record that was lost, with the cause and then `intended <status>: <message>`
for what the run meant to record. `intended ok: release activated` means the
release activated and only its record was lost. When the line contains
`ingress close failed`, the run could not keep Caddy closed, so follow
[deploy holds](deploy-holds.md). Read the reason. `No space left on device`,
`Read-only file system` or `Disk quota exceeded`: free space, remount read-write
or lift the quota on the filesystem that holds `<path>` (the log lives under
`/var/log`, apart from `/srv`). `No such file or directory`, `Permission denied`
or `Is a directory`: the path is missing or unsafe, so reinstall the host bundle
with `install.sh`. A `result.json` that was not written keeps the previous run's
content, so `deploy stopped` and `deploy failing` show no new failure; the watch
raises [`deploy result stale`](deploy-result-stale.md) once it is over an hour
old. When it can be written, as for a log failure or a failed sync, it holds
that last line. The next run writes a fresh result. None of these lines is a
bootstrap case. If the updater also failed on its configuration or state, the
lines are followed by
`configuration or state invalid; bootstrap may be required`: fix the disk first,
then follow that text.

A deploy hold found at `ingress_recovery_v1` enablement and every failure at
step `holds` (`deploy hold unavailable`, `edge stop failed`,
`edge stop unproven`, `reopen record unwritable`, `reopen record unremovable`,
`projection mode unreadable; edges stopped`), and an unsafe
`/run/trachuan-ingress`, are in [deploy holds](deploy-holds.md); the outcomes of
`hold clear deploy` are in [hold commands](hold-commands.md).

From the ingress bridge on, every updater run and every `hold set` stop Caddy
and the connector while a hold or the ingress ledger says closed
([edge closure](../design/ingress-recovery-closure.md)). The next updater run
also republishes a missing or stale ingress election by itself and, for a legacy
election, owes one Caddy start, which the first run that reconciles holds and
passes its closers, recovery and the closure check makes, even after a run that
stopped at a running backup; a failed start is retried by later runs
([barrier resume](../design/ingress-recovery-cutover.md#barrier-resume)). A
deploy hold alone does not keep Caddy closed: the next run whose journal is
finished or absent, and every activation, clears it once the gate would accept
Caddy, loopback checks pass and no public secret is pending; a successful
bootstrap re-enables the timer, whose first run reopens a deploy hold. See
[keep Caddy closed](#keep-caddy-closed). Barrier warnings are lines with
`"level":"warning"` and `"step":"election"` in `/var/log/trachuan/deploy.log`,
not entries in `result.json`, each with one of the fixed messages barrier resume
lists. Only with operator host access and a stalled timer, run
`sudo /usr/local/libexec/trachuan/trachuan-deploy elect-ingress` as a fallback.
For a legacy election it owes a start that the next run makes; to start Caddy
now, before `ingress_recovery_v1` enablement, check
`systemctl --user status trachuan-caddy` as `trachuan` and run
`systemctl --user start trachuan-caddy`; its gate keeps it closed while a hold
remains. After enablement, never start it by hand; owned admission reopens it.

If the journal shows `deploy: unsafe deploy lock`, `/run/trachuan-deploy.lock`
is not a root `0600` regular file (a shell `>>` redirect creates it `0644`). The
updater's `run`, `bootstrap` and `proof`, `ingress-support`, `elect-ingress`,
`hold reconcile`, every `hold clear deploy` and `install.sh` then refuse before
changing anything, and `result.json` keeps the previous result. `hold set` and
every other `hold clear` still work. Run
`sudo chmod 0600 /run/trachuan-deploy.lock`; it keeps the inode every holder
locks, so never delete the file. The next run republishes the election and makes
any owed Caddy start.

## Keep Caddy closed

The updater owns the deploy hold and clears it after readiness
([hold owners](../design/admin-portal-host.md#hold-files-and-locks)), so stop
the timer first. Before `ingress_recovery_v1` enablement:

```sh
sudo systemctl disable --now trachuan-deploy.timer
sudo systemctl stop trachuan-deploy.service
systemctl show -p ActiveState --value trachuan-deploy.service
sudo /usr/local/libexec/trachuan/trachuan-deploy hold set deploy
```

Run `hold set deploy` only when `ActiveState` prints `inactive` or `failed`; a
running service would clear the hold. A `Type=oneshot` unit without
`RemainAfterExit=` is `activating` while a run is in flight, then `inactive`
(success) or `failed` (error exit)
([systemd.service(5)](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html),
[systemctl(1)](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html)).
A completed bootstrap re-enables the timer, as does a skip for an open journal
or a pending public secret; the timer's first run reopens a deploy hold.

The hold command stops Caddy and the connector and exits nonzero if it cannot
prove both stopped; rerun it until it exits 0. The Caddy gate keeps Caddy closed
across reboot. To reopen, clear the hold, start Caddy as `trachuan` and require
`active`, then enable the timer:

```sh
sudo /usr/local/libexec/trachuan/trachuan-deploy hold clear deploy
sudo -iu trachuan
export XDG_RUNTIME_DIR="/run/user/$(id -u)"
systemctl --user start trachuan-caddy
systemctl --user is-active trachuan-caddy
exit
sudo systemctl enable --now trachuan-deploy.timer
```

## Reinstall on a bootstrapped host

Follow [reinstall](reinstall.md).
