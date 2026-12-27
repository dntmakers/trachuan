# Framework pages: the publisher's text

This note owns how a readable control's text is laid out on the
[control page](web-frameworks.md#what-each-page-shows). What a unit says about
its text is owned by [text blocks](frameworks-text-blocks.md).

The text is the publisher's. The page lays out what a unit's `format` says and
never infers a command, a label or a table from how a line looks.

## Blocks

| Unit                  | Element                       | Look                                                                     |
| --------------------- | ----------------------------- | ------------------------------------------------------------------------ |
| `title_original`      | `h2`                          | Noto Serif 700, section heading size, at the start of the text           |
| `body`, `label`       | `h3`, the text as served      | Noto Serif 700 at the reader text size, 24 px above, 8 px below          |
| `body`, `text`        | `p`                           | Noto Serif, reader text size and line height, 12 px between paragraphs   |
| `body`, `literal`     | `pre` with `code`, in a frame | Roboto Mono 14/1.6, `mist` ground, 10 px radius, own copy button         |
| `body`, `table`       | `pre`, in a frame             | Roboto Mono 14/1.6, `page` ground, `line` border, 10 px radius, no copy  |
| `note`                | `p`                           | as `text`                                                                |
| `table`               | `pre`, in a frame             | as `body`, `table`                                                       |
| `body` without a mark | `p`                           | as `text`, with 8 px between lines; no frame, no copy button, no heading |

- **Unmarked text** is every edition whose release carries no blocks. The page
  says nothing about the missing mark. Lines wrap, and inner spaces stay.
- **Prose width.** Headings, paragraphs and notes are at most 72ch wide. Literal
  and table frames may use the full text column.
- **A table stays aligned text**, because the record is the publisher's aligned
  lines and the page does not rebuild cells. Its frame is named for a screen
  reader as a table in text form.
- **Mapping evidence and snippets** have no `format` and stay prose.

## Jump to a part

A recommendation can be long, and most readers want one part of it. When the
loaded units hold three or more `label` units, the page lists them under the
head as links to their headings, in order, in a `nav` named "Các phần của mục
này" / "Parts of this item". From 1024 px they are one wrapping line; below that
they are in a closed disclosure with the same name. All labels are listed as
served: the page does not pick the important ones by their words. The link
target is the label's place (`#phan-3`), so no publisher text enters a URL.
Labels that arrive with "Xem tiếp" join the list. Without marks there is no
list.

## Wide blocks

A literal or table line never wraps. The frame scrolls sideways
(`overflow-x: auto`) and the page never does, at any width from 320 px. A frame
that overflows has `tabindex="0"`, `role="group"` and its name, so a keyboard
can scroll it; a frame that fits has none of them. The name also stands under
the frame as a small `muted` line, because phones hide scroll bars and a line
can be cut at a space, where nothing shows that the command or the row goes on.
There is no edge shadow: it breaks the [visual rules](web-visual.md), dims the
cut characters and hardly shows in the dark theme. Chrome focuses a scroller by
itself only when it holds no focusable child
([Chrome](https://developer.chrome.com/blog/keyboard-focusable-scrollers)), so
the copy button sits in the frame's header row, outside the scrolling part.

[WCAG 1.4.10](https://www.w3.org/WAI/WCAG22/Understanding/reflow.html) names
data tables as content that may need two dimensions and does not name code. The
page still scrolls code, because a wrapped command reads as several, and it
keeps the scroll inside the block.

The mapping marks of a Controls table use U+25CF, which Roboto Mono 3.001 lacks,
upstream and in the self-hosted subset. A system face draws it, and its width
varies by device, so each mark sits in a box one character wide. A browser test
checks that the mark columns stay aligned.

## Copy

A literal frame has the [ghost copy button](web-visual.md#links-and-buttons). It
copies the unit's `text` exactly: no prompt removed, no line joined, no citation
added. A block split over parts is one frame, and its button appears only when
the last part has loaded, so nobody copies half a command. Until then the "block
not all loaded" words stand in the button's place, or under the text of a table;
they are absent when no "Xem tiếp" is offered. The frame is named "code", not
"command", because a literal can also be output or a policy file.

| Words                | vi                                 | en                                        |
| -------------------- | ---------------------------------- | ----------------------------------------- |
| copy button          | Sao chép đoạn mã                   | Copy code                                 |
| literal frame        | Đoạn mã, cuộn ngang được           | Code, scrolls sideways                    |
| table frame          | Bảng dạng chữ, cuộn ngang được     | Table as text, scrolls sideways           |
| block not all loaded | Đoạn này còn tiếp. Bấm "Xem tiếp". | This block continues. Select "Show more". |

## Tests

Invented text: each row of the table; a unit without `format` that looks like a
command, a label and a table and gets none of their elements; a literal whose
copied text equals the unit byte for byte, blank lines, indentation and trailing
backslashes included; a literal split over "Xem tiếp", without a button and then
with one; a part whose first part is missing, never with a button; a reduced
control with no frame, heading or button; no sideways page scroll at 320 and 390
px with a 300-character line; the parts list with two labels, three labels,
labels after "Xem tiếp", no marks and a reduced control; the frame scrolled by
keyboard; one tab stop fewer and no name line when a frame fits; both themes.
