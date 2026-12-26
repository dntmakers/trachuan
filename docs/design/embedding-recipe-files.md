# Embedding compatibility files

Version 1 formats for [runtime upgrades](embedding-runtime-upgrades.md). Go and
Python read the [registry](#registry) and its reports; the other formats are not
implemented yet. All objects are closed. Require every listed field exactly once
with its stated case and type. Reject nulls, duplicate keys or IDs, aliases,
trailing data, invalid UTF-8 and unknown versions. Integers exclude booleans and
fractions. IDs are nonempty ASCII letters, digits, hyphens or underscores. A
digest is 64 lowercase hexadecimal digits of SHA-256. Hash files over their
exact bytes. Hash recipes using [report encoding](embedder.md#recipe-report).
[Registry rules](embedding-registry-rules.md) owns the limits, check order,
reason codes and decisions.

The examples abbreviate digests, cases and arrays to show structure. They are
illustrative and cannot authorize a release.

## Registry

`internal/embedding/recipes/compatibility.json` owns exact pair membership,
serving and writing selections and equivalence. Increment `revision` with each
change. Compare revisions in source history. Rollback reads its own signed
snapshot, including its earlier revision.

| Object   | Field            | Type and rule                                             |
| -------- | ---------------- | --------------------------------------------------------- |
| Root     | `version`        | Integer 1                                                 |
| Root     | `revision`       | Positive integer                                          |
| Root     | `service_pair`   | Pair ID of the image                                      |
| Root     | `writer_pair`    | Pair ID for fresh production outputs                      |
| Root     | `pairs`          | Nonempty array of distinct Pair objects                   |
| Root     | `classes`        | Array of disjoint Class objects, possibly empty           |
| Pair     | `id`             | Unique immutable ID                                       |
| Pair     | `document_hash`  | Digest of the exact document report                       |
| Pair     | `query_hash`     | Digest of the exact query report                          |
| Class    | `reference`      | Historical Pair ID                                        |
| Class    | `fixture_sha256` | Digest of the frozen public fixture                       |
| Class    | `members`        | Nonempty array of Member objects excluding the reference  |
| Member   | `pair`           | Candidate Pair ID                                         |
| Member   | `proofs`         | One ProofRef per required platform of each changed side   |
| ProofRef | `side`           | `document` or `query`                                     |
| ProofRef | `platform`       | `darwin-arm64` for either side or `linux-arm64` for query |
| ProofRef | `sha256`         | Digest of the complete public proof file                  |

```json
{
  "version": 1,
  "revision": 2,
  "service_pair": "candidate",
  "writer_pair": "reference",
  "pairs": [
    { "id": "reference", "document_hash": "D0", "query_hash": "Q0" },
    { "id": "candidate", "document_hash": "D1", "query_hash": "Q1" }
  ],
  "classes": [
    {
      "reference": "reference",
      "fixture_sha256": "F",
      "members": [
        {
          "pair": "candidate",
          "proofs": [
            { "side": "document", "platform": "darwin-arm64", "sha256": "A" },
            { "side": "query", "platform": "darwin-arm64", "sha256": "B" },
            { "side": "query", "platform": "linux-arm64", "sha256": "C" }
          ]
        }
      ]
    }
  ]
}
```

Resolve both selections and every reference and member through `pairs`. Each
pair of digests has exactly one ID. A digest may recur on one side, including
for a document-only patch. Resolve each digest to one complete report of its
side from the other recipe JSON files in the directory. Reject ambiguity,
missing or unused reports, overlapping classes and a member that differs from
its reference by more than a patch. A listed pair outside a class matches only
itself and an unlisted pair matches nothing. A reference belongs to its own
class. Never infer membership by ordering, version, common query hash or a proof
file alone.

### Bridge registry

Revision 1, shipped by the
[bridge](embedding-runtime-upgrades.md#release-order), lists the reference and
candidate pairs, `python-3-14-10_go-1-27-3` and `python-3-14-11_go-1-27-5`, with
their complete reports, sets `service_pair` and `writer_pair` to the reference
and has an empty `classes`. Listing makes a pair readable for offline
verification and restore. It approves no build, no signing, no serving across
pairs and no use in a
[ranking proof](frameworks-ranking-proof.md#restore-and-replay). Only a class
admits serving across pairs, and a class is added only after the proof and
review. Until then a candidate release on the bridge waits as an
[incompatible pair](embedding-recipe-readers.md#one-registry), a fresh candidate
build or signing is refused, and an image with another service pair fails
preflight.

## Public fixture

Use `internal/embedding/testdata/equivalence/<reference>/fixture.json`. Keep an
ordered request list and expected historical results. Each request contains only
one side. A case ID names an occurrence, so repeated input in a different batch
has its own ID. The position in `inputs` is the expected zero-based response
index. Use the same query requests on both platforms.

| Object          | Field              | Type and rule                                                 |
| --------------- | ------------------ | ------------------------------------------------------------- |
| Root            | `version`          | Integer 1                                                     |
| Root            | `reference`        | Exact reference Pair ID                                       |
| Root            | `requests`         | Nonempty array of Request objects                             |
| Root            | `expected`         | Exactly one Baseline for each required side and platform      |
| Request         | `side`             | `query` or `document`                                         |
| Request         | `inputs`           | One Query or 1 to 16 Documents, within the request byte limit |
| Query, Document | `id`               | Unique case ID                                                |
| Query, Document | `text`             | Exact nonblank UTF-8 service input                            |
| Document        | `context_prefix`   | Original string                                               |
| Document        | `content`          | Original string                                               |
| Baseline        | `side`, `platform` | Same allowed combinations as ProofRef                         |
| Baseline        | `recipe_hash`      | Reference digest for that side                                |
| Baseline        | `environment`      | Environment object below                                      |
| Baseline        | `results`          | Ordered Result array for every case of this side              |

```json
{
  "version": 1,
  "reference": "reference",
  "requests": [
    { "side": "query", "inputs": [{ "id": "q1", "text": "thời hạn" }] },
    {
      "side": "document",
      "inputs": [
        {
          "id": "d1",
          "context_prefix": " Sample ",
          "content": "First line.",
          "text": "Sample\nFirst line."
        }
      ]
    }
  ],
  "expected": [
    {
      "side": "query",
      "platform": "linux-arm64",
      "recipe_hash": "Q0",
      "environment": {
        "device": "arm64-cpu",
        "bundle_sha256": "M",
        "libraries_sha256": "L",
        "settings_sha256": "S"
      },
      "results": [
        {
          "id": "q1",
          "index": 0,
          "tokens": 5,
          "status": 200,
          "vector_sha256": "V"
        }
      ]
    }
  ]
}
```

Regenerate each document's `text` with the stage's `InputText` and require byte
equality. Check coverage, caps and rejection cases under the
[proof rules](embedding-runtime-upgrades.md#proof-before-admission). Freeze this
fixture separately before admitting a member. Expanding it requires new proofs
for every member against the updated reference.

## Public proof

Use `<member>/<side>-<platform>.json` under the fixture directory. Compute the
required set from each pair against its reference. A different document digest
requires `document-darwin-arm64.json`. A different query digest requires both
`query-darwin-arm64.json` and `query-linux-arm64.json`. Identical side digests
require no replay or proof. Reject missing and surplus proofs. Treat identifiers
as data. Resolve only prescribed files under that root.

| Object           | Field                              | Type and rule                                                          |
| ---------------- | ---------------------------------- | ---------------------------------------------------------------------- |
| Root             | `version`                          | Integer 1                                                              |
| Root             | `reference`, `member`              | Distinct Pair IDs from this class                                      |
| Root             | `side`, `platform`                 | Exact ProofRef values                                                  |
| Root             | `fixture_sha256`                   | Class fixture digest                                                   |
| Root             | `reference_hash`, `candidate_hash` | Distinct reference and candidate digests of this side                  |
| Root             | `os_build`                         | Nonempty operating system build identifier shared by both runs         |
| Root             | `environment`                      | Exact Baseline Environment                                             |
| Root             | `results`                          | Exact Baseline Result array in request and input order                 |
| Environment      | `device`                           | Nonempty device model and provider string                              |
| Environment      | `bundle_sha256`                    | Digest of the verified bundle manifest                                 |
| Environment      | `libraries_sha256`                 | Digest of the pinned inference library inventory                       |
| Environment      | `settings_sha256`                  | Digest of the fixed inference settings                                 |
| Result           | `id`, `index`                      | Expected case ID and nonnegative integer position within its request   |
| Result           | `tokens`                           | Positive integer from tokenize, including special tokens               |
| Result           | `status`                           | Integer 200 or 422                                                     |
| Result, 200 only | `vector_sha256`                    | Digest of the decoded vector's 4,096 little-endian bytes               |
| Result, 422 only | `code`                             | `input_too_long`                                                       |
| Result, 422 only | `error_index`                      | Zero-based integer position of the first over-cap input in the request |
| Result, 422 only | `error_tokens`                     | Integer count for that input, greater than the cap                     |

Every input has a Result, including valid neighbors of an over-cap input. For a
failed batch repeat the single HTTP error's `status`, `code`, `error_index` and
`error_tokens` on every Result in that request. Keep each input's own `id`,
`index` and `/v1/tokenize` count. Require `error_tokens` to equal the count at
`error_index` and no vector anywhere in that request. A successful batch
requires a vector for every input and no error fields.

```json
{
  "version": 1,
  "reference": "reference",
  "member": "candidate",
  "side": "query",
  "platform": "linux-arm64",
  "fixture_sha256": "F",
  "reference_hash": "Q0",
  "candidate_hash": "Q1",
  "os_build": "example-linux-kernel-release",
  "environment": {
    "device": "arm64-cpu",
    "bundle_sha256": "M",
    "libraries_sha256": "L",
    "settings_sha256": "S"
  },
  "results": [
    { "id": "q1", "index": 0, "tokens": 5, "status": 200, "vector_sha256": "V" }
  ]
}
```

### Environment digests

Read `os_build` independently for each replay from the macOS build identifier or
the Linux guest kernel release. Reject a difference between the reference and
candidate runs before writing their shared value to the proof. The OS build may
differ from the one used to freeze the fixture. Keep this field out of the
fixture and both inventory digests. Both runs must still reproduce the frozen
counts, decisions and vector bytes on the measured build.

Hash each inventory as a compact UTF-8 JSON array of `[name,value]` string pairs
sorted by unique ASCII name, without trailing newline or optional escapes.
Require exactly these keys. Do not use machine paths. Both runtimes must produce
the same preimages on each measured platform. Keep language versions in the
exact reports. Never hash private inputs into public files.

| Side and platform        | `libraries_sha256` keys                                           | `settings_sha256` keys                                                                                                                                                                                                                                                     |
| ------------------------ | ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Document, `darwin-arm64` | `numpy`, `safetensors`, `tokenizers`, `torch`, `transformers`     | `batch_bytes`, `batch_texts`, `input`, `interop_threads`, `intraop_threads`, `mps_fallback`, `normalization`, `padding`, `pooling`, `precision`, `provider`, `special_tokens`, `token_cap`, `truncation`                                                                   |
| Query, `darwin-arm64`    | `libtokenizers`, `onnxruntime`, `onnxruntime_go`, `tokenizers_go` | `batch_texts`, `build_flags`, `cpu_arena`, `execution_mode`, `graph_optimization`, `input`, `interop_threads`, `intraop_threads`, `normalization`, `padding`, `pooling`, `precision`, `provider`, `special_tokens`, `token_cap`, `truncation`                              |
| Query, `linux-arm64`     | `libtokenizers`, `onnxruntime`, `onnxruntime_go`, `tokenizers_go` | `batch_texts`, `build_flags`, `cpu_arena`, `execution_mode`, `graph_optimization`, `input`, `interop_threads`, `intraop_threads`, `normalization`, `padding`, `pooling`, `precision`, `provider`, `runtime_base_image_sha256`, `special_tokens`, `token_cap`, `truncation` |

Library values are `<version>@<digest>`. Hash the selected wheel, native library
file or verified Go module zip as applicable. Use the actual replaced Go module.
For Linux take `runtime_base_image_sha256` from the pinned final
`FROM ... AS runtime` in `deploy/images/queryembed.Containerfile`, excluding
`sha256:`. The Go builder image varies with the toolchain. Verify that pin
separately. Use decimal integers, `true` or `false`, and exact recipe or runtime
option strings. `build_flags` uses the ordered compiler and linker options with
local paths normalized to bundle-relative names. Record actual settings,
including disabled switches.

## Verification and distribution

- The primary generates the fixture and proofs from measured public runs. CI
  runs both the Go and Python validators against the source registry, reports,
  fixture and every proof. Require exact ID and digest bindings, a complete
  matrix, ordered per-case equality and unchanged baseline data. Reject missing,
  extra, stale or substituted files. Check both selected pairs and the service
  build against the pins. CI verifies the generated updater module byte for
  byte. Private receipts never enter this set.
- The Go server [embeds](https://pkg.go.dev/embed) the registry and reports. Go
  producers select the writer from the same data. They validate the registry,
  referenced reports and their own runtime pins. The Python uploader and signer
  read those same files from the verified checkout and validate the writer
  selection. These readers trust the reviewed proof bindings after CI. They
  never load testdata at runtime.
- Generate `deploy/host/updater/deploy_embedding_registry.py` in the signed host
  bundle as one data assignment `DATA = "<base64>"` with a final LF. Encode a
  compact JSON object mapping the registry and recipe basenames to base64 of
  their exact bytes. Require canonical standard padded base64. Reject extra
  modules, assignments, unexpected files and paths in this payload. The module
  has at most 4 MiB (4,194,304 bytes). The generator refuses to write a larger
  one, and a reader refuses it before parsing. The updater reads its own
  immutable copy once. For preflight, parse the target module as bounded data
  from the verified target archive without importing or executing it. Verify the
  same registry and report invariants. No proof files, testdata, writable policy
  or symlink lookup after installation are needed on the host.
