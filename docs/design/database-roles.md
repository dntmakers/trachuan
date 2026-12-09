# Database roles

Proposed. Separate restore owners by corpus kind; give `serve` a DML-only login
and the [portal](admin-portal.md) a narrow pool. Protect existing history and
release pointers from server compromise. Keep the checks for
[law](corpus-release-activation.md), [frameworks](frameworks-release-restore.md)
and [access](frameworks-access.md).

## Role and secret contract

| PostgreSQL role        | Scope                                                                                                                                     | OCI Vault and Podman secret                                               |
| ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| `activator`            | Own law release databases and their restored objects                                                                                      | `activator_db_password`                                                   |
| `frameworks_activator` | Own frameworks release databases and their restored objects                                                                               | `frameworks_activator_db_password`                                        |
| `auth_owner`           | Own `auth`, its application schema, tables, routines and Goose version table. Run migrations, host operations and administrative commands | `auth_db_password`, derived `auth_owner_database_url` for Go              |
| `auth_runtime`         | Run public `serve` queries in `auth` with the explicit grants below                                                                       | `auth_runtime_db_password`, derived `auth_runtime_database_url`           |
| `auth_admin_portal`    | Run portal-only queries in `auth`; owns no object                                                                                         | `auth_admin_portal_db_password`, derived `auth_admin_portal_database_url` |
| `corpus_reader`        | Connect to published releases and read granted data for `serve` and smoke tests                                                           | `corpus_reader_password`, derived `server_corpus_database_url`            |
| `postgres`             | Provision roles and prepare empty release databases                                                                                       | `postgres_password`                                                       |

Each non-superuser login has `NOCREATEDB`, `NOCREATEROLE`, `NOREPLICATION` and
`NOBYPASSRLS`, with zero explicit role memberships or parameter grants. Check
predefined roles as well. The database owner has implicit `pg_database_owner`
rights in its own database. [Predefined roles][predefined]. PostgreSQL grants
`CREATEDB` cluster-wide and requires it for a non-superuser owner to rename a
database or change ownership. Object ownership controls alteration and deletion.
[Role attributes][role-attributes], [ALTER DATABASE][alter-database],
[GRANT][grant].

Revoke `PUBLIC` database privileges including `TEMP` in `auth`, `postgres` and
releases. Restore roles get `CONNECT` on `postgres`; `auth_runtime` and
`auth_admin_portal` get `CONNECT` on `auth` and `USAGE` on `public`. Revoke
public schema creation and application routine execution, including default
`EXECUTE` for new `auth_owner` routines. [Privileges][privileges],
[defaults][default-privileges].

