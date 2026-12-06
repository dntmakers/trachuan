# Admin portal: interface

The [admin boundary](admin-portal.md) owns identity, listener, ingress and
rollout. This note owns the Vietnamese-only Go HTML interface in
`apps/server/internal/adminportal/`: `routes.go`, `forms.go`, `form_state.go`,
`assets.go`, `templates/` and authored `static/admin.css`. Use escaped
`html/template`, plain forms, no scripts, language route or language cookie. The
operator-only portal uses system sans and monospace stacks, exempt from the
public site's self-hosted font rule so its only static file is `admin.css`.

## Routes and inputs

| Method and path          | Input                                                   | Success                                                                                            |
| ------------------------ | ------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| `GET /`                  | None                                                    | 303 to `/allowlist`                                                                                |
| `GET /allowlist`         | Optional `after`, `notice`                              | Allow form and live list                                                                           |
| `POST /allowlist/allow`  | `email`, `scope`, `form_token`, optional `confirm_all`  | 303 to `/allowlist?notice=allowed` after commit; `*` without confirmation returns its confirm page |
| `GET /allowlist/revoke`  | Required `id`, optional `after`                         | Revoke confirmation                                                                                |
| `POST /allowlist/revoke` | `id`, `form_token`, optional `after`                    | 303 to `/allowlist?notice=revoked`, keeping `after`                                                |
| `GET /allowlist/history` | Optional `before`, `action`, `reason`, `scope`, `entry` | Audit history                                                                                      |
| `GET /static/admin.css`  | None                                                    | Compiled stylesheet after Host/headers, before JWT, holds and admission                            |

IDs and cursors are positive signed 64-bit integers. Parse each route's exact
field set, rejecting unknown or repeated query/form fields with 400, except
`notice`: show it only for one `allowed|revoked` value and ignore empty, unknown
or repeated values without showing a notice. Never echo an invalid notice.
History `action` is `allow|revoke`, `reason` is `operator|restore`, `scope` is
`*` or a valid code. History `entry` accepts a positive row ID with one optional
leading `#`, stripped before parsing; generated links always use digits. Omitted
or empty filters mean all; other invalid values are 400 with field-specific
filter copy. The entry input is text with visible helper “Ví dụ: #42”, not type
number. Never put an email, actor subject or free text in a URL.

Only POST mutates. Require exactly one `Origin` equal to the configured
`https://admin.trachuan.vn`, `application/x-www-form-urlencoded`, and no POST
query string. Reject missing Origin, repeated fields and URL-supplied body
values. Allow `confirm_all=yes` only for scope `*` and a token whose stored
stage is `confirm`; reject it with 400 on an initial allow token. Parse email
with `accountemail.Parse` and scope with `store.ParseFrameworkScope`; cap portal
scope at 64 bytes. While `SERVER_ADMIN_ALLOW_ANY_EMAIL=false`, email is
read-only and Go accepts only the configured canonical owner email. Any
invalid/different submitted recipient in that mode returns the recipient-locked
400, resets email to the owner and issues a fresh token. Never retain a tampered
read-only value. The input never looks up an account or asserts that one exists.

Use 50 rows and fetch 51 to detect continuation. Live paging uses strict
`(email, scope) > (anchor.email, anchor.scope)`, resolving `after` by immutable
ID even when revoked. No live duplicate pair exists; a re-allowed equal pair
does not reappear after its old anchor. Unknown anchors are 400. History uses
`id DESC`, `id < before` and keeps active filters in links. A positive history
cursor need not name an existing event. Each page reads current state; a first
page refresh reveals changes behind the anchor.

## Form tokens

Allocate one token per rendered mutation form. List has only the allow POST
form; each row's revoke action is a GET link/form to its confirmation, with no
token. History filters are GET and use no token. Each confirmation has one POST
form. Use 32 random bytes, encoded base64url, stored in memory with bound
`(iss, configured application aud, sub, canonical operator email, route, target id)`.
Initial allow has no target ID; revoke uses the exact row ID. Handler-owned
state keyed by the token digest stores canonical recipient/scope, validated
`after` and confirmation purpose. It has the same five-minute/512-entry limits;
consume/remove it with token authority and reject any changed hidden field. Bind
to verified identity, never the JWT digest, so reissued assertions work.

