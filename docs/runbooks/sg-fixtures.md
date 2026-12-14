# Record Singapore fixtures

The [fixture recorder](../design/sg-recorder.md) is the only command here that
contacts Singapore Statutes Online (SSO). Run it on the MacBook, from a binary
built at a reviewed commit, inside the window from 03:00 to 07:00 Singapore time
(02:00 to 06:00 in Vietnam). One capture sends at most 30 requests.

## Before the window

1. Read the [terms and FAQ](../design/sg-permission.md#evidence) in a browser
   before every window, including a resume. Manually compare the clauses and FAQ
   answers with the reviewed copies under `work/permissions/sg/` in the data
   checkout. Stop for review if either changes or is unavailable. Confirm the
   [address table](../design/sg-transport.md#addresses) has been checked before
   live use.
2. Write the permission record next to the copy, mode 0600:

   ```json
   {
     "source": "https://sso.agc.gov.sg/Terms-of-Use",
     "reviewed": "2026-12-13",
     "terms_sha256": "<sha256 of the reviewed copy>",
     "uses": ["fixtures"]
   }
   ```

   `reviewed` is the Singapore date of the reading. The recorder refuses a
   record older than two days. Use the hash of the browser copy. The recorder
   cannot detect [policy text changes](../design/sg-recorder.md#commands).

3. Start PostgreSQL with `make db-up` and apply the workshop migrations with
   `corpus migrate`.
4. Once per machine, create the private store and
   [session state](../design/sg-collection.md#one-clock-and-lock). If old SSO
   files exist, stop for migration. Never reset a lock or change the shared job
   directory permissions.

   ```sh
   mkdir -p -m 700 /absolute/data/work/cache/sg/sso-v1
   corpus sso init
   ```

5. Check the clock. `sntp time.apple.com` must report an offset under one
   second.

## Capture

Unset the proxy variables, set `CORPUS_DATABASE_URL` and a client name that says
it is automated, then run one capture with a new ID.

```sh
export CORPUS_SSO_USER_AGENT='<client name> (automated)'
corpus sg-fixtures capture --id 20261214a \
  --store /absolute/data/work/cache/sg/sso-v1 \
  --manifest /absolute/data/work/cache/sg/fixtures-20261214a.jsonl \
  --permission /absolute/data/work/permissions/sg/record.json \
  --clock-synced
```

Read `recorded`, `attempts`, `skipped` and `stopped` together with the manifest.
Even a completed pass may include missing examples or unsupported media.

## When it stops

If any command reports `legacy state`, stop and follow the
[offline migration rule](../design/sg-collection.md#one-clock-and-lock). Check
`corpus sso status`, the manifest and the ledger before
[resuming](../design/sg-recorder.md#resume). Preserve the ID, manifest, store,
database and existing extras. Never reset the attempt budget. Stop if evidence
fails verification.

Read the [pause reasons](../design/sg-fixture-recovery.md#ordinary-evidence) for
each completed attempt. `retry_after_until` applies to that attempt. Check the
shared deadline separately. Review `retry_after_review` even if the line has no
deadline. A pause leaves a policy check unsatisfied, including one with a stored
response. A later cancellation preserves the completed outcome.

- For `manifest_incomplete`, preserve the original evidence. After review use a
  new capture ID and manifest. The 30-attempt budget belongs to one capture ID,
  so a new ID starts its own; the session rate and the window still apply and
  the spent attempts stay in the ledger. Never repair the file by hand. For
  [unfinished reservations](../design/sg-fixture-recovery.md#ledger-and-manifest)
  without a line, `--resume` writes `abandoned` and preserves the full charge.
  Any finalized attempt missing its line requires a new ID, even if it stored no
  content.
- For `window_closed` or `cancelled`, repeat the preflight and run the same
  command with `--resume` in the next window if admission is clear.
- For a pause or crash, confirm all clients drained. Verify the clock, current
  permission, denial or failure cause, any required access clearance, worker
  pauses and deadlines. Match each reserved ID to the manifest and verify all
  retained objects. Account for every ledger-only ID and charge unfinished work
  fully. Stop if any charge is unbounded or evidence conflicts. Only the owner
  may clear admission with `corpus sso resume --reconciled`. Wait for the next
  permitted window and all deadlines. A blocked scope stays closed.
- For `denied` or a suspected challenge, stop. Give the owner the
  [AGC evidence](../design/sg-recorder.md#access-challenges). Never try to
  bypass a block. For `invalid_body` or a failed policy check, review the cause
  and current permission before clearance.
- For `failed` inspect the manifest before continuing in a later window. For
  `refused` resolve the safety failure before clearance. `redirect` and
  `unexpected_status` end that fixture. Resume skips that URL. A policy fixture
  with either result blocks the capture. Never follow a redirect. Use `--extra`
  only for a distinct
  [allowlisted link](../design/sg-sources.md#route-allowlist) from earlier
  recorded HTML. Extras share seven spare attempts with retries. Review any
  candidate change in [sources](../design/sg-sources.md#fixtures-to-record)
  before a new capture.
- For `permission`, repeat the preflight. If permission changed after a
  reservation, reconcile the unsent `refused` attempt and the pause before
  clearance. For `budget`, stop.

## After

Manually compare recorded policy clauses and FAQ answers with both reviewed
copies. Pause on a change and record the review in
[source permission](../design/sg-permission.md). Keep the manifest,
[binding](../design/sg-fixture-recovery.md#capture-binding) and `fixtures/<id>/`
objects in the data checkout. Never commit them or copy them to a host. Check
the [fixture evidence](../design/sg-sources.md#fixture-evidence) offline and
keep unresolved examples open.
