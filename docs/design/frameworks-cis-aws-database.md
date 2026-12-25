# AWS Database Services v2.1.1 PDF profile

Use `cisbenchawsdatabase-v2-1-1-pdf`, revision 1. Bind only
`cisbenchawsdatabase` v2.1.1 to its verified intake fingerprint. Apply the
shared [PDF profile](frameworks-cis-benchmarks-profile.md),
[field rules](frameworks-cis-benchmarks-fields.md),
[page-local rows](frameworks-cis-controls-rows.md) and
[literal grid](frameworks-cis-grids.md), with the constants and
[pins](frameworks-cis-profile-pins.md) below. The profile in
[`cis_benchmark_aws_database.go`](../../internal/frameworks/parse/cis_benchmark_aws_database.go)
owns the region pages and every value this note does not state. All values are
binary64 points from the top left, measured with the pinned reader.

The profile sets no edition flag. It uses neither the AWS Foundations mixed-font
witness nor the single-line Controls limit, and it has no numbering, omission or
empty-page exception.

## Regions and headings

The document has the common region order, all eight Controls appendices and a
change history that ends the document. Every page after the cover has the normal
footer. Outside the footer every word box after the cover lies in x [72.024,
540.220003] and y [54.06, 748.296].

Every numbered heading opens a page, in the common first block. No section opens
midpage and no unnumbered line has a heading height. The first heading top is
103.2962 and later tops fall in [54.3738, 54.6762]. Heading lines use exactly
15.654600000000002, [17.763479999999994, 17.76348000000001] and [17.7954,
17.795400000000008]. A title wrap starts at most 3.2565199999999948 below the
previous line. Set the title-token comparison: checklist and body titles have
the same tokens for every node. A section may be empty.

## Pins

The edition sets three pins. Each one admits a single source shape, and the
parse fails without it.

| Pin            | Value                                                         | Source shape                                                                  |
| -------------- | ------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| Field presence | One SHA-256 in the profile                                    | At least one recommendation omits a label the shared list requires            |
| Header bands   | `Yes` [480.46, 501.868], `No` [515.86, 533.92]                | A checklist title passes the left edge of the printed `Yes` header            |
| History limit  | 2.9399999999999977, below the adjacent-line 3.900000000000091 | A Date and Version cell sits between two wrapped lines of its own Description |

The field-presence hash covers every node, so this note does not say which
recommendation or label it concerns. The readable list stays in the private
`field-presence.json`. The edition needs no subhead pin.

## Text and literals

Proportional text heights lie in [10.034999999999968, 14.652000000000044]. The
label height uses the same band, because a list marker and its text differ in
height on one line; the exact label widths and left edge 72.024 decide a label.
The paragraph gap is 4.163999999999987, the largest gap inside one block; every
gap near it is a line wrap.

Some fields hold a bold line that stands alone without a number. It has the
height of body text and labels, 13.38, so it is prose and not a
[subhead](frameworks-cis-profile-pins.md#subheads-inside-a-field). The word
boxes carry no font weight. Such a line keeps its place and its own line in the
field.

Where the reader puts the wrapped lines of one paragraph in two blocks, the
shared
[paragraph rule](frameworks-cis-benchmarks-fields.md#prose-commands-and-tables)
starts a new paragraph at the second block. The body then differs from the page
by one paragraph break; no text is lost or reordered.

Small literals have heights in [9.188999999999965, 9.189000000000078] and a
5.4-point pitch. They use origins 1 and 2 of the shared grid:

| Origin     | Signed left residual                          | Signed width residual                         |
| ---------- | --------------------------------------------- | --------------------------------------------- |
| 1 (83.424) | [-0.004000000000075943, 0.07600000000002183]  | [-0.004000000000019099, 0.07999999999998408]  |
| 2 (118.94) | [-2.842170943040401e-14, 0.07999999999998408] | [-5.684341886080802e-14, 0.08000000000004093] |

No advance correction and no larger literal applies. The profile binds the
structural inventory of all literal words.

## Tables

Use page-local scans for checklist and Controls pages. With the header bands
set, the checklist row bands are ID [76.224, 106.272], title [160.46, 480.572],
`Yes` checkbox [485.98, 496.312] and `No` checkbox [518.74, 529.072].

| Limit         | Checklist                                | Controls                                  |
| ------------- | ---------------------------------------- | ----------------------------------------- |
| Wrap gap      | [0.41599999999994, 0.4500000000000455]   | [0.25099999999997635, 0.5550000000000068] |
| Row-start gap | [15.416000000000054, 17.730000000000018] | [8.48599999999999, 8.639999999999986]     |
| Header center | 0                                        | 0.060000000000172804                      |
| Cell center   | 0.5640000000000782                       | 0.15000000000009095                       |
| Containment   | 1.6079999999999472                       | 0                                         |

The ordinary alignment limit is 2.7000000000000455 and also holds for a line
with only Version and Control. Verified splits use 4.237500000000068. The
smallest deviation of independent adjacent Control lines is 5.158000000000129.
IG slot offsets from their headers are 2, 2 and 3. The Control column ends at
421.148.

## Acceptance

Two separate extractions of the verified file give byte-identical canonical
records. Moving any measured bound inward to the next representable value
rejects the source or changes a record. The exceptions are the page header edge
and the smallest adjacent-line deviation, which the profile check uses, the two
nominal grid origins, whose residual intervals carry the limit, and the line
overlap, which is the measured maximum within binary64 rounding. A second reader
of the raw word boxes derives the same field-presence hash. In a render of every
page each word box covers ink, and all other ink in the main region is table
fill, a literal box outline or a rule.

Tests use invented pages only. They cover each pin and its rejections, each
bound and its first excluded neighbor, the grid residuals, empty sections and
rejection under another fingerprint.
