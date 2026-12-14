# Azure AI and ML v1.0.0 PDF profile

Use `cisbenchazureaiml-v1-0-0-pdf`, revision 1. Require the exact intake
fingerprint, edition, text PDF and both adapter modes. Apply the
[common profile](frameworks-cis-benchmarks-profile.md) and
[page-local row rules](frameworks-cis-controls-rows.md). Use one shared geometry
validator, ownership pass, table planner and serializer. Select these limits and
exceptions only for this binding. Keep all prior bindings unchanged.

## Regions and closure

Physical pages are inclusive. Require cover 1, terms 2, contents 3–7,
introduction 8–17 with ordered anchors on 12, 13, 16 and 17, main text 18–509
and summary 510–520. In IG 1, IG 2, IG 3 and unmapped order, require v8 on
521–522, 523–527, 528–533 and 534–536, then v7 on 537–538, 539–542, 543–547 and
548–551. Require all eight complete two-line openers.

Close the last appendix after a complete final row on 551. On 548–551 the
appendix rows must be exactly, in body order, the assessed recommendations whose
v7 Controls rows carry no IG mark. Each row starts with its citation in the
appendix row geometry and its title lines reproduce the body title token for
token. The last row ends on 551 and only the verified footer follows. Earlier
appendices stay bounded by the next verified opener and are not row-checked. On
548–551 partition appendix rows with inclusive title wrap gaps
[0.41600000000005366, 0.45000000000001705] and row-start gaps
[6.656000000000063, 7.740000000000009]; columns [77.184, 113.916], [161.42,
469.4], [485.98, 496.312] and [518.62, 528.952]; cell-center deviation at most
0.5040000000001328 and containment at most 1.4880000000000564. Apply the
page-local midpoint and containment checks, with no blank Layout line within or
between rows. Read appendix rows only for these checks; never emit them. Require
exactly 552 pages and no history opener. Only 552 may contain just the verified
footer for printed page 551. Require one BBox line and one nonblank Layout line
in agreement, normal footer bands and no other content. Record the exclusion
once. Reject a missing, extra, moved or repeated empty page, unexpected history,
extra ink in the extracted text or any incomplete preceding region. No main-text
page may be empty. Keep the existing history requirement for all prior editions.

## Measurements

Use inclusive binary64 point intervals from the top left, without rounding. A
single coordinate is exact. The page is 612 by 792. Content x spans [72.024,
540.184], y [54.06, 747.816]. Header y spans [0, 54.059999999999995]. Footer x
spans [501.58, 540.184], y [759.015, 769.05]. Maximum word-bottom spread is
0.33600000000001273 and line overlap 0.036000000000001364.

Region, heading and field left edges are 72.024. Region top spans [54.9962,
57.0362] and height [31.175399999999996, 31.175400000000003]. Appendix second
lines start at 91.7162. Introductory anchors start at 54.5562 with height
17.795400000000008. First heading top is 103.2962, later tops [54.3738,
54.6762]. Heading heights are 14.450400000000002, 15.654600000000002,
[17.763479999999994, 17.76348000000001] and [17.7954, 17.795400000000008].
Maximum heading wrap gap is 3.3565200000000033. Paragraph gap is
4.548000000000002.

Use the common ten-field order. Require every field except Additional
Information, including Impact, Remediation and Default Value. Require a value
for every present field. Label height spans [13.379999999999939,
13.38000000000011]. Widths in field order are 116.136, 70.10399999999998,
58.09200000000001, 42.768, 34.620000000000005, 76.12799999999999, 80.148,
68.74799999999999, 132.036 and 76.69200000000001.

Keep both independent inventories and full ordered identity, kind, assessment
and parent checks. No numbering or checklist omissions. For 2.6.1 the body
heading wraps after a hyphen on 168. The summary on 513 joins the two parts.
Keep the hyphen and the ordinary single space between body title lines. Never
substitute checklist wording or introduce a general dehyphenation rule.

