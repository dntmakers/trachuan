# Control frameworks: gaps and signing

The [build](frameworks-build.md) records gaps and writes the evidence the
uploader and signing workflow check.

There is no gap acceptance. Steps record gaps; `build` writes them as
`quality_gap` rows. The first component of `detail` is the count. `evaluate`
sums that component. Every kind is in one table, with its class
([results](frameworks-results.md#diagnostics-and-counts)) and whether it blocks
signing; a kind not in the table fails `build`. Changing the table is a recipe
change.

| Kind                                                         | Class    | Blocks                                     |
| ------------------------------------------------------------ | -------- | ------------------------------------------ |
| `mapping_unresolved`                                         | `public` | no                                         |
| `mapping_dropped`                                            | `public` | no                                         |
| `knowledge_stale`                                            | `public` | no                                         |
| `title_missing`                                              | `public` | yes for a `licensed` version, no otherwise |
| `ocr_blocked`                                                | `text`   | yes                                        |
| `ocr_flagged`                                                | `text`   | no                                         |
| `text_incomplete`                                            | `text`   | no                                         |
| `chunk_omission`                                             | `text`   | no                                         |
| `embedding_input_too_long`, `embedding_input_bytes_exceeded` | `text`   | no                                         |

`report.json` names the release id, the dump SHA-256, the build manifest
SHA-256, the recipe hashes of `snapshot` through `embed`, of `build` and of
`evaluate` and, from the second release on, the previous signed report
(`previous: {rel, report_sha256}`) with a `previous_diff` of every gating
comparison. It carries `quality_pass`, true only when: the evaluated copy came
from that dump; no blocking gap exists; the retrieval recipe status is
`measured`; the invariant suite and downstream comparison passed; the
golden-case floors, once set, are met; and from the second release every gating
comparison against the previous report passed. The uploader and signing workflow
refuse a frameworks release unless `quality_pass` is true, the dump, build
manifest and report hashes match the files, the report's release id and its
`snapshot` through `embed` recipes equal the release row's, its `build` and
`evaluate` recipes equal those in the build and evaluation manifests. The
uploader also requires the previous report to be the active frameworks
release's; the signing workflow requires a signed frameworks release or none, so
retries and rollbacks can be signed, and the host decides activation
([release](frameworks-release.md)). They read no workshop state.
