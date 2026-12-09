# Database role provisioning: states

Proposed. The states that
[database role provisioning](database-role-provisioning.md) can leave on a host,
the rules that keep each one safe, and the updater code it touches. Older
admitted releases are those at or above the stored floor: v0.1.64 to v0.1.66
before release B, A1 and later after it ([rollout](database-roles-rollout.md)).

## Rules

- **One writer.** Only `Host.migrate()` writes the runtime login, its grants and
  the URLs A2's units declare, and it runs only with the server, web and Caddy
  stopped under the deploy hold.
- **Re-entry.** Every updater caller of `Host.migrate()` leaves a record that
  repeats it after a crash: an open activation journal (recovery reruns `apply`
  with the previous bundle) or a public pending secret record (the secrets phase
  reruns the recreate). The operator command runs only with Caddy, cloudflared
  and the server proven stopped and, on an initialized host, the deploy hold
  present, so a crash leaves ingress closed until the operator reruns it.
- **No new names in released readers.** No state file records the runtime
  password; the only new durable items are a Podman secret, two derived Podman
  secrets, a PostgreSQL role with grants, and HBA lines.
- **Login follows the units.** `auth_runtime` is `LOGIN` exactly when a rendered
  unit declares its URL, set with the server stopped. While none does,
  `Host.migrate()` reads no runtime password and at most sets `NOLOGIN`.
- **Fetched before rotation.** A forward activation that consumes the login
  starts only after a successful Vault read and password check; a failure keeps
  the image pending, never failed.

## State table

| State                                                                   | Durable                            | Next run                                                                                               | Older admitted release                                                                     |
| ----------------------------------------------------------------------- | ---------------------------------- | ------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| Forced secrets run wrote `auth_runtime_db_password`; activation not run | Podman password                    | Nothing changes until `Host.migrate()`; serving keeps the old URL and PostgreSQL password, which agree | Ignores the secret                                                                         |
| A1 or B: `Host.migrate()` installed the HBA file or set `NOLOGIN`       | `pg_hba.conf`, `pg_authid`         | Reloads and confirms again, no install; `NOLOGIN` already set                                          | Leaves both                                                                                |
| `Host.migrate()` installed the HBA file                                 | `pg_hba.conf`                      | Journal or pending record reruns `Host.migrate()`; the rerun reloads and confirms again, no install    | v0.1.64 to v0.1.66 never write HBA; a runtime block only narrows the runtime login         |
| Owner URL written                                                       | Podman `auth_owner_database_url`   | Rewritten only if its bytes differ                                                                     | Its units do not declare it                                                                |
| Migrate unit ran                                                        | Schema                             | As today                                                                                               | As today                                                                                   |
| Role created or changed, grants applied                                 | `pg_authid`, ACLs                  | Checks pass; no write                                                                                  | Ignores the role                                                                           |
| `LOGIN` set and proved, or `NOLOGIN` set                                | `pg_authid`                        | Same value again                                                                                       | Leaves it                                                                                  |
| Runtime URL written                                                     | Podman `auth_runtime_database_url` | Rewritten only if its bytes differ                                                                     | Its units do not declare it                                                                |
| Server started, readiness passed, journal or record committed           | Journal or secret state            | Idle                                                                                                   | A rollback runs the target's `Host.migrate()`, executed by A1 or later code once B commits |

A reboot inside `Host.migrate()` lets systemd start the server
(`WantedBy=default.target`), possibly with an old URL. Caddy stays closed under
the deploy hold, and the updater's next run stops the server before it reruns
`Host.migrate()`; readiness gates the reopen.

## Wiring

| Mechanism                                                                             | Change                                                                                                                                                                                                                                |
| ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `deploy_vault.names`, `deploy_verify.policy`, Go `parsePolicy`, `deploy/oci/iam.tf`   | Accept the legacy, legacy plus portal, and legacy plus portal plus runtime secret sets                                                                                                                                                |
| `deploy/host/deploy-policy.json`, `internal/releaseverify/deploy-policy.json`         | Both list `auth_runtime_db_password`, byte-identical, in one commit                                                                                                                                                                   |
| `deploy/oci/iam_test.py`                                                              | Expects the new name in the `host_deploy` statement                                                                                                                                                                                   |
| `deploy_secrets_state.py`                                                             | Subtracts the runtime password from the names `secrets-state.json` may hold                                                                                                                                                           |
| `Secrets.attempt`, `Secrets.default_names`                                            | Exclude the runtime password from the public fetch                                                                                                                                                                                    |
| `Secrets.fetch`                                                                       | Runs the password check for every URL source password                                                                                                                                                                                 |
| `Updater.secrets`                                                                     | For a forward candidate that consumes the login, fetches, checks and writes the runtime password, refusing on failure; a rollback candidate that consumes the login needs a valid present password, checked only by `Secrets.missing` |
| `Secrets.missing`                                                                     | Counts the two URLs `Host.migrate()` derives as present when a valid source password exists; reports failures with the source password's name                                                                                         |
| `derived`, `ingress_scope`                                                            | `derived` is unchanged; `ingress_scope` expands each password to every URL derived from it                                                                                                                                            |
| `Host.migrate`, `Activator.apply`, `Secrets.recreate`                                 | HBA and owner URL before the migrate unit; role, grants, proofs and runtime URL after it; consumption read from the rendered units                                                                                                    |
| `BootstrapIngress.start`                                                              | After `_cause` finds none and before Caddy starts, the rendered units must match the candidate                                                                                                                                        |
| `main.py`                                                                             | `logins provision` reads no Vault, writes no result files, and registers its hold and unit reads in `hold_callers_registry.py`                                                                                                        |
| `SecretAdapter._work` in `deploy_ingress_exec_adapter_secrets.py`                     | A fetched password that fails the form check makes the approval changed (`None`), so it is never an approved effect: reconcile supersedes before any write and verify reports `blocked`                                               |
| Portal partition, other `deploy_ingress_*` secret rules, wire schema, `Holds.PRIVATE` | Unchanged                                                                                                                                                                                                                             |

## Tests

- Interrupt `Host.migrate()` after each step in an activation, a recovery and a
  recreate, and reboot; Caddy never opens while the runtime URL and PostgreSQL
  password disagree or the login is `NOLOGIN` with a unit declaring its URL.
- An ordinary public rotation on A2 after a crash mid-activation serves with a
  matching URL.
- An image-only release after A2 (same host bundle) activates; rollback from A2
  to B and to A1 sets `NOLOGIN` without reading a password; roll forward sets
  `LOGIN`.
- A forward A2 activation with Vault unreadable, or with a non-UTF-8, NUL, CR,
  LF, empty or over-long value, is refused before its journal opens even with a
  Podman password present; the image stays pending and each timer run reports
  the failure again. A rollback with Vault down succeeds.
- A1 and B with no runtime Podman secret: activation and recreate pass.
- PostgreSQL 18: a passing run writes nothing (`pg_authid` and `pg_class` `xmin`
  unchanged); planted default ACLs, a missing owner routine row and `PUBLIC`
  grants on schema `public`, sequences and routines are refused; the owner's
  routine row passes; `activator` activation SQL and the legacy server still
  work after apply.
- `logins provision` on a fresh host without `state.json` succeeds; on an
  initialized host it refuses with Caddy running or without the deploy hold; it
  makes no Vault call.
- Bootstrap on a host with an open journal or a pending public secret keeps its
  existing skip reason; with a rendered server unit that differs from the
  candidate it keeps ingress held.
- A host without the portal, and the portal provisioning reading the shared file
  after an activation, find equal bytes.
