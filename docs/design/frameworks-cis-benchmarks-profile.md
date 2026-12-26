# CIS Benchmarks PDF profile

Apply these common rules to each bound edition. The tables give GCP Foundation
v5.0.1 and AWS Foundations v7.1.0 values. Edition notes provide other values and
any approved exceptions, including the [OCI profile](frameworks-cis-oci.md) and
[Azure profile](frameworks-cis-azure.md). The
[edition inventory](frameworks-cis-benchmarks.md#edition-inventory) owns
registry values. The [licensed parser contract](frameworks-parsers.md) owns
selection, extraction bounds, failure handling and private baselines. Use only
hash-verified PDF bytes. The Controls XLSX parser reads safeguards and cannot
identify benchmark sections.

## Binding and measurements

Use one [binding](../../internal/frameworks/parse/parse.go) per edition,
`<code>-<version with dots replaced by hyphens>-pdf`, with revision, exact
edition pair, file SHA-256, `text`/`pdf`, `Layout` and `BBox`. Resolve every
identity by the [binding rules](frameworks-cis-binding.md). Share the state
machine. Run both adapter modes sequentially. Use word boxes to assign regions
and lines and layout text to preserve literal spacing. Follow the
[table profiles](frameworks-parser-profiles-tables.md) for geometry checks. All
43 files yielded text. No OCR fallback. A missing region, ambiguous match or
exceeded [budget](budgets.md#pipeline) fails the parse.

**Exploration only.** All page numbers in this note are inclusive physical PDF
pages observed with `pdftotext -layout` 26.12.0. Before accepting any edition
remeasure every region, field, band and boundary through the pinned sandboxed
[build adapter](frameworks-parsers.md). Review differences against rendered
pages. Update the profile before enabling a changed boundary.

| Region                                | GCP     | AWS Foundations |
| ------------------------------------- | ------- | --------------- |
| Cover                                 | 1       | 1               |
| `Terms of Use`                        | 2       | 2               |
| `Table of Contents`                   | 3–6     | 3–6             |
| `Overview` through `Acknowledgements` | 7–16    | 7–17            |
| `Recommendations`                     | 17–365  | 18–415          |
| `Appendix: Summary Table`             | 366–373 | 416–423         |
| Controls appendices                   | 374–397 | 424–444         |
| `Appendix: Change History`            | 398–399 | 445             |

Store private measurements and rendered-page review evidence with the baseline
at `FRAMEWORKS_WORK_DIR/cis/<code>/<version>/<source-sha256>/`. Record page
dimensions, anchor windows, column cuts, line heights, indentation, fixed pitch,
paragraph gaps and tolerances in `geometry.json`. Use points from the top left.
Freeze only reviewed structural constants in the fingerprint-bound parser. The
build never reads acceptance files. `TestCISBenchmark_Geometry` uses invented
boxes at, inside and outside each bound. Private acceptance reruns the real
binding against every page and compares the canonical record hashes.

A parser revision names the records that a binding emits for its source. Raise
it when any of those records changes. A changed band needs fresh review and a
new revision. A change that can only turn a successful parse into a failure
keeps the revision. So does a change to a shared rule that leaves every field a
binding emits as it was. For both, a private replay must prove the records and
the recipe hash byte-identical. It covers every bound edition with the pinned
reader, on the code that merges. A field outside the canonical record needs its
own comparison.

An edition can carry reviewed constants that admit one source shape these rules
reject. [Profile pins](frameworks-cis-profile-pins.md) owns their common rule,
the history alignment limit and subheads inside a field.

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
form or extra margin text. Verify the
[Azure footer-only page](frameworks-cis-azure.md#footer-only-page) before
excluding it.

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
Require `Date`, `Version` and `Description` in the history header for every
edition except
[Azure AI and ML v1.0.0](frameworks-cis-azure-aiml.md#regions-and-closure),
which ends after the last v7 appendix and a terminal footer. History supplies
review context only.

## Two independent inventories

[Azure Compute v2.0.1](frameworks-cis-azure-compute.md#heading-ownership) adds
one verified midpage section opening, an exact inventory of unnumbered subheads
and a title-token comparison.
[Azure Database v2.0.1](frameworks-cis-azure-database.md#heading-ownership) and
[Azure Storage v2.0.1](frameworks-cis-azure-storage.md#heading-ownership) each
reuse the subhead rule with their own inventory and the title-token comparison.
Keep the ordinary rules everywhere else.

Compare titles by the title-token setting of the profile. When set, remove the
citation and the assessment, split both titles at ASCII spaces and line breaks,
and require the same case-sensitive tokens in the same order for every node.
Reject any difference, including a hyphen at a wrap; an adjustment needs its own
reviewed rule. Set it for Azure Compute, Azure Database and Azure Storage, which
already compare tokens, and for every edition bound after them. Azure AI and ML
keeps its own title check. GCP, AWS Foundations, OCI and Azure Foundations leave
the setting off until their next revision. A test over all bindings rejects any
other binding that leaves it off.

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
for GCP, AWS Foundations and each edition whose note selects this scan.

### Exceptions

The [Azure field and page exceptions](frameworks-cis-azure.md) change no
numbering.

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

Field labels, boundaries, serialization, prose, commands and tables follow
[field boundaries and serialization](frameworks-cis-benchmarks-fields.md).

## Further families

See the [inventory observations](frameworks-cis-benchmarks.md#further-families)
before profiling another family.

## Private acceptance

Follow
[private acceptance](frameworks-parsers.md#private-acceptance-before-enabling-a-parser).
Compare every opening, parent, field boundary, continuation, table and exclusion
with the rendered source. Verify literal examples line by line. Complete the
independent rendered review of every [pin](frameworks-cis-profile-pins.md) and
exclusion before the binding merges. Set `expected_controls` only after
independent review of all emitted nodes, including sections. Never derive it at
build time. Save the ordered pre-title baseline privately and repeat on parser
or extractor changes. Verify `pdf_text` and `text_complete` for the selected
source and one reviewed paraphrase per node. Use invented fixtures in Git.
