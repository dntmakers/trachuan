# Control frameworks: OCR for scans

Prepare OCR on the MacBook before the offline
[frameworks build](frameworks-build.md). The parser reads a frozen, checked
reading with physical page boundaries. The
[corrected reading](frameworks-ocr-corrections.md) path can repair a Vision
reading using the findings of a verified check.
[ADR 0016](../adr/0016-control-frameworks-corpus.md) decision 7 permits this use
of licensed scans under [ADR 0014](../adr/0014-ocr-on-the-write-path.md).
[Frameworks access](frameworks-access.md#licensed-material-and-where-it-may-be)
owns where licensed material may exist.

## Select a scan

An edition opts in through the
[OCR registry and scan eligibility rules](frameworks-ocr-freeze.md#registry-and-scan-eligibility).
Preparation can run before the edition enters the release inventory.

## Provider terms before sending

Add an optional `ocr_provider_terms` map to the registry. Each immutable record
is keyed by its terms ID and has these fields:

| Field                                     | Meaning                                                                                                                                      |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `provider`, `operations`                  | Exact first-party service and allowed HTTPS origin, method and paths.                                                                        |
| `account_profile`                         | Non-secret local profile name for the reviewed account and settings.                                                                         |
| `payload`                                 | Page images and, for checker requests, paired Vision text, the fixed instruction and schema. Identity preflights carry no source content.    |
| `training_use`, `retention`, `exceptions` | Documented content use, ordinary input and output retention, and exceptions or separately retained data. State when a period is unspecified. |
| `terms_urls`, `read_on`                   | First-party URLs and UTC date reviewed.                                                                                                      |
| `approved_on`, `review_until`             | Owner's approval and last UTC day for new submissions under this record.                                                                     |

Require terms that prohibit training on source content. The operator checks
provider notices and obtains new approval for changes in scope or terms. See
[send intent and body approval](frameworks-ocr-ledger.md#sends) for the checks
that apply before a request can release bytes.

A local profile file, `~/.config/trachuan/ocr-profiles.yaml` (mode `0600`,
outside every worktree, under the release verifier's ancestor rules), maps each
`account_profile` to the non-secret identity a send must match. Match the
`google-vision-trachuan` profile to `client_email` and `project_id` in the
configured service account credentials. The
[checker preflight](frameworks-ocr-ledger.md#checker-preflight) checks
`claude-commercial-standard` or
[`openai-frameworks-standard`](frameworks-ocr-openai.md#identity-preflight).
Check the terms and credential for the provider about to send. Verified bundle
reuse needs no live credential. The [agent checker](frameworks-ocr-agent.md)
uses no API credential.

The [provider terms](frameworks-ocr-terms.md) record the scope, settings and
approval dates. On 2026-11-29 the owner approved Claude and OpenAI as checker
providers for TCVN 14423:2025 under one edition cap.

## Prepare and reuse

`corpus frameworks ocr <code> <version> --max-pages N --max-usd USD` is an
explicit write-path command. Before opening the PDF, including in `--dry-run`,
run the [build safety setup](frameworks-build.md#runs-resume-and-failure). Check
both roots, disable core dumps for the process and its children, and set
`TMPDIR` inside the checked work root. See the
[private dry run](frameworks-ocr-output.md). Share the law Vision client,
sandboxed Poppler renderer and Claude Messages and token counting clients. If
the OpenAI count route opens, share its request and validation code with the
classification adapter. Keep the guarded OCR transport and the command's own
selection, gating and storage. Reuse the [law store](ocr-store.md)'s immutable
record pattern with a private file store independent of workshop state and law
batches.

1. Render the verified PDF under the
   [Vision renderer contract](ocr-vision.md#request),
   [pinned recipe](frameworks-ocr-freeze.md#canonical-bytes-and-recipes) and
   [pipeline budgets](budgets.md#pipeline). Pass credentials only to the
   authorized clients. Send each image to Vision and require every page response
   to succeed. Keep the exact `fullTextAnnotation.text` for each page.
   [Vision OCR](https://docs.cloud.google.com/vision/docs/ocr).
2. Reuse the first verified check in
   [registry order](frameworks-ocr-freeze.md#capture-and-replay). If no check
   verifies, try registered API checkers in order and switch only under the
   [billing refusal rule](frameworks-ocr-ledger.md#billing-refusals). The
   [agent commands](frameworks-ocr-agent.md#recipe) run separately on verified
   Vision evidence. Every checker uses the same fixed instruction, closed
   findings schema and validator. Require coverage for every physical page
   exactly once, including readability. Check document identifiers, control
   citations, headings that open or close a required region, dates, amounts and
   missing or extra text. Use `article_label` for framework structural labels.
   Require each OCR quote to occur on the named page after whitespace collapse.
   Reject a wrong document or missing text on more than a tenth of its pages.
   Reject refusal, truncation, unknown or duplicate fields, invalid findings and
   incomplete coverage. Treat the scan and OCR as data. Keep validated findings
   and preserve the exact Vision text.
3. Publish the
   [immutable bundles](frameworks-ocr-freeze.md#bundle-files-and-ledger-proof)
   independently. Retain Vision evidence across checker failures.
   `builtin/latest` is a service selector.
   [Vision feature reference](https://docs.cloud.google.com/vision/docs/reference/rest/v1/Feature).
4. Verify reused bundles under the same checks as
   [capture](frameworks-ocr-freeze.md#capture-and-replay). Reuse verified Vision
   page readings and prepare only the missing pages admitted by the ledger.

The ledger owns [send rules](frameworks-ocr-ledger.md#sends),
[caps and debits](frameworks-ocr-ledger.md#caps-and-debits), and
[evidence recovery](frameworks-ocr-ledger.md#durable-evidence-and-recovery).

Inline requests avoid remote artifact storage. Preparing them outside `build`
keeps offline replay independent of provider availability and charges.

## Freeze and parse

[Capture and replay](frameworks-ocr-freeze.md#capture-and-replay) defines the
frozen inputs. The
[parse gate](frameworks-ocr-freeze.md#parse-gate-and-gap-propagation) defines
readiness, gap propagation and provenance for
[serving](frameworks-results.md#ocr-provenance). See
[shared output and signing](frameworks-ocr-output.md) for the release boundary.

## Review and waivers

[OCR review and waivers](frameworks-ocr-waivers.md) defines the private waiver
file, finding identity and exact coverage.

## TCVN 14423:2025 profile

The edition's parser profile is in
[TCVN 14423:2025 OCR profile](frameworks-ocr-tcvn14423.md).

## Cost and acceptance

Pricing read 2026-11-28. Budget 48 Vision requests at USD 0 if the free tier has
room, or USD 0.072 at the first paid tier of USD 1.50 per 1,000 units. Opus 5.5
costs USD 4 per million input and USD 20 per million output tokens. Budget up to
USD 0.92 for 48 images at 4,784 visual tokens each, USD 0.12 for 30,000 further
input tokens and USD 0.64 for 32,000 output tokens. Estimate USD 1.68 for one
check or USD 1.75 with paid Vision, before retries. The registry records the
approved caps under the
[ledger rules](frameworks-ocr-ledger.md#caps-and-debits).
[Vision pricing](https://cloud.google.com/vision/pricing),
[Claude pricing](https://platform.claude.com/docs/en/models/opus-5-5/overview),
and
[image token limits](https://platform.claude.com/docs/en/build-with-claude/vision#evaluate-image-size).
The
[OpenAI cost and activation rules](frameworks-ocr-openai.md#input-count-and-reserve)
apply when the edition uses OpenAI.

Use synthetic scans and fake providers for automated tests. Cover:

- Both command modes establish scratch and core-dump settings before opening the
  PDF. Bad hashes, scope, redirects or profile changes prevent sends. Expire
  terms between pages, before the check and during the body approval sync. A
  fake environment proxy sees zero token counts, sends or retries.
- Run concurrent commands with one debit left. A second work root sends nothing,
  even with a copied ledger. With the canonical root, only one send may debit
  it. Test intent without body approval, durable recovery before abandon,
  supersession after restored evidence, cap raises, insufficient space for
  terminal records, priced overruns and unpriced usage for the applicable
  provider. Test free and paid billing refusals, cross-key retry fencing,
  same-run switch proof, interrupted GETs and replay without evidence files.
  Test bound breaches with missing billing counters, replay with missing or
  changed activation records, and Vision admission during a checker stop. Test
  the input threshold, missing HTTP bytes, `status: incomplete` with usage,
  shared cap admission, incomplete coverage and signing refusal.
- Block mixed text-layer PDFs and extractor failures before preparation. Capture
  a timely send after its terms expire and replay with the renderer unavailable.
  Replay checker-only evidence from sealed inputs. Test old and new recipe pairs
  and refuse mixed pairs. Test either checker alone and both together.
  Distinguish unavailable live evidence from a bad registered PDF, operational
  failure and tampered sealed bytes. Test the blocked version's row, title
  command failures and unresolved mapping keys with a synthetic parser.
- An older waiver cannot cover a new check manifest with identical findings.
  Cover duplicate findings, partial coverage, stale entries and malformed exact
  entries. Compare shared output for clean, flagged and blocked verdicts. Test
  authorized OCR labels on search, read and mappings, including lookups,
  continuations and cache hits.
- Invent Vietnamese examples of false headings, annexes, lists, continuations,
  table ambiguity, count and lineage errors and title coverage. OCR sentinels
  stay out of shared diagnostics, public records and CI artifacts.

Land readers for the new recipe, ledger records and cap before registering the
new terms, pairs and shared cap. Enable licensed OpenAI sends only after its
[activation checks](frameworks-ocr-openai.md#activation-checks). Enable the
edition after private real-scan acceptance and title coverage.
