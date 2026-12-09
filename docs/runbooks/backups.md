# Back up and restore PostgreSQL

pgBackRest on the [production host](host.md), as designed in
[backups](../design/backups.md). Commands run as the `trachuan` user unless
marked root:

```sh
sudo -u trachuan -i
export XDG_RUNTIME_DIR=/run/user/$(id -u)
```

## First setup

The Podman secrets `backup_s3_key` and `backup_s3_key_secret` exist, the image
in `images.env` is `trachuan-postgres` with pgBackRest, and `install.sh` has
run. Restart PostgreSQL so it starts archiving, then create the stanza and prove
the repository before the first backup:

```sh
systemctl --user restart trachuan-postgres
podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh
podman exec trachuan-postgres pgbackrest --stanza=trachuan stanza-create
podman exec trachuan-postgres pgbackrest --stanza=trachuan check
systemctl --user start trachuan-backup-full.service
systemctl --user list-timers 'trachuan-backup-*'
```

`check` forces a WAL switch and confirms that the segment reached the bucket.
Record the time of the first full backup and the bucket size after it.

## Results

Each unit writes `/srv/trachuan/state/backup/<unit>.json` (`full`, `diff`,
`verify`, `health`, `restore-check`) and one journald line per change. Each
final result also appends one JSON line to `/var/log/trachuan/backup.log`,
shipped to OCI Logging. Read them with:

```sh
for f in /srv/trachuan/state/backup/*.json; do echo "$f"; cat "$f"; echo; done
journalctl --user -u 'trachuan-backup-*' --since today
tail -n 20 /var/log/trachuan/backup.log
podman exec trachuan-postgres pgbackrest --stanza=trachuan info
```

No file means the unit never ran; `running` past the unit's deadline means it
crashed or hung; `failed` and `unknown` carry a `reason`. The metrics publisher
reads `status` and `last_success_at`; leave the files' mode and ACL alone. Only
health can be `skipped`: another backup or the updater holds the lock. Other
units record `running` with reason `waiting for backup lock` while they wait.
Waiting counts toward their deadline; lock expiry records `failed` and sets that
job's `backup_failed` metric to 1. Command output is withheld from result
reasons and the JSON log.

## Recover a missed backup

Read `full.json` and `diff.json` and check `last_success_at`. If a full has ever
succeeded, start a differential:

```sh
systemctl --user start --no-block trachuan-backup-diff.service
journalctl --user -fu trachuan-backup-diff.service
```

Use `trachuan-backup-full.service` in both commands when no full has succeeded.

The unit waits for any backup or deployment to release the lock. Confirm `ok`
and a new `last_success_at` in the selected result file after completion. Do not
remove `backup.lock` or `active-job`.

## After a corpus release activation

Take a full backup so the following differentials do not each carry the new
corpus database:

```sh
systemctl --user start trachuan-backup-full.service
```

## Archiving outage

When `health.json` reports archiving failing or `pg_wal` above 10 GB:

1. Find the cause:
   `podman exec trachuan-postgres pgbackrest --stanza=trachuan check` and
   `journalctl --user -u trachuan-postgres --since -1h`. Usual causes are a
   rotated or revoked customer secret key, an Object Storage outage or the
   bucket policy.
2. Restore access. WAL waits in `pg_wal` and is pushed once archiving works;
   nothing is lost while the data volume has space (`df -h /srv/trachuan/data`).
3. Only if the volume is about to fill and access cannot be restored in time,
   the owner may accept a point-in-time recovery gap through a reviewed Quadlet
   change. The current
   [PostgreSQL unit](../../deploy/host/quadlet/trachuan-postgres.container)
   passes `archive_command` with `postgres -c`, which `ALTER SYSTEM` cannot
   override. In its `Exec` line, replace only
   `-c "archive_command=pgbackrest --stanza=trachuan archive-push %%p"` with
   `-c archive_command=/bin/true`; preserve every other argument. Hold the
   updater and backup jobs, render the reviewed unit, reload the user manager
   and recreate PostgreSQL. Verify `SHOW archive_command` returns `/bin/true`
   and that the `.ready` archive queue drains. Record and alert on the accepted
   gap.
