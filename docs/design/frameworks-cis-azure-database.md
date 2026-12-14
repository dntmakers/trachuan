# Azure Database v2.0.1 PDF profile

Use `cisbenchazuredatabase-v2-0-1-pdf`, revision 1. Bind only
`cisbenchazuredatabase` v2.0.1 to its verified intake fingerprint. Physical
pages start at one. Layout indexes count blank lines from zero. BBox blocks,
lines, checklist data rows and field indexes start at zero. Apply the shared
[PDF profile](frameworks-cis-benchmarks-profile.md),
[Azure Foundations](frameworks-cis-azure.md) word ownership and the
[Compute](frameworks-cis-azure-compute.md) heading rules, with the differences
below.

## Regions and closure

Require 220 pages: cover 1, terms 2, contents 3–5, introduction 6–15 with
anchors 10, 11, 14 and 15, main text 16–195, checklist 196–200, appendix starts
201, 202, 205, 208, 209, 210, 212 and 215, and history 216–220. Verify every
normal footer. No empty-page exception. Every word box outside the footer lies
in x [43.2, 540.184] and y [54.06, 747.216], and every footer word in x [501.58,
540.184] and y [759.015, 769.05]; a box outside fails. Section 14 ends on 195 at
Layout 33, block 12, line 1. The last appendix ends on 215 at Layout 25. Require
the final history header on 220 at Layout 0, then a complete three-column row on
Layout 2–4. After each of these three ends only the verified footer may follow.

Stated positions are the Layout positions this profile names: the ends on 195,
215 and 220, the last line on each history page at `(216,49)`, `(217,44)`,
`(218,52)`, `(219,48)` and `(220,4)`, the history opener and headers, the page
41 grid lines, page 45 Layout 14–16, the omission rows on 199 and 200, page 190
Layout 0–24 and the subheads with their neighbors and preceding blanks. Check
each fragment of each stated line on all its coordinates: page, Layout index,
block, BBox line, the raw BBox line rectangle, and each fragment's full box,
word count and every word's box and height in order, compared exactly with
binding constants measured from the source, as for the subheads. A stated blank
line is an empty Layout line with no fragment. Each stated position also keeps
the role and tokens this profile gives it, such as a list marker, a colon
ending, a heading, a header or a blank; the numbered markers at `(190,7)` and
`(190,8)`, the only ones at stated positions, keep their shape, not their
numbers: each line is one fragment whose word 0 is ASCII digits followed by one
period and nothing else, any digit count and a leading zero included as long as
the pinned word box holds, and later words carry the payload, with the Layout
tokens split on ASCII spaces equal to the BBox words in order. The indent and
the spaces after the marker are not stated; they do not reach the output. A
blank that shifts a stated position, a vertical move, a block change or a
changed role fails. Page-only positions keep their page checks.

