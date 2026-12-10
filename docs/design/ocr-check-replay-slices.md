# OCR batch replay slices

Proposed. This note owns the delivery order, file ownership and first tests for
[OCR batch capture replay](ocr-check-replay.md),
[batch response enabling](batch-response-enabling.md) and the
[batch response guard](batch-response-guard.md). Those notes own the behavior;
the bridge ships every slice with writers dormant.

## Rules

Paths below are relative to `apps/corpus/internal/` unless stated otherwise; a
directory prefix scopes only its listed files. Run slices sequentially in number
order. Each file has one owner, including its test siblings; later slices use
its interfaces without editing it. Later slices may append named queries to
`apps/corpus/sql/ocr_batch_replay.sql` and regenerate `store/`, never changing
an earlier query. Keep each non-test file under 400 lines. All new writer paths
stay dormant through the bridge. Regenerate sqlc output with `make generate`;
observe each named test fail before its implementation. Slice 7 also owns the
shared session-lock release in `batchapi/contract_guard.go`, the
`ErrSubmissionNotFound` sentinel in `ocrcheck/batch_replay_repository.go` and
the `ambiguous_identity` handling in `ocrcheck/batch_replay_create.go`.

Use synthetic fixtures without paid calls. Run offline tests for `batchapi`,
`classify`, `ocrcheck` and `cli`, then `make test-integration`,
`make test-proof` and `make pre-push` before enabling.

## Slices

1. Transport and decoding, about 250 non-test lines. Own `batchapi/` files
   `raw_response.go`, `sdk.go` and new `batch_decode.go`. First test: complete
   JSON followed by a read error reports incomplete transport. Add richer raw
   methods behind compatible old return adapters and the one shared decoder.
   Cover a body over the capture bound, read in bounded memory as overflow.
