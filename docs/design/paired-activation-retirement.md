# Paired retirement evidence

[Paired recovery](paired-activation-recovery.md#one-recovery-rule) owns the
inverse pointer transaction and baseline restoration. This note owns its durable
retirement evidence; the
[confirmed-retirement protocol](corpus-release-host-recovery.md#retirement-identities-and-confirmed-clocks)
remains the authority for ordering and clocks.

## Frozen inverse plans

Paired v2 kind operations require `operation.inverse`, initially null, then
`{retirements:[{database,oid,dump_sha256}],retired_at:null}` before reversal.
Its only candidate is that kind's failed target from checked pair intent, with
intact catalog binding. Persist all plans, then `reverting`, before inverse
pointer writes; complete partial planning without replacing existing plans.
`inverse.retired_at` records host confirmation; forward `operation.retirements`
and `operation.retired_at` stay unchanged.

## Confirmation and finish

Apply the confirmed-retirement protocol with `operation.inverse` as its plan.
Confirm inverse commit from the command result or by rechecking baseline
pointers, metadata and required bindings. Persist each `inverse.retired_at` once
before separate `finish_retirements`; never reuse the forward clock or an auth
timestamp. Pointer or `reverted`-row guards cannot skip this finish, including
when all pointers are already baseline. Repeated finish uses the stored inverse
time. A lost acknowledgment may lengthen protection. Reconstructed per-kind
records recover plans only from checked pair intent, leave confirmation null and
reconfirm; tables cannot supply the time.

A non-null inverse confirmation requires baseline pointers. Target pointers with
such evidence stop recovery even if another kind's confirmation is still null.
With every inverse confirmation null, `reverting` may still have all target
pointers after a crash before inverse SQL; retry from the frozen plans. Neither
case reuses a forward confirmation or starts a clock in the pointer transaction.
