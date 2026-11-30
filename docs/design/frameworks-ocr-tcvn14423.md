# TCVN 14423:2025 OCR profile

## Private review gate

Run `corpus frameworks ocr acceptance tcvn14423 2025` while the parser is
disabled. Compare the temporary
[resolved OCR reading](frameworks-ocr-acceptance.md) with the registered PDF.
Record the region bounds, citation and parent grammar, reading order and
verified expected control count in the checked private work directory. Resolve
title coverage as part of the review. Follow the
[private parser acceptance rules](frameworks-parsers.md#private-acceptance-before-enabling-a-parser).

Only after approval enable the dedicated parser, promote the registered PDF to
`text`/`pdf`, set `parse_source` and `expected_controls`, and remove the
transcription from the registry. Keep the transcription only as a private review
aid. The public profile records the review gate. The private review holds the
edition's parsing details.
