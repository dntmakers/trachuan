# Singapore collection and fetch safety

For [Singapore sources](sg-sources.md). Only the MacBook Temporal worker and the
primary's fixture recorder contact SSO. Host, CI, evaluation and readers use
frozen evidence. Both clients use the same admission function from the first
fixture. The [fixture budget](sg-sources.md#fixtures-to-record) is a separate
hard limit. Fixture approval never authorizes a timing run or bulk collection.

## Measure before bulk collection

The [VBPL gateway defaults](budgets.md#pipeline) of 16 requests per second and
16 in flight are comparison ceilings only. SSO has no measured throughput,
approved bulk profile or completion estimate. Set `CORPUS_SSO_RPS` and
`CORPUS_SSO_IN_FLIGHT` explicitly within the reviewed profile. Refuse missing or
higher settings. A stricter site condition always wins. Never raise either limit
automatically.

1. Verify [permission](sg-sources.md#permission-before-collection-and-serving)
   and fixtures first. Replay the proposed workload offline, including pause,
   [cache controls](sg-cache.md#full-fetch-controls) and recovery. Before any
   live timing, review and freeze a small permitted sample, exact routes,
   repeats, limits on total attempts, bytes and elapsed time across all
   profiles, stop conditions and the allowed window. Include policy checks,
   control reads, retries and fragment fallback in the cap. Stop on exhaustion.
   No load test against the live catalogue.
2. Pin the machine, power mode, network, software, recipes, stage boundaries,
   worker counts, cache state and other load. Reserve a
   [local run](../runbooks/corpus-local.md) without a competing heavy job.
   Measure Vietnam on the same machine first. Keep the VN run IDs, settings and
   comparable stage timings. Use the
   [November VN refreshes](../research/sg-ingest-2026-12.md) only as historical
   comparators. Both had prior data and different timing boundaries. Neither
   measures cold ingest, saved bandwidth or SSO capacity.
3. Start with a reviewed serial control. Test only individually reviewed fixed
   profiles, smallest concurrency first, with the same sample and controls. Keep
   one request rate fixed when comparing concurrency. Test another rate only as
   a separate approved comparison. Stop the trial on access or load signals,
   breached bounds, changed source conditions or unequal output.
4. Require repeatable results on at least two complete passes of each tested
   profile within the approved allowance. Select the lowest stable concurrency
   meeting the measured VN target, then the lowest qualifying rate. Review the
   evidence and freeze the selected settings and stop thresholds in
   [budgets](budgets.md#pipeline) before bulk access. If none qualifies or
   evidence is incomplete, keep bulk disabled and review the shortfall. A
   changed permission, workload class or client requires fresh review.

### Samples and acceptance

Rendered samples alone cannot qualify any route. Verify selected routes against
recorded responses before freezing a trial. The trial freeze carries the test
`TestTrial_UnverifiedSamples`: rendered DOM cannot qualify home, catalogue or
edition routes without a recorded response.

- Unverified. `sg-current` must pin the Act and SL listing pages, identifiers,
  history selectors and current editions for PSA2019, BA1970, PDPA2012 and
  CA2018 and the candidate current SL views in fixtures 18 and 20. Include a
  large Schedule, a table and a fragmented body. Pin actual sizes, outline
  counts and URLs after verification. Replace missing examples only by reviewed
  equivalents before freezing. Use a bounded partition manifest for trials,
  never a publication snapshot.
- Unverified. `sg-history` adds the candidate PSA2019 and SL dated examples in
  fixtures 12, 13, 19 and 21. Measure backfill separately before allowing that
  workload.
- Unverified. `vn-matched` pins actual VN document keys from a measured run,
  matched by edition count, body size, provision and chunk count bands for each
  SG sample. Record the manifests, deviations and source-specific work such as
  attachment reads. An unmatched band or missing VN stage timing leaves the
  comparison open.

For both countries freeze two input sets A and B, each with a clean reference.
Use [isolated trial stores](sg-cache.md#first-collection-and-isolation) for SG.
Start each profile with an empty store and **cold** unconditional reads of A.
Run **warm** as a new run of A using only that trial's verified baseline. Run
**incremental** from A to B and compare with a clean B in another empty store.
Interrupt a separate cold run mid-fetch and **resume** it. Require clean A
output for warm and resumed runs. No fixture or trial seeds production. All live
traffic shares [one rate budget](#one-clock-and-lock).

Report seconds per 1,000 complete editions and per million original source bytes
alongside absolute times. Include one changed edition, an addition, a removal
and unchanged controls. Use recorded transitions or inject them offline when
live changes are unavailable. Separate simulated and live evidence. Never count
replay speed as source throughput. Repeat clean and warm comparisons against the
same captured responses offline if live inputs drift. Requalify live timings on
comparable inputs before selecting a profile.

Require equal output within each country for the same inputs across profiles,
cache modes and a forced clean run. Compare canonical hashes of membership,
editions and intervals, sanitized bodies, ordered provisions and anchors,
relations, gaps, chunk inputs, vector rows and logical build inventory. Exclude
run IDs, observation times and physical index layout. Require identical read and
search fixtures under the same recipe. No missing or extra item, stale edition
or unaccounted difference passes.

Record wall time from start through build, each stage from planning through
close and checkpoint, and source time through fetch. Include queues, waits,
retries and offline processing. Show closed-window time and active time
separately. Report seconds per edition, provisions and chunks per second,
request and item p50/p95 with sample counts, peak in flight, achieved starts per
second, status counts, timeouts, retries, pauses, bytes transferred and
expanded, plus [reuse counters](sg-cache.md#evidence-and-tests). Keep trials,
failures and stop reasons together. Count concurrent wall time once.

For each matched mode compare the slowest complete SG pass with the measured VN
median in wall seconds per edition through fetch and through build. Both ratios
must be at most one to claim parity. Show per-stage differences even when totals
pass. Require no denials, throttling, challenges, timeouts, 5xx or control
failures and p95 within the predeclared limit per route class on every pass. Set
that limit from the serial control before testing parallel profiles. Do not
infer parity for an unmeasured mode or a full release from a sample. Forecast
windows only after discovery measures actual counts and the trial establishes
requests and bytes per edition, including fallback and controls.

## Parallel work within a stage

Keep [workflow](../../apps/corpus/internal/workflow/build.go) barriers. Process
independent partitions and known pages in parallel within `discover`. Respect
pagination dependencies and complete each pass before its successor. Only after
discovery closes and checkpoints may `expand` read histories in parallel. Only
after expansion closes and checkpoints may `fetch` read frozen editions and
independent fragments in parallel. Prefer a verified whole body per edition. Use
[cache ownership](sg-cache.md#concurrent-work-and-recovery) and reconstruct in
outline order regardless of completion order. Finalizers never call SSO.

Offline `extract`, `relate`, `chunk`, `embed` and `build` use VN batch
concurrency and [pipeline](budgets.md#pipeline) and
[indexing](budgets.md#indexing) limits. They can run outside collection hours.
Preserve frozen selections, [drift rules](sg-sources.md#discovery-and-retrieval)
and generation fences across as many windows as needed.

## One clock and lock

Enforce the [terms](sg-permission.md#conditions-and-rules) window
`[03:00,07:00)` in `Asia/Singapore`. It grants no rate or concurrency. Apply
stricter terms immediately and review replacements here before resuming.

One operator account owns an exclusive machine-wide `flock` on
`$HOME/.cache/trachuan/sso/sso.lock` across checkouts. Keep its inode stable
until all responses close, transfers join and outcomes persist, then unlock. Use
a dedicated 0700 directory and 0600 files. Leave the heavy job locks alone.
Before `sso init`, `sso status`, `sso resume --reconciled` or
`sg-fixtures capture` (also with `--resume`), check
`$HOME/.cache/trachuan/locks` for `sso.lock`, `sso-state.json` or `sso-open`.
Any of these names, even a broken link, or an uncertain lookup fails every
command with `legacy state` before mutation, status reporting or network access.
An absent directory is clear. Never choose between two state sets. Retire old
clients, drain and reconcile under the old lock, then move the complete state
offline, preserving the lock inode, pause, marker and deadlines. Stop on partial
or conflicting state.

One session limits every attempt, including policy, retries, controls and
fragments. Hold a slot through response close. At `admission.Start` check
permission, window, shared and [run pause](source-execution.md#source-pause),
reserve budget and pace connection starts before DNS. Start setup once with the
transfer context. Reject late, missing or repeated starts. Keep all I/O
cancellable. Finalize even unsent reservations.

Variable setup time can bunch requests. Also serialize HTTP writes after TLS
with a separate turn per request. For each phase use monotonic time, burst one,
no catch-up. Wait a full interval from the preceding write's return before
writing again. After waits recheck the gates and live reservation without
charging twice. Set the write deadline to the earliest caller, attempt or
guarded window deadline. Refuse deadline errors. Immediately before writing,
check cancellation and time under the same gate as pause. Cancel by closing the
connection, including during a blocked write. Count any partial write as sent.
Release the write turn before reading. Never hold the admission mutex during
I/O.

The serial recorder finishes classification and persistence before admitting
another request. In parallel, make the last check and registration of the sole
active writer atomic with pause. Call the write directly in that turn, with no
intervening queue, callback or goroutine handoff. Pause closes admission and
cancels all transfers, including that writer. Close its connection and wait for
the turn to drain before acknowledging pause. A pause that wins registration
prevents the write. If registration wins, at most one admitted write can race
cancellation, bounded by its write deadline. Bytes already handed to the socket
cannot be recalled. No later writer may start.

Initialize the lock and sibling `sso-state.json` once. Before traffic set the
open flag and create `sso-open`. Clear both only after clean drain. Either
surviving means a crash. Use owner-only regular files and synced atomic state
replacement. Persist UTC high-water time, `paused`, longest `Retry-After`,
measured limits and profile on session boundaries, pause and back-off. Stored
limits grant no new profile. Missing, corrupt or unsafe state, failed writes or
uncertain time close admission until reconciliation.

Require confirmed clock sync. Check UTC against persisted time on entry. Compare
UTC and monotonic elapsed time from intact `time.Now` samples throughout. Refuse
rollback, missing evidence or drift beyond the
[clock guard](budgets.md#pipeline). Apply the guard inside both window edges.

On handoff wait out the slower pacing interval and any longer server deadline.
After a crash stop until the owner reconciles denials, unrecorded attempts and
charges. Charge uncertain work conservatively or stop if unbounded. Require
explicit clearance, 30 seconds from takeover plus the slower interval and
approved serial control. Never inherit starts or increase limits on restart.
Change profile only with explicit approval while paused and drained. Preserve
all deadlines. Bound each attempt to 30 seconds and guarded close. Close never
clears a pause.

## Window close and attempt accounting

At close stop new sends and cancel transfer contexts with a distinct
`window_closed` cause. Leave the activity context alive to drain and record
outcomes. Before classifying that cause or a refused late start, the SG batch
atomically moves the matching running generation to `cancelling`. Accept a
concurrent cancellation for the same generation. Fence stale generations and
preserve a source denial even if it races close. Discard partial data. Leave
unfinished items pending without `commitItem`, `processFailure` or item retry.
Return `BatchResult{Cancelling:true}` with nil activity error, including after
activity replay. Every batch rechecks the fence before another item or commit.
Keep complete committed items. Let the existing
[workflow](pipeline.md#run-lifecycle) drain batches and mark `cancelled` without
closing the stage. Reopen with `corpus start` at the same stage in an allowed
window after checking pauses. A failed state write blocks dispatch and requires
reconciliation.

Give SG its own workshop attempt ledger across `discover`, `expand` and `fetch`.
Leave the VN `run_source_request` table and commit path alone. Migrate this
ledger with collection admission. Before each dispatch commit a reservation
under a unique attempt ID with run, generation, stage, item, worker session,
route class, purpose, retry ordinal, start time and maximum byte charge. Use the
SHA-256 of the item key and reserve the sum of wire and expanded byte limits.
Cover policy, controls, conditional requests, retries, refusals and interrupted
work. For probes outside a run use the same ledger with a fixture or trial ID
instead of run coordinates. Never put a URL or a question in telemetry.

Bind a budget to one run ID across generations, one fixture capture or one trial
across all profiles and repeats. Freeze the caps on first reservation. Use the
[route classes and recorder purposes](sg-sources.md#route-allowlist). Reserve
`history` for a future separately reviewed history endpoint. No current URL
produces it. Workers may also use `expansion`, `conditional`, `control` and
`fallback`. A retry keeps its budget and purpose under a new ID.

A source denial wins over overrun, then overrun wins over window close and
caller cancellation. Preserve every safety effect independently of the outcome.
Even a stale generation's real overrun pauses the shared session and blocks its
own scope. Check the generation separately. A stale worker cannot commit, change
another generation's run state or escape its charge. A duplicate ID or exhausted
budget alone never pauses another run or commits a failed item.

Only the first reservation permits a send. Identical replay keeps the original
time. Reject changes to session, coordinates, limits or purpose. Pause and
reconcile on ledger write failure. Reject invalid or unsent status as unknown.

Carry an explicit `overrun` bit from transport through observation, completion,
replay comparison and manifest. Set it on any response limit breach, including
wire or expansion alone, framing, interim count or aggregate bytes. Never infer
safety from the sum. Keep measured counts even on denial or cancellation. In one
transaction charge the full reservation and permanently block that scope. Pause
admission, discard the body and invalidate the trial. Reconciliation cannot
refund or reopen that scope.

Finalize by ID on response close or failure, independently of item commit and
transfer cancellation. For fixtures follow the
[write order](sg-fixture-recovery.md#write-order). Install any retained object
before `Finish` and sync the manifest line afterward. Record actual sends,
status when known, outcome, elapsed time, wire and expanded body bytes including
partial reads, and any pause. Repeating the same completion is a no-op. Reject
conflicts. Coalesced waiters link to one ID and never count as sends. On a crash
retain unfinished reservations as uncertain and charge their full attempt and
byte limits. Reconciliation leaves `outcome` null and never finalizes a
reservation. A non-null outcome always requires an ordinary line for
[fixture recovery](sg-fixture-recovery.md#ledger-and-manifest). Never invent an
exact measurement. Missing writes or uncertain attempts invalidate a timing
trial. Reconcile the ledger with the session marker and any restored checkpoint
before admission. Test close before send, during a control, during fetch and
after body close, including a concurrent denial, crash, duplicate completion and
next-window resume. Require no late HTTP, false gaps, lost charges or double
counting.

## Transport and evidence

Apply the [shared HTTP rules](sg-transport.md) to every connection and response.
The [recorder](sg-recorder.md#manifest) defines safe evidence.

Test [recorder cases](sg-recorder.md#tests) and 16 concurrent workers under
lower and boundary profiles. Inject clocks, resolvers and transports. Prove slot
ceilings, no automatic increase, process exclusion, handoff, crashes around
sends and pauses, rollback, corrupt state and changed peers. Close with 16
active transfers. Require zero late sends, no partial adoption and correct
next-window recovery.
