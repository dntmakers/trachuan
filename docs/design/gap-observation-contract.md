# Frozen gap observations for release signing

[ADR 0017](../adr/0017-findings-and-reviewed-knowledge.md) owns findings and
reviewed knowledge. This note defines the frozen proof for the
[gap acceptance migration](gap-finding-migration.md), from build through first
signing. Use a pinned build report, build policy/recipe and eval inventory
digest. A fourth signed sidecar adds host changes without trust; findings-only
inputs lack separate build origin. Preserve schema 2 history and activation.
Export no raw snapshot and read no live database at signing.

## Authority and frozen profile

Opted-in `build.json.gap_contract` has exactly `version`,
`observation_contract`, `gap_policy`, `evidence_recipe_sha256`,
`detector_registry_sha256`, `detectors`, `knowledge_sha256`,
`knowledge_report_sha256`. Version is 1; observation contract is
`knowledge-stale-observation/1`. Hashes are bare lowercase SHA-256; only the two
knowledge hashes allow `none`.

`gap_policy` has exactly `registry_sha256` and `migrations`; each migration has
exactly `name`, `kind` and `mode`. Its registry digest is bare hex. The policy
equals the frozen snapshot and contains exactly `knowledge-stale/1`, kind
`knowledge_stale`, mode `observe` or `enforce`; empty/omitted lists fail. Its
canonical hash is `H([registry_sha256, [[name,kind,mode],...]])`, with
migrations in unique name order. `detectors` follows the
[exact wire profile](gap-detector-profile.md), including all recipe cross-signal
detectors and the migrated kind in id order. That note pins every field,
registry encoding and mismatch refusal. Keep migration/effective registry hashes
distinct.

Build and reuse compare this projection to the snapshot. The changed build
recipe binds observation encoding; its input adds canonical policy hash and
evidence recipe to existing inputs, including nonempty knowledge bytes. Report
hashes are outputs; never hash them into their own input. Go/Python compiled,
reviewed profiles fix full specifications, registry digest, contract and policy
shape. Supplied hashes/lists cannot define an allowlist. Unknown profiles fail
closed; compare verified build, findings and release-row policies, plus snapshot
in Go.

## Canonical entry and dependency state

`J` is compact JSON of fixed tuples: no whitespace/newline or maps; ordered
arrays, Go `encoding/json.Marshal` string/HTML/U+2028/U+2029 escaping, preserved
Unicode without normalization. Reject invalid UTF-8/unpaired surrogates.
Integers are decimal signed int64; reject floats/exponents/booleans. `H(x)` is
`sha256:` plus lowercase SHA-256 of `J(x)`; file hashes cover actual bytes.

Canonical law entry C:

```text
[id, kind, target_key, target_anchor, acting_key, acting_anchor,
 relation_kind, quote, depends_contract, acting_depends, target_depends,
 [review_date, reviewer_role, method, batch, sample_read, sample_of]]
```

