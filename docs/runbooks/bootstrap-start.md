# Bootstrap start failures

Part of the [deploy runbook](deploy.md#bootstrap). Ingress closing and the
deploy hold are in [deploy holds](deploy-holds.md).

## A skipped bootstrap start

Bootstrap skips its Caddy start and fails at `verify` with
`caddy start skipped: <cause>; next: <step>`, exit 1, even when Caddy is already
running. Outside the held case below it withdraws its election. It never stops a
Caddy it did not start, except by closing ingress for a pending public secret,
which sets the deploy hold and stops the edges. Run the named step.

`trachuan-deploy run` is the next step only when `state.json` and a valid
`/etc/trachuan/deploy-mode` both exist (recorded state below); otherwise
bootstrap treats the host as having no recorded state and names a step that
works without them. Without `state.json`, `trachuan-deploy run` refuses with
`state missing or invalid; bootstrap required`; with state but no valid mode
file it fails at step `configuration` with
`configuration or state invalid; bootstrap may be required`. Bootstrap names the
first cause in table order, so a held rerun names the pending secret, not the
deploy hold it set:

| Cause                      | Recorded state                                                                            | No recorded state                                         |
| -------------------------- | ----------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| `deploy journal stopped`   | [when the updater stops](deploy.md#when-the-updater-stops)                                | Write the mode file (below), then the same                |
| `deploy journal open`      | `trachuan-deploy run`                                                                     | Write the mode file (below), then the same                |
| `ingress closed: <reason>` | `trachuan-deploy run`                                                                     | Fix the reason (below), then rerun bootstrap              |
| `restore hold`             | `trachuan-deploy hold clear restore` once the restore is done, then `trachuan-deploy run` | The same clear, then rerun bootstrap                      |
| `public secret pending`    | `trachuan-deploy run`                                                                     | `trachuan-deploy run` (held, below)                       |
| `deploy hold`              | `trachuan-deploy run`                                                                     | `trachuan-deploy hold clear deploy`, then rerun bootstrap |

A journal cause needs `state.json`, so with no recorded state it means the mode
file is missing or invalid, and bootstrap names the mode write first:
`caddy start skipped: deploy journal open; next: write verify to /etc/trachuan/deploy-mode, then trachuan-deploy run`
or
`caddy start skipped: deploy journal stopped; next: write verify to /etc/trachuan/deploy-mode, then when the updater stops, in the deploy runbook`.
A run cannot pass step `configuration` without that file, which must be a
regular root-owned file with mode `644` holding `verify` or `activate`:

```sh
printf 'verify\n' | sudo tee /etc/trachuan/deploy-mode >/dev/null
sudo chown root /etc/trachuan/deploy-mode
sudo chmod 644 /etc/trachuan/deploy-mode
```

Only an open journal or a pending public secret, which the updater owns, makes a
skip enable the timer, and only when the named step is exactly
`trachuan-deploy run`; a message ending in `; timer not enabled` means it could
not, so run `sudo systemctl enable --now trachuan-deploy.timer` after the run. A
skip for a `deploy hold` or `restore hold` leaves the timer as you set it. With
a recorded state, the named `trachuan-deploy run` reopens a deploy hold, so run
it only when you want Caddy open; to
[keep Caddy closed](deploy.md#keep-caddy-closed), leave the hold and the timer
alone.

The reasons for `ingress closed: <reason>`, all from the closure check:

- `unreadable`: the projection mode, a public hold or the ownership ledger's
  phase could not be read. Check the projection as in
  [projection mode unreadable](deploy-holds.md#projection-mode-unreadable-edges-stopped),
  the ledger's directories as for
  [ledger presence unknown](hold-commands.md#deploy-hold-clear-deploy-refused-ledger-presence-unknown-nothing-written),
  and that a ledger present is a root-owned regular file with mode `600`.
- `projection`: the projection is missing or not `legacy` or `enabled`.
  Bootstrap writes it at election; read it the same way and rerun bootstrap.
- `ledger`: a ledger's phase is not `open`, so ingress recovery owns the reopen;
  leave its state through the
  [blocker exits](../design/ingress-recovery-bootstrap.md#blocker-exits).

Held case: with no recorded state, a pending public secret sets the deploy hold,
stops the edges and skips the start, yet bootstrap writes `state.json`, sets
mode `verify` and enables the timer before it fails with
`caddy start skipped: public secret pending; next: trachuan-deploy run`, exit 1.
The next run, by the timer or by hand, finishes the secret replacement and
reopens Caddy; do not clear the hold. If the deploy hold could not be written,
the message leads with the outcome like every other result, for example
`ingress close failed: ingress hold failed; reopen record kept; caddy start skipped: public secret pending; next: trachuan-deploy run`;
check the hold paths as in
[deploy hold unavailable](deploy-holds.md#deploy-hold-unavailable).

## A Caddy drop-in at a held bootstrap

A held bootstrap fails at step `verify` with `caddy drop-in present`,
`caddy drop-in search failed`, `caddy drop-in search loop`,
`caddy drop-in search too deep` or `caddy drop-in search too large` when its
search for Quadlet drop-ins refuses. It searches, at any depth and through
symlinked directories, below `/run/user/<uid>/containers/systemd`,
`~/.config/containers/systemd`, `/etc/containers/systemd/users/<uid>`,
`/etc/containers/systemd/users`, `/usr/share/containers/systemd/users/<uid>` and
`/usr/share/containers/systemd/users`, and checks
`~/.config/systemd/user/trachuan-caddy.service.d`. It refuses more than Quadlet
merges into the Caddy unit, failing closed. Bootstrap wrote no `state.json`,
mode or timer; the deploy hold it set stays. After each fix, run
`systemctl --user daemon-reload` as `trachuan` and rerun bootstrap.

- `caddy drop-in present`: an entry named `trachuan-caddy.container.d`,
  `trachuan-.container.d` or `container.d` exists below those directories, even
  empty, even a regular file or a dangling link, even inside another `.d`
  directory or under another user's `<uid>` directory; or
  `trachuan-caddy.service.d` exists. Find it, then remove it:

  ```sh
  sudo find -L "/run/user/$(id -u trachuan)/containers/systemd" \
    /home/trachuan/.config/containers/systemd /home/trachuan/.config/systemd/user \
    /etc/containers/systemd/users /usr/share/containers/systemd/users \
    \( -name trachuan-caddy.container.d -o -name trachuan-.container.d \
    -o -name container.d -o -name trachuan-caddy.service.d \) -print
  ```

- `caddy drop-in search failed`: a directory or an entry below those directories
  could not be read. Fix its owner or mode, or remove it.
- `caddy drop-in search loop`: a symbolic link leads back to a directory above
  it. Remove the link.
- `caddy drop-in search too deep`: a directory sits 32 or more levels below one
  of those directories. Remove or flatten the tree.
- `caddy drop-in search too large`: the directories hold more than 1000 entries
  together. Remove what does not belong there.
