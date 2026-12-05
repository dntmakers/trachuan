# Chunk recipes 2 and 3

Proposal for implementation and independent review. This is the baseline from
the [study](../research/retrieval-hybrid-2026-11.md), adapted to the extracted
tree. It preserves source identities; it does not import banhmi code. Numeric
limits live in [budgets](budgets.md#indexing).

## Stage and artifact

`apps/corpus/internal/stage/chunk/` owns planning, splitting, prefix rendering,
artifact decoding and workshop rows in separate files. Register after `relate`.
Plan one item per done `extract` item with a done `fetch` item, keyed by the
document key. Empty extracted trees still get an item and an empty artifact.

Use
`stage.RecipeHash("chunk-input", "1", document_key, fetch_sha256, extract_sha256)`
for the input hash. Both hashes are artifact manifest hashes, verified before
reading. This prevents a changed title, number or date from reusing stale
prefixes when the tree is unchanged. Require both artifacts to name the same
document and the extract input to reference that fetch hash; mismatched lineage
is an infrastructure error.

Recipe hash components, in order: `chunk`, `vn-article/2`, the canonical recipe
JSON. JSON fields are `version` (2), `rough_count`, `body_limit`,
`minimum_runes`, `traversal`, `parent_lead`, `sharding`, `dedup`,
`outside_articles`, `prefix_fields`, `prefix_field_limit`,
`prefix_number_limit`, `date_normalizer`, `listing_only_doc_types`. Values are
the algorithms below and the limits in budgets. Serialize a fixed-field Go
struct without whitespace; never hash map iteration. `date_normalizer` records
the shared build normalizer's `normalizer_version` from
[normalization](normalization.md). Hash that version in this recipe; a
normalizer change requires re-chunking and re-embedding affected inputs.

Artifact files: `chunks.json`, `coverage.json`, `MANIFEST.sha256`. JSON uses
UTF-8, snake_case, no timestamps. `chunks.json` is:

```json
{
  "version": 1,
  "document_key": "vn:vbpl:123",
  "fetch_sha256": "<sha256>",
  "extract_sha256": "<sha256>",
  "chunks": [
    {
      "ordinal": 0,
      "node_id": "source-node-id",
      "anchor": "dieu-1/khoan-1",
      "context_prefix": "<retrieval hint>",
      "content": "<rendered source spans>",
      "rough_tokens": 100,
      "spans": [
        {
          "node_id": "source-node-id",
          "start": 0,
          "end": 200,
          "content_start": 0,
          "content_end": 200,
          "role": "body"
        }
      ]
    }
  ]
}
```

Source offsets count Unicode code points in the extracted node's `text`;
`content_start/end` address the rendered chunk. Intervals are half-open and
their substrings must be identical. Split spans around rewritten whitespace;
only inserted whitespace may lack a source span. Containment aliases may map
several source nodes to the same content interval without duplicating text.
Roles are `body` or `lead`. Every chunk has exactly one owning `node_id` and its
unchanged extraction `path` as `anchor`. Spans can identify ancestor lead-ins
and descendants without creating multiple owners. Ordinals are zero-based,
contiguous after omission and deduplication. Build identity is
`(document_key, ordinal)` within the release, never an inferred citation.

`coverage.json` contains `version`, `document_key`, `gaps[]` of `{kind,detail}`,
and `omissions[]` of `{node_id,start,end,reason,kept_ordinal}`; the last field
is null except for duplicates. It also records `covered_ranges[]` and
`whitespace_ranges[]`, each with `{node_id,start,end}` in source coordinates.
Reasons: `label_only`, `short`, `duplicate`, `structural_heading`,
`listing_only`. Every non-whitespace source interval must be covered or
explicitly omitted. Coverage is the union of body and lead source intervals;
repeating a lead never increases coverage. Record containment aliases too.

## Tree rendering

Follow `parent_node_id`, not slash parsing: extraction paths are public anchors
and do not encode every structural ancestor. Order siblings by `ordinal`, then
UTF-8 `node_id`. Invalid parents, cycles or repeated node IDs are source gaps;
do not repair them by guessing. Traverse roots depth first.

For each node form a source representation from its trimmed `text`. If a
parent's text contains each nonempty child representation exactly once, in child
order, use the parent text once and map those child intervals into it.
Otherwise, if none occurs, append each child representation with a newline.
Partial, repeated or out-of-order containment yields `ambiguous_tree_text`: emit
the parent text as shards owned by the parent, then process children separately.
Record the overlap gap; never delete unmatched parent text. Comparisons here are
byte-exact after edge trimming, not accent folding.

A heading line is label-only when, after NFC, lowercase, trimming and removal of
trailing `.`, `:` and `)`, it equals the node's similarly normalized label. It
is not substantive. Heading text beyond a label remains substantive. This rule
does not classify arbitrary digits or short legal duties as labels.

## Splitting

1. Start at each `dieu`, skipping article descendants until that article is
   processed. Render the article subtree. If its rough size fits, emit it as one
   article-owned candidate; do not emit its children again.
2. Rough size is zero for empty text, otherwise `max(1, rune_count / 2)` with
   integer division. Prefixes are outside this rough limit. This reproduces the
   historical approximation, not a tokenizer guarantee.
3. Above the limit, recurse into immediate legal children (`khoan`, `diem`, or
   nested `dieu`) when their spans are unambiguous. Emit every substantive
   parent-only interval separately, except the lead before the first child:
   prepend that lead to each child's representation. Do not carry a label-only
   lead. Include inherited leads in size calculation. A carried lead is never
   removed from provenance. If it alone exceeds the limit, shard it once under
   the parent and do not repeat it on children. Nonlegal child subtrees are
   rendered as parent-owned intervals, not skipped. If all child candidates are
   omitted, emit the unused lead once under its parent using the same minimum
   rule; record any resulting omission.
4. When no legal split is available, shard the rendered text by lines. Trim line
   edges, skip blank lines, greedily pack lines separated by `\n` while the next
   addition fits. Flush before an oversized line. Split that line on Unicode
   whitespace and greedily pack whole words separated by one space. An oversized
   single word stays intact and can fail the later tokenizer cap. Shards retain
   the original owning provision; never invent a provision or anchor for a
   shard. No sliding overlap is added. Repeat carried leads on each resulting
   shard and count them in its size. If the lead leaves no room for one body
   word, emit it once under its parent and shard the body without it. Preserve
   source order within each shard.
5. Minimum-content and dedup comparisons use NFC plus collapsed Unicode
   whitespace, with case and accents retained. Drop label-only candidates and
   candidates below the minimum rune count after removing carried leads. Record
   the exact omitted spans. Do not pad short children with parent text merely to
   pass the minimum. Exact normalized content duplicates within one document
   keep the first candidate in traversal/shard order, even across provisions;
   record the lost citation and retained ordinal. No cross-document
   deduplication. This deliberate baseline loss is measured by evaluation.
6. For nodes outside any article, process substantive own text of `phan`,
   `chuong`, `muc`, `khoan`, `diem` and `other`, using the same shard/minimum
   rules, but without absorbing child articles. Label-only structural nodes are
   omitted. This keeps preambles and unclassified appendix text searchable
   without treating the whole document as an article.

Own text excludes unambiguously contained child representations. Apply that rule
outside articles too, so a chapter containing an article is not emitted again as
a chapter chunk. In ambiguous containment, shard only the node's own stored text
before visiting children; do not append them a second time. Every subtree is
visited once. Invalid ancestry ends the item as `invalid_source_data` without
chunks; build preserves the gap rather than accepting a repaired tree.

If the tree is empty, preserve `no_tree`. If a nonempty tree produces no chunk,
emit `no_chunks`, except for a [listing-only](#listing-only-documents) document.
Every short or duplicate omission appears in the coverage report and a
summarized `chunk_omission` gap. A done artifact may have gaps; `Resolve`
recreates them for each run. A failed invariant is not a valid empty artifact.

## Listing-only documents

Some document types list other documents instead of stating provisions. Their
rows match questions by the titles and numbers they repeat and crowd out the
provisions they name. `listing_only_doc_types` is exactly
`["Văn bản hệ thống hóa"]`. A document whose doc_type (build stores it unchanged
from the fetch artifact; the match trims leading and trailing white space, as
Go's `strings.TrimSpace` does, and folds nothing else) equals an entry byte for
byte gets no chunks: every non-whitespace source interval is an omission with
reason `listing_only`, and the coverage report carries one summarized gap
`listing_only` with the doc_type as detail instead of `no_chunks` or
`chunk_omission`. The same type padded with white space matches; any other text,
including a near spelling such as `Văn bản hệ thống hoá`, is chunked normally;
on 2026-11-14 every workshop row of this type used the listed spelling. The
document stays a member: it is loaded, readable with its full text, related and
listed, and only search skips it. Build sets its `content_state` to `no_chunks`;
the corpus schema does not change.

## Recipe 3 lexical projection

Proposed for the next pair. Recipe 3 keeps recipe 2's rendering, ownership,
spans, omissions and dense input. Its hash uses `vn-article/3`, `version:3` and
the existing fixed fields followed by `number_normalizer:"document-number/3"`
and `lexical_input:"neutral-tables-omitted/1"`. The date normalizer stays
`corpus-normalizer/3`. [Lexical](lexical.md#neutral-table-input) owns the
candidate policy and acceptance rule.

For an `html_transcription`, read the same verified extract's `text.json`. Match
its provision records to `provisions.json` by node id; reconstruct each neutral
`other` provision from its recorded paragraph ordinal interval and require exact
text equality. Mark only paragraph text whose `Table` is true and whose
provision has no article ancestor. Map those source rune intervals through the
existing chunk spans into chunk content. Accepted articles and all their
descendants keep every paragraph, even inside an HTML layout table. Do not use
`table_text`, document numbers, headings or text similarity as a substitute for
paragraph provenance. Non-table prose in an appendix remains lexical input.
Source-tree, OCR and PDF text has no exclusion under this rule.

Recipe 3 writes `chunks.json` version 2. Every chunk gains required
`lexical_exclusions`, an array of `{start,end}` half-open rune offsets in
`content`, sorted, disjoint, nonempty and within bounds; an empty array means
keep all content. Merge touching exclusions. Validate every interval against the
mapped source table paragraphs, including normalized whitespace and containment
aliases; inserted joining whitespace may be excluded too. Missing or
inconsistent required transcription records, ancestry or mappings fail the chunk
item. A new artifact cannot silently reuse legacy inclusion. The version 1
decoder retains recipe 2's all-content behavior for frozen runs only.

Build removes only those intervals for lexical encoding and keeps a space
between retained runs. It excludes the context prefix too when no substantive
content remains. `content`, dense input, source spans and read results stay
unchanged. Exclusions are lexical projection metadata, never coverage omissions
or `no_chunks`. No corpus column is added: the built sparse vectors and lexical
statistics embody the policy. Rebuild statistics across the whole corpus. Replan
chunk and dependent embed artifacts. Before the version 2 writer is enabled,
`apps/corpus/internal/stage/embed/embed.go` and the shared chunk decoder accept
versions 1 and 2, with the matching document/manifest checks and version-2
exclusion validation. Unknown versions or malformed metadata fail admission.

Dense `InputText` and `InputSHA256(context_prefix, content)` stay unchanged;
lexical exclusions never enter either function. The embed stage recipe stays
`dense/1`. Per-row cache reuse still requires the verified old embed artifact,
that recipe, identical input hash and token count. Publish a new embed artifact
bound to the new chunk manifest, copying only verified vector rows. Keep the old
manifest and chunk binding unchanged. Tests prove v1/v2 reader admission,
identical input hashes and vector bytes for metadata-only changes, changed
prefix/content cache misses, malformed exclusions rejected before cache lookup,
and the new artifact's correct chunk hash. The table slice owns these checks.

Required fixtures cover a neutral table, mixed table/prose, an appendix form,
two adjacent tables, nested HTML tables, an article inside a layout table,
contained child spans, duplicate text at different offsets and malformed
exclusions. Assert identical dense inputs, citations and readable text between
recipes 2 and 3, exact source-to-content exclusions, and no prefix-only lexical
hit for table-only content. Keep legacy artifacts byte-identical. No extract
parser or public corpus schema change is needed.

## Context prefix

Join nonempty fields with `\n` in this order: trimmed document number; title;
nearest `chuong` ancestor's label plus heading; nearest `muc` ancestor's label
plus heading; `Hiệu lực: YYYY-MM-DD`, else `Ban hành: YYYY-MM-DD` using the
[date normalizer](normalization.md), the same implementation build uses, not a
separate parser or layout list. Collapse whitespace inside fields. Cap title and
each heading separately by Unicode code points; cap the number separately. Cut
at that boundary with no ellipsis. No issuer, taxonomy, article text, query
instruction or inferred dates enter the prefix.

Only retrieval input uses the prefix. Evidence is read from provision text and
source spans, never by stripping a guessed prefix from chunk text. The
[embedder](embedder.md) counts actual tokens on prefix plus content and rejects
oversize input instead of silently changing this recipe.

## Workshop projection and checks

Add workshop `chunk`: `artifact_id bigint` FK artifact, `ordinal integer >= 0`,
`extract_artifact_id bigint`, `node_id text`, `anchor text`,
`context_prefix text`, `content text`, `rough_tokens integer > 0`, `spans jsonb`
(array). All columns are non-null. PK `(artifact_id,ordinal)`; composite FK
`(extract_artifact_id,node_id)` references provision `(artifact_id,node_id)`.
Index that FK. `Rows` loads only from artifact files, resolving the recorded
extract manifest hash to an artifact row; `Resolve` recreates coverage gaps.
There is no workshop vector table.

Required cases for the primary's implementation checks: metadata-only prefix
change, small article, large clause/point tree, substantive lead, parent text
containing children, ambiguous containment, blank/label/short leaves, duplicate
citations, long line, oversized word, non-article text, empty tree, exact span
coverage and repeatable ordinals. Lost short duties and duplicate citations are
visible baseline limitations, not evidence that extraction succeeded fully.

## History

- 2026-11-14: recipe 2 adds listing-only documents. From vn/20261113_3,
  heading-only trees read `vn:vbpl:hhtquyetdinh_65` (211/QĐ-NHNN, the only
  `Văn bản hệ thống hóa` in the corpus) from its transcription: 753 provisions
  and 1,507 chunks of catalogue table rows instead of 3 chunks. Its rows entered
  the top 8 of six development cases (dev-022, 023, 033, 051, 076, 093) and
  lowered development MRR@8 from the 0.6616 measured for recipe 3 on
  vn/20261113_1 to 0.6450 in vn/20261114_2. Recomputed from that run's limit-20
  lists, removing its hits moves MRR@8 from 0.6332 to 0.6447 against 0.6473 for
  the recipe 3 measurement on the same scale. No evaluation fixture cites a
  document of that type.
