# Database roles: acceptance proofs

The [role contract](database-roles.md) owns grants, restore boundaries, cutover
and approval. These proofs gate that cutover; the
[admin portal](admin-portal.md#threats-and-release-tests) adds listener and
connector acceptance. Use PostgreSQL 18 and synthetic data and credentials.

## Role and restore boundaries

- Test both restore roles against the other kind's active and retained targets.
  Verify denied connection, create, rename, drop and owner changes. In each
  direction, set the attacking login's own defaults in the other kind's database
  and verify the retained check passes. Change a permitted login's setting or a
  database default and verify refusal.
- Restore a synthetic archive made by the real law publisher
  (`apps/corpus/internal/stage/build/dump.go`). Show `DATABASE` in a list made
  with `--create`, then prove the restore with `--create` off executes only the
  allowlist. Detect a synthetic shared comment after restore and on retained
  adoption. Check cleanup, OID, log settings and prune. Prove large object
  creation fails for runtime, reader and both restore roles.

## Auth and portal privileges

- Exercise serving, migrations, entitlement administration and the restore fence
  with their real roles. Run the scope query with exactly the three column
  grants. Verify audit and pointer writes and DDL are denied to runtime.
- Verify password-bearing pgx and libpq clients succeed with SCRAM and refuse
  cleartext, MD5 and unauthenticated endpoints before sending a credential. Use
  synthetic passwords.
- Prove portal atomic writes with only its listed grants, no note/account reads
  or writes, no event rewrites and no direct sequence use. Inserts through both
  CHECK constraints must work with only `account_email(text)` execution and
  identity defaults; `nextval`, `setval` and sequence reads must fail. Readiness
  returns zero rows using portal columns while Goose access fails. Prove role
  restrictions before URL injection, including HBA after repair and reboot,
  PUBLIC TEMP denial and unchanged existing-client access.

PostgreSQL identity evaluation calls `nextval_internal(..., false)`, bypassing
the direct sequence privilege check: [executor][identity], [ACL
check][sequence].

## Cutover and recovery

Rehearse pre-split PITR, new-name activation and a missing verified artifact.
Crash at each cutover step, including before Vault promotion and after SQL
rotation. Check wrong `CURRENT`, both eligible rollbacks, the prior floor
commit, single-process serving and revoked credentials on reopening.

[identity]:
  https://github.com/postgres/postgres/blob/REL_18_STABLE/src/backend/executor/execExprInterp.c
[sequence]:
  https://github.com/postgres/postgres/blob/REL_18_STABLE/src/backend/commands/sequence.c
