# Control frameworks: snapshot manifest

This note owns the keys the frameworks `snapshot` step records in its manifest.
[Build](frameworks-build.md) owns the steps around it.

Amend snapshot 4 in place before the first release. New runs use snapshot 4 and
parse 7, including runs without an OCR page parser; the proposed
[parse 8](frameworks-text-blocks.md#storage) keeps snapshot 4. This amendment
changes no other step recipe number. Later steps bind the snapshot through input
hashes.

Snapshot 4 requires `law_releases`, an array sorted by country and empty when no
law release is selected. Each entry records `country`, `rel`, `sequence`,
`manifest_sha256`, `dump_sha256`, `dump_size` and `schema_version` from the
verified release. Freeze the exact knowledge file, both verified buffers and the
restored projection. Record their SHA-256 in `inputs` and `outputs` under
`sources/<cc>-knowledge.yaml`, `law/<cc>/manifest.json`,
`law/<cc>/manifest.sigstore.json` and `law/<cc>/projection.json`, respectively.
Keep the dump and scratch database out of the snapshot.

Require `inputs` keys for `trachuan/mapping-edges.jsonl`,
`trachuan/previous-identity.jsonl`, `previous/manifest.json` and
`previous/manifest.sigstore.json`. The existing `trachuan/previous-report.json`
key binds the predecessor report. For each of these files, record its SHA-256
when present and null when absent. Record the same digest in `outputs` when
present. Resume and replay refuse a snapshot 4 manifest missing a required key.
When the predecessor report's case-file hash differs from the current
`trachuan/golden.csv`, snapshot 4 also binds `previous/golden.csv`: the
predecessor run's frozen `snapshot/trachuan/golden.csv`, checked against that
hash and written mode 0600. Snapshot 2 and 3 forbid the new keys and retain
their original reader pairs.
