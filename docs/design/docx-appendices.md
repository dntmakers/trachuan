# Reading DOCX appendices

Proposed schema-11 extension to [text extraction](text-extraction.md). Read a
reviewed DOCX appendix beside the existing body. The first acceptance case is
`20/2025/QĐ-TTg`, attachment `Phụ lục dulieucotloi.docx`. This draft did not
inspect that attachment; its hash, key and expected rows must come from a
verified fetch bundle before registration. Schema 10 ships first under the
[shared compatibility map](corpus-text-compatibility.md).

## Selection and drift

Keep the existing body-source order. Do not promote arbitrary Word files to a
body source or guess that every attachment is an appendix. Add reviewed input
`sources/<cc>-docx-appendices.yaml`, a closed YAML list sorted by key and
appendix id. Each row has exactly `key`, `number`, `id`, `file_sha256`, `title`,
`reviewed`, `body_recipe_sha256` and `body_extract_sha256`. Hashes are bare 64
lowercase hexadecimal digits; `id` is a lowercase ASCII slug unique within its
document and must not be `body`, the reserved body component name. `reviewed` is
a civil date. Copy the title from the attachment. Review confirms that the file
belongs to this document and is absent from the body and its existing tail
scopes. DOCX-only documents remain outside this reader.

[Text components](text-components.md#frozen-body-identity) defines the body-only
recipe and extract hashes. Freeze the registry with the stage recipe; compare
both registered body hashes before adding any appendix. Do not compare the
combined artifact to itself or use the stage-wide waiver hash as the body hash.
Resolve only the exact document key and number and file hash in its verified
fetch manifest, never the display filename. Identical file hashes count once.

Only malformed registry input fails planning globally: bad fields or values,
duplicate document/id identities, repeated file hashes for one document or
conflicting bindings. Plan validates the union of frozen registry keys and fetch
inputs. A registered key without a fetch input uses the
[absent-input digest and diagnostic admission](text-component-admission.md#input-identity-and-absent-fetches);
processing commits its per-document gap without attempting the ordinary fetch
lookup. Well-formed entries with an absent/withdrawn key, empty body, changed
number, changed body recipe or bytes, or a missing/mismatched attachment produce
per-document `appendix_registration_stale`. An appendix can be `served` only
beside at least one body node with a non-`none` body source; test this before
file availability or readability, even when the registered body hashes match.
Processing preserves any usable body and publishes no appendix for that
registration. Register this detector as blocking; accepting ordinary gaps cannot
waive stale registration. Review and update/remove the registration, then start
a new run.

`appendix_unavailable` requires trusted fetch evidence binding the failed
attachment to the registered document key and exact file digest. VBPL records
only names for failed attachments; Chinhphu records names and URLs. Neither
failure record identifies the bytes, even when only one attachment is missing.
If a verified fetch inventory lacks the registered digest and has no such
binding, record `appendix_registration_stale`. If the inventory lists the digest
but its local bytes are missing or corrupt, fail artifact verification. An
unsupported or unreadable file whose bytes match the digest is
`appendix_unreadable`. Both `unavailable` and `unreadable` preserve the body and
require ordinary release gap acceptance. A fetch artifact integrity or transport
failure keeps its existing failure/retry semantics; it is not registry drift.
Never substitute another file, publish a partial appendix or abort unrelated
document planning for drift.

## Bounded WordprocessingML reader

Implement a small Go reader using `archive/zip` and `encoding/xml`, with no
Office process, conversion service, network, scripts or ZIP extraction to disk.
[Microsoft's document structure](https://learn.microsoft.com/en-us/office/open-xml/word/structure-of-a-wordprocessingml-document)
defines `document/body/p/r/t` and separate header/footer and footnote stories.
[Microsoft's table structure](https://learn.microsoft.com/en-us/office/open-xml/word/working-with-wordprocessingml-tables)
defines `tbl/tr/tc`. This is a restricted content profile, not visual layout.

Read `[Content_Types].xml`, `_rels/.rels`, the one internal main-document part
selected by its package relationship and that part's relationships. Accept only
ordinary DOCX main-document content and transitional WordprocessingML. Require
canonical relative package paths. Refuse absolute paths, backslashes, traversal,
duplicate names, encrypted members, macro-enabled content types and external
main-document relationships. Check all ZIP names directly, independent of Go's
optional insecure-path mode. [Go's ZIP reader](https://pkg.go.dev/archive/zip)
provides per-member reads and checksum verification; declared sizes do not
replace actual-byte limits. Read each selected member through bounded EOF, so
CRC and truncation failures reject the appendix.

Walk body blocks and table rows/cells in physical XML order. Normalize each
paragraph separately: join adjacent `w:t` runs without inserted characters, map
`w:tab` to U+0009 and ordinary `w:br` to LF, apply NFC, collapse Unicode
whitespace runs to one ASCII space, then trim outer whitespace. A blank
paragraph therefore serializes as the empty string. After normalization, use
exactly these bytes:

- A standalone nonempty paragraph is its normalized string, with no trailing LF.
  Skip an empty standalone paragraph but advance its physical block counter.
- Cell text joins every normalized paragraph, including empty ones, with one LF
  byte. A cell with no paragraphs is the empty string. Do not normalize this
  assembled cell again.
- Row text joins cell strings, including empty cells, with the three ASCII bytes
  `0x20 0x7c 0x20` (JSON string `" | "`), without outer padding or a final LF.
  Preserve the cell strings in
  [`text.json` row metadata](text-components.md#components-and-storage) as
  `components.provisions[<node_id>].cells` so a source `|` is distinguishable
  from a separator. Skip a wholly empty row but advance its physical row
  counter.
- The root text is the registered title, normalized by the paragraph rule. Its
  label is exactly `Phụ lục <id>`. Paragraph labels are `Đoạn <block>`; row
  labels are `Bảng <table>, hàng <row>`. Counters are unpadded decimal integers.
  These neutral location labels do not assert legal numbering.

Never infer a header row. Reject nested tables and merged cells in this first
profile because flattening loses heading/value association. Reject tracked
changes, hidden text, fields, automatic numbering, text boxes, drawings,
embedded objects, equations, content imports, footnote/endnote references,
alternate content and unknown content-bearing elements. Retain ordinary
hyperlink visible text but never dereference targets. Registration review must
confirm header/footer stories contain no substantive appendix text; pin that
condition in the real attachment fixture. Refuse DTDs, custom entities and
processing instructions except the XML declaration. Enforce
[DOCX limits](budgets.md#corpus-text-inputs) and cancellation while reading and
walking. Unsupported content rejects the entire appendix and leaves the source
file available; it never silently disappears.

## Identity, components and reading

`parser_recipe_sha256` for this profile is the bare lowercase SHA-256 of the
ASCII bytes `docx-appendix-parser`, one NUL byte, and the ASCII digit `1`. The
digest is `8942f5cf7e0851060270a151f5c9f2544a2f181e640b3e4a1de65e506f6434c2`.
The package that implements `ReadAppendix` owns this pin. Both writer and reader
require the frozen pin to match the implemented profile before use. Changes to
accepted content, bounds, normalization or emitted units require a new profile
version whenever they change which artifact the parser accepts or produces.

`provision.ordinal` orders siblings. Preserve all body ordinals. Start each
served appendix root one above the largest top-level ordinal already emitted
(zero before the first top-level node). Only served roots advance that maximum.
For each appendix, number its emitted children consecutively from 1 in parser
order. Empty physical blocks and rows still advance the counters used in anchors
and locators. Every body and appendix ordinal must be in `1..2147483647` at
publication, reuse and adoption. Check the next root ordinal only when emitting
a served root. A body ending at the maximum remains valid on its own.

After the exact body prefix, `provisions.json` contains one contiguous group per
served registration in registration id order. Each group is its root followed
immediately by its children in parser order. Failed registrations contribute no
rows. For a served registration, `stage/fetch` runs the pinned `ReadAppendix` on
the attachment bytes verified against the committed fetch manifest and
registration digest. It compares each group to that independent unit sequence,
including node id, parent, ordinal, anchor, locator and cells. This preserves
the physical order and gaps in source counters even when empty blocks or rows
emit no units.

Append registrations in id order after the body. Each served appendix has one
root of kind `other`, anchor `appendix-<id>`, no parent, heading and text equal
to its registered normalized title. Its nonempty paragraph and row children have
anchors `appendix-<id>/doan-<block>` and
`appendix-<id>/bang-<table>/hang-<row>`. All are kind `other` and parented to
that root. Block ordinals count direct body `p` and `tbl` elements, including
empty paragraphs; table ordinals count body tables; row ordinals count every row
of its table. Existing body node ids and anchors are unchanged.

For each appendix node, let `J` be the canonical JSON bytes of exactly
`{"anchor": anchor, "file_sha256": file_sha256, "text": text}` under the
[projection byte convention](release-changes-encoding.md#lines): keys in the
shown order, UTF-8, no whitespace outside strings, BOM or final LF. The file
hash is its bare 64 lowercase hexadecimal string, not decoded digest bytes;
anchor and text are the exact values defined above, without further
normalization. The node id is `"tx:" + lowercase_hex(SHA256(J))`, using all 32
digest bytes as 64 hex digits, with no truncation. The DOCX producer and
`stage/fetch` admission tests must share
`apps/corpus/internal/docx/testdata/appendix-node-identity.json`, containing
input values, expected canonical bytes as hex and the expected node id for root,
paragraph and row cases. Include non-ASCII text, quotes, backslashes and
embedded LF; never derive the fixture's expected id with the implementation
under test.

The root locator is exactly `file:<sha256>`. Paragraph locators are
`file:<sha256>:block:<block>`; row locators are
`file:<sha256>:table:<table>:row:<row>`. These are file positions, never pages.
For each served appendix, count Unicode code points in the normalized source
paragraphs. Let `P` count standalone paragraph text and `T` count paragraph text
inside cells. Use the parser's cell strings, excluding the LF bytes the parser
inserted between paragraphs. Count literal source pipes and normalized spaces.
Exclude the registry title, labels, anchors and row separators from both counts.
Emit one attributed `table_text` gap and set the appendix's `text_complete` to
false exactly when `10 * T > P + T`. Use 64-bit counts. Exactly one tenth and
zero total characters produce no table gap. Writer and admission derive the
counts from the verified parser units.
[Text components](text-components.md#components-and-storage) owns the exact
`components.body`, appendix states, aggregate `mixed`/completeness calculation,
node source map and schema-11 storage. A failed appendix must not poison body
admission. Preserve the existing detector observations for the body.

Build loads per-provision `component`, `text_source` and locators from verified
`text.json` into `provision`; ordinary body nodes retain their actual source.
Hydration attaches the source to returned provisions, leads, fragments and
continued parts. Do not add source fields to chunk nodes or spans. Update
OpenAPI result source vocabularies, including `changeTextSource`, to admit
`mixed`; a unit's actual DOCX source is `docx`. A corrected OCR body with a
served DOCX appendix is `mixed`, with correction provenance inside
`components.body`.

`readOutlineContext` includes top-level `appendix-*` roots even when articles
exist, retaining their root locator and neutral label. Public summaries retain
their existing heading restrictions and do not expose appendix headings.
`readSourceFiles` prioritizes the canonical listed filename for each registered
hash, ordered by appendix id, then lists other files by name/hash. Choose the
byte-smallest name as the canonical alias of one registered hash. Apply this
ordering in SQL before its limit and before the serialized file-preview cap;
other aliases follow later. Preserve total/omitted counts and existing caps.

## Implementation boundaries

- Add `apps/corpus/internal/docx/reader.go:ReadAppendix` and split package/XML
  walkers by concern; add `source/docx_appendices.go` for the registry.
- Extend `stage/extract/{selection,extract,transcription}.go`, adding
  `appendices.go:appendDOCX` and the body-hash helpers. Extend `stage/fetch`
  lineage admission and `stage/build/{documents,text_metadata}.go` for the
  component contract and per-provision source loading. Keep `stage/chunk` nodes,
  spans, serialization and recipe unchanged.
- Extend `internal/corpusdb/schema.sql` and schema readers for schema 11,
  `document.components`, `mixed`, required `provision.component` and
  `provision.text_source`. Extend retrieval hydration, read SQL and units,
  `readOutlineContext` in `read_units.go`, `source_files.go:readSourceFiles`,
  OpenAPI and generated clients.
- Update the body consumers named in
  [text components](text-components.md#consumers-and-dependency-contracts):
  `stage/relate/{text,read}.go`, `stage/build/validity_load.go`,
  `internal/knowledge/{reader,sql_reader,check}.go`,
  `stage/evidence/{cross_waived,cross_release}.go`, and
  `stage/build/{summary,summary_load,heading_scan_omissions,summary_gaps}.go`.
  Update dependency emission/rebind for contract 2.
- Teach `apps/web` reader/search source labels about `docx` and `mixed`; keep
  each unit's locator. Register all three appendix gap kinds and their distinct
  release gates in the detector registry.

## Proof and release

Pin exact paragraph, row, cell and label bytes, including empty paragraphs,
empty cells, source `|`, split text runs, tabs and line breaks. Hand-check every
expected unit of the registered real appendix, especially its first and last
data rows. Test root locators, outlines containing both articles and appendices,
and registered files beyond the original filename-sorted preview limit.

Cover unchanged body hashes after unrelated waiver/registry edits; per-document
stale registration for changed body/number/hash/withdrawal; and malformed input
that does fail planning. An appendix-only table, missing file or parse failure
must preserve body relations, validity, knowledge admission and public headings.
Test waived OCR findings under a mixed document and true body failures. Adverse
ZIP/XML cases cover every path, checksum, bound, unsupported feature and
cancellation rule. No failure may publish partial appendix rows.

Ship through the
[three-step schema rollout](corpus-text-compatibility.md#release-and-proof)
after schema 10. New appendix text adds chunks and embeddings under the existing
chunk, dense, lexical and retrieval recipes; it does not require paired
activation. Reuse existing vectors for unchanged chunk inputs. Measure new
chunks, cache reuse, table ranking, disk and restore size against existing
budgets. Parser work adds no paid service. Do not change table weighting here.

Rollback restores the previous complete dump and sidecars under a compatible
image. Registry edits alone cannot change an active release. Retain source files
and old extracts for replay. Automatic discovery and full Office rendering were
rejected because they add ambiguous selection and a larger execution boundary
without evidence this appendix requires.
