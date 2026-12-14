# Singapore ingest implementation plan

> Execute under the repository workflow with superpowers:subagent-driven-development. Check each behavior before widening the scope.

**Goal** Build and measure a cold download, verified refresh and interrupted replay without any legacy download dependency.

**Architecture** Keep immutable local objects separate from run evidence. Offline trials use the same object checks as collection. Keep production closed until source permission, fixtures and measured profiles are available.

**Tech stack** Go, PostgreSQL, Temporal and the existing corpus CLI.

**Spec** [Cache](../design/sg-cache.md), [collection](../design/sg-collection.md), [sources](../design/sg-sources.md) and [release dependencies](../design/countries-rollout.md#patch-order).

## Global constraints

Use the `sg` source `sso`. Preserve Vietnam behavior. No GCP import. Keep trials, fixtures and production separate. Apply [pipeline limits](../design/budgets.md#pipeline). Every live request needs permission, a measured or approved profile and the shared admission path. No public release from a trial.

## Review focus

- A same-size change must fail integrity verification.
- A trial or an uncommitted object cannot supply a production baseline.
- Concurrent duplicate writes must expose only complete content.
- A partial read, cancellation or missed deadline cannot become a hit.
- A warm run must yield the same ordered content as the clean reference.

---

### Task 1. Verified local objects

Files under `apps/corpus/internal/sgcache/` are `store.go`, `object.go` and their tests. Separate helpers by concern. No source or workshop access.

- [x] Prove `TestStore_Isolation`, `TestObject_Corrupt`, `TestObject_Concurrent` and `TestObject_Cancelled` fail with an unimplemented store. Check invalid paths, links, length, SHA-256, partial files and namespace changes.
- [x] Implement `Open(root, purpose, id string) (*Store,error)`, `(*Store).Put(ctx context.Context, body []byte) (Ref,error)` and `(*Store).Read(ctx context.Context, ref Ref) ([]byte,error)` for sanitized bounded bytes. `Ref` contains `SHA256 string` and `Size int64`. Only `errors.Is(err,os.ErrNotExist)` means absent. Treat integrity failure separately from storage errors. Sync installation before returning.
- [x] Run `go test -race ./apps/corpus/internal/sgcache` and lint. Require a clean run.

### Task 2. Repeatable offline trials

Files `apps/corpus/internal/sgreplay/` and `apps/corpus/internal/cli/{cli.go,sg_cache.go,sg_cache_test.go}`. Consume the object API above. Never admit a network request or production metadata.

- [x] Fail `TestReplay_Parity` and `TestReplay_BadInput` for cold, warm, changed, removed, repeated and invalid inputs. Check deterministic identity, no extra origin reads, bytes and missed corruption.
- [x] Implement `corpus sg-cache replay` over explicitly supplied local sanitized page inventories A and B. Use isolated trial directories, bounded concurrency and counts. Report wall time, hash equality and bytes for cold A, warm A, incremental B and clean B. Label results offline.
- [x] Run race tests for both packages and the CLI, then exercise the command on real local source bytes. Compare profiles with identical inputs. Do not infer SSO network speed.

### Task 3. Source admission and evidence

- [x] Test the [shared clock, session, request ledger and cancellation rules](../design/sg-collection.md#one-clock-and-lock) with injected time, transport, crashes, refusal and restart. Prove 16 active transfers cannot cross close or defeat a pause.
- [x] Implement the admission logic in `apps/corpus/internal/sso/`, workshop ledger migrations under `apps/corpus/migrations/` and fenced batch outcome in `apps/corpus/internal/stage/batch.go`.
- [x] Require `scripts/itest.sh ./apps/corpus/...` and `make test-proof` under the heavy slot.
- [x] Read the terms and FAQ in a browser on 2026-12-13 and record them in [source permission](../design/sg-permission.md). The earlier HTTP 403 came from the remote fetch tool, not from the MacBook.
- [x] Connect the HTTP transport and sanitization to the shared admission path and verify the [transport checks](../design/sg-collection.md#transport-and-evidence) offline. Build the [fixture recorder](../design/sg-recorder.md).
- [ ] Capture the [23 candidates](../design/sg-sources.md#fixtures-to-record) inside the window per the [runbook](../runbooks/sg-fixtures.md), at most 30 total attempts. No further automated requests after a refusal without explicit clearance.

### Task 4. Measured source integration

- [ ] Freeze the observed selectors and inventory. Test each [edition and provision loss rule](../design/sg-provisions.md) against recorded fixtures before writing the affected reader. No inferred DOM or validator behavior.
- [ ] Connect `discover`, `expand` and `fetch` under `apps/corpus/internal/stage/` using the committed same-run and cross-run rules. Test changed content, missing controls, invalidated tags, earlier checkpoints and retry. Run the matched country trials and require [identical output](../design/sg-collection.md#samples-and-acceptance) before enabling full collection.
- [ ] Run `make test` and `make pre-push`, inspect the complete diff and require independent review. No publication without the [rollout gates](../design/countries-rollout.md).
