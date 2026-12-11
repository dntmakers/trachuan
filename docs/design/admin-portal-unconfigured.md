# Admin portal: unconfigured partitions

The [secret contract](admin-portal-secrets.md#state-and-retries) owns the
private partitions, their markers and their failures. This note owns when a
private partition counts as not configured, when its marker is set, and how the
host reports both. The [release order](admin-portal-release.md) relies on it.

A release may list the names of a private partition before the operator creates
them; the partition turns on when they exist. The portal partition
(`auth_admin_portal_db_password`, `server_admin_owner_email`) and the connector
partition (`cloudflared_tunnel_token`) are classified independently by one
function, `classify` in `deploy/host/updater/deploy_secrets_partition.py`: the
portal works without the connector and the reverse, so neither reads the other's
state. The public partition and `auth_runtime_db_password` are never skipped.

## Rule

A partition is not configured only when both hold in one run:

- Vault answers `NotAuthorizedOrNotFound` for every one of its names in the
  policy. OCI returns that single 404 code for an absent secret and for a
  missing grant
  ([API errors](https://docs.oracle.com/en-us/iaas/Content/API/References/apierrors.htm)).
  A value, an invalid value, any other code or a transport failure is not
  absence.
- The host holds no trace of it: no `<scope>-secrets-state.json`, no marker
  `holds/<scope>-secret-hold`, no unit in the user Quadlet directory or in
  `/srv/trachuan/host/quadlet/` that declares one of its names or derived URLs
  (for the connector, no `trachuan-cloudflared.container` at all), no Podman
  secret of those names (the portal's include `auth_admin_portal_database_url`)
  and, for the portal, no `auth_admin_portal` row in `pg_roles`. A file or
  directory that cannot be inspected counts as a trace; so does a dangling
  symlink. The operator hold is not a trace: it is shared by both partitions and
  set before the secrets are created, so counting it would fail every run
  between the two steps. Installation copies only the signed bundle's templates
  into `/srv/trachuan/host/quadlet/` and removes
  `trachuan-cloudflared.container` when the bundle has none, so a host that
  never received the connector release holds no file trace.

| Vault answers                 | Host trace      | Outcome                                                                                                 |
| ----------------------------- | --------------- | ------------------------------------------------------------------------------------------------------- |
| All `NotAuthorizedOrNotFound` | None            | Not configured: skipped, no marker, no failure                                                          |
| All values                    | None            | First configuration: marker, pending versions, Podman secrets, portal provisioning, commit              |
| Any                           | Any             | `Secrets.portal` or `Secrets.connector` reconciles; a failure is private                                |
| Any other mix                 | None or unknown | Failure for this run naming the first failed name, no marker; retried on the next run                   |
| All `NotAuthorizedOrNotFound` | Unknown         | Failure for this run, no marker: `<scope>: trace check failed: Podman secrets` or `... PostgreSQL role` |

On a traced partition a failure sets the marker when the partition is public,
its pending record is unreadable or not empty, its marker already exists, the
portal's provisioning step failed, or one of its Podman secrets or derived URLs
is absent or cannot be inspected. A stop request during a probe propagates and
creates nothing.

## Markers

A private partition's marker is set in exactly two places:

- The first configuration: when every value of the partition was read,
  `Secrets.intend` writes the marker before the pending record and the Podman
  secrets, and `Secrets.commit` clears it.
- A candidate that `Secrets.missing` admits. The forced run before an activation
  or authorized rollback renders nothing, so `missing` then sets the marker of
  every private scope the candidate consumes (declares one of its names or ships
  `trachuan-cloudflared.container`) that did not reconcile in that run: a scope
  that was not configured, whose answer was inconclusive, whose reconciliation
  failed, or that never ran because the public read failed first. A partition
  whose own commit ran counts as reconciled even when the connector start after
  it failed. A refused candidate sets nothing. The connector unit therefore
  cannot start without a marker or a reconciled token, as the
  [missing-token rule](admin-portal-secrets.md#state-and-retries) requires.

A failure on a partition with no trace never sets the marker: with no consumer,
Podman secret or role it has nothing to keep closed, and a marker is itself a
trace, so it would turn every later absence into a failure. An operator who
creates one portal name and stops, or deletes it again, sees a failure while the
set is partial and not configured once every name is absent again.

Bootstrap runs no secrets phase and starts only Caddy. Right after
`BootstrapIngress.check` has verified the installed release, and before it syncs
the contract receipt, elects or starts Caddy, it applies the same marker step
(`deploy_secrets_partition.claim_bootstrap`) to every private scope its
candidate consumes that has no `<scope>-secrets-state.json`; a configured
partition is left to its own reconciliation. `Host.confirm` then verifies a
shipped connector as held. A candidate unit that is not UTF-8 makes the step
fail there, with no marker, receipt, election or Caddy start. The markers are
written one by one, portal first: if a write fails, the markers already written
stay, bootstrap stops before any Caddy start, and the remedy below applies.
Recovery and the rollback inside a failed activation reinstall a bundle that an
earlier activation admitted or that is traced.

A marker is cleared only by its partition's commit, which needs every value of
the partition read; no command removes a private marker. When the candidate that
caused a marker does not end active (its activation is deferred, interrupted or
rolled back, or bootstrap fails after the marker step), a marker on a partition
that was never configured stays as its only trace: every run then fails that
partition privately (`<scope>: <name>: NotAuthorizedOrNotFound`), and the
`secrets_failed` alarm fires after 30 minutes. The one supported remedy is to
create the partition's names in Vault (release step 4); the first reconciliation
that reads every value clears the marker. Keeping the partition off instead
falls under retirement, which this note does not define. Nothing clears the
marker automatically, because recovery and a resumed activation run without
`Secrets.missing` and cannot prove that a clear is safe.

## Cadence

File traces are read in every run at no command cost. A partition without one is
probed (Vault reads, then the Podman and role checks when a name failed) only in
three cases:

1. A run that reads the public partition. That run is due when forced before an
   activation, when a public or private pending record or a private marker
   exists, when `deploy-hold` exists, when a rotation was withheld, or an hour
   after the public partition's last success. A withheld rotation with a private
   failure is the exception in [ingress reopen](ingress-reopen.md#reporting).
2. Every run while `deploy/secrets.json` stores a private failure kind, so a
   failed probe is retried on the next timer run.
3. A run whose stored result has no `unconfigured` list and no Vault failure,
   such as the first run of an updater that replaced one without this rule.

Otherwise the partition is skipped with no command. A skipped partition never
makes a run due; the operator hold does not either. The host without the portal
makes three Vault reads, four `podman secret exists` calls and one role query an
hour. No command forces a probe: secrets created in Vault are read within an
hour.

The role check reads `pg_roles` through `trachuan-postgres`. While PostgreSQL is
stopped (maintenance, or a restore under its hold), a probe that finds every
portal name absent fails with `portal: trace check failed: PostgreSQL role`, and
every later run probes again; a stop longer than 30 minutes fires the
`secrets_failed` alarm.

## Report

`deploy/secrets.json` keeps its status, kind and `last_success_at` contract.
Each skipped partition adds `<scope>: not configured` to the message after the
outcome, for example
`Vault secrets reconciled; portal: not configured; connector: not configured`
with status `current`, and every result written after the private partitions ran
carries `unconfigured`, the list of skipped scopes in partition order (`[]` when
none). A result written before them (a Vault failure, a blocked closing) has no
list. The log line of each result carries both. The metrics publisher sends
`secrets_unconfigured` per scope, 1 or 0, with dimensions `host` and `scope`,
whenever the list is valid; a list that is not a list of distinct strings
publishes no gauge, a scope name it does not know is ignored, and every other
metric is still published. No alarm reads the gauge. Skipping is no failure:
`secrets_failed` stays 0, and the secret-age metric and the watch `secrets`
signal follow `last_success_at`. A run that does not probe keeps the last
probe's clause and list: any other probe answer stores a private failure, and
every run probes while one is stored. When a run that does not read the public
partition ends with a list that differs from the stored one, because a trace
appeared or disappeared since the last write, it rewrites a `current` result to
its own list, unless the stored result records a Vault failure. A `current` or
`ok` result takes `last_success_at` from the public partition's own state
(`last_success_at` in `secrets-state.json`, which only a successful public
reconciliation sets), so it is never newer than the last public success and a
run that clears a private failure reports the real public freshness. A `failed`
or `skipped` result keeps the stored value, so a private failure that lasts two
hours still fires the secret-age alarm.

## Transitions

The first probe that reads every name configures the partition through the
first-configuration path above; provisioning a new portal role needs the
operator hold. Returning a configured partition to not configured is not
supported: once any trace exists, absence is a failure, and this note defines no
retirement procedure.

The residual case is a host without a trace whose Vault holds the names while
the instance principal cannot read them: a wrong Vault, or a missing per-name
grant, for example on the single connector name. It reads as not configured and
stays off until the release that declares its consumer (step 5), whose candidate
is then refused or marked. It is accepted because nothing of the partition
exists on the host to protect. An operator who meant the portal to be on notices
through `secrets_unconfigured` 1 for that scope; the
[release order](admin-portal-release.md) waits for an empty list before step 5.

`auth_runtime_db_password` is not a partition: its only reader is the forced run
before a forward activation whose candidate declares its URL, so its absence
always refuses that candidate
([admission](database-role-provisioning.md#password-admission-and-rotation)).
