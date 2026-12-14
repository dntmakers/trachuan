# CIS Benchmarks PDF profile

Apply these common rules to each bound edition. The tables give GCP Foundation
v5.0.1 and AWS Foundations v7.1.0 values. Edition notes provide other values and
any approved exceptions, including the [OCI profile](frameworks-cis-oci.md). The
[edition inventory](frameworks-cis-benchmarks.md#edition-inventory) owns
registry values. The [licensed parser contract](frameworks-parsers.md) owns
selection, extraction bounds, failure handling and private baselines. Use only
hash-verified PDF bytes. The Controls XLSX parser reads safeguards and cannot
identify benchmark sections.

## Binding and measurements

Use one [binding](../../internal/frameworks/parse/parse.go) per edition,
`<code>-<version with dots replaced by hyphens>-pdf`, with revision, exact
edition pair, file SHA-256, `text`/`pdf`, `Layout` and `BBox`. A known parser
ID, file SHA-256 or edition pair resolves only to its binding: reject a table
entry, registry edition, parse call or source, OCR sources included, that shares
one without matching all. Known bindings expose no stored callback. Byte-only
extraction, rendering and eligibility helpers carry no identity and stay outside
this rule; any path that attaches an identity to their input or output resolves
it first. Share the state machine. Run both adapter modes sequentially. Use word
boxes to assign regions and lines and layout text to preserve literal spacing.
Follow the [table profiles](frameworks-parser-profiles-tables.md) for geometry
checks. All 43 files yielded text. No OCR fallback. A missing region, ambiguous
match or exceeded [budget](budgets.md#pipeline) fails the parse.

**Exploration only.** All page numbers in this note are inclusive physical PDF
pages observed with `pdftotext -layout` 26.12.0. Before accepting any edition
remeasure every region, field, band and boundary through the pinned sandboxed
[build adapter](frameworks-parsers.md). Review differences against rendered
pages. Update the profile before enabling a changed boundary.

| Region                                | GCP     | AWS     |
| ------------------------------------- | ------- | ------- |
| Cover                                 | 1       | 1       |
| `Terms of Use`                        | 2       | 2       |
| `Table of Contents`                   | 3–6     | 3–6     |
| `Overview` through `Acknowledgements` | 7–16    | 7–17    |
| `Recommendations`                     | 17–365  | 18–415  |
| `Appendix: Summary Table`             | 366–373 | 416–423 |
| Controls appendices                   | 374–397 | 424–444 |
| `Appendix: Change History`            | 398–399 | 445     |

Store private measurements and rendered-page review evidence with the baseline
at `FRAMEWORKS_WORK_DIR/cis/<code>/<version>/<source-sha256>/`. Record page
dimensions, anchor windows, column cuts, line heights, indentation, fixed pitch,
paragraph gaps and tolerances in `geometry.json`. Use points from the top left.
Freeze only reviewed structural constants in the fingerprint-bound parser. The
build never reads acceptance files. `TestCISBenchmark_Geometry` uses invented
boxes at, inside and outside each bound. Private acceptance reruns the real
binding against every page and compares the canonical record hashes. A changed
band needs a revision and fresh review.

## Regions and furniture

On page 1 expect a cover without a page number. On every later page require
exactly one footer in the measured bottom-right band, last nonblank line,
`Page N` with decimal `N` equal to the physical page number minus one. Collapse
horizontal spaces for this comparison only. Remove only that line. No bound
edition has a repeated running title. Never discard a first line by position
alone. Accept in word boxes and Layout lines only code points of Unicode general
categories L, M, N, P and S and the ASCII space. Reject any other code point,
including controls, format characters such as bidi marks, line and paragraph
separators, private use and unassigned code points, before any region, agreement
or ownership check. Reject an unexpected running header, footer, page-number
form or extra margin text.

Match each named region's entire heading at the start of its first page, after
furniture removal. Require `Consensus Guidance`, `Typographical Conventions`,
`Profile Definitions` and `Acknowledgements` in that order in the introductory
region. Ignore contents matches with dot leaders. A region runs to the next
verified opener. Ignore front matter and appendices when emitting nodes. Retain
the complete original privately. The served full text covers all numbered
sections and recommendations.

After the summary require `Appendix: CIS Controls v8 IG 1` followed on the next
line by `Mapped Recommendations`. Repeat for IG 2 and IG 3, then
`Appendix: CIS Controls v8` followed by `Unmapped Recommendations`. Repeat the
same sequence for v7. These lists overlap. Never count them as new items.
Require `Date`, `Version` and `Description` in the history header. History
supplies review context only.

## Two independent inventories

1. For each summary page require the complete header in its measured columns,
   `CIS Benchmark Recommendation` on the left and `Set Correctly` above `Yes`
   and `No` on the right. Consume it once, including its wraps. Read only
   numbers in the ID band. Bind title lines by row geometry even when they start
   above the number. A pair of `☐` cells and one terminal `(Automated)` or
   `(Manual)` mark a recommendation. A section has neither. Reject partial
   marks, mixed kinds, ambiguous row bounds and stray text. A number in a title
   continuation stays text.
2. Independently walk the main region. After `Recommendations`, start a numbered
   heading only in the opening band of the first content block of a page,
   including the block immediately below that region heading. Require the
   measured heading height and left edge, a complete
   [citation](frameworks-cis-benchmarks.md#identity-and-version-changes) and a
   nonempty title. Follow only same-style title wraps. An assessed heading ends
   in exactly one of the two suffixes above, followed by
   `Profile Applicability:` as the next nonblank line. A section has neither
   marker. Keep direct section prose until the next opener. A section may be
   empty. Reject either marker alone and an orphan continuation.
3. Require the same ordered `(citation, kind, assessment)` sequence from both
   walks. Compare the private recommendation total against the number of marked
   checklist rows. Validate normalized uniqueness, parent before child, active
   parent prefix and numeric sibling progression starting at one. A numeric gap
   is distinct from a missing body. Equal totals cannot excuse a substitution.
   Assign each line to one heading, field, direct section body or named
   exclusion. Unknown or multiple owners fail. One ownership pass decides each
   line's block kind; every later step, serialization included, consumes that
   result and never reclassifies a line. While a table is open at a page break,
   the first line of the next page must carry the measured continuation
   evidence, or be a verified heading opener, which closes the table after its
   last row passes validation; otherwise fail before any label recognition. Row
   spans are half-open and separated: a box touching or crossing a boundary
   shared by two rows fails. A page's leading fragment is every word, in any
   column, above its first row-owning cell; only a nonempty fragment continues
   the previous row. Assemble each row across pages first, then check its cells
   once: exactly one of each required cell. Take a fragment's extent from every
   box in it, in all columns. Bands that decide between kinds, such as row start
   and wrap indentation, must not overlap, and a value outside all of them
   fails.

Use
[page-local row boundaries](frameworks-cis-controls-rows.md#page-local-row-boundaries)
for GCP, AWS and each edition whose note selects this scan.

### Exceptions

Default to failure. No bound edition currently has a numbering or checklist-only
exception. Permit exceptions only through a reviewed edition profile change
pinned to the PDF digest and the exact ID, with physical page evidence and
neighboring IDs. Keep the rendered proof private. Require a synthetic regression
test for the accepted shape and a rejection test for any changed precondition.

- For a printed gap require the same neighbors in both walks. Skip only the
  missing number in sequence validation. Do not create a node.
- A checklist row without a body fails acceptance unless the reviewed exception
  names the row, its summary page and the body pages proving omission. Exclude
  exactly that row from the comparison and expected totals, verify the recorded
  surrounding sequence and require that its opener remains absent: reject the
  exception if the omitted citation is the first token of any line anywhere in
  the main region in either extraction mode, whatever the line's geometry or
  style. Never synthesize its text. A newly present body invalidates the
  exception. An extra body with no checklist row always fails.

No exception is approved for Ubuntu 24.04. The observed checklist mismatch needs
rendered review. Neither a missing profile heading nor a failed extraction
qualifies as a numbering exception.

## Field boundaries and serialization

For each bound edition apply the ordered field list in its profile. Match the
whole trimmed line including the colon in the measured field-label band and
style, outside code, tables and list continuations. A page break leaves the
field open. A new verified heading or the summary opener closes the node. Each
present label occurs once and has a nonempty value. Reject missing required
labels, empty values, reordering and unexplained labels.

| Label                     | GCP v5.0.1 | AWS v7.1.0 |
| ------------------------- | ---------- | ---------- |
| `Profile Applicability:`  | Required   | Required   |
| `Description:`            | Required   | Required   |
| `Rationale:`              | Required   | Required   |
| `Impact:`                 | Optional   | Optional   |
| `Audit:`                  | Required   | Required   |
| `Remediation:`            | Required   | Required   |
| `Default Value:`          | Optional   | Optional   |
| `References:`             | Required   | Required   |
| `Additional Information:` | Optional   | Optional   |
| `CIS Controls:`           | Required   | Required   |

Store the original heading without number or assessment suffix in private
`title_original`. Validate the ordered profile bullets (`Level 1` or `Level 2`)
and the heading assessment as typed parser values. Serialize them only in the
licensed body. `Assessment Status:` is the structural label for the suffix.
Store `Automated` or `Manual` without parentheses. The control's lifecycle
status remains `active`.

The UTF-8 `body` template below uses LF. Each placeholder stands for the
complete value without leading or trailing blank lines. Profiles use one `•`,
one space and the printed value per line. Omit an absent optional block
completely. Join consecutive retained blocks with exactly two LF bytes. Each
label and its value have one intervening LF. No initial or final LF,
placeholders or empty fields survive.

```text
Assessment Status:
<assessment>

Profile Applicability:
<profiles>

Description:
<description>

Rationale:
<rationale>

Impact:
<impact>

Audit:
<audit>

Remediation:
<remediation>

Default Value:
<default value>

References:
<references>

Additional Information:
<additional information>

CIS Controls:
<table>
```

### Prose, commands and tables

Classify boxes before joining lines. Match layout lines to word boxes on the
same page in reading order, requiring the same non-space characters. Reject
ambiguous matches. Give a complete table header and its measured cell bands
precedence over prose and literal text. Do not infer commands from punctuation,
prompts or the name of the containing field.

- A literal run uses the measured code line-height band and fixed-pitch grid.
  For each nonempty word require its width to equal the number of printed glyph
  cells times the profile pitch within tolerance. Its left edge must fall on a
  whole grid column from the measured block origin. Require the same grid on
  continuations. Pin narrow or single-word lines by their height and grid within
  the same block. Reject uncertain classification or an unexplained grid change.
  For AWS Foundations v7.1.0 only, freeze one mixed-font word under the parser's
  exact source SHA-256. On physical page 304 use zero-based Layout line 29, BBox
  block 15, line 1, word 0, box `(83.424, 522.493, 160.82, 531.682)`. Require 13
  scalars with `U+3001` only at zero-based offsets 4 and 8. Use the
  independently verified 9-point advance only there and ordinary pitch
  elsewhere. Require the entire Layout line to equal two leading spaces followed
  by its seven BBox words in order, separated by single spaces. Check every left
  edge, including later words, against the unchanged grid origin and pitch with
  the ordinary tolerance. Apply normal width, ownership and serialization
  checks. Require exactly one witness in the completed literal inventory. Reject
  missing, moved, repeated or altered evidence. Never infer widths from a
  failing word. Test each mismatch and the same geometry in another edition with
  invented data. Preserve each literal layout line after removing the common
  page margin, including indentation, internal spaces, escapes, continuations
  and blank lines. Never reflow or execute examples.
- For prose in one paragraph join wraps with one space. Use the measured
  vertical gap or a new paragraph block to start a paragraph, separated by two
  LF bytes. A page break alone never ends a paragraph. Keep list item boundaries
  as one LF. Preserve punctuation and hyphenation. Keep direct section prose
  under the same rules without field labels.
- Preserve tables as aligned layout text with the page margin removed. Keep
  column spacing, empty cells and row breaks. In `CIS Controls:` require
  `Controls Version`, `Control`, `IG 1`, `IG 2`, `IG 3` in separate measured
  header bands, allowing `Controls` above `Version`. Assign the centered version
  and IG cells by the vertical span of the entire control cell. Retain the first
  header. Drop a repeated header only on a verified continuation in the same
  bands. A cross-page row must have a single owner. Reject crossing cells or
  unowned marks. Never duplicate these values into `notes`, `tables` or edges.

Follow the [Controls row rules](frameworks-cis-controls-rows.md) for split
baselines and IG marks.

Join adjacent blocks of different types with two LF bytes. The
[chunker](frameworks-build.md#steps) splits the resulting body for retrieval
without changing the control boundary. No public assessment filter, schema
change or reuse of Controls implementation groups for profile levels.

## Further families

These observations guide new profiles. Their page ranges identify the Summary
Table. Do not inherit the priority editions' geometry or required fields.

- Azure Foundations (639–650) uses the cloud fields with varying optional
  sections. Workspace (240–248) has level prefixes and optional references and
  mappings. Microsoft 365 (600–613) has multiple E3/E5 profile entries and goes
  directly to change history.
- Kubernetes (296–305) qualifies levels by node role and uses
  `Appendix: Change Log`. Ubuntu 24.04 (972–995) includes server and workstation
  profiles. RHEL 8 STIG (1655–1695) adds `MITRE ATT&CK Mappings:`. Preserve
  these tables as private text. Debian 9 (420–427) uses Scored and Not Scored, a
  separate classification. Never translate them into automation status.

## Private acceptance

Follow
[private acceptance](frameworks-parsers.md#private-acceptance-before-enabling-a-parser).
Compare every opening, parent, field boundary, continuation, table and exclusion
with the rendered source. Verify literal examples line by line. Set
`expected_controls` only after independent review of all emitted nodes,
including sections. Never derive it at build time. Save the ordered pre-title
baseline privately and repeat on parser or extractor changes. Verify `pdf_text`
and `text_complete` for the selected source and one reviewed paraphrase per
node. Use invented fixtures in Git.
