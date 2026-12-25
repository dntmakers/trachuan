# CIS Benchmarks profile pins

This note adds to the [PDF profile](frameworks-cis-benchmarks-profile.md).

A pin is a reviewed constant in one edition's profile that admits one source
shape the common rules reject. The pins are the
[field-presence hash](frameworks-cis-benchmarks-fields.md#field-presence-pin),
[checklist header bands](frameworks-cis-controls-rows.md#separate-checklist-header-bands),
the [history alignment limit](#history-alignment-limit) and
[subheads inside a field](#subheads-inside-a-field). A pin applies only through
the binding of its edition and source SHA-256. Never retry a parse with a pin
added or removed.

| Pin            | Absent                          | Moved or changed source                       | Stale after a reader change               |
| -------------- | ------------------------------- | --------------------------------------------- | ----------------------------------------- |
| Field presence | The missing required label      | A different mask or ordinal changes the hash  | The recomputed hash differs               |
| Header bands   | A title cell crosses `Yes`      | A header or mark word lies outside its band   | A word lies outside its band              |
| History limit  | An ambiguous baseline           | A cell is off its line or two lines merge     | A cell is off its line or two lines merge |
| Field subhead  | A heading-height line in a body | The line, owner, field or neighbor mismatches | The pin is not consumed                   |

Every case in the table fails the whole parse with a generic error and no
partial output. A pin is extra when its edition parses without it. In private
acceptance remove each pin, and each subhead entry, one at a time and require
the parse to fail. Delete a pin whose removal still passes.

## Review and change

Before a pin merges, an independent reviewer who neither measured the edition
nor wrote its profile checks every omitted field, in-field subhead and excluded
line it relies on against rendered pages. Extraction alone is not proof. Record
the reviewer, date and result for each entry privately. An unconfirmed entry
blocks the binding.

Never edit a pin of a merged binding in place. A changed pin needs a new parser
revision, a fresh rendered review and a new private baseline. Keep earlier
revisions readable where sealed recipes name them. A pin may change under
revision 1 only until its binding merges.

## Editions already bound

The pins leave the eight editions bound before them unchanged: GCP Foundation,
AWS Foundations, OCI Foundations and Azure Foundations, AI and ML, Compute,
Database and Storage. Their profiles set no pin and keep their revisions. Before
code that adds or changes pin support merges, replay all eight through the
pinned reader. Require canonical records and recipe hashes byte-identical to
their private baselines. Any difference stops the change; do not accept it as a
new baseline.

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
limit; an edition that needs no larger value sets no pin.

The pin changes no other history check: the opener, header words, columns,
character checks and footer stay required, and no history text is emitted. Test
the bound and the next larger deviation, a Date cell between two wrapped lines,
two merged lines, the same geometry on a page before the history opener, a value
at or below the ordinary limit, a nonfinite value and the same page without a
pin.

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
- the full line box, word count and every word box;
- the previous and next content lines: Layout index, block, line, box and kind.
  The previous line may be the label of the open field.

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

Test a change to each pinned value, another owner or field, a missing and a
repeated line, a second unpinned line at the same height, a checklist-title
collision, exact serialization as the first and as a later paragraph, and
rejection under another binding.
