# Framework OCR OpenAI checker

The OpenAI checker reads the same frozen Vision pages and applies the same
instruction, closed findings schema and coverage rules as Claude. The
[framework OCR ledger](frameworks-ocr-ledger.md) owns the shared edition cap and
provider switching. OpenAI references on this page were read on 2026-11-29.

## Recipe and request

Use `gpt-6-astra/high/framework-ocr-check-2`. OpenAI documents this snapshot's
image token limits and supports text and image input, Structured Outputs and
`high` reasoning. Pin the exact model ID and require it in the response.
Revisions need a reviewed recipe. Review GPT-6.2 Astra as a new recipe once
OpenAI publishes its image accounting. Replay uses the frozen result.
[Model and snapshot](https://developers.openai.com/api/docs/models/gpt-6-astra),
[image sizing](https://developers.openai.com/api/docs/guides/images-vision#model-sizing-behavior).

Use the ordered keys and canonical encoding in
[Canonical bytes and recipes](frameworks-ocr-freeze.md#canonical-bytes-and-recipes).
Set the fields below. Inherit `request_mode`, the instruction and schema
versions and digests, `result_version` and `validator_version` from v1.

| Keys in v1 order                                                     | OpenAI values                                                                                           |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `schema_version`, `id`                                               | `2`, `gpt-6-astra/high/framework-ocr-check-2`                                                           |
| `endpoint`, `count_endpoint`, `api_version`                          | `https://api.openai.com/v1/responses`, `https://api.openai.com/v1/responses/input_tokens`, empty string |
| `model`, `effort`, `thinking`, `context_tokens`, `max_output_tokens` | `gpt-6-astra`, `high`, `reasoning-effort`, `1050000`, `32000`                                           |
| `request_version`                                                    | `2`                                                                                                     |

Append keys in order: `image_detail` (`high`), `max_input_tokens` (`244800`),
`max_wire_bytes` (`100000000`), `service_tier` (`default`), `price_version`
(`openai-standard-2026-11-29`), `count_enabled` (`false`), `image_tokens_max`
(`3001`), `image_headroom_percent` (`1`), `input_framing_min_tokens` (`16384`)
and `input_framing_multiplier` (`4`), followed by `vision_text_bytes_per_token`
(`2`). Use integers for numeric fields.

Put the exact `Instruction` in one `developer` message. Use one `user` message
with alternating `input_image` JPEG data URLs and `input_text` page readings in
physical order. Set every image to `detail: high`. Send `text.format` with
`type: json_schema`, `name: framework_ocr_check`, `strict: true` and the exact
shared `Schema`. Set `reasoning.effort: high`, `max_output_tokens: 32000`,
`store: false`, `truncation: disabled` and `service_tier: default`. Use
`prompt_cache_options: {mode: explicit, ttl: 30m}` with no breakpoints or
prewarm. Use a foreground, nonstreaming request without tools or stored state.
Apply the existing per-page bounds and reject either encoded request above
100,000,000 bytes. Send each frozen JPEG intact. Refuse input truncation or
splitting. Output limits include reasoning and visible tokens.
[Responses](https://developers.openai.com/api/reference/resources/responses/methods/create),
[structured schemas](https://developers.openai.com/api/docs/guides/structured-outputs#supported-schemas),
[image limits](https://developers.openai.com/api/docs/guides/images-vision#image-input-requirements),
[cache boundaries](https://developers.openai.com/api/docs/guides/prompt-caching#how-prefix-matching-works),
[output accounting](https://developers.openai.com/api/docs/guides/token-counting#understand-output-token-counts).

Accept one completed assistant message with one `output_text` JSON value in a
`completed` response. Allow reasoning items as provider metadata. Reject
refusals, other output items and a final `status: incomplete`, including an
output ceiling stop. On a fully received HTTP response, settle any reported
usage under [Evidence and usage](#evidence-and-usage). A priced
`status: incomplete` response closes as `invalid_result` and supplies no check.
Validate findings before publishing.
[Structured Outputs](https://developers.openai.com/api/docs/guides/structured-outputs).

## Identity preflight

The private `openai-frameworks-standard` profile records `organization_id` and
`project_id`. The operator checks the reviewed project settings and supplies its
user-owned project key in `OPENAI_API_KEY`. Before each source-bearing request,
send `GET https://api.openai.com/v1/models/gpt-6-astra` with an empty body,
using the same bearer key and explicit `OpenAI-Organization` and
`OpenAI-Project` request headers as both POSTs. Require HTTP 200, the exact
model `id`, and one `openai-organization` response header matching the profile.
Reject a present `openai-project` header unless it occurs once and matches the
profile. OpenAI documents project routing through the request header. Its model
reference and response header list give no documented project ID in the
response. Verify project routing with the scoped key and the
[activation checks](#activation-checks). The GET performs no generation.
[Project keys](https://developers.openai.com/api/docs/guides/api-keys),
[authentication](https://developers.openai.com/api/reference/overview#authentication),
[response headers](https://developers.openai.com/api/reference/overview#debugging-requests),
[model lookup](https://developers.openai.com/api/reference/resources/models/methods/retrieve).

## Input count and reserve

Keep `POST /v1/responses/input_tokens` disabled until OpenAI supplies
first-party pricing for that endpoint. A content-free usage sample cannot
establish that price. If enabled by a reviewed recipe, derive the count body
from the create body's `model`, `input`, `text`, `reasoning` and `truncation`.
Require HTTP 200 and a complete `response.input_tokens` with a positive count at
most 272,000. Audit and approve the count as a separate send. Bind its send ID,
both body digests, input digest and exact count to the synced receipt and
generation debit. If the count has a fee, reserve and reconcile it under the
same edition cap before enabling the route. A billable count cannot trigger
automatic switching.
[Token counting](https://developers.openai.com/api/docs/guides/token-counting),
[count reference](https://developers.openai.com/api/reference/resources/responses/subresources/input_tokens/methods/count).

For each run, compute `N × ceil(3001 × 1.01) + I + S + ceil(V / 2) + F` from the
verified Vision bundle. `N` is its JPEG count. `I` and `S` are the exact
instruction and schema byte lengths, each counted at one token per byte. `V` is
the exact combined UTF-8 byte length of its page text. `F` is
`max(16384, 4 × measured_framing_tokens)` from the
[synthetic activation run](#activation-checks).

The Vision adapter targets 200 dpi and caps both sides at 3,000 px. GPT-6 Astra
`high` resizes to at most 2,500 32 × 32 px patches with a 1.2× multiplier. Allow
one token above 3,000 for rounding, then 1% headroom rounded up to 3,032 tokens
per page. At the ordinary rate, an image at the documented maximum including
rounding costs USD 0.03001 before other input.
[Vision JPEG adapter](../../apps/corpus/internal/ocrcheck/jpeg.go),
[image sizing](https://developers.openai.com/api/docs/guides/images-vision#model-sizing-behavior),
[image accounting](https://developers.openai.com/api/docs/guides/images-vision#calculating-costs).

Require a bound of at most 244,800 tokens, 10% below the 272,000 short-context
threshold. Keep the route closed for the run if the bound, renderer limits or
activation measurement fails. Compute the real bound at admission and keep it
under the private OCR work root. The debit binds `recipe_sha256`,
`activation_sha256`, `image_count`, `vision_text_bytes`, `admitted_input_tokens`
and `create_body_sha256`, plus the existing page-pair digest. Keep these
measurements private. Use checked integer arithmetic and the recipe's limits.

For an invented edition with 10 images, 20,000 page text bytes, a 1,000-byte
instruction, a 1,000-byte schema and the framing floor, the bound is
`30320 + 1000 + 1000 + 10000 + 16384 = 58704` tokens.

Accented Vietnamese characters often need multiple UTF-8 bytes. OpenAI's rough
guide of four characters per token applies to English, and the ratio varies by
language and text. Two UTF-8 bytes per token is a measured admission assumption
for this recipe. OpenAI guarantees neither that ratio nor a framing ceiling. The
real input total can exceed the bound despite the activation measurements and
margin.
[Token estimates](https://developers.openai.com/api/docs/guides/advanced-usage#managing-tokens),
[input formatting](https://developers.openai.com/api/docs/guides/token-counting).

| Standard USD per million tokens | Ordinary input | Cached input | 30m write | 12h write | Output |
| ------------------------------- | -------------: | -----------: | --------: | --------: | -----: |
| At most 272,000 input tokens    |          10.00 |         1.00 |     12.50 |     25.00 |  50.00 |
| Over 272,000 input tokens       |          20.00 |         2.00 |     25.00 |     50.00 |  75.00 |

Long-context rates apply to the full request. Admit only Standard short context
with explicit-only caching and no breakpoints or prewarm. Reserve
`10 × admitted_input_bound + 50 × 32000` micro-USD. The maximum at the admission
ceiling is USD 4.048. The invented edition above reserves USD 2.18704. Keep the
count route closed.
[Standard pricing](https://developers.openai.com/api/docs/pricing#standard-pricing-data),
[cache pricing](https://developers.openai.com/api/docs/guides/prompt-caching#cache-lifetime).

## Evidence and usage

OpenAI checker evidence v2 keeps the existing ordered fields and replaces
`usage` with an ordered object: `input_tokens`, `cached_tokens`,
`ttl_30m_tokens`, `ttl_12h_tokens`, `output_tokens`, `reasoning_tokens`,
`total_tokens`, `model`, `service_tier`, `price_version`. Final usage requires
nonnegative integer counts and consistent totals. Cached reads and writes are
disjoint and included in input. Require the two write buckets to sum to
`input_tokens_details.cache_write_tokens`. If the split is absent, zero writes
can be inferred only from an explicit zero write total. Nonzero writes need the
split or bound request and returned options proving the only applicable write
lifetime. Reasoning is included in `output_tokens`. Price ordinary input as the
residual and price each cache bucket and output once. Round up to whole
micro-USD once per charge. Persist the closed meter fields and validated result
or failure, without the raw provider response or credentials.
[Cache accounting](https://developers.openai.com/api/docs/guides/prompt-caching#monitor-cache-performance),
[output accounting](https://developers.openai.com/api/docs/guides/token-counting#understand-output-token-counts).

Invalidate the result for a model or tier mismatch, an input count mismatch when
a count was used, usage above the admitted input bound or output ceiling, or a
cache write outside the recipe. Settle the full charge when usage and approved
rates establish a price. After anchoring and publishing the evidence, append
`complete` with the closed usage object above and the common ID, time, evidence
digest, cost and failure. Omit the legacy top-level token counters. Replay
recomputes cost from the pinned rates and compares the closed usage with the
evidence when present. Loss of the file keeps the recorded charge and
invalidates the result.

From a fully received response, validate `input_tokens` independently of cache
and output counters. If it exceeds the admitted bound or confirms long-context
billing, sync an `input_bound_breach` record before the evidence anchor or
terminal record. The record has `id` (attempt ID), `parent` (checker send ID),
`at`, `input_tokens` and `reason`. Use `input_bound_exceeded` at or below
272,000 tokens, or `long_context` above that threshold. Require a valid
nonnegative integer, matching recipe debit, same-run approved send and one
breach record per attempt. Record no raw response. Replay validates these
bindings and rebuilds both stops from the breach record even if there is no
terminal record or the evidence file is missing.

Price long context at its own rates. `complete` must agree with any prior breach
record. Require that record if the terminal counters show a breach. A priced
breach ends as `overrun` even if the charge fits the reserve. If pricing fails,
end as `unpriced` and retain the full reserve. Both outcomes refuse the result.
The breach stops checker sends for that edition and PDF until
[private approval](frameworks-ocr-ledger.md#private-overrun-approval). It also
disables the exact recipe across editions pending recipe review. Private overrun
approval lifts only the edition stop. A charge above the reserve also ends as
`overrun`.

For a complete response that cannot be priced, use a distinct closed v2 file.
Its ordered keys are `version` (`2`), `attempt`, `check_key`, `input_sha256`,
`failure` (`unpriced_usage`) and `reason` (`missing_usage`, `invalid_usage` or
`unsupported_price`). Anchor and publish it, then append `unpriced` bound to its
digest. Keep the full reserve. No findings, counters or cost appear in this
shape. A lost or byte-incomplete HTTP response follows `uncertain` and supplies
no evidence file. A generating billing refusal follows the ledger's
[billing refusal rule](frameworks-ocr-ledger.md#billing-refusals).

## Activation checks

Activation requests use the checker’s direct guarded transport and fixed
endpoints. They send only synthetic content, write no ledger records and charge
no edition cap. Measurement requests set `max_output_tokens` to 16 and read only
usage. The framing request is the largest-shape cache-write check. Image delta
and small-print results are printed, not recorded.

Before sending licensed content, use synthetic inputs in the chosen project to
verify model access, profile headers and wrong-project rejection. Measure the
input token delta with and without one renderer-sized synthetic JPEG. Record the
model, detail, dimensions and delta. Confirm readable Vietnamese small print and
no cache writes on a synthetic request of the largest allowed shape.

Measure framing with the pinned instruction, schema and request settings, and
the same page-pair count as the intended run. Use tiny synthetic JPEGs and
minimal synthetic page texts. Take the returned total input tokens as the
framing measurement, including the tiny inputs and fixed instruction and schema
for headroom. Record and bind the exact recipe, profile, pair count, synthetic
request digest and usage in a private activation record. In the same run,
compare same-shape generation requests with and without representative public
Vietnamese text in the text blocks. Include identifiers and tables typical of
the OCR input. Divide the added UTF-8 byte count by the positive input-token
delta. Record the byte count and both token totals. Refuse activation if the
ratio is below 2, the delta is nonpositive, or usage is missing. A request shape
without a matching activation record cannot send. Keep the count route closed.
[OpenAI terms](frameworks-ocr-terms.md).

### Activation record and replay

Use canonical JSON and store the immutable activation record at
`ocr/activation/<sha256>.json` in the checked private work root. Limit the
record to 1 MiB. Store only `schema_version` (`1`), `recipe_sha256`,
`account_profile`, `identity_sha256`, `page_count`, `framing_request_sha256`,
`framing_input_tokens`, `text_added_bytes`, `text_baseline_input_tokens`,
`text_sample_input_tokens` in that order. Require valid digests, the reviewed
profile and positive tested counts. Validate the token delta and the
bytes-per-token gate from the stored integers. `identity_sha256` hashes the
canonical object with ordered keys `organization_id`, `project_id` of the
verified preflight snapshot; a live prepare uses a record only when it equals
the current preflight snapshot's hash. Store no credentials or request content.
Check the other activation conditions before publication.

Capture seals every activation record named by a debit in the frozen ledger
prefix, at the same path relative to the snapshot. Verify the content hash,
canonical shape, recipe, profile and page count. Replay recomputes the bound and
reservation from each debit's sealed image and text counts, the exact pinned
instruction and schema bytes, and the sealed activation measurement. For a
selected check, verify the debit counts and input binding directly from its
sealed Vision JPEGs and page texts before recomputing. A missing record or
mismatch fails replay. Live activation settings carry no authority in replay.
