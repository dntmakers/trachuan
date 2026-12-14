# Azure Storage v2.0.1 PDF profile

Use `cisbenchazurestorage-v2-0-1-pdf`, revision 1. Bind only
`cisbenchazurestorage` v2.0.1 to its verified intake fingerprint; the cover date
is 2026-12-10. Physical pages start at one. Layout indexes count blank lines
from zero. BBox blocks and lines start at zero. Intervals are inclusive binary64
points unless marked as Layout positions. Apply the shared
[PDF profile](frameworks-cis-benchmarks-profile.md),
[Azure Foundations](frameworks-cis-azure.md) geometry and word ownership and the
[Compute](frameworks-cis-azure-compute.md) heading rules, with the differences
below.

## Regions and closure

Require 319 pages: contents 3–6, introduction 7–16 with anchors 11, 12, 15 and
16, main text 17–289, checklist 290–296, v8 appendix starts 297, 299, 302 and
305, v7 appendix starts 307, 308, 310 and 313, and history 315–319. No
footer-only page or main-text omission applies.

Content x spans [43.2, 540.184] on the cover and [72.024, 540.184] after it.
Content y spans [54.255, 747.936]; the header band is [0, 54.254999999999995].
Line overlap is zero. The 315 history header top is 107.36 with columns [96.504,
122.508], [154.94, 199.064] and [340.63, 406.738]. The main text ends on 289 at
Layout 30. The last history row ends on page 319 at Layout 32, followed only by
the verified footer.

All eight appendix lists close with complete rows in IG membership order; the
last ends on 314 at Layout 30, before the history opener. Appendix rows are
never emitted. Only the title wraps for 4.1 at `(299,37)`, `(302,37)` and
`(310,23)` and for 7.2.2 at `(305,17)` and `(313,31)` add a space after a
line-final hyphen; all other characters agree with the body title. Reject any
other hyphen-space wrap or character difference, and keep appendix rows out of
title normalization. On 297–314 partition appendix rows with the shared
page-local partition: inclusive title wrap gaps [0.41599999999994,
0.4500000000000455], row-start gaps [6.655999999999949, 8.819999999999993],
columns ID [77.184, 110.568], title [161.42, 467.312], Yes [485.98, 496.312] and
No [518.62, 528.952], cell-center deviation at most 0.5059999999999718 and
containment at most 1.4880000000000564, with no blank Layout line within or
between rows. Each row's ID must match its recommendation, its title lines
joined with one ASCII space must equal the body title except for the space after
the line-final hyphen at the five stated wraps, and the Yes and No cells must
each hold exactly one U+2610 word on one line; read the rows only for these
checks. On 297, 299, 302, 305, 307, 308, 310 and 313 the two-line appendix
opener is Layout 0–1 and the three-line column header Layout 2–4, so the first
row starts at Layout 5; on the other appendix pages the header is Layout 0–2 and
the first row starts at Layout 3. No empty Layout line falls before, inside or
after the opener or header. Every other non-footer line on 297–314 belongs to
one complete row, and each page's last row is followed only by empty Layout
lines and the verified footer; their number is not stated.

Stated positions are the Layout positions this profile names: the main end at
`(289,30)`, the last line on each appendix page 297–314 at Layout 51, 15, 48,
57, 16, 48, 57, 25, 52, 14, 41, 52, 34, 52, 57, 6, 51 and 30 in page order, the
appendix openers and headers, the last line on each history page at `(315,48)`,
`(316,48)`, `(317,42)`, `(318,46)` and `(319,32)`, the history opener and
headers, `(79,34)` and `(79,35)`, the list witnesses with their continuations,
the two unmarked Controls lines, the five appendix wraps and the subheads with
their neighbors. Check each fragment of each stated line on all its coordinates:
page, Layout index, block, BBox line, the raw BBox line rectangle, and each
fragment's full box, word count and every word's box and height in order,
compared exactly with binding constants measured from the source, as for the
subheads. Each stated position also keeps the role and tokens this profile gives
it, such as a list marker, a colon ending, a heading, a header or a blank; the
numbered markers at `(89,15)`, `(154,17)`, `(154,18)` and `(218,21)`, the only
ones at stated positions, keep their shape, not their numbers: fragment 0 is one
word, ASCII digits followed by one period and nothing else, any digit count and
a leading zero included as long as the pinned word box holds, and fragment 1
starts the payload, with the Layout tokens split on ASCII spaces equal to the
BBox words in order. The indent and the spaces after the marker are not stated;
they do not reach the output. A blank that shifts a stated position, a vertical
move, a block change or a changed role fails. Page-only positions keep their
page checks.

