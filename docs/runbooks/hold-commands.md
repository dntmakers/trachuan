# Operator hold commands

Part of the [deploy runbook](deploy.md#keep-caddy-closed). The outcomes of
`trachuan-deploy hold clear deploy`; the order it follows is designed in
[ingress reopen](../design/ingress-reopen.md#one-open-function). Failures of
updater runs at step `holds` are in [deploy holds](deploy-holds.md).

## `deploy: hold clear deploy failed: deploy lock busy`

`hold clear deploy` takes `/run/trachuan-deploy.lock` without waiting and keeps
it until the clear and the reopen record release are done, so it fails while an
updater run, a bootstrap or an install holds the lock; nothing is written and it
exits 1. Wait for the run to finish, or stop the timer and the service as in
[keep Caddy closed](deploy.md#keep-caddy-closed), then run it again. Another
reason after `failed:` (for example `unsafe deploy lock`) is the lock's own
fault; [when the updater stops](deploy.md#when-the-updater-stops) gives its
repair. `hold set deploy` and the clears of other holds take only the holds
lock, not the deploy lock.

## `deploy: hold clear deploy refused: reopen record not removable: <cause>; nothing written`

Before it changes anything, `hold clear deploy` checks that both copies of the
reopen record can be removed. It refuses, exits 1 and changes nothing when one
cannot: an unsafe `/run/trachuan-ingress`
([an unsafe ingress runtime directory](deploy-holds.md#an-unsafe-ingress-runtime-directory)),
or a directory sitting on `/var/lib/trachuan-deploy/reopen-intent` or
`/run/trachuan-ingress/reopen-intent` that is nested more than four levels deep,
which the updater never removes. Inspect it with
`sudo find /var/lib/trachuan-deploy/reopen-intent /run/trachuan-ingress/reopen-intent -ls`,
remove the squatting directory by hand as root (`sudo rm -rf <that path>`), then
run the clear again.

## `deploy: hold clear deploy refused: ledger presence unknown; nothing written`

The clear could not tell whether the ownership ledger
`/var/lib/trachuan-deploy/deploy-hold-ownership.json` exists: `/`, `/var`,
`/var/lib` or `/var/lib/trachuan-deploy` is missing, a link, or not a
`root:root` directory closed to group and other writes. It exits 1 and changes
nothing. Check with `sudo ls -ld / /var /var/lib /var/lib/trachuan-deploy`, find
out why the directory changed, restore it, then run the clear again.

## `deploy: hold clear deploy refused: <cause>; nothing written`

With a ledger, the manual clear refused before writing anything, exit 1:

- `ledger absent`: the ledger went away after the presence check. Run the clear
  again; it takes the path without a ledger.
- `ledger WAL still pending`: the ledger still holds a WAL after the clear's own
  replay attempt, and the clear does not run over it. Run the clear again after
  the next updater run has replayed it.
- `ledger blocked: <blocker>` (any blocker but `manual`) or
  `ledger does not decode`: the operator clear never leaves these. Follow the
  [blocker exits](../design/ingress-recovery-bootstrap.md#blocker-exits) or the
  [corrupt ledger recovery](../design/ingress-recovery-bootstrap.md#closed-recovery-of-a-corrupt-ledger).

## `deploy: hold clear deploy failed: <cause>; ledger blocked manual`

With a ledger, the manual clear committed: the deploy hold is gone and the
ledger is `blocked: "manual"`, which nothing leaves on its own. Then the edge
stop, the reopen record release or both failed; the clear always attempts both
and joins their causes with a semicolon. For `edge stop unproven: <cause>` check
the edges as in [edge stop unproven](deploy-holds.md#edge-stop-unproven); for
`reopen record not released: <cause>` check both copies of the record as in
[reopen record unremovable](deploy-holds.md#reopen-record-unremovable). Fix the
cause, then run `hold clear deploy` again: on a ledger blocked `manual` it
commits again, stops both edges, releases the record and exits 0. To reopen,
leave `blocked: "manual"` through the operator sequence in
[leaving blocked manual](../design/ingress-recovery-bootstrap.md#leaving-blocked-manual).

## `deploy: hold clear deploy failed: <cause>`

Every case exits 1; a deploy lock cause is covered above. Without a ledger,
releasing the reopen record or clearing the hold under the holds lock failed,
for example `ledger appeared; nothing written` when a ledger appeared after the
check; the hold stays, so fix the cause and run the clear again. With a ledger:

- The replay of a pending WAL or the manual clear failed before it committed;
  the cause may end with `; pin cleanup failed: <error>`. A WAL left pending is
  replayed first by the next clear or updater run. Fix the cause and run the
  clear again.
- `ledger <status>: <reason>`: the manual clear's WAL ran but did not commit;
  the executor closed or fenced it for `<reason>` and the hold stays held. Fix
  that reason and run the clear again.
