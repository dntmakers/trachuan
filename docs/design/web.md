# Website

Decision: [ADR 0007](../adr/0007-nuxt-frontend.md). Routes are English with a
country segment; content defaults to Vietnamese with optional English. Legal
text is never translated.

## Public, no account

| Route                             | Content                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| --------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/`                               | Purpose, one [public search sample](web-home-sample.md) with a dated stored fallback, coverage facts from `GET /api/v1/public/status`, Google sign-in, connect link                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/vn/topics`, `/vn/topics/{code}` | Subject tree from `GET /api/v1/public/taxonomy`: served nodes in sibling order with name, description and counts; a node page with its path, children and main documents; no provision text                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/vn/documents/{key}/summary`     | Document summary for everyone, with no session: identity, status, structural outline and approved chapter and article titles, and a link to read the full text ([public document summaries](web-public-documents.md))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `/connect`                        | Setup for Claude.ai, ChatGPT, Claude Code, Cursor; no secrets                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/sources`                        | Sources, current release, known gaps (from `GET /api/v1/public/status`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/privacy`                        | Privacy policy: operator Tra Chuẩn and `support@trachuan.vn`; data from Google (scopes `openid email`: account identifier and email, stored as they were at sign-up and never refreshed; the verified flag is checked, not stored) and its only uses; data for password accounts; what is stored per account and what is not (no IP address or user agent; IP used in memory for rate limits only; questions held only in in-memory caches, responses 1 hour and query vectors 24 hours, never on disk or in logs); logs 30 days; processors (OCI in Singapore for hosting, database, backups and mail; Google for sign-in; Cloudflare provides DNS, public site traffic does not pass through Cloudflare, and only the operator's admin page goes through Cloudflare, which processes the operator's sign-in and the list of accounts allowed to read licensed frameworks); first-party cookies only; deletion after 7 days, backups in OCI Object Storage encrypted at rest by Oracle and kept up to 30 days; error reports; security; Google API Services User Data Policy compliance; notice before any new use of Google data |
| `/terms`                          | Terms: the service; evidence, not legal advice; no warranty of completeness or currency (gaps on `/sources`); acceptable use and limits; suspension; account deletion; changes; contact `support@trachuan.vn`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/llms.txt`                       | Agent guidance                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `/login?next=`                    | Google button, email and password form, links to `/signup` and `/reset`; `factor_required` goes to `/login/factor`; error codes from the URL or the API; `reason=reauth`, the only accepted reason, shows one fixed line above the form                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/login/factor`                   | One field for a TOTP code with a switch to a recovery code; `GET /api/v1/auth/factor` supplies `csrf` and `next`; success goes to `next`; a missing or expired pending cookie returns to `/login`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `/signup`, `/reset`               | Email form; the answer is always the same "check your mail" text, also while sign-up is closed by the allowlist, so the page never reveals it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/link`                           | Reads the token from the fragment and removes it with `history.replaceState` before any request; `POST /api/v1/auth/link` gives the purpose: `registration` and `add_password` show a set-password form, `reset` a new-password form; an expired or used link shows one fixed message; an `add_password` link opened without a live session, or one that needs reauth, shows a fixed message to sign in and open the link from the mail again, and the token is never kept; the form shows the link email in a read-only username field for password managers; after saving, `registration` and `add_password` go to `/account` and `reset` goes to `/login` with a saved notice; under the form, `add_password` links back to `/account`, the others to `/login`                                                                                                                                                                                                                                                                                                                                                                  |

Public pages are rendered from release data at build or cached by Nitro route
rules with a 10-minute window; they make no per-visitor corpus query. Only Nitro
holds that copy. Browsers revalidate public responses by ETag only: every
response, 304 included, carries `Cache-Control: no-cache` and `Vary: Cookie` and
no `Last-Modified`, and Nitro ignores `If-Modified-Since` on these routes, so a
copy in one language never revalidates as the other. Error responses (the fixed
404 and the unavailable page) are never cached, carry no `ETag` and are never
answered with 304. Document summaries are the one exception to the 10-minute
window: they live 300 seconds in Nitro and never past the next Vietnam midnight
([public document summaries](web-public-documents.md)).

Nitro serves only known routes, matched exactly (case-sensitive, no trailing
slash): a known path with a trailing slash or repeated slashes is a 308 to the
canonical path without the query, and any other unknown path gets a fixed 404
page without a render: one prebuilt static HTML document, Vietnamese or English
by the language cookie, styled by a same-origin static stylesheet whose values
equal the tokens in both themes. A topic code the taxonomy API does not serve
renders the topic route, which then answers with the same 404 document, since
only the API knows the served codes. Admission covers every page request, not
only public ones (static assets excepted): 120 per minute per client address,
and at most 4 concurrent server renders of any page, error pages included, of
which document summaries take at most 2; a cache hit renders nothing, and a
rejection is a fixed plain-text 429 without a render.

## Signed in

| Route                 | Content                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/vn/search`          | Vietnamese query box; filters: nodes picked on the tree, applies-on date, issue-date bounds, type, issuer. Cards: citation, stamp, verbatim text, relation chips, nodes. The card marks runs of query words in its text, labelled as matched words and never as evidence: a run of two or more words, or a single number; letter case is ignored, and a query word typed without diacritics also matches its accented forms (`thue` marks `thuế`), while an accented query word matches only itself. Summary bar by validity and gaps. Outside-filter hits follow inside hits with a divider and the total count; paging continues through them |
| `/vn/documents/{key}` | Reader: table of contents, text scrolled to the anchor, header with validity, side rail with a timeline, relations, nodes, fetched files and hashes, and the release id                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/account`            | Email, sessions, personal tokens (create, name, revoke), authorized MCP clients (revoke), security (below), delete account                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |

The proposed [release changes page](release-changes-serving.md#mcp-and-web)
opens from `/sources`.

Under the applies-on control, the search form shows a separate issue-date range
with labels "Ban hành từ ngày" / "Issued from" and "Ban hành đến ngày" / "Issued
to". Leave either input blank to omit its bound. Reject invalid dates or a
reversed range inline; do not submit a search. A submitted change starts at the
first page, and paging sends the submitted bounds unchanged. These date inputs
stay in the form and POST body, not the URL. The existing
[filter order and outside count](retrieval.md#filter-contract) apply.

When the response has `restored_query`, show its value above the hits as plain
text with `Đã tìm theo` / `Searched for`, including on an abstention. Use the
same text to mark matching words on result cards. Keep what the user typed in
the form. Offer `Sửa câu tìm kiếm` / `Edit search` to put the restored text in
the input and focus it. Submission after editing starts a new first page.
Continue the current results with the original submitted query and cursor. Keep
both query forms in page memory and POST bodies.

The reader's technical panel shows [source files](mcp-read.md#source-files) with
the name linked only when the API supplied an allowed URL, role when not `main`,
size, fetch date when known, and the first 12 hex digits of the file hash with a
copy button for the full hash. `files_omitted` displays the number of additional
files not listed, even if no row fits. When no file is listed, retain the single
document source link if present. Keep the document fetch hash and release in
this panel.

Place the [timeline](mcp-read.md#timeline) in a collapsed "Dòng thời gian" /
"Timeline" panel at the top of the reader side rail, above relations; validity
stays in the reader header. When opened, load through the signed-in batch read
route pinned to the reader's release. Append pages through the item's `next` on
"Xem thêm" / "Show more"; do not reload the text or replace it on a timeline
error. Show subject issue and effective dates with their labels. For a relation,
show the kind label, the acting document number (key if the number is absent),
its separately labelled dates and the recorded target scope. Show "Cấp văn bản"
/ "Document-level" for a document target, the citation with an anchor link for
an exact provision target, and "Chưa xác định được điều khoản" / "Provision not
resolved" with the named path when known, without a link. Show "Không rõ ngày" /
"Date unknown" when the actor's issue date is absent. Link only in-release
actors to the reader at that release. Label the entries as recorded source
relations, not legal effect on a date. Give the panel a fixed empty or
unavailable state where appropriate, and on `release_expired` offer to reload
the reader rather than mix releases. Do not mount this panel on public
summaries.

A signed-out visit to a signed-in route redirects to `/login?next=` with `next`
set to the path plus only allowlisted query parameters: `release` on the reader,
`node` (a served node code, from a topic page link) on search, and `citation` on
a framework control page, which falls back to the version page and then
`/frameworks` when the rules refuse it ([framework pages](web-frameworks.md));
every other parameter is dropped, so a query or form state never reaches a URL
([web API](web-api.md#google-login) states the `next` rules).

Security on `/account`: a password is added through the mailed link or changed
with the current and new password. Two-step verification setup appears only when
the API offers it (enrollment answers 404 while off) and shows the QR code,
drawn by a bundled encoder, with the secret as text; confirm takes a code and
shows the recovery codes once as a numbered list, with copy and download in the
same numbered plain-text form, and closes only after the user confirms the codes
are saved; remove takes a code or a recovery code; recovery codes can be
replaced.

A 403 `reauth_required` on an account with a password asks for the password in
place, and `{factor: true}` also asks for a code; the action then retries. When
the account has no password, or the action cannot take the code that
`{factor: true}` asks for, the user signs in again. The page shows a notice
where the user acted, one sentence naming the action and a sign-in-again button,
and moves only when the button is pressed. The button stores `{action, at}` in
`sessionStorage` under one fixed key, with `action` one of `token`,
`password-link` and `authenticator`, and goes to
`/login?next=%2Faccount&reason=reauth`. `/account` reads and clears the key once
and resumes an action younger than 10 minutes: `token` opens the create dialog;
`password-link` and `authenticator` scroll to their row and focus its first
button. Resuming never sends a request; the user repeats the action. An unknown,
malformed or older value is dropped, and a storage error leaves the page working
without it.

The account pages above use the existing shell and Vietnamese copy with English
through the language toggle, add no third-party script, and answer
`Cache-Control: no-store`, as `/login` and `/account` do, and
`X-Robots-Tag: noindex`.

## Warnings

Provision-level warnings ([search results](mcp-results.md#warnings)) render as
one sentence each with the acting document as subject, never as a stamp:
Vietnamese `{number} {verb} {target}` with the verbs `bãi bỏ`, `thay thế`,
`ngưng hiệu lực` and `sửa đổi, bổ sung`, English `{number} {verb} {target}` with
repeals, replaces, suspends, amends or supplements. `{target}` is the warning's
`citation` for an exact warning; for an inexact one it is the act's `named` path
written the same way, article first, with the server's labels `Điều`, `Khoản`
and `Điểm` joined by ", " (`dieu-8/khoan-9` as `Điều 8, Khoản 9`,
`dieu-8/khoan-9/diem-a` as `Điều 8, Khoản 9, Điểm a`), followed by "(khoản hoặc
điểm này chưa có trong văn bản đã tải)" / "(this clause or point is not in the
loaded text)". Legal labels are not translated, so the English sentence uses the
same `{target}`. A `vbpl_reference` warning adds "(theo liên kết của VBPL)" /
"(per a VBPL link)". The number links to the acting provision in the reader when
it is in the release; `warnings_omitted` shows as "và {n} cảnh báo khác" / "and
{n} more warnings" linking to the reader. On search cards the warning lines sit
under the stamp and document-level relations stay chips; in the reader each
warning sits beside its target provision's label and the rail lists them under
"Cảnh báo" / "Warnings", grouped by target in document order.

## Routing

The website and the API share one origin, because the session cookie is
`__Host-session` and unsafe requests are checked against `SERVER_PUBLIC_URL`.
The edge sends `/api/`, `/mcp`, `/oauth/` and `/.well-known/oauth-` paths to the
Go server and every other path to Nuxt; `/healthz` and `/readyz` are not
exposed. In local development Nuxt runs on `http://localhost:3000` and its dev
proxy sends `/api/*` to the Go server, which runs with
`SERVER_PUBLIC_URL=http://localhost:3000`.

## Visual system

Colours, type, shape, stamps, the logo and contrast live in
[web visual system](web-visual.md); wording rules live in
[web voice](web-voice.md). Search engines, robots, sitemap, head tags and
structured data live in [discovery](discovery.md).

The product display name is "Tra Chuẩn" in both languages (header, page titles,
login, legal pages, the OAuth consent page, agent guidance), matching the Google
consent branding; code, routes, identifiers, the MCP server name and setup
commands keep `trachuan`. The CSP is a static header with `script-src 'self'`
(no `'unsafe-inline'`, no `'unsafe-eval'`) and the hydration payload
externalized into a same-origin script; per-request nonces are not used because
public HTML is cached for ten minutes and a cached page would replay an old
nonce. Self-hosted fonts; CSP with no third-party host.

Every page has the header (logo, Search, Topics, Connect AI assistants, Sources,
language, account or sign-in; a menu button under 768 px) and the footer (terms,
privacy, sources). Phase 2: dossiers, watch lists, exports.
