# Architecture decision records

One topic per record, numbered. A record has Status (proposed, accepted,
superseded), Context, Decision, Consequences, Alternatives rejected, and a
History list. To change a decision in force, update its record with the owner's
approval and add a History entry saying what changed and why. Open a new record
only for a new topic.

| ADR                                              | Topic                                                                  |
| ------------------------------------------------ | ---------------------------------------------------------------------- |
| [0001](0001-reuse-banhmi-data-only.md)           | Reuse banhmi data, not code                                            |
| [0002](0002-evidence-only-vietnamese-queries.md) | Evidence only; Vietnamese queries; no platform model                   |
| [0003](0003-postgres-per-release-corpus.md)      | PostgreSQL with one database per corpus release                        |
| [0004](0004-subject-taxonomy-from-phap-dien.md)  | Subject taxonomy seeded from Bộ pháp điển                              |
| [0005](0005-google-login-and-embedded-oauth.md)  | Google login; OAuth server copied from aboutme                         |
| [0006](0006-single-host-oci-podman.md)           | One OCI Ampere A1 host, rootless Podman Quadlet                        |
| [0007](0007-nuxt-frontend.md)                    | Nuxt 4 frontend with English routes                                    |
| [0008](0008-write-path-temporal-self-hosted.md)  | Write path on self-hosted Temporal, worker on the MacBook              |
| [0009](0009-dense-embedding-recipe.md)           | Dense embedding recipe: Vietnamese_Embedding_v2, ONNX INT8 queries     |
| [0010](0010-retrieval-evaluation-for-agents.md)  | Retrieval evaluation for agent consumers                               |
| [0011](0011-embedder-services.md)                | Go query embedder; Python document embedder on the MacBook             |
| [0012](0012-vietnam-corpus-sources.md)           | Vietnam primary and secondary legal sources                            |
| [0013](0013-compact-search-and-batch-read.md)    | Compact search results and batch reading for agents                    |
| [0014](0014-ocr-on-the-write-path.md)            | OCR on the write path with Google Cloud Vision and a model cross-check |
| [0015](0015-email-password-accounts-and-totp.md) | Email and password accounts, open sign-up, optional TOTP               |
| [0016](0016-control-frameworks-corpus.md)        | Control frameworks beside the law corpus, licensed text by allowlist   |
| [0017](0017-findings-and-reviewed-knowledge.md)  | Findings and reviewed knowledge on the write path                      |
| [0018](0018-family-visual-identity.md)           | Family visual identity and voice shared with aboutme                   |
| [0019](0019-singapore-second-country.md)         | Singapore ingest and proposed serving alongside Vietnam                |
