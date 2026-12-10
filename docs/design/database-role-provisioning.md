# Database role provisioning

Proposed. How the updater creates, updates and proves the `auth_runtime` login
on a live host. [Database roles](database-roles.md) owns its attributes, grants
and the accepted password form; the [rollout](database-roles-rollout.md) owns
the releases that introduce it;
[provisioning states](database-role-provisioning-states.md) owns the state table
and the updater wiring. The portal login keeps its own
[provisioning](admin-portal-secrets.md#trusted-provisioning-inputs); both share
the signed HBA file.

## One writer

Only `Host.migrate()` writes the runtime login, its grants and the two URLs that
A2's units declare, and installs the HBA file at each activation; the portal's
provisioning installs the same signed bytes, so it finds them equal.
`Host.migrate()` runs in activation, recovery and secret recreation, always with
the server, web and Caddy stopped under the deploy hold. The secrets phase never
writes them and keeps no state file for the runtime password, so no released
updater ever reads an unknown name. A crash inside `Host.migrate()` leaves an
open activation journal or a public pending record, and the next run repeats
`Host.migrate()` from the start. A secret recreate while the journal reads
`stopped` runs against the units then rendered, behind the deploy hold, and
[admin portal secrets](admin-portal-secrets.md#one-ingress-rule) owns the rule
that the secrets phase never reopens ingress in that state.

The runtime login is **consumed** when a rendered unit in the user Quadlet
directory declares `auth_runtime_database_url`; only a consumed login has its
password read or more done to it than `NOLOGIN`. `Host.migrate()` reads the
rendered units that start next, so it needs no candidate: activation, authorized
rollback and recovery render their candidate's units in `configure` just before
it, and a secret recreate and the operator command restart the units already
rendered. Bootstrap renders nothing itself, so it compares the rendered units
with its candidate (`ingress_scope` with the candidate) after
`BootstrapIngress._cause` finds no cause and before it starts Caddy; a mismatch
keeps ingress held.

## Password, admission and rotation

`auth_runtime_db_password` is in the signed policy, the Vault allowlist and IAM,
but `Secrets.attempt` and `Secrets.default_names` exclude it from the public
fetch, as they exclude the portal and connector names. It is fetched in one
place: the forced secrets run before a forward image activation whose candidate
consumes the login (`Updater.secrets` with a candidate). That run must read the
`CURRENT` Vault version and pass the
[database password check](database-roles.md#role-and-secret-contract), then
writes the Podman secret `auth_runtime_db_password` if its bytes differ,
recording no version. A Vault read failure or an invalid value refuses the
candidate at step `secrets` before its journal opens, even when a Podman
password exists: the activation is the rotation, so it never proceeds on a
password of unknown age. An absent Vault secret answers
`NotAuthorizedOrNotFound`, a read failure, and refuses with `secret unreadable`:
the candidate that declares the URL is a consumer, so the skip for an
[unconfigured partition](admin-portal-unconfigured.md) never applies to this
password. An authorized rollback and recovery never fetch; a rollback or
recovery target that consumes the login uses the present Podman password, which
`Secrets.missing` checks for the URLs that target declares, with no separate
rollback branch.

A refusal writes `deploy/result.json` `failed` at step `secrets` with
`secret unreadable`, `secret invalid` or `secret missing` and the password's
name, and exits 1, as a missing secret does today. The image stays pending, so
every timer run (five minutes) retries and writes the failure again; the
`deploy_failed` alarm and the Telegram watch, which fires after three failed
runs in 15 minutes, therefore keep firing until a fetch succeeds.
`Secrets.missing` reports the two URLs that `Host.migrate()` derives by their
source password in the same form.

To rotate the password, publish a new Vault version and tag a release; nothing
else applies it.

## Steps in `Host.migrate()`

`provision-auth-runtime.sh` takes one subcommand: `hba allow|check`, `disable`,
`role` or `login`. It runs as the PostgreSQL OS user inside `trachuan-postgres`;
`Host.migrate()` passes `allow` only when the operator hold is present, because
the holds directory is not mounted there.

1. **HBA** (`hba`). Reads the signed `admin-portal-pg_hba.conf` on stdin, checks
   `SHOW hba_file` against PGDATA and refuses a symlink or another target. If
   the file differs, the portal block (lines 1 to 5) must be unchanged, or the
   portal role absent or `NOLOGIN`, or the mode `allow`; else it installs
   nothing and fails. It then installs the file `0600` atomically. Once the file
   on disk equals the signed bytes, installed now or already equal, the step
   always reloads once: it reads `clock_timestamp()`, runs `pg_ctl reload`, and
   waits, bounded, until `pg_conf_load_time()` is later than that timestamp.
   PostgreSQL 18 sets that time once the file parses and every parameter name is
   known, even when it cannot apply a setting. Source:
   `ProcessConfigFileInternal` in [`guc.c` at tag `REL_18_7`][guc-c]. A
   postmaster-context setting whose file value differs from the running one (the
   host starts the server with command line values, so `listen_addresses`,
   `max_connections` and `shared_buffers` differ) logs that it needs a restart
   (lines 3495, 3838 to 3846) and shows in `pg_file_settings` as
   `setting could not be applied` (lines 575 to 579); a postmaster setting
   removed from the file shows a row with no name,
   `parameter "..." cannot be changed without restarting the server` (lines 462
   to 473). Neither stops the load time, which is set at line 602. A syntax
   error, an unknown non-custom parameter name or a missing include file jumps
   to `bail_out` before it (lines 298 to 304, 315 to 322, 429 to 443), so the
   whole file and the time are skipped, although `postmaster.c` (lines 2005
   to 2009) then loads the HBA rules anyway. An invalid name under a prefix a
   preloaded library reserved is not blocking: it is
   `setting could not be applied`. These are untranslated literals, so the step
   classifies by them: if the wait times out and `pg_file_settings` has an error
   row other than those two messages, it fails with the fixed reason
   `configuration file error` (exit 76, a count only, never a setting value or
   file name); otherwise it fails with `reload not confirmed`. The
   [rollout note](database-roles-rollout.md#a1-pre-tag-checks) holds the query
   and the expected result on the host. It then requires zero
   `pg_hba_file_rules` errors and rows equal, in order, to rows it derives from
   the signed bytes, so the eight-line and thirteen-line files both verify
   ([view][hba-rules]). No file time is read or set. The step therefore proves
   zero file errors, file rows equal to the signed rows, and a configuration
   reload processed after its own reload request. It cannot prove which rules
   PostgreSQL enforces: no SQL view shows loaded HBA rules, and
   `pg_hba_file_rules` re-reads the file. That proof is behavioural: the `login`
   step's denied probe for the runtime block, which gates `LOGIN` and the URL,
   and the portal script's cross-database denials. A reload writes no durable
   state and `Host.migrate()` runs with the server stopped, so every run reloads
   again, and a crash between the rename and the reload is repaired by the next
   run.
2. **Owner URL.** When a rendered unit declares `auth_owner_database_url`, write
   it from the validated Podman `auth_db_password` if its bytes differ.
3. **Migrate.** `provision_activator`, queryembed and the migrate unit, as
   today. The Goose version read afterwards is the expected schema.
4. **Unconsumed** (`disable`). When the login is not consumed: as `postgres` in
   database `postgres`, set `NOLOGIN` only if the role exists with `LOGIN`.
   Nothing reads the password, creates the role or runs steps 5 to 8.
5. **Role** (`role`). Reads a password line and `provision-auth-runtime.sql` on
   stdin and runs `psql -X` as `postgres` in database `postgres`. Creates the
   role `NOLOGIN` with the password if absent and enforces
   `NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`, no settings,
   memberships, parameter grants or owned objects, writing only what differs.
6. **Grants.** The existing owner client (password from the PostgreSQL
   container's mounted `auth_db_password`, `-d auth`, SCRAM required,
   application name `trachuan-updater`, 30-second statement and 5-second lock
   timeouts) runs `auth-runtime-grants.sql` in check mode, a read-only session
   (`trachuan.grants_mode=check`) where the file skips its writes and prints
   `current` or `drift`. The file selects the mode with that setting, not `\if`,
   so the server's integration test can still apply it through pgx. The client
   passes the mode and `trachuan.grants_drift=off` explicitly, which win over
   any role or database default; the file refuses an unknown mode and resets the
   drift answer before its first check. A `drift` [check](#grant-checks) runs
   apply mode in one transaction, which repeats every check before commit and
   prints `applied`. Ownership, attribute or schema-set surprises refuse in both
   modes and need incident review.
7. **Login** (`login`). New connections as the login to database `postgres` over
   127.0.0.1 and the socket fail with `pg_hba.conf rejects connection`. `LOGIN`
   is set only if `rolcanlogin` is false. A SCRAM login into `auth` with the
   Podman password must succeed; if it fails, the password is set from the
   Podman value and the login retried once, which is how a rotation lands. Then
   `permission denied` for `CREATE TEMP TABLE`, `UPDATE public.corpus_release`,
   `SELECT note FROM public.framework_entitlement`, an insert into
   `public.framework_entitlement_event`, `SELECT FROM public.goose_db_version`
   and `public.release_journal`; one zero-row read of `public.corpus_release`
   succeeds.
8. **Runtime URL.** Write `auth_runtime_database_url` from the Podman password
   if its bytes differ.

On A1 and B, and after a rollback to them, only steps 1 to 4 run. A failure
fails `Host.migrate()`: an activation fails at step `migrate` and recovery
reinstalls the previous bundle and runs the same function. Nothing writes when
every check passes: no `pg_authid` row, ACL, file or secret; only the HBA step
reloads.

## Grant checks

Check mode compares effective rights (`has_*_privilege`, which applies the
built-in defaults of a NULL ACL) on the database, every schema, relation,
column, sequence and routine with the manifest in
[database roles](database-roles.md#auth-grants). It refuses any `PUBLIC` entry
(`acldefault` for a NULL ACL) on the database, schema `public`, and every
relation, column, sequence and routine in it. Apply mode therefore revokes
`PUBLIC` on database `auth`, `CREATE` and `USAGE` on schema `public` (as
`provision-activator.sh --no-auth-tables` does for `USAGE`), and `PUBLIC` on
every relation, sequence and routine in `public`, and runs
`ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner REVOKE EXECUTE ON ROUTINES FROM PUBLIC`,
so a host where the portal never provisioned passes too. Every `pg_default_acl`
row must grant only to its own role, and the `auth_owner` row for routines in
all schemas must exist, granting `EXECUTE` to `auth_owner` alone: its absence
restores the built-in `PUBLIC` `EXECUTE` default. A migration that adds a
serving table changes the manifest in the same commit. Apply mode does not block
serving queries: in PostgreSQL 18 a `GRANT` or `REVOKE` naming a table takes
`AccessShareLock` and the `ALL TABLES IN SCHEMA` form locks no table
([`aclchk.c`][aclchk]).

## HBA file

The signed `admin-portal-pg_hba.conf` keeps its name, because the portal's
installer set includes it, and becomes the one HBA policy for both logins. Each
login owns a five-line block: allow `auth` on the socket, 127.0.0.1 and ::1 with
SCRAM, then reject every other socket and TCP connection, so no later line can
match it. Until A2 the file is today's eight lines; from A2 it is:

```text
local auth auth_admin_portal scram-sha-256
host auth auth_admin_portal 127.0.0.1/32 scram-sha-256
host auth auth_admin_portal ::1/128 scram-sha-256
local all auth_admin_portal reject
host all auth_admin_portal all reject
local auth auth_runtime scram-sha-256
host auth auth_runtime 127.0.0.1/32 scram-sha-256
host auth auth_runtime ::1/128 scram-sha-256
local all auth_runtime reject
host all auth_runtime all reject
local all all scram-sha-256
host all all 127.0.0.1/32 scram-sha-256
host all all ::1/128 scram-sha-256
```

`bootstrap.sh` and `repair-postgres-auth.sh` embed the same bytes (existing
parity test). `check-postgres-auth.sh` gains no runtime probe: step 7 proves the
runtime routes, and a probe in the migrate unit would run before step 1 under an
older updater's `Host.migrate()`.

## Signed inputs and delivery

`provision-auth-runtime.sh`, `provision-auth-runtime.sql` and
`auth-runtime-grants.sql` form a second installer set beside the portal's three
files, with the same rules: `updater/install-updater.sh` resolves them as
regular siblings of `$bundle/updater` and installs them root:root under
`/usr/local/libexec/trachuan/` (script `0755`, SQL `0644`) by atomic
replacement; a partial set is invalid; an absent set is valid only where none
was ever installed; the updater reads them through `trusted_input` and never
falls back to stale copies.

The password reaches PostgreSQL as the portal's does: `Host.secret_value` into
bounded memory, one base64 stdin line before the signed SQL, an environment
variable read with `\getenv` and quoted with `format('%L')`, `PGPASSWORD` with
`PGREQUIREAUTH=scram-sha-256` for the proof, and `PGOPTIONS` with
`log_statement=none`, `log_min_error_statement=panic`,
`log_min_duration_statement=-1`, `log_min_duration_sample=-1`,
`track_activities=off`, `password_encryption=scram-sha-256` and
`search_path=pg_catalog`. The check rejects NUL, CR and LF, so shell command
substitution cannot strip bytes that the URL keeps. Never in arguments, files,
output, results or logs; no new PostgreSQL `Secret=` mount. [psql
`\getenv`][psql], [`ALTER ROLE`][alter-role].

## Other callers

- **`trachuan-deploy logins provision`,** root, under the deploy and backup
  locks, for a fresh or restored host only; it is not a rotation and never reads
  Vault. It requires Caddy, a rendered cloudflared and the server proven stopped
  (unit inactive, no main or control PID, no container), and on a host with
  `state.json` the deploy hold present; it never sets or clears holds. It checks
  the Podman passwords already present, runs `Host.migrate()`, prints
  `used present Podman secrets` and fixed step lines without values, and writes
  neither `deploy/result.json` nor `deploy/secrets.json`.
- **Bootstrap** writes nothing to the login. After the unit comparison above,
  the server's readiness probe in `Host.confirm` proves the login the server
  uses; attribute, grant or HBA drift is found and repaired by the next
  `Host.migrate()`.

## Threats

- **Stale or default password.** The role starts `NOLOGIN`; the password comes
  only from a validated Podman secret; `LOGIN` and the URL follow a successful
  SCRAM login with it.
- **Wrong database.** Role SQL runs in `postgres`; grant SQL pins `-d auth` and
  checks `current_database()`, the owner and the schema set.
- **A release that needs the role first.** `Host.migrate()` writes the role and
  URL before the server starts; admission requires a valid password.
- **A host without the portal.** Nothing here reads portal secrets or holds; an
  absent portal role permits any HBA change.
- **Compromised server before A2.** It holds `auth_owner` and can plant objects
  or default ACLs in `auth`. Grants run with owner rights under a pinned search
  path, and check mode refuses planted default ACLs and `PUBLIC` grants.

[psql]: https://www.postgresql.org/docs/18/app-psql.html
[alter-role]: https://www.postgresql.org/docs/18/sql-alterrole.html
[hba-rules]: https://www.postgresql.org/docs/18/view-pg-hba-file-rules.html
[guc-c]:
  https://github.com/postgres/postgres/blob/REL_18_7/src/backend/utils/misc/guc.c
[aclchk]:
  https://github.com/postgres/postgres/blob/REL_18_STABLE/src/backend/catalog/aclchk.c
