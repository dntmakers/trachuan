# Reinstall on a bootstrapped host

Part of the [deploy runbook](deploy.md).

On a host with `/var/lib/trachuan-deploy/state.json`, run `install.sh` only from
the unpacked bundle of the active release. Before it changes the host,
`install.sh` runs the bundle's support check, which refuses any bundle that
`trachuan-deploy ingress-support` would refuse: one that matches no retained
release it may bind, or any other deterministic refusal
([install-time commands](../design/ingress-recovery-rollout.md#install-time-commands)).
The bundle's `deploy-policy.json` must be root-owned and not group- or
world-writable, as in the unpacked bundle under `/srv/trachuan/bundles`; the
support check refuses a copy owned by another account, such as one in an `opc`
home or `/tmp`, before it changes anything. Read the directory name from
`state.json` as root:

```sh
b=$(sudo python3 -I -c 'import json; print(json.load(open("/var/lib/trachuan-deploy/state.json"))["installed_bundle"])')
sudo bash "/srv/trachuan/bundles/$b/install.sh" "/srv/trachuan/bundles/$b"
```

An empty `installed_bundle` (`None`) means an install was interrupted; let the
next updater run recover it instead.

`install.sh` takes `/run/trachuan-deploy.lock` without waiting and holds it to
the end, so a run of `trachuan-deploy.service` cannot overlap it. While a run
holds the lock it exits with `install: deploy lock busy` before changing
anything; rerun it after the run ends.

The support check runs before `install.sh` installs the pinned tools, so it
verifies the retained release with the `cosign` an earlier install placed in
`/usr/local/libexec/trachuan/bin`. Without `state.json` it loads no retained
release and needs no `cosign`. If that `cosign` is missing or damaged, the check
fails with
`install: support check failed: retained release verification failed: command failed`
and changes nothing. Reinstall the pinned tools from the same bundle, then rerun
`install.sh`:

```sh
sudo bash "/srv/trachuan/bundles/$b/updater/install-tools.sh" /usr/local/libexec/trachuan/bin
sudo bash "/srv/trachuan/bundles/$b/install.sh" "/srv/trachuan/bundles/$b"
```

`install-tools.sh` replaces `cosign` or `oras` only when the installed copy does
not match the SHA-256 the bundle pins, and checks each download against it
first. If `install.sh` still fails the same way, the retained release itself
does not verify: stop and treat it as a possible compromise, as for the
[release integrity alarm](alarms.md#release-integrity-alarm).