## Word styles and markers

For pages 18–509 reuse
[Azure word ownership](frameworks-cis-azure.md#main-text-styles-and-leading-bullets).
Prose uses the label-height interval plus [10.034999999999968,
10.035000000000082] and [13.355999999999995, 13.356000000000009]. Larger words
use [12.251999999999953, 12.252000000000066] inline or in anchored wraps with
signed gap [-0.036000000000001364, 4.548000000000002]. No isolated large
literals.

Require leading U+2022 in [14.65199999999993, 14.652000000000044] with one ASCII
space and one fragment, except on page 339, zero-based Layout lines 10–14. There
require four leading spaces, the marker, four ASCII spaces and the complete
payload. Require exactly two fragments, marker alone in block 7 and payload in
block 8, each at BBox line `Layout index - 10`. Match tokens exactly. Use the
payload block and line for list continuity. Preserve the shared list
serialization. Reject all other splits and spacings.

Freeze the independently verified ordered marker positions and four-space subset
from the pinned 26.12.0 Layout and BBox measurement. For each inventory hash
consecutive unsigned big-endian 32-bit pairs of physical page and zero-based
Layout index, including blanks in indexing, with SHA-256 and no separators.
Require both inventories exactly. Never hash wording, infer spaces from geometry
or load acceptance files during a build.

## Small literal grids

Apply the [shared word inventory](frameworks-cis-grids.md) to small literal
words in the height band [9.188999999999965, 9.189000000000078]. Use origins 1
and 2 with this edition's signed limits. Compare every word's corrected column
and Layout scalar offset. Do not require a constant difference between them. No
AWS advance correction applies. Reject an origin swap, a change of indent, mixed
origins within a block or a one-point shift at fixed width.

## Tables

Require complete headers on every page, no split rows and one valid partition.
Use these limits in the shared checks.

| Measure          | Summary                                                                   | Controls                                                                                      |
| ---------------- | ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| Columns          | [76.224, 112.956], [160.46, 470.576], [480.58, 501.988], [515.86, 533.92] | [84.864, 134.232], [153.02, 421.867], [435.31, 458.302], [472.78, 495.652], [510.22, 532.972] |
| Header center    | 0                                                                         | 0.07500000000004547                                                                           |
| Cell center      | 0.5190000000000055                                                        | 0.15000000000000568                                                                           |
| Containment      | 1.4879999999999995                                                        | 0                                                                                             |
| Wrap gap         | [0.2999999999999545, 0.4500000000000455]                                  | [0.25499999999996703, 0.5600000000000023]                                                     |
| Row-start gap    | [15.41599999999994, 16.620000000000005]                                   | [8.489999999999895, 8.639999999999986]                                                        |
| Adjacent minimum | 6.840000000000032                                                         | 5.1580000000000155                                                                            |

Summary header y spans [102.68, 146.78] first, then [56.1, 100.1]. Controls
header height spans [13.379999999999995, 13.38000000000011] with maximum gap
0.4500000000000455. Version and Control Layout columns span [5, 7] and [16, 88].
Require one U+25CF per occupied IG slot at header-relative offsets 2, 2 and 3.
Use 2.6999999999999886 for ordinary alignment and adjacency. Extend the existing
unmarked Version plus Control rule to this binding with limit 4.177500000000009.
Use 4.252499999999941 only for verified splits.

## Acceptance

Confirm rendered coverage, especially 168 against 513, 339, and 551–552. Confirm
font ownership and all literal runs. Test invented missing, empty and reordered
fields, changed title wraps, marker swaps at equal count, changed fragments,
unanchored wraps, false footer-only pages, shifted IG marks, table ambiguity and
both sides of every limit. Reject cross-edition reuse. Verify the canonical
baseline and replay all four earlier editions unchanged before enabling a trial.
No registry change follows from measurement alone.
