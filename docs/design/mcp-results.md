# Search results for agents

`search` returns compact hits an agent can scan. The decision and its trade-offs
are in [ADR 0013](../adr/0013-compact-search-and-batch-read.md). Ranking,
abstention, validity and hit text come from
[retrieval recipe](retrieval-recipe.md); this note owns how they are shaped for
`/mcp` and the matching web API. Numbers are in [budgets](budgets.md).

## Format

Each tool result carries `structuredContent` and the same JSON, serialized
without whitespace, in one text block, as the
[MCP tools specification](https://modelcontextprotocol.io/specification/2025-06-18/server/tools)
recommends for backward compatibility. Each tool declares an `outputSchema`.
Keys are English and legal text is verbatim. Booleans are always present. Omit
null and empty fields except for the
[required nullable source file fields](mcp-read.md#source-files) and the
[release changes fields](release-changes-serving.md#request-and-response) below.
In `changes` results, keep `items: []` when empty. Keep explicit null dates in
`before` and `after` pairs. Apply the same exceptions to `structuredContent`,
the text copy and the web API response. The web API returns the same objects
through the OpenAPI document.

## Handles

A handle names a document, `<key>`, or a provision, `<key>#<anchor>`, using the
public identity in [corpus schema](corpus-schema.md):
`vn:vbpl:03206030-6f7b-11f1-95c5-bd4e620e4897#dieu-1/khoan-1`. A handle is
stable while that identity exists; the text behind it is pinned by `release`.
Handles never encode a release, a database id or a rank. Inside one document
context (a hit's `path`, a read item's units and outline) positions are bare
anchors; the document key appears once, as the hit's `doc` or the read item's
`doc`.

## Search response

Input adds `detail`: `compact` (default) or `full`. The default `limit` depends
on `detail`.

Top level: `release`, `abstain`, `reason`, `message`, `documents`, `hits`,
`non_current`, `gaps`, `outside_filter_count`, `next_cursor`, `nodes`,
`restored_query`. When retrieval changes the query, `restored_query` holds the
exact effective text searched. This optional string appears in compact and full
results, including abstentions with a changed query, and in both MCP result
copies and `POST /api/v1/search`. The OpenAPI schema exposes the same optional
string. When search uses the original bytes, the field is omitted.

`documents` is an object keyed by document key and holds every document that a
hit in `hits` or `non_current` names, once; `nodes` is an object keyed by node
code with `name` and `level` for every code a hit or document entry names.

A document entry has `number`, `title`, `type`, `issuer`, `issued`,
`effective_from`, `effective_to`, `status` (the document part of the recipe
validity stamp: class, current flag, basis, status basis), `text_source` and
`text_complete` ([text extraction](text-extraction.md): whether the text is the
source's tree, a parsed transcription, PDF text or OCR, and whether it is known
complete), `source_url`, `related` (full results and `read` only),
`related_counts` and `nodes`: up to 10 served node codes with the most effective
assignments in the document, most first. Every output, MCP and `/api/v1`, trims
a document `number` and `title` and collapses each run of white space inside
them to one space, wherever they appear (document entries, relation pointers);
stored values and legal text are not changed.

A compact hit has, in this order:

| Field       | Meaning                                                                                                                                                |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `handle`    | The hit's provision                                                                                                                                    |
| `doc`       | Key into `documents`                                                                                                                                   |
| `citation`  | Canonical citation from the recipe, number excluded                                                                                                    |
| `path`      | Ancestors from the top structural level down to and including the hit: `label`, `heading` when the source has one, `anchor` (read as `<doc>#<anchor>`) |
| `snippet`   | Verbatim text under the snippet rule                                                                                                                   |
| `complete`  | True only when `snippet` is the whole hit text and the recipe marked the hit complete                                                                  |
| `in_filter` | Filter result, only when a [search filter](retrieval.md#filter-contract) was requested                                                                 |
| `nodes`     | The hit provision's effective node codes ([taxonomy membership](taxonomy-serving.md#membership)), deepest first                                        |
| `warnings`  | Provision-level warnings attached to this provision ([Warnings](#warnings)), in [warning order](retrieval.md#timeline-and-warning-order)               |
| `gaps`      | The recipe's hit gaps                                                                                                                                  |
| `locator`   | Where the hit text sits in the file it was read from (`block:` or `line:` range); absent when the text is the source's tree                            |

A full hit has the same fields except `snippet`, then the recipe's `text`,
`fragments`, `score` and capped `relations` with evidence; its `complete` is the
recipe's `Complete`, and an incomplete full hit carries a `next`
[read item](mcp-read.md#paging). Rank order, the document cap and the
`non_current` group follow the recipe in both modes on an unfiltered first page;
filtered and later pages fill by the
[filter and paging contract](retrieval.md#filter-contract).

## Date requests

Omit `as_of` for current law. An explicit `as_of` filters by document dates
only, even when it is today's date; it does not reconstruct historical legal
status. Date-eligible documents have an unknown historical class and
`current:false`, with no snapshot `status_basis`. The response states this
limitation once; [retrieval validity](retrieval-validity.md#explicit-as_of) owns
the exact stamp and notice. A plain `read` has no `as_of` input and reports the
default-date snapshot, so its status may differ from an explicit-date search and
cannot confirm historical force.

Implement this guidance in `apps/server/internal/mcpapi/guide.go`, the search
`as_of` input description in `apps/server/internal/mcpapi/call.go`, and the
search input's `as_of` description in `packages/schema/openapi.yaml`. These are
documentation changes to existing fields. Regenerate the web client with
`make schema-gen`. First extend `TestGuide_ContentRules` in
`apps/server/internal/mcpapi/server_test.go` and assert the guidance in the
actual MCP tool input schema and OpenAPI input. The transport tests in
[retrieval validity](retrieval-validity.md#explicit-date-implementation-and-release)
cover the resulting status and notice.

## Snippet rule

The snippet is cut from the recipe's hit text only; it never joins lexical
tokens, paraphrases or adds text. The recipe exposes the best matched member as
`Hit.BestMember` and `Hit.BestTextStart`, the offset in `Hit.Text` where that
member's first body span begins.

1. If the hit text is at most the snippet cap, the snippet is the whole text.
2. Otherwise the snippet is the lead fragments in ancestor order, then the text
   from `BestTextStart`, until the snippet cap. Leads take at most half of the
   cap; a longer lead is cut.
3. Every cut ends at the last whitespace at or before its limit; when the span
   has none, at the last code point at or before the limit that does not
   separate a combining mark from its base, or at the limit when no such code
   point exists. Each omission, inside or between spans and at the end, is shown
   once as `[…]` separated by one space from adjacent text; it is the only text
   not taken from the source. Text from `BestTextStart` that does not start at
   the start of the hit's own text is preceded by the marker.

Count code points after the marker is inserted. `complete` is false whenever any
marker appears or the recipe marked the hit incomplete, including a cut or
missing lead.

## Warnings

A warning is a `repeals`, `replaces`, `suspends` or `amends_supplements`
relation row whose `method`, read as a comma-separated set, includes
`text_rule/1`, `reviewed` or `vbpl_references` (so a merged
`vbpl_references,vbpl_diagram` row counts), that carries a `target_node_id` and
whose `target_provision_id` is set, with its target document in this release;
diagram-only rows (`vbpl_diagram`) and rows with a null `target_provision_id`
never become warnings and stay document-level pointers. It has the pointer
fields (`dir:"in"`, `kind`, and the acting document's `key`, `number` and
`in_release`) and adds `source`, the acting provision's handle when it is in the
release; `basis`, `text` for a `text_rule/1` or `reviewed` row (its evidence is
the act's operative sentence) or `vbpl_reference` for a row whose method set
includes `vbpl_references` (its stored evidence is only VBPL's reference title);
`target`, the handle of `target_provision_id`; `citation`, the target
provision's citation built like a hit citation from its actual ancestry, number
excluded; `exact`; and `named`. For a text row `target_node_id` is the requested
path, `exact` is true exactly when it equals the anchor of
`target_provision_id`, and an inexact warning (the deepest resolved ancestor,
because a named clause or point is not a node in this release) carries `named`,
the requested path (`dieu-8/khoan-9`). For a reference row `target_node_id` is
VBPL's node id, which build resolved to `target_provision_id`, so `exact` is
always true and there is no `named`. `named` is what the act says, never a
citation of the target tree.

A hit or a read unit carries a warning when its provision is `target` or an
ancestor of `target`, or, for an exact warning, a provision inside `target`; an
inexact warning attaches to no other descendant of `target`, because the act
named only part of it. Each hit or unit carries at most 10 warnings
([budgets](budgets.md)), chosen from the warning rows alone in
[warning order](retrieval.md#timeline-and-warning-order) and never displaced by
other relations; when more apply, `warnings_omitted` gives the count. A
`relations` read of a provision returns, paged by `next`, every relation the hit
rule attaches to it, inherited warnings included, so a `relations` read of the
hit's or unit's own handle recovers every omitted warning. A warning never
changes the stamp, `status` or eligibility, states no effective date and is not
a legal conclusion. Its evidence appears in full-hit `relations` only when that
row fits the separate relation cap; its evidence text may also be cut. Use a
`relations` read and follow `next` for rows beyond the hit cap; inspect
`evidence_complete` for the read's own text cap. Warning selection, full-hit
relation evidence and related pointers with relation reads keep their separate
[orders](retrieval.md#timeline-and-warning-order), so a visible warning does not
guarantee its evidence row is in that hit.

## Related pointers

`related` lists relation rows in which the document is the source (`dir:"out"`)
or the target (`dir:"in"`), as stored by `relate`. A pointer has `dir`, `kind`,
`key`, `number` and `in_release`: `key` is the other document's key in this
release when `in_release` is true, otherwise its stored key when known. An
`in_release` pointer is read by its `key`. Pointer order is total: kind in the
order `repeals`, `replaces`, `suspends`, `amends_supplements`, `consolidates`,
`implements`, `guided_by`, `legal_basis`, `cites`, `references`, `unknown`; then
`in` before `out`; then the other document's issue date, newest first, unknown
dates last; then number; then the relation's unique
`(source_key, artifact_sha256, ordinal)`. Full search returns the first pointers
up to the cap in budgets; `related_counts` maps `<dir>:<kind>` to the full
count, and `read` reaches every counted relation. Pointers carry no evidence
text and state no inverse legal effect. A pointer whose endpoint is not in the
release is never replaced by a number lookup.

## Read

[Batch reading](mcp-read.md) owns the read forms, paging and response units.

## Guide

`guide` states the flow: `search`; scan `documents` and `hits`; read the chosen
handles in one `read` call, choosing a `path` anchor, read as `<doc>#<anchor>`,
to read a whole article or chapter; check `status`, `warnings` and, when
`related_counts` shows `in` relations of kinds `repeals`, `replaces`, `suspends`
or `amends_supplements`, read the document's relations
(`{handle, relations:true}`, following `next`) before relying on it; read
`in:implements` documents for detailed rules; follow `next` tokens to the last
page before citing read text. It says that a snippet is not the provision, that
`[…]` marks omitted text, that pointer direction is as recorded by the source,
that a pointer outside the release must not be replaced by a number lookup, that
only text returned complete may be cited, that a question about a past period
sends `in_force_only:false`, since by default `search` puts documents in force
today first and returns few others in `non_current`
([retrieval validity](retrieval-validity.md#validity-and-evidence)), and that
`abstain:true` is advisory, keeps its hits and judges only `hits`, not
`non_current`. It also gives the [date-request guidance](#date-requests).

`guide` tells callers that releases with restoration accept Vietnamese without
diacritics. The English guidance is
`Check restored_query if present. If the restoration is incorrect, start a new search with diacritics. If the release returns diacritics_required, retry with diacritics or a document number.`

With recipe 4, update the opening `Use Vietnamese with diacritics` in
[guide.go](../../apps/server/internal/mcpapi/guide.go#L10) and the corresponding
`TestGuide_ContentRules` assertion in
[server_test.go](../../apps/server/internal/mcpapi/server_test.go#L358).

## Evaluation

[ADR 0010](../adr/0010-retrieval-evaluation-for-agents.md) and
[evaluation](evaluation.md) product scoring, gates and promotion run on full
responses at limits 8 and 20 exactly as specified there; this note changes none
of them. Compact responses are scored separately with the same matcher on what
they return: own identities match, while child credit (no fragments) and
relation-backed credit (no edge evidence) earn nothing. That compact score is a
diagnostic, reported at limits 8 and 20. Each trial also reports serialized
response size in code points (p50, p95) for compact at limit 20 and full at
limit 8. Compact at limit 20 must not exceed full at limit 8 at p95 on the old
product cohort; otherwise the snippet cap or the compact default changes before
the server ships.

After the server exists, an agent-in-the-loop check runs on the development
cohort with only the MCP tools: two Claude client models (Sonnet and Opus; the
owner chose Claude only on 2026-11-14), model versions recorded, the same system
prompt, each case once per mode per model within the budget the primary sets.
Per model it records expected provisions cited under the product matcher, tool
calls, input tokens summed over every model request in the task as the provider
reports them, and tool-result size separately. Compact stays the default only
if, for each model, mean cited expected provisions do not fall and mean summed
input tokens are lower than full. Trimmed compact (document entries without
`related`, ADR 0013 History 2026-11-14) runs in the same check as a third mode
and replaces current compact only if, for each model, its mean cited expected
provisions are at least current compact's and its mean summed input tokens are
lower. No question text is stored outside the evaluation files. The server
setting `SERVER_COMPACT_RELATED=omit` serves trimmed compact for this check; it
stays evaluation-only until trimmed compact passes it.
