# Backup encryption runtime

Design addition to the approved [encryption design](backups-encryption.md). This
note owns configuration, secret names, selection and writer enforcement. It does
not authorize a production cutover. [Recovery](backups-encryption-recovery.md)
owns recovery coverage and proofs.

## Generation configuration

A generation ID is a three-digit string: `000` is the existing plaintext
repository, `001` is the first encrypted repository. Later IDs increase without
reuse through `999`; exhaustion requires a new contract. Only IDs registered in
the writer record are accepted. A repository index is temporary, never an ID.

| Generation  | Bucket                     | Cipher        |
| ----------- | -------------------------- | ------------- |
| `000`       | `trachuan-backups`         | `none`        |
| `001`       | `trachuan-backups-enc-001` | `aes-256-cbc` |
| Later `NNN` | `trachuan-backups-enc-NNN` | `aes-256-cbc` |

All generations use stanza `trachuan`, repository path `/pgbackrest/trachuan`,
region `ap-singapore-1` and endpoint
`axj58m4cpgbr.compat.objectstorage.ap-singapore-1.oraclecloud.com`. The enabled
`/etc/pgbackrest/pgbackrest.conf` contains common settings and the `[trachuan]`
database section, with no repository options. Keep the existing retention,
compression, process, TLS and WAL queue rules in [backups](backups.md).

`pgbackrest-entrypoint.sh` renders exactly one `[global]` include at
`/run/pgbackrest/conf.d/secret.conf`, on private tmpfs, UID/GID `999:999`, mode
`0600`; its directories are `0700`. Render it atomically before running any
pgBackRest command or PostgreSQL. Reject other `.conf` files in that include
directory. Set `PGBACKREST_CONFIG=/etc/pgbackrest/pgbackrest.conf` and
`PGBACKREST_CONFIG_INCLUDE_PATH=/run/pgbackrest/conf.d`; only paths, never
secret values, enter the environment. [Configuration][configuration] ·
[Cipher][cipher]

For each selected index `N`, render these exact keys. Secret-valued entries come
only from the selected mounts.

| Keys                                                | Values                                      |
| --------------------------------------------------- | ------------------------------------------- |
| `repoN-type`, `repoN-s3-key-type`                   | `s3`, `shared`                              |
| `repoN-s3-endpoint`, `repoN-s3-region`              | Endpoint and region above                   |
| `repoN-s3-bucket`, `repoN-path`                     | Selected generation's bucket and path       |
| `repoN-s3-uri-style`, `repoN-storage-verify-tls`    | `path`, `y`                                 |
| `repoN-cipher-type`                                 | Selected generation's cipher                |
| `repoN-cipher-pass`                                 | Matching passphrase; omit the key for `000` |
| `repoN-s3-key`, `repoN-s3-key-secret`               | Selected reader or writer pair              |
| `repoN-retention-full-type`, `repoN-retention-full` | `time`, `30`                                |

Keep `pg1-path=/var/lib/postgresql/18/docker` and
`pg1-socket-path=/var/run/postgresql` in `[trachuan]`; recovery overrides those
paths with its isolated mounts. Every command passes `--stanza=trachuan`. Clear
inherited repository, stanza and configuration overrides before applying these
trusted paths and selections. Reject configuration or command arguments that add
a repository or change a generation binding.

## Secret delivery

Vault names and Podman names are identical. Mount each selected name at
`/run/secrets/<name>` with UID/GID `999:999`, mode `0400`, type `mount`. Secret
references have exactly `name`, `ocid` and `version`: the expected name, secret
OCID and positive integer version number. Fetch that OCID and version, never
`CURRENT`, `LATEST` or a name's newest version. Validate the returned version
before replacing a Podman secret. [Vault retrieval][vault]

| Generation and purpose          | Names                                                             |
| ------------------------------- | ----------------------------------------------------------------- |
| `000` writer, existing identity | `backup_s3_key`, `backup_s3_key_secret`                           |
| `000` reader                    | `backup_repo_reader_000_key`, `backup_repo_reader_000_key_secret` |
| `NNN` encrypted writer          | `backup_repo_writer_NNN_key`, `backup_repo_writer_NNN_key_secret` |
| `NNN` encrypted reader          | `backup_repo_reader_NNN_key`, `backup_repo_reader_NNN_key_secret` |
| `NNN` encrypted passphrase      | `backup_repo_cipher_NNN`                                          |

