# Paired activation recovery

[Corpus release changes](corpus-release-changes.md#recipe-changes) owns the
signed inputs, preparation and activation of an image/corpus pair. This note
owns durable intent, rollback and recovery. An open pair always runs before
ordinary image, corpus, frameworks or secret-driven service recovery; only
read-only checks and required secret reconciliation may precede it.

## Durable record

Extend `state.json`'s existing image `journal` with optional `pair`; preserve
its top-level version. The
[shared contract registry](release-contracts.md#contract-registry) selects
`pair_v1` for pair records, `serving_state_v1` for association snapshots and
`sigstore_root_v1` for root snapshots, including ordinary operations before the
first pair. The bridge reads these but emits exact old state/journals and uses
old probe gates until selection enables them. Null or absent `pair` means
ordinary image activation. Keep `target`, `previous`, `baseline`,
`restart_postgres`, `status`, `step` and `authorization` from the image journal.
When their contracts select them, new operations require `previous_serving` and
`verification_root`. The former snapshots the pre-operation association; the
latter pins committed trust before any install, as
[Sigstore trust](sigstore-trust.md#host-root) defines. The common receipt
survives both forward commit and baseline restoration. `journal.step` is the
only pair phase; there is no `pair.step`.

```json
"pair": {
  "version": 1,
  "operation_id": "<32 lowercase hex>",
  "action": "forward",
  "outcome": null,
  "corpora": {
    "law": {
      "mode": "new",
      "previous": {
        "manifest_hash": "<64 lowercase hex>",
        "database": "corpus_vn_20261201_1",
        "oid": 41001,
        "dump_sha256": "<64 lowercase hex>"
      },
      "target": {
        "manifest_hash": "<64 lowercase hex>",
        "database": "corpus_vn_20261205_1",
        "oid": null,
        "dump_sha256": "<64 lowercase hex>"
      }
    }
  }
}
```

`corpora` has exactly the targeted kinds; unchanged active kinds are checked
against state and protected but have no target entry. A frameworks entry uses
the same shape; `previous` alone may be null for its first activation. `mode` is
`new` or `retained`; `action` is `forward` or `rollback`. Positive integer OIDs
and all other identifiers obey their existing kind's record rules. Store full
baseline and target signed artifacts before this write; their verified manifests
supply recipes, heading/summary metadata and database names. Tables never choose
a target or command. The query model comes from the retained image manifest, not
from a mutable model pointer.

[Inverse retirement evidence](paired-activation-retirement.md) owns
`operation.inverse` and `inverse.retired_at`. Reversal follows the same
[confirmed-retirement protocol](corpus-release-host-recovery.md#retirement-identities-and-confirmed-clocks);
it never reuses the forward clock.

For a pair, `journal.step` is `preparing`, `prepared`, `switching`, `swapping`,
`probing`, `committing`, `reverting`, `restoring`, `complete` or `stopped`.
Outcome is null, `committed` or `reverted`; `complete` requires a non-null
outcome. Journal status remains `started` until commit, `recovering` during
reversal and image restoration, and then `activated`, `rolled_back` or
`stopped`. Kind-specific restore-operation steps remain separate restore
progress, not another pair phase. Validate the cross-field combinations, hashes
against sequence bindings and target references against the verified image
manifest. A malformed or missing required member stops recovery with the hold in
place. Do not rebuild an open pair's evidence from tables.

Persist the journal before beginning any corpus operation, then write each
kind's operation using the same operation ID. Persist each target OID before its
restore. Every irreversible stage has its preceding intent synced with
`deploy_io.atomic`. `State.commit_pair` records `journal.step: committing`
intent first, then performs one atomic state write that settles all kinds,
accepted hashes, serving association and committed verification root with the
image journal. Its preflight floor inequalities preserve the stored floor;
ordinary image trust cutovers follow the
[verification lifetime rule](sigstore-trust.md#verification-after-a-trust-commit).
It must not call `State.activate` and `State.settle` separately. A bounded
preflight validates the largest projected state write. The pair record has the
limit in [host budgets](budgets-host.md#paired-activation).

An open pair protects every baseline and target database, OID, model and
artifact from every cleanup path. `Records.reconcile`, `Corpus.recover`,
adoption and `Corpus.conclude` delegate matching operations to `PairActivator`;
they cannot finish, seed over, close or prune them independently. If a per-kind
record is lost or unreadable, reconstruct only from the checked pair intent and
signed artifacts, require catalog OIDs and owners to agree, and recheck both
databases. A missing OID after a `creating` intent permits only that new target
to be recreated under the existing drop rule. Loss of root `state.json` remains
the existing bootstrap case, not pair inference.

## One recovery rule

Recovery depends only on durable phase, never on whether the previous run
returned cleanly. Obtain deploy and backup locks and complete the reserved-label
helper sweep before inspecting an open journal. While `journal.step` is
`preparing` or `prepared`, always revalidate the baseline, pinned artifacts,
sequence bindings, catalog and restore progress, then resume preparation or
wait; keep the old bundle serving. A deterministic invalid target is refused by
the existing activation rules, not inferred from a crash. A newer target cannot
supersede an open operation until safe abort or reversal.

From `switching` through `committing`, any open journal always reverses, whether
the cause was failure, stop, kill, reboot or a normal return. Write the hold,
confirm Caddy stopped and stop web/server/migrate/queryembed before reversal. An
atomic committed state is terminal and never follows the precommit reversal
path.

Use the journaled auth schema baseline and stored release floor on every
recovery attempt. Before commit, verify all recovery evidence with the journal's
pinned baseline root, regardless of which policy the installer last wrote. After
a committed trust cutover, use only state's committed root and floor; the old
journal root is not a fallback. If a baseline manifest/model is missing, its
signature fails, a baseline database OID/owner differs, the floor excludes its
image, or the auth schema changed, persist `stopped`, leave Caddy held and
report the named cause. Never restore an auth backup or waive the schema/floor
rule to recover a pair. If PostgreSQL must be restored to its previous
compatible image to read auth, use `Host.restore_postgres` first, then reacquire
the advisory lock and repeat all baseline and pointer checks. No stronger role
connects to a restored corpus than
[corpus activation](corpus-release-activation.md#trust-in-the-dump) permits.

| Durable state on entry                                | Observed pointers                      | Recovery                                                                                                                               |
| ----------------------------------------------------- | -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `stopped`                                             | any                                    | Keep the hold and report the recorded cause; no pointer writes or drops.                                                               |
| Any persisted inverse confirmation                    | any target pointer                     | Stop and alarm; target pointers contradict confirmed reversal.                                                                         |
| `preparing` or `prepared`, however the run ended      | every expected baseline                | Revalidate, then resume preparation or wait without switching services.                                                                |
| `switching` through `committing`, state commit absent | all baseline                           | Finish baseline pointer metadata idempotently, then restore/probe old images and model.                                                |
| Same open phases                                      | all target                             | Reverse the pointer transaction, then restore old images/model.                                                                        |
| Any open state                                        | mixed baseline/target pointers         | Stop and alarm; never infer a partially completed transaction.                                                                         |
| Any open state                                        | an unexpected pointer, OID or metadata | Stop and alarm without pointer writes or drops.                                                                                        |
| `reverting`                                           | all target                             | If every inverse confirmation is null, rerun the inverse from frozen inverse plans, then finish and restore; otherwise stop and alarm. |
| `reverting` or `restoring`                            | all baseline                           | Repeat the inverse finish and image restore safely.                                                                                    |
| Atomic commit present with `committed`                | all target                             | Verify full target bundle and resume ingress; do not reverse a committed pair.                                                         |
| Terminal `reverted`                                   | all baseline                           | Verify full baseline bundle and resume ingress.                                                                                        |
| Any other combination                                 | any                                    | Stop and alarm with the hold; no pointer writes or drops.                                                                              |

For a first frameworks activation, null is its baseline pointer. Only compare
and remove the exact pointer introduced by this operation; never remove an
unrelated row. If no target pointer was written, leave null unchanged. Mixed
observations are fail-closed even if a server forged them: auth tables cannot
prove which host file or service write succeeded.

`PairActivator.revert_pointers` is one idempotent auth transaction under the
same advisory lock, locking pointer rows in law-then-frameworks order. Require
every pointer and summary field to match the verified targets or exact baseline,
consistently for all members. Atomically restore baseline pointers and derived
summary/heading fields, remove their retired rows and append checked `reverted`
rows. The transaction starts no retirement clock.

Finish inverse retirements using the
[durable inverse evidence](paired-activation-retirement.md#confirmation-and-finish)
before updating host records.

Update host records with baseline active bindings and failed-target retirements
at inverse times; keep operation/inverse evidence until terminal commit. Persist
`restoring`, restore previous images/bundle/model under ordinary auth-schema and
release-floor gates, then run loopback and edge probes. One atomic state write
marks `rolled_back` with outcome `reverted`, restores the snapshot association
and baseline root, and preserves failed image/corpus sequence bindings. Reversal
never decrements sequences or reopens authorization. Failed or interrupted
inverse transactions, finishes, record writes or probes keep the hold and retry
from durable intent. Only a verified terminal bundle can clear it.

## Authorized rollback after commit

The existing rollback authorization binds the exact current and retained target
image manifest hashes. Version 2 adds required `current_corpora` and
`target_corpora` fields; all other fields keep the version 1 shape. Both maps
have exactly `law` and `frameworks` keys. `current_corpora` values are exact
active corpus manifest hashes, with null only for absent frameworks.
`target_corpora.law` is the forward pair's law descriptor
`{country,rel,manifest_sha256,artifact_digest}`; its frameworks value is the
forward frameworks descriptor or null. Unknown fields and kinds fail. An
existing active kind cannot be removed. Version 1 keeps corpora unchanged and
respects the floor. Under the [patch proposal](embedding-recipe-readers.md),
`manifest.py:rollback` requires equal service pairs or a shared current class.
The host repeats this and checks every active pair against the target registry
before shutdown. Only `pair_v1` selection enables version 2 publication and
acceptance. An authorization's version alone cannot enable it.

For recipe rollback, re-sign the older corpus releases first through their own
signing workflows. The authorization names those new hashes, with new corpus
sequences and unchanged dump/recipe identity. Unchanged compatible kinds keep
their current hashes and need no re-sign. `rollback.yml` takes these maps as
explicit dispatch JSON inputs, verifies their artifacts and signatures, checks
current image identity and signs/publishes in the existing rollback channel. The
host additionally compares changed releases with its retained serving-bundle
association and verifies compatibility for every resulting active kind; the
workflow has no host state. Immutable OCI descriptors keep discovery independent
of mutable tags. `current_corpora` pins what the rollback expects to replace.

Before consumption, `Updater.apply_rollback` calls
`Store.retain_authorization(hash, directory)` to atomically retain the exact
`manifest.json` and `manifest.sigstore.json` under
`/var/lib/trachuan-deploy/rollback-artifacts/<hash>/`, sync both and verify the
retained bytes. `journal.authorization` references that hash; it is not evidence
without both retained files. `Store.load_authorization` rechecks hash, canonical
shape, signature, sequence binding and journal current/target fields using the
journal's pinned root, with no registry lookup. A missing or altered file holds
ingress and stops recovery. Pruning protects these files and their root until
recovery is terminal, including a stopped journal.

Then compare all current corpus hashes with local state, verify new target
corpus authorizations, retained database identity, schema and floor, persist the
journal's pre-operation association/root, and consume authorization before any
service change. Pass the retained authorization into recovery after reboot.
`PairActivator` follows the same activation and recovery path with
`action: rollback`, using those pending re-signings as its targets. A target
image's original `corpus_release` hashes bind its original activation; rollback
uses its newly signed equivalent corpus hashes. Store the resulting actual
image/corpus association in root state so later code-only rollback does not
mistake the original references for what is active. For rollback journal
validation, the signed rollback's target descriptors replace the image
manifest's original pair references; both are still verified independently.

Persist associations in an optional root `serving_bundles` map when
`serving_state_v1` is selected, including ordinary deploy or bootstrap before a
pair. Missing baseline evidence refuses selection; it is never an empty map. It
is keyed by image manifest hash, each value exactly
`{corpora:{law:<hash>,frameworks:<hash>|null}}`. Every atomic image commit,
including ordinary code-only deploy, paired activation, authorized rollback and
failure recovery, writes the association for the image becoming active.
`State.bootstrap` seeds it from verified serving artifacts in the bootstrap
state write. Ordinary corpus activation updates the active image's association
in its atomic settlement, even when the image hash does not change. Before any
image operation, persist `journal.previous_serving` as an immutable snapshot of
the association being replaced; recovery uses that snapshot, not a map entry
changed later. Extend `State.activate`, `State.bootstrap`, `State.settle` and
`State.commit_pair` together. Prune map entries only when their image is neither
active, retained nor journal-protected. Seed the enabled baseline only from
verified active corpus artifacts and catalog records. A changed or absent
association blocks recipe rollback; it never authorizes a pointer from a table
row.

A failed authorized rollback recovers to its journaled current serving bundle,
not to the target image's original pair. Retained images, model files and signed
corpus identities all need to remain available; a retained image alone is not a
rollback promise. Re-signing outside the database retention window is refused
for paired rollback. Use a newly evaluated forward release instead.

## Tests, results and rollout

Add `pair_activation_test.py`, `pair_recovery_test.py`, `pair_rollback_test.py`
and PostgreSQL proofs beside the updater's existing activation suites. Extend
shared image/rollback fixtures, state validation, record reconciliation, pruning
and stop/hold tests. The implementation must:

- reject wrong/mutable corpus references, wrong kind/signer, replay, failed or
  superseded hashes, schema/floor changes and an incompatible unchanged kind;
- exercise law-only and law/frameworks pairs, first frameworks activation,
  retained targets, model change and unchanged-model recipe change;
- inject failure and SIGTERM/SIGKILL before and after every journal, pointer,
  host-record, service, edge-probe and atomic state write;
- prove atomic pointer/journal swaps and reversals, exact summary/heading
  restoration and no mixed-bundle ingress; pause over seven days before either
  commit and crash around confirmation/metadata writes without starting clocks
  early, reusing the forward clock or drifting stored times;
- handle PostgreSQL restart and lock reacquisition, lost per-kind records,
  unknown pointers/OIDs, forged journal rows, unexpected schema and prune races;
- prove forward/rollback sequence bindings survive recovery, both result paths
  report failure and the same recovered bundle survives a second interruption;
- cover ordinary image deploy, bootstrap and rollback association writes, plus a
  later corpus refresh without changing the journal's baseline snapshot;
- kill after authorization retention, journal persistence and consumption, then
  recover with registry access blocked; reject missing/altered retained bytes;
- kill preparation and cleanly return a wait at the same phase, requiring the
  same revalidation/resume decision; kill every post-`switching` phase and
  require reversal using the pinned precommit root;
- kill after `reverting` intent but before inverse SQL, then retry with null
  confirmations; any persisted inverse confirmation plus a target pointer stops,
  as do target pointers at `restoring` and every unlisted combination.

Results use existing deploy/release status values and alarms, with `pair_id`,
step and affected manifest hashes. Write the image result and one result per
affected corpus kind; never log SQL, dump stderr or licensed values. A stopped
pair reports `deploy_failed` and each affected `release_failed`, plus the
existing integrity codes for pointer/OID disagreement. No new cloud service or
alarm channel is introduced.

The release order and floor gate are in
[corpus release changes](corpus-release-changes.md#implementation-and-release-order).
Both kinds' v2 readers learn `operation.inverse` before the pair baseline.
Ordinary operations omit it; only selected `pair_v1` writers add it after the
confirmed floor. The v1 bridge emits neither inverse fields nor pairs. Add the
coordinated re-signing/rollback runbook before enablement. Prove interruptions
first with synthetic local PostgreSQL, then a 2099 host release. Drafting runs
no tests or host operations.
