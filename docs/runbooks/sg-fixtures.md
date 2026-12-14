# Record Singapore fixtures

The [fixture recorder](../design/sg-recorder.md) is the only command here that
contacts Singapore Statutes Online (SSO). Run it on the MacBook, from a binary
built at a reviewed commit, inside the window from 03:00 to 07:00 Singapore time
(02:00 to 06:00 in Vietnam). One capture sends at most 30 requests.

## Before the window

1. Read `https://sso.agc.gov.sg/Terms-of-Use` in a browser. Compare it with the
   latest copy under `work/permissions/sg/` in the data checkout. If a condition
   in [source permission](../design/sg-permission.md) changed, stop and review
   that note first.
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
   record older than two days.

3. Start PostgreSQL with `make db-up` and apply the workshop migrations with
   `corpus migrate`.
4. Once per machine, create the private store and the session state:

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

The command prints one line with `recorded`, `attempts`, `skipped` and
`stopped`. An empty `stopped` and zero `skipped` mean every candidate was
recorded or reported missing.

## When it stops

- `window_closed` or `cancelled`: run the same command with `--resume` in the
  next window. The attempt budget carries over.
- `denied`, `invalid_body`: admission is paused. Read the manifest lines and
  `corpus sso status`. Do not retry in the same window. Resume only after you
  know why SSO refused, with `corpus sso resume --reconciled`. If SSO blocks the
  client, stop collection and ask the owner whether to contact AGC. Never change
  the client name, address or timing to get past a block.
- `redirect`, `unexpected_status`, `failed`: read the manifest. Continue with
  `--resume` in a later window. When a recorded page links to the right URL, add
  it with `--extra`. Otherwise correct the candidate in
  [sources](../design/sg-sources.md#fixtures-to-record) through review and
  record it in a new capture.
- `permission`: the record is missing, stale or does not allow fixtures. Repeat
  the steps before the window.

Use `--extra` only for an exact link that a recorded page returned. The seven
spare attempts cover those links and retries.

## After

Keep the manifest and the `fixtures/<id>/` objects in the data checkout. Never
commit them or copy them to a host. Compare the recorded terms page with the
reviewed copy and note any difference in
[source permission](../design/sg-permission.md).
