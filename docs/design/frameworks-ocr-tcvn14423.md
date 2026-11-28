# TCVN 14423:2025 OCR profile

The parser profile for the scanned TCVN 14423:2025 edition, read from the frozen
OCR text of [framework OCR](frameworks-ocr.md).

Use a dedicated parser ID for `tcvn14423` version `2025`. Promote
`tcvn/tcvn-14423-2025.pdf` to `text`/`pdf` and select it as `parse_source`.
Remove the hand transcription from the registry at cutover. Keep it as a private
review aid only. Follow the common
[licensed parser rules](frameworks-parsers.md#controls-and-guards) for source
order, direct text, lineage and public titles.

Use one state machine over ordered OCR pages. The profile pins the start and end
of each included region and distinguishes actual openings from the contents,
running headings, numeric list items and references. Recognize printed dotted
clause labels only in their region, assign the parent from the verified clause
path, carry continuation lines across pages, keep Vietnamese text verbatim apart
from deterministic wrap normalization, and reject missing or duplicate labels,
wrong parents and ambiguous continuations. Keep publisher headings only as
`title_original`. Handle annexes and tables only where the private profile
establishes their bounds, citation namespace and reading order. Fail on an
ambiguous required region or table; do not guess missing cells or abbreviate
body text to fit the parser. Reuse the common parser validation before joining
reviewed paraphrases.

Before enabling the parser, compare checked Vision text against the registered
pages locally. Verify region boundaries, annexes, tables, grammar,
continuations, citations, parents and body splits. Reconcile the seed titles
with the verified catalog and resolve missing or stale rows. Set
`expected_controls` from the review. Keep measurements, including local OCR
probes, and the
[private baseline](frameworks-parsers.md#private-acceptance-before-enabling-a-parser)
under `FRAMEWORKS_WORK_DIR`.
