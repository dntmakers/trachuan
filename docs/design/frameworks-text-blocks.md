# Control frameworks: text blocks

This note owns how a stored control body keeps the difference between a field
label, prose, fixed-pitch text and a table, from the parser to the read result.
The page side is [framework text on the website](web-frameworks-text.md).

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

| `format`  | Lines                                                                                                                        | Kind in the parser                                        |
| --------- | ---------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| `label`   | one field label line, `Assessment Status:` included                                                                          | `cisLabel`; the parser writes `Assessment Status:` itself |
| `text`    | prose: each nonempty line is one paragraph or list item, reviewed subheads, the assessment value and profile levels included | `cisProse`                                                |
| `literal` | a run of literal lines with its inner blank lines                                                                            | `cisLiteral`                                              |
| `table`   | a table or Controls table with its header; a new header starts a new block                                                   | `cisTableRow`, `cisMappingRow`                            |

The sixth
[kind of the code](../../internal/frameworks/parse/cis_benchmark_blocks.go),
`cisHeading`, never reaches a body: heading lines become the citation, the
publisher's title and the assessment, and the serializer refuses one.

A code-styled word inside a prose paragraph stays `text`. A `literal` is what
the publisher set in fixed pitch: a command, its output or a policy file. The
record does not say which.

One function validates the list: blocks are ordered and disjoint, `first` and
`last` are nonempty lines, every nonempty line belongs to exactly one block,
every other line is empty, and a `label` has one line. An empty body has an
empty list. `null` means the parser does not know: every edition outside the
`cis-benchmark` scheme starts there. A parser fills the list only from its own
ownership result, never from the joined text.

A list has at most 16,384 blocks, and its stored bytes are bounded from the
body's line count before decoding. In a database, SQL first compares the list
with the size of the largest valid list, so an oversized one fails its check
without leaving the database.

The same function runs in four places:

| Where                                                        | On a bad list                                                                                                         |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| `parse`, on each control it writes                           | the step fails                                                                                                        |
| `build`, on each `controls/2` record it loads                | the step fails                                                                                                        |
| `server release-check`, on every row of the restored release | the check fails with the step name `text blocks`, so the host never activates the release                             |
| `read`, on the one row it serves                             | that item ends after its head with `error: "text_unavailable"` and no `next`; other items and the call are unaffected |

On every release schema, a control's title, body, notes and tables together hold
at most 2,000,000 bytes, and no more notes and tables than that: `parse` and
`build` fail above it, and `release-check` and `read` decide it in SQL and treat
the control like a bad list, while a `search` hit on it stands without
`title_original`, `snippet` and `text_source`.

With the same step name, on every release schema, `release-check` refuses a
control without its text row and a null title, body, note or table where `read`
needs a value. On schema 3 it also refuses a null list for any control of a
`cis-benchmark` edition.

A wrong list therefore cannot go live, and a row damaged later costs one
control's text, not the call. Only a caller who may read the text can see the
error, because no other served query reads the column.

## Storage

- Parse recipe 8 writes `controls/2`: `controls/1` plus `body_blocks`, a list or
  null. Its parameters are those of recipe 7, `ocr_gate: 2` included, with
  `schema: "controls/2"`. Snapshot stays at 4.
- Schema 3 adds `control_text.body_blocks jsonb`, null or an array. The first
  signed release fixed schema 2, so a column needs a
  [new schema version](frameworks.md#data-model).
- Parser revisions stay. A revision names one reading of the PDF, and `body`,
  `title_original` and every other old field stay byte-identical. Acceptance
  parses each bound edition under recipes 7 and 8 and requires equal old fields,
  equal `chunks.jsonl` and equal vectors. Ranking therefore does not move.
- Every reader accepts exactly these combinations and refuses any other:

  | Release schema | Snapshot | Parse | Record schema |
  | -------------- | -------- | ----- | ------------- |
  | 2              | 2        | 5     | `controls/1`  |
  | 2              | 3        | 6     | `controls/1`  |
  | 2              | 4        | 7     | `controls/1`  |
  | 3              | 4        | 8     | `controls/2`  |

  The readers are the Go step and release row readers, the signer
  (`deploy/github/frameworks_steps.py`, `frameworks_release.py`) and the host
  (`deploy/host/updater/deploy_frameworks_step_recipes.py`,
  `deploy_frameworks_verify.py`). The signer, the host and the Go release row
  reader check the whole row. One shared case file holds each valid row and each
  row with one value changed.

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

A unit over the part size splits by the usual rule, and its parts joined in
order equal the unit. The property to hold is per unit: each body unit's text
equals the exact lines it came from, joined by LF. Units say nothing about blank
lines between blocks, so a reader must not rebuild the whole body from them.

A release without blocks gives the same units and parts as before, so the part
format stays `read-parts/2` and a `next` made before the image change keeps
working. A `next` never crosses into a release with blocks: it binds the release
and answers `release_expired`.

MCP and the web API return the same units. The framework section of `guide` adds
one sentence: `format:"literal"` is the publisher's fixed-pitch text; when it
comes in parts, join the `text` of parts 1 to `parts` with nothing between them
before using it.

`search` snippets carry no `format`: a snippet is a cut of a chunk and may cross
blocks.

## Order

Any release that contains a CIS Benchmark edition uses parse recipe 8 and
schema 3. No signed release contains one yet, and each needs a
[new build](frameworks-cis-benchmarks.md#publication-boundary) before
publication, so the marks need no rebuild of a served release.

1. Merge the parser, record, schema and reader changes, and make recipe 8 and
   schema 3 what a new run writes.
2. Record the local recipe 2 runs of the
   [ranking proof](frameworks-ranking-proof.md#freeze-before-scoring) again from
   their snapshot digests, then freeze and run the proof.
3. Ship an image whose engine, `server frameworks-schema`, `release-check` and
   host verifier accept the combinations above, with the matching OpenAPI and
   page. The signer pins the schema 3 DDL digest. The block check in
   `release-check` and `read` lands before the signer or the host accepts parse
   recipe 8.
4. Raise and verify the [release floor](release-floor.md) at that image.
5. Build, evaluate, sign and activate a schema 3 release.

Step 1 comes before the proof because the proof builds its pools through the
ordinary steps. A proof on recipe 7 and schema 2 covers different artifacts from
the release it should admit, and its recorded and rebuilt pools must match row
by row. No verdict from an earlier recipe or schema carries over, even though
bodies, chunks and vectors stay equal.

The active signed release stays on schema 2, and the proof compares it with the
rebuilt base pool. That comparison reads a schema 2 row as one with null blocks,
and it requires null for every control of the base pool while the active release
is on schema 2. From a schema 3 release on, schema and parse versions must be
equal and blocks compare like the body.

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
two-line label, line past the end, unknown format) in each of the four places.
Each unit equals its line range. A literal over the part size survives a call
cap and rejoins exactly. A `next` from before the change works on a schema 2
release. A bad row fails one item of a two-item read. A reduced read is
byte-identical with and without blocks, and with a bad list. Schema 2 and 3
releases both open, and every combination outside the table is refused by each
reader.