On 315 the history opener is Layout 0 and the Date, Version and Description
header Layout 1; on 316–319 the header is Layout 0 with top 60.66. Every other
non-footer line on 315–319 belongs to one complete row on its page, and no row
crosses a page. Exactly one empty Layout line separates the header from the
first row and each row from the next, except the four on Layout 6–9 between the
first two rows on 315; no blank falls inside a row, and each page's last row is
followed only by the verified footer. A row is one Date line in x [77.544,
138.276], one Version line in [152.42, 179.708] and one or more Description
lines in [212.45, 533.302]. Line and word heights each lie in
[13.379999999999995, 13.38000000000011]. Each history line's raw BBox line
rectangle equals the union of its word boxes exactly. On those line boxes,
consecutive Description lines of a row are [2.2199999999999704,
2.4600000000000364] apart; the first Description top is [16.500000000000014,
16.519999999999996] below the header bottom; each later row's first Description
top is [18.41599999999994, 18.57000000000002] below the previous row's last
Description bottom on that page, except exactly 50.46000000000001 between the
first two rows on 315. Date and Version centers lie within 0.12000000000000455
of the whole Description by the
[shared center formula](frameworks-cis-controls-rows.md#page-local-row-boundaries).

## Heading ownership

On pages 17–289 keep opening and candidate heights apart, as in Compute.
Openings and their wraps use exactly 15.654600000000002, [17.763479999999994,
17.76348000000001] and [17.7954, 17.795400000000008]. Scan the first family over
[15.65459999999996, 15.654600000000073] to include the unnumbered subheads. Drop
the Foundations 14.4504 family. Every numbered heading begins in the ordinary
opening block. No midpage opening, numbering gap or checklist omission applies.
Require the same ordered title tokens in the body and the checklist after
removing citation and assessment; no hyphen adjustment applies.

### Unnumbered subheads

Reuse the Compute subhead checks with these owners and `(page, Layout, block)`
positions. The nested owners 3.1 and 3.2 each have their own unmarked checklist
row.

| Section owners in order | Positions                                           |
| ----------------------- | --------------------------------------------------- |
| 2, 3, 3.1 and 3.2       | `(24,15,4)` `(25,14,5)` `(26,9,3)` `(52,9,3)`       |
| 4 through 7             | `(86,14,5)` `(91,15,4)` `(92,23,7)` `(93,31,7)`     |
| 8 through 11            | `(132,17,5)` `(133,14,5)` `(138,16,5)` `(159,14,5)` |
| 12 through 15           | `(162,16,4)` `(163,23,7)` `(164,14,5)` `(173,14,5)` |
| 16 through 19           | `(183,30,8)` `(279,11,4)` `(288,23,7)` `(289,23,7)` |

Each subhead is one multiword fragment alone at line 0 of its block b at x
72.024, with exactly three blank Layout lines before it and none after it.
Single-fragment proportional prose in block b−1 owns the Layout line four above
the subhead and in block b+1 the line directly below. Require exact Layout and
BBox tokens. Pin the owner, full boxes, word height and neighbor positions as
binding constants; the build never reads private measurement files. Consume each
once as a separate paragraph of direct section prose. Reject a new, missing,
moved or repeated subhead, a numeric start, an assessment, and any collision
with a checklist title, label, list, table or literal.

## Fields and styles

On pages 17–289, in the shared ten-field order (indexes from zero), only
Additional Information (8) is optional; require Impact (3), Remediation (5) and
Default Value (6) everywhere. A label has height [13.379999999999939,
13.38000000000011] and must be BBox line 0 of its block, in addition to the
shared width and colon checks. On page 79, Layout 35 in 3.2.7 has the width of
Additional Information and ends in a colon, but it is BBox line 1 of block 18
continuing Layout 34: keep it in the open field. No label exception applies.

The secondary proportional family has the single height 13.356000000000023. A
paragraph wrap gap is at most 4.314000000000078. Larger words occur inline or in
anchored wraps with signed gaps [1.0439999999999827, 4.314000000000078]; reject
isolated larger lines. Apply the Azure Foundations list ownership and
anchored-wrap rules, keeping the final constituent index for joined numbered
list items. These positions are regression witnesses for those rules. Each of
`(89,15)`, `(154,17)`, `(154,18)` and `(218,21)` starts a joined numbered item
of two fragments in one block: `(89,15)` in block 11 on lines 0 and 1, whose
wholly larger wrap on Layout 16 is line 2; `(154,17)` in block 1 on lines 16 and
17, followed by the fresh item `(154,18)` on lines 18 and 19; and `(218,21)` in
block 10 on lines 0 and 1, whose line 2 continues its payload. `(289,30)` is a
U+2022 list item, one fragment on block 11 line 0, and `(79,34)` is ordinary
proportional prose, one fragment on block 18 line 0.

On pages 17–289 every leading U+2022 is one fragment with exactly one following
ASCII space and an indent of 3, 4 or 5 spaces. Reject split markers and wider
spacing. Freeze the ordered marker inventory with the Azure page and Layout pair
encoding; there is no three-space subset.

## Small literal grids

On pages 17–289 apply the [shared word inventory](frameworks-cis-grids.md) with
origin 1 (83.424) only, pitch 5.4, signed left residual [-0.004000000000075943,
0.07600000000002183] and signed width residual [-0.004000000000047521,
0.07999999999998408]. No other origin or advance correction applies. Each
aligned line has one fragment, and every block is complete with consecutive BBox
and Layout indexes. Reject a change of origin, column, fragment ownership or
scalar spacing. Do not require a constant column offset. Serialize literal
Layout lines with zero margin.

## Tables

Use the shared page-local scan with the measured headers, blank separators and a
unique complete partition. Require every checklist recommendation row to wrap
and every cell to stay inside its title span. Require every terminal mapping to
have a complete header and one v8 row followed by one v7 row on the same page.
Reject any other shape.

| Measure       | Checklist                                     | Controls                                  |
| ------------- | --------------------------------------------- | ----------------------------------------- |
| Columns       | ID [76.224, 109.608], title [160.46, 470.156] | Control [153.02, 420.301]                 |
| Header center | shared                                        | 0.07499999999998863                       |
| Cell center   | shared                                        | 0.14999999999997726                       |
| Containment   | 0                                             | shared                                    |
| Wrap gap      | [0.30000000000001137, 0.4500000000000455]     | [0.25499999999999545, 0.5400000000000205] |
| Row-start gap | [15.416000000000054, 15.57000000000005]       | [8.48599999999999, 8.639999999999986]     |

The Controls header height is [13.379999999999995, 13.380000000000052] with
largest gap 0.44999999999998863. Version and Control Layout columns are [5, 7]
and [16, 87]. Keep IG header offsets 2, 2 and 3 and use 4.237500000000011 for
verified splits. Enable the unmarked Version plus Control rule with limit
2.7000000000000455. The lines with a deviation in (2.6999999999999886,
2.7000000000000455] must be exactly `(56,31)` and `(158,24)`; an extra, missing
or moved line fails. Keep ordinary adjacency; the smallest adjacent Control
deviation is 5.158000000000129. Test each bound and its first excluded neighbor,
and reject the unmarked limit outside its shape.

## Acceptance

Both sandboxed extractions agree byte for byte with these positions and the
independent checklist. The primary ran two independent renders of every page
after measurement; they agree byte for byte, every BBox word covers ink, and ink
outside word boxes is only Controls header fills, literal box outlines and the
footer rule. A separate sandboxed XML font pass confirms the literal, heading,
label and secondary families, that every label is BBox line 0 of its block, both
unmarked lines and the five appendix wraps. Test each changed precondition,
owner boundaries, exact serialization and rejection under another fingerprint.
