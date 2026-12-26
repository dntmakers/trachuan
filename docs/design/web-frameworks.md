# Framework pages on the website

Decision: [ADR 0016](../adr/0016-control-frameworks-corpus.md). This note owns
the website pages for control frameworks: which pages exist, what each shows and
how they look. Four notes own the parts:

- [framework text](web-frameworks-text.md): labels, prose, commands and tables;
- [finding and moving](web-frameworks-navigation.md): the edition list, the
  search filter, contents, previous and next, page titles, Back;
- [states](web-frameworks-states.md): empty, weak, loading, failed and withheld,
  focus and announcements;
- [words](web-frameworks-words.md): the fixed words per field and state.

The data contract is [framework results](frameworks-results.md) and
[read results](frameworks-results-read.md); who may read what is
[framework access](frameworks-access.md); the routes are in [web](web.md).

The pages render what `/api/v1/frameworks` returns and decide nothing about
access: the server already reduces every record. A page never computes a count,
a title or a text the response does not carry, and never falls back from one
field to another.

## Pages

| Path                                             | Content                                                             | API                                                                                        |
| ------------------------------------------------ | ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `/frameworks`                                    | every framework version of the release                              | `GET /api/v1/frameworks`                                                                   |
| `/frameworks/search`                             | search of the frameworks corpus                                     | `POST /api/v1/frameworks/search`                                                           |
| `/frameworks/{code}/{version}`                   | one version: head, outline, gaps                                    | `GET .../versions/{handle}`, `GET .../versions/{handle}/outline`, `GET .../gaps?versions=` |
| `/frameworks/{code}/{version}/control?citation=` | one control: head, text when readable, mappings, children, contents | `GET .../controls/{handle}`, `GET .../versions/{handle}/outline`                           |

