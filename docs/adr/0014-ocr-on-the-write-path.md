# ADR 0014: OCR on the write path

Status: accepted (owner decision 2026-11-11).

## Context

314 of the 562 documents without a source tree have text only in a PDF, most of
them scans or PDFs with an unusable text layer, about 10,500 pages; 263 are
consolidated texts, the current reading of amended State Bank rules
([inventory](../research/vn-text-inventory-2026-11.md)). Without OCR they cannot
be found. banhmi, the predecessor, read the same files with Google Cloud Vision
and kept the output; its cache holds OCR text keyed by the PDF's SHA-256 for 266
of those documents. [ADR 0001](0001-reuse-banhmi-data-only.md) lets trachuan
reuse banhmi's data, not its code.
[ADR 0002](0002-evidence-only-vietnamese-queries.md) forbids models on the
serving path only.

## Decision

1. OCR runs on the write path only (the corpus pipeline on the MacBook), never
   on the host and never at query time.
2. The engine is Google Cloud Vision document text detection. Output is stored
   in an OCR store keyed by the PDF's SHA-256 with engine, version and request
   time. banhmi's stored Google Vision output is imported into the store as data
   when the file hash matches (engine `vision-ocr/builtin-latest`, origin
   `banhmi`); only PDFs absent from the store are sent to the service, except a
   run PDF the operator names to compare engines
   ([fresh OCR requests](../design/ocr-vision.md#command)).
3. Every OCR text gets a cross-check before it is used: a hosted language model
   (Claude or an OpenAI model, chosen by the owner) reads the page images with
   the OCR text and reports disagreements in document numbers, dates, article
   labels and amounts. Disagreements are stored with the text, set the gap
   `ocr_flagged` on the document and enter a review file; the model never
   rewrites the stored text. An OCR text is usable only with a completed check
   covering every page: no check, a timeout, a partial or a malformed result
   leaves the document `needs_ocr` and unindexed, never clean. This applies to
   text reused from banhmi as well.
4. OCR text ships as citable evidence, marked `text_source = ocr` on every
   result, under the fail-closed parsing of
   [text extraction](../design/text-extraction.md).
5. Legal text of public documents is the only content sent to either service. No
   user question or personal data is sent.

## Consequences

- Cost. Vision lists the first 1,000 units a month free and 1.50 USD per 1,000
  pages after that ([pricing](https://cloud.google.com/vision/pricing), read
  2026-11-11). Fresh OCR after reuse was measured at 48 documents and 1,342
  pages, about 0.51 USD. The cross-check reads every OCR page, including the
  reused ones (about 10,500 pages); its cost depends on the model the owner
  picks and is measured on a 100-page sample before the full pass.
- Credentials for both services live on the MacBook outside the repository and
  are named by environment variables in the runbook; the pipeline fails closed
  when they are absent. Importing banhmi output needs no credential; checking it
  needs the model credential once, after which the stored check record is
  reused.
- A new engine or model version is a new store entry, never an overwrite, so a
  release can always name the OCR reading it was built from.
- Risks kept visible: OCR misreads of numbers and dates; the cross-check and the
  planned user report feature are the two controls, and manual corrections the
  repair.

## Alternatives

- Local engines (Apple Vision, Tesseract `vie`): no cost and no data leaves the
  machine, but unmeasured accuracy on Vietnamese legal scans; the owner chose
  the engine banhmi already proved on these files.
- Reading PDF text layers: 203 measured layers are garbage and only 23 are good;
  not worth a second parser. Superseded on 2026-11-11, see History.

## History

- 2026-11-11: accepted. The owner trusts Google OCR checked by a second model
  and allows OCR text as citable evidence.
- 2026-11-11: the owner decided to prefer a PDF's own text layer and use OCR
  only when that text fails a gate ([PDF text layer](../design/pdf-text.md)); a
  scan with an embedded text layer still goes to OCR. Decided, scheduled after
  the OCR path; at most 13 of the 314 PDF-only documents qualify.
- 2026-11-12: the fresh client may re-read a named run PDF that already has
  imported text, to compare engines; the new reading is stored under its own
  engine id and replaces nothing. Recorded with the client design; the first
  comparison read three PDFs.
- 2026-11-15: [ADR 0016](0016-control-frameworks-corpus.md) adds one exception
  to "only public legal text reaches the providers": the owner's licensed
  framework scans, sent only after the providers' data-use terms are recorded in
  the framework registry.
- 2026-12-01: [ADR 0016](0016-control-frameworks-corpus.md) lets a coding agent
  correct the Vision text of licensed framework scans where a verified check
  reported a discrepancy; the law corpus keeps point 3 unchanged.
- 2026-12-02: [ADR 0016](0016-control-frameworks-corpus.md) extends the
  framework correction exception to verified corrected readings.
