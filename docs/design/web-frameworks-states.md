# Framework pages: states

This note owns what the [framework pages](web-frameworks.md) show when there is
nothing, little, not yet or no longer something to show, and where focus goes.
The words of served errors are the existing messages of their codes.

One rule covers all of them: a page is never blank, an error never removes what
the reader already has unless access may have changed, and every error that can
pass has a button to try again.

## Search

| State                        | vi                                                                                         | en                                                                                          |
| ---------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------- |
| before the first search      | Nhập câu hỏi, hoặc mã khung rồi mã mục, ví dụ `{code} 1.1`.                                | Type a question, or a framework code and an item number, such as `{code} 1.1`.              |
| `no_hits`                    | Không tìm thấy mục nào.                                                                    | Nothing found.                                                                              |
| `no_hits`, second line       | Thử từ ngữ khác, hoặc tra theo mã khung và mã mục.                                         | Try other words, or a framework code and an item number.                                    |
| `low_confidence`, above hits | **Bằng chứng yếu.** Kết quả vẫn hiện, nhưng độ khớp thấp. Kiểm tra kỹ trước khi dẫn chiếu. | **Weak evidence.** Results are shown, but the match is weak. Check carefully before citing. |
| hits shown                   | Đang hiện {n} mục                                                                          | Showing {n} items; "Showing 1 item"                                                         |
| after "Xem thêm"             | Đã tải thêm {n} mục                                                                        | Loaded {n} more items                                                                       |

`{code}` is the code of the selected edition, or of the first edition of the
list; "1.1" shows the form and claims no such item. When the page can
[open an item by its number](web-frameworks-navigation.md#search-filter) the
hint is "Nhập câu hỏi, hoặc mã mục để mở thẳng, ví dụ `1.1`." / "Type a
question, or an item number to open it directly, such as `1.1`."; before the
outline has loaded, or without it, the first hint stays. With a filter,
`no_hits` names the filter ("Đang lọc theo: {filters}." / "Filtered by:
{filters}.") and offers "Bỏ bộ lọc" / "Clear filters", which searches again. The
weak-evidence words and look are those of the law search. `{n}` counts the rows
on the page and is never called a total.

## Loading

Search, "Xem tiếp", "Xem thêm", the outline and a page opened by a link show the
reader's spinner or skeleton with "Đang tải…" / "Loading…" in a `role="status"`
region. The button that started the load is disabled and keeps its place.

## Errors

- **First load.** The `h1` still names the page, from the checked URL: citation,
  or code and version. The error follows with "Thử lại" / "Retry".
- **"Xem tiếp" and "Xem thêm".** Everything read stays. The error stands where
  the new items would have come, and "Thử lại" sends the same continuation. A
  successful load removes the error.
- **`rate_limited`.** With `Retry-After`, the message adds the seconds as on the
  law search. The button stays usable.
- **Expired continuations** clear or keep the rows as
  [the pages note](web-frameworks.md#what-each-page-shows) says: clear when
  access may have changed, keep when only the release changed. If the reload
  then fails, "Thử lại" repeats the reload.
- **`unit_too_large`, `invalid_item`, `text_unavailable`** and any item error
  the page does not know have no button: trying again gives the same answer. The
  page shows what came before the error and its fixed message.
- Mappings, contents and gaps fail on their own and never hide the text.
- **`account_changed`** on the search page clears the rows and the kept request,
  then reloads the page. The reader must still learn why the page changed, so
  the reload carries one flag in `history.state`, and the new page shows the
  existing `account_changed` message once in its status region and removes the
  flag. The flag names no account and holds no query. A browser may keep
  `history.state` on disk
  ([MDN](https://developer.mozilla.org/en-US/docs/Web/API/History/pushState)),
  so nothing else goes there.

## Withheld text

The notice stands where the text would start:

1. the fixed line of the [control page](web-frameworks.md#what-each-page-shows);
2. "Quyền đọc được cấp theo địa chỉ email đã xác minh của tài khoản." / "Access
   is granted to the verified email of an account.";
3. a link to `/account`: "Xem email của tài khoản này" / "See this account's
   email".

It offers no request, contact or purchase, and names no way to get access.

When the response has `access_unavailable`, the account may in fact have access,
so the notice does not say that it lacks it. In place of lines 1 to 3 it shows
"Tạm thời chưa kiểm tra được quyền đọc nên chưa hiện nội dung của nhà xuất bản."
/ "Access could not be checked right now, so the publisher's text is not shown."
with "Thử lại". The meta line then leaves out "Bạn chưa được cấp quyền" / "You
do not have access" for licensed editions.

## Focus and announcements

- Submitting a search keeps focus in the form. The outcome is announced through
  one polite status region, which is in the page before the first search. Hits
  themselves are not in a live region.
- "Xem tiếp" and "Xem thêm" keep focus on the button. When it goes away because
  nothing is left, focus moves to the first item that was added.
- "Thử lại" and "Bỏ bộ lọc" move focus to the outcome: the first new item, or
  the message.
- Each select, field and `nav` on a page has its own name.

## Phone

At 320 and 390 px the form stacks: each field takes the full width with its
label above it. Nothing but a [wide block](web-frameworks-text.md#wide-blocks)
scrolls sideways. Every link and button is at least 44 px tall.

## Tests

Each row of the search table in both languages; a failed first load, a failed
"Xem tiếp" followed by a successful retry with the earlier text still there, and
a failed reload after each expiry; `text_unavailable` and an unknown item error
without a button or a second request; the account message after the reload,
once, and gone after another reload; `Retry-After`; withheld text with and
without `access_unavailable`; no withheld notice that depends on the length or
presence of text; focus after the last page, a retry and a cleared filter; the
status region's text after a search and after more rows; accessible names
without duplicates; one `main`; one `h1` in every state.
