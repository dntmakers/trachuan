# Design

Intended behavior of trachuan. Decisions with alternatives are in the
[ADRs](../adr/README.md); numeric limits in [budgets](budgets.md) and
[host budgets](budgets-host.md).

| Note                                                                                   | Owns                                                                                                             |
| -------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| [system](system.md)                                                                    | Success criteria, components, database roles, repository layout                                                  |
| [database roles](database-roles.md)                                                    | Proposed restore ownership, runtime and portal grants and maintenance cutover                                    |
| [database role proofs](database-roles-proofs.md)                                       | Acceptance for cross-kind roles, auth and portal privileges, SCRAM and cutover recovery                          |
| [data](data.md)                                                                        | Corpus and auth data models                                                                                      |
| [workshop data](workshop-data.md)                                                      | Workshop tables, scope contracts, relation support and expand observations                                       |
| [findings and reviewed knowledge](knowledge-loop.md)                                   | Detectors, findings, the reviewed-knowledge contract, intake                                                     |
| [text detector inputs](detector-inputs.md)                                             | Frozen OCR item locations and tree volume, coverage and cutover                                                  |
| [gap acceptance migration](gap-finding-migration.md)                                   | Proposed named migration, conversion of accepted gaps, frozen observations and publication gates                 |
| [gap observation contract](gap-observation-contract.md)                                | Proposed frozen observation authority, coverage and finding inheritance for opted-in runs                        |
| [gap detector profile](gap-detector-profile.md)                                        | Pinned detector specifications and registry hashes of the first observation profile                              |
| [gap profile verification](gap-profile-verification.md)                                | Eligible evidence recipes, finding wire values and predecessor validation for the profile                        |
| [gap finding validation](gap-finding-validation.md)                                    | Wire checks for schema 3 findings and schema 2 predecessors                                                      |
| [verified predecessor](gap-predecessor-verification.md)                                | Signed predecessor ingest and the frozen run capsule for opted-in runs                                           |
| [predecessor publication](gap-predecessor-publication.md)                              | Release names, production publication and the sealed signing handoff                                             |
| [REL storage compatibility](gap-rel-storage-compatibility.md)                          | Wide release name storage capability, marker identity and rollout                                                |
| [signing handoff proof](gap-signing-handoff-proof.md)                                  | Offline synthetic proof that Cosign and ORAS consume the same sealed bytes                                       |
| [changes schema generation](changes-schema-generation.md)                              | Generation of OpenAPI changes components from the shared Go schema                                               |
| [framework source approval](frameworks-source-approval.md)                             | Proposed per-file direct mapping approval, registry versions and recipe cutover                                  |
| [classification taxonomy identity](classification-taxonomy-identity.md)                | Proposed tree/override identity split, legacy proof and classification compatibility                             |
| [classification trial reuse](classification-trial-reuse.md)                            | Proposed archive verification, exact request replay, paid-result retention and admission                         |
| [classification trial selection](classification-trial-selection.md)                    | Proposed unrecorded article selection, frozen resume identity and combined publication                           |
| [knowledge entries](knowledge-entries.md)                                              | File format of reviewed knowledge, provision dependencies, validator outcomes                                    |
| [release evidence](release-evidence.md)                                                | `findings.json`, `identity.jsonl` and `changes.jsonl`: shapes, bindings and the release gate                     |
| [release changes](release-changes-serving.md)                                          | Corpus comparison projection, signed-in serving and rollout                                                      |
| [release change encoding](release-changes-encoding.md)                                 | Canonical lines and payload form behind the projection digest                                                    |
| [retrieval](retrieval.md)                                                              | Query validation, ranking, validity, subject filter, release pinning, MCP tools, web API                         |
| [taxonomy](taxonomy.md)                                                                | Subject tree import, classification layers, evaluation gate                                                      |
| [taxonomy serving](taxonomy-serving.md)                                                | Parent-based membership, effective assignments, counts, reader parity and release checks                         |
| [pipeline](pipeline.md)                                                                | Write path on Temporal, stages, batch submissions, release artifact                                              |
| [sources](sources.md)                                                                  | Vietnam discovery, relation context, secondary source and loss approval                                          |
| [relations from text](relations-text.md)                                               | Provision-level amend, repeal and suspend relations parsed from article text, fail closed                        |
| [scoped amendment lists](relations-text-scoped.md)                                     | Version 2 of relations from text: an article lead names the target, its items name provisions                    |
| [normalization](normalization.md)                                                      | Dates, numbers, source status mapping and consolidated status derivation                                         |
| [calibration](calibration.md)                                                          | Provisional abstention threshold                                                                                 |
| [text extraction](text-extraction.md)                                                  | Provision trees from HTML transcriptions and attached files when the source has no tree                          |
| [clauses and points](text-structure.md)                                                | Clause and point provisions inside accepted articles of parsed text, fail closed                                 |
| [heading-only trees](heading-only-trees.md)                                            | When a tree with heading-only articles is read from its transcription                                            |
| [text components](text-components.md)                                                  | Proposed body identity, component completeness and consumer admission                                            |
| [corpus text compatibility](corpus-text-compatibility.md)                              | Schema 10/11/proposed 12 allocation, projection support and knowledge rules                                      |
| [DOCX appendices](docx-appendices.md)                                                  | Proposed registered appendix reader, mixed provenance and neutral row citations                                  |
| [law OCR corrected readings](law-ocr-corrections.md)                                   | Proposed finding-bound law corrections, full re-check and immutable replay                                       |
| [multiple correction sources](correction-evidence.md)                                  | Proposed field-specific evidence and atomic document-validity corrections                                        |
| [reviewed provision validity](provision-validity-build.md)                             | Proposed dated knowledge writer and release change projection version 3                                          |
| [PDF text layer](pdf-text.md)                                                          | When extract reads a PDF's own text instead of OCR: gate, measured counts, extractor                             |
| [OCR store](ocr-store.md)                                                              | Stored OCR text and cross-check records, the banhmi import and how extract reads them                            |
| [OCR cross-check](ocr-check.md)                                                        | How a hosted model checks stored OCR text against its PDF, verdicts, batches and spend limits                    |
| [OCR batch capture replay](ocr-check-replay.md)                                        | Proposed shared verified captures, restart discovery, ordered Get application and rollout                        |
| [OCR cross-check version 3](ocr-check-v3.md)                                           | JPEG pages at 200 dpi, direct requests, version 4 at 150 dpi                                                     |
| [OCR cross-check version 5](ocr-check-v5.md)                                           | Proposed: empty items allowed, coverage field, placeholder items named                                           |
| [fresh OCR requests](ocr-vision.md)                                                    | Google Cloud Vision requests for PDFs the OCR store lacks: page images, limits, command                          |
| [batch submissions](batch-submissions.md)                                              | Submission intent log and recovery for external batch services                                                   |
| [classification results](classification-results.md)                                    | Paid model calls in the write path only, stored and reused results, providers, prices, budgets                   |
| [scope adoption](scope-adoption.md)                                                    | Schema version 3, inventory version 2, build loading by final membership                                         |
| [validity corrections](validity-status.md)                                             | Text rules, manual corrections and review queue for wrong or missing source validity                             |
| [membership](membership.md)                                                            | Support supersession, retention, withdrawal, fetch drift and removal lifetime                                    |
| [pinned documents](pinned-documents.md)                                                | Keep a document the source deleted, read from verified payloads the source list pins                             |
| [source execution](source-execution.md)                                                | Shared source interfaces, finalization, retries and durable pauses                                               |
| [retry of source gaps](source-retry.md)                                                | What a restart retries, rewinds and clears, and the reuse of a run's own acquisitions                            |
| [fetch reuse](fetch-reuse.md)                                                          | What a new run keeps from the previous VBPL read when `updatedDate` is unchanged                                 |
| [attachments by content hash](fetch-attachments.md)                                    | Copy or download each VBPL attachment by its source ETag, fail closed                                            |
| [auth](auth.md)                                                                        | Google login, OAuth for MCP, CIMD, revocation, account lifecycle                                                 |
| [accounts](accounts.md)                                                                | Email and password accounts, TOTP, recovery codes, key ring                                                      |
| [control frameworks](frameworks.md)                                                    | Framework corpus kind: sources, data model, pipeline, serving, release, downstream products                      |
| [control frameworks: access](frameworks-access.md)                                     | Access classes, entitlements, reduced record, the invariant, places for licensed material                        |
| [framework entitlement admin portal](admin-portal.md)                                  | Approved Access boundary, JWT verification, ingress holds and rollout                                            |
| [admin portal interface](admin-portal-ui.md)                                           | Vietnamese routes, forms, copy, states, accessibility and browser acceptance                                     |
| [admin portal host controls](admin-portal-host.md)                                     | Socket lifecycle, hold locks/mirrors, optional-unit removal and held-unit checks                                 |
| [admin portal secrets and provisioning](admin-portal-secrets.md)                       | Consumer-scoped ingress, private failure continuation, trusted inputs and live HBA before LOGIN                  |
| [admin portal implementation slices](admin-portal-delivery.md)                         | Lane ownership, delivered components, integration seams and separate release checkpoints                         |
| [admin portal visual rules](admin-portal-visual.md)                                    | Shell/session copy, authored embedded CSS, system stacks and exact element pairs                                 |
| [control frameworks: results](frameworks-results.md)                                   | Handles, inputs, search, read, mappings, diagnostics and web routes for frameworks                               |
| [control frameworks: results and the invariant](frameworks-results-invariant.md)       | Why each results rule holds the invariant, and its tests                                                         |
| [framework links](frameworks-links.md)                                                 | Edge kinds, mapping schema, reviewed law links and serving                                                       |
| [link review commands](frameworks-links-review.md)                                     | The check and the draft command for reviewed control-to-law entries                                              |
| [framework relate recipes](frameworks-relate-recipes.md)                               | Saved edge artifact decoding, rollout and acceptance tests                                                       |
| [downstream framework releases](frameworks-downstream.md)                              | Reduced export, signed identity and change files, and sc365 import                                               |
| [control frameworks: evaluation](frameworks-evaluation.md)                             | Golden cases, hits, case sets, measured recipe, release invariant check, floors                                  |
| [control frameworks: restore](frameworks-release-restore.md)                           | What a frameworks dump may do on the host, log settings, restore steps and smoke                                 |
| [control frameworks: release](frameworks-release.md)                                   | Bucket, upload, signing workflow, host phase, schema, key and flag, and order for frameworks releases            |
| [control frameworks: build](frameworks-build.md)                                       | Offline build command: steps, artifacts, resume, gaps and signing evidence                                       |
| [control frameworks: licensed parsers](frameworks-parsers.md)                          | PDF and workbook parsers, version profiles, title import and coverage                                            |
| [parser profiles](frameworks-parser-profiles.md)                                       | Layout rules for CSA CCM and the ISO editions                                                                    |
| [parser profiles: table and Vietnamese editions](frameworks-parser-profiles-tables.md) | Layout rules for AICPA, COBIT, TCVN 11930 and PCI DSS                                                            |
| [control frameworks: OCR](frameworks-ocr.md)                                           | Scan preparation, provider terms, frozen evidence, waivers and the TCVN 14423 profile                            |
| [control frameworks: OCR provider terms](frameworks-ocr-terms.md)                      | The provider data-use and retention terms behind the OCR terms records                                           |
| [control frameworks: OCR agent checker](frameworks-ocr-agent.md)                       | Coding-agent batches, result import and replay proof                                                             |
| [control frameworks: OCR corrected readings](frameworks-ocr-corrections.md)            | Finding-bound edits, independent re-check, selection, replay and provenance                                      |
| [control frameworks: OCR agent dispatch](frameworks-ocr-correction-dispatch.md)        | Private command handoff, pinned batch briefs, reply bindings and receipt times                                   |
| [control frameworks: TCVN 14423 OCR profile](frameworks-ocr-tcvn14423.md)              | Private review gate and the enabled OCR parser                                                                   |
| [control frameworks: OCR acceptance](frameworks-ocr-acceptance.md)                     | Edition-scoped waiver validation and temporary resolved page evidence                                            |
| [control frameworks: OCR ledger](frameworks-ocr-ledger.md)                             | The framework OCR attempt ledger, checkpoint, caps and operator actions                                          |
| [control frameworks: freeze OCR evidence](frameworks-ocr-freeze.md)                    | Scan opt-in, bundle formats, frozen selection, parse gate and shared output                                      |
| [control frameworks: OCR output and signing](frameworks-ocr-output.md)                 | Shared output rules for licensed builds and OCR routes, private diagnostics and the signing boundary             |
| [control frameworks: OCR review and waivers](frameworks-ocr-waivers.md)                | Finding digests, private waiver file and exact coverage                                                          |
| [account mail](account-mail.md)                                                        | Mail outbox: classes, sender, content                                                                            |
| [web API](web-api.md)                                                                  | Google login flow, web sessions, CSRF, `/api/v1` routes, OpenAPI contract                                        |
| [OAuth](oauth.md)                                                                      | MCP authorization server: clients, consent, codes, tokens, aboutme import gaps                                   |
| [error reports](error-reports.md)                                                      | Agent and web reports of corpus defects, triage, export to reviewed fixes                                        |
| [web](web.md)                                                                          | Routes, pages, caching, routing, CSP, page shell                                                                 |
| [web visual system](web-visual.md)                                                     | Colour tokens, type, shape, stamps, logo, motion, contrast table                                                 |
| [web voice](web-voice.md)                                                              | Voice rules, claims, voice and typeface per content field, maker panel                                           |
| [public document summaries](web-public-documents.md)                                   | The summary URL with no session, fields, outline and heading approval, availability, caching, head tags, sitemap |
| [public home sample](web-home-sample.md)                                               | Fixed search, public projection, serving limits, fallback and rollout                                            |
| [framework pages](web-frameworks.md)                                                   | Framework list, version, control and search pages, words per field, access labels, caching and the flag          |
| [serving public summaries](web-public-documents-serving.md)                            | Summary rows, public document endpoints, admission and capacity, tests, capacity acceptance                      |
| [discovery](discovery.md)                                                              | Indexable routes, robots.txt, sitemap, head tags, structured data, llms.txt, measurement                         |
| [deployment](deployment.md)                                                            | Host, deploy, secrets, release activation, backups, observability                                                |
| [backups](backups.md)                                                                  | pgBackRest image, configuration, schedules, restore proof and results                                            |
| [backup encryption](backups-encryption.md)                                             | Proposed pgBackRest cipher, passphrase custody, cutover and retention                                            |
| [encrypted backup recovery](backups-encryption-recovery.md)                            | Recovery source, isolated WAL replay, restore proof and periodic checks                                          |
| [backup encryption runtime](backups-encryption-runtime.md)                             | Generation config, pinned secret mounts, durable writer guard and result fields                                  |
| [pull deployment](pull-deployment.md)                                                  | Signed release from a tag, host updater, rollback                                                                |
| [pull deployment bootstrap](pull-deployment-bootstrap.md)                              | Cutover bootstrap, lost-state recovery and remaining remote access                                               |
| [pull deployment proofs](pull-deployment-proofs.md)                                    | Acceptance fixtures, host rejection checks and shared contract/trust proof gates                                 |
| [query model distribution](query-model-distribution.md)                                | Signed model descriptors, private object upload, immutable host staging and rollback retention                   |
| [Sigstore trust](sigstore-trust.md)                                                    | Authenticated local roots for host, uploader and signing workflows, rotation and revocation floors               |
| [updater processes](updater-processes.md)                                              | PAM-free credential switching, cgroup confinement, secret swap limits and helper cleanup                         |
| [release floor](release-floor.md)                                                      | Stored image/trust floors, refusals and shared reader-before-writer contract rollout                             |
| [release contract selection](release-contracts.md)                                     | Proposed authenticated baseline advertisement, shared selector and durable enablement receipts                   |
| [corpus release](corpus-release.md)                                                    | Upload, signed corpus manifest, host restore and activation                                                      |
| [corpus activation](corpus-release-activation.md)                                      | What a dump may do on the host, activation steps, recovery and cleanup                                           |
| [corpus signing](corpus-signing.md)                                                    | The signing workflow and the signed corpus manifest                                                              |
| [corpus recovery](corpus-release-recovery.md)                                          | Proposed signed recovery from manual restores or expired retention, and manifest-only re-signing                 |
| [host corpus recovery](corpus-release-host-recovery.md)                                | Proposed unbound database protection, fixed retirements and replacement of blocked operations                    |
| [signed release inputs](signed-release-inputs.md)                                      | MacBook input acquisition, offline verification and law restore                                                  |
| [activation record](activation-record.md)                                              | What the host keeps about each activation; recovery and drops                                                    |
| [repository move](repository-move.md)                                                  | Moving the repository to dntmakers: owner-neutral code, two accepted owners, the channel switch and cleanup      |
| [corpus release changes](corpus-release-changes.md)                                    | Schema release order, exact image/corpus pair references and coordinated activation                              |
| [paired activation recovery](paired-activation-recovery.md)                            | Durable pair intent, atomic settlement, pointer reversal and authorized recipe rollback                          |
| [serving-bundle readiness](serving-bundle-readiness.md)                                | Internal resolver identity probe, frameworks-off behavior and activation gates                                   |
| [budgets](budgets.md)                                                                  | Request, pipeline, indexing, retrieval and Temporal limits                                                       |
| [host budgets](budgets-host.md)                                                        | Hosting cost, host memory, alarms and disk                                                                       |
| [host watch](host-watch.md)                                                            | Telegram alerts from the host timer: signals, messages, state and secrets                                        |
| [caching](caching.md)                                                                  | Server caches for query vectors, search responses, read items and document entries                               |
| [index](index.md)                                                                      | Index scope, build inventory, normalization, local database recovery                                             |
| [chunk](chunk.md)                                                                      | Chunk recipe, source spans, omissions and workshop projection                                                    |
| [embedder](embedder.md)                                                                | Embedding HTTP contract, Go query and Python document services, embedding artifacts                              |
| [corpus schema](corpus-schema.md)                                                      | Exact shared corpus template contract and schema version                                                         |
| [corpus schema migration](corpus-schema-migration.md)                                  | Restore requirements, schema versions and rollback across them                                                   |
| [lexical](lexical.md)                                                                  | Shared normalization, hashing, BM25 and statistics                                                               |
| [retrieval recipe](retrieval-recipe.md)                                                | Shared Go API, supported recipes and evidence shaping                                                            |
| [retrieval validity](retrieval-validity.md)                                            | Eligibility, served status at the reference date, dated filtering                                                |
| [sibling clause merge](retrieval-siblings.md)                                          | Sibling clause merge introduced by retrieval recipe 3                                                            |
| [search results](mcp-results.md)                                                       | Compact search hits, snippets, related pointers and guide flow                                                   |
| [batch reading](mcp-read.md)                                                           | Read forms, source files, timeline and paging                                                                    |
| [evaluation](evaluation.md)                                                            | Cohorts, identity mapping, calibration, metrics and caches                                                       |
| [MRR@8 tolerance](evaluation-mrr-tolerance.md)                                         | The bounded exception to MRR@8 non-regression on a corpus-only release, against a high-water mark                |
| [period cases](evaluation-period-cases.md)                                             | Development cases about a past period: a reported cohort under the agent's period request, not gated             |
| [evaluation fixtures](evaluation-fixtures.md)                                          | Authored case fixtures, the identity map and identity validation                                                 |
| [reviewed warning cases](evaluation-warning-cases.md)                                  | Warning assertions in search and read, fixture binding and release gate                                          |
| [serialized recipe](retrieval-recipe-serialized.md)                                    | Serialized retrieval recipe, hash and checks                                                                     |
| [next recipe delivery](next-recipe-delivery.md)                                        | Proposed number, table, inheritance, relation and calibration slices for the next paired activation              |
| [recipe compatibility probe](recipe-compatibility-probe.md)                            | Proposed supported recipe sets, explicit response version, producers, consumers and floor gate                   |
| [retrieval performance](retrieval-performance.md)                                      | Measured statement costs per search and topic page; one change per cost                                          |
| [sparse postings](sparse-postings.md)                                                  | Exact in-memory sparse arm for the active release, with its load-time gate                                       |

Spikes done on 2026-11-09: OAuth clients
([note](../research/oauth-clients-2026-11.md)), the dense model
([ADR 0009](../adr/0009-dense-embedding-recipe.md)), and the Bộ pháp điển join
([note](../research/phapdien-join-2026-11.md)).

Out of scope for the first release: other countries; dossiers, watch lists,
exports; organizations; paid tier; a platform model or reranker; translation;
query history; Coraza or CrowdSec; deployment observer; serving Pháp điển data.