On 216 the history opener is Layout 0 and the Date, Version and Description
header Layout 1; on 217–220 the header is Layout 0. Every other non-footer line
on 216–220 belongs to one complete row on its page, exactly one empty Layout
line separates the header from the first row and each row from the next, no
blank falls inside a row, each page's last row is followed only by the verified
footer, and no row crosses a page. A row is one Date line in x [78.144,
138.276], one Version line in [153.02, 179.708] and one or more Description
lines in [213.05, 534.11]. The opener is pinned by its coordinates; header and
row line heights lie in [13.379999999999967, 13.380000000000052]. Each history
line's raw BBox line rectangle equals the union of its word boxes exactly. On
those line boxes, consecutive Description lines of a row are
[2.2199999999999704, 2.4899999999999807] apart; the first Description top is
[16.500000000000014, 16.519999999999996] below the header bottom; each later
row's first Description top is [18.420000000000016, 18.569999999999993] below
the previous row's last Description bottom on that page. Date and Version
centers lie within 0.12000000000000455 of the whole Description by the
[shared center formula](frameworks-cis-controls-rows.md#page-local-row-boundaries).

## Heading ownership

Keep the common first-block opening and wrap rules and the Compute title-token
match. Both walks agree on every ordered citation, kind, assessment, parent and
case-sensitive title token. No section opens midpage.

Opening heading lines use exactly 15.654600000000002, [17.763479999999994,
17.76348000000001] and [17.7954, 17.795400000000008]. Keep these opening bands
separate from the heading scan: on pages 16–195 scan heading heights in the
inclusive bands [15.65459999999996, 15.654600000000016], [17.763479999999994,
17.76348000000001] and [17.7954, 17.795400000000008]. The first heading top is
103.2962 and later tops fall in [54.3738, 54.6762]. A title wrap line starts at
or below the previous line's bottom and at most 3.2565199999999948 below it;
otherwise the opening fails. Freeze these values as constants in the binding;
the build never reads private measurement files.

### Unnumbered subheads

Keep these lines as separate paragraphs of direct section prose, once, without
an extra node or a field. Each tuple is `(page, Layout, block)` in owner order.
Section 8 has none.

| Section owners | Positions                                                        |
| -------------- | ---------------------------------------------------------------- |
| 2 through 5    | `(23,23,7)` `(53,11,4)` `(79,11,4)` `(90,12,4)`                  |
| 6, 7 and 9     | `(116,12,4)` `(154,20,6)` `(156,11,4)`                           |
| 10 through 14  | `(191,20,6)` `(192,20,6)` `(193,20,6)` `(194,21,6)` `(195,21,6)` |

Require the active unmarked owner, left edge 72.024, one multiword fragment
alone in its block b at line 0, the measured 14-point family, exactly three
blank Layout lines before it and no blank after it. Proportional prose in block
b−1 owns the Layout line four above the subhead and proportional prose in block
b+1 owns the line directly below. Require exact Layout and BBox tokens. Pin each
full box, word heights and both neighbor positions as binding constants. Reject
a changed owner, checklist-title collision, numeric start, assessment, label,
list, table or literal conflict, unmatched heading height or changed inventory.
Consume the ordered witnesses exactly once.

## Field omission

Before checking fields, match recommendation `9.9` by citation and physical page
190, between `9.8` opening on 186 and section `10` opening on 191. On checklist
page 199 match row 14 at Layout 51–53 as assessed `9.8` and row 15 at Layout
55–57 as assessed `9.9`, then on page 200 row 0 at Layout 3 as unmarked section
`10`. Check every title and the assessment against the main walk. The parse must
find and consume this match exactly once; a missing or repeated match fails.

Only for this match, require field indexes exactly `[0, 7, 9]`: Profile
Applicability, References and CIS Controls. Required fields 1, 2, 4 and 5 and
optional fields 3, 6 and 8 are absent in Layout, BBox, the separate sandboxed
XML pass and the rendered page, and no unlabeled prose fills the gap. On page
190 require the heading on Layout 0–1 (block 0, lines 0–1); field 0 on 2
(block 1) with one single-fragment profile item on 4 (block 2); field 7 on 6
(block 3) with two value lines on 7–8 (block 4); field 9 on 10 (block 5) with a
complete mapping header on 12–14; and two complete rows on 16–18 and 20–24, the
second split at 22–23. Require blanks at 3, 5, 9, 11, 15 and 19, require every
other line from 0 to 24 to be nonblank, and allow only the verified footer after
Layout 24. Close the terminal table before section 10.

Preserve the actual values once and emit no label or placeholder for an absent
field. Never synthesize a field, reuse the Azure Foundations omission, retry
another profile or apply this rule to another citation. Reject a moved neighbor,
a different page extent, an extra or missing label, an empty value, a changed
role or an incomplete mapping. Require the ordinary field set everywhere else.

## Small literal grids and word styles

On pages 16–195 apply the [shared word inventory](frameworks-cis-grids.md) to
small literal words in the height band [9.188999999999965, 9.189000000000078]
with origin 1 (83.424) only, pitch 5.4, signed left residual
[-0.004000000000075943, 0.07600000000002183] and signed width residual
[-0.004000000000047521, 0.07600000000002183]. No other origin or advance
correction applies. On page 41 require both aligned fragments on Layout 2–5 and
7–8; on Layout 5 both come from block 5, lines 0 and 1. On Layout 12 the
corrected column minus Layout scalar offset varies within the line, so compare
each word and do not require a constant difference. Reject fragment loss,
altered whitespace, an origin swap or a constant-offset shortcut.

On pages 16–195 larger literal words occur inline or in an anchored wrap with
signed gap [1.1639999999999873, 4.283999999999992]; reject an isolated larger
literal. Keep the shared paragraph gap 4.548000000000002; the largest observed
same-block prose gap is 4.529999999999973. The smaller proportional heights are
[10.034999999999968, 10.035000000000082] and exactly 13.355999999999995. Apply
the Compute marker shapes on pages 16–195: a leading U+2022 with one ASCII space
in one fragment, or three ASCII spaces across two fragments from different
blocks. Use the payload block and final line for list continuity. Freeze this
edition's two ordered marker inventories as in Compute.

## Tables

Use page-local scans for checklist and Controls pages. Keep the unmarked Version
plus Control limit disabled; the largest unmarked deviation equals the ordinary
maximum 2.6999999999999886. Only verified splits use 4.237500000000068. The
smallest independent Control-line deviation is 5.158000000000129. Keep
header-relative IG slot offsets 2, 2 and 3.

| Limit         | Checklist                                | Controls                                  |
| ------------- | ---------------------------------------- | ----------------------------------------- |
| Wrap gap      | [0.41599999999994, 0.4499999999999318]   | [0.25499999999996703, 0.5450000000000159] |
| Row-start gap | [15.416000000000054, 17.610000000000014] | [8.489999999999952, 8.629999999999995]    |
| Header center | 0                                        | 0.07000000000005002                       |
| Cell center   | 0.5640000000000782                       | 0.14999999999997726                       |
| Containment   | 1.608000000000061                        | 0                                         |

On page 45 the last wrap of the first row, on Layout 14, belongs to that row
above the blank on 15; the next row starts on 16. Assign wraps by the measured
partition, never by the nearest Version cell.

## Acceptance

Both extraction modes and the independent checklist agree with these positions.
The primary reviewed rendered pages 186, 189–191, 199 and 200 and confirmed the
field omission, its neighbors and checklist rows. Two independent renders of
every page agree byte for byte: every BBox word covers ink, and ink outside word
boxes is only Controls header fills, literal box outlines and the footer rule.
Test the full and changed field sequences, subhead ownership, grid fragments and
offsets, row boundaries, closure and rejection under another fingerprint before
acceptance.
