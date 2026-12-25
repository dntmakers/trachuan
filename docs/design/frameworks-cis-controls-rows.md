# Checklist and Controls rows in CIS Benchmarks

Follow the benchmark profile for
[ownership and continuation](frameworks-cis-benchmarks-profile.md#two-independent-inventories)
and
[serialization](frameworks-cis-benchmarks-fields.md#prose-commands-and-tables).

## Page-local row boundaries

Use this scan for GCP Foundation v5.0.1, AWS Foundations v7.1.0, AWS Compute
v2.0.1, AWS Database v2.1.1, AWS Storage v1.0.1 and each edition whose profile
explicitly selects it for the checklist and Controls tables. Starts and wraps
share a left edge. Require a complete header on each page. Reject rows split
across pages. Scan title lines for checklists and Control lines for Controls.
Measure disjoint wrap and row-start gap bands independently for each edition and
table.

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

Use finite IEEE 754 binary64 point values throughout measurement and parsing.
Retain round-trip precision. For every center comparison use
`abs((top + bottom) - (spanTop + spanBottom)) / 2` with the sums grouped as
written. Use inclusive bounds with no rounding or epsilon. For threshold tests
use the next representable value toward positive infinity (`math.Nextafter`) for
the first excluded deviation.

Test each limit at and just beyond both edges. Include a shifted cell that stays
inside its row.

For checklist rows, test equal left edges, wrapped numeric titles, centered IDs,
marks crossing boundaries, conflicting separators, missing headers, missing
first IDs, rows split across pages and both edges of each band. Keep the
inventory checks in the profile and indentation rules for other checklists.

### Separate checklist header bands

Use this [pin](frameworks-cis-profile-pins.md) when a checklist title reaches
past the left edge of the printed `Yes` header but stays left of the checkbox
column. AWS Database v2.1.1 needs it. One band per column cannot then hold both
the header word and the checkbox without overlapping the title band.

The pin is one header band for `Yes` and one for `No`. Set both or neither.
Without the pin the checkbox bands also hold the words `Yes` and `No`, and the
right header text ends at the right edge of the `No` band. Azure Database v2.0.1
is the one exception: its reader has a separate, wider right edge for that text.
Its titles stop before the `Yes` header, so it does not qualify for this pin.
Move that edge from the reader into its profile at its next revision. With the
pin:

- Use the header bands only for words inside the vertical band of the checklist
  header. The right header text runs from the left edge of the `Yes` header band
  to the right edge of the `No` header band; set that right edge to the measured
  end of the header text, which can pass the word `No`. Reject a header word
  that fits both the title side and the right side.
- Use the checkbox bands only for rows. Keep ID, title and both checkbox bands
  strictly disjoint. Only a header band may overlap the title band.
- Require each checkbox band inside its header band, and the two header bands
  disjoint.
- Over the whole checklist, require at least one title box that ends past the
  left edge of the `Yes` header band. Without one the pin is extra and fails.

Assign every row word to exactly one row band. A title word that reaches a
checkbox band, or a word between the bands, fails. Keep the header center, row
partition and mark checks unchanged. Test a title ending inside the `Yes` header
band, at the title limit and at the next larger value; a checkbox in the header
band but outside its own; header words outside the header bands; one band set
alone; header bands that do not contain the checkbox bands; a pin with no title
past the left edge of the `Yes` header band; and the same page without a pin.

## Controls alignment

For each bound edition using this profile, each occupied IG slot must contain
exactly one `U+25CF`. Measure the mark independently for each edition. In
Controls data rows only, one physical baseline may span two consecutive Layout
lines. Require an independently matched complete header or verified continuation
first. The first line contains control text and an optional version. The second
contains only IG marks. Match each box and Layout token to one measured column.
Measure a separate Layout slot for each IG mark. Require identical occupied
slots and identical non-space characters in order within each column. Preserve
both lines, their spacing and the line break. Require exactly one complete
partition of the page-local row fragment. Reject crossing, missing, duplicate or
ambiguous assignments. Never match across a blank line, row or page.

Use one alignment check for Controls data. Classify a candidate by its Layout
shape before checking its limit. A two-line candidate uses the split limit. A
single line matching the shape below uses its own edition’s limit when enabled.
All other single lines use the ordinary limit. The same partition cannot compete
under two limits. For each candidate compare every box and every word center
with the combined vertical span of its boxes using the center formula above.
Require every deviation to be at most the selected limit, with exact projection,
slot agreement and one row owner. Require exactly one valid partition across all
three shapes. Retain ordinary alignment outside Controls data.

Measure each limit separately in `geometry.json`. Require each to be finite and
below the smallest maximum box-center deviation from a common span midpoint for
any adjacent independent Control lines. Reject overlapping ranges. Keep the
ordinary adjacent-line check unchanged.

## Page-local Controls headers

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

## Version and Control on one line

Only in AWS Foundations v7.1.0, Azure Foundations v7.0.0, Azure AI and ML v1.0.0
and Azure Storage v2.0.1 Controls data, a single Layout line occupying exactly
Version and Control with no IG marks uses a separate positive limit in the
shared alignment check. Measure the limit independently for each edition.
Preserve the original line once. Never use this limit to join adjacent data
lines, change a row boundary or relax a cell or header check.

Reject a nonzero single-line limit in GCP, OCI, Azure Compute, Azure Database,
AWS Compute v2.0.1, AWS Database v2.1.1 and AWS Storage v1.0.1 bindings. Test
the exact bound and next larger deviation, a displaced word within a plausible
box, a missing or extra slot, a Version box equally distant from two Control
lines, an ambiguous split and a crossing row. Reject the same
over-ordinary-limit geometry in every edition whose binding rejects the limit,
and outside the approved Controls data.
