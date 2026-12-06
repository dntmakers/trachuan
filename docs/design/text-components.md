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
read transcription or PDF used for OCR, otherwise null. Metadata has a null
`content_sha256`; its fields hold exactly the `Document` values selection read.
Never hash complete `files.json`, `metadata.json` or `detail.json` files. Order
entries by role (`metadata`, `tree`, `transcription`, `pdf`, `unsupported`),
then by `source_name` in byte order; refuse a duplicate role and source name.
Candidates contain the body-source inventory when it decides selection,
including every PDF and relevant unsupported format; DOCX entries are excluded.
Fetch document decoding and validation are admission, outside the trace; bind
their code version in the body recipe. After admission, `fields` binds the
`Document` values actually read by selection, including derived values.

`ocr` is null or an object with `engine`, `text_sha256` and `check_sha256`.
`waiver` and `mismatch` are each null or an object with `sha256`, the hash of
the matching entry's canonical JSON. A manual mismatch entry is the object
`{"key":"<document key>","reason":"<reason>"}`. All five keys are always
present.

At registration, record both body hashes. Planning and processing recompute them
with the same helpers from the frozen inputs, before combining any appendix.
These are content/algorithm identities, not the original extract artifact's
manifest hash, and they do not refer to the combined artifact being produced.

## Components and storage

The trusted `docx-appendices/1` record requires `components` in every
`text.json`:

- `body` has required `text_source`, `text_complete`, `recipe_sha256`,
  `extract_sha256` and `gap_kinds` (sorted distinct body gap kinds). Its
  optional `ocr_correction_sha256` is reserved for schema 12 and absent before
  it.
- `appendices` is a non-null id-ordered list of registrations, each with `id`,
  `file_sha256`, `parser_recipe_sha256`, `state`, `text_complete` and
  `unit_count`. States are `served`, `unavailable`, `stale` and `unreadable`; an
  unserved entry has zero units and false completeness. The file hash is the
  registered expected hash, never a substitute file's hash.
- `provisions` is a node-id-keyed metadata object assigning every emitted node
  exactly one component (`body` or an appendix id), actual `text_source` and
  locator or null. The root body's source may be `none` only with no body nodes.

Store the compact `body` and `appendices` values as
`document.components jsonb NOT NULL` in schema 11, without the node metadata
map. Require non-null object body, non-null appendix array, typed
source/completeness values and valid bare digest strings; missing or JSON-null
required values fail. Build validates them against the verified extract and
populates required `provision.text_source` from that map. Every node must be
covered exactly once; no declared node may be absent. Chunk nodes, spans and
recipes remain unchanged. Lineage admission verifies the body hash,
registrations, component values and complete node map before adoption.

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
database consumers. Keep aggregate flags in responses that describe the entire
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
- `stage/evidence/cross_release.go` loads body source/completeness from the
  schema-aware component projection. `cross_waived.go:detectWaived` uses that
  OCR source and body gap kinds, and reads its waiver through the verified
  component reader. The current non-OCR shortcut marks a `mixed` document
  observed without firing; `findings.go:compute` would mark its previous finding
  gone. Body admission prevents that false closure. Keep the existing
  committed-extract hash in the fingerprint; a changed artifact can still reopen
  the occurrence.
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
fields. Body completeness is checked before hash comparison under both
contracts. `depends` and `rebind` emit contract 2 for component schemas, but
rebind first proves the old dependency under its own contract. Unknown or
inapplicable contracts are stale, not structural errors. Dated claims accept
both supported contracts under their declared interpretation.

## Proof

Pin body-recipe and canonical body-extract bytes in fixtures. An unrelated
waiver, registry edit or appendix-only byte change leaves both body hashes
unchanged. Changed body text, a relevant waiver or body algorithm changes the
appropriate digest and stales only that document's registration.

With a source-tree body, add a table appendix, then remove or damage it. Body
relations, automatic validity, existing knowledge claims and public body
headings must match the body-only run. Aggregate completeness changes as
specified. With a waived OCR body, prove a prior finding is fired or carried
under the same body rules, never closed merely by `mixed`. Also prove a real
body gap still blocks every consumer that blocked it before.
