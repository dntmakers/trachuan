# Comparisons in the ranking proof

This note adds to the
[local proof](frameworks-ranking-proof.md#comparison-matrix).

## Directed pairs

`run/comparisons.jsonl` holds one row per directed pair.

1. Signed 2 to every 4, including base. Recompute and require equality with each
   candidate's `previous`, `previous_diff` and private paired sidecar.
2. Every smaller 4 to every larger 4, including `base` to `eight` and `two` to
   `eight`. Derive all strict inclusions from frozen membership.
3. Each local 2 to its own 4.

Only the signed path uses
[parsePreviousReport](../../internal/frameworks/build/evaluate_previous.go),
which still requires `quality_pass: true`. Add a local comparison entry
accepting two validated evaluation reports from the resume reader. Preserve each
recomputed `quality_pass`, even false for a measured 2 baseline. A failed 2 gate
is recorded as failed. It neither passes that baseline nor disqualifies complete
outcomes from local pairing. Invalid evidence always blocks. Never replace
`previous`, manufacture a passing predecessor or rewrite a report.

Local rows reuse the paired scoring functions over both sides' frozen CSVs,
verified cases and counts. In every row store kind, ordered release IDs, recipe,
dump, CSV and report digests for both sides, both quality verdicts, the
`previous_diff` structure,
[paired abstention](frameworks-evaluation.md#paired-abstention-check) evidence,
membership, label, target and question changes by ID, pass and fixed reason.
Enforce the shared-ID question check before scoring. Separate rows prevent a
gain from cancelling a loss.

Require both paired gates per set, both positive modes and no filter loss on the
candidate. Fail `paired_rank`, `paired_abstention` or `filter`. Run
[retention](../../internal/frameworks/evaluate/retention.go) with the actual
grants on each unmutated candidate. Record target, mode, caller and rank in
`run/retention.jsonl`. Require the full invariant roster and fail errors or lost
free hits (`retention`).
