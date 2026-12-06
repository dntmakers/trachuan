# Corpus text compatibility

Proposed shared compatibility contract for
[dated provision claims](provision-validity-build.md),
[DOCX appendices](docx-appendices.md) and
[law corrected readings](law-ocr-corrections.md). Ship corpus schema 10 first,
then 11; schema 12 remains proposed pending the ADR 0014 approval. Published
schemas and artifacts keep their original bytes and meanings.

## One schema map

Add `internal/corpuscompat/law.json` as the only machine-readable version map.
Its closed shape is `{version: 1, law: [...]}`. Each row has exactly `schema`,
`projection_versions`, `write_projection` and `knowledge_rules`, with these
values:

| Corpus schema | Accepted projection versions | New writer projection | Knowledge rules |
| ------------- | ---------------------------- | --------------------- | --------------- |
| 4             | none                         | none                  | `knowledge/1`   |
| 5             | none                         | none                  | `knowledge/1`   |
| 6             | none                         | none                  | `knowledge/1`   |
| 7             | none                         | none                  | `knowledge/1`   |
| 8             | none                         | none                  | `knowledge/1`   |
| 9             | 2                            | 2                     | `knowledge/1`   |
| 10            | 2, 3                         | 3                     | `knowledge/2`   |
| 11            | 2, 3                         | 3                     | `knowledge/2`   |
| 12, proposed  | 2, 3                         | 3                     | `knowledge/2`   |

Encode `none` as `[]` for the accepted list and JSON null for the writer. Rows
sort by ascending schema; accepted versions sort ascending and are unique.
Reject duplicate JSON keys, unknown fields, unsupported map versions, duplicate
schemas, mistyped values and an unknown corpus schema. A future schema needs an
explicit row; do not interpret this table as permission to accept arbitrary
higher numbers. Enable the schema-12 row only with that feature's approved
reader rollout. No law change alters the frameworks schema map.

Projection 2 is accepted on every supported schema from 10 upward. Its old set
row, counts and row kinds remain exact even on a newer corpus schema; projection
3 uses its additional count column and kind. Select the projection table shape
by the validated set version, not just the corpus schema. New writers use the
mapped writer version. Publication refuses projection 2 when dated claims are
present or any `provision_validity` row exists, including a baseline with no
change rows. Re-signing an existing valid projection 2 preserves it.

Go embeds this file through `internal/corpuscompat`. Python signing and upload
read that same file from the checkout. The signed host bundle includes an exact
copy for the updater; bundle construction and CI compare its bytes to the
source. Missing, altered or unsupported policy fails before projection work. Do
not maintain independent schema-9 special cases or local copies of the map.

## REL storage capability map

Keep the closed version-1 map above and its reader/history intact. Version 1
never advertises widened REL storage, including its schema-10/11 rows. The
[REL storage contract](gap-rel-storage-compatibility.md) adds this prerequisite
to the reserved, not-yet-frozen schema-10 implementation; 11 inherits it and 12
remains disabled pending its existing approval. It allocates no corpus schema or
projection number and cannot change a frozen template in place.

Version 2 has exactly `{version: 2, law: [...]}`. Its rows have the same four
version-1 fields plus required `rel_storage_contract`, either `legacy/1` or
`law-rel-storage/1`. Existing schema profiles retain `legacy/1`; reviewed new
template profiles for schemas 10/11 advertise `law-rel-storage/1`. Missing,
unknown or mistyped values fail. The new profile authorizes only the mapped
new-writer projection and reviewed template digest; accepted projection versions
alone do not authorize wider headers. Retained legacy schema-10/11 projection
2/3 artifacts keep their old profile, constraints and canonical bytes.

Resolve actual storage profile from the authenticated release/build metadata,
compiled map and matching template/catalog described in the linked contract. An
old release row with no new metadata means only its frozen legacy profile;
missing metadata in an expected new profile fails. Do not use today's writer
profile for old verification. Schema-9 SQL, hashes, data/marker acceptance and
read bounds remain unchanged; the short representable opted-in path stays
separate from the wide writer.

