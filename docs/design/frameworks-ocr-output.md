# Framework OCR output and signing

Shared output rules for builds and OCR routes with licensed inputs, and the
signing boundary, for [framework OCR](frameworks-ocr.md) and
[its freeze](frameworks-ocr-freeze.md).

## Shared output

From CLI entry to exit, hold all shared output until the build can classify its
inputs. On resume, classify from the sealed registry before any progress output.
On a new run, classify the registry to be captured. For licensed inputs or
inputs whose classification cannot be verified, emit exactly the fixed line
`frameworks build started` followed by LF on stdout. Suppress other stdout,
stderr, child streams, logs and metrics. Return the normal command exit status.
A signal that ends the orchestrator itself (SIGQUIT, SIGKILL) may leave stdout
empty; it never adds anything else. The gate starts when `main` starts: Go
runtime output that the operator enables through `GODEBUG` before `main` carries
no input data and is outside it. The child watches its control socket and
cancels its work when the orchestrator is gone.

OCR prepare, dry run, abandon and retry emit no shared payload or outcome
details. Keep attempt IDs, outcome details and diagnostics in checked private
files. See
[licensed material](frameworks-access.md#licensed-material-and-where-it-may-be)
for the metadata boundary. Apply the same output rule to early setup and
validation errors. Keep command diagnostics in memory until a private work path
has been checked, then write them to
`FRAMEWORKS_WORK_DIR/diagnostics/<UTC time>-<32 lower-case hex>.log` (mode
`0600`, checked like the OCR root); without a checked path they are dropped at
exit.

Successful correction and corrected re-check exports return a run ID under
[the private handoff contract](frameworks-ocr-correction-dispatch.md#private-handoff).
Every `agent-import` uses only its exit code on the shared channel. Suppress
both streams at parent entry, including before the run kind is known. Keep
import outcomes in the private handoff and parser acceptance results under the
checked work root.

`ocr --dry-run` verifies local roots, registry metadata, the PDF size and hash,
and scan eligibility only. Make no provider call, including OAuth, identity
preflight and token counting. Create no debit or bundle, and leave `ocr/`
untouched: it belongs to init and the ledger, and the dry run needs neither.
Under `FRAMEWORKS_WORK_DIR/ocr-estimates/` (mode `0700`, checked like the
diagnostics path), write a private canonical JSON file per invocation, with a
random 32 lowercase hex basename and `.json` suffix. Its keys are
`schema_version` (integer `1`), `code`, `version`, `pdf_sha256`, `page_count`,
`vision_requests` (one per physical page for a fresh reading), and
`checker_reservation_microusd` (the largest worst-case reservation among the
edition's registered checker recipes, including all approved billable calls).
For a per-run recipe, use its maximum admissible reservation. Shared output
carries no estimate or path.

## Signing

Under the [build threat model](frameworks-build.md#runs-resume-and-failure),
which covers accidental changes and trusts processes running under the build
account, an `ocr_blocked` candidate cannot be signed. The evaluator restores the
exact dump and refuses `quality_pass` when any blocking gap exists. The signer
trusts the evaluator report, verifies its binding to the dump SHA-256 and
requires `quality_pass=true`. The signer does not restore the dump. A hostile
same-UID process could forge the report and lies outside this guarantee.
[Signing checks](../../deploy/github/frameworks_release.py).
