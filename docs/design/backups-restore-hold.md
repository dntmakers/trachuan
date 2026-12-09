# Restore ingress hold

Part of [backups](backups.md#production-restore).

Before replacing production data, the restore operator disables the deploy and
backup timers, waits for their services to stop, holds the backup lock
(`/srv/trachuan/state/backup/backup.lock`) for the whole replacement and runs
`trachuan-deploy hold set restore`, which atomically writes
`/srv/trachuan/state/restore-hold`, syncs the file and parent directory and
stops the edges. It takes only the holds lock, never the backup lock. The
root-owned hold records the restore attempt and lives outside the restored data
directory. Stop serving listeners and confirm in-flight requests have drained
before touching data. Only operator-controlled loopback recovery and readiness
traffic can run while the hold exists.

Caddy and every other listener that can serve restored data or accept restored
credentials must check the hold before startup, including after reboot. While
the hold exists the updater defers deploy, secret and corpus activations, prune
and journal recovery (which can stop services and restore PostgreSQL, so a
restore must not be raced by it), and leaves the hold in place on every path,
including rollback and recovery. A run that finds the backup lock busy exits 0
without a result, which the operator's held lock relies on. Only the restore
operator may run the scoped recovery activation in
[production restore](backups.md#production-restore). The updater's `deploy-hold`
has a separate lifecycle. Require a release with the restore hold guards, and a
rollback floor that preserves them, before replacing data. If a listener or
updater cannot check the hold, it keeps ingress closed. The
[admin portal](admin-portal.md#ingress-holds) mirrors this canonical hold in
`/srv/trachuan/state/holds` without changing its owner, path or lifecycle.

Only the restore operator may clear the hold after confirming the fence
committed for this restore attempt, the release checks passed and loopback
readiness passed. A failure, interruption or reboot leaves the hold in place. If
completion is uncertain, rerun the fence and readiness under the hold. On a
synthetic deployment, reboot immediately after promotion and before the fence
commits. Attempt a listener start and updater run, and verify a session and
entitlement restored from before their revocation cannot be served. Complete the
fence and readiness under the hold, clear it as the operator, and verify ingress
opens with both still revoked.
