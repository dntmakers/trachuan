# Framework OCR provider terms

The public terms behind the `ocr_provider_terms` records in
[framework OCR](frameworks-ocr.md#provider-terms-before-sending). A change in
these terms needs a new record and a new owner approval.

Public provider terms read 2026-11-28. These describe the services; the owner
must verify the settings of the credentials selected for this purpose.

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