Deploy both map/profile and actual template/projection readers, including the
standalone release-check and updater, before confirming their reader floor. Only
a later enabling writer may select the version-2 map/new metadata and choose the
new profile; bridge/floor releases keep version-1 output. A raw schema-version
list or changed map file cannot enable it. Keep version-1 policy/bundle and old
corpus readers for retained rollback; a missing floor blocks wide output and
lost-state recovery preserves the original profile/identity. Cross-language
proof must read an unchanged legacy schema-9 row with its original digest and
write/dump/restore/read a widened projection plus matching marker through the
real workshop path. The linked note owns caller inventory, limits and the full
boundary/rollback matrix.

## Dispatch and old build verification

Use the map in `internal/corpusdb`, the build and evidence stages,
`deploy/github/corpus_manifest.py`, `corpus_evidence.py` and projection readers,
`internal/releaseverify/manifest.go`,
`apps/server/internal/releasecheck/{report,database,projection}.go`, and
`deploy/host/updater/deploy_corpus_verify.py`. The host also uses it when
validating the actual table catalog and the report's version-specific count
keys, for new activation and retained rollback.

`verifyBuildArtifact` receives the expected knowledge-rules version resolved
from the artifact's validated schema. It checks that argument against the map
and passes it to knowledge parsing, artifact verification and input-hash
recomputation. Change `withKnowledge` to take the rules version explicitly;
never use today's `knowledge.RulesVersion` while verifying an old build. Keep
the `knowledge/1` parser, outcome and canonical behavior for schemas 4 to 9.
With no knowledge bytes, preserve the existing unchanged input-hash behavior.
`knowledge/2` adds dated claims and accepts dependency contracts 1 and 2;
contract interpretation is explicit per entry, not a global switch at schema 11.

The validated build record, dump release row and signed manifest must name the
same schema. Resolve compatibility before parsing version-dependent input;
refuse any mismatch. Do not infer a version from a field's presence, ignore
unknown fields or silently reinterpret old artifacts under the newest rules.
Require evidence and a projection on every mapped projection-bearing schema, not
only schema 9. Match the signed projection version to the actual set version and
the map before recomputing its digest.

The current code needs changes: `record.go:verifyBuildArtifact` calls
`withKnowledge`, which hashes the global rules id; Python signing and evidence
use `schema_version == 9`; `releaseverify` bounds law schemas at 9; the updater
has fixed projection version and kind constants. These are implementation sites,
not support already provided by the repository.

## Release and proof

For each schema use the
[three-step rollout](corpus-release-changes.md#schema-version-changes): deploy
the compatible reader image, deploy the next image raising its floor, then
publish the rebuilt corpus. Each image must keep earlier schema and projection
readers for rollback. Schema 11 uses this path with unchanged chunk, dense,
lexical and retrieval recipes. Extra appendix chunks need new embeddings but do
not need paired activation; data and embedding inventory changes are not recipe
changes. Schema 12 follows only after owner approval and the same reader and
floor sequence.

Before shipping schema 10, prove an existing schema-9 build carrying knowledge
still verifies and has identical input hashes under the new binary. Cover
schema-10 projection 2 without dated claims, projection 3 with claims, both
versions on schemas 11 and 12 when enabled, forbidden projection 1, unknown
schemas, mismatched map copies and incorrect rules versions. A projection-2
release carrying dated rows must fail upload and signing even with no delta.

Share schema-map and versioned projection fixtures across Go, Python,
`releaseverify`, `release-check` and the updater. Verify actual
schema/projection pairs after dump/restore and refuse wrong count columns before
activation. The same compatible image must read retained schema-9 projection 2
after any new schema activation. Rolling back restores the complete prior dump
and sidecars; it never rewrites a published schema or its knowledge input.
