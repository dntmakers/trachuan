# Singapore HTTP transport

Both clients use
[shared admission and accounting](sg-collection.md#one-clock-and-lock). Require
the [route allowlist](sg-sources.md#route-allowlist) and an honest automated
client. No proxy, redirect following, speculative fetch or hidden retry. Every
attempt passes the same gates.

## Addresses

Resolve once per dial. Reject zones and invalid addresses before unmapping
IPv4-mapped IPv6. Require every answer and the peer to pass one table. Deny
empty or mixed unsafe sets. Dial one checked numeric address on 443. Verify that
exact peer and port before HTTP. Use the original host for TLS verification and
Host.

Deny unless globally reachable unicast. Exclude entire special blocks, even
exceptions. Check the table against IANA
[IPv4](https://www.iana.org/assignments/iana-ipv4-special-registry/) and
[IPv6](https://www.iana.org/assignments/iana-ipv6-special-registry/) before live
use and on updates. Registry currency remains unverified.

| Family | Eligible space  | Exclusions (including contained ranges)                                                                                                                                                                                                                                                                       |
| ------ | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| IPv4   | IPv4 unicast    | `0.0.0.0/8`, `10.0.0.0/8`, `100.64.0.0/10`, `127.0.0.0/8`, `169.254.0.0/16`, `172.16.0.0/12`, `192.0.0.0/24`, `192.0.2.0/24`, `192.31.196.0/24`, `192.52.193.0/24`, `192.88.99.0/24`, `192.168.0.0/16`, `192.175.48.0/24`, `198.18.0.0/15`, `198.51.100.0/24`, `203.0.113.0/24`, `224.0.0.0/4`, `240.0.0.0/4` |
| IPv6   | `2000::/3` only | `2001::/23`, `2001:db8::/32`, `2002::/16`, `2620:4f:8000::/48`, `3fff::/20`                                                                                                                                                                                                                                   |

## HTTP responses

Read through at most eight informational responses on one buffered stream.
Refuse 101 upgrades. Only a final 200 to 599 supplies status. Apply the
[refusal rule](sg-recorder.md#outcomes) on an upgrade or protocol error. Bound
all headers and framing together to 1 MiB per attempt. Apply the wire
[page limit](budgets.md#pipeline) at every status, including partial reads.
Apply the same limit separately to expanded bytes only for
[eligible content](sg-recorder.md#outcomes) on 200, 404 or 410. Never decode
other statuses. Enforce limits before allocation. Retain only
[safe headers and sanitized content](sg-recorder.md#manifest).

## Pauses and retries

Pause on 401, 403, 429, [challenge](sg-recorder.md#access-challenges), any
`Retry-After`, load signal or breached latency or error limit. Stop sends,
cancel outstanding work, persist the shared pause and enforce the worker pause
and commit barrier. Follow the
[local procedure](../runbooks/corpus-local.md#source-settings-and-pauses).
Require owner reconciliation of both states under lock. Never probe for
recovery.

Parse every `Retry-After` field separately before evidence filtering, including
interim responses. Accept only decimal seconds from receipt or a complete HTTP
date ([RFC 9110](https://www.rfc-editor.org/rfc/rfc9110#section-10.2.3)). Never
split a date at a comma. Persist the latest valid deadline across fields,
attempts and restarts even if another value is empty, malformed or overflows.
Such errors require review. Expiry never clears a pause.

Reject 3xx except a
[verified conditional 304](sg-cache.md#fresh-evidence-in-a-new-run). Apply
[outcome rules](sg-recorder.md#outcomes) before any separately admitted retry.
Record failures without adoption, then a source gap on exhausted retry. Keep
unexpected successful shapes for offline review. Never execute scripts or render
raw HTML. Keep clocks outside content identity.
