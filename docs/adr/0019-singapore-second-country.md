# ADR 0019: Singapore as the second country

Status: proposed for serving. The owner approved fresh collection, local caching
and measured ingest on 2026-12-13.

## Context

A question about Singapore needs English evidence at the exact provision and on
the requested date. Vietnam's article groups and single text snapshot cannot
identify a paragraph in an earlier Singapore Schedule. The archived Singapore
corpus covered selected topics, used Act PDFs and lacked subsidiary legislation.
[ADR 0001](0001-reuse-banhmi-data-only.md) permits its data and extraction
knowledge only. We write the adapter and scorer here.

## Decision

Serve `sg` and `vn` through one website, one server and one `/mcp`. A law
request selects one country and one active release. Each country publishes,
activates and rolls back independently under
[ADR 0003](0003-postgres-per-release-corpus.md). Share accounts, admission, the
query embedder and the host. Keep frameworks a separate corpus kind.

Take every current Act and every current piece of subsidiary legislation from
Singapore Statutes Online, across all subjects. Preserve the dated HTML texts
and split through subparagraphs and individual Schedule items. Keep English
questions and evidence in English. Serve citations, text, dates, provenance and
gaps. Never translate or generate answers. Add regulator material separately.

[Countries](../design/countries.md) owns isolation and evaluation. Separate
notes cover [interfaces](../design/countries-api.md),
[release contracts](../design/countries-release.md) and
[rollout](../design/countries-rollout.md).
[Singapore sources](../design/sg-sources.md) owns access and coverage. Populate
the [local source cache](../design/sg-cache.md) from new SSO downloads. Keep the
archived evaluation cases separate from source evidence.
[Singapore provisions](../design/sg-provisions.md) owns text and date selection.
The [terms read on 2026-12-13](../design/sg-permission.md) permit collection.
The serving readings, recorded fixtures and release checks remain open.

## Consequences

A Singapore correction leaves Vietnamese citations and release pins intact.
Dated texts increase index size and compete for memory on one host. Publication
requires measured capacity, English evaluation and verified permission. A failed
gate keeps Singapore closed.

Acceptance requires owner-approved History entries in
[0002](0002-evidence-only-vietnamese-queries.md) for query language by country,
[0004](0004-subject-taxonomy-from-phap-dien.md) for Vietnam-only Pháp điển,
[0007](0007-nuxt-frontend.md) for the proposed Singapore default and
[0010](0010-retrieval-evaluation-for-agents.md) for Singapore cohorts and first
comparison. Also require owner-approved History entries in
[0013](0013-compact-search-and-batch-read.md) for edition-bound reading with
required context and attribution, [0016](0016-control-frameworks-corpus.md) for
live country permission checks on stored law evidence and
[0017](0017-findings-and-reviewed-knowledge.md) for country-scoped report intake
through export to reviewed knowledge.

[0009](0009-dense-embedding-recipe.md) remains the Vietnam decision. Record the
measured Singapore choice here before launch. A change to the shared model also
needs the approvals in [countries](../design/countries.md#english-retrieval).

## Alternatives rejected

- One mixed database couples refreshes and lets a missing predicate cross a
  legal boundary.
- A separate site and deployment duplicate accounts, operations and model
  capacity for the same reading flow.
- Reusing the old topic list and PDF outline loses whole instruments and
  individual Schedule citations.
- Applying today's wording to earlier dates returns evidence the source may
  never have published for that date.

## History

- 2026-12-13. Proposed independent law releases on the existing host with
  versioned Singapore evidence.
- 2026-12-13. The owner chose a fresh download and a local cache so retiring the
  old cloud archive cannot interrupt Singapore ingest.
