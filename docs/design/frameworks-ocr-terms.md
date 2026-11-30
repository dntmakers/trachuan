# Framework OCR provider terms

The public terms behind the `ocr_provider_terms` records in
[framework OCR](frameworks-ocr.md#provider-terms-before-sending). A change in
these terms needs a new record and a new owner approval.

The operator verifies the settings of the credentials selected for OCR. Google
and Claude terms were read and approved on 2026-11-28. Both records allow new
sends through 2027-02-28 UTC.

- **Google Cloud Vision**
  `POST https://vision.googleapis.com/v1/images:annotate`. Google uses the
  content only to provide Vision and does not train on it. Synchronous image
  data is processed in memory without disk persistence. Google temporarily logs
  request metadata, such as time and size, with no period stated in its FAQ. The
  FAQ gives a few hours as a failsafe TTL for images in asynchronous operations;
  this design uses synchronous requests with inline JPEGs and inline results.
  [Data use](https://docs.cloud.google.com/vision/docs/data-usage) and
  [endpoint](https://docs.cloud.google.com/vision/docs/reference/rest/v1/images/annotate).
- **Claude API** direct commercial `POST https://api.anthropic.com/v1/messages`
  and `/v1/messages/count_tokens`. The Commercial Terms prohibit training on
  customer inputs and outputs. Under standard API retention, Anthropic deletes
  inputs and outputs within 30 days of receipt or generation, subject to
  different agreement or feature terms, Usage Policy enforcement and legal
  requirements. Anthropic can keep flagged inputs and outputs up to two years
  and trust and safety classification scores up to seven years. Under a
  separately enabled Legacy Zero Data Retention agreement, eligible Messages and
  Token Counting requests have no prompt or response storage at rest after the
  response, subject to safety and legal exceptions. The fixed structured output
  schema can be cached for up to 24 hours after last use and contains no source
  content. Do not submit feedback with licensed material. Keep the request
  inline, without caching, tools, batch, Files API or other stateful features.
  [Commercial Terms § B](https://www.anthropic.com/legal/commercial-terms),
  [commercial retention](https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-my-organization-s-data),
  [API retention](https://platform.claude.com/docs/en/manage-claude/api-and-data-retention),
  and
  [token counting](https://platform.claude.com/docs/en/build-with-claude/token-counting).
- **OpenAI API** (`openai-api-standard-2026-11-29`, provider `openai`, profile
  `openai-frameworks-standard`). Allow only `POST /v1/responses`,
  `POST /v1/responses/input_tokens` and `GET /v1/models/gpt-6-astra` on
  `https://api.openai.com`. The POSTs carry inline JPEGs, their Vision text and
  the fixed instruction and schema. The GET has an empty body. The count route
  is disabled pending
  [first-party pricing](frameworks-ocr-openai.md#input-count-and-reserve).
  OpenAI does not use API inputs or outputs to train its models unless the
  customer opts in. Verify that project data sharing is off and send no licensed
  feedback. Use foreground Responses with `store: false` to omit ordinary stored
  response state. Default abuse logs may retain inputs, outputs and derived
  metadata for up to 30 days. Law or protection against harm may extend that
  period. Responses is eligible for Zero Data Retention with prior OpenAI
  approval and account configuration. This profile uses standard retention. The
  public retention table gives no separate retention period or eligibility entry
  for the count route. Potential CSAM images can be kept for manual review even
  under Zero Data Retention. OpenAI gives no deletion deadline for those images.
  Cached encrypted tensors can persist up to 24 hours. Terms read and approved
  2026-11-29. Review expires after 2027-02-28 UTC.
  [Data controls](https://developers.openai.com/api/docs/guides/your-data),
  [prompt caching](https://developers.openai.com/api/docs/guides/prompt-caching),
  [Responses](https://developers.openai.com/api/reference/resources/responses/methods/create),
  [input counting](https://developers.openai.com/api/reference/resources/responses/subresources/input_tokens/methods/count),
  [model lookup](https://developers.openai.com/api/reference/resources/models/methods/retrieve).
- **Coding agents** (`coding-agents-2026-11-30`, provider `coding-agents`). The
  owner's primary Claude Code session dispatches the `sol` subagent, which reads
  one batch's JPEGs, exact Vision text, instruction, schema and edition identity
  and writes its reply locally. The record has `operations: []`: our commands
  make no HTTP request. Content reaches OpenAI through the subagent and can
  reach Anthropic through the orchestrating session, the providers the
  [access note](frameworks-access.md#licensed-material-and-where-it-may-be)
  already lists for coding agents. On 2026-11-30 the owner turned off **Improve
  the model for everyone** on the ChatGPT account the subagent uses; the
  operator submits no feedback (thumbs) on any run, since feedback can make a
  conversation eligible for training after opting out, and re-verifies the
  setting before each licensed run. The help pages give no Codex-specific
  retention period. Terms read and approved 2026-11-30; review ends after
  2027-02-28 UTC.
  [Codex with ChatGPT](https://help.openai.com/en/articles/11369540-using-codex-with-your-chatgpt-plan)
  and
  [model improvement](https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance).

## Coding-agent corrections and re-checks

Use the immutable `coding-agents-2026-12-01` record for the
[correction and corrected re-check dispatches](frameworks-ocr-correction-dispatch.md).
Keep the same providers, account conditions, training and retention terms as the
2026-11-30 record, with `operations: []`. The approved payload covers batch
JPEGs, exact Vision text or corrected text, findings, edits, instruction, schema
and edition identity. The owner approved this scope on 2026-12-01. Review ends
after 2027-02-28 UTC. Keep the 2026-11-30 record for Vision checks and their
replay.
