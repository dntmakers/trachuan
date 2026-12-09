# Database roles: cutover

Not yet designed. This note keeps the approved outline of the maintenance
cutover and lists what its design must settle. It follows the
[runtime login rollout](database-roles-rollout.md), after which `serve` already
runs as `auth_runtime`. The cutover changes the `auth_owner` password, moves
frameworks restores to `frameworks_activator`, removes `activator`'s `CREATEDB`
and `auth` access, installs the split HBA policy and catalog ACLs, and retires
`server_auth_database_url`. [Database roles](database-roles.md) owns the target
contract; [proofs](database-roles-proofs.md) own acceptance.

## Approved outline

Use the existing ingress hold, stop and readiness checks under both locks.
Schedule a short outage and serve from one process so credential revocation
keeps its [cache contract](web-api.md#sessions). Defer unrelated rotations.

1. **Compatibility release.** Create the new Vault entries and grant host IAM
   access. Ship an updater and server that support both role maps and enforce
   SCRAM, with durable state outside the bundle that records the role map. Keep
   the legacy role map. Provision new logins and derived secrets. Apply large
   object and shared catalog safeguards to new corpus targets. Test against the
   split map on a restored test host.
2. **Floor release.** Set `release_floor` to the compatibility release's
   sequence in a compatible bundle, completed with the old role map. Verify its
   active state, stored floor and rejection of older forward, rollback and
   recovery candidates. The updater commits the floor only after successful
   apply. Allow only bundles whose updater, migrations, Quadlets and secrets
   support the new state and schema. [Release floor](release-floor.md).
3. **Cutover release.** Require the committed floor, zero open corpus operations
   and proof that every served or retained law target meets the large object
   policy. Stage a new `auth_db_password` version as `PENDING`. Sweep
   unprotected legacy targets under the drop guard. A protected frameworks
   target needs an operator-approved conversion. Close ingress, stop the server
   and hold release phases. Record the split and the exact Vault version durably
   before changing privileges or passwords. Read that state before secret sync
   and owner sessions, including recovery's schema read.
4. The operator promotes that version to `CURRENT`. The host has read-only Vault
   access. On every attempt, including after reboot, fetch the exact recorded
   version and independently verify it is `CURRENT`. Missing state or a mismatch
   holds ingress and stops before owner login. From `postgres`, disable
   `auth_owner` login, end legacy sessions, recheck catalogs, apply ACLs and set
   the staged SCRAM password. Re-enable login only after verifying the version
   still matches. End old restore sessions, remove law `CREATEDB` and `auth`
   access, and reload HBA. Remove the shared URL, prove new sessions and old
   password refusal, and pass runtime readiness before reopening ingress. [OCI
   promotion][promote], [OCI IAM][oci].

Before the split, recover with the legacy map and the committed floor. After it,
preserve roles, passwords, grants, HBA and release state on rollback to the
compatibility or floor release. Record completion durably and use the `CURRENT`
gate on every incomplete retry. Reopen only after split-map readiness passes.
Prove both rollback paths before publishing the first signed frameworks dump.

At least two image releases follow the rollout's A2: one that sets the floor to
the cutover's compatibility release and one that enables the cutover. They
cannot merge: `Secrets.missing` runs in the previous updater, a release cannot
name its own sequence in `release-contracts.json`, and `Contracts.select` checks
the persisted `state.json.release_floor`, not the candidate's.

## What the design must settle

- **Restore roles in the baseline.** `frameworks_activator` needs a Vault
  password delivered without a new PostgreSQL mount and without a name that a
  released updater's state reader refuses, and a split-aware provisioner. Today
  `provision-activator.sh` sets `activator` `CREATEDB` and grants it `CONNECT`
  on `auth` on every call, and `Host.provision_activator` requires each restore
  role's password mounted in PostgreSQL; both would undo or block the split. The
  release that ships this is the contract baseline, so it precedes the floor.
- **A state table for the cutover** in the form of
  [provisioning states](database-role-provisioning-states.md#state-table):
  durable record states, what each run does, what each admitted older release
  does. Every state re-enters to completion or returns to serving without an
  operator. The old password proof must not fail on a retry after the Podman
  `auth_db_password` already holds the new value, or when the new version has
  the same bytes. Every entry into the in-progress state re-asserts the deploy
  hold and stops Caddy, cloudflared, web, server, migrate and queryembed,
  because those units start at boot (`WantedBy=default.target`).
- **Gates before starting:** deploy mode `activate`, no `gate_refusal` reason
  including the restore hold, no pending record in any secret partition, no open
  journal. Distinguish waiting for promotion (normal phases continue), a failed
  precondition before the hold, and a failure after it.
- **Staging:** replacing a superseded `PENDING` version, and recovery from a
  premature promotion. A demoted `CURRENT` version becomes `PREVIOUS` and cannot
  return to `PENDING`, so recovery creates a new `PENDING` version.
  `deploy_vault.py` needs stage and version-number reads that map an absent
  `PENDING` version to idle and check `CURRENT` in the version's stages.
- **Provisioning scope:** only logins whose URL a public unit declares, so a
  host without the portal cannot stall the cutover.
- **The split HBA file,** fully specified in the block form of
  [the HBA file](database-role-provisioning.md#hba-file) for `postgres`,
  `auth_owner`, both restore roles and `corpus_reader`. A database field holding
  a regular expression with a comma, such as `{1,2}`, must be double-quoted,
  because commas separate list items ([HBA][hba]).
- **Lost-state bootstrap** when the cutover state is legitimately absent between
  enabling and staging, and archived off-host after each change.
- **Fresh-host catalog parity:** `bootstrap.sh` does not revoke `PUBLIC` on
  database `postgres` or `PUBLIC` `EXECUTE` on the large object functions in
  `auth` and `postgres`.
- **Sessions:** define "prove new sessions" in PostgreSQL terms
  (`pg_stat_activity` shows the server as `auth_runtime` and no `auth_owner` or
  `activator` session) and say whether the cutover revokes web sessions, which
  the outline's cache-contract sentence and the "credential fence" in
  [database roles](database-roles.md#auth-grants) imply.
- **The release contract row** and its baselines in
  [the registry](release-contracts.md#contract-registry), after the restore-role
  baseline is fixed.
- **Operator steps:** whether the OCI console can create a `PENDING` version is
  not verified; the CLI can ([`update-base64`][oci-stage]) but takes the value
  as an argument, which the host procedure must not use.

[promote]:
  https://docs.oracle.com/en-us/iaas/Content/secret-management/Tasks/promote-secret-version.htm
[oci]:
  https://docs.oracle.com/en-us/iaas/Content/Identity/Reference/keypolicyreference.htm
[oci-stage]:
  https://docs.oracle.com/en-us/iaas/tools/oci-cli/latest/oci_cli_docs/cmdref/vault/secret/update-base64.html
[hba]: https://www.postgresql.org/docs/18/auth-pg-hba-conf.html
