# Capacity and rollout for two law corpora

Proposed for [law by country](countries.md) under the
[country release contract](countries-release.md). Use the existing 4 OCPU, 24 GB
A1 and one query model. No SG size, latency, connection peak or monthly bill has
been measured. The following allocations are admission proposals. Record
measured limits in [budgets](budgets.md) and [host budgets](budgets-host.md)
before production. An overrun stops admission, never silently drops a subject,
Schedule, version or rollback database.

## Inventory and build limits

The [first collection](sg-sources.md#discovery-and-retrieval) covers current
editions only. For each release count distinct instrument families, loaded
editions (`document` rows), provisions, chunks, distinct terms, nonzeros and
bytes independently. Include retained history and new versions in the forecast.
Count missing families and unfilled intervals separately. Require the
[matched timing trial](sg-collection.md#samples-and-acceptance) and
[cache proof](sg-cache.md#evidence-and-tests) before bulk collection. Measure
stage wall time, requests, windows, bytes and reuse again at full scale. A
sample alone cannot establish a full-run bound.

- Keep VN's [indexing limits](budgets.md#indexing). For SG replace the single
  document limit with separate instrument and edition ceilings. Initially
  enforce the existing 10,000 ceiling independently on both. Before raising
  either, use the complete discovery inventory and offline extracted counts to
  size a controlled full build and restore. Record the reviewed caps and prove
  memory, disk, deadline and serving gates with those inputs before enabling
  larger builds. Keep the 2,000,000 provision and 500,000 inserted chunk limits
  until separately measured and reviewed. At that chunk ceiling 1,024 float32
  components alone take 2.048 GB before HNSW, sparse vectors or text.
- Count only eligible current instrument summaries in public lists. Never list
  every edition. Keep the [per-response caps](budgets.md#request-limits) of
  10,000 entries and 1 MiB and the 64 KiB row bound. If either list limit is
  exceeded, require release-pinned keyset paging by country and document key
  before enabling SG lists. Verify complete, duplicate-free traversal. Preserve
  VN's unpaged response. A truncated list cannot prove coverage.
- Before each history batch, inventory its incremental cost, rebuild the whole
  candidate index and repeat all gates. Freeze the selected families in advance.
  Admit only whole verified edition bundles. Track remaining intervals as gaps.

## Sparse parity

Exact SQL defines the SG sparse answer. A timing extrapolation from Vietnam does
not qualify a serving path. Before the first SG pointer insert and every swap,
load the actual candidate's [postings](sparse-postings.md) in a private
candidate engine. Verify its database OID, country, release, eligibility inputs
and recipes and hand that same warmed engine to the resolver on successful
selection. Drop a failed candidate. A successful helper alone proves nothing
about the live engine.

Compare ordered chunk IDs and SQL-rescored values in both
[candidate pools](countries.md#sg-candidate-pools) with the exact reference on
every product case and a fixed set of date boundaries, gaps, overlapping
evidence, pinned editions, ties and repeated anchors. Exercise both
`in_force_only` settings and cursors across midnight. Assert that postings
actually ran, including eligible-set selection before cutoff. Require identical
shaped responses, abstention, ranks and citations. Repeat after dump restore and
each backfill. Keep the loader smoke on every open. Missing parity evidence,
disabled postings, excess load estimate, smoke failure or a timeout blocks SG
activation. After restart SG waits for a verified load. SQL remains a diagnostic
reference. VN retains its existing fallback.

## Two-country host envelope

Use decimal MB and GB unless marked otherwise. These tables budget a worst-case
overlap, including a VN reader during SG activation. Count shared memory once.
Use the existing
[host estimates and gates](budgets-host.md#host-memory-estimates) and
[capacity acceptance](web-public-documents-serving.md#capacity-acceptance). The
shared server ceiling applies to the total, including the nested rows.

| Memory                      | Allocation or refusal rule                                                                                                                                |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Go server                   | 2,156 MB total, measured at steady state and switch peak                                                                                                  |
| VN sparse                   | Charge measured active and retiring bytes and loader scratch to the server. Keep the 600 MB loader estimate gate.                                         |
| SG sparse                   | Same gate independently, adding edition intervals, family selection and per-request arrays to the estimate. Count the other country's resident index too. |
| Frameworks inside server    | Up to 256 MiB per live index. Include an overlapping index if present.                                                                                    |
| Shared caches inside server | At most the existing per-cache caps in aggregate across countries and generations. Reduce their combined allowance to the measured residual below.        |
| PostgreSQL                  | 4,500 MB estimate with one shared 4 GiB buffer pool. Measure private memory too.                                                                          |
| Query, web, Caddy           | 2,000 MB steady, 300 MB and 50 MB respectively. Measure cold query startup separately.                                                                    |
| Activation                  | 1,934 MB headroom for restore and HNSW. Include updater and transient helpers in host peak accounting.                                                    |
| Whole host                  | Within 24 GB including OS, page cache and workers. Require at least 2.5 GB free before activation.                                                        |

Compute available cache bytes as the server ceiling less measured non-cache peak
with both indexes, loaders, framework partitions, allocator overhead and
in-flight requests. Reserve that non-cache peak before admitting cache entries.
Never allocate each country's own full cache budget. Evict before loading a
candidate. Serialize loaders and refuse a negative residual. If smaller caches
miss latency gates, require a reviewed host budget change. Verify with cgroup
peak charges, process high-water marks and host available memory during cold
start, load, switch, cancellation and retirement. Do not sum shared RSS twice.

For each database record table, HNSW and index bytes, hot blocks, reads and hits
from PostgreSQL relation statistics before and after isolated and mixed runs.
Compare both working sets with the one buffer pool and observed OS cache. Prove
VN latency after warming SG and vice versa. The 4 GiB pool provides no
per-country reservation.

| PostgreSQL clients                                                            | Proposed maximum |
| ----------------------------------------------------------------------------- | ---------------: |
| VN reader plus summary                                                        |            4 + 1 |
| SG reader plus summary                                                        |            4 + 1 |
| VN public sample                                                              |                1 |
| Frameworks reader                                                             |                4 |
| Shared auth and optional admin                                                |            4 + 4 |
| One additional law reader and summary while switching                         |            4 + 1 |
| Restore, advisory lock, probes, monitoring, backup and other clients combined |               12 |
| Total                                                                         |               40 |

Explicitly cap the auth pool. Keep one sample connection across generations.
Only one extra reader group overlaps. A frameworks switch uses four of those
five slots. Drain previous work before the next switch. A coordinated pair stops
serving processes before opening replacement groups. Run smoke helpers
sequentially and count their connections inside the remaining allowance. Measure
all client backends with `pg_stat_activity` and pool counters through all
phases, including failed opens. Require at most 40 even with PostgreSQL
`max_connections` 50 and reader wait p99 at most 50 ms.

| Disk          | Projected peak                                                                  |
| ------------- | ------------------------------------------------------------------------------- |
| VN law        | Active database plus every protected VN retirement                              |
| SG law        | Active database including history plus every protected SG retirement            |
| Frameworks    | Active and all protected versions                                               |
| Data overhead | Auth, WAL, spool, pending databases, temporary index space and all staged dumps |
| Data volume   | Sum above below 42 GB of 60 GB, at least 10 GB free before activation           |
| Boot volume   | OS, images, logs, active, retained and staged models below 35 GB of 50 GB       |

Use measured database sizes, dump receipts, seven-day retirement inventory and
filesystem high-water marks through restore, rollback and backup. Include all
three target dumps for a coordinated change. Keep model rollback protection. At
the [published estimate](budgets-host.md#hosting-cost-monthly-ap-singapore-1),
20 additional billed GB cost USD 0.51/month in object storage or USD 0.85/month
on Balanced disk. Count requests, backup growth, actual allowances and the full
bill against the USD 60 target. No extra VM or model is assumed.

Run the [host search gate](budgets-host.md#host-memory-estimates) separately for
VN, SG and mixed traffic with distinct clients. Require p95 at most 1 s and p99
at most 2 s at two requests per second for five minutes. Repeat the full
public-summary load phases with both countries and frameworks active. Preserve
all phase-specific gates and record per-country and combined figures. Include
activation, rollback, sparse reload and country hold. Never infer failure or
success from the document count alone.

## Patch order

Each numbered software slice takes one patch tag after green CI. Keep public SG
output off until the gates pass. Repeat the
[contract rollout](countries-release.md#contract-rollout) for each independently
gated format. Software tags and signed corpus releases have separate sequences.

Each row below has one [lane](../../AGENTS.md#agents). For each Devops policy
change the primary synchronizes the embedded policy copy as a mechanical
same-commit check. No worker edits another lane. Never publish mismatched policy
bytes. Ship additive readers before new writers. Keep VN defaults during the
transition.

Keep live access disabled while delivering the adapters. Record the approved
fixtures only after session exclusion and transport tests pass. Prove
[store isolation](sg-cache.md#first-collection-and-isolation), shared admission,
stage barriers, control reads, recovery after local cache loss, complete offline
build and recipe readers before the first permitted small timing trial. Run the
[measurement gate](sg-collection.md#measure-before-bulk-collection) in isolated
trial stores before enabling the chosen profile. Start production with an empty
local store and fresh SSO reads. Repeat the measurement gate for history. No
patch tag, cached inventory or historical VN timing can substitute for a
measured pass.

1. Backend. Add country identity and VN compatibility fixtures.
2. Backend. Migrate workshop source checks and catalogue membership evidence.
3. Backend. Migrate workshop edition inventory, drift queue and bundle
   baselines.
4. Backend. Add shared collection admission and offline transport tests.
5. Backend. Add verified SG discovery after terms and fixture approval.
6. Backend. Freeze edition selectors and plan backfill.
7. Backend. Fetch versioned bundles with retry and same-run adoption.
   1. Backend. Isolate local SSO stores and commit verified baselines.
   2. Backend. Add conditional validation, full controls and invalidation.
8. Backend. Extract labelled provision trees and preserve ordered text runs.
9. Backend. Extract Schedule items and definitions.
10. Backend. Extract tables and forms with completeness checks.
11. Backend. Resolve date evidence and gaps.
12. Backend. Bind relations to editions and targets.
13. Backend. Add explicit compatibility map readers after schema allocation.
14. Backend. Add SG template and restore validation.
15. Backend. Build the SG chunk and span inventory.
16. Backend. Add English lexical encoding and statistics.
17. Backend. Load SG editions and compute the release projection.
18. Backend. Add English query validation and number lookup.
19. Backend. Separate dated candidate pools and family diversity.
20. Backend. Prove SG sparse postings parity against SQL.
21. Backend. Read edition ranges with context and gaps.
22. Backend. Add version timelines and continuation checks.
23. Backend. Bind the frozen SSO roster and SG recipe tuple.
    1. Backend. Add initial report and signed successor comparison checks.
    2. Backend. Measure matched stage timings and cache parity.
24. Backend. Add SG load cases and prove full-size capacity offline.
25. Backend. Migrate auth reports and export snapshots with VN defaults.
26. Devops. Verify report grants in runtime provisioning.
27. Backend. Partition report dedupe, triage and export.
28. Backend. Partition resolver and cache generations.
29. Backend. Add per-country status and readiness probes.
30. Backend. Add the permission gate and framework evidence filtering.
31. Frontend. Gate Nitro output and caches on public and private listeners.
32. Devops. Install the durable hold and verify closure acknowledgments.
33. Backend. Add law selectors and gap cursors to MCP and shared operations.
34. Backend. Add SG evidence, attribution and source URL validation.
35. Backend. Add web API routing and regenerate schema and client.
36. Frontend. Add gated SG search and language defaults.
37. Frontend. Add edition reader and timeline.
38. Frontend. Add gated summary, changes and report views.
39. Backend. Add SG signed input verification and private test admission.
40. Devops. Add country-aware report and fixture validators.
41. Devops. Add dormant first-sign and private settlement checks.
42. Devops. Add country-scoped activation records and recovery.
43. Devops. Add dormant state and readiness consumers.
44. Devops. Add the image and pair contract readers.
45. Devops. Add rollback and inverse recovery support.
46. Devops. Confirm each contract floor in its own release.
47. Devops. Enable each contract separately in dependency order.
48. Devops. Enable the reviewed initial policy and private test window.
49. Devops. Retire the pin after verified first settlement.
50. Devops. Raise and confirm the floor excluding pin-bearing images.
51. Devops. Close private test admission after the proof below.
52. Devops. Open the host SG serving gate after confirming all prerequisites.
53. Frontend. Publish country discovery, navigation, datasets and sitemap.
54. Backend. Admit reviewed SG framework links under the live country gate.

## Private launch proof

Keep the public SG gate closed throughout. Use a host-local test listener on an
owner-only Unix socket for the
[capacity harness](web-public-documents-capacity.md). Route it through the same
server and Nitro processes, leases, caches, normal authentication and rate
limits. Only direct connections on that socket with the approved host peer and
test window may exercise SG. Never infer private access from a header, forwarded
address, ordinary loopback request or cookie. Use the harness's dedicated test
accounts. A permission hold overrides test admission. Verify public denial
through the edge before and during the run.

1. Sign and activate full SG release A through first admission. Verify exact
   serving identity and VN continuity. Retire the pin and confirm the floor.
2. Build a distinct full release B against A's signed report. For this one
   prelaunch upload only, replace `require_settled`'s public HTTP observation
   with a fresh operator-authenticated read of the private host status over the
   existing maintenance channel. Pin B's release and report hash in the reviewed
   test authorization. Compare A's country, release, manifest hash, database OID
   and live probe with verified production and the host record. Refuse stale
   files, failed reads or a changed production tag. Keep all predecessor,
   signing, quality and activation checks. No host access from CI.
3. Activate B while running mixed traffic. Measure the full capacity matrix
   across the switch. Re-sign A with a fresh sequence and restore it from
   retention. Verify pointer, OID, digest, expired B pins and stable VN reads.
   Re-sign and restore retained B. Repeat readiness, closure and recovery tests.
4. Block the test accounts, remove test sessions and close the listener and
   private settlement exception. Verify public denial again before opening SG.
   Require a passing recorded run, confirmed floor, current permission and a
   fresh successful probe. A failure leaves public SG closed. All subsequent
   uploads use normal uncached public status.

No VN data migration, downtime or re-release is required for the SG pointer
insert. Keep VN serving throughout that operation. Existing
[image installs](pull-deployment.md) still hold ingress. Continuous availability
across those deploys needs a separate approved deployment change. Test equal
release names, concurrent reads, crossed cursors, eviction, crashes at each swap
step, first activation failure and SG disablement with VN traffic running.