Effects have both anchors/provision dependencies. For a relation, target anchor
is null, target dependency is `[target_number_norm]`, acting anchor comes from
evidence. Provision dependency is
`[number_norm,text_source,text_sha256, heading_sha256,[[ancestor_anchor,heading_sha256],...]]`
in entry order. Human batch/sample fields are null; model-adjudicated fields are
present. Apply existing [knowledge validation](knowledge-entries.md#validator).
C covers the typed entry and reviewed metadata, excluding YAML
spelling/comments, list position, unrelated entries and review decisions. Only
this entry's changes reset its hash; runtime times do not.

O is
`["knowledge-stale-observation/1",validator_dependency_contract,documents, provisions]`;
current dependency contract is 1. New contracts require explicit profiles;
historical reads never substitute a newer global version. Documents are
unique/key-sorted, with each tuple:

```text
[key, presence, number_norm, text_source, text_complete, baseline]
```

Presence is `present` or `absent`; absence makes number/source/completeness
null. Baseline is always boolean, read from build baseline gaps independently,
even for absent documents. Keep every available field regardless of another
mismatch. Provisions are unique/sorted by document key and anchor; include every
explicitly named acting/target provision:

```text
[document_key, anchor, presence, text_sha256, heading_sha256, ambiguous,
 actual_ancestors, referenced_ancestors]
```

Presence is `present`, `document_absent` or `anchor_absent`. Absent own hashes,
ambiguity and actual ancestors are null. Every present `text_sha256` and
`heading_sha256` in O, including both ancestor lists, is a JSON string matching
`^sha256:[0-9a-f]{64}$`. The prefix is part of the tuple. Hash unchanged
own-text and heading UTF-8 columns; an empty column is
`"sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`. C
retains the same prefixed dependency hashes from the knowledge entry. Use
existing ambiguity. Actual ancestors run top-to-parent; root has `[]`. Both
ancestor lists contain `[anchor,presence,heading_sha256,ambiguous]`, with the
same presence vocabulary and null hash/ambiguity when absent. Actual ancestors
are all present and follow the real tree. Referenced ancestors follow declared
`depends.ancestors` order; read each independently even if the named provision
or an earlier ancestor is absent. Later present ancestors and structural changes
therefore enter O.

One collector reads all fields through the validator's build transaction,
independently of first-reason exits, preserving existing reason order. Missing
rows are absence; SQL/I/O/decode, ambiguous row identity or broken ancestry
fail. Baseline/incomplete/ambiguous objects retain other readable fields.
Deduplicate identical references; conflicting observations fail.

## Build report and delivery

Opted-in nonempty knowledge writes
`{schema: 2, country, rel, knowledge_sha256, records, decisions}` instead of the
old array. Its country, release and knowledge digest match the verified build
identity/profile. Records have exactly `id`, `kind`, `target_key`, `outcome`,
`reason`, `observation`: every frozen law claim once, in id order. Current law
kinds are `provision_effect` and `relation`. Applied/redundant have null
reason/observation; stale has an existing reason and `{entry: C, state: O}` with
matching id/kind/target. Consumers reproduce the first stale reason from C/O in
the existing check order. No other outcome carries O. Unknown law kinds fail
incomplete; extend the collector/profile before admission.

`decisions` projects every law review decision as
`[id, finding_key, fingerprint, semantics, first_rel]` in id order. Build
validates full entries, then compares canonical claims/decisions with the
knowledge bytes it read once. The raw input hash binds the whole file but never
enters individual fingerprints. Projection exports no decision reasons, YAML
comments or framework material.

The build manifest lists `build.json`, `knowledge.yaml` and the expanded report;
its knowledge member hashes equal the two `gap_contract` hashes. With no
entries, both members are manifest-proven absent, both hashes are `none`, and
law records and decisions are empty. Missing, unlisted, extra, partial,
wrong-version or unreadable pairs fail. Historical recipes retain their old
absence behavior.

Copy the verified report unchanged into the upload directory as
`knowledge-report.json` only when its verified manifest member exists. Never
upload raw knowledge or snapshot. First signing checks dispatch pins, manifest
and build record, then selects requirements from `gap_contract`, not optional
files/findings. Refuse unsolicited reports. Its digest equals its unique
manifest line and verified build projection. Apply HEAD/ETag/ranged GET/receipt
checks. This authenticates frozen producer output under authorized
upload/dispatch, not database truth against a malicious dispatcher. Store
writers cannot replace pinned objects; the signed build hash later authenticates
the report transitively.

## Frozen inventory, findings and export

Opted-in eval freezes `gap-inventory.json`: canonical J array of
`[stage,item_key,kind,detail]`, sorted by all four fields, covering every
non-evidence gap regardless of acceptance. Require known stages/kinds, string
fields, nonempty identity fields, no NUL or duplicates; exclude
timestamps/notes. Eval planning hashes upstream rows excluding eval/evidence.
Processing rechecks that snapshot, appends exactly report-derived eval gaps and
publishes inventory as an eval manifest member. Resolve verifies that union
before committing gaps. Changed upstream rows refuse reuse. Only the opted-in
eval recipe changes; scorer semantics/report version do not. Evidence reads this
verified member and refuses any different current workshop row set.

Findings schema 3 keeps `gap_policy`, `stage_gaps`, adding bindings
`stage_gaps_sha256 = H(inventory)` and `evidence_recipe_sha256`. The latter must
match the verified build under the
[eligible recipe pins and prefix rule](gap-profile-verification.md#eligible-recipes-and-pins).
Projecting the four raw fields of `stage_gaps` must exactly reproduce the frozen
inventory. Each row requires `finding_key`, null only for unmigrated kinds. A
migrated row is exactly a build stale record: item equals target, detail is
`id+":"+reason`. Require a stale-record/migrated-row/current-finding bijection.
Use semantics 2, discriminator equal to detail, key
`H([kind,"stage_item",[stage,item_key],detail])` and fingerprint
`H([stage,item_key,kind,detail,C,O])`. Mode is absent from both; severity is
review in observe, blocking in enforce. Two stale entries on one item have
different keys. Exclude report/artifact hashes, runtime timestamps and unrelated
entries from the fingerprint.

The evidence input binds build artifact, selected report, inventory digest,
canonical policy hash, expanded report digest or `none`, knowledge digest or
`none`, and predecessor identities. Recipe binds serialization/effective
profile. Resolve verifies those sources; release-row applies the same K/V
contract below against one repeatable-read workshop snapshot, verified done
items and recipes. `release.json.run` requires `gap_policy`,
`effective_unaccepted_gaps` and `stage_gaps_sha256` together for schema 3.
Exported digest is bare hex matching eval inventory and findings. Its dispatch
pin authenticates export; no inventory upload is needed. Compare current rows
with frozen inventory, recompute counts and refuse enforce rows with non-null
`accepted_at`. Preserve `unaccepted_gaps`; `effective_unaccepted_gaps` counts
unmet legacy acceptances only. Publication requires nonnegative integer counts,
`unaccepted_gaps = effective_unaccepted_gaps + enforce_migrated_rows`, zero
effective gaps, no open blocking finding and existing item/pause/failure/eval
rules. `enforce_migrated_rows` counts distinct enforce-policy inventory rows;
carried findings add no raw row. Observe has no enforce rows and both counts
zero.

## Consumer verification and trust

Only `knowledge_stale` is fully recomputed from delivered frozen observations.
The producer runs every detector over its existing inputs. Consumers use K or V:

| Detector                            | Producer inputs and computation                                 | Go Resolve/release-row | Upload/first signer |
| ----------------------------------- | --------------------------------------------------------------- | ---------------------- | ------------------- |
| `knowledge_stale`                   | Frozen claim, dependency state and gap inventory; full detector | K                      | K                   |
| `raw_field_not_normalized`          | Stored raw number/title and normalization; full detector        | V                      | V                   |
| `ocr_label_item_outside_labels`     | Frozen OCR per-item readings, scope and hashes; full detector   | V                      | V                   |
| `tree_transcription_divergence`     | Frozen extraction records and volume comparison; full detector  | V                      | V                   |
| `unmatched_operative_claim`         | Frozen text, grammar and relation resolution; full detector     | V                      | V                   |
| `partial_without_provision_effect`  | Stored status and incoming provision effects; full detector     | V                      | V                   |
| `waived_document_without_relations` | Frozen waiver and built relations; full detector                | V                      | V                   |
| `relation_kind_disagreement`        | Built relation pairs and compatibility rule; full detector      | V                      | V                   |
| `external_report`                   | Frozen intake records; full detector                            | V                      | V                   |

K includes V and replays the complete migrated detector: stale reason, C/O,
entry/gap/finding bijection, key, fingerprint and coverage. Its observed
subjects are distinct `["build", target_key]` in the union of every current law
report record and predecessor migrated finding subject. `observed` equals that
size; `not_observable` and `excluded` are zero. Missing current findings are
gone; no migrated finding is carried. Incomplete observation fails, never yields
zero.

V verifies authenticated file bindings and the exact compiled detector profile,
required specs for every finding regardless of status, typed complete/count
records, subject shape and key `H([id, subject_type, fields, discriminator])`. V
checks hash shape, unique sets and the
[fired versus carried semantics/severity rules](gap-profile-verification.md#findings).
Given the supplied current fingerprint and verified predecessor, it recomputes
`first_rel` inheritance and `new`, checks `carried` flags/list and unchanged
carried fingerprint/semantics/occurrence, and verifies each predecessor key's
accounting. For other detectors it cannot establish whether a missing key was
truly observed and is gone rather than carried, or independently validate
firing/fingerprint or coverage counts. Those remain producer assertions,
authenticated by the pinned release export and evidence artifact, then by the
signed findings hash. No raw number/title hashes or OCR per-item inputs are
added to this transport.

Refresh carried severity from the current specification. V recomputes every
finding's accepted/open status and all unmatched decisions from the frozen
normalized decisions, including carried findings. The producer remains the
trusted authority for projecting those decisions from validated knowledge bytes.
Acceptance cannot excuse a missing spec or bypass the blocking gate. Go and
Python share K/V fixtures; neither may claim to rerun other detector inputs.

The [verified predecessor boundary](gap-predecessor-verification.md) owns local
signed-proof ingest at opted-in run start, bounded content-addressed freezing,
the typed optional snapshot proof, durable adoption and offline stage reuse. Use
its pinned findings/identity from one signed manifest, never a predecessor
workshop row. Explicit no-previous and signed historical absence are distinct;
missing promised findings fail. Apply the
[predecessor occurrence checks](gap-profile-verification.md#schema-2-predecessor-occurrences)
before inheritance, accounting or decisions. Mode never affects migrated
identity or occurrence. Go release-row and Python production upload/initial
signing enforce the same bindings and consume typed verified predecessor inputs.
Local validate/dry-run checks establish no signed predecessor or publication
eligibility. The [publisher boundary](gap-predecessor-publication.md) repeats
verification in the process that signs and pins its sign/push bytes. A matching
policy edit cannot override verified build or signing profiles.

## Compatibility and rollout

Schema 2 keeps its historical wire shape and fingerprint rules. Reject every
schema-3-only findings binding or field and every new run-group field on
schema 2. Schema 3 requires the complete new shapes; never supply defaults. All
new objects reject duplicate, unknown, case-varied or missing keys, invalid
Unicode, trailing JSON and null in nonnullable positions before semantic
decoding.

[Manifest-only re-signing](corpus-release-recovery.md#re-sign-from-the-signed-manifest)
is mandatory before enabling this first-sign profile or observe/enforce cutover.
That branch must remain reachable without storage or observation validators;
signed-field equality alone cannot establish reachability. Its
[proof matrix](corpus-release-recovery.md#re-sign-reachability-proofs) covers
both findings schema 2 and schema 3 observe before enablement.

Deploy readers/transport before opted-in producers. Start observe, then pin the
active observe identity at enforce cutover, following
[conversion and cutover](gap-finding-migration.md#delivery-and-rollback).
Missing/empty policy, schema 2 or back-dated observe runs cannot first-sign
across that boundary. Keep manifest-only re-sign reachable during rollback;
never restore bucket reconstruction while stricter first-sign gates remain.
Never downgrade a run or create accepted timestamps. The observation proof alone
needs no corpus-schema, signed-manifest-field, host-record or retrieval-recipe
change. [Wide REL storage](gap-rel-storage-compatibility.md) separately requires
an additive workshop migration, a versioned corpus template/capability and
reader/floor rollout; schema 9 remains limited to representable short names.

## Limits and cost

Apply the [release proof limits](budgets.md#release-proof-inputs) at producer,
verified reads, upload and signer; bound reads before decoding and fail rather
than truncate or substitute empty observations. Specific release limits override
the generic build JSON ceiling. The additional uploaded payload is one bounded
knowledge report; inventory stays local. There is no new service, model call or
host payload. Measure RSS before rollout; byte bounds are not memory estimates.