4. Once access returns, reverse that exact `Exec` change, render, reload and
   recreate PostgreSQL again. Verify `SHOW archive_command` returns
   `pgbackrest --stanza=trachuan archive-push %p`, run `pgbackrest check`,
   require the WAL queue to drain and take a full before resuming scheduled jobs
   or claiming new PITR coverage. The
   [outage contract](../design/backups-encryption.md#archiving-outage) owns the
   hold and recovery requirements. Before using this procedure, check the
   deployed override and the hold and restart steps against the current host
   bundle.

## Rotate the backup key

Create a new customer secret key for the backup user, replace both Podman
secrets, restart PostgreSQL, run `check` and a differential backup, then revoke
the old key in OCI.

## Restore production

The restore runs under the
[restore ingress hold](../design/backups-restore-hold.md). The design requires
the updater to defer every activation, prune and journal recovery while the hold
exists, but the code today gates only image activation and public secret
replacement: corpus activation, corpus prune and journal recovery (which can
stop services and restore PostgreSQL) do not check the hold. So the disabled
timers and the held backup lock below are what protect the restore; do not skip
either.

Use two shells. The admin shell runs every `sudo` command and the system units.
The `trachuan` shell (`sudo -iu trachuan`, with `XDG_RUNTIME_DIR` set as in
[keep Caddy closed](deploy.md#keep-caddy-closed)) runs every `systemctl --user`
command and the `podman` commands below. Never run `systemctl --user` in the
admin shell: it asks the wrong user manager and prints `inactive`, a false idle.
Do the steps in this order.

1. Stop the schedulers and wait until their services are idle. In the admin
   shell: `sudo systemctl disable --now trachuan-deploy.timer`, then
   `systemctl is-active trachuan-deploy.service`. In the `trachuan` shell:

   ```sh
   systemctl --user disable --now trachuan-backup-full.timer trachuan-backup-diff.timer trachuan-backup-verify.timer trachuan-backup-health.timer trachuan-backup-restore-check.timer
   systemctl --user is-active trachuan-backup-full.service trachuan-backup-diff.service trachuan-backup-verify.service trachuan-backup-health.service trachuan-backup-restore-check.service
   ```

   Every service must print `inactive` or `failed`; wait for a running one to
   finish. A unit started while the lock is held waits for it (health skips) and
   runs once it is released, so only disabled timers keep backups out.

2. Take the backup lock in a transient unit, so a dropped shell cannot release
   it. Run `sudo stat -c '%U:%G %a' /srv/trachuan/state/backup/backup.lock`: it
   must print `trachuan:trachuan 600`. Stop if the file is missing; `install.sh`
   creates it, so reinstall the host ([reinstall](reinstall.md)). Never let
   `flock` create it: a file owned by root would stop the backup units, which
   open it as `trachuan`. Then run
   `sudo systemd-run --unit=trachuan-restore-lock flock --nonblock --conflict-exit-code 75 /srv/trachuan/state/backup/backup.lock sleep infinity`.
   If `systemctl is-active trachuan-restore-lock` does not print `active`, a job
   holds the lock (exit 75): run
   `sudo systemctl reset-failed trachuan-restore-lock` and go back to step 1.
   Updater runs that find the lock busy exit 0 at once.
3. Set the hold:
   `sudo /usr/local/libexec/trachuan/trachuan-deploy hold set restore` until it
   exits 0. It stops Caddy and the connector and keeps them closed across
   reboot; [keep Caddy closed](deploy.md#keep-caddy-closed) explains the rerun
   rule.
4. Immediately before the destructive commands, require
   `systemctl is-active trachuan-restore-lock` to print `active`. Replace the
   data:

```sh
systemctl --user stop trachuan-caddy trachuan-web trachuan-server
systemctl --user stop trachuan-postgres
podman run --rm --network=host --user=999:999 \
  --volume /srv/trachuan/data/postgres:/var/lib/postgresql:Z,U \
  --volume /etc/pgbackrest/pgbackrest.conf:/etc/pgbackrest/pgbackrest.conf:ro,z \
  --volume /srv/trachuan/host/pgbackrest-entrypoint.sh:/usr/local/bin/pgbackrest-entrypoint.sh:ro,z \
  --mount=type=tmpfs,destination=/run/pgbackrest,tmpfs-mode=0700,U=true,noexec,nosuid,nodev \
  --env PGBACKREST_CONFIG_INCLUDE_PATH=/run/pgbackrest/conf.d \
  --secret=backup_s3_key,type=mount,uid=999,gid=999,mode=0400 \
  --secret=backup_s3_key_secret,type=mount,uid=999,gid=999,mode=0400 \
  --entrypoint /usr/local/bin/pgbackrest-entrypoint.sh "$POSTGRES_IMAGE" \
  --repository-only pgbackrest --stanza=trachuan --delta restore
systemctl --user start trachuan-postgres
podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh
```

Add `--type=time --target='<timestamp>'` to the restore for a point in time;
`POSTGRES_IMAGE` is the reference in `/srv/trachuan/host/images.env`. Wait until
`SELECT pg_is_in_recovery()` returns false. Run migrations with the pinned
server image through the host's migration unit first:

```sh
systemctl --user restart trachuan-migrate.service
```

Require a zero exit status before running the fence. Use `restart` because the
unit has `RemainAfterExit=true`; `start` could skip migrations after a restore.
The unit uses the server image pinned in `/srv/trachuan/host/images.env`, the
auth database secret and the host's PostgreSQL authentication check. Run the
fence with that same image as `SERVER_IMAGE`:

```sh
podman run --rm --network=host --user=65532:65532 \
  --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  --secret=server_auth_database_url,type=env,target=SERVER_AUTH_DATABASE_URL \
  "$SERVER_IMAGE" admin restore-fence
```

Require a zero exit status before continuing. The command increments every
account's `auth_epoch`, revokes all credentials and outstanding login proofs,
and revokes every live framework entitlement with reason `restore`, with one
audit event per entitlement, in one committed transaction. Running it again is
safe: epochs advance again, with no duplicate revocation events. The operator
must allow entitlements again from the event history. Start `trachuan-server`
and `trachuan-web`,
[prewarm](corpus-restore-manual.md#prewarm-a-corpus-database) the active corpus
database and check `curl --fail http://127.0.0.1:8080/readyz`. Then finish. In
the admin shell read the ingress mode first:
`sudo python3 -I -c 'import json; print(json.load(open("/srv/trachuan/state/ingress-capability.json"))["mode"])'`.
It is `legacy` or `enabled`; with any other value, or no file, stop and follow
[deploy holds](deploy-holds.md): Caddy stays closed.

1. Admin shell:
   `sudo /usr/local/libexec/trachuan/trachuan-deploy hold clear restore`;
   require exit 0. On failure it prints `deploy: hold failed: <cause>` and exits
   1, and the hold stays: fix the cause and run it again. The Caddy gate refuses
   a start while the hold exists, so clear it first.
2. In `legacy` mode, start Caddy by hand in the `trachuan` shell:
   `systemctl --user start trachuan-caddy`, then require
   `systemctl --user is-active trachuan-caddy` to print `active`; a start the
   gate's `ExecCondition` skips does not fail the unit. In `enabled` mode never
   start it by hand (the gate skips it with exit 75): the updater run in step 4
   reopens it.
3. Admin shell: release the backup lock with
   `sudo systemctl stop trachuan-restore-lock`.
4. Enable the timers again, last, because `Persistent=true` backup timers start
   any missed backups at once and the deploy timer starts an updater run at
   once. In the admin shell:
   `sudo systemctl enable --now trachuan-deploy.timer`. In the `trachuan` shell:

   ```sh
   systemctl --user enable --now trachuan-backup-full.timer trachuan-backup-diff.timer trachuan-backup-verify.timer trachuan-backup-health.timer trachuan-backup-restore-check.timer
   ```

   In `enabled` mode, wait for the updater run to finish and require
   `systemctl --user is-active trachuan-caddy` to print `active` in the
   `trachuan` shell; otherwise read `result.json` and
   [deploy holds](deploy-holds.md).

The watch signal `deploy result stale` is indeterminate while the deploy timer
is disabled and measures from the moment it is enabled again, but the "deploy
not confirmed" email can arrive after about 70 minutes without a successful run.

Before the one-hour RTO is claimed, rehearse this procedure once into a scratch
directory and port on the host (never the live data directory), time each step,
and record the total here.
