# Deploy holds and the `holds` step

Part of the [deploy runbook](deploy.md#when-the-updater-stops). The closing
order and the reopen record are designed in
[ingress reopen](../design/ingress-reopen.md#closing) and
[the reopen record](../design/ingress-reopen-record.md#the-intent-record).

## A deploy hold found at enablement

If `ingress_recovery_v1` enablement found a deploy-hold already present, it
still enables but leaves ingress closed: run held phase one, `ingress takeover`
and `ingress resume` as in
[held bootstrap](../design/ingress-recovery-bootstrap.md#explicit-verified-takeover-and-phase-two).
Only the hold that enablement set itself
([enablement claim](../design/ingress-recovery-enablement.md)) reopens
unattended.

## Failures at step `holds`

`status` and `/srv/trachuan/state/deploy/result.json` show step `holds`, and the
run exits 1. When the close left something wrong the message is
`ingress close failed: <outcome>`, or `ingress close failed: <outcome>; <cause>`
when another failure came first. The cause is the original reason: for a refused
reconcile `hold reconcile refused: projection unreadable`,
`hold reconcile refused: holds lock busy` or
`hold reconcile refused: holds directory unsafe or unreadable`; for an
activation, its reason; for a run that failed after a stop request or a contract
error, the run's reason. When the outcome has no words, because a hold was
already on disk and the stop is proven, or because no close ran, the message is
the cause alone, or the closer's own name alone: `deploy hold unavailable`,
`edge stop failed`, `edge stop unproven`,
`projection mode unreadable; edges stopped` or `reopen record unremovable`. The
outcome leads because the watch cuts messages at 160 characters and the longest
outcome with its lead is 108.

The outcome is a hold part, then a stop part. With no hold file on disk the hold
part is `ingress hold failed` or `projection mode unreadable; no hold set`, then
`reopen record kept` (an `opening` record reads back) or
`reopen record unwritable` (nothing reads back); in `enabled` mode it can be
`ingress hold failed` alone. The stop part is `caddy stop unproven` or
`caddy stop failed` unless Caddy is proven stopped. A run that failed after a
stop request or a contract error also appends `; caddy stopped` when the close
was healthy, and its outcome adds `ingress hold set` when a hold is on disk but
its closer raised. With a hold on disk and Caddy proven stopped a refused
reconcile, an activation or a rollback adds nothing. Each outcome part leads to
the section that says what to do:

- `ingress hold failed` or `ingress hold set`:
  [deploy hold unavailable](#deploy-hold-unavailable).
- `projection mode unreadable; no hold set`:
  [projection mode unreadable](#projection-mode-unreadable-edges-stopped).
- `reopen record unwritable`:
  [reopen record unwritable](#reopen-record-unwritable), the residual: nothing
  on disk says that a reopen is owed. `reopen record kept` needs nothing more.
- `caddy stop failed`: [edge stop failed](#edge-stop-failed).
- `caddy stop unproven`: [edge stop unproven](#edge-stop-unproven).

### `deploy hold unavailable`

The hold closer failed: setting `/srv/trachuan/state/deploy-hold` and its marker
under `/srv/trachuan/state/holds` raised. The canonical file can still exist as
a fallback when only the marker write failed. The stop closer ran anyway. Check
free space (`df -h /srv`) and that both paths are root-owned and not links
(`sudo ls -ld /srv/trachuan/state/deploy-hold /srv/trachuan/state/holds`). The
next run closes again; once a hold is on disk, the reopen that follows a
finished or absent journal reopens Caddy through the verified path.

### `edge stop failed`

The stop closer failed: the bounded `systemctl --user stop` of Caddy and the
connector exited nonzero or timed out. The hold or the `opening` record stays,
so the closure is kept. As `trachuan`, check
`systemctl --user status trachuan-caddy trachuan-cloudflared` and that the user
manager runs (`systemctl status user@$(id -u trachuan).service`). The next run
stops the edges again before any reopen.

### `edge stop unproven`

The stop ran, but the updater could not prove Caddy and the connector stopped.
The proof needs, for each loaded edge unit, `ActiveState` `inactive` or `failed`
with `MainPID` 0 and `ControlPID` 0, and no running `trachuan-caddy` or
`trachuan-cloudflared` container. A unit left `failed` by the stop passes; an
`activating` unit (it restarts by itself), a unit with a process, or a running
container does not. As `trachuan`, check
`systemctl --user show -p LoadState -p ActiveState -p MainPID -p ControlPID trachuan-caddy.service trachuan-cloudflared.service`
and `podman ps --filter name=trachuan-`, and find out why the edge survived the
stop. `systemctl --user reset-failed trachuan-caddy.service` (or the connector
unit) is not needed for the proof; run it only when a later start is refused for
the unit's start limit. At step `recovery`, the first run of a pending public
secret reads an outcome that ends `caddy stop unproven` (or `caddy stop failed`
when the stop command itself failed), led by the failure text and preceded by
the hold parts when the hold write also failed; the first run never reads the
bare words. Each repeat run fails at step `holds` with the bare
`edge stop unproven`, until both edges are proven stopped. Only a first run
whose hold write failed is followed by one run that still reads
`ingress close failed: caddy stop unproven`, before the bare words.

### `reopen record unwritable`

Outside `enabled` mode, with no deploy hold on disk, the run could write neither
copy of the reopen record (`/var/lib/trachuan-deploy/reopen-intent`,
`/run/trachuan-ingress/reopen-intent`), and afterwards neither a hold nor a
readable `opening` record exists (an `unsafe` record does not count). The edges
are stopped. The message reads
`ingress close failed: ingress hold failed; reopen record unwritable` (with
`projection mode unreadable; no hold set` in place of the hold part when the
mode was unreadable). It appears at step `holds`, at step `recovery` (a pending
public secret closed ingress), at step `secrets` and at step `activate`, where
the activation error follows it. A later run cannot tell that a reopen is owed,
so Caddy stays down until the operator acts. Check free space and read-only
mounts, and that `/var/lib/trachuan-deploy` and `/run/trachuan-ingress` are
root-owned directories, not links and not writable by group or others. After the
fix, run `sudo /usr/local/libexec/trachuan/trachuan-deploy hold set deploy`; the
next run whose journal is finished or absent clears the hold through the
verified path and starts Caddy ([keep Caddy closed](deploy.md#keep-caddy-closed)
says what the hold does).

### `reopen record unremovable`

In `enabled` mode the run found a reopen record and could not remove one of its
copies: a link, a directory it could not empty (one nested more than four levels
deep is never emptied), or an unsafe directory. Owned admission owns the reopen
in that mode, so the legacy record must go. Check both copies and their
directories: each copy is a root-owned `0600` regular file, and
`/var/lib/trachuan-deploy` and `/run/trachuan-ingress` are root-owned
directories, not links and not writable by group or others. Remove a stray entry
by hand if needed. The run stops at this step and changes no edge; the next run
retries the removal and continues once it succeeds.

### `projection mode unreadable; edges stopped`

The run had to close public ingress but could not read the ingress projection's
mode. The text appears in several places. At step `holds` the message is
`ingress close failed: projection mode unreadable; no hold set; reopen record kept`
(an updater-broken closure, an `unsafe` record, an unfinished reopen or a failed
reconcile; a refused reconcile shows
`ingress close failed: projection mode unreadable; no hold set; reopen record kept; hold reconcile refused: <cause>`).
At step `recovery` a pending public secret closed ingress. At step `secrets` it
reads
`ingress close failed: projection mode unreadable; no hold set; reopen record kept`
(a rotation, including the corpus and frameworks `prepare`, whose release result
carries the same text). At step `activate` the message is the same outcome, or
the activation error follows it as
`ingress close failed: projection mode unreadable; no hold set; reopen record kept; <activation error>`.
`projection mode unreadable; edges stopped` alone is the message only when a
hold was already on disk and the stop is proven. At step `secrets` the reason
then follows it, as `projection mode unreadable; edges stopped; <name>: <code>`,
or with the partition named first when a rotation failed:
`projection mode unreadable; edges stopped; portal: <name>: <code>` or the same
with `connector:`. In every case the run stopped the edges, wrote the `opening`
record when no deploy hold existed and set no hold, because the mode might be
`enabled`, where only owned admission may clear one.

The reader needs all of this, so check each item:

```sh
sudo stat -c '%U:%G %a %F' / /srv /srv/trachuan /srv/trachuan/state \
  /srv/trachuan/state/ingress-capability.json
```

- `/`, `/srv`, `/srv/trachuan` and `/srv/trachuan/state` are directories owned
  by root with group root (gid 0), and neither group nor others may write (`755`
  or stricter).
- `ingress-capability.json` is a regular file, not a link, owned by root, with
  mode exactly `644`, at most 4096 bytes, holding a valid capability record.

The next run with a readable mode removes the record in `enabled` mode, or sets
the hold and reopens through the verified path in `legacy` mode.

## Failures at step `activate`

An activation that cannot close ingress fails with
`ingress close failed: <outcome>`, or
`ingress close failed: <outcome>; <activation reason>` when the activation
failed first (outcomes under [step `holds`](#failures-at-step-holds)). When the
outcome has no words, because a hold was already on disk and the stop is proven,
the message is the activation reason alone, or the closer's own name alone:
`deploy hold unavailable`, `edge stop failed`, `edge stop unproven` or
`projection mode unreadable; edges stopped` (the residual and the
unreadable-mode recovery above). A rollback that fails ends the journal
`stopped` with `ingress close failed: <outcome>; <rollback error>` when the
close left something wrong, else with the rollback error; when the close was the
only failure and left no outcome to word, the closer's own text comes first,
before the rollback error. A rollback whose reopen the gate refused ends
`rolled_back` with `ingress stays closed: <reason>`, for an owner-held reason
and for an updater-state reason alike. An activation that failed only because
ingress could not close, followed by a rollback that reopened Caddy, ends
`rolled_back` with `ingress reopened by the rollback`; nothing more to do. When
the rollback opened Caddy but a later part of it failed (for example its state
commit), the run closes again and ends `stopped` with the error alone when the
gate is open, with `<error>; ingress stays closed: <reason>` when the gate
refuses for an updater-state reason, and with the error alone plus the warning
`ingress stays closed: <reason>` at step `ingress` when the refusal is
owner-held. Caddy stays down in all three because the journal is `stopped`
([when the updater stops](deploy.md#when-the-updater-stops) says how to fix
forward); the next run repeats the stopped result. The result describes the end
of the run: a close that a later reopen superseded leaves no closing text.

An interrupted activation that the next run start recovers (step `recovery`)
ends `stopped` with `ingress close failed: <outcome>; <rollback error>` when its
rollback failed and a close left something wrong, else with the rollback error.
When its rollback succeeded but the gate refused the reopen, it ends
`rolled_back` with
`interrupted activation recovered; ingress stays closed: <reason>` for an
updater-state reason. For an owner-held reason the message stays
`interrupted activation recovered`, and the reason is only a warning at step
`ingress`.

## Reopen failures at step `ingress`

A failed reopen reports `ingress reopen failed; <state>: <cause>` at step
`ingress`, exit 1. Its failure path has already set the hold where it could and
stopped the edges. Fix the named cause in every case; the state says what else
to do.

- `deploy hold kept`: the hold is in place and the edges are stopped. The next
  run whose journal is finished or absent reopens Caddy through the verified
  path.
- `edges stopped without a hold; reopen record kept`: the hold could not be set,
  but the `opening` record reads back, so the next run sets the hold and
  reopens. Check the hold paths as in
  [deploy hold unavailable](#deploy-hold-unavailable) above.
- `edges stopped without a hold or a reopen record`: nothing tells a later run
  that a reopen is owed. After the fix, run
  `sudo /usr/local/libexec/trachuan/trachuan-deploy hold set deploy`; the next
  run reopens through the verified path.
- `ingress may be open unverified`: the stop after the failure was not
  confirmed, so Caddy may serve without verification. As `trachuan`, check
  `systemctl --user show -p ActiveState --value trachuan-caddy.service`. To
  close it, run
  `sudo /usr/local/libexec/trachuan/trachuan-deploy hold set deploy`, which
  stops Caddy and the connector and exits nonzero until both are proven stopped;
  the next run then reopens through the verified path.

## A run that ends with an unclean close

When the last close of a run left something wrong and no later Caddy start
superseded it, the run exits 1, and a result that would have been `ok`,
`verified`, `current` or `skipped` becomes `failed` at step `ingress`. The
message is the result's own text led by the outcome, for example
`ingress close failed: ingress hold failed; reopen record kept; backup cancellation unconfirmed; retry later`
for a skipped backup. A `failed`, `stopped` or `rolled_back` result keeps its
status and only its message is led (a `stopped` status that a later run repeats
exits 1, because the corpus and frameworks phases refuse a stopped journal; a
repeated `rolled_back` status exits 0 when that run made no close of its own
that left something wrong); in `release.json` a `waiting` status stays, its
message is led, and the main result carries the failure. A success result that
also carries an ingress line becomes `failed` at step `ingress` with that line
led, for example
`ingress close failed: <outcome>; ingress stays closed: election`. If the led
result is too large to store, `result.json` reads `failed` at step `result` with
`result too large`, and the run still exits 1. Follow the sections for the
outcome's parts under [step `holds`](#failures-at-step-holds); Caddy stays
closed until a later run reopens it through the verified path.

A contract failure at step `configuration` whose host the updater could not
build reads
`ingress close failed: ingress hold failed; configuration or state invalid; bootstrap may be required`:
no close could run, so no deploy hold was set and Caddy may still serve. Fix the
mode file and state as in
[when the updater stops](deploy.md#when-the-updater-stops), and to keep Caddy
closed meanwhile follow [keep Caddy closed](deploy.md#keep-caddy-closed).

## An unsafe ingress runtime directory

### `unsafe ingress runtime directory; ingress stays closed: election`

The run fails at step `ingress` with this reason when `/run/trachuan-ingress` is
not root-owned or is writable by group or others. Each run then reads the reopen
record as `unsafe`, sets the deploy hold, stops Caddy and the connector and logs
the warning `edges stopped: unfinished reopen`; the Caddy gate refuses a start
anyway, because the election under that directory cannot be read. Check
`sudo ls -ld /run/trachuan-ingress`. Fix the directory first:
`sudo chown root:root /run/trachuan-ingress` and
`sudo chmod 755 /run/trachuan-ingress`. The next run reads the record, reopens
Caddy and returns to `current`. Clear the hold by hand only after that fix:
`hold clear deploy` against the unsafe directory refuses with
`deploy: hold clear deploy refused: reopen record not removable: <cause>; nothing written`,
changes nothing and exits 1, so the hold stays.
