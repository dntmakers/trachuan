# Azure Foundations v7.0.0 PDF profile

Use the exact source fingerprint and the shared
[PDF profile](frameworks-cis-benchmarks-profile.md). Physical pages 1 and 2 hold
the cover and terms. Require contents on 3–7, introduction on 8–17, main text on
18–638, summary on 639–650, Controls appendices on 651–679 and history on
680–696. Keep all anchors and the GCP field order and required fields, subject
to the one omission below. Only Impact, Default Value and Additional Information
are optional. No numbering or checklist-only exceptions apply.

Select the
[page-local scan](frameworks-cis-controls-rows.md#page-local-row-boundaries) for
checklist and Controls pages. Use the independently measured split and unmarked
Version plus Control limits. Use the ordinary bound for all adjacency checks and
every other single line. Require the complete uniquely validated partition. Test
every limit at and beyond its boundary, including the same geometry under a
different edition.

## Source exceptions

This note defines two exceptions to the
[PDF profile](frameworks-cis-benchmarks-profile.md) for this exact edition and
source digest. Consume each once. Reject a missing, moved or repeated match.
Keep the citation and neighbor evidence with the private baseline. Test each
precondition with invented data and reject the same exceptions under other
editions.

## Field order

Before checking fields, match recommendation `5.3.4` by citation and physical
span 59–60, between `5.3.3` opening on page 55 and `5.3.5` opening on page 61.
Require agreement with the independent checklist. Only for this match, require
`Audit:` immediately followed by `References:` in the field sequence and a
complete terminal Controls table. Preserve all audit content. Emit no
`Remediation:` label or placeholder. Require that field on every other
recommendation. Reject a present empty field. Never retry after validation
fails.

## Footer-only page

On physical page 109 require only the verified `Page 108` footer in both modes,
one BBox line and one nonblank Layout line. Verify normal geometry and alignment
before recording the exclusion. Require a complete Controls table on 108 and no
pending field or table continuation. Apply the next-page opening check to the
first content on page 110, which must open section `6`. Keep physical indexing
and page count. Emit no node and never join rows across the exclusion. Reject
every other empty body page.

## Main-text styles and leading bullets

On physical pages 18–638 classify each data word into exactly one measured band
for headings, proportional prose, smaller literals, larger fixed-pitch words or
leading markers. Use disjoint intervals for separate prose sizes. Never span the
larger family with a single prose interval. Reject overlap and unknown heights.
A field label is a further test on prose, using the existing position and width
checks. It is not a competing height band.

Only a standalone U+2022 may occupy the marker band. Require the first word of a
multiword aligned line, the same leading marker and one or three ASCII spaces in
Layout after indentation, and a payload of proportional prose or inline
larger-family words. Require one ordinary owner. Reject markers without a
payload on the same aligned line and heading, label, table or literal ownership.
Retain normal profile and list checks. Compare the ordered sequence of physical
page and zero-based Layout line pairs (count every line on that page, including
blank lines) with the structural digest frozen in the Azure binding. Hash each
pair as two consecutive unsigned big-endian 32-bit integers using SHA-256, in
source order without separators. Never read private acceptance files at build
time. Reject a missing, repeated, moved or additional marker.

For three spaces require exactly two aligned fragments from different blocks.
The first holds only the marker and the second the whole payload. A one-space
marker may have either one fragment or that same split. Require identical
ordered tokens in Layout and BBox. Also compare the ordered three-space subset
with its own frozen digest using the same encoding. Never infer spacing from
geometry or normalize it before validation. Reject other spacing, a changed
subset, order or fragment ownership. Keep normal list serialization. For either
split, use the payload block and its last constituent BBox index for list
ownership, the next separator and continuation checks. Retain both fragments for
verification. The marker block creates no paragraph boundary. Test a wrap in the
payload block and reject a continuation justified only by the marker block.

Use invented examples for every allowed shape. Include Layout index zero and a
line after blanks. Independently encode the expected bytes. Test a spacing swap
with unchanged count, altered payload, extra fragment, changed block, non-ASCII
space and cross-edition reuse.

## Larger fixed-pitch family

Use Layout and BBox in the build. Font runs are private review evidence only.
Keep every constituent block and line index when aligning fragments. Walk each
block once, retaining the current paragraph or list anchor. Classify before
testing the grid. Never choose a style by punctuation, a field name or a failed
check. Front matter stays excluded.

- At Layout index 7 on physical pages 29, 30, 31, 32, 47, 603 and 610, require
  one isolated literal each. Freeze each zero-based block index, word count,
  indent and adjacent blank counts. Require one aligned fragment, line zero
  alone in its block, ordinary neighbors in different blocks, all words in the
  larger height band, no marker, label or competing owner. A list in a preceding
  block does not continue here. Consume every entry once in source order.
- Match each word exactly in Layout and BBox. Use the zero-based Layout scalar
  offset minus the indent as column `c` and the scalar count as width `n`.
  Require `c >= 0` and `round((xmin-origin)/pitch) == c`. Use pitch 7.2 and
  origin 72.024 points for all seven lines. Require both limits below half the
  pitch and the width limit strictly below the smallest measured residual of a
  proportional tail. Compare `abs(math.FMA(-float64(c), pitch, xmin-origin))`
  and `abs(math.FMA(-float64(n), pitch, xmax-xmin))` with their separate
  inclusive binary64 limits. Preserve the Layout line after common margin
  removal and the existing literal separators. Keep the smaller grid
  independent.
- Elsewhere accept larger words inline only alongside verified proportional
  prose or an approved list marker. Keep each mixed-font word intact, including
  proportional punctuation. Apply the ordinary prose checks to
  proportional-height words. Require matching tokens and one owner. A marker
  with an entirely larger payload still starts a list item.
- A wholly larger line outside the frozen literals must continue an anchored
  paragraph or list. Require one fragment in the same page and block, the very
  next Layout line without a blank, the next constituent BBox line and the
  measured signed gap. Require the entire gap band inside
  `[-lineOverlap, paragraphGap]` with both intervals inclusive. Keep coordinate
  bands nonnegative. Require an earlier proportional anchor in that block. Carry
  it across verified wraps only. Reset on any blank, page, block or owner
  change, including a field, heading, table or literal. Join wraps with one
  space. Reject every other all-large line.

Test every precondition with invented data. Include exact and next-excluded
limits of both signs, a shifted column, multibyte scalar offsets, a word with a
proportional tail, a two-fragment anchor with consecutive wraps, a fresh list
item and an isolated line that fits the grid but lacks a witness. Reject
missing, reordered or extra witnesses. Never retry a rejected literal as prose.
Test both endpoints of every height and gap interval. Replay fused residuals on
each target platform. Reject the marker and literal exceptions under a different
edition or digest. Require unchanged GCP, AWS and OCI streams.
