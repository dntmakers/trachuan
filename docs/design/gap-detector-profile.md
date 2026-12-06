# Frozen gap detector wire profile

This note pins `gap_contract.detectors` for
[`knowledge-stale-observation/1`](gap-observation-contract.md#authority-and-frozen-profile).
It defines the initial compiled profile, not fields an input may choose.
[Profile verification](gap-profile-verification.md) pins eligible recipes and
the distinct wire rules for finding subjects, discriminators and severity.

## Exact specifications

The observe profile has exactly the following nine specifications, in id order.
Every object has exactly these nine fields. Array order and string spelling are
part of the specification. Enforce changes only `knowledge_stale.severity` to
`"blocking"`; its observe value is `"review"`.

```json
[
  {
    "id": "external_report",
    "version": 1,
    "semantics": 1,
    "subject": "report",
    "inputs": ["build.reports.yaml"],
    "severity": "review",
    "fingerprint": ["kind", "target", "claim"],
    "discriminator": "none",
    "completeness": "reports_file_of_the_build_artifact_read"
  },
  {
    "id": "knowledge_stale",
    "version": 2,
    "semantics": 2,
    "subject": "stage_item",
    "inputs": ["build.knowledge-report.json", "eval.gap-inventory.json"],
    "severity": "review",
    "fingerprint": ["stage", "item_key", "kind", "detail", "C", "O"],
    "discriminator": "gap_detail",
    "completeness": "knowledge_report_and_gap_inventory_fully_read"
  },
  {
    "id": "ocr_label_item_outside_labels",
    "version": 1,
    "semantics": 1,
    "subject": "check_item",
    "inputs": [
      "build.inputs.json",
      "release.document",
      "extract.detector_inputs"
    ],
    "severity": "review",
    "fingerprint": [
      "pdf_sha256",
      "text_sha256",
      "engine_id",
      "checker_id",
      "verdict",
      "ocr_reading_sha256",
      "pdf_reading_sha256",
      "tail_scope_index",
      "start_paragraph",
      "end_paragraph"
    ],
    "discriminator": "none",
    "completeness": "same_document_checked_item_or_complete_absence"
  },
  {
    "id": "partial_without_provision_effect",
    "version": 1,
    "semantics": 1,
    "subject": "document",
    "inputs": ["release.document", "release.relation", "release.coverage_gap"],
    "severity": "info",
    "fingerprint": ["status_class", "provision_target_relations"],
    "discriminator": "none",
    "completeness": "document_in_release_not_baseline_served"
  },
  {
    "id": "raw_field_not_normalized",
    "version": 1,
    "semantics": 1,
    "subject": "document",
    "inputs": ["release.document", "release.coverage_gap"],
    "severity": "info",
    "fingerprint": ["field", "raw_sha256", "normalized_sha256"],
    "discriminator": "field",
    "completeness": "document_in_release_not_baseline_served"
  },
  {
    "id": "relation_kind_disagreement",
    "version": 1,
    "semantics": 1,
    "subject": "relation",
    "inputs": [
      "release.document",
      "release.relation",
      "release.provision",
      "release.coverage_gap"
    ],
    "severity": "review",
    "fingerprint": ["text_kind", "diagram_kinds"],
    "discriminator": "none",
    "completeness": "source_text_fully_read_and_target_in_release"
  },
  {
    "id": "tree_transcription_divergence",
    "version": 1,
    "semantics": 1,
    "subject": "document",
    "inputs": [
      "build.inputs.json",
      "release.document",
      "extract.detector_inputs"
    ],
    "severity": "info",
    "fingerprint": [
      "tree_chars",
      "transcription_chars",
      "tree_text_sha256",
      "transcription_text_sha256"
    ],
    "discriminator": "none",
    "completeness": "measured_accepted_pair_or_conclusive_exclusion"
  },
  {
    "id": "unmatched_operative_claim",
    "version": 1,
    "semantics": 1,
    "subject": "claim",
    "inputs": [
      "release.document",
      "release.provision",
      "release.relation",
      "release.coverage_gap",
      "run.snapshot.central_issuers",
      "text_rules:vn-targets/5"
    ],
    "severity": "review",
    "fingerprint": [
      "source_class",
      "kind",
      "sentence_sha256",
      "unmatched_targets"
    ],
    "discriminator": "none",
    "completeness": "source_article_read_and_every_target_resolved"
  },
  {
    "id": "waived_document_without_relations",
    "version": 1,
    "semantics": 1,
    "subject": "document",
    "inputs": [
      "release.document",
      "release.relation",
      "release.coverage_gap",
      "extract.text.json"
    ],
    "severity": "info",
    "fingerprint": ["waiver_check_sha256", "extract_sha256"],
    "discriminator": "none",
    "completeness": "ocr_document_without_extract_gap_not_baseline_served"
  }
]
```

The eight cross-signal specifications retain every value from
[`cross_signal.go`](../../apps/corpus/internal/detector/cross_signal.go). Other
gap kinds remain inventory rows under their existing acceptance rules; they add
no specification to this profile. Adding, removing or changing a specification
needs another compiled, reviewed profile and recipe.

For `knowledge_stale`, the two input names mean the verified build report and
frozen eval inventory. Signing uses the authenticated `stage_gaps` projection of
that inventory, so the input name does not require an inventory upload.
`gap_detail` means the exact detail string without normalization. The
completeness value requires the full report/inventory bijection and complete
subject scan specified by
[K](gap-observation-contract.md#consumer-verification-and-trust), including
predecessor subjects; it does not mean only stale records were read. `C` and `O`
are literal fingerprint field names for the canonical tuples.

Historical `knowledge_stale` keeps version 1, semantics 1, subject
`"stage_item"`, inputs `["stage_item_outcome"]`, severity `"review"`,
fingerprint `["stage","item_key","kind","detail"]`, discriminator `"gap_detail"`
and completeness `"stage_item_completed"`, as in
[`registry.go`](../../apps/corpus/internal/detector/registry.go). Version 2
marks the new inputs, fingerprint and coverage. The migration name
`knowledge-stale/1` and `gap_contract.version` 1 keep their existing meanings.

## Registry hashes

The effective detector digest uses the existing detector registry encoding over
exactly the nine effective specifications above. Sort by id, then marshal
`{"detectors":[...]}` with compact Go `encoding/json.Marshal`, no trailing
newline and the string escaping defined for
[J](gap-observation-contract.md#canonical-entry-and-dependency-state). Each
detector's object fields are emitted in this order: `id`, `version`,
`semantics`, `subject`, `inputs`, `severity`, `fingerprint`, `discriminator`,
`completeness`. Preserve each inner array's order. Hash these bytes with
SHA-256; all nine fields of every detector, including mode-derived severity,
enter the hash. `gap_contract.detector_registry_sha256` is bare lowercase hex;
`findings.bindings.detector_registry_sha256` is `"sha256:"` plus that digest.
Historical schema 2 keeps its original registry bytes and digest.

| Mode      | Effective detector SHA-256                                         |
| --------- | ------------------------------------------------------------------ |
| `observe` | `b93756aaff196ca4778064ef244306adba7a9b598b582710cd4f6ad834861856` |
| `enforce` | `b0b75ce397a8afed441ef8d9e6ba6f6d1396731b1bf27820d10203c97ca23058` |

The migration registry stays separate and unchanged. Its compact canonical bytes
are:

```text
{"migrations":[{"name":"knowledge-stale/1","kind":"knowledge_stale","modes":["enforce","observe"]}]}
```

Their bare SHA-256 is
`ef3a7507c746ea923cdfd5d36f220e185242185e610154e36fafdfbe968918b5`, the existing
[`MigrationRegistryHash`](../../apps/corpus/internal/detector/migration.go) and
[Python pin](../../deploy/github/corpus_gap_policy.py).
`gap_policy.registry_sha256` carries this digest in either mode; it never takes
the effective detector digest. The canonical policy hash still includes the
chosen mode as defined in the observation contract.

## Profile refusal

Go and Python select a compiled profile using the
[eligible recipe pins](gap-profile-verification.md#eligible-recipes-and-pins)
and policy mode, then compare the verified build projection against its entire
specification list and recomputed digest. Supplied specifications or matching
supplied hashes never add a supported profile. Refuse a missing, extra,
duplicate or unsorted detector, any differing field or array order, a wrong type
or any digest disagreement. Strict decoding also applies the observation
contract's closed-key, Unicode and integer rules before matching.

The findings count map must contain exactly those nine ids, even for zero
findings, and each severity must equal its specification. Every finding,
including accepted and carried findings, must name a listed specification,
follow the
[finding wire and severity rules](gap-profile-verification.md#findings) and pass
[K or V](gap-observation-contract.md#consumer-verification-and-trust). A profile
mismatch fails build/evidence with `detector_incomplete` and refuses reuse,
Resolve, release-row, upload and first signing before publication. Never fall
back to semantics 1, schema 2 or an empty detector set. Keep the existing
Go/Python `gap policy verification not supported yet` guards until those paths
implement the complete K/V contract and rollout dependencies are met.
