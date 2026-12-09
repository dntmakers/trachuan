# Ingress recovery activate compensation

This completes [committed authority](ingress-recovery-authority.md). It owns how
a superseded `transfer.route=activate` is undone: the retained forward root, the
inverse mode root, compensation replay and the durable cuts. The
[aborted activate close](ingress-recovery-authority.md#pending-policy-and-aborted-closes)
owns the closed ledger's owner, release and exits.

## Aborted activate compensation

Supersession before durable `wal:null` aborts activate, even if next equals the
step count or the activate bytes were already fsynced. First compute the full
old live closure and retain the forward root as accounting-only evidence. Stage
the canonical inverse root: one file effect for deploy-mode,
before=`activate\n`, after=`verify\n`. Preserve both roots and their payloads,
or reject publication on a bound/error without dropping anything. The forward
root is never replayed by the new close/repair/ordinary work scanner.

Record the new close with the inherited committed frontier and no proposed
admission. Its hold links run under the short lock as usual. Mode compensation
runs only under deploy/backup locks through a current-generation closed
reconcile WAL; emergency closure code must not acquire those locks while holding
the short lock. Both run only in the root updater's `deploy_ingress_*` modules,
never in the gate-only helper
([packaging](ingress-recovery-packaging.md#root-mutations-live-in-the-updater)).
Until compensation commits, root/permit/admission progress stays blocked. Nested
supersession carries both obligations through live_refs and still inherits the
original committed policy, not any intended automatic value.

| Observed mode under the current closed generation | Compensation action                                                                                               |
| ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| exact verify bytes                                | Verify safe descriptor/bytes and sync file/parent; record accounted-for postcondition without rewriting activate. |
| exact activate bytes                              | Write/fsync the fixed verify payload, sync parent and reread/check exact bytes before progress.                   |
| absent, malformed, unsafe or other bytes          | Remain blocked, preserve evidence; use explicit closed repair. Do not overwrite an unrelated writer.              |

The forward and inverse roots have deterministic canonical contents and
therefore stable hashes. Repeated supersession deduplicates them rather than
appending a parent chain or another inverse. An interrupted compensation WAL is
replayable only toward verify. Its new owner never switches back to the retained
forward work. Verify durability and current generation before atomically
discharging both roots as the
[mode pair](ingress-recovery-discharge.md#one-unresolved-mutation-per-alias).
Other unresolved roots remain.

Once compensation and all other accounting finish, the ledger leaves only
through the
[aborted activate exits](ingress-recovery-authority.md#pending-policy-and-aborted-closes);
an aborted request cannot revive itself. If activate's null-WAL commit was
durable before the new failure, it is already committed automatic authority:
normal bounded steady recovery applies and no abort compensation is invented.

## Reachable durable cuts

| Durable record at failure                                            | New close authority and mode handling                                                     |
| -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| Before takeover intent                                               | Original forbidden; no takeover authority.                                                |
| Takeover intent, between either link, next complete but WAL non-null | Inherit forbidden; unowned closure; retained takeover is never executable permission.     |
| Takeover null-WAL commit                                             | Operator is committed; later failures carry operator.                                     |
| Before activate intent                                               | Operator; mode verify.                                                                    |
| Activate intent before mode write or after unsynced rename           | Operator; retain forward plus inverse, account only toward verify.                        |
| Activate mode file durable, cursor old or complete, WAL non-null     | Operator; inverse restores verify before discharge/admission.                             |
| Compensation intent/write/cursor, followed by another supersession   | Same prior committed frontier; same retained pair; only inverse can execute.              |
| Activate null-WAL commit before interruption                         | Automatic is committed; no abort compensation.                                            |
| Proposed stricter policy while another WAL is pending                | The stricter value remains effective; nested closure cannot restore a weaker prior value. |

Model vectors must inject interruption at every file/ledger write boundary and
at every activate/cancel/nested-close prefix, checking policy before and after
replay. Assert no forward activate write after cancellation, no grant from
intended state, exact source/target/proof equality, fresh steady preserved
verification, unchanged episode, live retention until accounting and bounded
root deduplication. These are model obligations; actual descriptor/systemd host
proofs remain separate.
