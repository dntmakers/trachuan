# Release contract selection

Proposed. This note owns authenticated baseline mapping, contract selection and
its durable receipts. [Release floor](release-floor.md#contract-rollout) owns
reader-before-writer order and the interruption proof. Feature notes own their
formats, checks and migration procedures.

## Authenticated advertisement

Add `deploy/host/release-contracts.json` to the host bundle. The signed image
manifest's existing `host_bundle.sha256` and `host_bundle.size` authenticate its
exact bytes; no image-manifest or deploy-policy key is added for this mapping.
The descriptor has exactly these fields:

```json
{
  "version": 1,
  "baselines": {
    "updater_boundary_v1": { "reader_floor": 101, "producer_floor": 102 }
  },
  "enable": ["updater_boundary_v1"]
}
```

The numbers illustrate the shape, not production sequences. Each baseline is a
positive image sequence from a verified signed release. `reader_floor` is the
first sequence after which every eligible updater understands this contract,
including its dormant serializers, consumers and the receipts below.
`producer_floor` similarly covers every eligible runtime producer, helper or
target bundle. Use the reader sequence for both when no separate producer
baseline is needed. The required stored floor is the maximum of both values for
every selected contract. Baselines describe a compatible release interval, not
just one successful image; a later release may not remove that support.

`baselines` may contain only names in the registry below. `enable` is a sorted,
unique array of registered names with a baseline entry. An absent entry grants
no new behavior. An empty array advertises support without enabling anything.
Both nested baseline fields are required; reject booleans, nulls, zero, unknown
versions/names/fields, duplicate keys and any missing required field. Bound the
descriptor to 16 KiB before decoding. Each receipt's canonical form has the same
bound, within the existing journal and projected-state limits. Do not add an
unbounded extension map.

The first bridge omits this file because its actual signed sequence is not yet
known. After its successful deployment, the coordinator records verified
baseline sequences in a reviewed descriptor with `enable:[]`. The separate
floor-setting release may carry that advertisement while retaining all old
production output and gates. Only a later enabling commit adds names to
`enable`. Never predict a GitHub run number or derive a baseline from a tag,
commit order, the candidate's own sequence or its proposed policy floor.

## Contract registry

Each row is one selection using the same algorithm, not a separate rollout
mechanism. Readers include ordinary activation, rollback, failure recovery,
bootstrap and corpus settlement wherever the listed data is used.

| Name                   | Reader and producer baseline must cover                                                                                                 | Selected behavior and owning contract                                                                                                                                                                                                            |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `serving_state_v1`     | All state/journal readers and association writers                                                                                       | `state.serving_bundles`, `journal.previous_serving` and their ordinary/bootstrap/corpus writes; [serving associations](paired-activation-recovery.md#authorized-rollback-after-commit).                                                          |
| `sigstore_root_v1`     | Both policy readers, bundle/installer root readers, every host/CI verifier and trust-changing run exit                                  | `sigstore_root`, `state.verification_root`, `journal.verification_root` and pinned verification; [host trust](sigstore-trust.md#host-root).                                                                                                      |
| `updater_boundary_v1`  | PAM-free launch/cancellation, confinement probe, reserved helper sweep and capped helper paths                                          | Required early confinement, startup/pre-helper sweep and payload caps; [updater boundary](updater-processes.md#implementation-proof-and-rollout).                                                                                                |
| `serving_bundle_v1`    | Strict host consumer and the real server's version-1 endpoint                                                                           | Required bundle-identity readiness in all ingress-resume paths; [readiness](serving-bundle-readiness.md#host-acceptance).                                                                                                                        |
| `image_v2`             | Both image readers, model selection/retention and target queryembed recipe description                                                  | Version-2 image publication, `query_model`, immutable model selection and preparation; [model rollout](query-model-distribution.md#retention-failure-and-rollout).                                                                               |
| `activation_record_v2` | Both policy readers, both kinds' v1/v2 record readers and complete v2 recovery/cleanup                                                  | `activation_record_version:2`, v2 serialization and closed-record migration; [record cutover](corpus-release-host-recovery.md#release-order-and-rollback).                                                                                       |
| `pair_v1`              | Pair/rollback readers, coordinator, inverse recovery and result readers; every eligible image has the proven ordinary v2 model baseline | Non-null image `corpus_release`, `journal.pair`, pair results and rollback version 2; [pair rollout](corpus-release-changes.md#implementation-and-release-order) and [rollback](paired-activation-recovery.md#authorized-rollback-after-commit). |
| `ingress_recovery_v1`  | Every hold writer/fallback, ledger/WAL reader, operator CLI, installer, Caddy startup gate, recovery path and result consumer           | Owned conditional clear, current-boot opening and held bootstrap; [owned ingress recovery](ingress-recovery-ownership.md).                                                                                                                       |

Dependencies are closed before selection: `sigstore_root_v1` and
`serving_bundle_v1` require `serving_state_v1`; `serving_bundle_v1` also
requires `sigstore_root_v1`. `image_v2` requires `updater_boundary_v1`,
`sigstore_root_v1` and `serving_bundle_v1`. `pair_v1` requires exactly
`serving_state_v1`, `sigstore_root_v1`, `updater_boundary_v1`,
`serving_bundle_v1`, `image_v2` and `activation_record_v2`.
`ingress_recovery_v1` directly requires `updater_boundary_v1` and
`serving_bundle_v1`, including their existing transitive requirements.
`activation_record_v2` may enable independently. These are prerequisites, never
implicit enables: a missing dependency refuses the requested selection.

MacBook workshop formats, which no host process reads, are not registered here.
[Batch response enabling](batch-response-enabling.md#signed-enabling-authorization)
keeps them in the separate signed `deploy/host/workshop-contracts.json` with
this descriptor's shape; the host selects nothing from it and applies no floor.

Registry additions must not expand `pair_v1` implicitly. Keep its existing six
code dependencies explicit and add a regression proving a newly registered
independent contract does not become a pair prerequisite. The ingress capability
stays dormant until its own proven reader/producer baselines, confirmed stored
floor and later enabling release; this registry entry assigns no sequence.

The pair's producer baseline is at least the healthy, pair-aware ordinary v2
image proven with the unchanged recipe. Record its actual sequence only after
that proof, then confirm a separate stored floor to it before enabling pairs or
rollback v2. Reading v2 manifests in the first bridge does not establish this
second baseline. Baseline entries may therefore be added as evidence becomes
available; they cannot be guessed to fill a future row.

## One selector and durable receipts

Add `deploy/host/updater/deploy_contract.py`. `Contracts.select` takes verified
candidate files, the loaded state and the executing updater's fixed supported
contract registry. It never reads the target descriptor from mutable installed
`/etc` or `/srv/trachuan/host` files, environment variables or auth tables.
`Updater.verified`, rollback and bootstrap invoke it after manifest, image and
bundle verification, before acceptance that could start an enabled operation,
target-specific secret mutation, model preparation, installation or journal
creation. `Updater.locked` applies `Contracts.for_run` before existing phase
work; a newly selected boundary is checked again before target-specific work.

Selection unions the durable effective receipt defined below, committed state,
an open journal's receipt and the verified target's `enable` entries.
Dependencies and baseline values must agree; an enabled name's two baselines are
immutable. Reject attempts to lower, replace or forget them. Candidate entries
for names already enabled must match; omission or an empty `enable` cannot
disable a committed contract. No switch accepts arbitrary module names,
commands, probe paths or serializer versions. Every new input listed in the
registry requires its contract in the effective selection, even if a descriptor
is present with `enable:[]`. Explicit enables also require the feature's
complete signed inputs; a baseline entry alone does not authorize consuming
them.

Use the already persisted `state.json.release_floor`, not the floor this
candidate proposes. Before the first changed write, helper or required probe,
require that floor to reach every selected reader and producer baseline. Missing
floor disables new selection; a target requesting it is refused. A receipt with
no sufficient floor is corrupt, not permission to revert to old behavior. Check
the target and every possible recovery image against that same floor and the
selected producers before starting. Refuse unsupported executing code even if
the target installs a newer module. The installing process must already contain
all selected dormant paths; do not reload Python modules during the operation.

Persist the effective union at `/var/lib/trachuan-deploy/contracts.json`,
separate from `state.json`, and snapshot it in optional `state.json.contracts`
and `state.json.journal.contracts`. Every receipt has the descriptor's exact
schema, but `baselines` contains exactly its nonempty `enable` array's names.
Keep the root-owned receipt file at 0600 with safe ancestors, atomic replacement
and directory sync. Never reduce or prune it, including after failed enablement.
Before any receipt exists, legacy state/journals omit the keys entirely;
compatibility defaults stay in memory. State and image-journal versions stay
unchanged. A committed receipt requires every non-null journal to include at
least those entries and identical baselines. A missing or conflicting receipt
stops; new fields cannot reconstruct it.

Before first contract use, retain verified artifacts, check the stored floor and
sync the effective receipt file. Run required early boundary checks before
secret access. An image operation then snapshots its baseline and atomically
saves the complete preparing journal with `journal.contracts` and all selected
snapshots before model preparation, migration or installation. Bootstrap runs
its read-only state-plan and election pre-checks first, which write nothing,
then uses the same receipt-file barrier before the election, the remaining
checks and its atomic initial state write. Until terminal commit, root
`contracts` remains the prior committed receipt or is absent. The durable file
covers open-journal enables, not only completed activations. A file ahead of
state with no matching journal holds ingress and requires explicit bootstrap; do
not start phases or discard the newer receipt. A receipt-bearing state/journal
with a missing file also stops.

Every save preserves the journal receipt. Recovery rechecks it against retained
verified target/baseline artifacts and the stored floor, then uses that same
selection while restoring the baseline. It never downgrades serializers or
probes because the failed target was not committed. The atomic terminal image
write, including successful failure recovery, saves the effective receipt in
root `contracts` together with selected association/root fields, floor and
outcome. A failed enable may thus leave a bridge image serving with contracts
enabled; that bridge has the required readers, producers and dormant paths. A
stopped journal retains its receipt and evidence. This deliberately makes
enablement monotone; disabling publication does not undo persisted contracts.

`Contracts.for_run` checks the durable file against committed state and any
journal before using their union. Every `State.save`, `activate`, `settle`,
`bootstrap` and `commit_pair`, record writer, result writer and probe consumer
receives that same immutable selection. Ordinary corpus phases run only after
receipt/state agreement; installed policy cannot enable them. An open pair keeps
its existing phase ownership.

## Preparation before installation

A selected image operation starts at `journal.step: preparing` while the
verified baseline still serves. Read-only input and baseline checks precede this
intent; model-dependent preflight follows it.
[Model staging](query-model-distribution.md#host-staging-and-selection) owns its
file checks and publication. An interrupted ordinary preparation revalidates the
pinned target, baseline, receipt and floor, then resumes or waits without
installing or changing services. A deterministic refusal safely closes the
operation on the verified baseline, commits the effective receipt and fails the
target binding. Never clear an existing hold merely because this phase preceded
installation. Ordinary activation persists `install` intent before its first
installer/configuration/service mutation; later phases use existing image
recovery. Pair preparation and its `switching` boundary follow
[paired recovery](paired-activation-recovery.md#one-recovery-rule). Neither path
may prepare a model before its durable journal.

## Missing advertisements and rollback

A genuinely absent descriptor is the legacy advertisement, not an empty parsed
object. Before any receipt exists it permits only exact old formats and previous
required probes. A malformed descriptor is never legacy. A legacy target with v2
image input, new policy fields or a new required contract is refused; there is
no guessing from observed endpoint success or installed files.

Once a receipt exists, a compatible retained bridge may lack an advertisement or
have `enable:[]`. The receipt still selects all enabled serializers and checks.
The target must be at or above both recorded baselines, provide every selected
producer and satisfy each feature's signed input checks. Receipt selection
authorizes dormant code, not invented model descriptors, roots, associations or
OIDs. The owning feature defines its explicit legacy-input case; otherwise a
required missing value refuses activation/recovery. Unknown or inconsistent
persisted fields always stop with the hold, never trigger a status-only probe or
state reconstruction. Every updater command that takes the deploy locks,
including the proof, ends a persisted receipt read failure with ingress held
through one shared handler; the lock-free `status` command never changes the
host and on such a failure prints no status JSON, reports the contract failure
on stderr and exits non-zero, leaving the hold to the next locked run.

This preserves the recovery promise made by the first floor: its bridge can read
every new field and produce every required probe, even though it initially wrote
none of them. New contract support cannot be removed by a later release. A
change that cannot preserve this bridge path needs a new verified baseline and
separate floor before writing, not an exception to this selector.

## Bootstrap and publication

With intact state, bootstrap preserves the effective union and monotone floor.
After state loss, supply the owner's last known floor through the existing floor
argument and an effective receipt through `--contracts <receipt.json>`. Require
coverage of every enable durably recorded before loss, including open-journal
enables and a receipt written before journal creation. Compare the input with
the independent durable file and any surviving state/journal; a subset or
conflicting baseline refuses bootstrap. The installed bridge's absent
advertisement never authorizes forgetting history.

If the durable file is also lost, require independently confirmed off-host
effective-receipt history through the latest attempted enable. A prior committed
receipt alone cannot prove this. Unknown history stops bootstrap, even when the
installed image is legacy. An explicit empty input
`{"version":1,"baselines":{},"enable":[]}` requires verified never-enabled
history, not merely an old empty capture. Never persist an empty receipt. Read
the bounded input once, reject unsafe file types and retain all independent
artifact, root, catalog and mount checks.

Union the proven history with the verified installed target's enables; check the
last known floor and sync the effective receipt before the first selected check
or output. Proposed policy floors cannot authorize this first use. Missing
selection for new fields, v2 records or immutable model mounts also stops.
Atomically seed selected root/association fields and the receipt from verified
serving artifacts. Lost-state refusal remains until bootstrap completes.

Before publishing each enabling release, the coordinator archives its
prospective effective union off-host, including all earlier attempted enables.
Archive the actual effective receipt after journal creation and every terminal
outcome too. Thus first use never depends on a later successful activation to
preserve its history. No new timer, remote store service, secret or corpus
content is added.

GitHub image/rollback producers and shared signing helpers read the descriptor
from the reviewed commit. They emit only formats whose names are explicitly
enabled and validate dependencies, known baselines and the tagged policy's
`release_floor` against them. This policy check records release intent; it does
not prove the host floor. The coordinator confirms the stored floor off-host
before merging an enabling commit. The host independently refuses premature
artifacts. Rollback v1 remains available for compatible image-only operations;
`pair_v1` gates emission and acceptance of rollback v2. Corpus signing acquires
no authority to enable host writers: ordinary settlement uses committed
receipts.

## Reader ownership and proof

Today `deploy_verify.policy` and `internal/releaseverify.parsePolicy` reject
unknown policy keys; state/journal readers also enforce closed key sets. No
current reader carries the descriptor or receipts. The shared target-gate
implementation must add strict descriptor and durable-file readers/writers in
`deploy_contract.py`, state/journal receipt and preparing-phase support in
`deploy_state.py`, bundle bounds in `deploy_bundle.py`, bootstrap support and
shared fixtures before the bridge. Extend owned paths before dispatch.

The policy-reader work separately adds `sigstore_root` to both Go and Python
readers, then `activation_record_version` with the legacy in-memory default 1.
Neither reader change publishes the field. Image/rollback reader work adds the
closed v1/v2 manifest shapes. Publisher integrations read this same descriptor;
they do not invent independent boolean gates. Update both embedded policy copies
byte-for-byte when the later enabling releases publish those policy fields.

Run the [central interruption matrix](release-floor.md#contract-rollout) with
receipts absent, in an enabling open journal and committed. Cover exact old
state/journal/result bytes and probes, insufficient/missing floors, conflicting
baselines, unknown names, rollback to an advertisement-free bridge, ordinary
corpus settlement and lost-state bootstrap with missing/incorrect receipts. Lose
`state.json` after the first receipt/journal writes but before install; a stale
empty input must refuse bootstrap on an advertisement-free bridge. Lose both
files with unknown off-host history and require the same stop. Interrupt model
preparation/publication, safe abort, install intent and terminal commit twice.
No selected use precedes its durable receipt/floor, no model output precedes
preparing intent and recovery never loses an enable. Actual host proofs remain
release gates; unit fixtures and illustrative numbers do not satisfy them.
