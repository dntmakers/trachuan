# Singapore law sources

Proposed under [ADR 0019](../adr/0019-singapore-second-country.md). Singapore
Statutes Online (SSO), published by the Attorney-General's Chambers (AGC), is
the sole initial source. Include every current Act and every current piece of
subsidiary legislation across subjects, plus every dated version SSO publishes
for those instruments. A historical version of an instrument in scope stays in
scope. A link to another instrument does not admit it.

We propose starting with current instruments and reporting repealed Acts and
revoked subsidiary legislation as a coverage gap. Revisit their inclusion after
the first full run measures size and collection time.

Download the first production inventory and HTML directly from SSO into the
[local SG cache](sg-cache.md#first-collection-and-isolation). Start without a
prior inventory or baseline. Never use archived files, trial results or fixture
captures as source input or fallback. Keep the 76 private
[evaluation cases](sg-evaluation.md#old-product-roster) separate. Exclude
`scope_term_sg.csv`, its status defaults and all banhmi code. Only
[rendered samples](#fixture-evidence) have been inspected. Raw responses remain
unverified.

## Permission before collection and serving

[Source permission](sg-permission.md) records the terms and FAQ read on
2026-12-13, the rule each condition sets and the readings AGC has not confirmed.
The terms allow reproduction of legislation with a notice and automated
extraction from 3 a.m. to 7 a.m. Singapore time. The site has no `robots.txt`.

Unverified. The rendered samples link to the terms and FAQ. Verify those links,
the copyright notice and the browse menu on `https://sso.agc.gov.sg/`.

The primary checks permission for collection, storage, indexing, excerpts,
account access and MCP redistribution before enabling those uses. Preserve the
reviewed text, URL, capture date, hash and approved uses in the private source
record. Read the terms again before each collection window. A changed or
unavailable policy pauses collection and blocks publication until review. On
withdrawal or loss of authority apply the
[host country hold](countries-release.md#permission-withdrawal).

We propose keeping the existing account requirement for Singapore full text and
authenticated MCP access. Serving waits for the owner's decision on the
[open readings](sg-permission.md#our-readings).

Show the [notice](sg-permission.md#notice) beside text and snippets, on public
summaries and `/sources`, and once per SG API and MCP response page including
continuations and both MCP copies. Apply
[envelope accounting](countries-api.md#attribution-and-links).

Link the latest-version phrase to the canonical instrument and label the
separate dated source link with its version date. Use the SSO home link on
multi-document pages and include both links per document. Never show a notice
the owner has not approved.

[Collection](sg-collection.md) owns the session lock, access window, shared
limiter, network checks and failure rules for the MacBook worker and fixture
recorder. Require a
[reviewed trial](sg-collection.md#measure-before-bulk-collection) before bulk
access.

## Discovery and retrieval

At start freeze `sources/sg.yaml`, partition definitions, recipes, permission,
previous SG inventory if any, Singapore cutoff date and families chosen for
history. The first release takes only the edition current at cutoff for each
instrument. Later runs keep verified history and add earlier editions family by
family. Record unfilled intervals for
[dated selection](sg-provisions.md#dated-selection).

Add `sso` request evidence and `catalogue` membership. Discover each partition
through verified links including non-letter buckets. Check returned partition,
sequence, terminal marker and totals. Keep row IDs, hrefs, titles and page
hashes. Freeze each partition after two consecutive complete equal ID sets
within the [pass cap](budgets.md#pipeline). Repeated pages, missing partitions
or unstable sets block publication. Reconcile the union and Act-to-SL links,
including multiple parents. A partial pass never proves removal under
[membership](membership.md).

`expand` freezes each family's first verified history, cutoff edition, selected
earlier editions, source links and outline. Keep later dates as boundary
evidence only. Record missing selectors as gaps. After expansion closes, `fetch`
prefers `WholeDoc=1` for one HTML read per edition once
[comparison](#fixture-evidence) proves that view complete. Fall back to verified
fragments of that edition when the whole view is unavailable or incomplete.
Never guess dates or links, use PDF text or substitute a supplement for a
consolidation. Keep publication evidence separately.

SG links never qualify for [membership expansion](membership.md#fetch-drift).
After freeze queue new members, versions and navigation in workshop evidence for
the next run. Never restart or extend this run for drift. Fetch the original
dated target when verifiable. Quarantine conflicting identity, outline, text or
boundaries as edition gaps. Never splice versions or claim superseded text is
current. Close other items normally. The next run rediscovers each partition and
history and reconciles queued changes. Publish cutoff and observation range.

Keep immutable bundles with ordered page hashes, requested and canonical URLs,
dates, raw labels, history and locators. Adopt verified
[same-run acquisitions](sg-cache.md#same-run-adoption) without HTTP or new
observations. Never import another run's acquisition. Require
[fresh evidence](sg-cache.md#fresh-evidence-in-a-new-run) for each selected
resource in a new run. Only a verified edition-specific validator permits a
conditional 304. Otherwise require full reads. Apply the SG cache controls,
invalidation and recovery rules independently of the
[VBPL baseline](fetch-reuse.md#baseline).

## Identity, issuers and relations

Use a family key `sg:sso:act-<code>` or `sg:sso:sl-<code>`. The canonical source
route supplies the exact case-sensitive code. Admit only reviewed ASCII letters,
digits and internal hyphens in one segment. Reject escapes, path separators,
empty segments and collisions. Keep aliases only with explicit identity
evidence. A route change without proof opens an identity gap. Never join on a
similar title, parent Act, number or revision year.

Each dated `document.key` appends `:vYYYYMMDD` for the verified version start.
Require a full match of
`^sg:sso:(act|sl)-[A-Za-z0-9]+(-[A-Za-z0-9]+)*:v[0-9]{8}$` plus a real calendar
date and at most 107 ASCII characters for the code. Use these same checks in Go,
SQL, OpenAPI, MCP and Nuxt. This design reserves 128 characters for the SG key.
The longest prefix `sg:sso:act-` uses 11 characters and the suffix uses 10.
Limit the full joined anchor, including separators and all 76-character
`definition-t` components, to 383 code points. Thus
`11 + 107 + 10 + 1 + 383 = 512`, the [handle cap](budgets.md#request-limits).
Refuse overflows as gaps without shortening any identifier.

The suffix after `sg:sso:` is the workshop `source_id`. One catalogue item
supports all its versions. Store catalogued items without identifiable editions
in the family inventory with a gap. Never mint a date from a crawl. Keep
`class:primary`, `source:sso`, instrument type `Act` or the printed SL form
(such as Regulations, Rules or Order), printed title, number, issuer and issue
date separately. Preserve raw labels and normalize a reviewed vocabulary. Use a
generic `Subsidiary legislation` type when only that is established. An
unidentified issuer or number stays empty with a gap. Use Parliament or a named
rule maker only with enactment or making evidence. AGC hosting alone proves
neither. Keep codes as lookup aliases separate from legal numbers.

Store each explicit enabling provision as `legal_basis` from SL to Act. Show
incoming edges on the Act. A related list without that assertion supports only
`references`. Resolve `amends_supplements` and `repeals` from the acting
instrument to the named target on explicit wording or typed source links.
Preserve direction, raw label, page hash, locator, quote and source ordinal.
Deduplicate repeated navigation only by identical source observation. Bind an
edition or anchor only on exact evidence. Keep family-only endpoints unresolved
with their raw identity, a gap and no clickable edition. Never choose today's
text for an older target. An amendment, repeal link or absence of a link never
sets a validity stamp. Apply
[warning order](retrieval.md#timeline-and-warning-order).

## Version boundaries

Keep issue, publication, assent, revision, commencement, version and repeal as
separate events with raw values and evidence. Normalize unambiguous civil dates
to `YYYY-MM-DD` in Singapore. A version interval starts on its verified
applicability date. Use the explicit exclusive end, the day after a stated
inclusive last day or the next effective version start in an evidenced
continuous sequence. Only a confirmed continuing version has an open end. A
historical URL date or `ValidDate` request can fall inside an interval and
supplies no boundary by itself.

Require agreement across the history, returned heading and any explicit end.
Coalesce duplicate links only for identical edition evidence. A hole, unknown
boundary, conflicting same-day text, overlap or ambiguous commencement opens a
gap for the affected range. Never carry wording through it. Apply document and
provision commencement, suspension and repeal independently of the version
interval under [dated selection](sg-provisions.md#dated-selection). Report the
oldest covered dates and missing intervals. The current catalogue cannot prove
which other instruments existed on an earlier date.

## Later sources

We propose releasing SSO before MAS so we can verify statutory coverage
independently.

Add [MAS](https://www.mas.gov.sg/), [PDPC](https://www.pdpc.gov.sg/) and
[CSA](https://www.csa.gov.sg/) in that order by approved topic. Each owns a
separate `sg:<source>:<stable-id>` namespace and version history. Keep
unnumbered guidance distinct by verified publisher ID. Link a reproduced SSO
instrument to the SSO identity only on proof. Never promote guidance to an Act.

## Fixtures to record

The primary records these 23 candidates in order within the window using the
[recorder](sg-recorder.md). The hard cap is 30 HTTP attempts total including
failures, retries and corrections. Disable subresources. Use unconditional
requests and stop after recording any 3xx. Check access first. Use the seven
spare attempts only for permitted retries or `--extra` URLs. Each extra must be
a distinct [allowlisted](#route-allowlist) link from earlier verified HTML in
this capture. Log substitutions. Record the
[validator evidence](sg-cache.md#fresh-evidence-in-a-new-run). A refusal stops
collection. A missing example leaves its gate closed. Save status, safe headers,
time, requested URL and sanitized HTML including the elements named here, in
[provisions](sg-provisions.md#anchors-and-citations) and in
[report validation](countries-api.md#report-validation).

| Fixture | Candidate URL                                                                                         |
| ------: | ----------------------------------------------------------------------------------------------------- |
|       1 | `https://sso.agc.gov.sg/robots.txt`                                                                   |
|       2 | `https://sso.agc.gov.sg/`                                                                             |
|       3 | `https://sso.agc.gov.sg/Terms-of-Use`                                                                 |
|       4 | `https://sso.agc.gov.sg/Help/FAQ`                                                                     |
|       5 | `https://sso.agc.gov.sg/Browse/Act/Current/A?PageSize=100`                                            |
|       6 | `https://sso.agc.gov.sg/Browse/Act/Current/S?PageSize=100`                                            |
|       7 | `https://sso.agc.gov.sg/Browse/SL/Current/A?PageSize=100`                                             |
|       8 | `https://sso.agc.gov.sg/Browse/SL/Current/S?PageSize=100`                                             |
|       9 | `https://sso.agc.gov.sg/Browse/SL/Current/S?PageSize=100&PageIndex=2`                                 |
|      10 | `https://sso.agc.gov.sg/Browse/SL/Revoked/S?PageSize=100`                                             |
|      11 | `https://sso.agc.gov.sg/Act/PSA2019`                                                                  |
|      12 | `https://sso.agc.gov.sg/Act/PSA2019/Historical/20200128?DocDate=20190610&ValidDate=20200128`          |
|      13 | `https://sso.agc.gov.sg/Act/PSA2019/Historical/20240404?DocDate=20220511&ValidDate=20240404`          |
|      14 | `https://sso.agc.gov.sg/Act/PSA2019?ProvIds=Sc1-`                                                     |
|      15 | `https://sso.agc.gov.sg/Act/BA1970`                                                                   |
|      16 | `https://sso.agc.gov.sg/Act/PDPA2012`                                                                 |
|      17 | `https://sso.agc.gov.sg/Act/CA2018`                                                                   |
|      18 | `https://sso.agc.gov.sg/SL/PSA2019-RG2?DocDate=20251216`                                              |
|      19 | `https://sso.agc.gov.sg/SL/PSA2019-S810-2019/Historical/20200128?DocDate=20210630&ValidDate=20200128` |
|      20 | `https://sso.agc.gov.sg/SL/PSA2019-RG2?DocDate=20251216&ValidDate=20251217`                           |
|      21 | `https://sso.agc.gov.sg/SL/PSA2019-S810-2019/Historical/20241004?DocDate=20251216&ValidDate=20241004` |
|      22 | `https://sso.agc.gov.sg/Acts-Supp/2-2019/Published/20190220`                                          |
|      23 | `https://sso.agc.gov.sg/Act/PSA2019?WholeDoc=1`                                                       |

### Fixture evidence

Unverified for transport and extraction. On 2026-12-14 the primary saved
rendered DOM for 5, 11, 18 and 23 privately. These observations guide capture
only. Verify each against the unconditional response before choosing selectors.
Never copy hidden values. The samples include unnamed hidden inputs,
verification fields and a hidden version date. Use visible dates and links for
edition evidence.

- **5 to 10.** In 5, `table.browse-list > tbody > tr` has 26 rows. The first
  cell's `a.non-ajax` links to an Act. Ignore duplicate action menus. Compare
  `.page-count`, `.pager-top` and `.pager-bottom`, `.page-index`, `.page-size`
  and disabled arrows. The sample has no next link. Its menu links to `All`,
  individual letters, title sorting and subtype filters. Record actual buckets,
  totals, statuses, first and last rows and terminal controls. Global SL
  coverage, revoked navigation and the `PageIndex` probe in 9 remain unverified.
- **11 to 17.** Compare desktop and mobile `div.timeline` entries,
  `.timestamp a`, `.status`, banner and selected edition. The current link in 11
  is `/Act/PSA2019?ValidDate=20250309`. Its history supplies 12 and 13. Keep
  both dates even when `DocDate` is later. Record each canonical link, every
  timeline label and href, date bounds, title, number, issuer, commencement,
  history, amendment and repeal notes, subsidiary links, outline and fragments.
  Compare requested and returned editions and each historical body with its
  default. No sample proves the `ProvIds` probe in 14.
- **18 to 22.** The primary observed `/SL/PSA2019-S810-2019` redirect to 18. Its
  timeline links to 19 to 21 with two different codes. Check identity and
  boundaries independently. Never infer an alias from a redirect. Capture the
  Act fields plus parent links, enabling words, maker, units, forms and
  Schedules. These four views cover one timeline. Other SL families and special
  Schedule labels still need verified catalogue links. For 22 verify
  publication, enacted number, links, commencement and amendments.
- **23.** Default 11 has four `div.prov1` blocks. The roughly 880 KB whole view
  has 129, with `td.prov1Hdr` and `td.prov1Txt`. The sampled header IDs match
  `pr[0-9]+[A-Z]?-`. Count `div.prov1Rep` separately. Only 142 of 148 outline
  checkbox identifiers match a body ID even including those 13 blocks. Account
  for every difference. Compare edition, ordered outline, text, omissions and
  Schedules against 11 and verified same-edition fragments. Include 14 only if
  it returns the requested fragment and edition. A 200 or a block count alone
  cannot prove completeness.

### Route allowlist

Match the entire ASCII URL literally, case sensitive, up to 2,048 bytes. Prefix
exactly `https://sso.agc.gov.sg` with no explicit port. Append one path and its
listed query in order. Brackets mark optional parts, braces placeholders. Reject
everything else before DNS, including escapes, whitespace, fragments, userinfo,
dot segments, extra delimiters, empty or repeated keys and unlisted
combinations. Apply the same check to extras and retained redirect targets. This
grammar grants no dispatch or public citation authority.

| Path                                             | Query                                                       | Class                                         |
| ------------------------------------------------ | ----------------------------------------------------------- | --------------------------------------------- |
| `/`, `/robots.txt`, `/Terms-of-Use`, `/Help/FAQ` | none                                                        | `home`, `robots`, `terms`, `faq` respectively |
| `/Browse/{list}/{bucket}`                        | `?PageSize=100[&PageIndex=2]`                               | `catalogue`                                   |
| `/Act/{code}`                                    | none, `?ValidDate={date}`, `?WholeDoc=1` or `?ProvIds=Sc1-` | `act`, except `fragment` for `ProvIds`        |
| `/SL/{code}`                                     | `?DocDate={date}[&ValidDate={date}]`                        | `sl`                                          |
| `/{kind}/{code}/Historical/{start}`              | `?DocDate={date}&ValidDate={start}`                         | `act` or `sl` by kind                         |
| `/Acts-Supp/2-2019/Published/20190220`           | none                                                        | `supplement`                                  |

- `list` is `Act/Current` or `SL/Current` with bucket `A` or `S`, or
  `SL/Revoked` with `S` only. Only `SL/Current/S` admits `PageIndex=2`.
- `kind` is `Act` or `SL`. Apply the
  [code grammar](#identity-issuers-and-relations). Both `start` values must
  agree. Dates are real Gregorian `YYYYMMDD` from `00010101` through `99991231`.
  Require `DocDate` on SL because the sampled current links include it.
  Unverified whether SSO requires it. Admit `WholeDoc` and `ProvIds` only on
  `/Act/PSA2019`.
- Exclude sorting, subtype filters, `ViewType` (including `Rss`, `Sl`, `Print`,
  `Pdf`, `Within`), cache busters and other supplements. Review new forms before
  use.

For recorder reservations use `policy` for `robots`, `terms` and `faq`,
`discovery` for `home` and `catalogue`, and `body` for `act`, `sl`, `supplement`
and `fragment`. Historical paths keep their instrument class. Apply the same
mapping to extras and retries.
