# Singapore fixture recovery

The [recorder](sg-recorder.md#commands) reconciles the entire capture before any
request. Session clearance permits this check. It never proves manifest
integrity. Use the ledger snapshot to distinguish unfinished reservations from
finalized attempts. Never infer completion from a timestamp or a clean shutdown.

## Capture binding

Under the [session lock](sg-collection.md#one-clock-and-lock), keep the same
store, manifest, database, candidate order and capture ID. Refresh permission
each window. Each invocation gets a fresh session ID.

A fresh capture requires an unused ledger scope. Create the manifest
exclusively, then create `<store>/fixtures/<id>/binding.json` exclusively, where
`<store>` is the absolute `--store` directory. Use operator-owned regular files,
mode 0600, one link, in private directories under the
[store rules](sg-cache.md#first-collection-and-isolation). Bind the absolute
store and manifest paths, ordered URLs and scope. Sync both files and their
parent directories before the first reservation. Reject missing or mismatched
bindings on resume, including changes to reserved extras with no manifest line.
Extend the binding by synced atomic replacement before reserving an added URL.

When a fresh invocation exits with an empty manifest and a ledger read confirms
zero reservations, remove both files it created. Verify ownership, file identity
and emptiness of the manifest again under the lock. Remove the binding first and
sync its directory, then remove the empty manifest and sync its directory. This
order prevents a binding surviving deletion of its manifest. On partial creation
remove only files created by this invocation. Never unlink a replacement or a
pre-existing file. Stop on cleanup failure. Preserve the pair on resume,
nonempty output, any reservation or uncertain accounting.

Reject duplicate URLs. Append only new extras traceable to an earlier verified
`text/html` page's `a[href]` in this capture. A verified page is a `recorded`
non-fragment 200 that passed the site marker; `missing` pages give no extras.
Accept absolute or root-relative links that pass the
[route allowlist](sg-sources.md#route-allowlist). Never normalize an unsafe link
into an allowed one.

## Write order

After reservation and transfer, apply the
[outcome rules](sg-recorder.md#outcomes) and stop admission immediately on a
safety signal. Complete these steps in order before another dispatch.

1. For `recorded` and `missing`, install and verify the sanitized object
   durably. A failed object write pauses the session and changes the result to
   `failed` with ledger `failure`. Keep the actual transfer facts. No other
   outcome retains an object.
2. Commit
   [ledger completion](sg-collection.md#window-close-and-attempt-accounting) by
   ID. If completion fails or is uncertain, pause and stop without appending a
   line. Never infer completion from an orphan object.
3. Append the ordinary manifest line and sync it. On failure pause and stop.
   Never undo a completion or synthesize a missing ordinary line.

## Ledger and manifest

Read the budget and every attempt for `fixture:<id>` in one consistent read-only
snapshot. Include reservation coordinates, ordinal, charges, status if known and
completion. Never probe with `Reserve` or rewrite a prior session. Refuse a
blocked scope, failed read or mismatched binding before HTTP.

Use the
[existing ledger states](../../apps/corpus/migrations/00023_sso_attempt.sql).
`sso_attempt.outcome IS NULL` means reserved. Every non-null outcome means
finalized, even `refused` or `interrupted`. Crash reconciliation leaves the
reservation open and fully charged. It closes only the session and never calls
`Finish`. There is no separate reconciliation completion or fixture outcome
column. A crash between ledger completion and manifest append can require a new
capture even if the response carried no content.

Use one limit for writing, reading, link extraction and recovery. Allow at most
30 lines. For each line including its newline, allow six times the 1 MiB framing
limit plus its one overrun byte, then add 64 KiB for fixed fields and the URL.
The factor of six bounds JSON escaping. Keep the binding file's own limit
separate.

Require one newline-terminated JSON object per line. Match by exact attempt ID
(`<id>-fNN-r0` or `<id>-fNN-r1`), bound fixture, URL for ordinary lines, route,
purpose, ordinal and known ledger facts. For ordinary lines require the
[outcome table](sg-recorder.md#outcomes) to agree with the ledger result, sent
flag and status. Only `recorded` and `missing` require and permit a content
reference. Never reconstruct a fixture outcome from status alone.

Apply the first matching row to every line and every attempt. Finish all
validation before appending or sending anything.

| Snapshot and manifest                                                                                                   | Action                      |
| ----------------------------------------------------------------------------------------------------------------------- | --------------------------- |
| Missing manifest, any malformed line, missing final newline on a nonempty file, duplicate attempt or impossible ordinal | `manifest_incomplete`       |
| Line without a ledger attempt, mismatch of identity, known facts or outcome class, or invalid reference                 | `manifest_incomplete`       |
| Finalized attempt with a matching ordinary line and all required objects verified                                       | Keep the record             |
| Finalized attempt with no line or an `abandoned` line, for every status and outcome                                     | `manifest_incomplete`       |
| Reserved attempt without a line                                                                                         | Append one `abandoned` line |
| Reserved attempt with a matching `abandoned` line                                                                       | Keep that line once         |
| Any other combination                                                                                                   | `manifest_incomplete`       |

Check every retained reference, even without extras. Require a
[supported media type](sg-recorder.md#access-challenges). Reject retained XHTML.
Reopen each object only in `fixtures/<id>/` under the store rules. Verify the
size and SHA-256 of the bytes. A missing, corrupt, aliased or unsafe object
fails verification. Never search another store, adopt orphan bytes or fetch
replacements on this path.

Any `manifest_incomplete` result stops the whole capture before a request or
repair. Preserve the evidence. The operator uses a new capture ID after review.
Owner clearance cannot override this result.

## Ordinary evidence

Require `media_type` exactly for `recorded` and `missing`. Use the validated
base media `text/html` or `text/plain` and require agreement with any retained
content type. If omitted for size or safety, require incomplete metadata. Verify
the same media and sanitized site marker on capture and resume.

Require `pause_reasons` as a sorted list of distinct `denied`, `invalid_body`,
`policy`, `refused`, `retry_after`, `retry_after_review`, `shared` or `storage`
causes. Require a nonempty list exactly when the ledger completion is paused. A
later invocation stop does not change this list. Include `retry_after` exactly
when at least one interim or final field on this attempt gives a valid deadline.
Include `retry_after_review` exactly when any field is invalid. Mixed fields
require both causes. Invalid-only fields require only the review cause. Require
`retry_after_until` exactly when `retry_after` is present. Use this attempt's
latest valid deadline in UTC with exactly nine fractional digits and a `Z`
suffix. Keep the cumulative session deadline in shared state.

Never use nulls. Reject a missing required field, an unexpected field, an
unknown value or a conflict with headers, status, outcome or ledger facts as
`manifest_incomplete` before appending or sending.

## Abandoned attempts and progress

For each recoverable gap append and sync one JSON line in fixture and ordinal
order before dispatch. Each object has exactly these keys, each once. None may
be null. Omit all transfer, header and content fields because no completion
exists.

| Key          | JSON type | Exact value                                                                                       |
| ------------ | --------- | ------------------------------------------------------------------------------------------------- |
| `outcome`    | string    | `abandoned`                                                                                       |
| `scope`      | string    | Reservation scope `fixture:<id>`                                                                  |
| `attempt`    | string    | Original reservation ID                                                                           |
| `fixture`    | integer   | One-based index in the bound URL list, 1 to 30, matching the two-digit fixture number in the ID   |
| `retry`      | integer   | Reservation `retry_ordinal`, 0 or 1, matching the ID suffix                                       |
| `route`      | string    | Reservation route for the bound URL                                                               |
| `started_at` | string    | Reservation `started_at` in UTC, `YYYY-MM-DDTHH:MM:SS.ffffffZ` with exactly six fractional digits |

On every resume regenerate the expected values from the still-reserved row and
binding. Require exact typed equality for every key, independent of key order
and append position. Accept only decimal integer tokens for `fixture` and
`retry`. Missing, extra, duplicate, null or unequal fields, duplicate lines or a
now-finalized row mean `manifest_incomplete`. Never append a second line for a
matching ID. Stop on append or sync failure. After validation, append pending
abandonments and sync the manifest before admission or reporting a terminal or
exhausted policy fixture. Sync even when every line is present. A previous write
may have completed without a successful sync.

Count every reservation once. Preserve full charges on unfinished work and the
actual charges on finalized work. Neither append nor replay changes the ledger.
Resume at the next unused ordinal above the highest reservation for that
fixture. Report an exhausted pending fixture as skipped. An abandoned line alone
never proves successful capture.

For ordinary fixtures a verified `recorded`, `missing` or `unsupported_media`
line ends the fixture. `redirect` and `unexpected_status` stop the invocation
and end that URL permanently in this capture. Advance to the next pending
fixture on resume. Correct with an eligible new extra or a separately reviewed
new capture. Other outcomes remain pending subject to clearance and budget.
Enforce [policy checks](sg-recorder.md#policy-checks) before advancing past any
policy fixture.

Exercise the complete table against PostgreSQL in
[the recorder tests](sg-recorder.md#tests).
