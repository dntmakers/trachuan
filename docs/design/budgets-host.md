# Host budgets

Hosting cost, host memory, alarms and disk for the serving host. Request,
pipeline, indexing, retrieval and Temporal limits are in [budgets](budgets.md).
New report formats and required probe gates use
[contract rollout](release-floor.md#contract-rollout).

## Updater stop budget

The updater service allows 30 seconds to stop. Lookup, removal and confirmation
of a helper container share a 10-second deadline. The remaining time leaves room
for terminating child processes, stopping ingress if needed and writing the
result.

## Hosting cost, monthly, ap-singapore-1

USD list prices read 2026-11-09; 730 hours/month, before tax. Estimate assumes
one production host, no other usage of the quoted tenancy allowances, 50 GB
Standard Object Storage and 100,000 requests/month. These are usage estimates,
not a bill or a promise that the owner's remaining allowances are unused. The A1
zero-cost rows use the paid price list; actual tenancy eligibility remains
unverified until billing confirms it.

| Item                              | Monthly USD                 | Basis and source                                                  |
| --------------------------------- | --------------------------- | ----------------------------------------------------------------- |
| A1, 4 OCPU and 24 GB              | 0.00                        | 2,920 OCPU-hours and 17,520 GB-hours; [paid A1 allowance][prices] |
| Boot, 50 GB Balanced              | 0.00 eligible; 2.125 billed | [200 GB combined allowance][free]; [0.0425/GB-month][block-price] |
| Data block volume, 60 GB Balanced | 0.00 eligible; 2.55 billed  | Same allowance and rate                                           |
| Standard Object Storage, 50 GB    | 1.02                        | (50 minus 10 free) × [0.0255/GB-month][object-price]              |
| Object requests, 100,000          | 0.017                       | (100,000 minus 50,000 free) / 10,000 × [0.0034][object-price]     |
| Internet outbound, 50 GB          | 0.00                        | [First 10 TB/month free in APAC][prices]                          |
| Reserved public IPv4              | 0.00                        | [Oracle public-IP pricing][ip-price]                              |
| Vault, Monitoring, Notifications  | 0.00                        | Within [included allowances][free] below                          |
| Cloudflare DNS, Free plan         | 0.00                        | Owner's existing plan                                             |
| Health Checks, 2 Basic monitors   | 0.60                        | 2 × 0.30 per endpoint, part B90323, read 2026-11-15               |
| Total with eligible free volumes  | 1.64                        | Rounded from 1.637                                                |
| Total with both volumes billed    | 6.31                        | Rounded from 6.312                                                |

[prices]: https://www.oracle.com/cloud/price-list/
[free]:
  https://docs.oracle.com/en-us/iaas/Content/FreeTier/freetier_topic-Always_Free_Resources.htm
[block-price]:
  https://blogs.oracle.com/cloud-infrastructure/elastic-performance-with-the-next-generation-block-storage-on-oracle-cloud
[object-price]: https://www.oracle.com/cloud/storage/archive-storage/faq/
[ip-price]:
  https://blogs.oracle.com/cloud-infrastructure/release-announcement-reserved-public-ips-are-now-available-on-oracle-cloud-infrastructure

Oracle's [price list][prices] explicitly gives **paid tenancies** 3,000 A1
OCPU-hours and 18,000 GB-hours/month across VM, bare metal and container
instances. The [Free Tier guide][free] instead says **all tenancies** get 1,500
OCPU-hours and 9,000 GB-hours. Both were re-read 2026-11-10; the sources
disagree. Keep the paid-price-list estimate, but the tenancy's actual allowance
is unverified until billing shows it. [Upgrading retains free
resources][upgrade] does not resolve which allowance applies.

If the smaller allowance applies, the modeled compute charge is 26.98/month:
1,420 excess OCPU-hours × 0.01 plus 8,520 excess GB-hours × 0.0015. Total cost
would be 28.62 with eligible volumes or 33.29 with both volumes billed. If no A1
allowance remains, [list rates][a1-price] add 55.48/month at 730 hours.

[upgrade]: https://www.oracle.com/cloud/free/faq/
[a1-price]: https://www.oracle.com/cloud/compute/arm/

Free boot/block storage requires the home region and available eligibility;
confirm whether Singapore is the home region before budgeting zero. Balanced
uses 10 VPUs/GB: 0.0255 storage + 0.017 performance per GB-month. Do not assume
the measurement VM and another full-size production VM both fit the allowance.
The paid-account Standard-tier free amount is 10 GB, not the free-only account's
pooled 20 GB. Budget all retained versions, WAL and checkpoints in the 50 GB;
increase the estimate after measuring retention growth.

For the Vault configuration in [deployment](deployment.md#secrets), budget at
most 150 secrets. Keep Monitoring within 500 million ingestion and 1 billion
retrieval points/month, Notifications within 1 million HTTPS and 1,000 email
deliveries/month. No paid log export is assumed. If all A1, volume, Standard
storage and request allowances are consumed elsewhere, this usage costs about
62.06/month, before excess outbound or observability usage. The 60 USD target
therefore needs usage alerts, not a reserved instance. Domain registration,
taxes and GitHub/GHCR usage beyond the owner's existing plan are excluded;
verify those separately before enabling deploy automation.

Corpus processing is separate and per run: Claude Batch classification (estimate
20 to 40 USD for a full run, under 5 USD for a weekly delta), MacBook
electricity, zero Temporal fees (self-hosted). Record actual cost in each
release manifest.

## Host memory (estimates)

For the [host selected in ADR 0006](../adr/0006-single-host-oci-podman.md), the
rows total 10,940 MB (estimates, not measured peak use), leaving about 12 GB for
the OS, page cache and margin. The server row includes its [caches](caching.md).
PostgreSQL uses `shared_buffers` 4 GiB and `effective_cache_size` 16 GiB so the
active corpus (2.9 GB for vn/20261110_4) stays in memory. JIT is off: on the A1
host it spent 1.2 s compiling the reader's relation query, which runs in 8 ms
without it (measured 2026-11-14). The owner accepted the embedder row (ADR 0009,
0011).

| Process                                        | RSS MB |
| ---------------------------------------------- | ------ |
| embedder (ONNX INT8, Vietnamese_Embedding_v2)  | 2,000  |
| postgres, shared_buffers 4 GiB                 | 4,500  |
| web (Node)                                     | 300    |
| server (Go), with caches and sparse postings   | 2,156  |
| caddy                                          | 50     |
| headroom for activation restore and HNSW build | 1,934  |

Server caches, each a byte-capped least-recently-used map
([caching](caching.md)):

| Cache             | Byte cap | Maximum age        |
| ----------------- | -------- | ------------------ |
| Query vectors     | 256 MB   | 24 hours           |
| Search responses  | 992 MB   | 1 hour             |
| Search candidates | 32 MB    | 1 hour             |
| Read items        | 512 MB   | release life, 24 h |
| Document entries  | 64 MB    | release life       |
| Topic node pages  | 8 MB     | release life       |
| Summary rows      | 16 MB    | release life       |

A value above one sixteenth of its cache's byte cap is not cached. The web row
includes Nitro's 32 MB cache of rendered document summaries, and the server row
the 16 MB summary row cache; both rose on 2026-11-16, taken from the headroom
([public document summaries](web-public-documents.md)).

With frameworks on, the server row also holds the frameworks release's index
partitions ([results](frameworks-results.md#format)), which add at most 256 MiB
by the engine's accounting; a release over that does not open. Their measured
size on a real release is derived from licensed files, so it stays in private
evidence under `FRAMEWORKS_WORK_DIR` ([access](frameworks-access.md)) and goes
to the coordinator, never into Git.

Peak PostgreSQL connections during activation: the auth pool, two reader pools
of four while the old and new release overlap, two public summary pools of one,
and the restore's own connections, within `max_connections` 50. The capacity
acceptance run records the measured peak.

Activation refuses to start below 2.5 GB free memory or 10 GB free disk.

Acceptance gates before the first public release, each measured on the host:
search p95 at most 1 s and p99 at most 2 s at 2 requests per second for 5
minutes; embedder RSS at most 2.0 GB after a 5-minute stress at full admission
(Go service: 1.7 GB on the Mac); activation peak memory within the headroom row;
disk under 70% after activation with the previous release kept for rollback.

Search on the host (2026-11-14, 9d44fde3, release vn/20261112_2 with sparse
postings, measured from a client with a 36 ms round trip): one MCP client, 40
distinct questions per class at about 0.9 requests per second, 240 requests, 0
errors. Cold p50 / p95 / p99: full at 20 hits 555 / 640 / 1,281 ms (the slowest
was the run's first request), filtered full 535 / 662 / 678 ms, compact 447 /
577 / 593 ms. Repeats served from the response cache: 120 to 215 ms at p50,
mostly payload transfer (316 KB full, 69 KB compact). Server memory stayed at
335 to 382 MB. The 2-requests-per-second gate is not yet measured: it needs two
clients, because each user is limited to 60 searches a minute.

Embedder measurements on the host: 0.83 GB in a direct ONNX Runtime run (INT8,
2026-11-10). The Go query service (2026-11-11) passes the embedder gate. At
e25b097 it held 1.21 to 1.28 GB through and after the 5-minute stress at full
admission and a 60-second burst of 10 clients, but RSS was 2.35 GB right after
startup and peaked at 2.51 GB in the first minutes while the Go runtime still
held the verified 570 MB model buffer. With `debug.FreeOSMemory` after warmup
(d2e74cb), steady RSS is 1.1 to 1.3 GB: 1.07 GB at ready and for the next
minute, 1.17 GB after a 60-second stress with two clients (799 requests, all
200). Model load still peaks at about 2.4 GB (VmHWM 2,424,064 kB) for under 5
seconds before ready, above the 2,000 MB row. Over loopback HTTP: 92 short
questions one at a time p50 83 ms and p95 131 ms; a 217-token text p50 485 ms;
two clients without pause p50 160 ms, p95 233 ms, p99 273 ms at 12.2 requests
per second; the burst got 429 at once and no 504. Details are in the
[INT8 study](../research/query-int8-2026-11.md#go-service-on-the-a1-host-2026-11-11).

Owner-supplied host measurements from 2026-11-09, across three runs with
four-thread FP32: short-query p50 207–267 ms; long 217-token query p50 1.2–1.7
s. These are direct ONNX Runtime timings, not end-to-end search latency or
full-load acceptance. The earlier
[research note](../research/host-oci-a1-2026-11.md) records one of those runs.
Keep the existing deadlines and release gates; measure contention with the
thread limits in [indexing](budgets.md#indexing) and two active embedding
requests. Current INT8 measurements and their limits are in
[ADR 0009](../adr/0009-dense-embedding-recipe.md).

## Host alarms

Email goes to the owner only for what needs a person. An outage or a risk to
data is `CRITICAL`; a condition that the host retries by itself is `WARNING` and
alerts only once it has persisted. Outage alarms repeat every 4 hours while they
last; the backup alarms, deploy not confirmed and every `WARNING` repeat daily,
because their state changes at most daily or the outage alarms already cover the
urgent case. A single failed updater, release or secrets run never alerts: the
timer retries every 5 minutes, and a transient registry or sigstore error during
a deploy clears within a run or two. OCI also emails when an alarm returns to
OK.

| Alarm                                                     | Condition                                                            | Persists | Severity |
| --------------------------------------------------------- | -------------------------------------------------------------------- | -------- | -------- |
| website unavailable, public status unavailable            | every vantage point of the 60 s HTTPS check fails                    | 5 min    | CRITICAL |
| instance not accessible, infrastructure status            | OCI health status nonzero                                            | 5 min    | CRITICAL |
| heartbeat absent, agent metrics absent                    | host metrics timer or compute agent silent                           | 10 min   | CRITICAL |
| data volume not mounted                                   | `/srv/trachuan/data` not mounted                                     | 5 min    | CRITICAL |
| deploy not confirmed                                      | no successful updater run for over an hour                           | 10 min   | CRITICAL |
| backup job failed, backup result absent, backup over 26 h | a backup failed, never succeeded, or the newest is over 26 h         | 5–15 min | CRITICAL |
| release integrity                                         | a release [integrity alert](activation-record.md#alerts) is set      | 1 min    | CRITICAL |
| deploy failed, corpus release failed, secrets failed      | every run failed                                                     | 30 min   | WARNING  |
| deploy result absent                                      | no updater result recorded                                           | 30 min   | WARNING  |
| corpus release waiting, secrets stale                     | a signed release waits over a day; secrets older than 2 h            | 10 min   | WARNING  |
| memory above 90%, filesystem above 70%                    | host memory; boot or data filesystem used                            | 15 min   | WARNING  |
| Telegram watch silent                                     | no successful [watch](host-watch.md) run within an hour, or none yet | 10 min   | WARNING  |

The alarms live in `deploy/oci/alarms.tf`, `alarms-jobs.tf` and `uptime.tf`.

## Disk budget (host, estimates)

| Item                                              | GB       |
| ------------------------------------------------- | -------- |
| OS, Podman images, embedder model                 | 12       |
| Corpus release (142k chunks, vectors, HNSW, text) | 2.5 each |
| Active plus one retained plus one restoring       | 7.5      |
| Auth database                                     | 1        |
| journald 30 days                                  | 2        |
| pgBackRest spool                                  | 2        |
| Total                                             | 25       |

The host uses a 50 GB boot volume and a 60 GB data volume. Keep OS, images and
model on boot; databases and pgBackRest spool on data. Both use Balanced
performance. The existing estimates fit with margin; the 70% acceptance rule
applies to each filesystem, including retained releases.

## Updater input limits

The updater bounds JSON read from outside its own process, including manifests,
registry and attestation output, host state, results and journals.
`deploy_io.decode` turns malformed or too deeply nested JSON into a typed
failure. The activation record parser also rejects duplicate keys; the
attestation envelope parser accepts concatenated JSON. Reads with no tighter
bound stop at `JSON_LIMIT`, 1 MiB, in `deploy/host/updater/deploy_io.py`. Host
state uses `STATE_LIMIT`, 16 MiB, for both reads and writes in
`deploy/host/updater/deploy_state.py`. Result files use `RESULT_LIMIT`, 65,536
bytes, in `deploy/host/updater/deploy_result.py`, matching the watch and metrics
read limits. Registry tag output uses `TAG_LIST_LIMIT`, 7,721,024 bytes, in
`deploy/host/updater/deploy_registry.py`, enough for 10,000 escaped tags of 128
characters. Release SQL output and secret inspection keep 4 MiB, signature
bundles 2 MiB, and host-bundle file contents 64 MiB in total. The host-bundle
reader supplies at most 75,498,496 decompressed bytes to the tar parser,
counting headers, metadata, file contents and intervening padding. Trailing
bytes the parser leaves unread are outside this limit. Installation writes only
validated files. The host-bundle policy file keeps the same 1 MiB limit during
verification and installation.

## Model distribution

The [query model store](query-model-distribution.md) permits at most 64 files, 1
GiB per file and 2 GiB total selected bytes per model; `bundle.json` is at most
1 MiB and is additional metadata. Keep at most the models referenced by five
active/retained image manifests plus one in-flight target: at most 12 GiB plus
metadata, with no extra full staging copy of an already complete model. Enforce
the 70% boot-filesystem rule on projected usage before downloading, keeping all
rollback-protected models. Bucket storage is billed for every distinct retained
model, at most 2 GiB each; use measured sizes in the monthly estimate.

## Sigstore trust

Each [trusted root snapshot](sigstore-trust.md) is at most 2 MiB. Policy keeps
its 1 MiB bound; per-run copies count toward the updater's existing 1 GiB cap.
Root history follows active/retained and open-journal bundles, with no other
history.

## Paired activation

A [pair journal](paired-activation-recovery.md) adds at most 64 KiB inside the
existing 16 MiB state limit and targets at most two kinds, law and frameworks.
Stage and restore the two dumps sequentially; sum their advertised sizes for the
disk preflight. Keep each kind's seven-day rollback databases protected. The
existing free-memory and data-disk minima and per-filesystem 70% rule still
apply. Measure combined law/frameworks restore, smoke and cache startup peak
before permitting a host pair; the memory table above is not that proof.

## Updater helper containers

Every transient [updater helper](updater-processes.md) has `--memory=1g` and
`--memory-swap=1g`; cgroup v2 must report `memory.swap.max=0`. This includes
recipe description and law/frameworks smoke, not the persistent embedder or
PostgreSQL. Helpers run one at a time, outside the updater's own 1 GiB host-side
cap; accept at most one helper plus the existing serving/restore budgets.
Reserved-label sweep output is at most 4,160 bytes and 64 unique full container
IDs, each exactly 64 lowercase hex digits and a newline. Lookup, all removals
and absence confirmation share the existing 10-second cleanup deadline, not a
new deadline per container or command. Refuse unbounded or unconfirmed helpers.

## Serving readiness

The internal [serving-bundle probe](serving-bundle-readiness.md) returns at most
16 KiB of JSON for the two resolver kinds. One response has a 2-second server
deadline; the host uses the existing 120-second readiness retry window. It reads
metadata and live recipe only, without model inference or an extra reader pool.
