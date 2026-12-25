# Framework pages: finding an edition and moving in it

This note owns how a reader finds an edition, searches it and keeps their place
in it on the [framework pages](web-frameworks.md). An edition can have hundreds
of controls, and a release can hold many editions of one publisher.

Everything here comes from fields every caller gets: registry names, citations,
kinds, our titles and the tree. No list, neighbour, title or filter marks which
text is withheld or says how much there is. The contents show no count per
section.

Proposed; the owner approves showing the registry's release date of a licensed
edition, which is not yet in the list of
[approved public fields](frameworks-access.md#reduced-record).

## Edition list

`/frameworks` groups the status entries: a heading per publisher, under it a
heading per framework with its `name`, under it one row per version. Publishers
and names sort by the language of the page; versions follow `position`, newest
first. Names keep products of one family together, so there is no separate
family field.

A version row shows, in one link, the version in Roboto Mono and the code in
muted text, then one meta line: release date when the registry has one, access
label, account line, number of controls. A closed disclosure "Chi tiết" /
"Details" under it holds what few readers need: mapping counts, `sources` and
lineage. So a phone shows a version in three or four short lines, and a long
list stays easy to scan.

When a framework has more than one version and each has a release date, the row
with `position` 1 adds "Mới nhất trong dữ liệu" / "Newest in this data". That is
a fact about the release, not about what the publisher has issued. Without every
date the row says nothing: a version with no date sorts as the oldest, so the
first place would not prove it is the newest.

```text
Center for Example Security
  Example Linux 22.04 Benchmark
    v3.0.0  examplelinux2204
    30/10/2025 · Cần cấp quyền · Bạn đọc được · 375 mục kiểm soát · Mới nhất trong dữ liệu
    Chi tiết
    v2.0.0  examplelinux2204
    12/04/2023 · Cần cấp quyền · Bạn đọc được · 342 mục kiểm soát
    Chi tiết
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
groups, sorted by name inside. A framework with one version is one option,
`version · name`. A framework with more has "Mọi phiên bản · `name`" / "All
versions · `name`" and then one option per version. A framework option sends
`frameworks[]`, a version option `versions[]`.

The version comes first because a phone cuts the end of a long option, and two
versions of one name must stay apart there. The cost is that typing ahead in the
select matches the version, not the name; the edition list has the name filter
for that. Under the select, one line that wraps repeats the full name and
version of the choice. A native select needs no new code for phones and
keyboards, and one choice covers both uses: one edition, or everything.

**Opening an item by its number.** The filter fixes one edition when a version
is chosen, or a framework with one version in the release. The page then loads
that edition's [outline](#contents) through the same request and store. When a
search is sent and the whole query, without spaces at its ends, equals a
`citation` of the outline exactly as the route returns it, the page shows one
link above the results: "Mở mục 2.1.1" / "Open item 2.1.1", then our title when
there is one. It goes to the control page. The page compares and changes nothing
else: the search is sent as usual, and its hits, order and weak-evidence notice
stay as served. Without an outline, or with several versions, there is no link.
The link does not take focus, and the status region names it.

"Tra cứu trong phiên bản này" / "Search this version" on the version and control
pages links to `/frameworks/search?version=<version handle>`. The page selects
that edition and puts focus in the empty query field. `version` is a public
identity, as `node` is on the law search. A value that is not a version of the
status is ignored. Changing the filter or submitting a search removes the
parameter from the URL. The query is never in the URL. A signed-out visit
returns to `/frameworks/search` without the parameter.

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
  text, as in the law reader. Below that, a sticky bar shows the citation, a
  previous and a next link, and a "Mục lục" / "Contents" button that opens the
  reader's sheet: a dialog that keeps focus inside, closes with Escape and
  returns focus to the button. The path to the current control is open, and its
  entry has `aria-current="page"`.

The server renders the version page with the first level from the version read;
the tree replaces it when it arrives. If the outline fails, the first level
stays, and the contents show the error with "Thử lại" / "Retry". A 404 of the
outline route alone is not an error of the page: the contents column, the bar's
button and the filter are absent, the version page keeps its first level, and
nothing reloads or tries again. The control page loads its text without waiting
for the outline.

While the reader moves between controls of one edition, the pages keep the
outline in memory. This is the one response that outlives its page. It is
allowed because it holds only public fields that are the same for every caller,
and because asking again on every control would repeat a large list. It is
dropped with the edition, on an account change, and when a read answers another
`release` or `access_set_version`.

## Previous and next

After the text, mappings and children, a `nav` named "Mục trước và mục sau" /
"Previous and next" has at most two links, "Mục trước" / "Previous" and "Mục
sau" / "Next", each with citation and our title, from `previous` and
`following`. The order is the document's, so a reader can go through an edition
from start to end. The links stay when text is still to be loaded with "Xem
tiếp". They never say whether the neighbour can be read.

Below 1024 px the sticky bar has the same two links, always in reach, as icons
with the full name for a screen reader; a missing neighbour leaves its place
empty, so the other does not move. After any move to another control (previous,
next, contents, breadcrumb, child) the new page starts at its top, focus is on
its `h1`, and an open sheet closes. Browser Back and Forward return to the
earlier scroll position.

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

The search page keeps, in memory only, the last submitted request: the query,
the filter, the account, and the handle and place of the hit the reader opened.
It keeps the request and not the response, so access is checked again and no
publisher text outlives its page.

While that memory exists, every control and version page shows "Quay lại kết
quả" / "Back to results" before the breadcrumb, also after several moves between
controls. It is a link to `/frameworks/search`, not the browser's Back. Any
visit to that path without `version`, by the link or by Back, restores the
request:

1. The form is filled, and one search is sent, with `limit` large enough to
   include the opened hit, from the usual page size up to the route's maximum
   of 50. "Xem thêm" continues from its cursor.
2. When the hit is in the answer, the page scrolls to it and focuses its link.
3. When it is not, because access or data changed or it stood after place 50,
   the page shows the new results from the top, focuses the results heading and
   adds "Mục bạn vừa mở không có trong phần kết quả này." / "The item you opened
   is not in these results."

A new search replaces the memory. It clears on a reload, on an account change,
and when the reader leaves the `/frameworks` pages.

## Tests

Two publishers, one framework with two versions, twelve frameworks and long
names; one and all versions without a date; the item link for an exact number,
spaces around it, another letter case, a number inside a sentence, an unknown
number, a version, a framework with one and with two versions, no filter and a
failed outline, with the search sent unchanged each time; filter words with and
without diacritics; option groups and what each option sends; `version` valid,
unknown, malformed, repeated and signed out; no request, URL, title or storage
entry that holds the query; the tree against the level-by-level read; 1,200
entries filtered without a visible delay on a phone profile; the sheet by
keyboard; an outline 404, with no second request; neighbours at both ends, in
the bar and after the text; focus and scroll after each kind of move; the
outline, neighbours and titles identical for a reduced and a full caller; the
link back after three moves between controls, one request for a hit at place 1,
30 and 60, a hit that is gone, a second search, an account change and revoked
access.
