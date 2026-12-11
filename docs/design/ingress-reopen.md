# Ingress reopen

Before `ingress_recovery_v1` enablement the updater owns the deploy hold,
whoever set it: the secrets phase, an activation, an operator or bootstrap. No
writer records a claim. This note owns who closes and reopens public ingress in
that period and how a run reports it. Secret scope is in
[admin portal secrets](admin-portal-secrets.md#one-ingress-rule).

## Closing

One function, `close_edges` in `deploy_ingress_edges.py`, closes public ingress
for every caller: the intent record first, then the hold, then the stop. Its
order, callers, failure reports and residuals are in
[ingress reopen: closing](ingress-reopen-closing.md).

## One portal state

`partition_public` is the only function that says whether a private partition
reaches public units. It is public only when the pending record is non-empty and
its names classify public, or the record is unreadable and the partition's names
classify public (portal: any classification failure is public; connector:
never). One function (`classified`, a guard around `classify`) is the only
classification entry: any non-interrupt error means "cannot classify", which is
public for the portal and for pending Vault secrets; interrupts propagate. A
marker without a pending record is private. It never closes Caddy, never drives
a recreate and never withholds recovery or a reopen. `Updater.secret_pending`
and the failure handler in `Secrets.private` call it; `portal_work` classifies
strictly instead (above).

A portal provisioning failure with an unchanged password is private: it sets the
marker and stops cloudflared, and leaves Caddy open.

A failure in a partition engages it when the record is non-empty or unreadable,
a marker exists, provisioning was running (an explicit flag, set only while the
provisioner runs and cleared when the private pass ends), or a wanted secret is
absent from Podman (including a derived URL) or its presence cannot be read. An
interrupt while checking presence propagates and engages nothing. An engaged
failure sets the partition marker and stops cloudflared with the cancel-safe
command (timeout 10, `cancel=True`). A fetch or plan failure with nothing
pending, no marker, no provisioning and every wanted secret present sets no
marker and stops nothing. A connector start that fails after a portal commit is
a private connector failure (`connector: connector: <code>`): it sets
`connector-secret-hold`, stops cloudflared and skips the connector partition for
the rest of the pass.

## The gate check

`gate_refusal` is the one function that asks whether the Caddy gate would admit
a start made by this legacy path, for a reason other than the deploy hold. It
never raises; any error reading the state is `unreadable`. The reasons:

- Held by another owner (`owner_held`): `hold` (a restore hold exists), `ledger`
  (the ledger phase is not `open`) and `enabled` (the projection mode is
  `enabled`, where the real gate also needs a permit that only owned admission
  can bind).
- The updater's own or broken state: `unreadable` (the root, the projection or
  the runtime cannot be read), `projection` (absent, `blocked` or of another
  mode), `election` (the boot election does not match the boot identity,
  projection hash and mode) and `helper` (the installed helper is missing,
  unsafe or differs from the projection).

It reuses the updater's election and helper readers, and a parity test compares
the verdict with `ingress-hold.py`. Before `ingress_recovery_v1` enablement,
owned admission must take over activation, rollback and reopen.

The same function maps a refusal to a result at every site:

- Updater-broken reason: the run fails at step `ingress`, exit 1.
- Owner-held reason: an activation is `skipped`, a withheld rotation and a
  reopen are a warning, and the exit is unchanged.

Sites: `reopen_ingress` returns `closed` before any clear or probe;
`Activator.activate` raises `ActivationDeferred` before any journal write and
the run writes the caller's step and manifest; the rollback inside
`Activator.recover` restores services, keeps the hold, skips the Caddy start and
commits `rolled_back`, as for a pending public secret; a withheld rotation sets
the outcome `closed`. The deploy hold is never cleared outside `open_ingress`.

## One open function