Each token lives five minutes from creation, independent of the issuing
assertion's expiry; POST must independently pass its current JWT check. Use
`adminform.StageForm` for allow/revoke, distinguished by route/target, and
`adminform.StageConfirm` only for the all-scope confirmation. Only that stage
can submit `confirm_all`; hidden stage fields confer no authority. Cap the set
at 512 entries. On insertion evict expired entries first, then the oldest; a
victim's open form fails with 403 and can be reloaded. Consume atomically before
store access or confirmation rendering. A replay, expired or mismatched token
fails with 403 and never retries a mutation. Posting `scope=*` without
`confirm_all=yes` validates, consumes the token, then checks whether live
`(email, *)` already exists; duplicate returns 409 before confirmation.
Otherwise write nothing and return 200 with a fresh confirm token and checkbox.
The final insert still uses live uniqueness to arbitrate races. Validation and
duplicate responses render a fresh token only after authentication remains
valid. Process restart invalidates every open form.

## Shell and visual rules

The [visual companion](admin-portal-visual.md) owns the header, footer, session
check wording, authored embedded stylesheet, exact system stacks and element
pairs. Reuse `adminform` for token authority; `form_state.go` owns the bounded
recipient/scope/after payload attached to each issued token.

## Pages

At 1280 px, header content is at most 1248 px wide; main is 960 px with
`40px 24px 64px` padding and 24 px gaps. Page title is 30 px. At 390 px, header
wraps into brand, navigation/sign-out, then operator identity; main padding is
`24px 16px 48px` and title 24 px. No language control. Fields stack, inputs stay
16 px and primary buttons take full width. Long emails, scopes and actors wrap
without truncation or horizontal page scrolling.

### Allowlist

Heading “Danh sách cho phép”, intro from the copy table below, and a mode pill:
“Chế độ: chỉ email quản trị” while `SERVER_ADMIN_ALLOW_ANY_EMAIL=false`,
otherwise “Chế độ: thêm email khác”. First card has a two-column `1.3fr 1fr`
allow form with 16 px gap, helper text and left-aligned submit. Email is
required, `type=email`, `maxlength=254`, `autocomplete=off`, `spellcheck=false`.
Scope is required text, `maxlength=64`, `autocapitalize=none`,
`autocomplete=off`, `spellcheck=false`, pattern
`\*|[a-z][a-z0-9]*(-[a-z0-9]+)*`. Include hidden `form_token`.

