# Framework pages: finding an edition and moving in it

This note owns how a reader finds an edition, searches it and keeps their place
in it on the [framework pages](web-frameworks.md). An edition can have hundreds
of controls, and a release can hold many editions of one publisher.

Everything here comes from fields every caller gets: registry names, citations,
kinds, our titles and the tree. No list, neighbour, title or filter marks which
text is withheld or says how much there is. The contents show no count per
section.

Proposed; the owner approves showing the registry's release date of a licensed
edition, and the
[outline route](frameworks-results-read.md#outline-of-an-edition).

## Edition list

`/frameworks` groups the status entries: a heading per publisher, under it a
heading per framework with its `name`, under it one row per version. Publishers
and names sort by the language of the page; versions follow `position`, newest
first. Names keep products of one family together, so there is no separate
family field.

A version row shows, in one link, the version in Roboto Mono and the code in
muted text, then the meta line: release date when known, access label, account
line, counts. When a framework has more than one version, the row with
`position` 1 adds "Mới nhất trong dữ liệu" / "Newest in this data". That is a
fact about the release, not about what the publisher has issued.

```text
Center for Example Security
  Example Linux 22.04 Benchmark
    v3.0.0  examplelinux2204
    30/10/2025 · Cần cấp quyền · Bạn đọc được · 375 mục kiểm soát · Mới nhất trong dữ liệu
    v2.0.0  examplelinux2204
    12/04/2023 · Cần cấp quyền · Bạn đọc được · 342 mục kiểm soát
```

With more than eight frameworks a field "Lọc theo tên" / "Filter by name" stands
above the list. It filters in the page as the reader types, over name,
publisher, code and version, ignoring letter case and diacritics; every typed
word must match. Its text never leaves the page. A status line says how many
frameworks are shown, and no match shows "Không có khung nào khớp." / "No
framework matches." with a button that clears the field.

## Search filter

The filter is one native select, "Phạm vi" / "Search in". The first option is
"Tất cả khung kiểm soát" / "All control frameworks"; publishers are option
groups. A framework with one version is one option, `name version`. A framework
with more has "`name`, mọi phiên bản" / "`name`, all versions" and then one
option per version. A framework option sends `frameworks[]`, a version option
`versions[]`. A native select needs no new code for phones, keyboards or typing
ahead, and one choice covers both uses: one edition, or everything.

"Tra cứu trong ấn bản này" / "Search this edition" on the version and control
pages links to `/frameworks/search?version=<version handle>`. The page selects
that edition and puts focus in the query field. `version` is a public identity,
as `node` is on the law search. A value that is not a version of the status is
ignored. Changing the filter removes the parameter. The query is never in the
URL. A signed-out visit returns to `/frameworks/search` without the parameter.

## Contents

The contents come from the
[outline route](frameworks-results-read.md#outline-of-an-edition): the whole
edition as a tree of citations and our titles. An entry without our title shows
citation and kind.

- **Version page.** The tree is the main content. Sections open and close with a
  button beside the link; first-level sections start closed when the edition has
  more than 40 entries. "Lọc mục lục" / "Filter contents" works like the edition
  filter over citation and our title, and opens the sections that hold a match.
- **Control page.** From 1024 px a sticky contents column stands left of the
  text, as in the law reader. Below that, a sticky bar shows the citation and a
  "Mục lục" / "Contents" button that opens the reader's sheet: a dialog that
  keeps focus inside, closes with Escape and returns focus to the button. The
  path to the current control is open, and its entry has `aria-current="page"`.

The server renders the version page with the first level from the version read;
the tree replaces it when it arrives. If the outline fails, the first level
stays, and the contents show the error with "Thử lại" / "Retry". The control
page loads its text without waiting for the outline.

While the reader moves between controls of one edition, the pages keep the
outline in memory. It is dropped with the edition, on an account change, and
when a read answers another `release` or `access_set_version`.

## Previous and next

After the text, mappings and children, a `nav` named "Mục trước và mục sau" /
"Previous and next" has at most two links, "Mục trước" / "Previous" and "Mục
sau" / "Next", each with citation and our title, from `previous` and
`following`. The order is the document's, so a reader can go through an edition
from start to end. The links stay when text is still to be loaded with "Xem
tiếp". They never say whether the neighbour can be read.

The breadcrumb is a `nav` named "Vị trí" / "Location": "Khung kiểm soát", the
edition name with version, then the ancestor citations, separated by a mark
hidden from screen readers.

## Page title

| Page    | `title`, before " · Tra Chuẩn"                      |
| ------- | --------------------------------------------------- |
| List    | Khung kiểm soát / Control frameworks                |
| Search  | Tra cứu khung kiểm soát / Search control frameworks |
| Version | {name} {version}                                    |
| Control | {citation} · {framework_name} {version}             |

The code stands in when a name is absent or the read failed. A title never holds
the query, a count, the publisher's title or an access state: browser history
keeps titles. The search page's `h1` equals its title.

## Back to results

The search page keeps, in memory only, the submitted query, the filter, the
number of pages shown, the handle of the hit the reader opened and the account.
Back or Forward to the page sends the search again, up to five pages, and puts
focus on that hit when it is there. It keeps the request and not the response,
so access is checked again and no publisher text outlives its page. A new visit
through a link starts empty. The memory clears on a reload, on an account
change, and when the reader leaves `/frameworks` pages.

A control page reached from a search shows "Quay lại kết quả" / "Back to
results" before the breadcrumb; it does what the browser's Back does.

## Tests

Two publishers, one framework with two versions, twelve frameworks and long
names; the unknown date; filter words with and without diacritics; option groups
and what each option sends; `version` valid, unknown, malformed, repeated and
signed out; no request, URL, title or storage entry that holds the query; the
tree against the level-by-level read; 1,200 entries filtered without a visible
delay on a phone profile; the sheet by keyboard; neighbours at both ends; the
outline, neighbours and titles identical for a reduced and a full caller; Back
after one and three pages, after a filter change, after an account change and
after access was revoked.
