# Controls rows in CIS Benchmarks

Follow the benchmark profile for
[ownership and continuation](frameworks-cis-benchmarks-profile.md#two-independent-inventories)
and
[serialization](frameworks-cis-benchmarks-profile.md#prose-commands-and-tables).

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

Only here, replace the row-start and wrap indentation tests with two disjoint
measured bands for the full-box vertical gap between successive Control lines.
The first line starts a row. Each following gap must match exactly one band.
Require a blank Layout separator for a new row and none for a wrap. Fix all
boundaries in one forward pass with one line of lookahead. Then require each
Version and IG cell to fall wholly within its unique row and satisfy centering.
Missing cells never determine boundaries. Keep the indentation rules elsewhere.

Test the split with invented data inside, on and outside the tolerance. Reject
reversed lines, stray characters, shifted marks, blank separators, matches
across rows or pages and splits outside a verified Controls table. Test shared
left edges, gaps outside both bands, conflicting separators, shifted header
slots, a headerless page, a row split across pages with a Version cell on only
one side and overlapping tolerances.
