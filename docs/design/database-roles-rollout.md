# Database roles: runtime login rollout

Proposed. This note owns the releases that move `serve` onto `auth_runtime`
while every other role keeps the legacy map.
[Provisioning](database-role-provisioning.md) owns how the login is created and
proved, and [provisioning states](database-role-provisioning-states.md) its
states. The `auth_owner` password change, the restore-role split and the release
contract that protects them belong to the [cutover](database-roles-cutover.md),
which is still to be designed.

## Releases

- **A1** ships the code: the policy name, the fetch before activation, the
  admission rule and `Host.migrate()` steps. It is separate from A2 because the
  installed updater executes each activation, so the code that provisions during
  A2's activation must already be installed.
- **B** sets `release_floor` to A1's sequence and changes nothing else. It comes
  before A2 so that no updater older than A1 can execute an activation of A2's
  units, which would skip the steps and fail, or be a rollback target from them.
- **A2** switches the units.

| Release | Ships                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | Before tagging                                                                                                                                                                                                                                                                                                                | If skipped or out of order                                                                                                                                                                                                                                                                                       |
| ------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A1      | `auth_runtime_db_password` in both policy copies, the Vault allowlist, policy readers and `deploy/oci/iam.tf`; every [wiring](database-role-provisioning-states.md#wiring) row; the runtime installer set; the password check for every URL source password. Units and the HBA file unchanged. `Host.migrate()` runs only steps 1 to 4: it can install the signed eight-line HBA file on a cluster initialized before it and set an existing `auth_runtime` `NOLOGIN`, and reads no runtime password                                                                                                                               | The read-only [HBA checks](#a1-pre-tag-checks), nothing written                                                                                                                                                                                                                                                               | A URL source password in Vault that fails the check is a fetch failure: the current Podman secret stays and the secret alarm fires                                                                                                                                                                               |
| B       | `release_floor` set to A1's sequence                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | A1 active                                                                                                                                                                                                                                                                                                                     | The floor commits only after a successful activation ([release floor](release-floor.md))                                                                                                                                                                                                                         |
| A2      | Server unit declares `auth_runtime_database_url`; migrate declares `auth_owner_database_url`; the HBA file gains the runtime block. Every server subcommand that opens a database (`serve` with its auth, portal and corpus pools, `migrate`, `admin` and `release-check`) applies the [SCRAM rule](database-roles.md#role-and-secret-contract) in its pgx config unconditionally, as the portal pool does today (local tests already connect over TCP to a cluster that `deploy/local/postgres.sh` initializes with `--auth-host=scram-sha-256`), and `ListLiveFrameworkEntitlementsByEmail` selects `scope` only, without `note` | B's floor committed. The operator creates the Vault secret, applies the OpenTofu plan, then runs the [pre-tag checks](#pre-tag-checks). Test serving by installing A2's bundle on a restored host, which has no Vault access, creating its Podman secrets, running `trachuan-deploy logins provision` and starting A2's units | Missing or invalid secret, or missing IAM: the forced secrets run refuses A2 at step `secrets` before its journal opens; B keeps serving, the image stays pending and the failure repeats every run until Vault holds a valid version. A failed provisioning step fails the activation and recovery returns to B |

### A1 pre-tag checks

A1's activation is executed by the previously installed updater, whose in-memory
`Host.migrate()` has no HBA step, so that activation does not replace
`pg_hba.conf`. The file is first replaced by the first `Host.migrate()` that A1
code runs: a public secret recreate, B's activation or a recovery, with the
server, web and Caddy stopped under the deploy hold and backups excluded. It is
replaced earlier by portal provisioning, which installs the same bytes during
the secrets phase while the site is serving, if the portal secrets and the
operator hold exist. The host today has the initdb or image default or the
three-line repaired file, so the replacement removes any `host all all all` rule
and any replication line, then reloads PostgreSQL. The conditions below must
hold from tagging A1 until that first replacement. Read them on the host with
`podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh psql -X -A -t -h 127.0.0.1 -U postgres -d postgres -c '<query>'`:

- `SHOW hba_file;` names `$PGDATA/pg_hba.conf`.
- `SELECT * FROM pg_hba_file_rules;` lists no error row and no rule that a
  client or replication peer outside the signed file depends on.
- `SELECT DISTINCT client_addr FROM pg_stat_activity WHERE client_addr IS NOT NULL;`
  returns only `127.0.0.1` and `::1`. This is a point-in-time snapshot and
  cannot show a client that connects only occasionally, so also confirm from the
  host's own inventory that none exists.
- `SELECT count(*) FROM pg_file_settings WHERE error IS NOT NULL;` returns 0, so
  a configuration file error cannot block the reload.

### Pre-tag checks

Before tagging A2, the operator checks from the MacBook without reading any
value.
`oci vault secret list --compartment-id <trachuan> --vault-id <trachuan-vault> --name auth_runtime_db_password --lifecycle-state ACTIVE --query 'length(data)'`
must print 1. Its output fields are not verified here: confirm on one call that
it prints metadata only before relying on this check. It proves the secret
exists, not that its current version is valid; the forced secrets run checks the
value. `tofu plan -detailed-exitcode` in `deploy/oci` exits 0 on the commit to
be tagged as A2, which proves the live policy lists the name.
[`oci vault secret list`][oci-list], [`-detailed-exitcode`][tofu-plan].

## URL names

| Podman secret               | Derived from, by                             | Role, options                                | Declared by                                             |
| --------------------------- | -------------------------------------------- | -------------------------------------------- | ------------------------------------------------------- |
| `server_auth_database_url`  | `auth_db_password`, secrets reconciliation   | `auth_owner`, legacy options                 | Server and migrate up to B; retired by the cutover      |
| `auth_owner_database_url`   | `auth_db_password`, `Host.migrate()`         | `auth_owner`, `require_auth=scram-sha-256`   | Migrate from A2; isolated `server admin`, restore fence |
| `auth_runtime_database_url` | `auth_runtime_db_password`, `Host.migrate()` | `auth_runtime`, `require_auth=scram-sha-256` | Server from A2; the frameworks serve probe              |

A URL's contents never depend on the release. After an `auth_db_password`
rotation, the recreate's `Host.migrate()` rewrites `auth_owner_database_url`
before the migrate unit starts. Runbook changes for these names ship with A2's
implementing slice.

## Rollback

| From | To                 | Result                                                                                                                                                                          |
| ---- | ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A1   | v0.1.64 to v0.1.66 | The eight-line HBA file stays; those releases never rewrite it                                                                                                                  |
| B    | A1                 | Allowed by the floor; nothing changes                                                                                                                                           |
| A2   | B or A1            | The target's `Host.migrate()`, run by the executing updater (A1 or later), installs the target's HBA file and sets `auth_runtime` `NOLOGIN`; the server uses `auth_owner` again |
| A2   | Below A1           | Refused by B's floor                                                                                                                                                            |

## Risks that remain until the cutover

- `auth_db_password` is unchanged, so anyone who copied it before A2 can still
  connect as `auth_owner` on 127.0.0.1:5432 from code running on the host.
- `PUBLIC` keeps `EXECUTE` on the built-in large object functions in `auth`.
- Law and frameworks restores still share `activator`, with `CREATEDB` and
  `CONNECT` on `auth`.
- Sessions and tokens issued before A2 stay valid; nothing fences them.
- `auth_owner`, `activator` and `corpus_reader` still match the broad loopback
  SCRAM rules, so HBA does not restrict their databases.
- A leaked `auth_runtime_db_password` stays valid until a release activates with
  a new Vault version
  ([rotation](database-role-provisioning.md#password-admission-and-rotation)).

[oci-list]:
  https://docs.oracle.com/en-us/iaas/tools/oci-cli/latest/oci_cli_docs/cmdref/vault/secret/list.html
[tofu-plan]: https://opentofu.org/docs/cli/commands/plan/
