# Law text components

Proposed schema-11 extract contract shared by
[DOCX appendices](docx-appendices.md) and the later proposed
[law OCR corrections](law-ocr-corrections.md). Body admission must not change
because a separate appendix is missing or contains a table.
[Compatibility](corpus-text-compatibility.md) owns schema and rules versions.

## Frozen body identity

Add `BodyRecipeHash` and `BodyExtractHash` to extract. `BodyRecipeHash` is
`RecipeHash("extract-body", "1", ...)` over the ordered body algorithm ids: tree
parser, HTML reader, paragraph/scope parser, heading rules, mismatch rule,
OCR-store rules, ordered accepted original engines, release checker and body
record contract. It excludes the appendix parser, appendix registry, complete
waiver file and complete manual mismatch list. Pin exact algorithm-id fields in
the recipe struct and its fixture; changing any algorithm changes this digest.

`BodyExtractHash` hashes canonical JSON without a final LF, using the
[projection JSON byte convention](release-changes-encoding.md#lines). The closed
object has `version: 1`, `key`, `recipe_sha256`, `inputs`, `text_source`,
`text_complete`, `provisions`, `locators`, `gaps` and `detector_inputs`.
`provisions` is the ordered body-only `provisions.json` value, `locators` is the
body node-id-to-locator object, `gaps` is the ordered body-only report, and
`detector_inputs` is the existing observation object computed before appendices.
Hashes are bare 64 lowercase hexadecimal digits.

Every `docx-appendices/1` extract artifact stores these exact canonical bytes in
`body.json`, including when the body has no nodes. The member is an object,
never null, with no BOM, wrapper or final LF. Its manifest member hash equals
`components.body.extract_sha256`. Hash the verified stored bytes directly;
`stage/fetch` must not import `stage/extract` or rerun body extraction to verify
them. Validate the canonical byte convention as well as the closed typed shape.

Body provision objects retain exactly `node_id`, `parent_node_id`, `kind`,
`label`, `heading`, `ordinal`, `path` and `text`, with their existing types;
only `parent_node_id` may be null. `locators` contains only body node ids with
nonempty string locators; a body node without a locator has no entry. Gap
objects retain exactly the existing `stage.Gap` JSON names: `Kind`, `Detail`,
`Source`, `Origin`, `Cause`, `Endpoint`, `HTTPStatus` and `EvidenceRef`.
`HTTPStatus` is an integer or null; the other values are strings with existing
gap semantics. Empty provisions and gaps are `[]`; empty locators are `{}`.

`inputs` records the metadata fields and ordered hashes of verified tree,
transcription and PDF members that body selection actually consulted, the
selected OCR engine/text/check tuple or explicit absence, and the matching
waiver and manual mismatch entry or explicit absence. Bind body-source candidate
inventories when they decide selection, including all candidate PDFs. Exclude
DOCX-only inventory members and records for other document keys. Do not include
the whole fetch manifest hash: changing an unused appendix must not stale the
body registration. The combined stage input still binds the complete fetch
artifact and registry. An unrelated waiver or another document's mismatch entry
therefore changes neither body hash; changed body input or behavior does.

The `inputs` object always contains `members`, `candidates`, `ocr`, `waiver` and
`mismatch`. The first two are arrays, empty when absent. Each entry is an object
with `role`, `source_name`, `fields` and `content_sha256`. `fields` is a
canonical JSON object containing exactly the fields of the source record read by
body selection. `content_sha256` is the verified member bytes hash for a tree,
read transcription or PDF used for OCR, otherwise null. The
[oversized selected HTML rule](text-component-body-dispatch.md#oversized-selected-html)
retains null for a selected member extraction did not read while verifying its
name, digest and declared/actual size. Metadata has a null `content_sha256`; its
fields hold exactly the `Document` values selection read. Never hash complete
`files.json`, `metadata.json` or `detail.json` files. Order entries by role
(`metadata`, `tree`, `transcription`, `pdf`, `unsupported`), then by
`source_name` in byte order; refuse a duplicate role and source name. Candidates
contain the body-source inventory when it decides selection, including every PDF
and relevant unsupported format; DOCX entries are excluded. Fetch document
decoding and validation are admission, outside the trace; bind their code
version in the body recipe. After admission, `fields` binds the `Document`
values actually read by selection, including derived values.

`ocr` is null when no unique completed OCR check was selected, including when
OCR was consulted but its check was absent or unavailable. Otherwise it is a
closed object with required non-null `engine`, `text_sha256` and `check_sha256`:
a nonempty engine string and two bare digests. Retain this tuple when the check
completed but its text was withheld; `check_sha256: null` is forbidden. Match
the tuple to the frozen `checked` detector observation, regardless of serving
source. `waiver` and `mismatch` are each null or an object with `sha256`, the
hash of the matching entry's canonical JSON. A manual mismatch entry is the
object `{"key":"<document key>","reason":"<reason>"}`. All five keys are always
present.

At registration, record both body hashes from verified body extraction. Planning
computes `BodyRecipeHash` and the planned input digest from frozen inputs; it
cannot compute `BodyExtractHash` without extraction. Processing computes both
body hashes with shared helpers before combining any appendix. Admission hashes
the stored canonical `body.json` bytes. These are content/algorithm identities,
not the original or combined extract artifact's manifest hash.

## Frozen declaration

[Component admission](text-component-admission.md) owns the trusted declaration
and shared wire checks, with distinct producer proof and committed-reader entry
points. [Membership](text-component-membership.md) owns eligible items, input
identities and artifact-free diagnostics; registration never grants presence.

## Components and storage

The trusted `docx-appendices/1` record requires `text_source`, `text_complete`,
`selected_text_source`, `detector_inputs` and `components` in every `text.json`.
The first two are the aggregate source string and completeness bool;
`detector_inputs` retains its existing v1 shape. Source-specific fields keep
their names and types and describe the selected body input, including its `gap`,
OCR identities and waiver. The
[selected/emitted source contract](text-component-body-dispatch.md#selected-and-emitted-sources)
owns `selected_text_source`, payload/observation validation and proof of empty
output. Component body source describes emitted nodes, including when selection
emits none or the aggregate source is `mixed`. `components` is a non-null closed
object with exactly these three keys:

- `body` is a non-null closed object with required string `text_source`, bool
  `text_complete`, digest strings `recipe_sha256` and `extract_sha256`, and
  non-null string array `gap_kinds` (sorted distinct body gap kinds). Sources
  are `none`, `source_tree`, `html_transcription` and `ocr`. Source is `none` if
  and only if there are zero body nodes, and then completeness is false. Enforce
  this equivalence in both `body.json` and component metadata.
  `ocr_correction_sha256` is reserved for schema 12 and absent before it.
- `appendices` is a non-null id-ordered list of closed objects, each with string
  `id`, digest strings `file_sha256` and `parser_recipe_sha256`, string `state`,
  bool `text_complete` and nonnegative integer `unit_count`. All six fields are
  required. States are `served`, `unavailable`, `stale` and `unreadable`;
  `unit_count` counts every emitted node, including the root. A served entry has
  at least its root; an unserved entry has zero units and false completeness.
  The file hash is the registered expected hash, never a substitute file's hash.
- `provisions` is a non-null node-id-keyed metadata object. Each value is a
  non-null closed object with required string `component`, required string
  `text_source` and required `locator`, a nonempty string or null, plus the
  row-only `cells` field below. `component` is `body` or a registered appendix
  id. A body entry uses the body source; an appendix entry uses `docx`. The map
  assigns every emitted node exactly one component; null is explicit when no
  locator exists.

`components.provisions[<node_id>].cells` is required for every served appendix
row and is a non-null, nonempty array of strings in physical cell order. Empty
cell strings are retained. Its values are the exact
[assembled DOCX cells](docx-appendices.md#bounded-wordprocessingml-reader),
without further normalization. This field is absent, never null, on body nodes,
appendix roots and paragraph nodes. Unserved appendices have no nodes or cell
entries. Admission requires `strings.Join(cells, " | ") == provision.Text` and
checks the row anchor, parent and locator under the DOCX contract. No other
metadata fields are permitted.

Store the compact `body` and `appendices` values as
`document.components jsonb NOT NULL` in schema 11, without the node metadata
map. Require non-null object body, non-null appendix array, typed
source/completeness values and valid bare digest strings; missing or JSON-null
required values fail. Build validates them against the verified extract and
populates required `provision.component text NOT NULL` and
`provision.text_source` from that map. Every node must be covered exactly once;
no declared node may be absent. Build verifies `component = body` against the
body, or joins the id to exactly one served appendix in the same document; its
source must match that component. Reject an empty, unknown, duplicate or
unserved component binding. Chunk nodes, spans and recipes remain unchanged.
Lineage admission verifies the body hash, registrations, component values and
complete node map before adoption.

The aggregate document source is `mixed` only when at least one DOCX appendix is
served beside a nonempty body. Otherwise keep the body's source. Aggregate
`text_complete` is body completeness AND every registered appendix's
completeness; a failed registration never changes the body's completeness.
Compute appendix table/image gaps separately, not by re-running whole-document
thresholds over the body. Preserve the existing completeness rule within each
component. Existing body node ids, anchors and locators remain unchanged.

On pre-component schemas, a schema-aware body reader synthesizes body metadata
from the existing document flags and verified extract gaps. Never synthesize
missing components for a schema-11 or schema-12 artifact that requires them.

## Consumers and dependency contracts

Add one verified body-component reader in `stage/fetch` for artifact consumers
and one schema-aware SQL projection in `internal/knowledge/sql_reader.go` for
database consumers. SQL joins `provision.document_id` to `document.id`, then
uses `provision.component`: `body` selects `components.body`; another id selects
exactly one `components.appendices` entry by `id`, which must be `served`.
Project that component's completeness and the provision's actual source. Never
infer membership from anchors or `docx` alone; multiple appendices can differ in
completeness. Missing, ambiguous or inconsistent bindings fail the read without
falling back to aggregate or body values. Pre-component schemas synthesize only
body membership. Keep aggregate flags in responses that describe the entire
document; use body values only where admitting or interpreting body provisions.

- `stage/relate/text.go:textRelations` currently reads the aggregate extract
  report, and `read.go:BlockingGap` blocks `table_text`. Read body `gap_kinds`
  and body nodes instead. An appendix-only table or failure must not block body
  relations or make appendix text an article.
- `stage/build/validity_load.go:loadValidity` and `readValidityProvisions` use
  body source and body provisions for automatic rules and review. A combined
  `mixed` value must not demote a source-tree body to transcription review.
- `internal/knowledge/{reader,sql_reader,check}.go` admit a named body provision
  using body completeness and source. An appendix uses its own component's
  completeness and actual provision source, never body completeness.
- `stage/evidence/cross_release.go` loads emitted body source/completeness from
  the schema-aware projection. Detector source gates instead use verified
  `selected_text_source` from the
  [dump-bound extract members](text-component-admission.md#evidence-after-admission).
  `cross_waived.go:detectWaived` uses that selected OCR source, body gap kinds
  and the verified waiver, including selected OCR that emitted no nodes. The
  current non-OCR shortcut marks a `mixed` document observed without firing;
  `findings.go:compute` would falsely close its previous finding. Keep the
  existing committed-extract hash in the fingerprint; changed artifact bytes can
  still reopen the occurrence.
- `stage/build/{summary.go,summary_load.go,heading_scan_omissions.go,summary_gaps.go}`
  gate existing body headings using body source and body structural gaps.
  Classify all three new appendix gap kinds without an unclassified-gap error,
  while excluding them from the body's structural gate. Today `makeSummary`
  gates headings on `source_tree` and structural gaps, not on `text_complete`.
  Keep aggregate completeness in the public payload and all existing heading
  restrictions; appendix content gains no public heading right.

Dependency contract 1 retains its document-source meaning on old schemas and
uses the recorded body source for a body provision in a component document. It
cannot describe an appendix and is stale `contract` on that target. Contract 2
binds the actual provision source, with the same number/text/heading/ancestor
fields. Before hash comparison, check the named component's completeness: the
body for an applicable contract 1 dependency, and the body or named appendix for
contract 2. A complete appendix is admissible beside an incomplete body; an
incomplete appendix is inadmissible beside a complete body. `depends` and
`rebind` emit contract 2 for component schemas, but rebind first proves the old
dependency under its own contract. Unknown or inapplicable contracts are stale,
not structural errors. Dated claims accept both supported contracts under their
declared interpretation.

## Proof

Pin body-recipe and canonical body-extract bytes in fixtures. An unrelated
waiver, registry edit or appendix-only byte change leaves both body hashes
unchanged. Changed body text, a relevant waiver or body algorithm changes the
appropriate digest and stales only that document's registration. Refuse a
missing or null `body.json`, changed noncanonical bytes, a wrong manifest or
body digest, mismatched frozen declarations, live-registry substitution,
duplicate or uncovered nodes, incomplete provision metadata and changed body
observations. Reject each failed state without its matching attributed gap,
wrong-id or wrong-kind gaps, duplicate gaps, an orphan appendix gap and failure
gaps on a served registration. Cover several failed appendices sharing one kind
and served table gaps beside genuine body gaps. Replay a frozen registry after
the source file changes and prove legacy and `detector-inputs/1` bytes and input
digests remain unchanged.

Follow [release-floor ordering](release-floor.md#contract-rollout) after schema
10 is active. Ship readers for the declaration, members, component fields and
schema 11 while writers retain schema-10 formats. This baseline includes the
[revised artifact readers](text-component-body-dispatch.md#revised-reader-floor);
an earlier component or schema-11 database reader is insufficient. The
floor-setting image also retains old formats; confirm a floor excluding every
incompatible reader. A later enabling release turns on new snapshot fields,
members, `docx-appendices/1` extract writers and schema-11 build writers
together, before producing the first schema-11 baseline. An explicit empty
registry (`[]`) permits a body-only baseline before the first registration. Then
publish schema 11 under the
[compatibility rollout](corpus-text-compatibility.md#release-and-proof). Never
require a schema-11 baseline as a precondition for its own writers.

With a source-tree body, add a table appendix, then remove or damage it. Body
relations, automatic validity, existing knowledge claims and public body
headings must match the body-only run. Aggregate completeness changes as
specified. With a waived OCR body, prove a prior finding is fired or carried
under the same body rules, never closed merely by `mixed`. Also prove a real
body gap still blocks every consumer that blocked it before.
