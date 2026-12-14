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
Line overlap is zero. The history header top is 107.36 with columns [96.504,
122.508], [154.94, 199.064] and [340.63, 406.738]. The last history row ends on
page 319 at Layout 32, followed only by the verified footer. The history header
geometry applies to page 315 only.

All eight appendix lists close with complete rows in IG membership order; the
last ends on 314 at Layout 30, before the history opener. Appendix rows are
never emitted. Only the title wraps for 4.1 at `(299,37)`, `(302,37)` and
`(310,23)` and for 7.2.2 at `(305,17)` and `(313,31)` add a space after a
line-final hyphen; all other characters agree with the body title. Reject any
other hyphen-space wrap or character difference, and keep appendix rows out of
title normalization.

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
list items. These positions are regression witnesses for those rules: at
`(89,15,11)` the fragments are lines 0 and 1 and the wholly larger wrap on
Layout 16 is line 2. At `(218,21,10)` line 2 continues the payload. At
`(154,17,1)` lines 16 and 17 precede a fresh item on Layout 18.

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
