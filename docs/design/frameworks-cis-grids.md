# Small fixed-pitch literals in cloud benchmarks

Use one grid validator for GCP Foundation v5.0.1, AWS Foundations v7.1.0, OCI
Foundations v3.1.2, Azure Foundations v7.0.0, AWS Compute v2.0.1, AWS Database
v2.1.1 and AWS Storage v1.0.1. Keep the separate Azure large-literal checks.
Select small literals by their measured height before checking the grid. Reject
a failed grid without trying prose or another style.

## Origins and arithmetic

GCP, AWS Foundations, OCI and Azure Foundations use a 5.4-point pitch. Origin
indices 0, 1 and 2 mean 83.184, 83.424 and 118.94 points respectively. GCP uses
0 and 1, AWS Foundations uses all three, OCI uses 1 and Azure Foundations uses 1
and 2. The AWS Compute, Database and Storage notes each state their own measured
pitch and origin indices. An origin outside these three needs a change to this
note first. Each binding stores its measured signed left and width intervals per
origin. Require finite, ordered closed intervals strictly inside half a pitch,
unique origin indices and disjoint left bands modulo the pitch. Reject even an
endpoint touch. Compare origin differences plus the full residual difference
interval against integer pitch multiples, including the nearest multiple on each
side. Use the same arithmetic in measurement and validation.

For each word use its Unicode scalar count `n`. Compute `u` as
`float64(float64(xmin-origin)-correction)`, then `c = math.Round(u/pitch)`.
Require a nonnegative column. The signed left residual is
`float64(u-float64(c*pitch))`. The signed width residual is
`float64(float64(xmax-xmin)-expectedWidth)` with ordinary expected width
`float64(float64(n)*pitch)`. Keep the explicit Go conversions around each
product and difference to force binary64 rounding. Do not fuse operations, round
inputs or pad intervals. Each aligned line must have exactly one origin that
fits all words. Every line of a constituent BBox block must agree on that
origin, including continuations. Never choose by proximity or page.

The correction is zero except for the AWS Foundations
[page 304 witness](frameworks-cis-benchmarks-profile.md). Require origin 1. The
two U+3001 glyphs at scalar offsets 4 and 8 have 9-point advances. Use
`float64(float64(11*pitch)+18)` for the first word's expected width. For later
words use `float64(2*float64(9-pitch))` as the correction and ordinary widths.
Require corrected columns 0, 14, 17, 22, 29, 36 and 43.

## Structural inventory

Use all aligned fragments in x order, including separate fragments from the same
block. Require complete, consecutive BBox lines in each block and the same
ordered tokens in Layout. Preserve indentation, internal spaces and intervening
blank lines at zero margin. Reject trailing spaces. Layout scalar offsets can
differ from grid columns by different amounts within a fragment.

Bind one SHA-256 per edition over eight consecutive unsigned big-endian 32-bit
integers per word without separators. In physical page, Layout line and aligned
word order encode physical page, Layout index including blanks, BBox block, BBox
line, word index in that line, origin index, corrected grid column and Layout
scalar offset including indent. Only physical pages start at one. Reject
overflow and inventory mismatch. Do not hash wording or load private evidence
during a build.

## Revision and proof

These grid rules apply from revision 3 for GCP and revision 2 for AWS
Foundations, OCI and Azure Foundations. The paragraph rule adds
[GCP revision 4](frameworks-cis-label-lines.md#revisions). AWS Compute, Database
and Storage start at revision 1, each with its own signed limits and inventory
hash. Retain sealed prior recipes for reading. Require a fresh parse and recipe
for each changed binding and byte-identical canonical records on replay. Reuse
the same word encoding with edition-specific signed limits for Azure AI and ML,
Azure Compute, Azure Database and Azure Storage.

Test both endpoints and the first excluded value on each side, modulo overlap,
ambiguous assignments, one-point shifts at fixed width, width-only changes,
origin swaps, reordered or missing fragments, mixed blocks, indentation,
multibyte offsets and all AWS Foundations witness mutations. Include valid
variable offsets and multiple fragments. Run synthetic endpoint tests and
private reader-output replays on Darwin arm64, Linux arm64 and Linux amd64
offline. Run pinned PDF extraction twice on the Mac. Compare all canonical bytes
separately from versioned recipe changes. Keep all private inputs and proof
outside Git.
