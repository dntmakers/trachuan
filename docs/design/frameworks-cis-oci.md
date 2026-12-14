# OCI Foundations v3.1.2 PDF profile

Use the [benchmark profile](frameworks-cis-benchmarks-profile.md) with the exact
OCI edition, source digest and independently measured geometry. Keep the two
inventories and all numbering, footer, opener and field-order checks. No printed
gaps or checklist-only exceptions apply.

## Physical pages

| Region                           | Pages                             |
| -------------------------------- | --------------------------------- |
| Cover and terms                  | 1 and 2                           |
| Contents                         | 3–5                               |
| Introduction                     | 6–15                              |
| Main text                        | 16–205                            |
| Summary                          | 206–210                           |
| v8 IG 1, IG 2, IG 3 and unmapped | 211, 212–213, 214–215 and 216–217 |
| v7 IG 1, IG 2, IG 3 and unmapped | 218, 219–220, 221–222 and 223–224 |
| History                          | 225–233                           |

Require the four introductory anchors in profile order on pages 10, 11, 14
and 15. Apply the
[page-local scan](frameworks-cis-controls-rows.md#page-local-row-boundaries) to
the checklist and Controls tables. Require the complete header on each page, one
U+25CF per occupied slot and independent header-relative IG offsets of 2, 2
and 3. Apply the ordinary alignment limit to every single Layout line and the
split limit only to the verified two-line shape. Do not inherit any other
edition's exceptions.

Use the same field order and required fields as GCP. Only Impact, Default Value
and Additional Information are optional. Verify literal lines on the 5.4-point
grid from 83.424 points with zero Layout margin. Freeze the measured limits in
the binding and test both sides of each bound.

## Audit subheading

Within recommendation `2.3` on physical pages 72–76, one Audit subheading
occupies the same width and height as the Controls label. Preserve it as a
separate paragraph in Audit. Select it during ownership before rejecting unknown
labels. Never retry a failed parse or reclassify during serialization.

Require all conditions together under the exact OCI binding. Verify the
neighboring recommendations `2.2` opening on page 68 and `2.4` opening on page
77 in the main walk and their order in the checklist.

- On physical page 73, zero-based Layout line 40 matches the only line of
  zero-based BBox block 18. Both modes agree exactly. Require one blank Layout
  line before it and none between it and the following prose.
- Require two ASCII title-case words of five letters each, one ASCII space
  between them, a final colon and no other characters. The line meets the
  field-label predicate and matches no recognized field. Its word boxes are
  `(72.024, 652.36, 106.02, 665.74)` and `(109.32, 652.36, 148.716, 665.74)` in
  points.
- Audit is open. The preceding literal ends at block 17 line 1. Prose follows at
  block 19 line 0. The next field is Remediation on page 75. Require the
  terminal Controls field and complete table on page 76.

Consume this exception exactly once. Fail on any other unknown label, an absent,
duplicate or displaced match, or a different field, neighbor or geometry. Use
invented tests for every condition, preservation of the paragraph and rejection
under other bindings.
