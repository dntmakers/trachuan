# Research

Observations and experiments. Not project authority.

- [Bộ pháp điển as a taxonomy source](phap-dien-2026-11-08.md): what was
  verified on 2026-11-08.
- [Bộ pháp điển join coverage](phapdien-join-2026-11.md): seed coverage of the
  Vietnam corpus.
- [Dense embedding model for Vietnam](embedder-2026-11.md): model comparison,
  quantization, serving precision.
- [Hybrid retrieval](retrieval-hybrid-2026-11.md): evaluation proposal.
- [OAuth clients against aboutme](oauth-clients-2026-11.md): evidence for
  copying aboutme's OAuth server.
- [Singapore ingest comparison](sg-ingest-2026-12.md) records Vietnam refresh
  times, data reuse and the Singapore comparison method.
- [First VBPL ingest run](vbpl-ingest-2026-11.md): coverage against banhmi,
  throughput and gateway findings.
- [Hybrid retrieval baseline and model ablation](retrieval-hybrid-results-2026-11.md):
  local parity with banhmi and Vietnamese_Embedding_v2 under hybrid scoring.
- [Vietnam legal sources](vn-sources-2026-11.md): which sources to read and
  their priority.
- [Query embedder on an OCI A1 host](host-oci-a1-2026-11.md): first host latency
  and memory for the query recipe.
- [INT8 query embedding](query-int8-2026-11.md): four finalist models, INT8
  variants, quality and A1 latency.
- [Index baseline](index-baseline-2026-11.md): first chunk, embed, build and
  evaluation run on vn/20261110_2.
- [Query runtime: llama.cpp against ONNX Runtime](query-runtime-llamacpp-2026-11.md):
  A1 latency, recall and memory for GGUF variants and ONNX Runtime INT8.
- [Compact search results](compact-results-2026-11.md): serialized response size
  of compact and full presentation and the size gate.
- [Text inventory](vn-text-inventory-2026-11.md): what text the 562 documents
  without a tree carry in their fetch bundles, and the OCR workload.
- [OCR cross-check pilot](vn-ocr-check-2026-11.md): cost and findings of
  checking stored OCR text against PDF pages with Sonnet 5.5 and Opus 5.5, every
  item read against its page.
- [relationSQL at production size](relation-sql-explain-2026-11.md): plans and
  row counts for hit relation hydration on vn/20261111_4.
- [Clause and point parsing](vn-clause-parsing-2026-11.md): the clause and point
  grammar measured against source trees on vn/20261111_4.
- [VBPL attachment ETags](vbpl-etag-2026-11.md): ETag forms of every VBPL
  attachment and how they match stored copies, 2026-11-12.
- [Source trees with heading-only articles](vn-heading-only-trees-2026-11.md):
  707 trees with heading-only articles against their transcriptions on
  vn/20261112_2.
- [Validity review queue](vn-validity-review-2026-11.md): queue counts on
  `vn/20261114_5` and the small-kind review.
- [compliary survey](compliary-survey-2026-11.md): what the archived framework
  corpus held, how it gated licensed text, and the text layer of each private
  document.
- [Licensed framework parser measurements](frameworks-parsers-2026-11.md).
- [Write-path detection and reviewed inputs](write-path-findings-2026-11.md):
  what the pipeline detects and applies today, and four defects it missed.
- [Text detector inputs](detector-inputs-2026-11.md): OCR item locations and
  tree/transcription threshold counts on `vn/20261121_1`.
