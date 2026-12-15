# Law by country

Proposed under [ADR 0019](../adr/0019-singapore-second-country.md). One server,
`/mcp`, website, account and set of rate limits serve two law corpora. Each run,
request, release and comparison selects exactly one country. Frameworks keep
`corpus:"frameworks"` and their own access checks. Reject a mixed selector.

## Country contract

Use a closed registry in the shared Go layer. Each entry selects the civil
clock, language, source adapter, key and citation rules, schema, allowed
recipes, taxonomy capability and evaluation suite. Test that every country has
every dependency and that transport, builder and deployment allowlists agree.
Keep implementation support, permission to publish and public availability
separate. Unknown or malformed codes fail validation before opening a pool. A
closed or unavailable country never falls back to another country.

| Parameter        | `vn`                                        | `sg`                                            |
| ---------------- | ------------------------------------------- | ----------------------------------------------- |
| Text and queries | Vietnamese, with optional query restoration | English, no translation or restoration          |
| Civil date       | `Asia/Ho_Chi_Minh`                          | `Asia/Singapore`                                |
| Sources          | [Vietnam](sources.md)                       | [SSO](sg-sources.md)                            |
| Unit             | Existing article and clause groups          | [Edition and exact provision](sg-provisions.md) |
| Topics           | [Pháp điển and assignments](taxonomy.md)    | No subject tree initially                       |

Freeze the country in [BuildRelease](pipeline.md), membership, acquisitions,
retry SQL, source and stage recipes, detector profiles, knowledge, evidence,
checkpoints and predecessor selection. Run only the selected adapters. Replace
Vietnam literals in worker index setup, build, dates, evaluation fixtures and
identity validation. Preserve existing Vietnam hashes and replay old histories.
The same `rel` may exist in both countries.

## Storage and identity

Keep `corpus_<cc>_<rel>` immutable and one active `auth.corpus_release` row per
country. Its primary key already permits this. The frameworks pointer's `vn`
value remains a compatibility constant. Never create a second frameworks row.
Use `(law,cc)` in every journal, retirement, activation and prune query. Check
both database and expected predecessor names against that country, the release
grammar and the PostgreSQL identifier limit before using them.

Keep Vietnam's [schemas](corpus-schema.md) and writer unchanged. At template
freeze the primary, as schema authority, reconciles
[reserved allocations](corpus-text-compatibility.md) with implementation
branches and published hashes, then allocates the next unreserved law schema in
the reviewed map. Never reuse a reservation or enable schema 12 by implication.
Map v1 already lists 4 through 11. The schema-9 writer and Python publication
range through 9 do not establish host support.

Preserve map v1 and the [REL storage](gap-rel-storage-compatibility.md) v2 map
as VN-only. Map v3 adds mandatory `country` to every v2 row. Sort by country
then schema and reject duplicates. Replace the contiguous scan in
`corpusdb.SupportedSchemaVersions` with enumeration of validated rows for the
selected country. Resolve `(country,schema)` in Go, both Python validators,
probes and restore. Test a hole, altered map and cross-country substitution.