2. Catalogue, journal and gate storage, about 550 lines excluding generated
   files. Own `apps/corpus/migrations/` files `00021_ocr_batch_replay.sql`, with
   the journal tables, lookups and journal constraints, and
   `00022_batch_response_guard.sql`, with the gate and its
   [guard](batch-response-guard.md#mutation-guard-scope); own
   `apps/corpus/sql/ocr_batch_replay.sql`, generated `store/` files, new
   `ocrcheck/batch_replay_repository.go`, the
   [invocation guard](batch-response-guard.md#invocation-guard) in new
   `batchapi/contract_guard.go`, and the
   [store-root resolver and marker files](batch-response-guard.md#store-roots-and-markers)
   in new `batchapi/store_roots.go`. First test: submission lookup includes
   another checker's terminal members.
3. Shared capture and receipt helpers, about 350 lines. Own new `batchapi/`
   files `response_capture.go`, `response_capture_read.go` and `receipt.go`.
   First test: missing version-2 completeness or conflicting Create ids cannot
   establish a receipt; complete retained evidence works without a client. Cover
   a capture file over the bound.
4. Classification adapters and version-2 writer, about 450 lines. Own
   `classify/` files `provider_batch.go`, `receipt_verification.go`,
   `retained_intents.go`, `retained_required.go`, `retained_json.go`,
   `repository.go`, `submission.go` and new `provider_contract.go`, `cli/` files
   `classify_run.go`, `classify_articles.go` and `classify_submissions.go`, and
   new `batchapi/response_contract.go`, plus `classify/results.go` for
   `providerError`. `openSubmissionRunner` takes the run mode, write or
   read-only (`--dry-run` and the flagless listing), returns a close function
   that releases the invocation lock before the pool closes, and wraps the
   provider client so every call checks the lock first. First test: with a gate,
   Create writes a complete version-2 capture and saves in an explicit guarded
   transaction; without one, the exact old bytes. Cover old-format rebuild, a
   historical receipt, the store marker, conflicting gates, hashes and charges.
5. Create reducer, about 300 lines. Own `ocrcheck/batch_capture.go` and new
   `ocrcheck/` files `batch_receipt.go` and `batch_replay_create.go`. First
   test: published Create restores a receipt before stale marking, with no
   Create call. Cover rejection, all member states, applied-mark rollback and a
   `capture_too_large` Create.
6. Get and candidate binding reducers, about 350 lines. Own new `ocrcheck/`
   files `batch_replay_get.go` and `batch_replay_binding.go`. First test:
   incomplete version-2 2xx Create reconciles through sequenced Get without
   another Create. Cover the identical legacy route, frozen accounts, incomplete
   membership proof, duplicate application, atomic receipt/Get commit and a
   `capture_too_large` Get.
7. Guards and discovery, about 250 lines. Own `cli/ocr_check_run.go`,
   `ocrcheck/lock.go` and new `ocrcheck/batch_capture_scan.go`. First test: an
   orphan from another checker blocks admission. Cover shared-root exclusion,
   lock loss, a read-only scan under both guards, an older binary's unversioned
   Get on a journaled submission kept as historical evidence, and a workshop OCR
   lock key distinct from the invocation key.
8. Runtime wiring and cutover, about 350 lines. Own `cli/ocr_check.go` and
   `ocrcheck/` files `sdk.go`, `batch.go`, `runner.go`, `recovery.go`,
   `repository.go`, `attempts.go` for `safeError` and new
   `batch_replay_contract.go`. First test: restart applies a saved Get once
   before the next sequence or client construction. Cover dry runs,
   ended-download restart, old-writer refusal and the rollout interruption
   matrix. Open the invocation guard here, wrap the provider client so every
   call checks the lock first, and make every attempt write an explicit
   transaction through the opener. It also owns new `ocrcheck/` files
   `batch_replay_evidence.go`, `batch_replay_reconcile.go`,
   `batch_replay_discovery.go` and `batch_replay_preflight.go`, new
   `cli/ocr_check_scan.go`, and the batch lock in `checkClaims` and the Create
   reducer's attachment.
9. Signed image releases on the MacBook, about 350 lines. Own new
   `internal/releaseverify/` files `image.go`, `host_bundle.go` and
   `workshop_contracts.go`, the image kind in `manifest.go`, `policy.go` and
   `verify.go`, the `image` kind in `internal/releasefetch/` files `fetch.go`,
   `registry.go`, `staging.go` and `staging_entries.go`,
   `apps/corpus/internal/cli/release_input.go`, new fixtures in
   `internal/releaseverify/testdata/image/` and new
   `deploy/host/updater/image_manifest_parity_test.py`. First test: Go and
   `deploy_verify.parse_release` accept and refuse the same manifest fixtures.
   Cover real Cosign with a test root offline, a `rollback.yml` identity, wrong
   ref, commit or requested tag, bundle hash mismatch, every unsafe archive
   entry, every descriptor rule and a check of the committed descriptor.
10. Record command, about 350 lines. Own new
    `apps/corpus/internal/cli/batch_contract.go`, its line in `cli/cli.go`, new
    `batchapi/` files `contract_record.go`, `contract_retained.go` and
    `build_identity.go`, and the enabling, restore and offline recovery
    procedures, with `CORPUS_CHECKPOINT_DIR` and both store roots, in
    `docs/runbooks/corpus-local.md`. First test: database loss restores a
    version-2 gate only with an authenticated enabling authorization. Cover a
    `go run`, dirty, mismatched or foreign build; a held invocation lock or
    `check.lock`; an identical gate and a compatible gate from a newer release
    that succeed unchanged after retention and marker repair; an incompatible
    gate or marker refused before any write; an existing retained directory that
    matches, differs or carries an extra file; a tampered sibling; a marker that
    exists, differs, is a symlink or is unreadable; a disabled trigger, role
    default, session default or replica role; crashes at each step; and a
    checkpoint round trip that keeps the gate and triggers.

Slices 2, 4 and 8 test the guard table for each guarded table and statement, the
gate table's codes, `gate_missing` with only a marker present, nested or equal
roots, `gate_changed`, `lock_lost` after the lock session is terminated and kept
through the error sanitizers, `read_only` dry runs that still count tokens,
concurrent workers sharing the lock connection, autocommit refusal, an old
writer refused before any Create, the close function releasing the lock, and
classification writing exact old bytes without a gate and version 2 with one.
