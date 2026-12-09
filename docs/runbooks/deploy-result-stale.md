# Read a deploy result stale alert

The watch sends "deploy result stale" when `trachuan-deploy.timer` is active and
`/srv/trachuan/state/deploy/result.json` has not been rewritten for over an hour
([the signal](../design/host-watch.md#signals)). Every updater run that gets its
locks rewrites that file, so the updater is blocked, not running or cannot
write. Check in this order.

1. A running backup or restore. Run
   `sudo sh -c 'grep -l "\"status\":\"running\"" /srv/trachuan/state/backup/*.json'`.
   A run that finds `/srv/trachuan/state/backup/backup.lock` held exits 0 and
   writes no result. Wait for the job to end, or for the restore
   ([restore production](backups.md#restore-production)) to finish; the alert
   clears with the first result written afterwards.
2. The updater journal:
   `sudo journalctl -u trachuan-deploy.service --since "3 hours ago"`.
   `deploy: result not written` and `deploy: unsafe deploy lock` go to stderr,
   so they are in the journal and not in `/var/log/trachuan/deploy.log`.
   - `deploy: result not written: <reason>: <path>`,
     `result written but not synced`, `log not written` or
     `log written but not synced`: free the disk or fix the path as in
     [when the updater stops](deploy.md#when-the-updater-stops).
   - `deploy: unsafe deploy lock`: `/run/trachuan-deploy.lock` is not a root
     `0600` regular file; the repair is in the same section.
   - `Condition check resulted in ... being skipped`:
     `/etc/trachuan/deploy-mode` is gone, so every run is skipped. Write the
     mode as in [activate](deploy.md#activate).
   - A run started and ended with a timeout: it hit the unit's 60 minute limit.
     Read the last lines of `/var/log/trachuan/deploy.log` for the step it was
     in.
3. `systemctl is-active trachuan-deploy.timer`. If it is `inactive` and no hold,
   restore or bootstrap explains it, run
   `sudo systemctl enable --now trachuan-deploy.timer`. The watch stays silent
   while the timer is stopped; only the "deploy not confirmed" email covers it.