Require working projection 3, `knowledge/2` and `law-rel-storage/1` readers and
writer proofs before SG activation. Bake those contracts into SG from its first
[edition template](sg-provisions.md#storage-and-chunking). Read projections 2
and 3 under the shared rules, write only 3, and never infer wide headers for 2.
Bind the frozen storage group and template digest through build, release row,
manifest and catalog checks. No VN republication or corrected-reading rollout is
a dependency.

In each template constrain `document.country`, `taxonomy_node.country`,
`release.country` and change-set country to the template country. Check key
prefix, exact source and `provision.kind` against that country's vocabulary.
Vietnam retains `phan`, `chuong`, `muc`, `dieu`, `khoan`, `diem`, `other` and
its existing sources. SG allows only `sso`, HTML provenance, the
[SG kinds](sg-provisions.md#from-html-to-a-tree) and its status evidence. Reject
mixed rows, foreign relation endpoints, summary and change keys, unexpected
taxonomy data and wrong singleton identity at build, restore, `OpenDraft` and
`Open`. Use fixed templates and bound values.

Centralize validation in `internal/lawkey`. Check the selected country against
handles, filters, reports, links, evidence, changes, URLs and cursors. A bare
range anchor inherits its document's identity. Validate the full
[edition handle](sg-sources.md#identity-issuers-and-relations). Preserve VN
tokens and digests only for `vn`. Give SG disjoint token versions binding
country, release, request or item, edition where selected, position and pinned
date where used. Reject a mismatch before lookup. An expired release returns
`release_expired`.

Partition resolver state, generations, opening work, pool leases, readiness,
summary managers, cache invalidations and sparse loaders by country. Verify
pointer, database name, OID and release row before granting a lease. Recheck
after opening. Drain only that country's old leases. Include country and release
in every corpus cache key, plus the local date for date-dependent results and
language for HTML. Share query vectors only by exact input digest and runtime
recipe. Keep all cache byte caps global. Never log or persist questions.

[Country interfaces](countries-api.md) owns MCP, OpenAPI, web, discovery and
reports. SG builds use `--no-classification-set`, empty taxonomy version and
empty taxonomy tables.

## English retrieval

Pin the [SG recipe tuple](sg-evaluation.md#serialized-recipes) independently of
[VN recipes](retrieval-recipe-serialized.md). Validate the shared input and
model caps. After syntax validation, accept a recognized bounded instrument
reference or at least one NFC rune that is both a Unicode letter and in the
Latin script. This admits accented and mixed-script questions. English is the
supported query language. The test does not detect language. With neither,
return a successful empty search (HTTP 200, MCP `isError:false`),
`abstain:true`, `reason:"unsupported_query"` and
`message:"Enter an English question or an instrument number."` Skip embedding.
Malformed input still fails validation. Send accepted original bytes to dense
retrieval. Never build the Vietnam restoration dictionary or return
`restored_query` for SG. Recognize a whole catalogue code or printed number at
non-alphanumeric boundaries, longest exact match first. Normalize lookup forms
with NFC, case folding and collapsed spaces. Keep punctuation and suffixes.
Report ambiguity and never guess a document.

Use a distinct English [lexical recipe](lexical.md) on both sides. Apply NFC,
Unicode lowercase and maximal letter/digit runs, retaining digits and
diacritics. Split hyphens and apostrophes. No stemming, stop list or Vietnamese
folding. Include printed titles, codes, citations and ancestor context with the
body. Compute BM25 statistics over inserted SG chunks only. Keep hash,
collision, query presence, fusion, tie and cap rules. Require
[sparse parity](countries-rollout.md#sparse-parity) before activation. Use the
same [dated selection](sg-provisions.md#dated-selection) and grouping for
calibration, evaluation and serving.

Start with the exact [ADR 0009](../adr/0009-dense-embedding-recipe.md) pair,
1,024 dimensions, Go ONNX CPU per-channel INT8 queries and MacBook MPS FP16
documents under [ADR 0011](../adr/0011-embedder-services.md). English quality is
unmeasured. Compare exact dense, lexical and hybrid on the full SG index, then
measure ANN loss, token overflow, fallbacks, memory and latency. For a named
miss class compare an English-capable multilingual challenger on the same cases
and exact search. Never infer English fit from Vietnam scores.

Keep one signed query model. A failed gate blocks SG. A model replacement needs
owner revisions to ADRs 0009 and 0011, compliance with ADR 0016, new affected
builds and evaluations, and an extended [atomic pair](corpus-release-changes.md)
covering every incompatible law country and frameworks. All serving engines must
use one live query hash. Only the
[proposed patch rule](embedding-recipe-readers.md#one-registry) allows stored
hashes to differ from it. Never start a second model implicitly. Reuse document
vectors only for unchanged inputs and document recipes.

### SG candidate pools

Run the two [dated passes](sg-provisions.md#dated-selection) independently with
[retrieval budgets](budgets.md#retrieval) for each arm's depth, ANN pool, scan
limits, hydration and response quotas. Apply eligibility before each pool cut,
including the raw ANN limit. Do not use Vietnam's shared unfiltered ANN pool.
Use filtered iterative scans and exact fallback on shortfall. If no isolated ANN
plan is available, use exact over eligible chunks and require the same latency
gates. Report fallback and compare with exact for both passes.

For the secondary pass first choose one eligible edition per `(family,anchor)`
in both arms, newest version start first, then key in byte order. Keep each
eligible edition explicitly named in `documents[]` in addition to that winner.
This exception only preserves requested versions in the bounded competition. It
never bypasses `as_of` or turns ordering preferences into a restriction.
Deduplicate by edition and anchor across pages. Follow the timeline for all
other versions. Positional anchors still confer no cross-edition identity. Test
many near-identical versions against unrelated primary results, including
SQL/postings parity, version pins, both quota modes and paging.

## Evaluation

Keep [ADR 0010](../adr/0010-retrieval-evaluation-for-agents.md) gates per
country and mode. Freeze SG fixtures, matcher, adjudication, civil clock,
calibration and previous report separately. Keep all 76 archived SG cases as a
diagnostic with the original expectations. Freeze the
[SSO-only roster](sg-evaluation.md#old-product-roster) before retrieval,
including missing in-scope targets. Keep regulator-only and mixed cases outside
`old_product` permanently. Use development for later regulator coverage.
Re-adjudicate all three old topic negatives against the wider scope. Never
assume housing, food or tax is absent.

Author independent English development positives and negatives across subjects,
Acts, SL, Schedule items, tables, definitions, ambiguous numbers and warnings.
Follow the ADR's blind query authoring, separate label review and owner spot
check. Map exact country, edition key and anchor. Require complete fragments for
child credit. Keep period cases diagnostic. Test explicit date boundaries and
wrong-edition exclusion separately. Fit abstention on SG alone.

Require complete exact and ANN hybrid reports, current-law precision at 8 of at
least 0.99 in each product cohort and all applicable warning, size, evidence and
gap checks. An unavailable required metric blocks release. Taxonomy gates are
`out_of_scope` only with no applicable data. Keep recall@20, MRR@8 and balanced
accuracy targets distinct from floors. Require the
[initial baseline and successor](sg-evaluation.md#initial-report) contract.
After the first baseline apply same-country non-regression,
[MRR tolerance](evaluation-mrr-tolerance.md) and recipe promotion rules. Never
pool scores or high-water marks across countries. Recheck Vietnam on the
unchanged active and retained dumps after shared edits.

### Fixture authorization

Use the
[private fixtures and public projections](sg-evaluation.md#fixture-storage) for
all SG question sets. Keep `old-product.json`, `validity-cases.json` and
`identity-map.json` in `apps/corpus/internal/evaluation/testdata/sg/`. Keep
`fixture_hashes.Warnings` eval-only, outside calibration and development
metadata. Apply [revision checks](evaluation-fixtures.md#revisions) to the
verified projection history. Do not sign an empty SG product or gated
development cohort. Require both positive and negative development cases. Every
development case has a nonempty array of unique tags from this closed set:
`identifier`, `clause`, `multi_document`, `abbreviation`, `missing_date`,
`historical`, `transition`, `out_of_domain`, `negative`, `act`, `subsidiary`,
`schedule`, `definition`, `table`, `ambiguous_number`. Only `historical` selects
`development_period`. Keep the shared closed citation fields. Resolve
fine-grained targets through the edition-aware identity map. Never treat a tag
as an expectation.

For [warnings](evaluation-warning-cases.md#upload-and-signing), allow an exact
`[]` at first signing only before reviewed SG relations. Require its hash,
`warning_cases:[]` and `not_run.warning_cases:"not_run"`. Add cases with the
first reviewed rows and require a passing `applied` provision effect then. Never
allow an empty replacement to bypass an existing required check. Keep case
order, carrier, surface and outcome validation for every nonempty fixture.

Pass the verified dispatch country to Go suite loading,
`corpus_fixture_history.py`, `corpus_warning.py` and the old-product, revision,
comparison and authorization validators in upload and first signing. Select
paths and tag sets by closed registry, never by report-supplied paths. Bind
report v5, case identities, fixture digests, country and `rel` against the
trusted local `main` at upload and workflow `main` commit at signing. Require
the same country in predecessor history. Refuse a missing file, foreign fixture,
unknown tag, altered digest or inconsistent gate even for initial admission.
Preserve VN validators and the
[manifest-only re-sign path](corpus-release-recovery.md#re-sign-from-the-signed-manifest).

## Framework links

Keep [reviewed links](frameworks-links.md) pinned to one signed law input per
country. Extend `lawinput/selection.go`, typed keys, snapshot verification,
projection readers, downstream validators and URL construction together. Check
exact country, release, edition, non-positional anchor and reviewed dependency
hashes. Refuse duplicate selections. A stale review yields no edge. Read law
through its own lease and access gate. Never rebind an expired link or expose
licensed text. Existing frameworks need no rebuild to serve SG law alone.

Apply the [country hold](countries-release.md#permission-withdrawal) even to
quotes and edges served entirely from a framework snapshot. See
[country releases](countries-release.md) for signing, readiness and recovery and
[rollout](countries-rollout.md) for capacity gates and patch order.
