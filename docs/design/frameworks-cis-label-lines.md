# CIS Benchmarks label lines

This note adds to the
[field rules](frameworks-cis-benchmarks-fields.md#field-boundaries). It makes
the parser fail when a renamed, misspelt or new field label would otherwise
become prose of the field above it.

## Problem

A line owns a field only when its text, width, height, left edge and position
match one of the ten known labels. A label with another name has another width.
It then looks like an ordinary line that ends in a colon, and the recommendation
silently loses a field boundary. Most editions also print real prose of that
kind, such as procedure subheads, so the parser cannot refuse every such line.

Neither the pinned file nor the field-presence pin closes this. The file digest
proves which file was read, not that someone reviewed its labels. The
field-presence pin records a renamed required label as absent, and records a new
one not at all.

## Label style

Every known label in every bound edition is one proportional line, alone in its
BBox block, at the measured label height and left edge, with a minimum space
above and below. That space separates labels from most ordinary lines ending in
a colon.

Store two floors per edition, `before` and `after`, in points. `before` is the
smallest distance from the bottom of the previous owned line to the top of a
known label. `after` is the smallest distance from the bottom of a known label
to the top of the next owned line. Use only neighbors in the same node on the
same page; the node's title is not a neighbor. A missing neighbor meets its
floor.

Require every known label to meet both floors. A floor set too high therefore
fails, and a floor set too low only adds lines to review. A profile without
floors has zero floors, the strictest setting.

## Label-line pin

A label line is a line of a recommendation that:

- is proportional prose, not a known label or a list item;
- is alone in its BBox block, at the label height and left edge;
- ends in a colon;
- meets both floors.

Each edition pins its reviewed label lines with one lower-case SHA-256. Hash the
lines in document order without separators. Encode each as five unsigned
big-endian 32-bit integers: the zero-based node ordinal, the zero-based position
of the open field in the
[ordered label list](frameworks-cis-benchmarks-fields.md#field-boundaries), the
physical page, the Layout index and the BBox block. The hash covers positions
only. A label whose name the reader starts to misread appears at a new position,
so it changes the hash.

Compute the hash after the checklist and the main walk agree. Fail the whole
parse with `invalid benchmark label inventory` when:

- label lines exist and the profile has no pin;
- the hash differs from the pin;
- the profile has a pin and no label line exists;
- a known label is below a floor;
- the pin is not 64 lower-case hexadecimal characters, or a floor is negative or
  not finite. Check these two before reading any page.

The first case makes the review mandatory: an edition with an unreviewed label
line cannot be parsed. No error carries a position or text.

The OCI Audit subheading is a label line and is in the OCI hash. Its
[own rule](frameworks-cis-oci.md#audit-subheading) stays. Section text has no
fields, so it has no label lines.

## Misplaced known labels

Fail with `misplaced benchmark field label` when the whole text of a
proportional prose line equals a known label but the line does not own a field.
Apply this in every node, outside list items and the blocks that hold their
text. Literals and tables may contain such text. No bound edition needs an
exception.

## What the build cannot see

The build has no font data. It cannot flag a label that lacks its final colon,
shares a block with other text, lies off the label edge, or sits closer to its
neighbors than every known label. Cover these at binding with private font
evidence. All known labels use one bold font in every bound edition. List every
line set wholly in that font that is not a known label or heading, whatever its
shape, and review it with the label lines.

## Review

Before a pin is committed, a reviewer who neither measured the edition nor wrote
its profile opens the rendered page of every label line and every line from the
font list. Confirm that each belongs to the open field and is not a field label
of its own. Keep the list as `label-lines.json` with the private baseline:
citation, ordinal, open field, position, text, font result and review result.
One rejected or missing result blocks the binding. A real label found this way
is a defect in the field rules, not an entry to pin.

## Rejected alternatives

| Alternative                              | Reason                                                                                            |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------- |
| Refuse every unknown label-like line     | Most editions print such lines as real prose                                                      |
| Pin every colon line at the left edge    | Several times more lines to review, and no known label has the extra shapes                       |
| Read fonts in the build                  | Needs a second reader and new extraction recipes, and bold subheads would still need a pin        |
| Compare names with the known labels      | Finds a misspelling but not a new name                                                            |
| List the accepted wording in the profile | Puts publisher text in Git                                                                        |
| Extend the field-presence hash           | It is unset where no required label is missing, and mixing two reviews hides which of them failed |

## Revisions

A parser revision names the records that a binding emits for its source. Raise
it when any record changes. A change that can only turn a successful parse into
a failure keeps the revision, if a private replay proves that the records and
the recipe hash are byte-identical.

The label-line pin, the floors and the misplaced-label rule can only reject. The
[joined list line rule](frameworks-cis-benchmarks-fields.md#paragraphs) changes
the space between words in a few records of two editions.

| Edition                                                | Records   | Revision |
| ------------------------------------------------------ | --------- | -------- |
| GCP Foundation v5.0.1                                  | Change    | 3 to 4   |
| AWS Database v2.1.1                                    | Change    | 1 to 2   |
| AWS Foundations, OCI Foundations and Azure Foundations | Identical | Stays 2  |
| Azure AI and ML, Compute, Database and Storage         | Identical | Stays 1  |
| AWS Compute v2.0.1 and AWS Storage v1.0.1              | Identical | Stays 1  |

For the two changed editions compare the old and new records. Citation, kind,
parent, title and ordinal must be equal. Each changed body must contain the same
words in the same order and differ only where one paragraph break became one
space. Review every such place on its rendered page, then store a new private
baseline and recipe hash.

`readableParseBinding` keeps sealed recipes readable: GCP revision 4 also reads
1, 2 and 3, and AWS Database revision 2 also reads 1. Every other field must
still match. A fresh parse accepts only the current revision. Artifacts built
from an older revision of these two editions keep their release ID and are never
mixed with new records; a new release needs a fresh parse, recipe and embedding.

## Tests

Use invented pages only:

- a renamed, misspelt and new label, each without a pin and with the pin of the
  unchanged page;
- a reviewed label line that is accepted, then removed, repeated, moved to
  another field, node, page or Layout index;
- a pin with no label line, a malformed pin, and a pin from another edition;
- each floor at its value and at the next smaller and larger distance, for a
  known label and for a label line, and lines at the top and bottom of a page;
- a list item, a literal, a table cell, a section line, a line in a larger block
  and a line without a colon, none of which is a label line;
- a known label name on a later line of a block, in a list item, in a literal
  and in section text.

One loop over all bindings requires positive floors and rejects each profile
with its pin removed or changed.
