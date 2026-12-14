# Azure Compute v2.0.1 PDF profile

Use `cisbenchazurecompute-v2-0-1-pdf`, revision 1. Bind only
`cisbenchazurecompute` v2.0.1 to its verified intake fingerprint. Physical pages
start at one. Layout indexes count blank lines from zero. BBox blocks, lines and
checklist data rows start at zero.

## Heading ownership

Keep the common first-block opening and wrap rules. Scan every heading-height
word in both aligned modes. Give every candidate exactly one owner. Match the
complete ordered checklist, including title tokens, assessment and kind.
Validate parent prefixes and sibling progression. Never infer an exception from
a failed opening or discard an unmatched candidate.

On physical pages 17–419 scan heading heights in the inclusive bands
[15.65459999999996, 15.654600000000073], [17.763479999999994, 17.76348000000001]
and [17.795399999999972, 17.795400000000008]. Freeze these bands in the binding.
Keep ordinary opening bands separate. Pin each heading exception, the section 6
opening with its first prose and the unnumbered subheads, on its page, Layout
index, block, BBox line, the box spanned by its first and last words, every word
height and its adjacent evidence; the raw BBox line rectangle and inner word
positions are not pinned. Check the other positions this profile states at the
precision it states them. Never load private measurement files during a build.

Only for this edition and the editions whose profile selects this match
([Database](frameworks-cis-azure-database.md#heading-ownership),
[Storage](frameworks-cis-azure-storage.md#heading-ownership)), remove the
verified citation and assessment columns or suffix, then split each title on
runs of ASCII spaces and line boundaries. Require identical ordered token
sequences, including case and punctuation. Do not normalize Unicode or join
hyphenated words. Keep the main title.

### Section 6

Require consecutive unmarked sections 5, 6 and 7 in both walks. On checklist
page 425 require data rows 14, 15 and 16 at Layout 53, 55 and 57, with the
measured ID and title columns, separate rows and no assessment. Match each full
title independently.

Section 5 opens at `(332,0,0)`, a `(page, Layout, block)` tuple as below.
Require its direct content through Layout 27, including the subhead at 20 and
the verified one-space list item in block 10, line 0 at 27. Require blank
line 28. Section 6 alone opens midpage at `(332,29,11)`, line 0, an isolated
single fragment with height in [17.795399999999972, 17.795400000000008]. Require
its first direct prose at Layout 30, block 12, line 0. Preserve ownership
through page 333. Section 7 opens at `(334,0,0)`. Reject an open field, table or
literal across this boundary. Close section 5 before emitting section 6. Never
move prior content to the new owner.

### Unnumbered subheads

Keep these lines as separate paragraphs of direct section prose, once, without
an extra node or a field. Each tuple is `(page, Layout, block)` in owner order.

| Section owners | Positions                                                        |
| -------------- | ---------------------------------------------------------------- |
| 2 through 6    | `(24,11,4)` `(319,12,4)` `(329,11,4)` `(332,20,6)` `(333,16,4)`  |
| 7 through 11   | `(334,13,4)` `(335,20,6)` `(336,20,6)` `(337,14,4)` `(338,26,7)` |
| 12 through 15  | `(339,13,4)` `(340,20,6)` `(341,20,6)` `(342,11,4)`              |
| 16 through 20  | `(371,26,7)` `(372,12,4)` `(373,29,9)` `(374,20,6)` `(375,11,4)` |

Require the active owner, its unmarked checklist row, one multiword fragment
alone in its block at line 0, the measured 14-point family and heading left
edge, three preceding blanks, then no blank. Require distinct neighboring
proportional prose blocks and exact Layout/BBox tokens. Reject numeric starts,
assessment, label, list, table or literal conflicts and checklist-title
collisions. Consume the ordered witnesses exactly once. Missing, shifted,
repeated, additional or ambiguous candidates fail.

## Small literal grids

Apply the [shared word inventory](frameworks-cis-grids.md) to small literal
words in the height band [9.188999999999965, 9.189000000000078]. Use origins 1
and 2 with this edition's signed limits. Compare every word's corrected column
and Layout scalar offset. Do not require a constant difference between them. No
AWS advance correction applies. Reject an origin swap, a change of indent, mixed
origins within a block or a one-point shift at fixed width.

## Remaining gates

- Require cover 1, terms 2, contents 3–6, introduction 7–16 with anchors 11, 12,
  15 and 16, body 17–419, checklist 420–427, appendix starts 428, 429, 432, 435,
  438, 439, 442 and 445, and history 447–455. Verify every normal footer. No
  empty-page exception.
- Use the shared field order. Only Impact, Default Value and Additional
  Information are optional. Require nonempty values, ordered profile levels and
  a complete terminal mapping. No omission or numbering exceptions.
- Apply
  [Azure word ownership](frameworks-cis-azure.md#main-text-styles-and-leading-bullets)
  on pages 17–419 using Compute’s measured styles and the following marker
  rules. On pages 17–419 require a standalone leading U+2022 with payload and
  one ASCII space in one fragment, or three ASCII spaces in two fragments from
  different blocks. For a split, require the marker alone followed by the entire
  payload. Use the payload block and final constituent index for list continuity
  and separators. Check Layout and BBox tokens exactly. Freeze the ordered
  positions of all markers and the three-space subset as separate SHA-256
  digests of unsigned big-endian uint32 pairs of physical page and Layout index
  including blanks, with no separators. Reject all other shapes and any changed
  inventory. Verify the smaller literal grid. Larger words occur inline or in
  anchored wraps only. Preserve punctuation and signed gaps. Reject isolated
  larger literals.
- Use page-local tables, complete headers, disjoint gaps, blank separators,
  strict midpoints and independent header, center and containment limits. Anchor
  each IG slot independently. Require U+25CF, ordinary and split limits and a
  unique complete partition. Keep the unmarked single-line override disabled.

Both extraction modes and the independent checklist agree with these positions.
The primary verified headings and rendered masks. Profile approval remains
pending. Test each changed precondition, owner boundaries, exact serialization
and rejection under another fingerprint before acceptance.
