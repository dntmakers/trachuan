# Singapore ingest comparison, 2026-12-13

## Vietnam reference

The local `vn-20261127_2/1-evidence` workshop checkpoint includes both runs.
Times below start at the first recorded source request. They end at the last
item update in the named stage, including the intervening queues and stages.
Both runs had prior data. Neither is a cold import.

| Measure                                         | `vn/20261124_1` | `vn/20261127_2` |
| ----------------------------------------------- | --------------: | --------------: |
| Through fetch                                   |       1,535.1 s |         987.4 s |
| Through build                                   |       3,838.4 s |       2,563.7 s |
| Fetch items done / gaps                         |      3,847 / 19 |      3,854 / 19 |
| Seconds through fetch per 1,000 completed items |           399.0 |           256.2 |
| Seconds through build per 1,000 completed items |           997.8 |           665.2 |
| VBPL expand attempts                            |           5,705 |           5,497 |
| VBPL expand attempts per second                 |            7.11 |           14.32 |
| VBPL expand p95                                 |        1,864 ms |          309 ms |
| Adopted observations                            |          41,458 |          41,625 |
| Network observations                            |           2,897 |           2,802 |
| Pinned observations                             |              17 |              17 |
| Adopted bytes                                   |  14,336,255,382 |  14,382,320,951 |
| Network bytes                                   |     305,686,805 |     309,044,932 |
| Pinned bytes                                    |       7,312,214 |       7,312,214 |

Use
`pg_restore -a -t run -t run_item -t run_source_request -t run_fetch_observation -f -`
on the workshop dump and read the COPY records offline. Join by run ID and
filter country and release. Subtract the minimum `started_at` across sources
from the maximum `updated_at` per stage. For VBPL expand only, divide attempts
by `max(started_at + duration_ms) - min(started_at)` in seconds. Use
nearest-rank p95 over all durations. Group observations by acquisition and sum
`size` without deduplication.

Request telemetry in that checkpoint covers discover and expand. An adopted
observation can come from expand in the same run. Its size counts referenced
bytes, even when several observations share content. Neither the adopted share
nor the network share measures bandwidth saved. The
[first November run](vbpl-ingest-2026-11.md) used a different pipeline and had
interruptions.

## Archived evaluation data

The local `banhmi-v049.dump` has 4,229 `bronze.source_document` rows across
`vbpl`, `vanban`, `sbv_hanoi` and `congbao`. It contains no SG source. The
archived SG contract describes per-Act PDFs. They cannot establish HTML identity
or an edition date. The
[SG trial](../design/sg-collection.md#samples-and-acceptance) starts with fresh
source data.

The archived `deploy/eval/golden_sg.json` contains 76 distinct cases, 77
citation entries and 27 distinct document numbers. Of the citations, 67 give
only a document number and 10 also name an article. Three cases have empty
expected citations. Keep these distinctions when scoring the original set. Add
independent labels for nested provisions, dates and the enlarged scope. Keep all
question text outside the repository.

## Local cache experiment

Eight workers filled an empty application cache fastest. Sixteen took 14.5%
longer on that workload, but won on verified hits and partial repair. Use eight
as a starting point for offline cache experiments. Select HTTP concurrency
separately in the
[matched source trial](../design/sg-collection.md#samples-and-acceptance).

| Workers | Empty cache (ms) | Verified hits (ms) | Repair (ms) |
| ------: | ---------------: | -----------------: | ----------: |
|       1 |          756.534 |            267.969 |     321.927 |
|       2 |          541.130 |            174.282 |     177.222 |
|       4 |          322.871 |             87.019 |     110.947 |
|       8 |          303.301 |             84.558 |      89.318 |
|      16 |          347.385 |             76.393 |      86.269 |

A disposable Go replay used 4,389 `tree.json` and 111 `detail.html` files from
the local VN fetch store. Sort paths in byte order and take regular files that
fit a cumulative 512 MiB cap. Freeze length and SHA-256 for each. The 4,500
entries totaled 358,342,998 bytes across 3,462 unique digests. The replay used
`GOMAXPROCS=16`, serialized fills per hash, verified length and SHA-256 on every
read and renamed complete temporary files into the cache.

Each cell gives the median of three runs. Sweep worker counts ascending,
descending, then ascending. At each count start empty, replay warm, then remove
the first 174 distinct digests in inventory order before repair. All 45 runs
returned the same ordered digest sequence. The empty run read 221,166,999 bytes
from originals, the warm run zero and repair 12,460,610. Duplicate content
explains hits even in the empty run.

The replay checked every original before and after each timed pass, outside its
timer. This warmed the OS file cache. A transient change reversed between checks
can escape detection. The experiment measures local file work only. It excludes
HTTP, SSO freshness, extraction, embedding, durable database commits and
recovery. Removing cached objects exercises repair, not a new edition. No
Singapore download savings have been measured.

## Offline CLI replay

The
[replay command](../runbooks/corpus-local.md#replay-the-singapore-cache-offline)
used the isolated object store with synced directories and verified installs.
Snapshot A contained 111 distinct local Vietnam `detail.html` files, 6,806,596
bytes. Sort the source paths and assign sequential names from `page-0000.html`.
For B append a newline to every twentieth file starting at zero, omit index 1
and add a copy of index 2 under `addition.html`. This models six edits, one
removal and one new key sharing existing content.

Median milliseconds from three sweeps (ascending, descending, ascending):

| Workers | Cold A | Warm A | Incremental B | Clean B |
| ------: | -----: | -----: | ------------: | ------: |
|       1 | 534.52 |  25.95 |         60.16 |  539.65 |
|       2 | 450.10 |  16.48 |         31.80 |  441.79 |
|       4 | 399.45 |  12.20 |         28.02 |  389.76 |
|       8 | 351.72 |   9.85 |         26.81 |  360.02 |
|      16 | 355.54 |  10.48 |         27.19 |  368.23 |

All 60 ordered results matched an independent digest of filenames, lengths and
SHA-256 values. The read counts and byte counts matched a separate earlier
sweep. Warm A read zero source files during materialization. Incremental B read
7 files (429,509 bytes) against 110 (6,744,956 bytes) for clean B.

Eight workers had the lowest medians on this sample. The initial inventory scan
took another 17.71 ms and the final check took 17.48 ms at eight workers. These
local measurements exclude network traffic, extraction and database work. Other
processes shared the MacBook. Set live limits only after
[matched trials](../design/sg-collection.md#samples-and-acceptance).

## Comparing Singapore runs

Report absolute collection and build times beside seconds per 1,000 complete
current editions and per million source bytes. Measure the initial download,
unchanged refresh, changed refresh and interrupted resume separately. Compare
identical inventories and recipes. Include queue time and report any
out-of-window wait separately. Record errors, missing editions, failed checks
and unaccounted text before interpreting throughput. A shorter run that lost
evidence cannot establish a speed improvement.

The two Vietnam refreshes show how much timing varies at a similar size. Compare
the first Singapore download against a matched Vietnam run with an empty cache.
Compare refreshes against matched refreshes. Neither historical measurement
establishes an SSO request limit or the time to ingest Singapore.