Search has its own path, so a law search link never becomes a frameworks search.
`/vn/search` and `/frameworks/search` carry two links, "Văn bản pháp luật" /
"Legal documents" and "Khung kiểm soát" / "Control frameworks", in a `nav` named
"Kho tra cứu" / "Collection", the current one marked `aria-current="page"`. The
`nav` stands in the query form. On `/vn/search` from 768 px, where the form is
in the site header, it stands in the page content above the filters and results.
The law search renders both places and CSS shows one, because the server does
not know the width; focus moves to the same link when the layout changes. The
links move between the two paths without the query; the query text never enters
a URL on either. They are links because they navigate: a select that moves the
page when its value changes breaks
[WCAG 3.2.2](https://www.w3.org/WAI/WCAG22/Understanding/on-input.html), and
arrow keys would leave the page.

**URLs and handles.** `{code}` and `{version}` must match the handle grammar of
[results](frameworks-results.md#handles-and-identity), else the page is the
fixed 404. A citation travels in the `citation` query parameter, never as a path
segment: a citation may be `.` or `..`, which URL parsing removes from a path,
while a query value survives as written. `URLSearchParams` decodes it once; the
page checks it against the citation grammar, builds the canonical handle from
code, version and citation with the handle encoding rule, and passes the handle
to the API as one segment with `encodeURIComponent`. Links are built the same
way from returned data: code and version from the part of a returned `handle`
before `#` (the grammar limits that part to `fw:<code>:<version>`, so it needs
no decoding), and the citation from the returned `citation` field. A returned
handle is never decoded or re-encoded, with one exception: the lineage of a
control is a handle without a `citation` field. The page decodes the part after
`#` once, builds the handle again by the encoding rule and links to that control
only when the result equals the served handle; otherwise it shows the handle as
text. Lineage of a version links to the version. A mapping end without a
`handle` (unresolved) is shown and not linked. `invalid_handle` and `not_found`
render the fixed 404. For a signed-out visit, `next` is the first of these that
passes the `next` rules of [web API](web-api.md#google-login) unchanged: the
control page with its `citation` (as the reader keeps `release`), its version
page, `/frameworks`. A citation or a code the rules refuse (a backslash, a path
over the length limit) therefore falls back one step at a time, and
`/frameworks` always passes.

## What each page shows

**`/frameworks`.** Every edition of the release, by publisher and framework
([edition list](web-frameworks-navigation.md#edition-list)): name, version,
release date, the access label, the account line and the counts the response
carries (`controls`; `edges_resolved` and `edges_unresolved` when not zero under
the row's details, with labelled lineage links). Readable versions add their
`sources` there (text source and completeness, under "Nguồn" / "Sources").
Totals come from `totals`. A link opens `/frameworks/search`.

**Version page.** The version head from the read's `version` object (name,
publisher, code, version, access label, account line, lineage), then a link to
search in this edition and the whole
[contents](web-frameworks-navigation.md#contents) as citations and our titles,
each a link to its control. For a version the account cannot read, one neutral
sentence says where access comes from: "Quyền đọc được cấp theo địa chỉ email đã
xác minh của tài khoản." / "Access is granted to the verified email of an
account.", with a link to `/account`, where the reader sees which email that is.
It offers no contact, request or purchase flow. The gaps the response returns
for the version follow (the server returns public gaps to everyone and text gaps
only to accounts that can read the version; the page shows what it gets and
filters nothing), with their fixed kind labels and details as served; "Xem thêm"
/ "Show more" continues with `next_cursor` and the same `versions` selector, and
`cursor_expired` or `release_expired` reloads the gaps from the start with one
fixed line. After `cursor_expired` the rows clear first, because access changed.
After `release_expired` they stay until the reload returns data, and a failed
reload leaves them with "Xem thêm" to retry. A reload answered `invalid_request`
means the version left the active release, so it gives the fixed 404. With no
gap and no error the section and its heading are absent.

**Control page.** The head first: the edition name and version as a link to its
version page, path (ancestor citations as links), citation, our title, kind,
status, lineage, access label. Then the units in the order they arrive, then the
[previous and next](web-frameworks-navigation.md#previous-and-next) controls:

- **Readable control**: the publisher's title (`title_original`), the body,
  notes and tables, as the words of the source, verbatim, never shortened or
  reworded, laid out by [framework text](web-frameworks-text.md). When a unit
  carries `text_source`, one line before the text says the words come from
  character recognition.
- **Reduced control** (`text_withheld: true`): one fixed line, "Nội dung của nhà
  xuất bản cần được cấp quyền mới đọc được. Tài khoản này chưa được cấp quyền."
  / "The publisher's text needs access to read. This account does not have it.",
  followed by the sentence and the account link of the version page. When access
  [could not be checked](web-frameworks-states.md#withheld-text) the notice says
  that instead. No length, no paragraph count, no placeholder blocks, no preview
  and no other hint of the text.
- **Title**: our title when present; when absent, the citation and kind alone.
  Never `title_original` in its place, never text from another field.
- **Mappings**: the read's mapping units are the one source of edges on this
  page; the mappings route is not called. One row per edge, in the order `from`,
  relation label, `to`, source name, then `evidence` only when the unit carries
  it, verbatim. A control end shows framework code, version, citation and our
  title, the code and version from its handle; an unresolved end shows its
  business key and no title. The end that is this page's control is plain text
  with the "this control" marker, so an incoming edge reads in its real
  direction; the other end, when resolved, links to its page. A law end shows
  the "Legal provision" label and `key#anchor`, linked to the law reader at that
  anchor with the edge's `release`; an end the reader cannot open shows the same
  text without a link. Evidence split across units, also across "Show more",
  joins into the one row. An edge without evidence shows nothing in its place,
  so withheld and absent evidence render the same.
- **Outline**: the child controls as citations and our titles.

"Xem tiếp" / "Show more" appears only when the item carries `next`, and calls
the same route with it. `invalid_next` or `release_expired` reloads the page
from the start with one fixed line: after `invalid_next` the units clear first,
because access may have changed; after `release_expired` they stay until the
reload returns data. Any other item `error` (`unit_too_large`, `invalid_item`,
`text_unavailable`, an unknown one) shows the error's fixed message where the
units stop, and no button.

**Search.** The query form, an
[edition filter](web-frameworks-navigation.md#search-filter), and the hits. A
hit shows citation, kind, our title (or citation and kind alone), the name and
the version from the response's `frameworks` entry for the hit's version, the
access label when reduced, the mapping count when not zero, the character
recognition label when the hit carries `text_source`, and a snippet only when
the hit carries one, verbatim in Noto Serif. A lookup hit is labelled "Khớp mã
mục" / "Item number match". The page shows no `score`: a fused score has no
scale a reader can use, and the order already says it. An abstention is worded
from its `reason` ([states](web-frameworks-states.md#search)). "Xem thêm" /
"Show more" continues with `next_cursor`; `cursor_expired` or `release_expired`
restarts the search with one fixed line, and the rows clear or stay as they do
for gaps. A restart answered `invalid_request` keeps the rows, shows the error
and removes "Xem thêm". A hit links to its control page.

## Look

The pages wear the family identity of [web visual](web-visual.md) and follow the
reader's layout.

- **Heads.** The version and control pages open with the reader's identity band
  on `mist`: a breadcrumb, the heading, then one muted meta line. The identifier
  (`code version`, or the citation) in Roboto Mono is the first line inside the
  `h1`, so a heading list names the control once; the `h1` has no `aria-label`.
  The heading is our title, or the version's name, in Plus Jakarta Sans 700; a
  control without our title shows its citation and kind as the heading instead.
  The meta line joins kind, status, the access label and the account line with "
  · " and never starts or ends with a separator.
- **Access label.** Plain muted text with an icon: a closed lock for "Cần cấp
  quyền", an open lock for "Đọc tự do". It is not a stamp: stamps keep their
  shape for validity alone.
- **Reduced statement.** A `mist` notice with the closed lock icon and `ink`
  text, where the publisher's text would start.
- **Lists.** Versions, outline entries, hits, mappings and gaps are rows with
  hairline separators: the identifier in Roboto Mono, then our title (or the
  name) on its own line, both inside one link, then a muted meta line (counts,
  kind, source). A mapping row puts its relation label on its own muted line
  between the two ends. Sections have Plus Jakarta Sans headings: "Mục lục" /
  "Contents", "Liên kết" / "Mappings", "Giới hạn dữ liệu" / "Data limits".
- **Faces.** The publisher's title, body, notes, tables, snippets and evidence
  are the words of the source, in Noto Serif, with
  [literal and table blocks](web-frameworks-text.md#blocks) in Roboto Mono;
  everything ours is in Plus Jakarta Sans.
- **Landmarks and width.** The layout owns the one `main` and the page padding;
  a page root is a `div` and adds neither.
- **Targets.** Every link and button is at least 44 px tall, ancestors and
  outline rows included, as [web visual](web-visual.md#links-and-buttons) says.
  An inline link gets no height from `min-height`, so these links are
  `inline-flex` or `flex`.

## Access, caching and the flag

- Every page needs a session: a signed-out visit gets the 302 to `/login?next=`
  of [web](web.md), with `next` built as "URLs and handles" says. Pages answer
  `Cache-Control: no-store` and `X-Robots-Tag: noindex`, take no Nitro route
  cache and no SWR, and are in no sitemap.
- The pages call only the `/api/v1/frameworks` routes, with the session the
  reader uses; responses are never stored in the browser or shared state beyond
  the page, with one exception, the
  [outline of the open edition](web-frameworks-navigation.md#contents), which
  holds only public fields. What the search page remembers for the way back is
  [the request, not the response](web-frameworks-navigation.md#back-to-results).
- The search page remembers the account a search was sent for. It compares it
  with the tab's session before each request of that search and when each answer
  arrives, and it takes an `account_changed` answer the same way. On a
  difference it sends nothing more, removes the rows, reloads and
  [says why](web-frameworks-states.md#errors), so the server decides again and
  nothing from the earlier account stays on screen. It does not watch the
  session between requests.
- A version or control page makes no such comparison. A continuation under
  another access set answers `invalid_next`, which clears the text before the
  page loads again. Signing in always loads a new page.
- The server renders the first read of a page once, and hydration reuses it
  without a second request. That data leaves memory with the page.
- With `SERVER_FRAMEWORKS` off every route answers 404, so every page renders
  the fixed 404. The law search asks `GET /api/v1/frameworks` before its first
  paint: in the server render with the reader's session, reused at hydration, or
  in the browser on a client navigation. It shows the corpus control only for a
  200 response within 100 ms in the server render, because the server renders at
  most four pages at a time and a stalled database must not hold them, and
  within 300 ms in the browser, one round trip on a phone network. Any other
  answer, a failure or a late answer means no control, no empty row and no
  error, and a late answer is never inserted. Nothing is stored beyond the page,
  because the answer depends on the account when the flag is `entitled`. If the
  page detects an account change while open, it hides the control and asks again
  under the browser limit. The header has no frameworks link until the flag is
  on in production.

## Tests

Fixtures use invented frameworks only: `fw-alpha` `2.1` (`licensed`) and
`fw-beta` `1.0` (`free`), with synthetic text. Tests cover: each page for a
reduced, a mixed and a full access set; that a reduced control's HTML and
payload hold no `title_original`, body, note, table or snippet field and show
the fixed line; that a missing title shows citation and kind only; that an edge
without evidence renders identically whether evidence was withheld or absent;
citations with spaces, parentheses, `/`, `#`, `%`, `\`, and the citations `.`
and `..`, round-tripped through links and the `next` of a signed-out visit, with
each step of the `next` fallback (a backslash citation, an over-long code); the
302, `no-store` and `noindex` headers; the fixed 404 when the API answers 404;
`access_unavailable`; continuations and their expiry errors; and the responsive
sweep at 320, 390 and 1366 in both themes. Each part note lists its own.
