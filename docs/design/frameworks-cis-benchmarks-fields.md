# CIS Benchmarks field boundaries and serialization

These rules extend the
[CIS Benchmarks PDF profile](frameworks-cis-benchmarks-profile.md) for every
bound edition.

For each bound edition apply the ordered field list in its profile. Match the
whole trimmed line including the colon in the measured field-label band and
style, outside code, tables and list continuations. A page break leaves the
field open. A new verified heading or the summary opener closes the node. Each
present label occurs once and has a nonempty value. Reject missing required
labels, empty values, reordering and unexplained labels.

| Label                     | GCP v5.0.1 | AWS v7.1.0 |
| ------------------------- | ---------- | ---------- |
| `Profile Applicability:`  | Required   | Required   |
| `Description:`            | Required   | Required   |
| `Rationale:`              | Required   | Required   |
| `Impact:`                 | Optional   | Optional   |
| `Audit:`                  | Required   | Required   |
| `Remediation:`            | Required   | Required   |
| `Default Value:`          | Optional   | Optional   |
| `References:`             | Required   | Required   |
| `Additional Information:` | Optional   | Optional   |
| `CIS Controls:`           | Required   | Required   |

See [Azure field order](frameworks-cis-azure.md#field-order) for one verified
omission.

Store the original heading without number or assessment suffix in private
`title_original`. Validate the ordered profile bullets (`Level 1` or `Level 2`)
and the heading assessment as typed parser values. Serialize them only in the
licensed body. `Assessment Status:` is the structural label for the suffix.
Store `Automated` or `Manual` without parentheses. The control's lifecycle
status remains `active`.

The UTF-8 `body` template below uses LF. Each placeholder stands for the
complete value without leading or trailing blank lines. Profiles use one `•`,
one space and the printed value per line. Omit an absent optional block
completely. Join consecutive retained blocks with exactly two LF bytes. Each
label and its value have one intervening LF. No initial or final LF,
placeholders or empty fields survive.

```text
Assessment Status:
<assessment>

Profile Applicability:
<profiles>

Description:
<description>

Rationale:
<rationale>

Impact:
<impact>

Audit:
<audit>

Remediation:
<remediation>

Default Value:
<default value>

References:
<references>

Additional Information:
<additional information>

CIS Controls:
<table>
```

## Prose, commands and tables

Classify boxes before joining lines. Match layout lines to word boxes on the
same page in reading order, requiring the same non-space characters. Reject
ambiguous matches. Give a complete table header and its measured cell bands
precedence over prose and literal text. Do not infer commands from punctuation,
prompts or the name of the containing field.

- A literal run uses the measured code line-height band and fixed-pitch grid.
  Use the [small literal grids](frameworks-cis-grids.md) for separate signed
  width and left-edge limits, block ownership and exact Layout offsets. Require
  the same grid on continuations. Pin narrow or single-word lines by their
  height and grid within the same block. Reject uncertain classification or an
  unexplained grid change. For AWS Foundations v7.1.0 only, freeze one
  mixed-font word under the parser's exact source SHA-256. On physical page 304
  use zero-based Layout line 29, BBox block 15, line 1, word 0, box
  `(83.424, 522.493, 160.82, 531.682)`. Require 13 scalars with `U+3001` only at
  zero-based offsets 4 and 8. Require the entire Layout line to equal two
  leading spaces followed by its seven BBox words in order, separated by single
  spaces. Apply the
  [AWS advance correction](frameworks-cis-grids.md#origins-and-arithmetic)
  before checking later columns. Apply normal ownership and serialization
  checks. Require exactly one witness in the completed literal inventory. Reject
  missing, moved, repeated or altered evidence. Never infer widths from a
  failing word. Test each mismatch and the same geometry in another edition with
  invented data. Preserve each literal layout line after removing the common
  page margin, including indentation, internal spaces, escapes, continuations
  and blank lines. Never reflow or execute examples.
- For prose in one paragraph join wraps with one space. Use the measured
  vertical gap or a new paragraph block to start a paragraph, separated by two
  LF bytes. A page break alone never ends a paragraph. Keep list item boundaries
  as one LF. Preserve punctuation and hyphenation. Keep direct section prose
  under the same rules without field labels.
- Preserve tables as aligned layout text with the page margin removed. Keep
  column spacing, empty cells and row breaks. In `CIS Controls:` require
  `Controls Version`, `Control`, `IG 1`, `IG 2`, `IG 3` in separate measured
  header bands, allowing `Controls` above `Version`. Assign the centered version
  and IG cells by the vertical span of the entire control cell. Retain the first
  header. Drop a repeated header only on a verified continuation in the same
  bands. A cross-page row must have a single owner. Reject crossing cells or
  unowned marks. Never duplicate these values into `notes`, `tables` or edges.

Follow the [Controls row rules](frameworks-cis-controls-rows.md) for split
baselines and IG marks.

Join adjacent blocks of different types with two LF bytes. The
[chunker](frameworks-build.md#steps) splits the resulting body for retrieval
without changing the control boundary. No public assessment filter, schema
change or reuse of Controls implementation groups for profile levels.