`open_ingress` is the only caller of `clear_hold`. It checks pending public
secrets and the gate, writes the intent record `opening`, records the owed
start, clears the hold, starts Caddy, probes the edge, rewrites the record as
`verified`, discharges the owed start and removes the record. The reopen and the
activation's edge step both call it. Housekeeping never clears a hold, so a hold
kept by a rollback or set after the probe stays for the reopen. Only the holds
store (`Holds.clear`, and `reconcile` for a non-deploy hold), `HostHolds`'s
fallback and the executor remove the hold file. Who may mention a hold, an edge
unit, a closer or an opener is a reviewed list
([the caller scan](#the-caller-scan)). When the holds directory is missing,
`Host.clear_hold` falls back to `HostHolds.clear_canonical`, which removes the
canonical file under the holds lock.

`Holds.reconcile` always restores a `clearing` deploy marker to held: a clear
that crashed leaves a state the verified reopen finishes either way, and
finishing it would open a window in which the gate admits a start. There is no
clear proof. The operator's own `hold clear deploy` keeps the deploy lock
throughout ([deploy lock](deploy-lock.md#holds-lock)). It first checks that both
copies of the reopen record can be removed; if not, it refuses with
`deploy: hold clear deploy refused: reopen record not removable: <cause>; nothing written`,
exit 1, and changes nothing, also before a ledger's manual clear. Without a
ledger it then, under the holds lock, releases the record and clears the hold; a
failure exits 1 with `deploy: hold clear deploy failed: <cause>` and keeps the
hold. With a ledger, after the manual clear commits, it stops the edges and then
releases the record under the holds lock, attempting both; a failure exits 1
with `deploy: hold clear deploy failed: <cause>; ledger blocked manual`. The
release discharges the owed start only when a reopen record exists and its boot
is readable and equal to the readable current boot, whoever of the updater's
paths wrote that record; the operator then starts Caddy by hand
([keep Caddy closed](../runbooks/deploy.md#keep-caddy-closed)). Otherwise, after
a reboot or with an unreadable boot, it only removes the record and the boot
start proceeds. With no record it changes nothing else. An operator clear that
crashed half-way is restored; the operator runs it again. If `hold clear deploy`
fails or is killed after its release, the deploy hold (canonical file, or marker
`held` or `clearing`) stays, so the next run reconciles it and reopens Caddy
through the verified path, or fails visibly; it never leaves Caddy down with
nothing recorded. Bootstrap removes the record as
[the reopen record](ingress-reopen-record.md#the-intent-record) describes.

## The caller scan

Who may mention a hold, an edge unit, a closer or an opener is a reviewed list.
An AST test (`hold_callers_test.py`; scanner `hold_callers_*.py`; the list and
the role definitions in `hold_callers_registry.py`) scans every Python file
under `deploy/host`. It fails until each function it reports has a `REGISTRY`
entry, and prints the key to add and the allowed roles with their definitions.
The scope below is frozen: a listed form that stops being caught is a
regression, and anything outside the list is a known limit that review covers.
The scan is a tripwire, not a defence against deliberate obfuscation.

It reports a function whose own body:

- Names a hold: a hold file name, or its end from a hyphen, alone or after a
  `%s`, `%(x)s` or `{}` placeholder (`'-hold'`, `'%s-secret-hold'`);
  `paths.hold`; `CANONICAL`, `PUBLIC_FILES` or `LEGACY_FILES`; or a package
  function or property that returns one. Hold names come from `CANONICAL` and
  `PRIVATE` in `deploy_ingress_holds.py`, so a new hold kind must be added
  there. `deploy-hold-ownership.json` and `trachuan-holds.lock` are not holds.
- Names an edge unit: a word with an `EDGE_UNITS` key as one of its `-./@:`
  parts, after decoding the systemd escapes `_2d`, `_2e` and `_40`, or
  `EDGE_UNITS` itself. Edge names come from `EDGE_UNITS` in
  `deploy_host_caddy.py`, so a new edge unit must be added there. A bare
  `'caddy'` dict key or message counts as well (accepted noise); `.json` and
  `.caddy` files, the `caddy-permit` and `caddy-start-owed` records and the
  volume units whose `.volume` files are in `deploy/host/quadlet` do not, as a
  volume name, `.volume` file or `-volume` unit. The scan reads those files, so
  a Caddy volume missing there counts as an edge unit.
- References a tracked closer or opener by name (`TRACKED`), and
  `BootstrapIngress.start` as `.start` on any receiver in a module that imports
  or defines `BootstrapIngress`, unless the scan resolves the receiver to
  another class.
- Removes or rewrites, under the holds state directory (`paths.holds_state`, the
  parent of `paths.hold` and `STATE`, not the deploy state directory
  `paths.state`), a path whose last part it cannot fold to a constant.

A value counts however it reaches the function: as a literal or one of its
whitespace-separated words; through `+`, `%`, `str.format`, `str.join`, slicing
and f-strings that fold to a constant, anywhere in the function; through a
local, module-level, class-body or imported constant (`NAME`, `C.NAME`,
`self.NAME`, `module.NAME`, `from module import NAME as other`); through a
parameter default; through an assignment, tuple unpacking, loop or `with`
target, or an attribute assigned from such a value; and, for a hold, through the
return of a package function or property, and for a removal, through an imported
or assigned alias of a removing function.

The test checks three declared roles itself:

- A hold entry declared only `read` has no call that removes, clears or rewrites
  a value naming a hold: a removal or rename, a write-mode open, `write_bytes`,
  `touch`, `chmod`, a copy onto it, a hold clear helper, or a package function
  that removes its parameter.
- An edge entry without `stop` contains no verb `stop`, `kill`, `disable`, `rm`
  or `restart`, and one without `start` no `start`, `restart` or `enable`. A
  verb is a single-word string, a word of a string that also has `systemctl`,
  `podman` or `busctl`, an item of an argv tuple or list, or such a value of a
  constant the function uses. Other multi-word strings are messages.
- A closer or opener entry declares exactly the roles of the tracked names it
  references.

It does not see values built at run time (input, files, the environment, calls
it cannot fold); reflection other than `getattr`, `attrgetter` and
`methodcaller` with a constant name; receivers it cannot resolve, apart from the
`BootstrapIngress.start` rule; class attributes reached through an instance, a
subclass or another module; verbs that reach a command through data it cannot
fold; or roles declared broader than the code needs. Among folds it does not
see: a hold name built from tuple-unpacked locals (`a, b = 'deploy', 'hold'`),
`str.join` over a parameter default, and `str.format` with keyword or starred
arguments (`'{a}-{b}'.format(a='deploy', b='hold')`, `'{}-{}'.format(*parts)`).
It also counts `.start()` as `BootstrapIngress.start` when the receiver comes
from a constructor outside the package (`threading.Thread(...).start()`) in a
module that imports `BootstrapIngress`. Those are review's job. A second test
lists every line outside Python under `deploy/host` that names the deploy hold,
or names an edge unit together with a stop, kill, restart, disable or `rm`.

## The owed start

The owed Caddy start, the reopen intent record (`opening` and `verified`, bound
to the boot) and the state table that decides each run are in
[the owed start and the reopen record](ingress-reopen-record.md). `open_ingress`
records the owed start before it clears the hold and discharges it after the
edge probe.

## One readiness function

`reopen_ingress` returns an outcome: `idle` (no hold, or a `started`,
`recovering` or `stopped` journal that recovery owns), `open`, `pending` (a
public pending record keeps the hold), `closed` (the gate refuses; reason named)
or `failed` (any step raised; it set the hold, cancelled both edges and names
the cause). Interrupts propagate after the hold is set. `Activator.recover`
calls it for an absent, `activated` or `rolled_back` journal and `Secrets.run`
calls it at the end of the due and not-due paths when the phase has not failed.
The `Updater` keeps the last outcome, and one function (`merged`) combines them:
an `idle` or missing outcome never replaces a remembered one, and only a later
non-idle outcome (`open` included) does. A rollback that reopens Caddy reports
`open`, which replaces a remembered closure; an activation deferral joins
through `combine` like a withheld rotation. The withheld outcome has its own
kind (`withheld`), because Caddy may keep serving. Within one run a reopen that
returned `closed` or `failed` is not tried again until a phase replaced a secret
or an activation succeeded. A failed outcome is cleared when an activation
completes.

`Updater.failure` checks the journal first and runs the pending check and
recovery only for a `started`, `recovering` or `stopped` journal. If this run's
reopen had failed before the activation, a rollback that fails at its edge step
commits `rolled_back` with the hold kept, not `stopped`, only when the hold
exists and the ingress is not unverified, so a later Vault fix can reopen. A
rollback that reopened Caddy clears the remembered outcome.

## Reporting

One function at the end of `Updater.locked` writes the ingress line from the
outcome, for normal ends, failures and interrupts alike:

- `failed` or `pending`: result `failed` at step `ingress`, exit 1, even when
  corpus, frameworks or secrets also failed. The text is appended to an existing
  failure reason, never replacing it; a `stopped` or `rolled_back` status keeps
  its status and step; a `current`, `ok`, `verified` or `skipped` result is
  replaced (`skipped` keeps its reason in front of the ingress text). The text
  says `deploy hold kept` when the hold exists and the edges are not left
  unverified; `edges stopped without a hold; reopen record kept` or
  `edges stopped without a hold or a reopen record` when the edges were stopped
  but no hold exists, by whether an `opening` record reads back; otherwise
  `ingress may be open unverified`. The
  [deploy runbook](../runbooks/deploy-holds.md#reopen-failures-at-step-ingress)
  gives the operator's step for each.
- `closed` by another owner (`hold`, `ledger`, `enabled`): a warning at step
  `ingress` naming the reason; status and exit are unchanged.
- `closed` by the updater's own or broken state (`unreadable`, `projection`,
  `election`, `helper`): result `failed` at step `ingress`, exit 1, from the
  first write on, like `failed` and `pending`. A withheld rotation says
  `rotation withheld: updater state: <reason>`, because Caddy may keep serving.
- No outcome but a deploy hold still exists, the journal is not `stopped` (an
  unreadable state is not `stopped`) and the result would claim success: the
  refusal reasons above apply, and an open gate is `failed` at step `ingress`.

While a `failed` or `pending` outcome is remembered, `Result.write` applies the
same combination to every write, so `noop`, `verified`, `ok` and the images
phase never publish a success status that corpus or frameworks then run under:
the ingress failure is written first and later phases append to it. When the
outcome becomes `open`, the run republishes the underlying result, so
`result.json` and the exit code agree. The ingress failure is logged once.

A result or log write that fails is reported as in
[when a result cannot be written](ingress-reopen-closing.md#when-a-result-cannot-be-written).

A run never ends `ok` or `current` with exit 0 while the deploy hold exists,
unless the journal is `stopped` or another owner holds the closure. The secrets
result reads `release: <code>` for a failed reopen. A not-due secrets run
rewrites a stored `portal:`, `connector:` or `release:` failure as `current`
once it passes, and never replaces or clears a stored Vault failure, which only
a due run can recheck; a not-due `skipped` result is the same. The kind is a
field of `secrets.json` (`vault`, `private`, `withheld` or
`private_withheld_<reason>`), never read from the message; a file without the
field is decoded by its old prefixes. A `withheld` result, failed or `skipped`,
makes the next run due so it rechecks. When an owner-held rotation coincides
with a private failure and no independent public failure or pending public
record, the composite kind preserves the owner-held reason and uses the private
retry cadence. The result's `withheld_checked_at` records the last public probe
without changing the public success time, so a withheld hourly probe is not
repeated every run. Missing, invalid or future probe times do not postpone the
ordinary deadline, and a missing public success always makes the run due. A
not-due private retry keeps both reasons until the private failure clears, then
records a withheld skip so the next run retries the rotation. Pending records,
holds, forced runs and the hourly deadline still make a run due. A public
rotation withheld by the gate still runs the private partitions and the reopen;
the `secrets.json` result it then writes and the exit code are in
[admin portal secrets](admin-portal-secrets.md#state-and-retries).

## Rollout

`deploy-policy.json` lists the portal and connector secret names. A release may
list them before the operator creates them: a partition whose names Vault
reports absent and that leaves no trace on the host is
[not configured](admin-portal-unconfigured.md) and skipped; once any trace
exists, a wanted secret absent from Vault and Podman is a real failure and
engages its partition.
