# AWS Storage Services v1.0.1 PDF profile

Use `cisbenchawsstorage-v1-0-1-pdf`, revision 1. Bind only `cisbenchawsstorage`
v1.0.1 to its verified intake fingerprint. Intervals are inclusive binary64
points unless marked as Layout positions. Apply the shared
[PDF profile](frameworks-cis-benchmarks-profile.md) and the
[page-local scan](frameworks-cis-controls-rows.md#page-local-row-boundaries) to
the checklist and Controls tables. The profile constants live in
`cis_benchmark_aws_storage.go` and `cis_benchmark_aws_storage_subheads.go`; the
bounds test states every one as a literal.

This edition does not inherit an exception from AWS Foundations or Azure
Storage. It has no numbering gap, checklist omission, mixed-advance literal,
auxiliary table or section subhead.

## Inventories

Compare body and checklist titles as ordered tokens, as the shared
[inventory rule](frameworks-cis-benchmarks-profile.md#two-independent-inventories)
describes. Both inventories agree in citation, order, assessment and title. No
exception applies.

## Pins

| Pin            | Reason in this edition                                          |
| -------------- | --------------------------------------------------------------- |
| Field presence | Recommendations omit required labels, in several combinations   |
| Field subhead  | One unnumbered line at a heading height inside a recommendation |

The
[field-presence hash](frameworks-cis-benchmarks-fields.md#field-presence-pin)
covers every node. The first label, the last label and at least one label
between them stay required.

The one [field subhead](frameworks-cis-profile-pins.md#subheads-inside-a-field)
comes first in its field: the previous content line is the label of the open
field and the next is proportional prose. One blank Layout line precedes it and
none follows. Emit it as the first paragraph of that field.

The checklist needs no separate header bands, because no title reaches the `Yes`
column. The history needs no limit of its own, because every cell lies within
the ordinary alignment limit. Setting either pin fails the parse.

A field label may be the last content line of a page. Its content then starts on
the next page. This is the ordinary field rule, not an exception.

## Literals

Use the shared [small grid](frameworks-cis-grids.md) with a 5.4-point pitch and
origin index 1 only, 83.424 points. Origins 0 and 2 have no word in this edition
and stay unset. The literal height is [9.188999999999965, 9.189000000000078] and
the Layout margin is zero.

| Residual | Interval                                     |
| -------- | -------------------------------------------- |
| Left     | [-0.004000000000075943, 0.04600000000004911] |
| Width    | [-0.004000000000019099, 0.07999999999998408] |

## Text and headings

Openings use the heights 15.654600000000002, [17.763479999999994,
17.76348000000001] and [17.7954, 17.795400000000008] at x 72.024. Do not widen
them for the subhead. Prose and labels share the height range
[10.034999999999968, 14.652000000000044].

| Limit                  | Value               |
| ---------------------- | ------------------- |
| Box baseline deviation | 0.33600000000001273 |
| Line overlap           | 0                   |
| Title wrap gap         | 3.2565199999999948  |
| Paragraph wrap gap     | 4.121999999999957   |
| Ordinary alignment     | 2.7000000000000455  |

## Tables

| Limit                 | Checklist                                 | Controls                                  |
| --------------------- | ----------------------------------------- | ----------------------------------------- |
| Header center         | 0                                         | 0.07500000000001705                       |
| Cell center           | 0.5640000000000782                        | 0.15000000000009095                       |
| Cell containment      | 1.608000000000061                         | 0                                         |
| Wrap gap within a row | [0.4199999999999591, 0.44999999999998863] | [0.25499999999999545, 0.5400000000000773] |
| Gap to the next row   | [15.419999999999987, 17.71999999999997]   | [8.489999999999952, 8.639999999999986]    |

Require the complete Controls header on each page, with height
[13.379999999999939, 13.380000000000052] and a wrap gap of at most
0.45000000000001705. The version text starts at Layout positions 5 to 7 and the
control text at 16 to 87. The IG marks sit 2, 2 and 3 positions after their own
header. Require one U+25CF per occupied slot.

Use the split limit 4.237500000000068 only for the verified two-line shape. The
smallest maximum deviation between adjacent independent lines is
5.159999999999968, above both limits. This edition has no
[single-line limit](frameworks-cis-controls-rows.md#version-and-control-on-one-line).

## Measurement and proof

Measure from two separate runs of the pinned reader. Each nonzero limit is the
exact value at which the parse stops producing the same records: moving it one
binary64 step tighter, or one position for a Layout interval, changes the result
or fails. The adjacent-line value is measured directly over the Controls rows.

Before the binding merges, require privately:

- identical records from both extraction runs;
- a failed parse with each pin removed in turn;
- the independent
  [rendered review](frameworks-cis-profile-pins.md#review-and-change) of every
  absent label, the subhead and every excluded line;
- byte-identical replay of every edition bound earlier.

The pinned values are provisional until that review passes. Test with invented
pages only: several omission combinations and one changed label in each, the
subhead with its owner, field, box, word hash and neighbor changed, a label at
the end of a page with and without content after it, every bound and the first
excluded value on each side.