Second card is “Email và phạm vi đang mở” with “Đang hiện {n} dòng trên trang
này.” Its five columns are Email, “Phạm vi”, “Thời điểm cấp (UTC)”, “Người cấp”,
“Thao tác”. Scope `*` reads “Tất cả khung có bản quyền (\*)”. Grant time is
`YYYY-MM-DD HH:MM UTC` in `<time>` with a machine-readable timestamp. Show
`granted_by` and `#<id>` linking to `/allowlist/history?entry=<id>`. “Thu hồi…”
opens the confirm GET with `id` and current `after`. At 390 px each row becomes
a block: email/scope, labelled grant time/actor/ID, then full-width revoke
control. Keep table semantics and accessible column labels while visually hiding
the header. Footer has “Về trang đầu” when `after` is set and “Trang tiếp” only
when row 51 exists. An empty later page redirects to the last non-empty page
using the [store fallback](frameworks-access.md#portal-store); only an empty
first page displays the global empty-list copy.

### Confirm all scopes

At 1280 px use a centered 560 px card, 28 px padding and 22 px radius. At 390 px
use full width, `20px 16px` padding, stacked summary and 44 px checkbox row.
Show canonical email and scope as read-only summary; scope `*` uses the same
“Tất cả khung có bản quyền (\*)” pill as the list. The all-scopes warning below
sits in a bordered warning panel, visually distinct from helper text. Add a
required `confirm_all=yes` checkbox and hidden `email`, `scope`, `form_token`.
Primary submit is “Xác nhận cho phép tất cả”. Cancel is “Hủy, quay lại danh
sách”, beside submit on desktop and below it on mobile.

### Confirm revoke

Use the same card width with `--color-danger-line` card border. The danger
button follows the
[exact pair and hover rule](admin-portal-visual.md#element-pairs) at all widths;
it becomes full-width on mobile. Read-only fields: “Mã dòng” `#<id>`, Email,
“Phạm vi”, “Thời điểm cấp (UTC)”, “Người cấp”. Always show the overlap rule
below. Query other live rows for that canonical email, excluding this ID; when
present, list up to 50 scopes with the overlap-detail text. A 51st adds “Còn
phạm vi khác đang mở.” so truncation is explicit. This never looks up account
state. Confirm GET resolves optional `after` via the anchor query, including
revoked anchors; unknown/malformed anchors are 400 before any token. Bind it in
server-side revoke payload and require the identical value on POST, before store
mutation. Hidden `id`, `form_token`, optional bound `after`; submit “Thu hồi
quyền đọc”. Cancel “Hủy, quay lại danh sách” keeps `after`. Missing or revoked
ID at GET or POST returns the 409 state, never silently selects a replacement
row. Repeat the expected-ID check in the atomic SQL statement.

### History

Heading “Lịch sử thay đổi” and the history intro below. At 1280 px main is 1040
px wide. Filter card has two selects, two text inputs and “Lọc lịch sử” on five
tracks; stack on mobile. Labels: “Thao tác”, “Lý do thu hồi”, “Phạm vi”, “Mã
dòng”. All-action and all-reason choices read “Tất cả thao tác” and “Tất cả lý
do”. Active filters show “Đang lọc theo: …” and “Bỏ bộ lọc”.

Eight columns: “Mã sự kiện”, “Thời điểm (UTC)”, “Thao tác”, Email, “Phạm vi”,
“Mã dòng”, “Người thực hiện”, “Lý do thu hồi”. Time is
`YYYY-MM-DD HH:MM:SS UTC`. Worded action pills are “Cho phép”, “Thu hồi”, or
“Thu hồi khi khôi phục” for restore revokes. Revoke reason is “Thu hồi thủ công”
or “Khôi phục sao lưu”; allow rows show “Không áp dụng”. Filter help says “Lý do
thu hồi chỉ áp dụng cho các lần thu hồi.” Entry ID links to its `entry` filter.
At 390 px each event is a block: action/scope/event ID; email; time/entry;
actor/reason. “Xem 50 mục cũ hơn” keeps filters; “Về mục mới nhất” clears
`before` when set.

## Copy

Use these Vietnamese strings verbatim; braces denote escaped values, never raw
HTML. Technical identifiers remain in code and schema only.

| Element                         | Text                                                                                                                                                             |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Allowlist intro                 | Quyền đọc khung kiểm soát có bản quyền được cấp theo địa chỉ email đã xác minh của tài khoản.                                                                    |
| Allow heading                   | Cho phép đọc khung kiểm soát                                                                                                                                     |
| Owner-only subtitle             | Trong khi chờ rà soát điều khoản bản quyền, chỉ địa chỉ email quản trị bên dưới được phép thêm.                                                                  |
| Open subtitle                   | Nhập email và mã khung kiểm soát để mở toàn văn của nhà xuất bản cho tài khoản đã xác minh email đó.                                                             |
| Scope label                     | Phạm vi khung kiểm soát                                                                                                                                          |
| Scope help                      | Nhập một mã khung viết thường (ví dụ: pci-dss, tcvn-11930) hoặc \* cho tất cả khung kiểm soát có bản quyền.                                                      |
| Allow submit                    | Cho phép đọc                                                                                                                                                     |
| Allowed notice                  | Đã thêm quyền đọc vào danh sách cho phép.                                                                                                                        |
| Revoked notice                  | Đã thu hồi quyền đọc đã chọn.                                                                                                                                    |
| All-scopes heading              | Xác nhận cho phép tất cả khung kiểm soát                                                                                                                         |
| All-scopes warning              | Phạm vi \* mở toàn văn của mọi khung kiểm soát có bản quyền trong bản phát hành hiện tại và các bản phát hành sau cho địa chỉ email này.                         |
| All-scopes checkbox             | Tôi xác nhận cho phép địa chỉ email này đọc tất cả khung kiểm soát có bản quyền (\*)                                                                             |
| Revoke heading                  | Xác nhận thu hồi quyền đọc                                                                                                                                       |
| Overlap rule                    | Thu hồi dòng này chỉ gỡ đúng phạm vi ở trên. Nếu email này còn một dòng khác đang mở (như \* hoặc một mã khung riêng), tài khoản vẫn đọc được theo dòng còn lại. |
| Overlap detail                  | Các phạm vi khác đang mở của email này: {scopes}.                                                                                                                |
| History intro                   | Mọi lần cho phép và thu hồi, bao gồm thu hồi tự động sau khi khôi phục bản sao lưu.                                                                              |
| Uncertain result, both confirms | Nếu kết nối bị ngắt trước khi trang tải xong, bạn hãy mở lại Danh sách cho phép và Lịch sử thay đổi để kiểm tra trước khi gửi lại.                               |

## States

| State                                   | Response and exact copy                                                                                                                                                                                                                                                                                                                                        |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Empty live list                         | 200 on the first page only: “Chưa có email nào trong danh sách cho phép. Bạn có thể dùng biểu mẫu ở trên để thêm quyền đọc đầu tiên.”                                                                                                                                                                                                                          |
| Empty later page                        | 303 to the anchor before the final 50 live rows, or first page if 50 or fewer remain; preserve a valid notice. No global empty-list copy on the abandoned later page.                                                                                                                                                                                          |
| Empty after restore                     | If no live row exists and newest event has reason `restore`, add warning linked to `/allowlist/history?reason=restore`: “Quá trình khôi phục cơ sở dữ liệu đã thu hồi mọi quyền đọc trước đó. Bạn hãy kiểm tra Lịch sử thay đổi để cấp lại các phạm vi cần thiết.”                                                                                             |
| Empty history                           | 200: “Chưa có bản ghi lịch sử nào.” With filters: “Không có mục lịch sử nào khớp bộ lọc đang chọn.” and “Bỏ bộ lọc”.                                                                                                                                                                                                                                           |
| Loading                                 | Browser navigation indicator only, no skeleton. Single-use token prevents another commit on double submit.                                                                                                                                                                                                                                                     |
| Invalid email                           | 400 when recipient editing is enabled: “Địa chỉ email không hợp lệ. Bạn kiểm tra lại định dạng email.”                                                                                                                                                                                                                                                         |
| Recipient locked                        | 400: “Trong khi chờ rà soát điều khoản bản quyền, chỉ email quản trị được cấu hình mới được thêm. Mình đã đặt lại trường email về địa chỉ đó.” Reset email to the configured owner, retain scope and render a fresh token.                                                                                                                                     |
| Invalid confirmation stage              | 400, no write: “Biểu mẫu xác nhận không hợp lệ. Bạn mở lại danh sách cho phép nhé.” Link to `/allowlist`; render a fresh initial form without confirmation authority.                                                                                                                                                                                          |
| Invalid scope                           | 400: “Mã khung chỉ gồm chữ thường a-z, chữ số 0-9 và dấu gạch ngang đơn ở giữa, hoặc ký tự \*.”                                                                                                                                                                                                                                                                |
| Invalid history filter                  | 400: “Bộ lọc lịch sử không hợp lệ. Bạn hãy kiểm tra thao tác, lý do thu hồi, phạm vi và mã dòng.” Link “Bỏ bộ lọc” to clean history and link the banner to each invalid field. Field errors: action “Chọn thao tác hợp lệ.”, reason “Chọn lý do thu hồi hợp lệ.”, scope “Nhập mã phạm vi hợp lệ hoặc \*.”, entry “Nhập mã dòng là số nguyên dương, ví dụ #42.” |
| Malformed request                       | 400 in the authenticated shell for unknown, repeated or missing fields: “Yêu cầu không hợp lệ. Bạn mở lại danh sách cho phép nhé.” Link “Về danh sách cho phép” to `/allowlist`; no form or token on this page.                                                                                                                                                |
| Duplicate allow                         | 409: “Email này đã có quyền đọc cho phạm vi đó trong danh sách đang mở.”                                                                                                                                                                                                                                                                                       |
| Bad cursor                              | 400 in the authenticated shell: “Liên kết phân trang không hợp lệ. Bạn mở lại từ đầu danh sách nhé.” Link “Về trang đầu” to the same list without a cursor; history keeps valid filters.                                                                                                                                                                       |
| Unavailable                             | Fixed 503: “Trang quản trị đang gián đoạn. Bạn thử tải lại sau ít giây nhé.” with “Thử lại”.                                                                                                                                                                                                                                                                   |
| Spent, expired or mismatched form token | Fixed 403: “Biểu mẫu này đã hết hạn, đã được gửi hoặc không còn hiệu lực. Mình chưa ghi thay đổi mới nào. Bạn mở lại trang để lấy biểu mẫu mới nhé.” with “Tải lại trang”. This says nothing about whether a prior submission committed.                                                                                                                       |
| Invalid Access assertion                | Fixed 403: “Phiên đăng nhập quản trị đã hết hạn hoặc không hợp lệ. Bạn đăng nhập lại để tiếp tục nhé.” with a plain `/allowlist` link. Expired GET at the edge redirects to sign-in.                                                                                                                                                                           |
| Stale revoke                            | 409 heading “Dữ liệu đã thay đổi trước khi thao tác hoàn tất”; body “Dòng #{id} không còn trong danh sách đang mở. Quyền này có thể đã được thu hồi ở một tab khác, bằng lệnh trên máy chủ, hoặc khi khôi phục bản sao lưu. Mình chưa ghi thêm thay đổi nào.” Links “Tải lại danh sách cho phép” and “Xem dòng #{id} trong lịch sử”.                           |
| Unknown route                           | Fixed 404: “Không tìm thấy trang quản trị này.” Link “Về danh sách cho phép” to `/allowlist`.                                                                                                                                                                                                                                                                  |
| Unsupported method                      | Fixed 405: “Trang này không hỗ trợ cách gửi yêu cầu vừa dùng.” Same fixed GET link; set `Allow` for the route's supported methods.                                                                                                                                                                                                                             |
| Oversized body                          | Fixed 413: “Biểu mẫu gửi lên quá lớn. Bạn hãy mở lại trang và thử lại.” Link “Mở lại danh sách cho phép” to `/allowlist`.                                                                                                                                                                                                                                      |
| Wrong media type                        | Fixed 415: “Biểu mẫu được gửi sai định dạng. Bạn hãy mở lại trang rồi gửi lại.” Link “Mở lại danh sách cho phép” to `/allowlist`.                                                                                                                                                                                                                              |

Validation retains typed values on authenticated 400/409 pages except the
recipient-locked state, which always restores the owner email. Top error banner
uses `role="alert"`, `tabindex="-1"`, one `autofocus`, and links to invalid
fields. Error reload focuses that banner without scripts. The input alone gets
`aria-invalid="true"` and `aria-describedby="<error-id> <help-id>"`; preserve
its helper alongside field-specific error text. Success notices use
`role=status`. Unknown route is 404; unsupported method 405; oversized body 413;
wrong media type 415. These fixed pages have no portal chrome, identity, counts
or tokens, and still set `lang=vi`, UTF-8 and the viewport meta. Origin/token
rejection is 403; store, holds, verification and admission failures are 503. All
403/503 pages are minimal: no portal chrome, email, counts or token, even with
otherwise valid authentication. Reload links are fixed local GET paths, never an
echoed submitted destination.

## Accessibility and acceptance

DOM/keyboard order: skip link, brand, two navigation links, sign out, main
(`tabindex=-1`), email, scope, submit, each row's history link and revoke, then
paging. No positive tabindex. `html lang=vi`; every field has a visible
`label for`. Scope help uses `aria-describedby`. Revoke accessible names combine
“Thu hồi quyền đọc”, scope and recipient, generated only in authenticated HTML.
Focus uses `outline: 3px solid var(--color-ring); outline-offset: 2px`. Links
are underlined; worded pills never rely on colour alone. Targets are at least 44
px, inputs at least 16 px. Stacked tables explicitly set `role="table"`,
`role="rowgroup"`, `role="row"`, `role="columnheader"` and `role="cell"` on the
corresponding elements; retain caption/header IDs and each cell's `headers`
relation. Keep thead visually hidden, never display-none. Inline mobile prefixes
use `aria-hidden="true"`; actual values remain exposed, avoiding double labels.

Add Go handler/template tests and browser specs for 1280/390 px, light/dark,
keyboard focus, Vietnamese diacritics, long values, every state and token
expiry/reissue/eviction. Test actual same-origin POST Origin and 303 behavior,
star confirmation with no first-submit write or initial-token bypass, recipient
lock reset/copy and mode pill, overlap, stale revoke and empty-later-page
redirects. Test ignored notices, paging/filter retention and stylesheet
availability with invalid JWT, holds and full admission, while wrong Host still
fails. Prove no scripts or portal data on 403/503. Test expired Access POST and
logout in deployed acceptance. CSS value and element-pair proofs are owned by
the [visual companion](admin-portal-visual.md#element-pairs). Cover
404/405/413/415 copy, `#` entry parsing, revoke `after` tampering, early
duplicate wildcard, error-banner focus, preserved input help and explicit
stacked-table roles.

## Never show

- “entitlement” in UI text, titles, labels, errors or URL paths.
- Either table's `note`, licensed source/text/titles/tables/snippets/OCR output,
  corpus counts or evaluation floors.
- Whether a recipient has an account, verified email, sign-in, MFA, block or
  deletion request.
- JWTs, cookies, keys, DB URLs, Vault names, SQL errors, stack traces or host
  paths.
- Emails, actor subjects or free text in URLs; any portal data/chrome on
  403/503.
- Exclamation marks, superlatives, emoji, em dashes, link arrows, uppercase
  stamps, external assets or links from the public site.
