# Singapore fixture recorder

For [Singapore collection](sg-collection.md). The recorder is the first client
that contacts Singapore Statutes Online (SSO). It records the
[fixture candidates](sg-sources.md#fixtures-to-record) once, in order, through
the same admission, ledger and transport as later collection. Its output is
private evidence for writing the reader. It never feeds production.

## Commands

`corpus sso init` creates the machine-wide lock and state once.
`corpus sso status` prints the stored pause, deadline and profile without
contacting SSO. `corpus sso resume --reconciled` clears a pause after the
operator has reviewed the manifest and the ledger. Only the operator runs it.

`corpus sg-fixtures capture` takes these inputs and refuses to start when any is
missing or unsafe.

| Input                   | Rule                                                                                           |
| ----------------------- | ---------------------------------------------------------------------------------------------- |
| `--id`                  | Capture ID, 1 to 32 lowercase letters, digits and inner hyphens                                |
| `--store`               | Absolute private `sso-v1` directory. Bodies go to its `fixtures/<id>/` namespace               |
| `--manifest`            | Absolute path of a new or resumed private JSON Lines file                                      |
| `--permission`          | Absolute path of the private permission record                                                 |
| `--clock-synced`        | The operator's statement that the host clock was checked against a time server before this run |
| `--extra`               | Up to seven more URLs, each an exact same-host link returned by a recorded page                |
| `--resume`              | Continue an interrupted capture with the same ID, skipping fixtures the manifest already holds |
| `CORPUS_SSO_USER_AGENT` | The client name. It contains `automated` or `bot` and no browser product token                 |
| `CORPUS_DATABASE_URL`   | The workshop database that holds the attempt ledger                                            |

The permission record is a private JSON file with `source`, `reviewed` date,
`terms_sha256` and `uses`. The recorder requires `fixtures` in `uses` and a
review date, read as a Singapore civil date, at most two days old by the session
clock. It checks the record again at every dispatch.

The command checks the permission record in full, the stored session state and
the database, then opens the session and the store, and creates the manifest
last. A resume never creates a manifest. A capture that wrote no line removes
the manifest it created.

The recorder runs one request at a time at one request per second under the
profile name `fixture-serial`. It accepts no other rate.

## Budget

One ledger scope `fixture:<id>` covers the capture across resumes with 30
attempts. Each attempt reserves the page limit twice, once for wire bytes and
once for expanded bytes. A fixture has at most two attempts in a capture. The
attempt ID derives from the capture ID, the fixture number and the ordinal, so
no invocation can send twice under one ID. A resume continues a fixture at the
ordinal after its manifest lines and after any reservation the ledger already
holds. A fixture that used both ordinals without a record is skipped and
reported.

## Outcomes

Apply the first matching row.

| Response                                                      | Action                                              |
| ------------------------------------------------------------- | --------------------------------------------------- |
| 401, 403 or 429                                               | Record, pause admission, stop                       |
| A response over a size limit, at any status                   | Record counts without content, pause, stop          |
| Any 3xx                                                       | Record the status and `Location`, stop              |
| 5xx or a transport failure, including a body cut off mid-read | One separately admitted retry, then record and stop |
| Any status other than 200, 404 or 410                         | Record, stop                                        |
| 200, 404 or 410 with an undecodable body                      | Record counts without content, pause, stop          |
| 200 without a content type                                    | Challenge: record, pause, stop                      |
| 200, 404 or 410 that is neither HTML nor plain text           | Record counts and headers without content, continue |
| 200 HTML without the site marker, except on a fragment route  | Challenge: record, pause, stop                      |
| 200, 404 or 410 that fails sanitizing                         | Record counts without content, pause, stop          |
| 200                                                           | Sanitize, store, record, continue                   |
| 404 or 410                                                    | Record the missing example with its body, continue  |
| Window close or cancel                                        | Record what finished, stop. Resume later            |

The site marker is the text `Singapore Statutes Online`, which every page of the
site carried on 2026-12-13. The recorder decides a challenge or an invalid body
before the attempt is finalized, so the ledger records the denial and the pause
with the same attempt. It keeps unexpected but complete pages for review and
never judges their legal content.

The command prints one category for a failure, such as a paused session, a
closed window or an unavailable database, without paths or raw errors.

## Sanitizing

Sanitize before hashing or storage. Pass `text/plain` through unchanged. For
HTML, copy the token stream byte for byte except for these removals, and count
each kind in the manifest.

- The `value` of every hidden `input`.
- The `content` of a `meta` element whose `name` or `http-equiv` contains
  `token`, `csrf` or `verification`.
- Every `nonce` attribute value.
- Everything between a `script` start tag and the next `script` end tag, when
  that content contains `token`, `csrf`, `verification`, `session`, `nonce` or
  `cookie` in any letter case.

Refuse a document that ends inside a tag, comment, doctype or script, because
partial markup can hide a value. Refuse a body over the page limit. The token
pass builds no tree, so the reader that later builds one owns the
[depth bound](budgets.md#pipeline). Never run a script, load a subresource or
follow a link. Response cookies are never read into evidence.

## Manifest

Append one JSON line per attempt and sync it before the next dispatch. Each line
holds the fixture number, URL, attempt ID, retry ordinal, route class, start
time, elapsed time, whether a request was sent, status, the
[safe headers](sg-collection.md#transport-and-evidence), wire and expanded byte
counts, the retained hash and size, redaction counts and the outcome. The
manifest and the stored bodies stay in the private data checkout under
[the open reading on retention](sg-permission.md#our-readings).

## Tests

All tests run offline against an injected transport, clock and ledger. Prove the
candidate list equals the table in [sources](sg-sources.md#fixtures-to-record),
each outcome row above, the 30-attempt cap, resume without a second send, no
dispatch without a fresh permission record or outside the window, and that no
cookie or redacted value reaches the store or the manifest.
