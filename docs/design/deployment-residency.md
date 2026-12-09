# Deployment: residency and transition

Where account data lives and how production moves onto the
[deployment](deployment.md) design.

## Residency

Keep the account database, volumes, Vault and backup/corpus-release buckets in
the host region selected in ADR 0006; Oracle
[identifies that region as Singapore](https://docs.oracle.com/en-us/iaas/Content/General/Concepts/regions.htm).
Public code images and deployment manifests in GHCR contain no account data.
Keep
[cross-region object replication](https://docs.oracle.com/en-us/iaas/Content/Object/Tasks/usingreplication.htm)
disabled. The privacy notice should retain Singapore and replace AWS with OCI,
explicitly including account email in backups. This describes application data
at rest, not a promise that Google login or provider account metadata stays in
Singapore. Never send application personal data to alerts or CI artifacts.

## Transition

After independent review confirms the revision: provision/import infrastructure,
configure secrets and the host pull policy, then prove upload/restore, rollback
and off-host alarms before any account other than the owner's signs in. DNS
already points at the host: the first production phase serves only the owner,
with images pulled by digest over SSH and secrets entered as Podman secrets.
Pull deployment, Vault secrets and corpus release activation replace both, and
then the deploy SSH key is removed
([remote execution](pull-deployment-bootstrap.md#remote-execution)). Reuse the
measurement instance only after inventory and OpenTofu import; do not destroy it
to recreate capacity. If AWS data exists, stop writes for a final backup, verify
the copied objects and restore in OCI, then cut over. Keep old data and
decryption keys until OCI restore proof and the retention period finish. Do not
run two auth writers or roll back to a stale auth database after accepting new
writes; reconcile those writes and apply the existing auth restore epoch rule
first.
