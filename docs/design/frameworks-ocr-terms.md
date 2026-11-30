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
- **OpenAI ChatGPT/Codex** (`openai-chatgpt-2026-11-30`, provider
  `openai-chatgpt`, profile `codex-chatgpt-owner`). Allow local `codex exec`
  under the owner's ChatGPT sign-in, for the registered scan's batch JPEGs,
  exact Vision text, public edition identity, instruction, schema and replies.
  The record has `operations: []` because the OCR command makes no direct HTTP
  requests. The Codex client sends content to OpenAI. The operator verifies the
  approved account, that **Improve the model for everyone** is off and that
  execution stays local. The operator submits no feedback on any run. ChatGPT's
  training opt-out applies to new Codex conversations. Submitting feedback can
  make the associated conversation eligible for training even after opting out.
  The Codex and model-improvement help pages specify no Codex-specific input or
  output retention period. OpenAI's general privacy policy allows retention to
  provide services and meet legal, safety and other stated needs, and permits
  content monitoring for abuse prevention. Local execution and ephemeral session
  files carry no provider-side deletion deadline. Terms read and approved on
  2026-11-30, when the owner verified the training setting was off. The review
  window ends after 2027-02-28 UTC. Re-verify the settings and record the run
  confirmation before dispatch under
  [account and dispatch](frameworks-ocr-agent-runtime.md#account-and-dispatch).
  [Codex with ChatGPT](https://help.openai.com/en/articles/11369540-using-codex-with-your-chatgpt-plan),
  [model improvement](https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance)
  and [privacy policy](https://openai.com/policies/privacy-policy/).
