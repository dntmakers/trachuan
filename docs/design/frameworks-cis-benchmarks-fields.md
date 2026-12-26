# CIS Benchmarks field boundaries and serialization

These rules extend the
[CIS Benchmarks PDF profile](frameworks-cis-benchmarks-profile.md) for every
bound edition.

## Field boundaries

For each bound edition apply the ordered field list in its profile. Match the
whole trimmed line including the colon in the measured field-label band and
style, outside code, tables and list continuations. A page break leaves the
field open. A new verified heading or the summary opener closes the node. Each
present label occurs once and has a nonempty value. Reject empty values,
reordering and unexplained labels; the
[label-line pin](frameworks-cis-label-lines.md) defines an unexplained label.
Reject a missing required label unless the edition's
[field-presence pin](#field-presence-pin) covers it.

| Label                     | GCP v5.0.1 | AWS Foundations v7.1.0 |
| ------------------------- | ---------- | ---------------------- |
| `Profile Applicability:`  | Required   | Required               |
| `Description:`            | Required   | Required               |
| `Rationale:`              | Required   | Required               |
| `Impact:`                 | Optional   | Optional               |
| `Audit:`                  | Required   | Required               |
| `Remediation:`            | Required   | Required               |
| `Default Value:`          | Optional   | Optional               |
| `References:`             | Required   | Required               |
| `Additional Information:` | Optional   | Optional               |
| `CIS Controls:`           | Required   | Required               |

See [Azure field order](frameworks-cis-azure.md#field-order) for one verified
omission and [Azure Database](frameworks-cis-azure-database.md#field-omission)
for another. Both keep their own rules.

Store the original heading without number or assessment suffix in private
`title_original`. Validate the ordered profile bullets (`Level 1` or `Level 2`)
and the heading assessment as typed parser values. Serialize them only in the
licensed body. `Assessment Status:` is the structural label for the suffix.
Store `Automated` or `Manual` without parentheses. The control's lifecycle
status remains `active`.

The UTF-8 `body` template below uses LF. Each placeholder stands for the
complete value without leading or trailing blank lines. Profiles use one `•`,
one space and the printed value per line. Omit an absent optional or pinned
block completely. Join consecutive retained blocks with exactly two LF bytes.
Each label and its value have one intervening LF. No initial or final LF,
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

## Field-presence pin

Use this [pin](frameworks-cis-profile-pins.md) for an edition in which at least
one recommendation omits a label that the shared list requires. AWS Compute
v2.0.1, AWS Database v2.1.1 and AWS Storage v1.0.1 each have their own pin. Do
not make the labels optional: a label lost by the reader would then pass as an
omission. Do not list the omissions in a design note: a hash covers every node,
and a list covers only the entries someone wrote down.

The pin is one lower-case SHA-256. Hash the emitted nodes in ordinal order,
without separators. Encode each node as two unsigned big-endian 32-bit integers:
its zero-based ordinal, then its field mask. Bit `i` of the mask, counted from
the least significant, is set when the label at zero-based position `i` of the
ordered label list above is present, so `Profile Applicability:` is bit 0 and
`CIS Controls:` is bit 9. All other bits are zero. A section has mask 0. The
hash holds no label, citation, title, page or text. Someone who already knows an
edition's structure could test a complete guess against it, as with the
[literal inventory](frameworks-cis-grids.md#structural-inventory).

With a pin:

1. Accept a recommendation whose labels are a subsequence of the ordered list,
   each at most once and each with a nonempty value. Require
   `Profile Applicability:` first, `CIS Controls:` last with its complete table,
   and at least one label between them.
2. Record the mask from the labels that own lines. Never infer an omission from
   an error, an empty value or unowned text.
3. After the checklist and the main walk agree on every node, compute the hash
   and compare it with the pin. Require at least one recommendation whose mask
   lacks a required label; without one the pin is extra. Any failure of this
   step is `invalid benchmark field inventory`. Return no node and do not name
   the recommendation.

The mask also covers the optional labels, so an optional label lost after
pinning fails too. The hash cannot show a label the reader had already lost when
it was measured. Before pinning, the
[rendered review](frameworks-cis-profile-pins.md#review-and-change) therefore
confirms every absent label, required and optional. Without a pin the table
above applies unchanged. A profile may not combine this pin with the Azure
Foundations or Azure Database omission. Reject a pin that is not 64 lower-case
hexadecimal characters with the same error, before reading any page.

Keep the readable list privately as `field-presence.json` with the
[baseline](frameworks-cis-benchmarks-profile.md#binding-and-measurements): each
citation, ordinal, present and absent labels, and the review result for each
absent label. Private acceptance derives the hash from that list and requires
the same value as the pin. The build never reads the list.

Test with invented pages: an accepted omission; the same page without a pin; a
label removed, added, moved to the adjacent recommendation, repeated, reordered
or empty; a missing first or last label; an ordinal shift; a pin from another
edition; a pin with no required label missing; a malformed pin; and no publisher
text in any error.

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
  [AWS Foundations advance correction](frameworks-cis-grids.md#origins-and-arithmetic)
  before checking later columns. Apply normal ownership and serialization
  checks. Require exactly one witness in the completed literal inventory. Reject
  missing, moved, repeated or altered evidence. Never infer widths from a
  failing word. Test each mismatch and the same geometry in another edition with
  invented data. Preserve each literal layout line after removing the common
  page margin, including indentation, internal spaces, escapes, continuations
  and blank lines. Never reflow or execute examples.
- Join and separate prose by the [paragraph rules](#paragraphs). Keep list item
  boundaries as one LF. Preserve punctuation and hyphenation. Keep direct
  section prose under the same rules without field labels.
- Preserve tables as aligned layout text with the page margin removed. Keep
  column spacing, empty cells and row breaks. In `CIS Controls:` require
  `Controls Version`, `Control`, `IG 1`, `IG 2`, `IG 3` in separate measured
  header bands, allowing `Controls` above `Version`. Assign the centered version
  and IG cells by the vertical span of the entire control cell. Retain the first
  header. Drop a repeated header only on a verified continuation in the same
  bands. A cross-page row must have a single owner. Reject crossing cells or
  unowned marks. Never duplicate these values into `notes`, `tables` or edges.

### Paragraphs

Join the wrapped lines of one paragraph with one space. Separate paragraphs with
two LF bytes. A page break alone never ends a paragraph. For two consecutive
prose lines on one page, where the second is not a list item:

| Blocks                                        | Gap up to the paragraph limit             | Larger gap    |
| --------------------------------------------- | ----------------------------------------- | ------------- |
| Same block, or the second continues the first | One paragraph                             | New paragraph |
| Unrelated blocks                              | Fail with `ambiguous benchmark paragraph` | New paragraph |

The gap runs from the bottom of the first line to the top of the second. The
limit is the edition's measured paragraph limit.

The reader can put a list marker and the item's text in separate BBox blocks.
The parser joins them into one line that has a fragment in each block. The next
line continues it when the next line's block is the block of the last fragment
and its BBox line index is one higher. Do not compare only the block of the
marker: that breaks the paragraph after its first line.

This rule sees blocks and gaps, not meaning. A nested item whose marker the list
check does not know joins its parent when it is the next line of the same block.
When a rule change moves a paragraph break, confirm each changed place on its
rendered page.

A pinned subhead and the
[OCI Audit subheading](frameworks-cis-oci.md#audit-subheading) keep their own
separation, which applies before this rule. The measured inline styles in the
Azure notes keep their own wrap rule. Test the marker in its own block and in
the text's block, a skipped line index, the paragraph limit and the next larger
gap, unrelated blocks on both sides of the limit, a following list item and a
page break.

### Controls and other blocks

Follow the [Controls row rules](frameworks-cis-controls-rows.md) for split
baselines and IG marks.

Keep a pinned
[subhead inside a field](frameworks-cis-profile-pins.md#subheads-inside-a-field)
as its own paragraph.

Join adjacent blocks of different types with two LF bytes. The
[chunker](frameworks-build.md#steps) splits the resulting body for retrieval
without changing the control boundary. No public assessment filter and no reuse
of Controls implementation groups for profile levels.

The body string alone does not keep the kind of a line. Return the kinds as
[text blocks](frameworks-text-blocks.md) from the same ownership pass.
