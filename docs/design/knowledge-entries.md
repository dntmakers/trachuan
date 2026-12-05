# Knowledge entries

The contract is in [findings and reviewed knowledge](knowledge-loop.md). This
note owns the file format, how a dependency is computed, how an entry is stored
and what the validator reports.

## File

`sources/<cc>-knowledge.yaml` must exist and is one YAML list; an empty file, or
one holding only comments, means no entries. Unknown fields, anchors, aliases,
merge keys and further documents are refused. Entries are in `id` order. The
file follows the [knowledge input limits](budgets.md#release-proof-inputs). A
pull request changes at most 500 entries, including changes made by a `rebind`.
For law effects, relations and decisions, the pull request carries the output of
`corpus knowledge check <cc> <rel>` against the production release. For
`control_law_link`, use the
[framework link review check](frameworks-links-review.md#check).

With at least one entry, the build input hash gains the schema-mapped rules id
and SHA-256 of the file bytes, read once per build. The
[compatibility map](corpus-text-compatibility.md#one-schema-map) retains
`knowledge/1` for old schemas and assigns `knowledge/2` to schema 10 onward; old
artifact verification never substitutes today's global rules id. The build
copies `knowledge.yaml` and `knowledge-report.json`. Historical recipes write an
array of `{id, kind, target_key, outcome, reason}` with one outcome per effect,
relation or dated validity claim. `outcome` is `applied`, `redundant` or
`stale`; only stale has `reason`. `File.Len()` includes dated claims, so a
dated-only file is not empty. Historical empty inputs add no knowledge hash or
artifact members. Evidence reads the copied bytes, never the Git tree.

Opted-in gap migration uses the
[versioned report and absence contract](gap-observation-contract.md#build-report-and-delivery)
instead of that array, with canonical stale entries and complete observations.
Its frozen profile still applies when no knowledge members exist. This profile
currently admits effects and relations only; extend it before enabling another
law kind. The original knowledge introduction changed no stage recipe; both the
schema-10 writer and the observation contract have their own recipe changes.

Hashes in entries are `sha256:` and 64 lower-case hexadecimal characters
([conventions](release-evidence.md#conventions)). Lengths count Unicode code
points.

## Fields

The implemented law kinds have exactly these fields. The proposed
[dated provision kind](provision-validity-build.md) has its own closed shape and
shares this validator and dependency contract.

```yaml
- id: "decision-mau"
  kind: "review_decision"
  target: { finding: "sha256:..." }
  claim: { reason_code: "false_positive", reason: "Why it needs no change." }
  depends: { fingerprint: "sha256:...", semantics: 1, first_rel: "20261118_1" }
  reviewed: { date: "2026-11-18", by: "primary", method: "human" }
- id: "effect-mau"
  kind: "provision_effect"
  target: { key: "vn:vbpl:1", anchor: "dieu-5" }
  claim:
    acting: { key: "vn:vbpl:2", anchor: "dieu-30/khoan-2" }
    relation_kind: "repeals"
  evidence: { quote: "exact text of the acting provision" }
  depends: { contract: 1, acting: <provision>, target: <provision> }
  reviewed:
    date: "2026-11-18"
    by: "primary"
    method: "model-adjudicated"
    batch: "effects-2026-11"
    sample_read: 20
    sample_of: 200
- id: "relation-mau"
  kind: "relation"
  target: { key: "vn:vbpl:1" }
  claim: { acting: { key: "vn:vbpl:2" }, relation_kind: "replaces" }
  evidence: { anchor: "dieu-40", quote: "exact text of that provision" }
  depends:
    contract: 1
    provision: <provision>
    target_number_norm: "14/2020/nd-cp"
  reviewed: { date: "2026-11-18", by: "owner", method: "human" }
```

- `id` is `[a-z0-9][a-z0-9-]{2,63}`, unique. Keys start with `<cc>:`.
  `first_rel` has the `rel` form and `date` is `YYYY-MM-DD`. An anchor follows
  [text structure](text-structure.md).
- `reason_code` is `false_positive`, `expected`, `source_defect`,
  `out_of_scope`, `deferred` or `resolved`. `reason` has 1 to 200 characters and
  holds no name, account or user question. One (finding, fingerprint, semantics,
  `first_rel`) has one decision. A decision that matches no finding may be
  deleted: a returning finding is a new occurrence.
- For `provision_effect`, `relation_kind` is `repeals`, `amends_supplements`,
  `replaces` or `suspends`, and the two documents differ, so an effect never
  explains its own document. For `relation` it is any kind of the relation table
  except `unknown` and `consolidates`, and the two keys differ.
- `quote` has 10 to 200 characters. It is own text only, so where a list's verb
  sits in the parent, the review reads the parent and the validator does not.
  There is no URL field.
- `by` is `owner`, `coordinator` or `primary`, the role that accepted the entry.
- A `model-adjudicated` entry names its `batch` (a slug, like `id`) with
  `1 <= sample_read <= sample_of` and `sample_read * 10 >= sample_of`. Entries
  of one batch agree on both numbers and number at most `sample_of`.

## Provision dependency

`<provision>` holds, from the provision and its document as the run stored them:

```yaml
number_norm: "..."
text_source: "..."
text_sha256: "sha256:..."
heading_sha256: "sha256:..."
ancestors: [{ anchor: "dieu-30", heading_sha256: "sha256:..." }]
```

Hashes are over the UTF-8 bytes of the `text` and `heading` columns, unchanged.
`ancestors` runs from the top of the document to the parent. Contract 1 keeps
its original source meaning; the proposed
[component contract](text-components.md#consumers-and-dependency-contracts) adds
contract 2 for actual provision sources and defines body admission for mixed
documents. Dated claims accept both supported contracts; a mismatched or
inapplicable contract is stale, not an error. A changed computation ships with
`corpus knowledge rebind <cc> <rel>`, which first proves the old dependency
under its declared contract before emitting a new one.
`corpus knowledge depends <cc> <rel> <key> <anchor>` prints the block for an
author and refuses a provision that is ambiguous or has an ambiguous ancestor.

## Validator

`corpus knowledge check <cc> [<rel>]` always runs the **structural** checks; the
CI test runs them over `sources/`. With `<rel>` it reads that release's database
read-only and runs the **run** checks for law entries, as build does over the
rows it is building. Both read the same columns, and `knowledge_stale` rows
never feed them. Law build, evidence, evaluation and the local database check
validate the full file's structure and apply only the law kinds. The framework
check and build own the run checks for `control_law_link`.

Structural errors fail the check and the build: anything refused above, a `~k`
component in any written anchor (ancestors included), two entries with one
identity, and two `provision_effect` entries with one acting and target
provision and different kinds. Identity is (acting provision, target provision,
kind) for an effect and (acting key, target key, kind) for a relation.

A **matching row** has a method other than `reviewed`. For an effect, its
`source_provision_id` is the acting provision and its `target_document_id` is
the target document and its `target_node_id` is the target anchor. For a
relation, it joins the two documents with both provision columns null. Run
checks take each effect or relation in order, and the first case that applies
decides; inside a case the acting document comes before the target, and
dependency fields go in the listed order. Cases marked "named" apply only to a
document whose provision the entry names, so the target of a `relation` needs
only a row, no baseline and its `number_norm`.

| Case                                                                                                        | Result                     |
| ----------------------------------------------------------------------------------------------------------- | -------------------------- |
| a document has no `document` row                                                                            | stale `document_absent`    |
| its `build` gap `baseline_served` exists                                                                    | stale `baseline`           |
| named: its `text_complete` is false                                                                         | stale `incomplete`         |
| named: the anchor has no `provision` row                                                                    | stale `anchor_absent`      |
| named: that provision or an ancestor has a `~k` component or sibling                                        | stale `ambiguous`          |
| a dependency differs; the first of `contract`, `number_norm`, `text_source`, `text`, `heading`, `ancestors` | stale, with that name      |
| every dependency equal and the quote is not an exact substring of the provision's text                      | error                      |
| a matching row has the entry's kind                                                                         | redundant, nothing written |
| a matching row of an effect has another kind                                                                | error                      |
| otherwise                                                                                                   | applied                    |

A stale entry is not applied and writes gap `knowledge_stale` at stage `build`
with the target document key as item and `<id>:<reason>` as detail. Historical
and observe runs accept that kind through the legacy command; enforce runs use
exact decisions under the [named migration](gap-finding-migration.md). A
`review_decision` gets structural checks only; it is applied in `evidence`.

## Storage

Build inserts applied effects and relations in `id` order before document
summaries. Automatic validity rules and consolidated derivation never read
`reviewed` relations, so those entries change no status class or validity row.
The proposed [dated writer](provision-validity-build.md) has its separate
validated result collection. Partial review reads reviewed relations, so an
effect can explain a partial document; a held/ineligible document's effect is
applied and not served.

| `relation` column                       | `provision_effect`                 | `relation`      |
| --------------------------------------- | ---------------------------------- | --------------- |
| source document, key and number         | acting document                    | acting document |
| target document, key and number         | target document                    | target document |
| `kind`                                  | `relation_kind`                    | `relation_kind` |
| `raw_code`, `method`                    | `reviewed`                         | `reviewed`      |
| `raw_label`                             | label below                        | label below     |
| `source_provision_id`, `source_node_id` | acting provision and its `node_id` | null            |
| `target_provision_id`                   | target provision                   | null            |
| `target_node_id`                        | target anchor                      | null            |
| `evidence`                              | `quote`                            | `quote`         |
| `artifact_sha256`                       | hexadecimal hash of the file       | the same        |
| `ordinal`                               | entry's position in the file       | the same        |

The evidence anchor of a `relation` stays in `knowledge.yaml`, so the row reads
like a diagram row. `raw_label` is shown to readers and is Vietnamese: `repeals`
bãi bỏ, `amends_supplements` sửa đổi, bổ sung, `replaces` thay thế, `suspends`
ngưng hiệu lực, `implements` quy định chi tiết, hướng dẫn thi hành, `guided_by`
được hướng dẫn bởi, `legal_basis` căn cứ, `cites` dẫn chiếu, `references` liên
quan.
