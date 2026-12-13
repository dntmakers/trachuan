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

- `sg-current` pins the verified Act and SL listing pages, identifiers, history
  selectors and current editions for PSA2019, BA1970, PDPA2012 and CA2018 and
  the SL candidates in fixtures 18, 20 and 21. Include a large Schedule, a table
  and a fragmented body. Pin actual sizes, outline counts and URLs after
  verification. Replace missing examples only by reviewed equivalents before
  freezing. Use a bounded partition manifest for trials, never a publication
  snapshot.
- `sg-history` adds the verified PSA2019 and SL dated examples in fixtures 12,
  13 and 19. Measure backfill separately before allowing that workload.
- `vn-matched` pins actual VN document keys from a measured run, matched by
  edition count, body size, provision and chunk count bands for each SG sample.
  Record the manifests, deviations and source-specific work such as attachment
  reads. An unmatched band or missing VN stage timing leaves the comparison
  open.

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

Unverified: Check the automated access hours, rate and concurrency clauses in
[Terms and FAQ fixtures 3 and 4](sg-sources.md#fixtures-to-record). Enforce the
reported `[03:00,07:00)` window in `Asia/Singapore` pending verification. The
window limits when traffic is possible and grants no request rate. Apply a
stricter condition immediately and review any replacement in this file before
resuming.

Use one machine-wide exclusive session `flock` on
`$HOME/.cache/trachuan/locks/sso.lock` under one operator account across all
checkouts and runs. Keep the inode stable. Exactly one process owns traffic
until it stops admission, closes every response, records each outcome and joins
all transfers. The owner runs one in-memory limiter for every attempt across
activities, including policy checks, retries, conditional reads, full controls
and fragments. Pace starts by monotonic time with burst one and no catch-up.
Hold one concurrency slot through response close. Recheck the window,
permission, shared pause, [run pause](source-execution.md#source-pause) for
workers and remaining budgets at dispatch after every wait. Serialize admission
with pause updates. Never hold the admission mutex during transfer.

A reservation alone cannot start a send. The transfer calls `admission.Start`
with its own context at the point of dispatch. Serialize this one-use handoff
with pause, recheck time and pace actual starts. The callback initiates work
without blocking. Keep connection setup and body I/O cancellable. A queued job
still needs a valid handoff at dispatch. Reject late, repeated or missing starts
and finish each reservation even when no request went out.

Initialize the lock and sibling `sso-state.json` once in a private directory.
Keep a separate `sso-open` marker until clean shutdown. Either a surviving
marker or the open flag in the state file requires crash reconciliation. Use
owner-only regular files and synced atomic state replacement. Record a
session-open marker before traffic, UTC clock high-water mark, `paused`, latest
`Retry-After` deadline, last stable measured limits and profile identity. Write
on session boundaries, pause and back-off. Clear the marker only after a clean
drain. Missing or corrupt state, unsafe files, failed persistence, clock
rollback or uncertain time closes admission. Check trusted wall time against
monotonic elapsed time during the session and persisted time on entry. Reconcile
before resuming. Stored limits never authorize a new profile.

The caller must confirm host clock synchronization before dispatch. Sample
`time.Now` with the monotonic reading intact. Compare UTC elapsed time with
monotonic elapsed time since the session opened. Refuse regression, missing
clock evidence or drift beyond the [clock guard](budgets.md#pipeline). Apply
that margin inside both edges of the window.

On handoff wait at least one full pacing interval at the slower rate and past
any stored deadline. An open marker after lock acquisition means a crash. Stop
until the owner reconciles possible denials, unrecorded attempts and budget use.
Charge uncertain attempts conservatively or stop if the bound is unknown. After
explicit clearance wait out the full 30-second attempt bound from takeover, then
the slower handoff interval. Select an approved serial control before resuming.
A crashed parallel session can only step down to that control. Never inherit
unused starts or increase limits on restart. Change a profile only with explicit
approval while paused and drained. Retain the prior delay and any longer server
deadline across that change.

Each attempt has at most 30 seconds and ends by closing time. Closing never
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
across all profiles and repeats. Freeze the caps on first reservation. The route
classes are `robots`, `terms`, `faq`, `home`, `catalogue`, `history`, `act`,
`sl`, `supplement` and `fragment`. Purposes are `policy`, `discovery`,
`expansion`, `body`, `conditional`, `control` and `fallback`. A retry has a new
attempt ID and keeps the same budget. A source denial takes precedence over a
simultaneous window close and parent cancellation. Check the generation
independently before returning that denial. A stale generation, a duplicate ID
or an exhausted budget cannot pause another run or commit a failed item.

Only the first reservation permits a send. An identical replay at a later time
keeps the original timestamp. Reject reuse with different coordinates, limits or
purpose. A failed ledger write requires a shared pause and reconciliation.
Record invalid or unsent HTTP status as unknown and reject the observation. For
a byte overrun keep actual counts, charge the full reservation, block the scope,
pause collection and invalidate the trial. Never accept partial content.

Finalize by ID immediately on response close or failure, in a transaction
independent of item commit and transfer cancellation. Record actual sends,
status when known, outcome, elapsed time, wire and expanded body bytes including
partial reads, and any pause. Repeating the same completion is a no-op. Reject
conflicts. Coalesced waiters link to one ID and never count as sends. A retry
gets a new ID. On a crash retain unfinished reservations as uncertain and charge
their full attempt and byte limits. Never invent an exact measurement. Missing
writes or uncertain attempts invalidate a timing trial. Reconcile the ledger
with the session marker and any restored checkpoint before admission. Test close
before send, during a control, during fetch and after body close, including a
concurrent denial, crash, duplicate completion and next-window resume. Require
no late HTTP, false gaps, lost charges or double counting.

## Transport and evidence

Allow only HTTPS on `sso.agc.gov.sg`, port 443 and reviewed routes. Reject
userinfo, fragments, controls, backslashes and ambiguous encodings. Use an
honest identifying client. Disable proxies, automatic redirects, speculative
fetches and hidden transport retries. Every new attempt takes the same gate.

In `DialContext` resolve the approved host once per dial. Normalize IPv4-mapped
addresses, reject zones, empty or mixed unsafe answer sets, and reject loopback,
private, link-local, unspecified, multicast, shared, documentation, reserved and
other non-public IPv4 or IPv6 destinations. Dial a validated numeric address
only. Check the connected peer against that exact address, port and public-range
rule before sending any HTTP data. Close on disagreement. Verify TLS against the
original hostname and retain its Host header. A name lookup before the dial
alone cannot authorize a connection.

Pause on 401, 403, 429 or a challenge even inside a 200 body. Stop new sends,
cancel outstanding requests, persist the shared pause and apply the durable
worker pause and commit barrier. Require explicit owner resume after reconciling
both states under the lock. Follow the
[local pause procedure](../runbooks/corpus-local.md#source-settings-and-pauses)
for affected runs. A `Retry-After` never clears a pause. Honor the longest
deadline across responses, including after restart. Stop for review on an
unparseable delay, a breached latency or error limit or a load signal. Never
probe for recovery automatically.

Never follow `Location`, even on the same host. Reject every 3xx except a
[verified conditional 304](sg-cache.md#fresh-evidence-in-a-new-run). Permit one
separately admitted retry for a transport or 5xx failure if still allowed, then
a source gap. Record other non-success responses without adoption. Capture
unexpected successful shapes for offline review. Limit compressed and expanded
bytes and tree depth before allocation under the
[ingest bounds](budgets.md#pipeline). Never execute scripts or render raw HTML.
Remove cookies, hidden session fields and tokens before retention. Store safe
status and headers, redaction record and retained-byte hash. Keep actual
observation times outside content identity.

With injected clocks, resolvers and transports, run 16 concurrent workers under
lower and boundary test profiles. Prove paced starts and slot ceilings, no
automatic increase, two-process exclusion, clean handoff, crashes around sends
and pause writes, clock rollback, corrupt state, denied access, retry waits,
redirect refusal and changed peers. Close the window with 16 transfers active.
Require zero late sends, no partial adoption and correct next-window recovery.
