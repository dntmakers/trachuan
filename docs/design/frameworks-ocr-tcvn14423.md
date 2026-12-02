# TCVN 14423:2025 OCR profile

## Private review gate

Follow the
[private parser acceptance sequence](frameworks-parsers.md#private-acceptance-before-enabling-a-parser)
with `corpus frameworks ocr acceptance tcvn14423 2025`. Compare the resolved
reading with the registered PDF. Record the region bounds, citation and parent
rules, reading order and verified expected control count in the checked private
work directory.

At the registry enablement step, enable the dedicated parser, promote the
registered PDF to `text`/`pdf`, set `parse_source` and `expected_controls`, and
remove the transcription from the registry. Keep it as a private review aid.
