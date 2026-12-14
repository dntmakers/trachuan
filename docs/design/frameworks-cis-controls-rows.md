# Checklist and Controls rows in CIS Benchmarks

Follow the benchmark profile for
[ownership and continuation](frameworks-cis-benchmarks-profile.md#two-independent-inventories)
and
[serialization](frameworks-cis-benchmarks-profile.md#prose-commands-and-tables).

## Page-local row boundaries

Use this scan for the GCP Foundation v5.0.1 and AWS Foundations v7.1.0
checklists and the GCP Controls tables. Starts and wraps share a left edge.
Require a complete header on each page. Reject rows split across pages. Scan
title lines for checklists and Control lines for Controls. Measure disjoint wrap
and row-start gap bands independently for each edition and table.

The first line starts a row. In one forward pass with one line of lookahead,
require each vertical gap between successive full boxes to fall in exactly one
band. Fix all boundaries before assigning other cells. Then require a blank
separator before the first Layout line owned by each later row, even when a cell
precedes its title or Control line. Forbid blanks within a row. Missing cells
never decide a boundary. Divide adjacent rows at the midpoint of the gap. Reject
any box that touches or crosses that point. Use three independent vertical
limits for each edition and table. Each check passes at or below its measured
maximum.

- For header alignment compare each header cell center with the midpoint of the
  span from the topmost to the bottommost header cell. For a checklist use only
  the Yes and No pair. For Controls use all five header cells after combining
  the wrapped Version heading.
- For cell centering compare each ID or checkbox with its title span and each
  Version or IG cell with its Control span. Take half the absolute difference of
  the two endpoint sums.
- For containment use the larger distance the full cell box extends above or
  below that same span, or zero if neither edge extends beyond it.

Test each limit at and just beyond both edges. Include a shifted cell that stays
inside its row.

For checklist rows, test equal left edges, wrapped numeric titles, centered IDs,
marks crossing boundaries, conflicting separators, missing headers, missing
first IDs, rows split across pages and both edges of each band. Keep the
inventory checks in the profile and indentation rules for other checklists.

## Controls alignment

For GCP each occupied IG slot must contain exactly one `U+25CF`. Measure the
mark independently for each edition. In Controls data rows only, one physical
baseline may span two consecutive Layout lines. Each box center must be within
the measured split tolerance in `geometry.json` of the common span midpoint.
Require an independently matched complete header or verified continuation first.
The first line contains control text and an optional version. The second
contains only IG marks. Match each box and Layout token to one measured column.
Measure a separate Layout slot for each IG mark. Require identical occupied
slots and identical non-space characters in order within each column. Preserve
both lines, their spacing and the line break. Require exactly one complete
partition of the page-local row fragment. Reject crossing, missing, duplicate or
ambiguous assignments. Never match across a blank line, row or page. Keep
ordinary alignment everywhere else.

Measure the split tolerance separately from ordinary alignment. Require it to be
strictly below the smallest maximum box-center deviation from a common span
midpoint for any adjacent independent Control lines. Reject overlapping ranges.

## GCP Foundation v5.0.1

Require a complete, independently aligned header on each Controls page. Reject a
headerless continuation or a row split across pages. Anchor each IG slot to its
own verified Layout header on that page. Never derive a slot from a mark or
shift all slots by a common offset.

Apply the [page-local scan and limits](#page-local-row-boundaries) before
accepting Version and IG cells.

Test the split with invented data inside, on and outside the tolerance. Reject
reversed lines, stray characters, shifted marks, blank separators, matches
across rows or pages and splits outside a verified Controls table. Test shared
left edges, gaps outside both bands, conflicting separators, shifted header
slots, a headerless page, a row split across pages with a Version cell on only
one side and overlapping tolerances.
