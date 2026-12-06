# Text component admission

Proposed admission contract for [law text components](text-components.md). Use
one component reader in `stage/fetch` before publication, reuse or adoption; no
caller may use a weaker body-only check on a component artifact.

## Frozen declaration

Keep `extract_record_contract: "docx-appendices/1"` beside the extract recipe in
the trusted run snapshot, following the
[existing declaration checks](detector-inputs.md#freeze-and-verify-once). Add
`docx_appendices` to that snapshot as a closed object with exactly
`registry_yaml`, `registry_sha256`, `body_recipe_sha256` and
`parser_recipe_sha256`. All four are required non-null strings. `registry_yaml`
is the frozen registry's UTF-8 bytes represented as a JSON string; hash the
decoded string's bytes, including its original final LF if present. Validate
those bytes with the [registry parser](docx-appendices.md#selection-and-drift).
An empty registry is an explicit YAML sequence, not absence. All three hashes
are bare digests. Bind the contract and these three hashes into the extract
recipe; freeze and replay the same registry bytes, never the current file.

The caller obtains the declaration from the frozen snapshot only after matching
the verified extract item's recipe to `snapshot.Recipes["extract"]`. Pass the
validated declaration, expected document key, trusted fetch-input state below
and planned input digest to the reader. It hashes and parses the declaration's
frozen registry bytes; an unbound list of registrations or a bare contract
string cannot admit this version. Missing, null, unknown or mismatched
declarations fail. Legacy and `detector-inputs/1` snapshots omit
`docx_appendices` and retain their existing interpretation; never infer a
contract from artifact fields.

## Input identity and absent fetches

The caller supplies exactly one trusted fetch-input state for the expected key:

- `present`: the verified fetch document, its bundle location and the expected
  manifest digest from the run's committed fetch inputs. Verify the key and use
  that digest to open attachment members. A local path alone proves no identity.
- `absent`: the caller has verified that this key has no committed fetch input
  in the same run's authoritative planning inventory and has at least one
  registration in the frozen registry. A missing local directory, lookup error
  or artifact's own assertion cannot prove absence. Transport and integrity
  failures retain their existing error/retry semantics.

Planning validates the union of that fetch inventory and frozen registry keys.
For `present`, let `body_input_sha256` be the existing `detector-inputs/1`
lineage digest computed with the body's source, serving choice and unchanged
detector observations, including a completed check whose OCR text was withheld.
The planned input digest is
`RecipeHash("extract-components-input", "1", body_input_sha256, registry_sha256)`.
The verified fetch digest remains inside the body lineage digest, so appendix
inventory changes bind the combined artifact without changing either body hash.

For `absent`, the planned input digest is exactly
`RecipeHash("extract-components-absent-input", "1", key, registry_sha256)`.
`key` is the exact document-key string, without normalization; the registry hash
is its bare digest. The distinct domain binds membership and explicit absence
without inventing a fetch or body-input digest. Planning, processing and
admission use the same helper. A present input cannot take this branch; a change
to either state or registry requires the corresponding new planned digest.

Processing an absent item does not call the ordinary fetch lookup or body
selection. It writes the required canonical `body.json` for the expected key and
frozen body recipe, with source `none`, false completeness, empty provisions,
locators and gaps. Its `inputs.members` and `inputs.candidates` are `[]`; `ocr`,
`waiver` and `mismatch` are null because no body selection consulted them. The
body detector observation has `ocr_check.state: not_selected` and
`tree_transcription.state: no_pair` for VBPL, `not_applicable` otherwise, with
no state payloads. Copy this observation to `text.json`; omit body
source-specific payloads. Every registration is `stale`, has zero units and
false completeness, and keeps its registered expected file digest.
`provisions.json` is `[]`, the node map is `{}`, and `report.json` has one
attributed blocking stale gap per registration under the report rules below.
Aggregate flags are `none` and false.

The reader verifies the absence assertion and digest, then all ordinary member,
body, component and report checks, with this exact empty-body shape. It returns
a verified diagnostic result, never a usable fetched document or body. Reuse and
adoption must recheck the same trusted state. Do not synthesize document
metadata from a registration or mark an absent source observable in evidence.
The stale gap blocks release; the diagnostic does not waive fetch or publication
gates.

## Member and component checks

Admission first verifies the extract manifest against its expected committed
hash, then hashes the exact bytes read for `text.json`, `body.json`,
`provisions.json` and `report.json` against their verified manifest members.
Reject duplicate keys at every JSON depth, unknown fields in closed objects,
wrong types, missing or forbidden null values and trailing JSON. This check
returns no partial component or body result. For present fetches the existing
[frozen observation check](detector-input-admission.md) still applies when
publishing or adopting an extract; preserving hashes alone cannot attest to
derived observations. Absent fetches use the diagnostic derivation above.

Require `body.json.key` to equal the expected document key. Its `recipe_sha256`
matches both the frozen body recipe and `components.body.recipe_sha256`; its
stored bytes hash to `components.body.extract_sha256`. Validate the canonical
byte convention and closed typed shape. Body source, completeness and sorted
distinct gap kinds equal their component values; its `detector_inputs` equals
the complete typed `text.json.detector_inputs` value. Its provisions equal the
leading body nodes of `provisions.json`, in order and with every field
unchanged; no later node belongs to the body. Its gaps equal the leading body
report in `report.json`. Its locator entries agree with the node map, with null
in the node map exactly when a body locator is absent. Reject duplicate node
ids, extra or missing map entries, and locators for absent or appendix nodes in
the body locator object. Enforce the source/node-count equivalence in
[body metadata](text-components.md#components-and-storage).

Appendix metadata covers exactly the frozen registrations for this key, in id
order, even for failed registrations. Match every registered file digest and the
frozen parser recipe. For `served`, require a present fetch, a nonempty body,
matching registered body recipe and extract digests, and a registered number
matching the verified fetch document. Missing fetch, empty body, number mismatch
or body identity mismatch requires `stale`, before considering file availability
or readability. A stale registration retains its registered file digest but can
never own emitted nodes. Count each appendix's mapped nodes against
`unit_count`, require its declared served root and
[DOCX identity and locators](docx-appendices.md#identity-components-and-reading),
and refuse nodes for unserved or undeclared appendices.

For every registration, derive its expected state under the
[selection and drift rules](docx-appendices.md#selection-and-drift) before
comparing the declaration in `text.json`. A name-only failure cannot establish
`unavailable`. Once identity and body checks pass, read matching attachment
bytes from the committed fetch bundle and run the pinned parser. Only a content
rejection on verified bytes permits `unreadable`. Integrity, I/O and
cancellation failures propagate. For served units compare every provision field,
locator and cell in parser order, require each registration's group to remain
contiguous, and enforce the positive int32 ordinal bounds on body and appendix
nodes at every admission. Recompute the appendix table fraction from those
units. Require incomplete and exactly one attributed `table_text` gap above the
threshold; otherwise require complete and zero such gaps.

Require the [row cell field](text-components.md#components-and-storage) on every
served appendix row; join its exact strings with `" | "` and compare the bytes
to that provision's text. Reject missing, null, empty or mistyped cell arrays,
cell metadata on a body, root or paragraph node, and any node or cell metadata
for an unserved appendix. Verify row anchors, root parentage and locators as
well as the text join; a separator in paragraph text does not make it a row.
Verify aggregate flags and the combined lineage digest before returning a
result.

## Complete report

The combined `report.json` is the unchanged body gap array followed by appendix
entries grouped in registration id order, retaining each component's gap order.
Every appendix entry has `Detail` equal to
`"appendix:" + id + ":" + diagnostic`; `id` is the registered slug and
`diagnostic` is a UTF-8 string, possibly empty. Split only at the first two
colons; any later colons belong to the diagnostic. Do not rewrite body details
or use another gap field for component identity. Body gaps cannot use the three
appendix failure kinds. Admission checks the entire suffix and rejects malformed
attribution or an unregistered id.

For each failed registration, require exactly one attributed report entry, with
`stale` mapped to `appendix_registration_stale`, `unavailable` to
`appendix_unavailable`, and `unreadable` to `appendix_unreadable`. Require this
mapping in both directions: reject missing, duplicate, wrong-kind or extra gaps,
and any failure gap attributed to a `served` registration. Served registrations
may have only their attributed ordinary component gaps, such as `table_text`.
Use this same complete report check before publication, reuse and adoption, so a
stale registration cannot omit its blocking gap.

## Evidence after admission

`stage/evidence` consumes an already admitted extract through the
[dump-bound detector input contract](detector-inputs.md). Verify the committed
extract manifest against `document.extract_sha256`, verify its `text.json` and
`body.json` members, and match their body metadata to `document.components` in
the release database. Read the waiver from those verified bytes. Evidence never
reopens the fetch bundle, OCR store or review file. This consumer check cannot
authorize publication, reuse or adoption of an extract.

## Proof

Pin the absent-input digest and canonical empty diagnostic artifact. Cover a
registered key absent from fetch, forged absence beside a present fetch, a
lookup or integrity failure, changed registry membership, and diagnostic reuse
with omitted or incorrect stale gaps. Prove no ordinary fetch lookup, fabricated
document metadata or observable body is produced by the absent branch.

Reject a served appendix on an empty body, even with matching body hashes and
number. Reject either direction of the body source/node-count mismatch. Pin
`ocr: null` for consulted-but-unavailable checks and the complete non-null tuple
for checked-but-withheld text; reject a null nested check digest. Prove planning
needs no extraction to compute recipe and planned-input identities, while
processing and admission agree on the stored body's extract hash.

Round-trip row cells containing literal `|`, separator-shaped text, empty cells
and embedded LF; reject every forbidden location and mismatched join. With two
appendices of different completeness, prove SQL selects the named component,
including a complete appendix beside an incomplete body and the reverse. Reject
missing, duplicate, unknown and unserved SQL component bindings. Prove the
schema-11 reader bridge and floor releases retain old output, then enable
extract and build together with an empty registry before any schema-11 baseline
exists.
