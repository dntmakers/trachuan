# Framework OCR acceptance

`corpus frameworks ocr acceptance <code> <version>` runs the
[OCR selector and gate](frameworks-ocr-corrections.md#re-check-selection-and-replay)
against checked local inputs for one registered edition. This includes an
eligible `guide` PDF whose edition has no parser. Validate the complete waiver
file and use the requested edition as the only waiver scope. Exclude all other
editions from coverage checks. The command resolves the selected reading before
[parser input](frameworks-ocr-approvals.md#parser-input). Its `admitted` means
OCR proof, checker and waiver readiness. It reads no approval file and invokes
no parser. Leave the registry and release inventory alone. Follow the
[shared output rules](frameworks-ocr-output.md#shared-output).

Under the OCR lock, publish a checked private directory
`ocr/acceptance/<run ID>/` (mode `0700`, ID of 32 lowercase hex digits) by
exclusive sync-and-rename. Write `decision.json` as canonical JSON with ordered
keys `schema_version` (`1`), `code`, `version`, `pdf_sha256`,
`reading_manifest_sha256`, `check_manifest_sha256`, `verdict`, `admitted` and
`pages_sha256`. Unavailable digests and verdict use null. When `admitted` is
true, use the same reading resolver as parse to write temporary
`resolved-pages.jsonl`. Use the canonical Vision page row format with exact
resolved text and image digests, one row per physical page. Before publication,
hash the staged bytes including line endings and match the selected reading's
proved page stream digest. For Vision use the `pages.jsonl` file reference in
its manifest. Store that digest as `pages_sha256`. A blocked decision has a null
`pages_sha256` and no resolved reading file. Both files use `0600`.

The private reviewer uses those resolved pages with the registered PDF for
[parser acceptance](frameworks-parsers.md#private-acceptance-before-enabling-a-parser).
Treat the resolved reading as temporary private material. Remove it from the
acceptance directory after the review and retain the private decision record.

## Synthetic acceptance

Check a parser-less edition with an eligible `guide` PDF and a waiver scoped to
that edition. Include a second edition with invalid waiver coverage and verify
that only the requested edition's coverage affects admission. A malformed waiver
file shape still fails. Compare accepted Vision and corrected page streams byte
for byte with parse's resolver. Refuse a digest mismatch before publishing the
directory. A blocked edition publishes only the decision.

Run acceptance with no approval file and again with a malformed approval file.
Require the same exported reading both times. The same malformed input fails
build and local OCR parser commands, including the edition diagnostic, edges,
title import and title check. With a matching approval, compare the parser's
input with the acceptance reading.
