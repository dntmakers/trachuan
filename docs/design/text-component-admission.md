# Text component admission

Proposed verification contract for [law text components](text-components.md).
Producer admission proves extraction independently. Readers of already committed
extracts verify their authority, members and lineage through the same wire
invariants, without reopening the OCR store or importing extract.

## Frozen declaration

Store `extract_record_contract` beside the extract recipe in the trusted run
snapshot. Revised writes use `docx-appendices/2`. Readers retain the frozen
`docx-appendices/1` interpretation. Both revisions follow the
[existing declaration checks](detector-inputs.md#freeze-and-verify-once) and the
[revised reader floor](text-component-body-dispatch.md#revised-reader-floor).
Add `docx_appendices` as a closed object with exactly `registry_yaml`,
`registry_sha256`, `body_recipe_sha256` and `parser_recipe_sha256`. All four are
required non-null strings. `registry_yaml` is the frozen registry's UTF-8 bytes
represented as a JSON string; hash the decoded bytes, including its original
final LF if present. Validate them with the
[registry parser](docx-appendices.md#selection-and-drift). An empty registry is
an explicit YAML sequence, not absence. All three hashes are bare digests. Bind
the contract and these hashes into the extract recipe; replay the same registry
bytes, never the current file. An already frozen older component contract keeps
its original identifier and exact rules under the version distinction above.

Obtain the declaration only after matching the verified extract item's recipe to
`snapshot.Recipes["extract"]`. Pass the validated declaration, expected key,
trusted membership/fetch context and planned input digest to the reader. It
hashes and parses the frozen registry bytes; an unbound registration list or
bare contract string cannot admit this version. Missing, null, unknown or
mismatched declarations fail. Legacy and `detector-inputs/1` snapshots omit
`docx_appendices` and retain their existing interpretation. Never infer a
contract or revision from artifact fields.

## Input identity and absent fetches

[Component membership](text-component-membership.md) owns inventory validation,
eligible planned items, serving presence and terminal inactive diagnostics. Its
[artifact input identities](text-component-membership.md#artifact-input-identities)
own normal/absent digests and the exact absent diagnostic shape. Registration
never makes a retained inactive done fetch eligible or proves that fetch absent.
Use the same verified classification for planning, processing and reuse.

## Selected and emitted body sources

[Body dispatch](text-component-body-dispatch.md) owns `selected_text_source`,
selected/emitted source checks, truthful unread-HTML traces, producer zero-node
proof, reader-floor requirements and the regression matrix. A present selected
`none` keeps its selection gap; a genuine absent diagnostic omits that gap.
Inactive terminal diagnostics have no extract artifact or selected-source claim.

## Producer and committed-reader boundaries

`stage/extract` performs independent frozen selection, observation and
empty-body proof before publication, cache reuse and concurrent adoption. It
passes derived selection/materialization evidence to the producer validator in
`stage/fetch`. An artifact assertion cannot supply that evidence. This producer
path may read verified frozen OCR text/checks and applicable waivers under the
existing rules.

Downstream readers require an already committed current-run extract item in
state `done`, with verified key, recipe, planned input hash and manifest digest,
plus its frozen snapshot and trusted membership/fetch binding. A directory,
caller-supplied hash or uncommitted artifact is insufficient. Use a distinct
committed-reader entry point, not a bool that disables producer proof. This path
verifies the declaration, component input lineage over `selected_text_source`,
manifest/member hashes and every closed member/component/report invariant below.
It also verifies DOCX appendix proofs against committed fetch members. It never
imports `stage/extract`, opens `ocrstore`, reapplies live waivers, selects
another check or reruns body extraction. It cannot publish, reuse or adopt an
extract.

Wire `chunk.go:Process` / `checkExtractLineageForSnapshot`,
`stage/relate/text.go:textRelations`,
`stage/build/extract_lineage.go:checkBuildExtractLineage` and
`stage/build/text_metadata.go` through that committed reader. Build's knowledge
adapter supplies validated component values to
`internal/knowledge/{reader,sql_reader}.go`; the SQL reader never opens workshop
OCR state. Preserve historical legacy/v1 readers and input digests unchanged.

## Member and component checks

Verify the extract manifest against its expected committed or
producer-publication hash, then hash the exact bytes read for `text.json`,
`body.json`, `provisions.json` and `report.json` against verified manifest
members. Reject duplicate keys at every JSON depth, unknown fields in closed
objects, wrong types, missing or forbidden nulls and trailing JSON. Return no
partial body or component result. Producer admission also requires the
independent [frozen observation derivation](detector-input-admission.md);
committed readers verify its recorded result and authority. Absent diagnostics
use their exact no-selection shape instead of pretending to have producer body
inputs.

Require `body.json.key` to equal the expected key. Its `recipe_sha256` matches
the frozen body recipe and `components.body.recipe_sha256`; its canonical bytes
hash to `components.body.extract_sha256`. Body source, completeness and sorted
distinct gap kinds equal their component values. Both complete typed
`detector_inputs` values agree, decoded against verified `selected_text_source`.
Its provisions equal the leading body nodes of `provisions.json`, in order with
every field unchanged; no later node belongs to the body. Its gaps equal the
leading body report. Locators agree with the node map, with null exactly when a
body locator is absent. Reject duplicate node ids, extra/missing map entries,
and body locators for absent or appendix nodes. Enforce the
[source/node-count equivalence](text-components.md#components-and-storage).

Appendix metadata covers exactly the frozen registrations for this key in id
order, including failures. Match expected file hashes and the parser recipe.
`served` requires eligible membership, a present fetch, a nonempty body,
matching registered body recipe/extract hashes and the registered number
matching the verified fetch document. Missing fetch, empty body, number mismatch
or body identity mismatch requires `stale` before file availability/readability.
An inactive done fetch follows the artifact-free diagnostic path instead. A
stale registration retains its expected file hash but owns no nodes. Count
mapped nodes against `unit_count`; require the served root and
[DOCX identity/locators](docx-appendices.md#identity-components-and-reading).
Reject nodes for undeclared or unserved appendices.

Derive each registration's expected state under the
[selection/drift rules](docx-appendices.md#selection-and-drift) before comparing
its `text.json` declaration. A name-only failure cannot establish `unavailable`.
After identity/body checks, read matching committed attachment bytes with the
pinned DOCX parser. Only content rejection on verified bytes permits
`unreadable`; integrity, I/O and cancellation failures propagate. Compare every
served provision field, locator and cell in parser order. Keep each appendix's
nodes contiguous and enforce positive int32 ordinals on every body/appendix
node. Recompute the table fraction: above threshold means incomplete and exactly
one attributed `table_text`; otherwise require complete and no such gap.

Require the [row cell field](text-components.md#components-and-storage) on every
served appendix row. Join exact strings with `" | "` and compare bytes to its
text. Reject missing, null, empty or mistyped arrays, cells on
body/root/paragraph nodes, and any node/cells for an unserved appendix. Verify
row anchors, root parentage and locators too; a paragraph containing a separator
is not a row. Verify aggregate flags and combined lineage before returning a
result.

## Complete report

`report.json` is the unchanged body gap array followed by appendix gaps grouped
in registration id order, preserving each component's gap order. Every appendix
gap has `Detail` equal to `"appendix:" + id + ":" + diagnostic`; the registered
slug identifies the component and `diagnostic` is a possibly empty UTF-8 string.
Split only at the first two colons; later colons belong to the diagnostic. Never
rewrite body details or use another gap field for component identity. Body gaps
cannot use appendix failure kinds. Check the entire suffix and reject malformed
attribution or an unregistered id.

Each failed registration requires exactly one attributed gap: `stale` maps to
`appendix_registration_stale`, `unavailable` to `appendix_unavailable`, and
`unreadable` to `appendix_unreadable`. Check both directions. Reject missing,
duplicate, wrong-kind or extra failure gaps and failure gaps on a served
registration. Served registrations may have only their attributed ordinary
component gaps, such as `table_text`. Producer and committed-reader checks both
verify the complete report, so a stale registration cannot omit its blocking
gap. Artifact-free inactive diagnostics persist their complete gap set through
the
[atomic terminal commit](text-component-membership.md#atomic-terminal-diagnostics).

## Evidence after admission

Evidence follows the [dump-bound detector contract](detector-inputs.md). Verify
the build's committed inventory, extract recipe/input lineage and
`document.extract_sha256`, then verified `text.json` and `body.json` members.
Match emitted body metadata to `document.components` in the release database.
Read selected source and waiver from those verified extract bytes, never infer
selection from SQL emitted source `none`. Evidence opens no fetch bundle, OCR
store or review file and cannot authorize extract publication/reuse/adoption.

Extend `detector_inputs_signal.go:detectorInputAuthority` for the trusted
component contract. In `detector_reader.go:loadDetectorInputs`, validate the
component input formula using `selected_text_source`, while comparing emitted
source to SQL body metadata separately. Decode both detector records with the
selected source. Pass that source explicitly to `tree_transcription_observe.go`
and OCR observation consumers, without overwriting document emitted source.
Measured HTML that emits zero retains its checked/measured payload and ordinary
`MainAccepted` classification, exclusion and observation counts. Never change it
to `no_pair` or `detector_incomplete` solely because its emitted source is
`none`.

`cross_waived.go:detectWaived` / `waiverCheck` also use verified selected source
before their OCR/non-OCR shortcut. Selected OCR with a matching waiver and no
text relation still fires `waived_document_without_relations`. A body `no_tree`
or `text_limit` still makes `lostInput` increment `NotObservable`, preserving
legacy/v1 findings and counts; an appendix-only gap cannot close the finding.
Keep the committed extract hash in its fingerprint. Preserve baseline and
`neverRead` exclusions and absent/terminal not-observable handling; missing
expected committed members remain `detector_incomplete`, not clean observations.

## Proof

Pin body recipe/canonical bytes, absent-input digest and diagnostic shape.
Reject forged absence, wrong declarations, live registry substitution,
manifest/body mismatch, malformed typed observations, duplicate/uncovered nodes
and conflicting locators. Prove legacy/v1 record bytes and input hashes remain
exact.

Reject every failed state without its attributed gap, wrong-id/wrong-kind,
duplicate/orphan gaps and failure gaps on served registrations. Cover multiple
failed appendices sharing a kind and served table gaps beside real body gaps.
Round-trip cells with literal `|`, separator-shaped text, empty cells and LF.
Prove SQL selects each named component's completeness, including opposite body
and appendix completeness values; reject missing/duplicate/unserved bindings.
Use the
[body dispatch regression matrix](text-component-body-dispatch.md#regression-matrix)
and [membership proof](text-component-membership.md#focused-proof), including
producer versus committed-reader trust and exact atomic terminal replay.
