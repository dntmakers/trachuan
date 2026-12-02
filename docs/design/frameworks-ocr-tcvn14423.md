# TCVN 14423:2025 OCR profile

## Private review gate

Follow the
[private parser acceptance sequence](frameworks-parsers.md#private-acceptance-before-enabling-a-parser)
with `corpus frameworks ocr acceptance tcvn14423 2025`. Compare the resolved
reading with the registered PDF. Record the region bounds, citation and parent
rules, reading order and verified expected control count in the checked private
work directory.

## Enabled parser

The registry names the parser `tcvn14423-2025-ocr` for this edition and no
longer registers the transcription, which stays a private review aid. The
[registry rules](frameworks-ocr-freeze.md#registry-and-scan-eligibility) own the
entry's fields. The parser receives only a reading with a matching
[private approval](frameworks-ocr-approvals.md); a new reading needs a new
approval entry before the edition builds again.
