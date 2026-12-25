# Control frameworks: text blocks

Proposed; the owner approves [schema 3](#storage). This note owns how a stored
control body keeps the difference between a field label, prose, fixed-pitch text
and a table, from the parser to the read result. The page side is
[framework text on the website](web-frameworks-text.md).

## What is known and where it is lost

The [CIS Benchmarks parser](frameworks-cis-benchmarks-fields.md) gives every
line one kind before it joins lines: field label, prose, literal, table row or
Controls row. Literal lines pass a measured fixed-pitch grid. The parser then
writes one `body` string and drops the kinds. The body keeps the text exactly,
with indentation and blank lines, but cannot say which lines are literal: two LF
bytes separate blocks and also occur inside a literal, and a value may hold a
line that reads like a label.

The read step loses more: it cuts the body into one unit per nonempty line and
drops the blank lines. `notes` and `tables` are empty in every build, because
[no parser fills them](../../internal/frameworks/build/parse.go), so a table
reaches the reader only as body lines.

Nothing after the parser may recover the kinds. A server or page that looked at
prompts, colons or spacing would guess, and a wrong guess presents prose as a
command.

## Record

A parser that owns line kinds returns `body_blocks` beside `body`, an ordered
list of `{format, first, last}`. `first` and `last` are zero-based, inclusive
line numbers of the body split at LF.

| `format`  | Lines                                                                               |
| --------- | ----------------------------------------------------------------------------------- |
| `label`   | one field label line, `Assessment Status:` included                                 |
| `text`    | prose: each nonempty line is one paragraph or list item, reviewed subheads included |
| `literal` | a run of literal lines with its inner blank lines                                   |
| `table`   | a table or Controls table with its header; a new header starts a new block          |

A code-styled word inside a prose paragraph stays `text`. A `literal` is what
the publisher set in fixed pitch: a command, its output or a policy file. The
record does not say which.

One function validates the list, and the build and the server both call it:
blocks are ordered and disjoint, `first` and `last` are nonempty lines, every
nonempty line belongs to exactly one block, every other line is empty, and a
`label` has one line. A failure fails the parse step, and on the server gives
`unavailable`. An empty body has an empty list. `null` means the parser does not
know: every edition outside the `cis-benchmark` scheme starts there. A parser
fills the list only from its own ownership result, never from the joined text.

## Storage

- Parse recipe 8 writes `controls/2`: `controls/1` plus `body_blocks`, a list or
  null. Readers keep `controls/1` for older recipes.
- Schema 3 adds `control_text.body_blocks jsonb`, null or an array. The first
  signed release fixed schema 2, so a column needs a
  [new schema version](frameworks.md#data-model).
- Parser revisions stay. A revision names one reading of the PDF, and `body`,
  `title_original` and every other old field stay byte-identical. Acceptance
  parses each bound edition under recipes 7 and 8 and requires equal old fields,
  equal `chunks.jsonl` and equal vectors. Ranking therefore does not move.
- The column holds no text but describes licensed text, so it is licensed
  material. It is read only by the query that reads `body`, under the same
  projection. A reduced record has no mark, count or other sign of it. The
  [invariant suite](frameworks-results-invariant.md#tests) mutates it together
  with `body`.
- [Downstream files](frameworks-downstream.md) do not change: they select their
  fields by name.

## Read units

A body with blocks gives one unit per `label`, `literal` or `table` block and
one unit per nonempty line of a `text` block. Each unit keeps `kind: "body"` and
adds `format`. A `literal` or `table` unit's `text` is the block's exact lines
joined by LF, blank lines and indentation included. A body without blocks gives
the units it gives today, without `format`. Older callers therefore still read
`body` text in order.

A unit over the part size splits by the usual rule. The parts joined in order
equal the block. MCP and the web API return the same units. The framework
section of `guide` adds one sentence: `format:"literal"` is the publisher's
fixed-pitch text; join all parts before using it.

`search` snippets carry no `format`: a snippet is a cut of a chunk and may cross
blocks.

## Order

Any release that contains a CIS Benchmark edition uses recipe 8 and schema 3. No
signed release contains one yet, and each needs a
[new build](frameworks-cis-benchmarks.md#publication-boundary) before
publication, so the marks need no rebuild of a served release.

1. Ship an image whose engine, `server frameworks-schema`, `release-check` and
   host verifier accept schemas 2 and 3 and parse recipes 7 and 8, with the
   matching OpenAPI and page. The signer pins the schema 3 DDL digest.
2. Raise and verify the [release floor](release-floor.md) at that image.
3. Build, evaluate, sign and activate a schema 3 release.

Rolling back the corpus activates the earlier schema 2 release, which the image
still reads. An image below the floor is refused.

## Rejected

- **Infer kinds in the server or page.** It guesses; see above.
- **Marks inside `body`.** They would change the publisher's text, every chunk
  and every vector.
- **Move tables to `tables`.** The text would leave its place in the order or
  appear twice.
- **Serve Controls tables as cells.** The parser knows the cells, but the
  verbatim record is the aligned text; a second form of the same words needs its
  own proof.
- **A separate block table.** One more private relation to guard, for a list
  that is always read with its body.

## Tests

Invented bodies only: each format; a literal with inner blank lines, trailing
backslashes and indentation; prose that equals a field label; adjacent tables;
empty bodies; null; every invalid list (gap, overlap, out of order, blank edge,
two-line label, line past the end, unknown format). Units joined with their
separators equal the body. A literal over the part size survives a call cap and
rejoins exactly. A reduced read is byte-identical with and without blocks.
Schema 2 and 3 releases both open, and a schema 3 dump is refused by a reader
that lists only 2.
