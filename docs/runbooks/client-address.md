# Prove the client address

Part of the [host runbook](host.md). Access logging is disabled by default. As
`opc`, run this proof from the same IPv4 network as the SSH session. It
temporarily enables the snippet, compares Caddy's peer with the caller, then
disables logging and removes the active and all rotated logs, including
compressed files, even when the comparison fails:

```sh
(
  set -euo pipefail
  trap 'sudo -iu trachuan /srv/trachuan/host/client-address-log.sh disable || exit 1' EXIT
  trap 'exit 1' HUP INT TERM
  sudo -iu trachuan /srv/trachuan/host/client-address-log.sh enable
  echo 'From the workstation: curl -4 -sS -o /dev/null https://trachuan.vn/__client-address-check'
  read -r -p 'Press Enter after the request: ' proof_ready </dev/tty
  caller_ip=${SSH_CONNECTION%% *}
  seen_ip=$(sudo -iu trachuan podman exec trachuan-caddy \
    cat /var/log/caddy-proof/client-address-check.json | python3 -c '
import json, sys
rows = [json.loads(line) for line in sys.stdin if line.strip()]
print(rows[-1]["request"]["remote_ip"])
')
  test -n "$caller_ip" && test "$seen_ip" = "$caller_ip"
  echo 'client address proof passed'
)
```

The web catch-all returns 404 for this probe. The snippet and logs live in the
user runtime directory and disappear on reboot. If the shell is killed without
cleanup, run `client-address-log.sh disable` as `trachuan`. Accept traffic only
after the comparison and cleanup succeed. Never copy addresses or logs into Git
or reports.

## When `enable` or `disable` fails

Caddy reads the snippet only when it starts, so the log ends only after a
restart succeeds or Caddy stops. Every failure exits 1, and the script's last
line says what it left. Every start of Caddy, by hand or by its unit's
`Restart=on-failure`, first runs the unit's `ExecCondition`
(`ingress-hold.py caddy`) and its `ExecStartPre` check that
`/srv/trachuan/state/deploy-hold` is absent.

- `caddy restart failed; caddy left to its unit`: Caddy was not active. Its
  `Restart=on-failure` retries a start whose process failed
  ([systemd.service][restart]); when `trachuan-web` fails to start, Caddy stays
  stopped.
- `caddy restart failed; caddy stopped so client addresses are not logged; ...`:
  Caddy was active or its state was unreadable, so the script stopped it.
- `proof snippet not removed; caddy stopped so client addresses are not logged; ...; remove <path> as trachuan, then run disable again`:
  the snippet stayed on disk, so the script stopped Caddy and did not restart
  it, because any start would load the snippet. As `trachuan`, inspect the path
  the message names with `ls -la`, remove it by hand (`rm -rf` when it is a
  directory), then run `disable` again.
- `... caddy may still log client addresses: stopping it failed`: stop it as
  `trachuan` with `systemctl --user stop trachuan-caddy` and require `inactive`
  from `systemctl --user is-active trachuan-caddy`.
- `proof snippet not installed; caddy unchanged`: `enable` removed the partial
  snippet and did not restart Caddy.

These stops write no hold or reopen record, so the updater keeps them like any
operator stop
([the state table](../design/ingress-reopen-record.md#the-state-table)).

After a failed `disable`, treat the log as closed only when a rerun of `disable`
exits 0 or `systemctl --user is-active trachuan-caddy`, as `trachuan`, prints
`inactive` or `failed`. To bring Caddy back, read
`systemctl --user status trachuan-caddy`, fix the cause and run `disable` again,
which restarts Caddy through those checks, then require `active`. If
`ExecCondition` skips the start or the deploy-hold check fails it, a hold or the
ingress election keeps Caddy closed until their owner reopens it
([when the updater stops](deploy.md#when-the-updater-stops)); to keep it closed
yourself, follow [keep Caddy closed](deploy.md#keep-caddy-closed).

[restart]:
  https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html#Restart=
