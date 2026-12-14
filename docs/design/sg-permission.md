# Singapore source permission

For [Singapore sources](sg-sources.md). The primary read the Singapore Statutes
Online (SSO) terms and FAQ in a browser on 2026-12-13. This note records what
they grant, the rule each condition sets and the readings that remain ours.

## Evidence

| Page                                  | Result on 2026-12-13                            |
| ------------------------------------- | ----------------------------------------------- |
| `https://sso.agc.gov.sg/Terms-of-Use` | Clauses 1 to 31, read in full                   |
| `https://sso.agc.gov.sg/Help/FAQ`     | Sections A to E, read in full                   |
| `https://sso.agc.gov.sg/robots.txt`   | HTTP 404, so the site publishes no robots rules |

The terms belong to the Attorney-General's Chambers (AGC) and stay outside Git.
Keep the dated text copies and their SHA-256 values in the private
`work/permissions/sg/` directory of the data checkout. Neither page names a
request rate, a concurrency limit, an API or a bulk export.

## Conditions and rules

| Clause                | Condition                                                                                                                                           | Rule here                                                                                                               |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| 13                    | Users may use or reproduce any Singapore legislation in print or electronic material or platforms, commercial or not                                | Legislation text only. Never copy site graphics, images, branding or other page content (clauses 5 and 6)               |
| 13(a)                 | State that the legislation is Singapore Government copyright, reproduced with AGC permission, and that readers may check SSO for the latest version | The [notice](#notice) on every page and response that carries Singapore text                                            |
| 13(b)                 | The platform is responsible for accuracy                                                                                                            | Visible gaps, the [evaluation](sg-evaluation.md) and no claim of authority                                              |
| 13(c)(i)              | No suggestion that AGC or SSO is affiliated with or endorses the platform                                                                           | The notice says so. No SSO logo or banner                                                                               |
| 13(c)(ii), 13(d)(iii) | No disruption, no unreasonable or disproportionately large load, no circumvention of security                                                       | The [measured profile](sg-collection.md#measure-before-bulk-collection). A denial stops collection. Never evade a block |
| 13(d)(i)              | Automated extraction only from 3 a.m. to 7 a.m. Singapore time                                                                                      | The [collection window](sg-collection.md#one-clock-and-lock)                                                            |
| 13(d)(ii)             | Extraction must not be abusive, intrusive or deceptive                                                                                              | The client names itself as automated. No browser identity, rotating addresses or proxies                                |
| 14, 15                | AGC may revoke or change the permission without notice and may deny access                                                                          | Read the terms again before each collection window. A change pauses collection until review                             |
| 16, 17                | After revocation remove the legislation. After a change comply or remove it                                                                         | The [country hold](countries-release.md#permission-withdrawal)                                                          |
| 8                     | SSO text is unofficial. The Government Gazette is authoritative                                                                                     | The notice and the document stamp                                                                                       |
| 7                     | No modification of the content                                                                                                                      | Split and index text without changing its wording. Never translate or summarize it                                      |
| 21, 22                | No caching or framing of SSO. Links are allowed when the whole SSO page opens as it is                                                              | Plain links to SSO pages. Never frame, embed or serve a stored SSO page                                                 |

## Our readings

AGC has confirmed none of these. Each is the primary's reading of the text.

1. Clause 13(d) expects automated extraction, so keeping fetched legislation
   pages in a private local store as extraction evidence falls under clause 13.
   Clause 21 sits under linking from other websites and bars serving or
   mirroring SSO pages. Keep retained pages on the MacBook only. Never publish
   them, commit them or copy them to a host. A backup needs a separate decision.
2. Splitting text into provisions and showing excerpts is reproduction under
   clause 13 when the wording stays exact.
3. Full text behind an account and delivery through MCP are an electronic
   platform under clause 13.

Readings 1 and 3 decide whether Singapore can be served. The owner decides
whether to ask AGC to confirm them before serving. Fixture capture and private
measurement proceed under clause 13(d).

## Notice

The terms prescribe the information, not the words. Proposed wording, pending
owner review:

> Singapore legislation is subject to the copyright of the Singapore Government
> and is reproduced here with the permission of the Attorney-General's Chambers
> of Singapore. Check Singapore Statutes Online for the latest version. This
> text is unofficial. The Government Gazette holds the authoritative text. This
> service is not affiliated with or endorsed by the Attorney-General's Chambers
> or Singapore Statutes Online.

## What the FAQ establishes

- SSO text is an unofficial consolidation. The Gazette is authoritative (B1).
- The timeline on a legislation page shows which version is displayed (B2).
- New and amending legislation appears under "As Published" within three working
  days of Gazette publication (B4).
- An amendment joins the current version within three working days after it
  comes into operation. Before that it appears as a future version in the
  timeline (B7 for Acts, B8 for subsidiary legislation). A current version can
  therefore lag a published amendment, and a timeline can hold versions that are
  not yet in force.
- SSO offers a "New Legislation" RSS feed and an amendments RSS feed per current
  instrument (B9). Treat them as candidate change signals. Their URLs and
  content are unverified.
- Versions before 1998 appear only where SSO holds digital records (B11). Report
  earlier intervals as gaps.
- The 2020 Revised Edition renumbered provisions in some Acts and added
  comparative tables. Subsidiary legislation can still cite the earlier numbers
  (section E). Resolve a cross-reference only on evidence for the cited edition.