Use first-match `pg_hba.conf` rules on the Unix socket and TCP loopback. Allow
auth roles only in `auth`, each restore role in `postgres` and its kind's
release name pattern, and readers in either release pattern. Require SCRAM, then
reject each named login before any wider rule. Use the same policy for bootstrap
and repair. Replace HBA atomically, reload and prove the routes. [Host
authentication][hba]. Before the split the signed file holds one block per login
([HBA file](database-role-provisioning.md#hba-file)); the
[cutover](database-roles-cutover.md) must specify this policy in the same form.

Add the new Vault names to `deploy/oci/iam.tf`, `deploy-policy.json` and
`deploy_vault.py`; [provisioning](database-role-provisioning.md) owns how the
runtime password is fetched without a recorded version. Reconcile each password
and percent-encoded URL from the same Vault version under the deploy lock. Use
short-lived Podman clients with only their required secrets. Give archive input
only to restore clients. Keep passwords out of arguments, output and logs.
Publish a reconciled version after SQL and clients accept it. Recreate consumers
when a Podman secret changes; `auth_runtime_db_password` instead rotates at the
next activation that [provisioning](database-role-provisioning.md) describes.
[OCI IAM][oci], [Podman secret replacement][podman].

A password from which a URL is derived (`auth_db_password`,
`corpus_reader_password`, `auth_admin_portal_db_password`,
`auth_runtime_db_password`) is 1 to 1024 bytes of UTF-8 with no NUL, CR or LF.
One function in `deploy_secrets.py` checks it after every Vault fetch and before
any Podman write or URL derivation; a value that fails is a fetch failure, and
the current Podman secret stays. The URL writer percent-encodes every byte
outside the unreserved set (`quote(value, safe='')`), so any accepted password
round-trips. Shell readers that strip trailing newlines therefore see the same
bytes as the URL.

Every live password-bearing client requires SCRAM. Set
`require_auth=scram-sha-256` in derived URLs and enforce it in production pgx
config, including migrations and admin commands. Set
`PGREQUIREAUTH=scram-sha-256` for libpq helpers and probes. Pin the endpoint and
database. Peer recovery carries no password. [libpq][libpq], [pgx][pgx].

### Auth grants

| Objects in `auth`                                                                       | `auth_runtime` privileges                                                                                                                                                    |
| --------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `corpus_release`, `frameworks_release`                                                  | `SELECT` for serving, including public summary metadata                                                                                                                      |
| `framework_entitlement`                                                                 | Column `SELECT` on `email`, `scope`, `revoked_at`. Return `scope` only and order by `scope`                                                                                  |
| `framework_entitlement_event`, `release_journal`, `retired_release`, `goose_db_version` | None, including their sequences                                                                                                                                              |
| Account, OAuth, session, credential, mail and issue report relations                    | Explicit per-table `SELECT`, `INSERT`, `UPDATE` and `DELETE` only where serving, mail or retention uses each verb. `issue_report_export` gets read and retention delete only |
| Sequences and routines                                                                  | `USAGE` for sequences called by serving SQL, including `mail_outbox_id_seq`. `EXECUTE` for reviewed runtime calls only. Keep trigger routines invoker-rights                 |

Build and test the grant list from `apps/server/sql`, transaction code and
background workers. Include privileges required for `RETURNING`, row locking,
upserts, foreign key cascades and deferred credential checks. Withhold `CREATE`,
`TRIGGER`, `TRUNCATE`, `MAINTAIN`, dangerous parameter settings and all
`SECURITY DEFINER` entry points with owner rights. Keep `auth_owner` as the
existing owner. Inspect ownership, objects, settings and ACLs against the schema
from the pinned migrations before accepting a host. Unexpected catalog state
requires incident review before running owner SQL over application data.

Portal privileges are column grants only; never grant at table level and then
revoke `note`, because the table grant would still apply. [GRANT][grant].

| Portal object                 | `auth_admin_portal` privileges                                                                                                                                                                           |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `framework_entitlement`       | SELECT every column except `note`; INSERT only `email`, `scope`, `granted_by`; UPDATE only `revoked_at`, `revoked_by`, `revoke_reason`                                                                   |
| `framework_entitlement_event` | SELECT every column except `note`; INSERT only `entitlement_id`, `occurred_at`, `actor`, `action`, `email`, `scope`, `reason`; no UPDATE, DELETE or TRUNCATE                                             |
| Supporting routine            | EXECUTE only on immutable invoker-rights `account_email(text)`, required by both existing email CHECK constraints                                                                                        |
| Everything else               | None, including account tables, pointers, sequences, `goose_db_version`, DDL, trigger changes and owner routines; readiness uses zero-row portal projections, identity IDs need no direct sequence grant |

`auth_owner` retains both tables and the immutable-event trigger. The server
injects `auth_runtime_database_url` as `SERVER_AUTH_DATABASE_URL` and
`auth_admin_portal_database_url` as `SERVER_ADMIN_AUTH_DATABASE_URL` for a
separate pool of at most four. Migrate and isolated `server admin` use
`auth_owner_database_url` as `SERVER_AUTH_DATABASE_URL`.
`apps/server/internal/migrate` verifies the expected owner before applying Goose
migrations in production. Each future migration that adds a serving query adds
its grant in the same transaction, and the signed grant manifest
`deploy/host/auth-runtime-grants.sql` changes in the same commit, because its
guard refuses any right it does not list. The schema version stays stable across
the cutover, so the image updater keeps its version check on rollback.
[Provisioning](database-role-provisioning.md) creates the runtime login on a
live host and applies its grants after the migrate unit; bootstrap checks the
rendered units against its candidate before ingress opens, and readiness proves
the login. The [rollout](database-roles-rollout.md#url-names) names each URL,
and the [cutover](database-roles-cutover.md) retires the previously shared
`server_auth_database_url` after the credential fence.

Keep pointer writes, CLI entitlement administration and `admin restore-fence` on
`auth_owner`, including `auth-psql.sh`; only portal writes use its role. The
[monthly restore check](backups.md#auth-restore-check) keeps its `auth_owner`
peer mapping and checks the contract for the backup date. For
[production PITR](backups.md#production-restore), hold ingress and release
phases. Start with TCP off, a private socket and trusted external HBA and ident
files. Permit `postgres` through peer authentication and use the recovery
startup safeguards from the monthly check. Through peer, reconcile current Vault
passwords, role attributes, memberships, ownership and grants. Old backups can
restore an obsolete `postgres` password and HBA. Install the current HBA before
enabling TCP. Verify SCRAM and role restrictions. Follow the
[recovery release and readiness gates](backups.md#production-restore). [Peer
authentication][peer].

## Restore and host activation

Keep the host's deploy lock and the same advisory key in `auth`. A dedicated
`auth_owner` session holds the advisory lock using only catalog calls. The host
serializes both kinds and checks the lock before each mutation. The updater
reads and finishes the journal in other bounded owner sessions. Remove
`activator` access to `auth` after legacy updaters are fenced. A runtime session
can still hold a conflicting advisory or table lock. The phase waits, raises its
integrity alarm and keeps the manifest pending. [Advisory locks][locks].

One kind-to-role mapping controls target names, credentials, catalog owner
checks, retained adoption, prewarm, restore, grants, abort and prune. Match the
name, expected owner and recorded database OID before each guarded step. The
host always reads both kinds' protections, even when a kind is disabled. Cleanup
terminates only the selected restore role's leftover sessions and removes its
unprotected targets from `postgres`. Wrong owners, unexpected names, mismatched
OIDs or a failed protection read wait and alert. A separate one-time legacy
sweep uses the existing drop guard and host record.
[Activation record](activation-record.md).

New targets follow this order.

1. From `postgres`, validate the signed kind and name and confirm the name is
   free after guarded cleanup. Journal intent, create from `template0` with
   connections disabled, record the OID and revoke `PUBLIC` access. Creation is
   outside the transaction. On a crash before recording the OID, clean up only a
   matching, unprotected, `postgres`-owned database with connections still
   disabled and no evidence of handoff. Otherwise wait for the owner. [CREATE
   DATABASE][create-database].
2. Enable connections while access is private to `postgres`, verify identity,
   prepare extensions and apply the large object ACL below. Set the framework
   log defaults for the database, `frameworks_activator` and `corpus_reader`.
   Close privileged target sessions. From `postgres`, hand off ownership as the
   final privileged action on the target and persist the handoff. Recovery uses
   the restore identity or replaces an unprotected target from `postgres`.
3. Restore into the host-created target with `--create` off and
   `--no-owner --no-privileges --no-comments`. Generate `--use-list` from
   `pg_restore --list` with `--create` off. Keep only `public` schema, table,
   table data, sequence and sequence data, defaults, constraints, indexes and
   their attachments, statistics and archive session entries. Omit host-managed
   extensions and image-managed executable entries. Refuse other selectable
   entries, including shared-object comments, ACLs and labels. Custom dumps
   carry `DATABASE` archive metadata. With `--create` off, PostgreSQL skips
   `DATABASE` and `DATABASE PROPERTIES` in listing and restore. Exclude both if
   visible. Apply image SQL as the restore owner, then check catalogs, reader
   grants, release row and smoke. Guard reuse by owner and OID. Law prewarm uses
   `activator` on its own releases. Avoid ownership sweeps across both kinds.
   [pg_restore][pg-restore], [archive rules][archive].

After restore and before retained adoption, smoke or publication, validators
check `pg_shdescription` and `pg_shseclabel` for a comment or label on the
target (`classoid = 'pg_catalog.pg_database'::regclass`, recorded OID), logging
no contents. A new target aborts and is dropped under the normal guard, spending
the manifest. A retained or adopted target raises `adoption_failed`, keeps
protection, has its comment cleared from `postgres` by name and OID, and waits.
[COMMENT][comment], [shared descriptions][descriptions].

In `pg_db_role_setting`, always validate database defaults (`setrole = 0`).
Validate per-login rows only for logins allowed to enter the target by the
verified host HBA policy, including `postgres` during preparation. Apply the
same filter to both snapshots of the frameworks check. Law expects no such rows.
Frameworks expects exactly the four log settings for the database, its restore
login and `corpus_reader`. Check the login-wide defaults and parameter ACLs
separately, and reset unexpected restore-role defaults from `postgres`. A login
can set its own defaults for a database it cannot enter. Those rows cannot
affect permitted sessions or fail the other kind's retained check. [ALTER
ROLE][alter-role], [role settings catalog][role-settings].

### Large objects

In `auth`, `postgres` and release databases, revoke `PUBLIC` and direct client
`EXECUTE` on every built-in large object creation or import function, including
all `lo_creat`, `lo_create`, `lo_from_bytea` and `lo_import` signatures. Check
that the non-owner logins in `auth` and all non-superuser logins in `postgres`
and releases lack effective access. Check `pg_largeobject_metadata` for any
objects before publishing or admitting those databases to this contract. In
`auth`, apply the ACL once as `postgres` during cutover after fencing legacy
sessions. Use catalog-only SQL, a pinned catalog search path, disabled event
triggers and cleared preload settings. Replace legacy release databases through
normal signed activation and retirement before cutover. Prepare their
replacements before loading any dump. [Large objects][large-objects].

## Attacker traces

- **Compromised server container.** It holds runtime, corpus reader and, with
  portal enabled, portal credentials and serving keys. Keep owner secrets and
  Podman socket out; preserve the [metadata block](deployment.md#secrets).
  Runtime enters only `auth`, cannot write grants/events or replace pointers,
  routines or tables. Portal credentials can change grants and append false
  events, but cannot read notes, rewrite existing events or disable the trigger.
  Account cascades do not reach grants/events. The process can misuse auth DML,
  impersonate callers and disclose served content. Role separation protects
  existing history and release integrity, not audit truth after compromise.
  Treat compromise as an incident.
- **Hostile signed dump, either kind.** The restore login can disrupt databases
  it owns. PostgreSQL denies creation, rename, switching to another owner and
  changing the other kind's database defaults. HBA denies cross-kind and auth
  connections. SQL inside an allowed entry can write a cluster-readable comment
  before the catalog check. The check cannot undo disclosure. The signature
  remains the boundary. Both kinds share CPU, connections, disk and WAL.

## Maintenance cutover and rollback

The [runtime login rollout](database-roles-rollout.md) owns the releases that
move `serve` to `auth_runtime`. The [cutover](database-roles-cutover.md), not
yet designed, keeps the approved outline and lists what its design must settle.

## Proofs and approval

The [proof matrix](database-roles-proofs.md) owns role, restore and cutover
acceptance, including portal privilege tests.

**Owner approval (2026-11-28).** Approved in principle, with the one-time
catalog-only `postgres` session in existing `auth`; the maintenance window is
set after rehearsal, together with the backup encryption cutover.

[role-attributes]: https://www.postgresql.org/docs/18/role-attributes.html
[predefined]: https://www.postgresql.org/docs/18/predefined-roles.html
[alter-database]: https://www.postgresql.org/docs/18/sql-alterdatabase.html
[alter-role]: https://www.postgresql.org/docs/18/sql-alterrole.html
[create-database]: https://www.postgresql.org/docs/18/sql-createdatabase.html
[grant]: https://www.postgresql.org/docs/18/sql-grant.html
[privileges]: https://www.postgresql.org/docs/18/ddl-priv.html
[default-privileges]:
  https://www.postgresql.org/docs/18/sql-alterdefaultprivileges.html
[hba]: https://www.postgresql.org/docs/18/auth-pg-hba-conf.html
[locks]: https://www.postgresql.org/docs/18/explicit-locking.html#ADVISORY-LOCKS
[pg-restore]: https://www.postgresql.org/docs/18/app-pgrestore.html
[archive]:
  https://github.com/postgres/postgres/blob/REL_18_STABLE/src/bin/pg_dump/pg_backup_archiver.c#L3018-L3029
[oci]:
  https://docs.oracle.com/en-us/iaas/Content/Identity/Reference/keypolicyreference.htm
[podman]: https://docs.podman.io/en/latest/markdown/podman-secret-create.1.html
[libpq]: https://www.postgresql.org/docs/18/libpq-connect.html
[pgx]: https://github.com/jackc/pgx/blob/v5.12.0/pgconn/config.go
[peer]: https://www.postgresql.org/docs/18/auth-peer.html
[comment]: https://www.postgresql.org/docs/18/sql-comment.html
[descriptions]: https://www.postgresql.org/docs/18/catalog-pg-shdescription.html
[role-settings]:
  https://www.postgresql.org/docs/18/catalog-pg-db-role-setting.html
[large-objects]: https://www.postgresql.org/docs/18/lo-funcs.html
