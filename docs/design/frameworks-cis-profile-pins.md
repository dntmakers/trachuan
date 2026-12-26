# CIS Benchmarks profile pins

This note adds to the [PDF profile](frameworks-cis-benchmarks-profile.md).

A pin is a reviewed constant in one edition's profile that admits one source
shape the common rules reject. The pins are the
[label-line hash](frameworks-cis-label-lines.md#label-line-pin), the
[field-presence hash](frameworks-cis-benchmarks-fields.md#field-presence-pin),
[checklist header bands](frameworks-cis-controls-rows.md#separate-checklist-header-bands),
the [history alignment limit](#history-alignment-limit) and
[subheads inside a field](#subheads-inside-a-field). A pin applies only through
the binding of its edition and source SHA-256. Never retry a parse with a pin
added or removed.

`cisBenchmarkProfileMatches` in
[`cis_benchmark_binding.go`](../../internal/frameworks/parse/cis_benchmark_binding.go)
enforces the binding. A known digest accepts only its own profile, unchanged.
Any set pin counts as an edition flag there, so a profile with a pin fails under
an unlisted digest even when another constant differs from the bound profile.
Every binding whose source has label lines sets the label-line hash. One test
over all known bindings holds a literal table of the other pins each may set:

| Binding             | Pins                                        |
| ------------------- | ------------------------------------------- |
| AWS Compute v2.0.1  | Field presence                              |
| AWS Database v2.1.1 | Field presence, header bands, history limit |
| AWS Storage v1.0.1  | Field presence, field subhead               |
| Every other binding | No other pin                                |

Fail when a bound edition sets a pin outside its row or lacks one in it. A row
whose edition is not bound yet is not checked. For each pin also reject the
bound profile, and a copy with one other constant changed, under an unlisted
digest and under another edition's digest.

## Failures

| Pin            | Absent                          | Moved or changed source                       | Stale after a reader change               |
| -------------- | ------------------------------- | --------------------------------------------- | ----------------------------------------- |
| Field presence | The missing required label      | A different mask or ordinal changes the hash  | The recomputed hash differs               |
| Header bands   | A title cell crosses `Yes`      | A header or mark word lies outside its band   | A word lies outside its band              |
| History limit  | An ambiguous baseline           | A cell is off its line or two lines merge     | A cell is off its line or two lines merge |
| Field subhead  | A heading-height line in a body | The line, owner, field or neighbor mismatches | The pin is not consumed                   |
| Label lines    | A label line without a review   | A new, missing or moved label line            | The recomputed hash differs               |

Every case in the table fails the whole parse with no partial output. A failure
of the pin's own check, a malformed value or a missing witness has one fixed
error per pin. No error carries a citation, position or publisher text. Failures
that an existing rule finds keep that rule's error.

| Pin            | Error                               | Witness the parser requires                             |
| -------------- | ----------------------------------- | ------------------------------------------------------- |
| Field presence | `invalid benchmark field inventory` | At least one missing required label                     |
| Header bands   | `invalid benchmark header bands`    | A title box past the left edge of the `Yes` header band |
| History limit  | `invalid benchmark history limit`   | The largest deviation within a line equals the pin      |
| Field subhead  | `invalid benchmark field subhead`   | Every entry consumed once, in order                     |
| Label lines    | `invalid benchmark label inventory` | At least one label line                                 |

The witness makes an extra pin fail in every parse. The history witness also
rejects a limit looser than the source needs. In private acceptance still remove
each pin, and each subhead entry, one at a time and require the parse to fail.

## Review and change

Before a pin merges, an independent reviewer who neither measured the edition
nor wrote its profile checks its evidence against rendered pages:

- Field presence: every absent label in the private list, required and optional,
  is absent on the page, and no unlabeled text stands in its place.
- Header bands: every title that crosses the left edge of the `Yes` header band
  is title text of its own row, and that row's checkboxes are in their columns.
- History limit: every cell farther from its line's center than the ordinary
  limit belongs to the row that the Layout line gives it.
- Field subhead: every entry is a subhead inside that field, not a numbered
  heading, label or list item.
- Label lines: every entry and every line of the font list belongs to its open
  field, by the [label-line review](frameworks-cis-label-lines.md#review).
- Every excluded line is furniture.

Extraction alone is not proof. Record the reviewer, date and result for each
entry privately. An unconfirmed entry blocks the binding.

Never edit a pin of a merged binding in place. A changed pin needs a new parser
revision, a fresh rendered review, a new private baseline, a fresh parse and
recipe, and a new release ID. The
[grid note](frameworks-cis-grids.md#revision-and-proof) owns the rule for sealed
prior recipes. Adding the label-line hash to a bound edition for the first time
is not such an edit; its
[revision rule](frameworks-cis-benchmarks-profile.md#binding-and-measurements)
applies. `readableParseBinding` in
[`steprecipe/parse.go`](../../internal/frameworks/steprecipe/parse.go) lists the
readable prior revisions per binding ID; add the superseded revision there in
the same change. A pin may change under revision 1 only until its binding
merges.

## Editions already bound

The field-presence, header-band, history and subhead pins leave the eight
editions bound before them unchanged: GCP Foundation, AWS Foundations, OCI
Foundations and Azure Foundations, AI and ML, Compute, Database and Storage.
Their profiles set only the label-line hash. Before code that adds or changes
pin support merges, replay every bound edition through the pinned reader.
Require canonical records and recipe hashes byte-identical to their private
baselines. Only this replay proves byte identity; tests on invented pages do
not. Any difference stops the change, except in an edition whose new revision a
design note states in advance, such as the
[GCP revision 4](frameworks-cis-label-lines.md#revisions). Do not accept any
other difference as a new baseline.

## History alignment limit

Use this pin when a Date and Version cell shares a Layout line with one wrapped
Description line and sits farther from that line's center than the edition's
ordinary alignment limit allows. AWS Database v2.1.1 needs it.

The pin is one distance in points. On every page from the history opener to the
end of the document, use it wherever the reader applies the ordinary limit:
cells of one Layout line lie within the limit of their shared center, and
adjacent Layout lines do not. Use the ordinary limit on every other page.
Measure the largest deviation within a line and the smallest maximum deviation
between adjacent lines, both over the whole history region. Pin the first value
and require it to be below the second. Require a finite value above the ordinary
limit. The parser computes the largest deviation within a line again and
requires it to equal the pin exactly.

The pin changes no other history check: the opener, header words, columns,
character checks and footer stay required, and no history text is emitted. Test
the bound and the next larger deviation, a Date cell between two wrapped lines,
two merged lines, a pin above the largest deviation, the same geometry on a page
before the history opener, a value at or below the ordinary limit, a nonfinite
value and the same page without a pin.

## Subheads inside a field

Use this pin for an unnumbered line at a heading height inside an open field of
a recommendation. AWS Storage v1.0.1 needs it. Section subheads in the Azure
service editions and the
[OCI subheading](frameworks-cis-oci.md#audit-subheading) keep their own rules. A
profile may not combine this pin with the Azure section subheads.

Each entry pins these values as binding constants, in document order:

- the owner's node ordinal and the zero-based position of the open field;
- the physical page, Layout index, BBox block and count of blank Layout lines
  before and after the line;
- the full line box and word count in the clear, and one lower-case SHA-256 over
  the word boxes;
- the previous and next content lines: Layout index, block, line, box and kind.
  The previous line may be the label of the open field.

For the word-box hash take the words in line order without separators. Encode
each box as `xmin`, `ymin`, `xmax` and `ymax`, each the unsigned big-endian
64-bit integer of `math.Float64bits`. Reject a nonfinite coordinate. Single word
boxes in Git would let someone test each word alone against font widths; with
the hash a guess must fit the whole line. Keep the boxes themselves with the
private baseline.

Accept the line only when every value matches and the line is one fragment,
alone in its block at line 0, with at least two words, at the measured heading
left edge. Require identical Layout and BBox tokens. Reject a numeric start, a
terminal assessment, a final colon, a list marker, and a title equal to any
checklist title under the
[title-token rule](frameworks-cis-benchmarks-profile.md#two-independent-inventories).
Select the entry while assigning line ownership, before the common heading
check. Do not widen an opening height band to admit the line, and do not use its
height to accept any other line.

Consume each entry once and in order. Fail on an entry left over, a second
match, or any other heading-height line that the opening rule does not accept.
The line opens no node, closes no field and is not a label. Serialize it as its
own paragraph of the open field: two LF bytes separate it from adjacent content,
and one LF follows the field label when it comes first.

Test a change to each pinned value and to one coordinate of one word, another
owner or field, a missing and a repeated line, a second unpinned line at the
same height, a checklist-title collision, exact serialization as the first and
as a later paragraph, and rejection under another binding.
