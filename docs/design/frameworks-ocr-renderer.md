# Vision renderer upgrades

Each [registry entry](frameworks-ocr-freeze.md#registry-and-scan-eligibility)
selects exactly one Vision recipe. The code designates one ID as current, now
`vision-ocr/builtin-latest/framework-ocr-vision-2`. Select it by ID even if
several recipes name the same Poppler version. Both entries below use schema 1.

| Vision recipe ID                                   | Producing Poppler | Use                             |
| -------------------------------------------------- | ----------------- | ------------------------------- |
| `vision-ocr/builtin-latest/framework-ocr-vision-1` | `26.11.0`         | Verify or restore paid evidence |
| `vision-ocr/builtin-latest/framework-ocr-vision-2` | `26.12.0`         | Prepare and verify evidence     |

Derive the bundle key and the recipe file size and digest from the selected
[canonical bytes](frameworks-ocr-freeze.md#canonical-bytes-and-recipes). Reject
unknown IDs and mismatched references. Never try a second key.

Both `pdfinfo` and `pdftoppm` must match the
[live Poppler version](../../internal/pdftext/exec.go). For every registered
recipe, repeat scan eligibility, check ledger proof and compare all JPEGs byte
for byte in physical order. A count or byte mismatch makes Vision `invalid`.
Runtime failures stop capture. Keep checker selection independent under the
[capture rules](frameworks-ocr-freeze.md#capture-and-replay).

Only the current recipe may debit, send or retry a Vision page. For an older
recipe, allow ledger recovery and restore bundles without a debit only from
complete verified paid readings whose image hashes match every rerendered page.
Keep the original recipe and key. Missing or mismatched evidence blocks
preparation before a Vision debit or send. Verified bundles remain eligible for
checker, agent and correction work under their own terms and budgets.

Replay verifies the recipe against the frozen registry, including checker-only
inputs. It uses sealed bytes without a renderer. Deploy compatible readers
before registering a new recipe. A change in rendered bytes requires a new ID
even when the Poppler version is unchanged. Never change a known recipe.

Before merging an upgrade, run local capture for each enabled OCR edition
without provider calls and compare all enabled PDF parsers with their
[private baselines](frameworks-parsers.md#private-acceptance-before-enabling-a-parser).
Stop on any discrepancy. Review changed records against the source. If images
differ, require a fresh capture under the new recipe and repeat the approval and
budget checks before enabling it. Keep the existing release intact.
