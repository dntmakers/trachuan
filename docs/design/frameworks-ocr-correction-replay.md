# Framework OCR correction capture and replay

The [OCR selector](frameworks-ocr-corrections.md#re-check-selection-and-replay)
chooses a reading before capture. The snapshot binds the selected correction and
all proof needed to derive it from Vision.

## Seal the selected chain

Snapshot 4 keeps `parameters.ocr_selection: 2` and selection rows schema `2`.
Keep the Vision row fields in order, then `correction`, null for Vision
selection or an object with `manifest_sha256`, `source_check_manifest_sha256`
and `check_manifest_sha256`, in order. The object names the selected correction,
its immediate source check and its own re-check. The `checker` field records the
independently selected Vision check.

For a selected correction, seal its bundle and every ancestor correction at
`ocr/corrected/<manifest SHA-256>/`. Seal every source check in the chain, the
selected correction's re-check and the independently verified Vision check at
`ocr/check/<manifest SHA-256>/`. Seal the complete Vision bundle once. Copy the
original bytes and reuse any already sealed bundle. Freeze the registry, PDF,
waivers, [parser approvals](frameworks-ocr-approvals.md#snapshot-and-rollout)
and ledger through the largest sequence among all sealed bundles, with its
existing ledger dependencies. Use the same registry and waiver bytes for
selection and sealing.

## Verify from Vision up

Before publication, capture verifies every proof named by the sealed selection.
For registry v3 correction opt-ins, replay the OCR gate and compare its
selection with capture. For Vision-only registry v1/v2, verify the sealed Vision
and checker proof at capture and defer waiver coverage to `parse`. Test that
capture seals a Vision selection with an exact waiver whose coverage fails
`parse`. The [parser approval check](frameworks-ocr-approvals.md#parser-input)
runs when a caller requests parser input. Replay uses only sealed bytes.

Verify the Vision proof and follow the selected correction's exact source check
to discover each [base](frameworks-ocr-corrections.md#base-reading). Check the
row's source check digest against the selected correction's manifest. Enforce
the depth bound while walking and require strictly earlier ledger references for
dependencies. Refuse an unresolved or inconsistent link.

Verify the chain from Vision up. For each correction, prove its source check
against the verified base pages and root JPEGs. Recompute the batch descriptor
and bindings and verify the replies and receipt times. Use the import edit proof
and match the sealed `edits.jsonl` bytes and `pages_sha256` before passing those
derived pages to the next check. Verify the selected correction's re-check over
all derived page pairs and apply the gate to that check. Also verify the row's
independently selected Vision `checker` as for a Vision selection, even when it
differs from the first source check. Only the selected correction's re-check
decides OCR gate admission. Apply the original Vision proof and check path for
Vision. The same walk proves a legacy single-round correction bundle sealed in
an amended snapshot 4. A bad selected dependency is a snapshot integrity error.
Replay requires no agent, renderer, live ledger, provider or current terms
window.
