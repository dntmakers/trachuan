# REL storage and compatibility for gap runs

The
[publication name rules](gap-predecessor-publication.md#current-and-historical-release-names)
are admission rules, not evidence that every database can store those names.
This note owns the additional storage capability, marker identity and rollout.
The signed predecessor and
[start/resume matrix](gap-predecessor-verification.md#start-and-resume-decisions)
remain unchanged. No name is truncated, normalized, substituted or rebound.

## Existing storage is immutable

[`00001_control.sql`](../../apps/corpus/migrations/00001_control.sql) restricts
workshop `run.rel` to an optional one/two-digit suffix. The current schema-9
[`corpus template`](../../internal/corpusdb/schema.sql) bounds both projection
release fields to 11 bytes. The writer is still schema 9 in
[`schema.go`](../../internal/corpusdb/schema.go). Both
[`ReadReleaseChanges`](../../internal/corpusdb/release_changes.go) and serving
[`changesSetSQL`](../../internal/retrieval/changes_query.go) repeat that bound.
Changing only the CLI grammar cannot admit `_100` through this storage path.

Preserve every old migration, schema template, template hash, projection-2 byte
encoding and accepted historical marker/data shape. Never widen schema 9 in
place or reinterpret an old artifact using today's template. Select SQL,
`SchemaSHA256` and recipe verification by the artifact's authenticated schema
and frozen template digest, not the current global writer constant.

## Use the reserved schema sequence

[Corpus text compatibility](corpus-text-compatibility.md) already reserves
schema 10 for [dated claims/projection 3](provision-validity-build.md), 11 for
[components/DOCX](text-components.md), and proposed 12 for
[law corrected readings](law-ocr-corrections.md). Do not allocate another corpus
or projection number for REL storage, enable schema 12, or bypass those
features.

Add named capability `law-rel-storage/1` to the not-yet-frozen schema-10
template and its reader rollout; schema 11 inherits it. This is an additional
schema-10 prerequisite, not permission to change a published schema-10 template.
Dated claims, `knowledge/2` and projection-3 requirements still apply. Before
freezing that template, reconcile it with the existing schema-10 implementation
branch. If that exact template has already been frozen or shipped, keep
wide-name writers disabled and obtain the schema authority's reviewed
replacement boundary; never silently reuse 10 or pick 13. Existing artifacts
always keep their original profile and acceptance.

Extend the shared schema map through an explicit format-version change, with a
`rel_storage_contract` field per row: `legacy/1` for existing schema profiles
and `law-rel-storage/1` for the reviewed new template profiles. Preserve the
version-1 map reader and old row meanings for retained artifacts/bundles. This
changes the map contract specified in compatibility; every consumer must
understand it before deployment. A schema number or projection version alone
cannot advertise REL capability before its actual template/reader support is
verified. The new wide profile admits the map's new-writer projection (3), not a
wide projection 2 implicitly. Retained legacy schema-10/11 projection 2/3
templates remain readable under their original profile; schema/projection alone
cannot select a widened header budget.

Freeze a typed optional snapshot `rel_storage` group with exactly `contract`,
`corpus_schema`, `template_sha256`, selected from the compiled supported
profile. Bind it through the selected build recipe/template hash and input
recomputation. Reject partial, null, case-varied, duplicate or unknown
fields/profiles. The legacy path omits this group and preserves existing
serialized bytes. No caller hash or field presence invents a capability.

The new template's `release` row requires `rel_storage_contract` and
`corpus_template_sha256`; the verified build record carries the same typed
storage group as its snapshot. Match them to the compiled map/template, actual
catalog constraints and signed dump/build identities before selecting reader
limits. Old release rows without this metadata select only their exact legacy
template/profile. Absence in a wide-profile artifact is an error, never a
default to legacy. No new signed-manifest field is needed.

`knowledge/2` and schema 10 admit dated law claims. Opted-in observation readers
must cover every admitted law kind under a reviewed profile or refuse that input
as incomplete; REL capability cannot silently omit a newly admitted kind.

## Workshop migration and two opted-in paths

Use a new additive workshop migration. Add immutable `run.rel_storage_contract`
with existing rows defaulting to `legacy/1`; retain the original CHECK's exact
legacy branch and add a separate strict `law-rel-storage/1` branch. Replace the
old restrictive CHECK through this new migration, never by editing
migration 00001. The wide branch requires canonical current name/calendar, exact
country and full database-name byte bounds. Freeze row mode, snapshot group,
selected schema/template and predecessor decision together. Resume cannot change
them. Unknown modes fail; do not infer a mode from suffix length or a mutable
policy.

| Selected path                               | Admission and storage                                                                                                                                                                                        |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Short opted-in on supported legacy template | Apply strict new current-name admission, require current and projected predecessor names to fit the old 11-byte fields, keep the legacy workshop/marker/template mode. Existing gap-proof gates still apply. |
| Wide opted-in on reviewed new template      | Require the additive migration, frozen `rel_storage` group, matching schema/template capability, all reader support and confirmed floor before start/write/sign.                                             |
| Historical/local legacy                     | Keep its old grammar, migrations, templates, marker parsing and read acceptance, including previously accepted `_01` and bare names.                                                                         |

Schema 9 can use only the short representable path. `_100` or a predecessor
above 11 bytes refuses that path even if the report and signature verify. The
operator must select the enabled wide template under a new run, not drop the
predecessor, manufacture a baseline, change the mode on resume or truncate it. A
grammar-valid historical predecessor can remain unreadable by a selected storage
profile; refuse before build rather than narrowing its evidence identity.

Do not silently upgrade an old run or rewrite old rows/markers during migration.
A downgrade must refuse while wide-mode rows/databases need the new readers;
rollback uses a complete retained corpus with its original profile.

## Identifier and projection budgets

The full final identifier `corpus_<cc>_<rel>` is at most 63 ASCII bytes; for a
two-letter country its current REL is at most 53 bytes. Check the entire name
before workshop insertion, database creation, lock/rename, restore, lookup,
activation and pruning. Temporary build/restore names keep the fixed
`corpus_tmp_<cc>_<24 input-hash hex>` form and must independently fit the same
identifier ceiling. Do not append diagnostic suffixes to a maximum-length final
name. Catalog comparisons use exact full names/OIDs, never a truncated prefix.

For `legacy/1`, retain the existing 11-byte current/predecessor projection
limits. For the wide profile, current projection REL uses the 53-byte bound. A
historical predecessor is not a database identifier: bound its projected bytes
by the existing compact changes-response ceiling, and retain the signed
manifest/report and JSONL line ceilings at ingest. No total projection, item,
page or cursor budget increases.

Before projection write or publication, size the exact compact changes metadata
with actual country/current/predecessor, all profile count keys at maximum
int64, `items: []`, and a continuation string reserving the full existing cursor
byte cap. Metadata bytes plus one maximum-size item must fit the existing page
cap. This conservative envelope proof applies even to a baseline or zero-row
set; otherwise that comparison is not representable and fails. Do not omit or
shorten `previous_release`. Large valid predecessor names remain parseable as
historical evidence but may fail this independent storage/response proof.

Both header budget queries must select limits from the authenticated
schema/template profile before returning text. Keep CASE-based bounded fields,
canonical TAB/LF header accounting and overflow-safe running totals. Recompute
the whole header/page budget in producer, release-check and serving, including
baseline/empty responses. A longer header cannot reduce the total row budget by
unchecked arithmetic or leave a first item impossible to return.

## Marker modes and state loss

[`instance.go`](../../apps/corpus/internal/stage/build/instance.go) currently
reads JSON and older colon markers through legacy `DatabaseName`. Keep both
legacy readers and their accepted `_01`/bare identities; write existing legacy
markers only on the legacy profile. Do not run a legacy marker through the new
canonical-current-name validator or rewrite it while discovering its instance.

For wide-profile databases, use an explicit marker version 2 with exactly
`version`, `rel_storage_contract`, `corpus_schema`, `template_sha256`,
`run_key`, `build_input_hash`, `build_recipe_hash`, `instance`. The profile is
`law-rel-storage/1`; instance remains `built` or `restored`. New parsing/writing
uses the same mode-aware name predicate and closed typed fields. Validate the
actual catalog name, owner, release row, schema/template, run key and both build
hashes against the verified artifact and committed snapshot before adoption.
Changing instance after a verified restore preserves all identity fields.

`sameOwnership`, `markRestored`, `databaseInstance`, build reuse, detector DB
verification and prune must dispatch by the explicit marker version/profile.
Unknown versions, inconsistent modes, missing hashes or a wide name in a legacy
marker refuse. A comment is ownership evidence, not authority for findings,
profile enablement or selecting a different predecessor.

Losing workshop or host state never permits reconstructing a new run decision
from a database name/comment, choosing today's profile/floor, or calling the
wide database legacy. Reattach only the exact verified artifact, full database
identity and original frozen proof under the existing explicit recovery rules;
missing evidence remains a refusal. Host lost-state bootstrap must restore the
confirmed capability/floor and exact signed identities before writes. Keep old
marker and corpus recovery paths readable without changing their bytes.

## Concrete implementation and reader inventory

Each row is required implementation/verification scope; existing broad regex
acceptance is not proof of storage or byte-budget support. Keep generated code
changes generated from its source.

| Surface                                 | Actual sources and required change                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Workshop rows and fixtures              | `apps/corpus/migrations/`, `apps/corpus/sql/run.sql`, generated store queries, `run/{start,snapshot,previous_report}.go`, `stage/types.go`; additive mode migration and immutable snapshot selection. `apps/corpus/internal/testdb/{template,testdb}.go` must build a fresh migration-hash template, retaining old fixtures.                                                                                                                                                                                         |
| Corpus templates and hashes             | `internal/corpusdb/{schema.go,schema.sql}` and `stage/build/{recipe,recipe_compatibility,record,process}.go`; version-addressable frozen SQL, exact schema hash/recipe recomputation and correct selected writer.                                                                                                                                                                                                                                                                                                    |
| Projection SQL and codec                | `internal/corpusdb/release_changes.go` header budget query, `release_changes_read_versions.go`, `release_changes_write_stream.go`, and `internal/releasechanges/projection.go`; schema/template capability, old/new bounds, counts and identical versioned canonical bytes.                                                                                                                                                                                                                                          |
| Build/evidence database readers         | `stage/build/{projection_write,validate_database,resolve,detector_database}.go`, `stage/evidence/projection.go` and `apps/corpus/internal/cli/release_row.go`; actual stored projection, template and snapshot agreement on both fresh and reused builds.                                                                                                                                                                                                                                                            |
| Markers and final/temp names            | `stage/build/{database,instance,process,resolve,detector_database}.go`; explicit mode on encode/decode, ownership comparison, restore, rename and reuse. `apps/corpus/internal/testdb/{prune,prune_runs}.go` and `internal/testpg/marker.go` must recognize only owned wide test fixtures safely.                                                                                                                                                                                                                    |
| Serving header SQL and paging           | `internal/retrieval/changes_query.go:changesSetSQL`, `changes_request.go:validChangesRelease`, `changes_cursor.go`, `changes.go`, `changes_shape.go`, `release.go`; selected-profile field limits, cursor/release validation and whole-envelope budget for every state.                                                                                                                                                                                                                                              |
| Release-check                           | `apps/server/internal/releasecheck/{database,projection,report}.go` and `apps/server/internal/app/release_check.go`; actual schema/template capability, exact expected names, projection counts/digest and reader advertisement.                                                                                                                                                                                                                                                                                     |
| Active resolver and activation identity | `apps/server/internal/release/{resolver,observation}.go`, auth activation callers, `deploy/host/updater/{deploy_corpus_sql,deploy_corpus_database,deploy_host}.py`; total identifier cap and exact catalog/OID/signed identity on forward, retained, prune and lost-state paths. Preserve old auth migrations/data acceptance.                                                                                                                                                                                       |
| Compatibility policy and bundle         | `internal/corpuscompat/{law.json,law.go}`, `.github/workflows/images.yml` host-bundle construction and `deploy/host/updater/deploy_bundle.py`; versioned profile lookup shared with Python and exact bundled map copy/build checks. Unknown or altered map/capability fails.                                                                                                                                                                                                                                         |
| Host schema/report readers              | `deploy/host/updater/{deploy_corpus_verify,deploy_corpus_database,deploy_corpus_sql,deploy_release_catalog}.py` and shared map/bundle validation; versioned `RELEASE_ROW` metadata projection, restored schema, actual projection table/constraints, report capability/counts and new/retained activation checks. Old-column SELECTs must still work on old templates.                                                                                                                                               |
| Upload, signing and sidecar projection  | `deploy/github/{corpus_build_schema,corpus_manifest,corpus_evidence,corpus_projection,corpus_previous,corpus_upload,corpus_storage,corpus_publish}.py`, workflow and `scripts/corpus-upload.sh`; same selected-profile/schema/name and header-budget gates at the real publisher entry.                                                                                                                                                                                                                              |
| Signature/fetch readers                 | `internal/releaseverify/manifest.go`, `internal/releasefetch/fetch.go`, host manifest validation; preserve historical signed name grammar, while enforcing the new template capability for newly enabled output.                                                                                                                                                                                                                                                                                                     |
| Reviewed occurrence and heading readers | `internal/knowledge/fields.go`, `apps/corpus/internal/source/heading.go`, `deploy/github/corpus_heading_review.py`; admit supported new law identities under the selected rules version without tightening historical knowledge/heading records.                                                                                                                                                                                                                                                                     |
| MCP/web schema and clients              | `packages/schema/openapi.yaml` changes request currently has `maxLength: 11`; update the capability-aware union, `apps/server/internal/mcpapi/{server,changes}.go`, `apps/server/internal/webapi/api.go`, generated schema/clients and `apps/web/app/pages/vn/changes.vue`. Preserve old request/cursor semantics on old profiles.                                                                                                                                                                                   |
| Framework law-reference consumers       | `internal/corpusdb/frameworks/schema.sql` law-basis REL CHECK and `apps/web/app/utils/framework-handles.ts` retain two-digit guards. The web reader must support verified wide law targets in the compatible image. `internal/frameworks/lawinput/selection.go` already admits signed names but cannot imply downstream storage support. A separately reviewed frameworks schema/reader rollout precedes passing wide names through its law-basis writer; preserve old bases and the existing frameworks map/schema. |

The two live header-budget queries above are separate from the shared codec;
changing only `ReadReleaseChanges` leaves serving broken. Likewise, map rows
advertised today do not prove template support. Test the actual catalog CHECKs,
not only column names, and every selected projection version admitted by the
map.

## Reader-first rollout and proof

1. Land the additive workshop migration and all dormant mode/profile readers.
   Freeze separate legacy and schema-10 templates after reconciling the reserved
   dated-claim work; keep schema 9 as the active writer. Add the named
   capability to the existing reviewed contract advertisement/map, with its real
   reader baseline. A raw `schema_versions` list alone does not prove this
   capability. Bridge and floor-setting releases still select the version-1 map
   and exact old metadata/marker output; dormant readers are not writer
   enablement.
2. Deploy compatible server, standalone release-check, updater, publisher and
   worker readers, preserving old templates/markers and every retained rollback
   target. Raise and confirm the
   [reader floor](release-floor.md#contract-rollout) with old output still
   active. Required dependent law-reference consumers must support the
   capability or explicitly block that handoff; a workflow requiring such a
   blocked handoff cannot enable wide output.
3. Only a later enabling release may choose the wide snapshot/workshop mode,
   write marker v2 or sign a wide corpus. Verify the confirmed floor/capability
   before the first such write. Freeze the verified enablement selection for
   offline workers; missing/lost floor never grants permission. Enabling wide
   REL is a corpus-schema/template rollout, not a gap-observation-only switch.

End-to-end PostgreSQL proof must create a workshop run through the real start
path, build/restore the selected corpus template, write/read its projection, run
eval/evidence/release-row, and round-trip built/restored markers. Cover `_100`,
a predecessor longer than 11 bytes, the 63-byte final-name boundary and 64-byte
refusal, valid/invalid dates, unrepresentable predecessor/page headers, missing
floor, wrong schema/template/mode, state loss and cache adoption. The legacy
`_01` and bare cases retain their old workshop/marker/data acceptance; they do
not become eligible new canonical opted-in identities. The short opt-in schema-9
case must pass with representable names and must refuse a long one.

Also prove schema-9 constraints/hash/reader behavior unchanged; schema-10
projection 2/3 behavior follows its existing compatibility rules; schema 11
inherits the reviewed capability; 12 remains disabled pending its approval.
Exercise both core and serving budget queries, empty/baseline pages, maximum
counts/item/cursor reservation, marker mismatch/unknown version, retained
activation and oldest eligible recovery image before any pointer changes. Run
touched Go/Python/API tests, PostgreSQL integration, shared fixtures, proof and
pre-push gates. No parser-only or hand-built projection test substitutes for
workshop creation plus projection and marker round-trips.
