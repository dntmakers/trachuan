# Country interfaces

Proposed for [law by country](countries.md). One authenticated MCP endpoint and
one website serve both countries. The same engine selects the release and
[dated wording](sg-provisions.md#dated-selection) on both paths. Preserve VN
behavior except for the explicit additions below.

## Selection and errors

Require `country` as the string enum `vn`, `sg` on law calls to `guide`,
`corpus_status`, `search`, `read`, `taxonomy`, `changes`, `quality_gaps` and
`report_issue` and on their existing web request bodies. Reject mixed law and
framework selectors. For countryless status, taxonomy and public listing GETs
accept one optional `country`, defaulting to `vn` only on omission. Resolve
public and signed-in document GETs from the key and check it against the Nuxt
route country. Keep the fixed home sample VN-only.

Use the [edition grammar](sg-sources.md#identity-issuers-and-relations) for SG
keys in filters, changes, summaries, reports, links and handles. Validate the
exact key against the selected country at runtime. Require whole-string matches
and reject control characters. Do not narrow VN's existing accepted keys.

- Unknown, repeated, null or empty selectors, bad top-level handles, malformed
  `{key}` and mismatched filters are `invalid_request` (HTTP 400). After normal
  authentication and request validation, a supported country disabled, on hold
  or without an available release returns `unavailable` (HTTP 503, MCP
  `isError:true`, `error.code:"unavailable"`,
  `error.message:"Service unavailable."`). Check before caches and again before
  output. No SG notice or content on an error. Preserve ordinary `not_found` for
  a missing valid document.
- Schema violations and mixed law/framework batches fail the call. A bad or
  foreign `read` item handle is `invalid_item`. Ranges require a document handle
  and two bare anchor strings `from` and `to` within that edition. Never prefix
  them with country or key. Full handles in either position, absent anchors in
  the tree or reversed bounds give `invalid_range`. A missing field is an
  invalid item. A malformed or mismatched `next` gives `invalid_next`. An
  inactive release gives `release_expired` at the existing call or item scope.

### Gap cursors

Keep VN's decimal `quality_gaps` cursor VN-only. SG accepts no decimal cursor.
For SG use two unpadded base64url strings joined by `.`. The first encodes
compact UTF-8 JSON with exactly `v:1`, `op:"quality_gaps"`, `country:"sg"`,
`release` string, `filters` lowercase SHA-256 hex and `after` positive int64, in
that order. Hash the compact JSON array `[kind,node]` of the validated strings,
empty for omission. Use the last returned gap ID in ascending order. The second
encodes HMAC-SHA256 of the first string under a dedicated random 32-byte
in-memory server key renewed at process start. Verify in constant time before
decoding. Reject noncanonical bytes, duplicates, wrong bindings, an invalid MAC
or a token from a previous process as `invalid_request`. An authentic inactive
release gives `release_expired`. Restart from page one. Use the
[cursor and page bounds](budgets.md#request-limits). No new public HTTP gaps
endpoint. Framework continuations retain their own contract.

## Shared response fields

Apply these additions to MCP `structuredContent` and its matching text copy, web
JSON and `packages/schema/openapi.yaml`, including closed schemas. Select
country-specific branches. All new objects are closed. Fields below are required
for SG unless marked optional. Dates are Gregorian `YYYY-MM-DD` strings. Counts
are nonnegative int64. Preserve required nulls and empty arrays through MCP
empty-field removal. Regenerate the
[changes schemas](changes-schema-generation.md) and client with
`make schema-gen`. Test both success and error branches on the actual encoded
responses.

- `CorpusStatus` returns `country` for both countries. SG `documents` counts
  distinct instrument families. Add `editions` count, `coverage_date` date,
  `excluded_sources` array of source strings and `features.taxonomy` boolean
  false. Keep public `features.public_summaries` boolean. Report gap counts by
  kind, including `date_coverage`. Count a family once per applicable facet.
- `Document` and `PublicSummaryDocument` add `family` string, `version_from`
  date, `version_to` date or null for proven open end, and `latest_url` HTTPS
  string. Use `source_url` for the verified edition. Use `text_source` value
  `html_transcription` where that field exists. Keep legal `effective_from` and
  `effective_to` separate. Add the same four edition fields and `source_url` on
  each resolved `ItemResult`, including continuation pages without a document
  entry. `doc` stays the edition key. Search hits reference that key in
  `documents`. Keep `DocumentPage.item` and file placement unchanged. For each
  SG `control_law` edge add `source_url` and `latest_url` HTTPS strings to its
  `to` object from the same verified mapping snapshot. Withhold edges without
  required attribution. Keep the signed law pin and entitlement checks.
- Add `provision_status` of type `StatusStamp` to both kinds of `Hit` and to
  `provision` units. Require `class` from `in_force`, `partial`, `not_yet`,
  `expired`, `suspended`, `unknown`, `current` boolean and `basis` from
  `source_status`, `dated_evidence`, `version_interval`. Keep `status_basis`
  optional, omitted on unconfirmed dated status. Apply these rules to the SG
  document stamp too. Public summary stamps retain today's source basis.
- Extend `Unit.kind` with `context` and `gap`. Context has `anchor` of the
  owning ancestor, `role` enum `lead`, `between`, `closing`, `text` string and
  optional paired positive integers `part`, `parts` using the existing text
  split. Preserve source order. The same roles extend `Fragment.role` alongside
  `body`. A gap unit carries `locator` string and `gap` of type `Gap` with
  `kind`, `document_key` and `message` strings and optional `anchor` string. A
  final source loss has `complete:false` and no `next`.
- Extend `TimelineEvent` by a distinct `kind:"version"` branch inside a
  `timeline` unit. It contains exactly `kind`, `date` (version start),
  `version_to` date or null, `handle` edition key string, `source_url` and
  `latest_url` HTTPS strings. Keep relation actor and target branches separate.
  Use `ItemResult.gaps` for unfilled intervals. For `date_coverage` extend `Gap`
  with `family` string, `from` inclusive and `to` exclusive dates, each bound
  nullable when unknown. The aggregate search notice has only `kind` and
  `message`. Never give a handle to unavailable wording.
- For SG `PublicSummaryOutline.kind` admit only `part`, `division`,
  `subdivision`, `section`, `regulation`, `rule`, `article`, principal
  `paragraph` and `schedule`. `PublicSummaryDocument.gap_kinds` is a distinct
  string array of `missing_effective_date`, `date_coverage`, `incomplete_text`,
  at most three. Keep existing VN enums. Never show operative content as a
  heading. The SG document list accepts an optional `cursor` string and returns
  optional `next_cursor` string under the
  [list limits](countries-rollout.md#inventory-and-build-limits). Bind it to
  country, release and last unique edition key in byte order.

## Attribution and links

Add top-level `attribution` with exactly `notice` string and `url` HTTPS string
once per successful SG law response page, including public listings, status,
changes, issue submission, continuations and empty results. Include it also on
pages containing SG framework evidence or mixed SG material. Use the
[approved notice and latest link](sg-sources.md#permission-before-collection-and-serving).
Only the notice may use the fixed home URL `https://sso.agc.gov.sg/` for a
collection or a page without one resolved instrument. Preserve per-document
links in the evidence. No unreviewed notice reaches production.

Serialize attribution in the response envelope, outside `read`'s 40,000 code
points of units, part and file limits, the whole-document unit budget and the 64
KiB stored summary row. Count its actual encoded size against any whole-body cap
before filling a bounded page. Verify progress with the longest approved notice,
document links and continuation. Fail admission if required fields and one legal
unit cannot fit. Never shorten the notice or duplicate it per hit.

For SG only, one validator covers `source_url`, `latest_url`, `SourceFile.url`,
timeline and framework citation links. Require exact `https://sso.agc.gov.sg`
with no userinfo, explicit port, trailing dot, escapes, whitespace, controls,
backslashes, fragments or extra delimiters. Match the exact verified code and
instrument type. The latest path is `/Act/{code}` or `/SL/{code}` with no query.
Allow a dated link only for the same instrument with the exact reviewed
`?ValidDate=YYYYMMDD` on an Act or `/SL/{code}/Historical/YYYYMMDD` without
query on SL. Require a valid date and recorded proof that the URL selected that
edition. Activate only fixture-confirmed forms. Never infer a dated link from a
request date. Reject all other parameters, even on a valid origin. The
[recorder allowlist](sg-sources.md#route-allowlist) only permits capture.
Observed `DocDate` and historical Act links remain ineligible for public use
pending fixture evidence and review of this contract.

Null rejected optional file URLs without dropping the file. A required link
failure blocks that evidence with a provenance gap. Never salvage an unsafe URL
by stripping its query. Keep [VN file disclosure](mcp-read.md#source-files) and
existing VN document links byte-for-byte unchanged. The server never requests a
source URL.

## Reports

Add `country text NOT NULL DEFAULT 'vn'` with a `vn` or `sg` check in one
additive auth migration on `issue_report` and `issue_report_export`. Existing
rows and old writers retain VN. Require nonempty document keys to agree with
their country. Preserve empty key and anchor on a missing report without a
handle. New writers always supply country explicitly. Before opening SG, replace
`issue_report_open_idx` atomically with uniqueness on account plus
`(country,document_key,anchor,kind,target)` for open rows. Replace the triage
index with those group columns plus state. Exclude country-unaware writers by
floor before SG writes. Refuse downgrade with SG rows or snapshots.

Update `apps/server/sql/issue_report.sql` and regenerate stores. Include country
in group selection, group digest, dedupe, decisions, own listing and snapshot
copy. Add required `country` to each web `Report`. Keep account ownership,
withdrawal, retention and abuse limits global across countries. Export one
country per batch, including country in new manifests and records. Keep old
batch IDs and byte-identical VN replay. Add `export_version` integer default 1
to snapshot rows. New batches explicitly write 2. Reject mixed versions or
countries per batch. Version 1 emits the original fields only. Version 2 adds
country and version. Route triage to `sources/<cc>-knowledge.yaml` under
reviewed intake only.

In `deploy/host/auth-runtime-grants.sql` verify the existing table grants cover
new columns. Runtime keeps `SELECT`, `INSERT`, `UPDATE`, `DELETE` on reports,
only `SELECT`, `DELETE` on exports. The isolated owner CLI creates snapshots. No
portal grant. Prove same target across countries, keyless dedupe, legacy rows,
export replay and forbidden runtime export writes.

### Report validation

Keep [closed suggestions](error-reports.md#report). `broken_citation` requires a
number in the selected release. `missing_document` requires a syntactically
valid printed number even when absent from the catalogue. Validate an optional
referring provision separately. Use registry values `printed_number_grammar` and
`earliest_issue_date`, the country's civil clock and existing date ordering and
upper bounds. Never copy the VN suffix list or 1945 floor to SG.

Unverified: Record the printed Act number in the header at
`https://sso.agc.gov.sg/Acts-Supp/2-2019/Published/20190220` and the printed SL
number and year in [SL fixtures 18 to 21](sg-sources.md#fixtures-to-record).
Freeze only demonstrated alternatives for SG `printed_number_grammar`.

Unverified: Record any earliest statutory coverage date and exceptions in the
coverage answer at `https://sso.agc.gov.sg/Help/FAQ` and check the original
issue date in the legislative history at `https://sso.agc.gov.sg/Act/BA1970`. A
sample date or online coverage start cannot establish `earliest_issue_date`.
Require an authoritative lower bound or a reviewed policy before enabling SG
report intake. Never guess either registry value.

## Guide and web

Use neutral tool descriptions. Keep VN guide text. Give SG these instructions.

> Search in English or use an instrument code. Check corpus_status for scope and
> dates. Omit as_of for today. For a specific day use as_of. For a period use
> in_force_only:false and inspect non_current and the timeline. Scan compact
> hits and batch read edition handles at the same release. Follow next until it
> ends. Cite only complete text with printed path, version date, source and
> release. Check warnings, gaps, incoming amendments and legal_basis links.
> Dated wording alone cannot prove force. Abstention is advisory. Use changes
> for release differences, quality_gaps for missing evidence and report_issue
> for a structured correction.

We propose launching SG without a subject taxonomy because the archived topic
terms cannot classify the full statute book.

Return zero nodes and empty root or text results. Reject named nodes in
`taxonomy`, `search` and `quality_gaps`. Hide topic navigation and return 404
for SG topic pages. Keep type, issuer, issue dates and document preferences
under [filter ordering](retrieval.md#filter-contract).

We propose English as the default for `/sg/` pages. Honor an explicit language
choice and keep Vietnamese as the default elsewhere.

Add `/sg/search`, `/sg/documents/{key}`, `/sg/changes` and public
`/sg/documents/{key}/summary` under [web](web.md). Switching country starts a
fresh search. Keep questions out of URLs. Preserve authentication, CSRF and
canonical `next` rules. Show an edition selector with dated links. Serve public
metadata for the current edition only after admission. Omit unapproved headings,
historical summaries and text. Never localize law or citation labels. Follow
[withdrawal rules](countries-release.md#permission-withdrawal) and invalidate
internal summary caches by country, generation, language, release and local
midnight. Update navigation, terms, `/connect`, `/sources` and `/llms.txt`.

## Discovery

Extend [discovery](discovery.md) by country. Without a `lang` cookie an SG
summary renders English, `lang="en"` and `og:locale` `en_US`. Explicit choices
change the interface and locale only. Keep `Legislation.inLanguage` `en` and
`legislationJurisdiction` `SG`. Keep canonical URLs country-specific. On
`/sources` emit one `Dataset` per available country, distinct `@id` ending in
`#vn` or `#sg`, with that country's release, sources, counts and coverage. Use
`inLanguage` `vi` and `spatialCoverage` `Việt Nam` for VN, `en` and `Singapore`
for SG. Suppress held countries everywhere.

Build `/sitemap.xml` from one availability snapshot. For each enabled country
check status and all summary list pages at its own release. Require matching
taxonomy codes only for countries serving a tree. Never compare SG and VN
release IDs. Refresh mismatched status once and restart that country's list. On
failure or another mismatch return uncached 503. Include only indexable current
summary URLs. Keep VN topics and fixed pages. Recheck the hold before output.
Test unequal releases, missing codes, mid-page activation and closure.
