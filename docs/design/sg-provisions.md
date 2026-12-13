# Singapore provisions and dated reading

Proposed under [ADR 0019](../adr/0019-singapore-second-country.md).
[Singapore sources](sg-sources.md) defines an instrument family, its edition
keys, date evidence, relations and access rules. An edition is one published
wording in a corpus release. A release contains many editions. A provision
handle names exactly one edition, even when another edition has the same label.

## Evidence to pin

The following are capture requirements for the
[same fixture requests](sg-sources.md#fixtures-to-record). They establish no
selector contract until recorded.

- Unverified: On `https://sso.agc.gov.sg/Act/BA1970` record the arrangement
  entry and body for section 47, enclosing Part and Division, numbering spans,
  nested parentheses, continuing text and amendment notes. Compare the first
  Schedule heading, item labels and any table cells with their outline links.
- Unverified: On `https://sso.agc.gov.sg/Act/PSA2019`,
  `https://sso.agc.gov.sg/Act/PSA2019?ValidDate=20200128` and
  `https://sso.agc.gov.sg/Act/PSA2019?ValidDate=20240404` record the
  interpretation entries, section 23 and First Schedule items including nested
  lists. Compare labels, IDs, fragments, version banners and changed or omitted
  items. On `https://sso.agc.gov.sg/Act/PSA2019?ProvIds=Sc1-` check the fragment
  wrapper, selected edition, completeness markers and next link against the full
  page.
- Unverified: On `https://sso.agc.gov.sg/Act/PDPA2012` record letter-suffixed
  sections around 26, repeal markers, effective notes and internal links. On
  `https://sso.agc.gov.sg/Act/CA2018` record First Schedule row or item labels,
  headers, spans, footnotes and any embedded objects.
- Unverified: On `https://sso.agc.gov.sg/SL/PSA2019-S810-2019` and
  `https://sso.agc.gov.sg/SL/PSA2019-S810-2019/Historical/20200128` record each
  level's wrapper, label, definition list, Schedule and form boundaries, fields,
  tables and continuations. On `https://sso.agc.gov.sg/SL/PDPA2012-S63-2021` and
  `https://sso.agc.gov.sg/SL/PDPA2012-S64-2021` compare the printed unit names,
  indentation, headings, signatures and commencement exceptions.

## From HTML to a tree

Parse the frozen HTML offline. A versioned profile identifies the body,
arrangement, edition and every accepted block shape from reviewed fixtures.
Build an ordered inventory of body blocks, list markers, headings, notes,
tables, rows, forms and embedded objects before splitting. Keep the arrangement
as an independent check. Never index its repeated titles as law. Resolve a
fragment only against the same instrument and edition. Reassemble by proven
outline order, rejecting missing pieces, duplicate IDs with different text,
ambiguous overlap or a fragment that silently returns today's text.

Store source page hash, fragment ID when present, DOM path and text-node
code-point ranges for each span. Decode HTML entities once and preserve wording,
capitalization, punctuation, nonbreaking spaces, superscripts, list labels,
explicit line breaks and meaningful emphasis. Keep formatting metadata separate
from text. Map layout separators to explicit rendering boundaries. Exclude
navigation, style, scripts and verified duplicate furniture by named profile
rule. Never remove a heading solely because a phrase resembles one.

Use the actual structural parent. Each printed level has its own provision. The
lower-case names below form the closed SG kind vocabulary.

| Kind                                                                           | Boundary and reading rule                                                                                                               |
| ------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------- |
| `part`, `division`, `subdivision`                                              | Structural containers own their headings and any introductory or closing words.                                                         |
| `section`, `subsection`                                                        | Split Act sections and each numbered subsection, including inserted letter suffixes.                                                    |
| `regulation`, `subregulation`, `rule`, `subrule`, `article`                    | Use the unit name established by the instrument for SL. Preserve an article's actual children.                                          |
| `paragraph`, `subparagraph`                                                    | Split each marked item, including a principal paragraph in an Order. Recurse for deeper marked subparagraphs under their actual parent. |
| `schedule`, `item`                                                             | Keep each Schedule as a root with its own hierarchy and one node per independently identified entry.                                    |
| `definition`, `table`, `row`, `form`, `field`, `note`, `preamble`, `signature` | Keep independently bounded content and its source role.                                                                                 |

Admit only parent-child combinations demonstrated by the profile. Skip absent
levels. A section may have paragraphs and no subsections. A Schedule can have
its own Parts, Divisions, paragraphs, definitions, tables and forms. Restart
numbering in that scope. Use `item` for a distinct entry with no more specific
printed kind. Preserve a sole unnumbered Schedule as such. A mention of a
Schedule in running text never starts one. Quoted replacement text remains
inside the acting provision, outside the target's tree.

Store each node's own runs and child slots in source order. A run may lead,
separate or close children. Tag shared conditions, conjunctions, exceptions and
trailing words with the exact child range they govern when structure proves it.
A subtree read interleaves runs and children once. A narrower read adds
applicable ancestor leads before and common closing words after the selected
text, with separate source identities. If the scope of a qualifier is unclear,
keep the intact enclosing wording for review and withhold the unsafe split.
Never present a detached exception as a complete obligation.

## Definitions, tables and forms

- Split each marked definition inside its section or list. Retain the exact
  term, quotation marks, scope sentence, alternatives, exclusions and nested
  paragraphs. A cross-reference remains a reference. Preserve repeated terms in
  distinct scopes. Never replace a definition with its target.
- Preserve table caption, column and row headings, cell order, empty cells,
  spans, units and notes. Store one origin per spanning cell and references from
  its covered coordinates. A row read identifies its headers, applicable
  spanning cells and notes. Label a printed numbered row with that identifier.
  Give an unnumbered row a neutral positional locator. Never turn a row number
  into a statutory paragraph. Reject overlaps or an ambiguous grid.
- Keep the printed form number, title, instructions, blanks, choices, fields,
  attestations and embedded tables in order. A blank is a blank. A form never
  becomes an interactive input. Render escaped text and validated structure on
  the web. If layout alone carries a meaning the representation loses, or an
  image contains law, open a gap. No OCR, generated description or PDF fallback.
- Distinguish legislative text from editorial history and annotations. Keep
  linked notes with provenance and their role. Exclude editorial material from
  operative chunks. An unknown role blocks that scope.

## Anchors and citations

A handle is `<edition key>#<anchor>`. Join `kind-token` components with `/` from
root to node using [plain anchors](../../internal/lawkey/anchor.go). Strip only
the profile's label wrapper and use ASCII lowercase for unambiguous number
tokens. Preserve suffixes and Roman numerals. Keep the raw label for display.
Never infer an absent kind from a numeral or use a source DOM ID, heading, text
digest or database id as a statutory number.

For a structural Schedule marker only, trim and collapse whitespace and compare
ASCII case-insensitively. Match the complete marker against this closed table.
Each row needs fixture confirmation before use. Other labels, including
`Appendix 1`, are gaps. Never convert ordinal words to numerals or use sibling
position to guess a Schedule. Only a proven sole Schedule may use `sole`.

| Printed marker                        | Anchor component             | Required body heading and outline link                    |
| ------------------------------------- | ---------------------------- | --------------------------------------------------------- |
| `Schedule` or `The Schedule`          | `schedule-sole`              | Unverified: `https://sso.agc.gov.sg/SL/PDPA2012-S64-2021` |
| `First Schedule`                      | `schedule-first`             | Unverified: `https://sso.agc.gov.sg/Act/PSA2019`          |
| `Second Schedule`                     | `schedule-second`            | Unverified: `https://sso.agc.gov.sg/Act/BA1970`           |
| `Schedule N`, N matches `[1-9][0-9]*` | `schedule-` plus N           | Unverified: `https://sso.agc.gov.sg/SL/PSA2019-S810-2019` |
| `Schedule X`, X is one ASCII letter   | `schedule-` plus lowercase X | Unverified: `https://sso.agc.gov.sg/SL/PDPA2012-S63-2021` |

For an unnumbered definition use `definition-t` plus the full lowercase SHA-256
hex of the exact printed term in UTF-8. For other unnumbered entries use `p`
plus one-based same-kind sibling position as the token. Record such paths as
positional, including descendants. Restrict positional references to that
edition and release. A duplicate token, case distinction lost on folding,
missing scope or over-budget handle is a gap. Never append a guessed suffix.

Numbered paths survive surrounding insertions when the labelled ancestry stays
the same. A recurring path describes a location only. A move, renumbering,
reused number or changed parent needs explicit reviewed evidence for continuity.
Never redirect a missing anchor. A correction at the same edition date changes
the release pin and source hash. Keep the old release immutable.

Return the full `path`, exact legal labels, `citation`, instrument title, number
when known, edition start, dated source URL, latest link and `release`. Example
formats using synthetic labels follow.

- `Example Act 2020, Part 2, Division 1, s 7A(2)(b)(i)` at
  `part-2/division-1/section-7a/subsection-2/paragraph-b/subparagraph-i`.
- `Example Regulations 2021, reg 4(1)(a)` at
  `regulation-4/subregulation-1/paragraph-a`.
- `Example Act 2020, First Schedule, Part 1, para 3(a)` at
  `schedule-first/part-1/paragraph-3/subparagraph-a`.

Append `version from YYYY-MM-DD` and the release when citing. Identify a term by
its printed wording in its parent citation. Mark positional rows and fields as
reading aids. Never present an inferred number or an internal token as law.

## Storage and chunking

The SG template adds `instrument` keyed by family, with one `document` per
edition referencing it. Enforce unique `(family,version_from)` and unique keys.
Store `version_from`, exclusive `version_to`, open-end evidence, observed
status, source and boundary evidence separately from legal `eff_from` and
`eff_to`. Index the family and date range. Keep one ordered table of dated
status facts per subject with evidence, scope, exclusive end and conflicts.
Every provision, run, chunk, span and resolved provision endpoint has a
same-edition foreign key. Use edition-local preorder and ancestry paths under
[corpus schema](corpus-schema.md). Build and restore check ancestry, run order,
coverage and nonoverlap before opening the engine.

Keep edition membership and date evidence in the signed build inventory. Record
edition additions and removals as document changes under the
[release comparison](release-changes-serving.md). A later consolidation adds an
edition. A correction within one edition compares at the same exact key and
anchor. A changed version boundary invalidates the edition's build input even
when no words change. Preserve that change in source evidence and the timeline.
Keep legal validity changes separate. Never encode a version end as repeal to
make it appear in the comparison.

Use one SG chunk recipe. Index each substantive node's own wording, including
independent Schedule entries, definitions, rows and fields. Carry its required
ancestor context as labelled spans. Do not emit a second flattened parent copy.
Heading-only containers remain readable and searchable through child prefixes.
Prefix with title, code, printed labels, headings and defined term or table
headers where applicable. Keep prefix metadata out of quoted evidence. Use the
same span map for dense, sparse and reading paths.

Count actual model tokens including prefix and context. Split a long body at
run, sentence, word and finally safe character boundaries in that order. Cover
every body interval once. Repeat required context with its original identity.
Never truncate to fit. If the prefix and required context prevent progress,
record an indexing gap. Reuse vectors only on equal input bytes and recipe
hashes. Preserve separate postings and identities even for identical editions.

Group chunks by exact edition and anchor. Keep the best member and maximum
score. Apply diversity by instrument family. No Vietnamese clause or sibling
merge. A snippet never substitutes for a read. Follow the existing
[fragment rules](retrieval-validity.md#validity-and-evidence), including
incomplete context and `next` for a cut. Never credit a parent match as a
complete child without the child's complete spans.

## Dated selection

From the first release, keys, handles and tokens identify editions. Backfill
changes coverage only. Pin the explicit `as_of` or today's Singapore civil date
for the whole search. Let E be the unique loaded, proven edition covering that
date in `[version_from,version_to)`. A missing E, including a date before the
first loaded edition, or an ambiguous interval excludes the family from both
passes. Emit one `date_coverage` gap per affected family in `quality_gaps` and
one aggregate notice on each affected page, even when empty. Never substitute
the earliest loaded wording. Reject inconsistent indexes.

Evaluate each provision with its ancestors and required context. Exclusion means
a proven suspension, expiry, repeal or date outside legal bounds. Confirmation
requires applicable in-force or partial evidence for the whole path without
conflict or exclusion. Unknown partial scope cannot confirm a child. Run
[independent pools](countries.md#sg-candidate-pools) as follows.

- Explicit date, including today: primary takes E without exclusion. Secondary
  takes only excluded units of E, even with `in_force_only:false`. Without dated
  confirmation return `unknown`, `current:false`, no snapshot basis and an
  uncertainty gap on primary hits. Wording alone never establishes force.
- Omitted date: primary takes confirmed units of E. Secondary takes every other
  unit of E plus, only with `in_force_only:false`, proven older loaded editions
  ending by today. Label their actual intervals and never promote them.

Apply identical predicates in dense, sparse, postings and evaluation. Keep
[quotas and primary-only abstention](retrieval-validity.md).

Return the edition range and a separate provision stamp on each hit. Never
promote a document stamp to a child against narrower evidence. A read of a whole
section retains all published children with their own warnings and status. A hit
that omits a child marks the omission and stays incomplete.

## Reading and loss

`read` by edition key always returns that wording with its version range and
separately labelled status today. `read` by number resolves a single family then
today's unique edition or returns `ambiguous_number` or `not_found`. Document
outlines include containers, principal units and Schedule entries. Ranges stay
in one edition. Emit own runs in source order with child slots expanded only for
included descendants and applicable outside context once. Use
[batch paging](mcp-read.md#paging) with SG token bindings. Preserve warnings on
the relevant version. Link only exact, accessible endpoints.

`{handle,timeline:true}` on an edition walks its family. Add `version` events
with start, exclusive end if known, edition handle and source URL to the subject
dates and incoming relations. Emit each source event once. Sort by
[existing order](retrieval.md#timeline-and-warning-order) with `version` after
`effective_to` on ties and edition key as the final tie-breaker. Name gaps and
uncertain boundaries separately. Selecting an event reads that edition under the
same release. Never change an existing read token's meaning.

Reconcile every inventory entry, outline link and substantive source span to one
owner or an explicit gap. Validate the rendered tree against source order,
including text after lists, footnotes and repeated table context. Unknown shape,
missing text, unsafe ancestry or a failed round trip withholds the smallest
independently bounded subtree. Escalate to the edition when its boundary is
unclear. Remove dependent chunks and mark enclosing scopes incomplete. Keep a
visible gap unit with locator, reason and edition. The last page can end with
`complete:false` and no `next` for source loss. Neither an accepted gap nor a
successful fetch restores completeness. No generic full-text node, guessed
hierarchy or fallback to another edition.

Test the pinned pages against independent inventories, then delete, reorder and
duplicate blocks, change a qualifier and break a row span. Check exact citations
and reconstruction across page caps. Exercise both sides of each date boundary,
a missing middle version, future repeal, conflicting same-day versions, a reused
label, a corrected release and a cursor across midnight. Require search, batch
read and web to agree on edition identity and losses.
