# AWS Compute Services v2.0.1 PDF profile

Use `cisbenchawscompute-v2-0-1-pdf`, revision 1. Bind only `cisbenchawscompute`
v2.0.1 to its verified intake fingerprint. The
[benchmark profile](frameworks-cis-benchmarks-profile.md),
[field rules](frameworks-cis-benchmarks-fields.md),
[row rules](frameworks-cis-controls-rows.md) and
[literal grids](frameworks-cis-grids.md) apply unchanged. This note holds only
the choices and measured limits of this edition. The constants live in
[`cis_benchmark_aws_compute.go`](../../internal/frameworks/parse/cis_benchmark_aws_compute.go).

## Choices

- Compare titles by their
  [ordered tokens](frameworks-cis-benchmarks-profile.md#two-independent-inventories).
- Use the page-local scan for the checklist and the Controls tables. Require a
  complete header on each page.
- Apply the ordinary alignment limit to every single Layout line and the split
  limit only to the verified two-line Controls shape. Leave the single-line
  Version and Control limit unset.
- Do not set the AWS Foundations flag. This edition has no mixed-font word and
  no advance correction.
- Keep every numbered section opening in the first content block of a page. No
  midpage opening, numbering gap, checklist-only row, auxiliary table or
  footer-only page is approved.
- The binding freezes the first page of each region. Regions, appendices and
  history follow the common order.

## Pins

The edition sets one [profile pin](frameworks-cis-profile-pins.md):

| Pin            | Set | Reason                                                      |
| -------------- | --- | ----------------------------------------------------------- |
| Field presence | Yes | Some recommendations omit a label the shared list requires  |
| Header bands   | No  | Every checklist title ends left of the printed `Yes` header |
| History limit  | No  | Every history cell is within the ordinary limit of its line |
| Field subhead  | No  | No line inside a field has a heading height                 |

The field-presence hash also covers the optional labels. The parse fails without
the pin. The hash stays provisional, and the edition unbound, until the
[rendered review](frameworks-cis-profile-pins.md#review-and-change) confirms
every absent label.

## Measured limits

All values are points in binary64, measured with the pinned reader over the
whole document. Each band is closed. Moving any end of a band inward, or
lowering any limit, to the next representable value makes the parse fail, except
for the paragraph gap and the adjacent-line distance, which are measured
directly.

| Region or line   | Horizontal        | Vertical                                                          |
| ---------------- | ----------------- | ----------------------------------------------------------------- |
| Page content     | [72.024, 540.184] | [53.964, 747.696]                                                 |
| Footer           | [501.58, 540.184] | [759.015, 769.05]                                                 |
| Numbered opening | 72.024 left edge  | Top edge [54.3738, 54.6762], or 103.2962 below the region heading |
| Checklist ID     | [76.224, 106.272] | Row geometry                                                      |
| Checklist title  | [160.46, 470.552] | Row geometry                                                      |
| Checklist `Yes`  | [480.58, 501.988] | Row geometry                                                      |
| Checklist `No`   | [515.86, 533.92]  | Row geometry                                                      |
| Controls Version | [84.864, 134.232] | Row geometry                                                      |
| Controls text    | [153.02, 421.888] | Row geometry                                                      |
| Controls IG 1    | [435.31, 458.302] | Row geometry                                                      |
| Controls IG 2    | [472.78, 495.652] | Row geometry                                                      |
| Controls IG 3    | [510.22, 532.972] | Row geometry                                                      |

| Limit            | Checklist                                | Controls                                  |
| ---------------- | ---------------------------------------- | ----------------------------------------- |
| Wrap gap         | [0.41599999999994, 0.45000000000001705]  | [0.25100000000009004, 0.5549999999999784] |
| Row-start gap    | [15.416000000000054, 17.696000000000026] | [8.489999999999895, 8.6400000000001]      |
| Cell center      | 0.5190000000000055                       | 0.14999999999997726                       |
| Cell containment | 1.4880000000000564                       | 0                                         |
| Header center    | 0                                        | 0.0749999999998181                        |

| Limit                                 | Value               |
| ------------------------------------- | ------------------- |
| Ordinary alignment                    | 2.7000000000000455  |
| Two-line Controls split               | 4.237500000000011   |
| Closest adjacent Controls lines       | 5.1580000000000155  |
| Wrapped Controls header gap           | 0.4499999999999318  |
| Heading wrap gap                      | 3.3565200000000033  |
| Paragraph gap                         | 4.530000000000086   |
| Word baselines within one line        | 0.33600000000001273 |
| Vertical overlap of neighboring lines | 0.03599999999999426 |

Require Controls Layout columns 5 to 11 for Version and 16 to 87 for text, and
IG mark offsets of 2, 2 and 3 from their own page header. Use the shared line
heights: small literals [9.188999999999965, 9.189000000000078], prose
[10.034999999999968, 14.652000000000044] and three heading families near
15.6546, 17.76348 and 17.7954.

## Small literal grid

The pitch is 5.4 points. Use origins 0 and 1. Reject origin 2.

| Origin | Position | Left residual                                | Width residual                                |
| ------ | -------- | -------------------------------------------- | --------------------------------------------- |
| 0      | 83.184   | [-0.004000000000019099, 0]                   | [-2.842170943040401e-14, 0.02600000000002467] |
| 1      | 83.424   | [-0.004000000000075943, 0.07600000000002183] | [-0.004000000000047521, 0.07999999999998408]  |

One literal line can consist of several boxes from separate blocks. Check each
word against the same origin and keep the Layout line, with its indentation and
internal spaces, exactly once. The
[structural inventory](frameworks-cis-grids.md#structural-inventory) covers
every box.

## Nested list markers

A list item can sit under another item with its own marker farther right. Treat
both levels as list items under the common rule: one LF before each item, the
marker, one space and the text. The body does not record the nesting depth.

## Tests and remaining gates

Tests use invented pages. They cover the pinned omission and its unpinned,
moved, extra and reappearing forms, every limit above with its first excluded
neighbor, a literal line made of several boxes, and nested markers.

Before the binding merges:

- finish the rendered review of every absent label and every exclusion, and
  confirm that the other three pins are not needed;
- compare openings, continuations, literal lines and tables with the rendered
  pages;
- replay the private baseline and the editions bound earlier with identical
  records.