The first encrypted names substitute `001` literally. Separate OCI IAM users
`trachuan-backup-NNN-writer` and `trachuan-backup-NNN-reader` receive only that
bucket's permissions; generation `000` keeps its existing writer identity. The
writer can list, read, create, overwrite and delete for backup and expiry. The
reader can list and read only, including WAL, with no multipart or object
write/delete permissions. Prove the denied operations on synthetic storage.

The writer container mounts the writer pairs and passphrases for its exact
writer set. Monthly restore mounts only its chosen reader pair and passphrase.
Setup mounts only its chosen writer pair and passphrase, with live `pg_control`
read-only. No repository-only helper mounts database passwords. A plaintext
helper never mounts a cipher secret. Retired readers and cipher keys are fetched
only for an explicitly authorized recovery, not periodic reconciliation.

Validate passphrases as exactly 64 lowercase hex bytes, without a newline.
Validate S3 values as nonempty single-line values with no surrounding whitespace
or control characters. Never print rejected bytes. A failed fetch preserves the
running secrets and raises `secrets_failed`; an incomplete pending replacement
holds ingress. Startup with missing, invalid or mismatched mounts fails. The
updater records a replacement only after container recreation and decryptability
checks. [Custody and removal](backups-encryption.md#passphrase-custody)

## Reconciled secret state

Root owns `/var/lib/trachuan-deploy/secrets-state.json`, mode `0600`. The
enabled format has exactly `version`, `reconciled`, `pending`, `last_success_at`
and `held`. `version` is integer `2`; `last_success_at` is UTC or null. `held`
records whether ingress was already held before this batch, as a boolean. Both
maps use allowed secret names as keys. Every entry is exactly
`{"ocid":"<secret OCID>","version":N}`, with the reference's OCID and positive
integer version, excluding booleans. Reject unknown/duplicate keys, malformed
entries and pending retired names.

Skip a replacement only if the desired and fetched OCID/version both equal the
reconciled entry, no pending entry exists, and the Podman secret and required
derived secrets exist. Verify fetched `secret_id` and `version_number`; changing
OCID forces replacement even with the same name, version or value. Recreate and
check all consumers, including pinned repository decryptability, before marking
the new identity reconciled. [Vault response][vault-response]

Before replacing any Podman secret, atomically save and fsync every batch target
as `pending[name]={"ocid":"<secret OCID>","version":N}`, preserving the previous
reconciled entries. Pending work holds ingress and retries after interruption;
it cannot be cleared by secret existence alone. A pending identity that differs
from the approved reference blocks activation until the coordinator resolves it.
After all consumers pass, one synced atomic write moves pending entries to
reconciled, clears pending, resets `held` to false, sets the UTC success time
and releases only a hold this batch acquired.

Legacy JSON has exactly `versions`, `pending`, `last_success_at` and `held`; its
maps contain name-to-positive-integer-version entries. Decode those identities
as unknown in memory, never infer an OCID from the current reference. Before
enablement, preserve the exact legacy serialization. After the floor gate,
refetch and replace every required legacy secret; persist fetched targets as
version-2 pending entries before replacement, with unknown reconciled entries
omitted and `last_success_at=null`. Legacy pending work keeps ingress held
throughout; retired or unresolvable pending names fail closed.

## Durable writer record

Root owns `/var/lib/trachuan-backup/` (`0755`) and `writer.json` (`0644`). The
record contains references, not secret values. Bind-mount the file read-only at
`/run/pgbackrest/writer.json`. Keep it outside restored data and release
bundles. The owner inventory includes a recovery copy of this record and the
separate coverage proofs. Only a root coordinator operation under the deploy and
backup locks may update it, using atomic replacement and file and directory
fsync. Recreate the container after replacement; a bind mount can still name the
old inode.

Version 1 JSON has exactly these top-level keys; reject duplicate or unknown
keys, nulls except those named below, wrong types, symlinks and nonregular
files. Bound the file to 64 KiB. Integer fields exclude booleans.

| Key           | Contract                                                       |
| ------------- | -------------------------------------------------------------- |
| `version`     | Integer `1`                                                    |
| `revision`    | Positive integer; increases on every update                    |
| `image_floor` | Positive Images sequence; never decreases                      |
| `phase`       | `single` or `overlap`                                          |
| `current`     | Registered generation selected for scheduled backups           |
| `previous`    | Distinct registered generation in overlap; otherwise null      |
| `transition`  | Exactly `from`, `to` generation IDs in overlap; otherwise null |
| `retired`     | Unique generation IDs; append only; never writable again       |
| `generations` | Map from registered generation IDs to records below            |
| `spool_epoch` | Fresh 32 lowercase hex characters for each writer-set change   |

Each generation record has exactly `bucket`, `path`, `stanza`, `cipher_type`,
`cipher_secret`, `writer_key`, `writer_key_secret`, `reader_key` and
`reader_key_secret`. The first four match the generation table and shared
settings. Each secret field is the pinned reference above; `cipher_secret` is
null only for `000`. Retain generation records after retirement. Never change a
registered bucket, path, stanza or cipher, or reuse its passphrase for another
generation. S3 rotation can update pinned credential references. Replacing a
Vault reference for the same cipher requires the escrow/decryptability proof in
[key loss](backups-encryption.md#key-loss-and-rotation).

In `single`, the writer set is exactly `current`. In `overlap`, it is exactly
`current` plus `previous`, with `transition.from=previous` and
`transition.to=current`. Neither writer may be retired. Allowed changes are A
alone to approved A+B; A+B to B alone, retiring A; or an explicit overlap abort
to A alone. A single-to-single replacement requires the production restore hold
and the recovery boundary or accepted gap. Preserve all retirements and the
maximum floor on abort, recovery and later rotations. Inventory and credential
updates cannot change the writer set.
[Cutover](backups-encryption.md#cutover-and-retention)

Root also owns `/var/lib/trachuan-backup/enrolled` (`0644`), containing exactly
`1\n`; mount it read-only at `/run/pgbackrest/enrolled`. The root deploy state
carries `backup_writer_version=1`. Follow the
[durable enrollment order](backups-encryption-recovery.md#enrollment-and-interruption-recovery)
before writing either marker or the initial `single` record for `000`. Neither
deployment nor recovery removes enrollment. Missing deploy state is the existing
lost-state stop. Bootstrap recovers the owner's last known floor and writer
record before starting a writer.

The enrollment order installs startup and job commands with `--require-enrolled`
and removes the hardcoded plaintext repository from their configuration before
the first enrollment write. Missing or ambiguous markers or records then fail
closed, even when both files are lost. Only configuration rendered before
enrollment has a legacy plaintext path. A valid record may still explicitly
select `000` before or during overlap; no failure path may infer it. Retained
compatible bundles must render this same enrolled configuration on rollback or
recovery.

`select_runtime` in `backup_writer.py` is the one guard and selector shared by
startup, jobs, restore-check and the updater. It checks enrollment, record
invariants, exact repository/secret bindings and spool epoch. The root updater
also cross-checks its enrollment field and candidate sequence against both
stored floors before secret reconciliation, installation, rollback or recovery.
The startup/job guard enforces the record's image floor using verified installed
image metadata; it need not read root-private deploy state. Verify pgBackRest
2.60.1 in every executing image. A mismatch holds ingress and refuses startup or
commands. Guard failure never acknowledges or discards queued WAL. No stale
bundle or secret reconciliation may rewrite the record to fit itself.

## Explicit command selection

The entrypoint accepts `--mode=writer|setup|reader`, followed by `--` and the
command. `setup` and `reader` require `--generation=NNN`; `reader` also requires
`--attempt=<32 lowercase hex characters>`. Only writer mode may start the live
cluster. Retain the old invocation only before enrollment during the bridge.

| Mode            | Repository mapping and use                                                                          |
| --------------- | --------------------------------------------------------------------------------------------------- |
| Writer, single  | `repo1=current`                                                                                     |
| Writer, overlap | `repo1=current`, `repo2=previous`                                                                   |
| Setup           | Chosen registered, unretired candidate as `repo1`; only `stanza-create --no-online`, before overlap |
| Reader          | Chosen registered generation as `repo1`, including a retired source                                 |

Scheduled full, diff, expiry, info and verify pass `--repo=1`; never expire
`repo2`. Annotate also requires an explicit index. `archive-push` and `check`
act on the exact entire writer configuration, without `--repo`. `archive-get`
and restore always pass `--repo=1` in a reader configuration. Never rely on
pgBackRest's first-repository fallback. [Multiple repositories][multi] ·
[Command behavior][commands] · [2.60.1 fix][release]

`restore-check.sh` reads `current` once under the backup lock, selects its
newest good label with reader credentials and passes that generation, label and
image to the locked helper. `backup-recover.sh` requires an explicit registered
generation, backup label, target and timeline from the inventory. A label alone
cannot select a repository. Both use the same one-repository configuration for
base restore and `restore_command`, preserving the include through WAL replay.

Set `PGBACKREST_SPOOL_PATH` to the selected private path. Writers use
`/srv/trachuan/data/pgbackrest/writer/<spool_epoch>`. Every change of writer
set, including abort, stops the previous writer and selects a new empty spool.
Readers use `/srv/trachuan/data/pgbackrest/recovery/<attempt>` for both base
restore and replay, UID/GID `999:999`, mode `0700`. Never mount a writer spool
in a reader. Delete the attempt spool on success, failure or abandonment.
[Spool isolation](backups-encryption-recovery.md#select-a-recovery-source)

## Results and logs

`deploy/host/backup_result.py` owns the atomic JSON result producer at
`/srv/trachuan/state/backup/<kind>.json`, where `kind` is exactly `full`,
`diff`, `verify`, `health` or `restore-check`. Database activation owns the
consumers in `deploy/host/metrics/publish-metrics.py` and
`deploy/host/watch/signals.py`. This file interface is their only backup
handoff; readers never scrape command output or the JSON-line log. Before
writers enable, accept the exact baseline shape in
[backups](backups.md#schedules-and-results) or that shape plus all four fields
below. Mixed or malformed shapes are unknown, never healthy; legacy files have
no generation attribution. The final log at `/var/log/trachuan/backup.log` adds
`kind` to the same result schema.

After enablement, each existing result and final JSON log line adds exactly
`generation`, `repository`, `writer_revision` and `repositories`. The first two
are the selected generation ID and its bucket, or null if selection failed;
`writer_revision` is the validated revision or null. `repositories` is an array
in index order for the repositories this operation checks, empty before
selection. Each entry has exactly `generation`, `repository`, `repo`, `status`,
`reason` and `wal_last_success_at`. `repo` is 1 or 2; statuses use
[backup statuses](backups.md#schedules-and-results); the WAL time is UTC or null
and advances only on verified success for that bucket. Non-health jobs check
only their selected repository. Health checks backup age for `current` and WAL
access for every writer separately, using each generation's reader configuration
and an empty probe spool; a cluster-wide archiver count cannot stand in for two
bucket observations. Aggregate failure or uncertainty keeps the existing
top-level failed/unknown behavior. Reset `last_success_at` when its selected
generation changes; never inherit plaintext success for a new encrypted
repository. Journald uses the same validated identifiers and reasons.

Extend the existing operation allowlist with `writer`, `config`, `secret` and
`archive-get`; extend categories with `invalid_state`, `generation_mismatch`,
`floor`, `missing_secret` and `invalid_secret`. Failure reasons remain
`operation=<allowed> category=<allowed>`, with the existing optional bounded
exit code. Never include exception text, raw subprocess output, config lines,
secret references or values in results or logs. Set `log-level-file`,
`log-level-console` and `log-level-stderr` to `off`. Capture subprocess output
on every path, including archive/replay commands; only parsed results and
allowlisted diagnostics may escape, regardless of upstream logging behavior.
Preserve fixed success reasons and validated numeric durations. Bound result/log
records to 64 KiB; reject rather than truncate invalid identifiers or reasons.

[configuration]: https://pgbackrest.org/configuration.html
[cipher]: https://pgbackrest.org/user-guide.html#quickstart/configure-encryption
[multi]: https://pgbackrest.org/user-guide.html#multi-repo
[commands]: https://pgbackrest.org/command.html
[release]: https://pgbackrest.org/release.html#2.60.1
[vault]:
  https://docs.oracle.com/en-us/iaas/tools/python/latest/api/secrets/client/oci.secrets.SecretsClient.html#oci.secrets.SecretsClient.get_secret_bundle
[vault-response]:
  https://docs.oracle.com/en-us/iaas/tools/python/latest/api/secrets/models/oci.secrets.models.SecretBundle.html
