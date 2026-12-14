# Singapore fixture recorder

For [Singapore collection](sg-collection.md). The recorder is the first client
that contacts Singapore Statutes Online (SSO). It records the
[fixture candidates](sg-sources.md#fixtures-to-record) once, in order, through
the same admission, ledger and transport as later collection. Its output is
private evidence for writing the reader. It never feeds production.

## Commands

`corpus sso init` creates the
[private machine-wide lock and state](sg-collection.md#one-clock-and-lock) once.
`corpus sso status` prints the stored pause, deadline and profile without
contacting SSO. Only the owner runs `corpus sso resume --reconciled`. It attests
that the owner has checked the
[recovery list](../runbooks/sg-fixtures.md#when-it-stops). Under the exclusive
lock after drain it clears the shared session pause and acknowledges a crash.
Clean close clears the open flag and marker. Preserve profile, clock floor,
back-off and takeover waits. It reads no capture, grants no permission and
changes no worker pause, ledger, blocked scope, budget, manifest or object. It
sends nothing. Capture `--resume` never clears a pause.

`corpus sg-fixtures capture` requires the following inputs except optional
`--extra` and `--resume`. Reject unsafe values.

| Input                   | Rule                                                                                           |
| ----------------------- | ---------------------------------------------------------------------------------------------- |
| `--id`                  | Capture ID, 1 to 32 lowercase letters, digits and inner hyphens                                |
| `--store`               | Absolute private `sso-v1` directory. Bodies go to its `fixtures/<id>/` namespace               |
| `--manifest`            | Absolute path of a new or resumed private JSON Lines file                                      |
| `--permission`          | Absolute path of the private permission record                                                 |
| `--clock-synced`        | The operator's statement that the host clock was checked against a time server before this run |
| `--extra`               | Up to seven exact [allowed links](sg-sources.md#route-allowlist) from earlier verified HTML    |
| `--resume`              | Continue the same capture only after [reconciliation](#resume)                                 |
| `CORPUS_SSO_USER_AGENT` | The client name. It contains `automated` or `bot` and no browser product token                 |
| `CORPUS_DATABASE_URL`   | The workshop database that holds the attempt ledger                                            |

At entry and every dispatch require a valid private permission record with the
terms URL in `source`, 64 lowercase hex digits in `terms_sha256`, `fixtures` in
`uses` and `reviewed` on the current Singapore civil date or either of the two
preceding dates. Reject future dates. The operator
[compares policy before every window](../runbooks/sg-fixtures.md#before-the-window).

**Gap in automatic policy comparison.** `terms_sha256` identifies the operator's
browser copy. The recorder checks only the record, its freshness and
[successful policy capture](#policy-checks). It never compares the hash to
captured HTML. The footer date changes daily. There is no FAQ hash or verified
clause selector. A 200 cannot prove unchanged terms.

Check permission, session state and database before opening the session and
store. Apply the
[capture binding and cleanup rules](sg-fixture-recovery.md#capture-binding) to
the manifest and binding as a pair. Resume never creates either file.

The recorder runs one request at a time at one request per second under the
profile name `fixture-serial`. It accepts no other rate.

## Budget

One ledger scope `fixture:<id>` covers the capture across resumes with 30
attempts. Each attempt reserves the page limit twice, once for wire bytes and
once for expanded bytes. A fixture has at most two attempts in a capture. The
attempt ID derives from the capture ID, the fixture number and the ordinal, so
no invocation can send twice under one ID.

## Resume

On every `--resume` check the entire manifest against the
[scope snapshot](sg-fixture-recovery.md#ledger-and-manifest) before sending. Any
finalized attempt without a line means `manifest_incomplete`. Only an unfinished
reservation without a line gets a synced `abandoned` record. Neither case
depends on a clearance timestamp.

## Policy checks

`/Terms-of-Use` and `/Help/FAQ` require a verified `recorded` `text/html` 200
with a stored object and synced line. A plain-text policy 200 is
`unsupported_media`. For `/robots.txt` only a complete
[reviewed 404](sg-permission.md#evidence) without a safety stop satisfies the
check. XHTML fails every policy check, including robots. A failed check
immediately pauses and stops with the underlying outcome. Never retry
automatically. Mark known failures paused before ledger completion. Follow the
[write order](sg-fixture-recovery.md#write-order) on every attempt, including
storage failures.

Never advance past an unresolved policy fixture, even after clearance. If
pending, only its next unused ordinal may be tried after clearance. Terminal
redirects, unexpected status or exhausted ordinals leave this capture blocked.
Apply ordinary completion rules only to successful checks. A fresh permission
record cannot substitute for the required response. A nonempty `pause_reasons`
list leaves any of the three policy checks unsatisfied, even after a complete
response. After clearance apply the same ordinal and terminal rules.

## Outcomes

Apply the first matching row before ledger completion. Resolve content checks in
the [order below](#access-challenges). Record the final status if known,
measured counts, [overrun](sg-collection.md#window-close-and-attempt-accounting)
and all pause causes independently. Discard partial, denied or invalid content.
[Shared pauses](sg-transport.md#pauses-and-retries) and policy failures always
override retry and continuation. Persist evidence on a bounded context
independent of cancellation. Report categories without raw errors or paths. Keep
a complete final status and every complete safety field in the bounded header
block, even after an unrelated malformed field. Keep the framing error. Never
inspect body bytes as headers. Recheck permission immediately before authorizing
the HTTP write, after setup and pacing. Freeze the attempt outcome before ledger
completion. A pause from the completed response or a later cancellation stops
the invocation and preserves that outcome, including a terminal redirect.

On an incomplete header block, a 200 with no complete media field leaves the
type unknown. Apply the incomplete transfer rule unless an earlier row wins.
Complete invalid or duplicate media fields establish denial immediately.
Permission failure after reservation stops as `permission`, pauses admission and
records `refused` in both manifest and ledger without sending or retrying.

| First match                                                                                 | Manifest and action                                    | Ledger                                     |
| ------------------------------------------------------------------------------------------- | ------------------------------------------------------ | ------------------------------------------ |
| 401, 403, 429 or WAF header at any status, or 200 without one valid media type              | `denied`, pause and stop                               | `denied`                                   |
| Wire or framing overrun at any status, expansion overrun only on 200, 404 or 410            | `invalid_body`, pause and stop                         | `failure`                                  |
| Unsafe address, peer, certificate or route after reservation, 101 upgrade or protocol error | `refused`, pause and stop without retry                | `refused` if unsent, `failure` if sent     |
| Caller, window or shared pause interrupts I/O                                               | `interrupted`, stop                                    | `interrupted` if sent, `refused` otherwise |
| Any 3xx including unsolicited 304                                                           | `redirect`, stop without following                     | `failure`                                  |
| 5xx                                                                                         | `failed`, retry once if allowed, then stop             | `failure`                                  |
| Other final status outside 200, 404 and 410                                                 | `unexpected_status`, stop                              | `failure`                                  |
| Transient transport failure or incomplete HTTP transfer                                     | `failed`, retry once if allowed, then stop             | `failure` if sent, `refused` otherwise     |
| Unsupported media                                                                           | `unsupported_media`, counts and headers only, continue | `success` on 200, otherwise `failure`      |
| Invalid compression, charset or UTF-8                                                       | `invalid_body`, pause and stop                         | `failure`                                  |
| Missing site marker on a non-fragment `text/html` 200                                       | `denied`, pause and stop                               | `denied`                                   |
| Failed sanitizing                                                                           | `invalid_body`, pause and stop                         | `failure`                                  |
| Object installation or verification failed                                                  | `failed`, pause and stop without automatic retry       | `failure`                                  |
| Sanitized 200                                                                               | `recorded`, store and continue                         | `success`                                  |
| Sanitized 404 or 410                                                                        | `missing`, store and continue                          | `failure`                                  |

A refusal before reservation sends nothing and creates no attempt. Classify
Ctrl-C as `cancelled` and guarded close as `window_closed` before generic
transfer errors, even when wrapped or joined. Preserve completed work. An
attempt timeout alone is transient. Keep separate gate, clock, ledger, object,
state and manifest errors as infrastructure failures. Reconcile uncertain
evidence. Every retry needs a new admission and ordinal.

Apply the wire limit at every status. Only 200, 404 and 410 can reach gzip
decoding, the expanded limit, charset validation or sanitizing. Every other
status keeps its status outcome without decoding, even for corrupt gzip. Report
zero expanded bytes there. A separate safety stop still applies.

Decide completeness by HTTP framing. For supported content accept identity or
one gzip encoding. On complete transfers reject unsupported encoding, bad gzip
headers or checksums, truncated members and trailing garbage even if the decoder
reports unexpected EOF. If decoding fails early establish framing within the
remaining budget. Pause on ambiguity. Preserve unexpected complete supported
pages for offline review without judging legal content.

## Access challenges

Unverified. The 2026-12-14 browser sample loaded AWS WAF scripts and telemetry.
Raw automated responses remain unknown. Use this order for content checks. Both
`denied` and `invalid_body` pause and stop. Their order decides only the
recorded label.

1. Any `x-amzn-waf-action` header at any status, including interim responses,
   means `denied`. Match the name case insensitively. The `challenge` and
   `captcha` values come from
   [AWS documentation](https://docs.aws.amazon.com/waf/latest/developerguide/waf-captcha-and-challenge-actions.html),
   unverified here. Treat even an unknown or empty value as a challenge.
2. On 200 require exactly one `Content-Type` with a valid media type before the
   first semicolon. Otherwise record `denied`. A bad charset parameter alone
   does not fail this step.
3. Accept only `text/html` and `text/plain`. All other media, including
   `application/xhtml+xml` and unidentified types on 404 or 410, are
   `unsupported_media`. Keep no body, extract no links and continue unless a
   policy or safety stop applies. Reject any retained XHTML on resume.
4. For supported complete content, decoding, charset or UTF-8 failure means
   `invalid_body`, even if the site marker is absent.
5. Only on a non-fragment `text/html` 200 require the exact case-sensitive bytes
   `Singapore Statutes Online`. Absence means `denied`.
6. [Sanitize](#sanitizing) the validated body. Failure means `invalid_body`.
   Require the same marker in retained HTML when step 5 applies. Losing it
   during sanitizing makes the body invalid. Check before object installation.

No script, telemetry or other inferred marker qualifies. Keep only the allowed
request URL, time, final status if known, safe metadata, counts and a fixed
reason code. Discard challenge content, tokens, cookies, script URLs and
telemetry. Never execute, solve, replay, impersonate a browser or try another
route around a block. Under the [terms](sg-permission.md#conditions-and-rules)
only the owner decides whether to contact AGC. Provide the timestamp with zone,
affected route, status or challenge category, client identification, purpose,
window, rate, concurrency and attempts before stopping. Ask for an approved
access method. No automatic resumption.

## Sanitizing

Validate the complete `Content-Type` before filtering headers. For `text/plain`
and `text/html` accept only an absent charset or one literal `utf-8` value
(ASCII case insensitive, optionally quoted). Reject ambiguous or repeated
declarations, conflicting in-document encoding declarations, UTF-16 or UTF-32
byte order marks in either order and invalid UTF-8 as `invalid_body`. Never
transcode. Pass valid plain text through unchanged.

For `text/html` use one bounded token pass. Scan each tag's attributes once,
retaining value spans until the tag is complete. Match decoded names and values
case insensitively. Handle duplicates and any order without creating a tokenizer
per attribute. Refuse ambiguous parsing. Copy original bytes except for the
following values, counting each removal by kind.

- All `value` attributes on an `input` with any hidden type.
- All `content` attributes on a `meta` whose `name` or `http-equiv` contains
  `token`, `csrf` or `verification`.
- Every `nonce` attribute value.
- The entire inline script body if it contains `token`, `csrf`, `verification`,
  `session`, `nonce` or `cookie` in any letter case.

For a nonempty quoted value delete only the bytes between quotes, leaving `""`
or `''`. Replace the complete unquoted value token with `""`. Keep the equals
sign, surrounding whitespace, order and delimiters. Leave absent or empty values
unchanged and uncounted. Reject a rewrite that changes the attribute list on
reparse or exceeds the output limit.

Refuse incomplete tags, comments, doctypes and scripts. Bound input, working
storage and output by the page budget. Build no tree. The reader owns the
[depth bound](budgets.md#pipeline). Never execute scripts, load subresources or
follow links. Sanitize before hashing, link extraction or storage.

## Manifest

After any required object is durable, finalize the ledger, then append and sync
one private JSON line before the next dispatch.
[Abandoned attempts](sg-fixture-recovery.md#abandoned-attempts-and-progress) use
a separate line shape. For ordinary attempts use the following fields. Include
fixture number, requested URL, ID and ordinal, route, start and elapsed time,
sent flag, final status or unknown, safe headers, WAF actions, wire and expanded
bytes, overrun, pause reason and deadline if present, redaction counts and
outcome. Only `recorded` and `missing` have a retained SHA-256 and size. Apply
[local retention](sg-permission.md#our-readings).

Keep only validated `Content-Type`, `Content-Length`, `Content-Encoding`,
`ETag`, `Last-Modified`, `Cache-Control`, `Expires`, `Date`, `Age`, `Vary`,
normalized `Retry-After` and checked `Location` from the final response. Record
every `x-amzn-waf-action` value of every interim and final response, in receipt
order, in a `waf_actions` list: a literal value listed
[above](#access-challenges) after trimming HTTP space and tab, or `redacted` for
any other value. Persist no other interim header. Never persist cookies, raw
header dumps or diagnostic strings. Omit unsafe or oversized metadata and mark
the evidence incomplete. Never validate or reuse a truncated value. Parse safety
fields before applying the 2,048-byte per-value evidence limit.

Follow the [ordinary evidence rules](sg-fixture-recovery.md#ordinary-evidence)
for media, pause causes and deadlines on capture and resume.

Keep a single `Location` only if its original absolute URL passes the
[route allowlist](sg-sources.md#route-allowlist), or it starts with one slash
and passes with the exact origin prepended. Reject ambiguous or repeated fields.
For every rejected value store only `redacted` and the original byte length.
Never retain a prefix or derive an extra from a redirect.

## Tests

Use injected clocks, resolvers, connections and storage. Only ledger integration
cases need local PostgreSQL. No test contacts SSO. Require these cases before
live capture.

| Test                                      | Required proof                                                                                                                                                       |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestCandidates_Design`                   | Exact ordered table, all routes accepted, reject duplicate, off-grammar and unproven extras                                                                          |
| `TestCapture_Outcomes`                    | Every outcome, 30-attempt cap, fresh permission at send, no off-window traffic, no cookie or removed value retained                                                  |
| `TestFetch_InterimResponses`              | 100 and 103 before final 403 or 429, split buffers, upgrade, excess interim responses and shared framing cap                                                         |
| `TestPage_UTF8Only`                       | Mixed case, absent charset, conflicting labels, invalid bytes and both byte orders on HTML and plain text                                                            |
| `TestResume_LedgerCrash`                  | PostgreSQL, crash after object install keeps full charge, crash after Finish requires a new ID, no replay or refund                                                  |
| `TestFetch_WritePacing`                   | Slow and reversed TLS completions, partial writes, cancellation before and during write, blocked writer and guarded close                                            |
| `TestFinish_IndependentOverrun`           | PostgreSQL, tiny gzip over expansion cap, wire-only and framing breaches, concurrent denial, idempotent full charge and blocked scope                                |
| `TestFetch_GzipFraming`                   | Wire cap on every status. Decode and cap expansion only on 200, 404 and 410, corrupt versus cut gzip. Zero decoding on 403, 302 and 5xx                              |
| `TestSession_AllRetryAfter`               | Longest date or delta survives restart and malformed siblings, empty or overflowing values pause                                                                     |
| `TestResume_VerifyObjects`                | Missing, modified, aliased, wrong-size and wrong-store objects stop without extras or HTTP                                                                           |
| `TestCapture_CallerCancellation`          | Ctrl-C during I/O, joined persistence and gate errors, simultaneous denial and close                                                                                 |
| `TestDial_PublicRanges`                   | Both ends of each denied prefix, mapped addresses, zones, mixed answers and peer checks                                                                              |
| `TestManifest_Location`                   | Allowed relative and absolute targets, foreign, duplicate, encoded, token-bearing and oversized values, no raw leakage                                               |
| `TestPage_AttributesHasBoundedComplexity` | Work proportional to tag bytes with many tiny, late and duplicate attributes, exact untouched bytes                                                                  |
| `TestCapture_PolicyHTML200`               | Terms and FAQ failures including exhausted resume and failed sync, reviewed robots 404, stale record, browser hash differs from recorded HTML                        |
| `TestSSO_PrivateDirectory`                | Existing 0755 job locks untouched, unsafe state refused, legacy state cannot split ownership or reset a pause                                                        |
| `TestCapture_Challenge`                   | Literal marker, invalid media type, known, empty and unknown WAF values on any route or status, harmless SDK, no retained body or retry                              |
| `TestResume_Clearance`                    | Clear only after drain, no capture mutation, blocked scopes and deadlines persist, no clearance timestamp                                                            |
| `TestResume_TerminalStatus`               | Redirect and unexpected status stop once and never resend, even as extras. A missing finalized line blocks resume                                                    |
| `TestCapture_StatusBeforeBody`            | Non-UTF-8 and corrupt gzip on 302 and 502 retain status outcome, overrun still blocks                                                                                |
| `TestCapture_RejectXHTML`                 | XHTML unsupported, no object or links, ordinary capture continues, every policy route pauses, retained XHTML blocks resume                                           |
| `TestPage_EmptyAttributeValues`           | Reparse double, single and unquoted values adjacent to another attribute and at tag end                                                                              |
| `TestCapture_Refusals`                    | Each safety refusal before and after send, correct status, ledger result and pause, no retry                                                                         |
| `TestGate_PauseWriteRace`                 | Pause before registration, after registration and during blocked write, one writer at most, no later writes                                                          |
| `TestFinish_StaleOverrun`                 | Close plus stale overrun plus denial, session paused, own scope blocked, no commit or foreign run mutation                                                           |
| `TestRoute_ClosedGrammar`                 | Accept all candidates and sampled current links, reject omitted SL date, invalid dates, other page sizes, sorting and other supplements                              |
| `TestCapture_ReservationPurpose`          | Exact route and purpose for all candidates, extras and retries, no history class                                                                                     |
| `TestSSO_LegacyState`                     | Each command fails before mutation or traffic on any legacy entry, ambiguous lookup or both directories populated                                                    |
| `TestResume_LedgerSnapshot`               | PostgreSQL, every finalized outcome missing a line fails, torn tail, wrong class, missing object, reserved ordinal and exhaustion                                    |
| `TestCapture_ContentOrder`                | WAF beats media type, missing type beats charset, bad charset or UTF-8 beats missing marker, missing marker beats sanitizer failure                                  |
| `TestResume_AbandonedTwice`               | PostgreSQL, resume twice from one open reservation, exactly one synced line and unchanged charge. Reject each wrong field, duplicate or finalization                 |
| `TestCapture_BindingCleanup`              | Verify exact path and mode. Empty fresh capture with zero reservations removes both files and permits ID reuse. Preserve files on resume, uncertainty or replacement |
| `TestCapture_WriteOrder`                  | Verify object before Finish and synced line after Finish, with faults at each boundary and no further sends                                                          |
