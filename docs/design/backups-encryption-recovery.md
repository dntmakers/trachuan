# Encrypted backup recovery

Proposed recovery design for
[client-side backup encryption](backups-encryption.md). The
[backup runbook](../runbooks/backups.md) owns the procedure after approval.

## Select a recovery source

Choose an explicit registered generation, backup label, target and timeline from
the recovery inventory. `backup-recover.sh` uses the
[runtime selector](backups-encryption-runtime.md#explicit-command-selection)
under the backup lock; it never chooses a repository from the label or falls
back to another generation. A frozen or active repository can serve a target
within its recorded coverage. Supply that repository's config and bucket-scoped
read-only credentials to both `restore` and the PostgreSQL `restore_command`.
For `aes-256-cbc`, supply the exact Vault passphrase version or matching escrow
copy. For the plaintext generation, set `repo1-cipher-type=none` and use only
the bucket read credentials. Leave `repo-cipher-pass` unset and omit its secret
mount. Keep the selected secret include through replay. Require both the backup
and WAL in the selected repository. Stop if readability or coverage cannot be
established. [pgBackRest restore][restore] · [Repository cipher options][cipher]
· [PostgreSQL continuous archiving][postgres-pitr]

Every recovery attempt gets its own empty spool with a unique path. Mount it at
the same path and set `PGBACKREST_SPOOL_PATH` for base restore and replay, even
if separate containers run them. Keep it private to UID 999 and remove it after
replay or on abandonment. Never mount the production writer spool in recovery.
pgBackRest clears only the stanza archive spool it sees during `restore`.
[pgBackRest spool option][spool] · [Pinned restore code][restore-source]

## Promote and resume archiving

Follow the [restore ingress hold](backups.md#restore-ingress-hold) for a
production restore. Keep scratch recovery isolated with `archive_mode=off`. In
production, use `archive_mode=on` with `archive_command` and `archive_library`
empty until the writer is ready, so PostgreSQL queues WAL after promotion.
Prepare a fresh writer repository for recovery from a frozen source. A timeline
chosen against a frozen archive can conflict with one already in the active
archive. Preserve old repositories for their timelines. For recovery from the
current writer, check the promoted timeline against that repository's history
before resuming writes. Enforce the
[forward-only writer mark](backups-encryption.md#cutover-and-retention) when
changing writers. Enable encrypted archiving and run `check`, then run
migrations and the restore fence, take the promoted cluster's first full, and
follow the [production readiness steps](backups.md#production-restore) before
reopening traffic. [PostgreSQL archiving settings][postgres-archive-settings] ·
[PostgreSQL timelines][postgres-timelines] · [pgBackRest WAL collision
checks][wal-source]

## Enrollment and interruption recovery

The bridge installs a persistent host-side `ExecStartPre` fence check for
`trachuan-postgres.service` and every `trachuan-backup-<kind>.service`, with
`kind` from the
[result interface](backups-encryption-runtime.md#results-and-logs). Keep these
administrator drop-ins under `/etc/systemd/user/`. They call `select_runtime`
through `/srv/trachuan/host/backup_writer.py` before any container starts; no
container mount or enrollment flag is needed to check the fence. A present,
unreadable or invalid `/var/lib/trachuan-backup/enrollment-hold` refuses
startup. The updater and installer honor the same fence before automatic
recovery or configuration replacement. Neither removes it or its drop-ins during
rollback.

After the enabling floor check, the coordinator follows this order under the
deploy and backup locks, with ingress held:

1. Verify the synced bridge fence checks are effective in every generated unit.
   Atomically write root-owned `enrollment-hold` (`0644`, exactly `1\n`) and
   sync the file and directory. Stop backup timers, jobs and PostgreSQL; confirm
   no backup, PostgreSQL or asynchronous archive process remains. A service stop
   or disabled timer alone is not a durable fence.
2. Install `--require-enrolled` startup/job commands, read-only `enrolled` and
   `writer.json` mounts, and repository-free common configuration. Sync every
   source unit, Quadlet, drop-in, configuration file and parent directory. Run
   `daemon-reload` and inspect the effective generated units for all guards,
   mounts and commands before any enrollment write. Quadlet regenerates units at
   boot, so changing only a generated `.service` is insufficient. [Quadlet
   generation][quadlet] · [Unit drop-ins][systemd-unit]
3. Sync `enrolled`, then `backup_writer_version=1` in deploy state, then the
   complete initial writer record. Each is an atomic write with directory sync.
   Keep the startup fence throughout; a partial enrollment cannot start a
   writer.
4. Validate the complete record, floor, pins, spool and effective units. Only
   then unlink `enrollment-hold` and sync its directory. Keep the permanent
   fence checks, enrollment mounts and required guard. Start PostgreSQL through
   that guard, prove decryptability and readiness, then restore timers and clear
   only this operation's ingress hold. Interrupted enrollment resumes under the
   fence; it never restores an implicit plaintext configuration.

On a synthetic deployment, kill the coordinator and reboot after fence sync,
writer shutdown, each source-unit/configuration replacement, daemon reload, each
of the three enrollment writes, final validation and fence removal. Before fence
removal, attempt boot, timer, manual and updater-recovery starts: no writer or
backup may start, including with the bridge's old Quadlet and no enrollment
mounts. Before the fence is established, assert no enrollment write occurred.
After removal, require only the recorded writer set. Delete or corrupt each
enrollment file, then both, reboot and repeat the starts; required guards must
refuse startup without falling back to plaintext. Verify WAL stays queued.

## Restore proof

- Replace a secret OCID while preserving its name and version, with equal and
  different values; require replacement and consumer recreation in both cases.
  Reject fetched OCID/version mismatches. Migrate legacy reconciled and pending
  records without inferring identities. Kill reconciliation after pending sync,
  secret replacement, consumer checks and the final state write. Prove pending
  work retries under the hold, stale credentials never pass and committed
  identities advance only after decryptability checks.
- Rehearse whole-cluster PITR before making the cutover forward-only. Use the
  pinned image, a private host scratch directory and socket, and a target after
  the selected full. Keep production mounts and application ingress out of the
  scratch restore. Recover the key from offline escrow, and repeat with Vault in
  a fresh container. Force a WAL switch after the target and prove `archive-get`
  uses the selected repository and PostgreSQL promotes at the target. Test the
  previous repository near the boundary from its recovery config. Prove one
  restore and WAL replay from the legacy plaintext bucket using read-only S3
  credentials without a `repo-cipher-pass` setting or secret mount. Run
  migrations, the auth restore fence and readiness in isolation. Remove restored
  data and the spool on every exit.
- With read-only S3 credentials, confirm raw encrypted metadata can be read,
  then prove pgBackRest cannot decrypt with a missing or incorrect passphrase.
  Require startup to fail when the encrypted secret mount is missing. Check both
  exit codes and the stanza status in `info` output.
- Use a synthetic cluster for exact PITR and post-promotion write proofs. Put
  distinct transactions before and after a named restore point. Seed the
  previous recovery's spool with invalid bytes under the exact segment name
  needed for the new recovery. Require `archive-get` to fetch that segment from
  the chosen bucket and verify which transactions survive. Prove `check` and a
  full after promotion from a frozen source, using a separately scoped writer in
  a private test bucket containing only synthetic data.
- Run the monthly auth restore with a distinct read-only S3 identity scoped to
  the active bucket. Its credentials allow list and read and exclude creation,
  overwrite and deletion. The container mounts only that pair and the matching
  passphrase. Verify the IAM separation with the same permission set on a
  synthetic repository. [OCI Object Storage permissions][oci-object-iam]
- Restore the first encrypted backup whose contents include the activated
  frameworks database, whether activation happens before or after the backup
  cutover. Check its schema and an index in isolation. Record only repository
  ID, backup label, target, timeline, stage durations, WAL lag and pass/fail.
  Include key recovery and readiness in the whole-cluster elapsed time before
  claiming the one-hour RTO. Keep account and framework row data out of
  evidence.

[restore]: https://pgbackrest.org/command.html#command-restore
[cipher]:
  https://pgbackrest.org/configuration.html#section-repository/option-repo-cipher-type
[spool]:
  https://pgbackrest.org/configuration.html#section-general/option-spool-path
[restore-source]:
  https://github.com/pgbackrest/pgbackrest/blob/release/2.60.1/src/command/restore/restore.c#L49-L52
[postgres-pitr]:
  https://www.postgresql.org/docs/18/continuous-archiving.html#BACKUP-PITR-RECOVERY
[postgres-timelines]:
  https://www.postgresql.org/docs/18/continuous-archiving.html#BACKUP-TIMELINES
[postgres-archive-settings]:
  https://www.postgresql.org/docs/18/runtime-config-wal.html#GUC-ARCHIVE-MODE
[wal-source]:
  https://github.com/pgbackrest/pgbackrest/blob/release/2.60.1/src/command/archive/push/file.c
[oci-object-iam]:
  https://docs.oracle.com/en-us/iaas/Content/Identity/Reference/objectstoragepolicyreference.htm
[quadlet]: https://docs.podman.io/en/v5.8.2/markdown/podman-systemd.unit.5.html
[systemd-unit]:
  https://www.freedesktop.org/software/systemd/man/latest/systemd.unit.html
